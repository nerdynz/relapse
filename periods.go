package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/nerdynz/relapse/modules/apple"
	"github.com/sirupsen/logrus"
)

// Periods are 15 minute blocks starting on :00, :15, :30 and :45. Each gets
// one summary built from all of its captures' OCR text.
const periodMinutes = 15

const (
	periodWindows = 8 // max windows sent to the model
	// Max chars of hints + OCR text. The model's context is 4096 tokens
	// including the prompt and answer.
	periodTextChars = 6000
	periodHintChars = 1500
	// periodWait is how long to wait for capture summaries (and their hints)
	// before summarising the period without them.
	periodWait = 5 * time.Minute
)

// periodStartSQL rounds c.dt down to its period start, keeping its offset.
var periodStartSQL = fmt.Sprintf(`substr(c.dt, 1, 14) || printf('%%02d', CAST(substr(c.dt, 15, 2) AS INTEGER) / %d * %d) || ':00' || substr(c.dt, 20)`,
	periodMinutes, periodMinutes)

type periodSummary struct {
	Start    string `db:"start"` // RFC 3339
	End      string `db:"end"`   // RFC 3339
	Captures int    `db:"captures"`
	captureSummary
}

// writePeriodSummary summarises the newest finished period that doesn't have
// a summary yet. Only looks back an hour; no backfill.
func (srv *server) writePeriodSummary(ctx context.Context, model apple.Model, now time.Time) error {
	if !srv.writesSummaries() {
		return errSummariesOff
	}
	if err := model.Ready(); err != nil {
		return err
	}
	var starts []string
	err := srv.db.SelectContext(ctx, &starts, `
	SELECT DISTINCT `+periodStartSQL+` AS start
	FROM capture c
	WHERE c.dt >= ?1 AND c.fullpath <> ''
		AND NOT EXISTS (SELECT 1 FROM period_summary p WHERE p.start = `+periodStartSQL+`)
	ORDER BY c.dt DESC
	LIMIT 5`, now.Add(-time.Hour).Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("list periods: %w", err)
	}
	var start time.Time
	for _, s := range starts {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return fmt.Errorf("period %q: %w", s, err)
		}
		if !t.Add(periodMinutes * time.Minute).After(now) {
			start = t
			break
		}
	}
	if start.IsZero() {
		return errNoSummaryToWrite
	}
	key := start.Format(time.RFC3339)

	var caps []periodCapture
	err = srv.db.SelectContext(ctx, &caps, `
	SELECT c.fullpath, COALESCE(c.app_name, '') AS app, COALESCE(c.window_title, '') AS title,
		COALESCE(c.location, '') AS location, COALESCE(t.text, '') AS text, COALESCE(s.hint, '') AS hint,
		(t.fullpath IS NOT NULL AND s.fullpath IS NULL) AS pending
	FROM capture c
	LEFT JOIN capture_text t ON t.fullpath = c.fullpath
	LEFT JOIN capture_summary s ON s.fullpath = c.fullpath
	WHERE c.fullpath <> '' AND `+periodStartSQL+` = ?1
	ORDER BY c.dt`, key)
	if err != nil {
		return fmt.Errorf("load period %s: %w", key, err)
	}
	// Capture summaries normally land within seconds. Give up waiting after
	// periodWait.
	if slices.ContainsFunc(caps, func(c periodCapture) bool { return c.Pending }) &&
		now.Before(start.Add(periodMinutes*time.Minute+periodWait)) {
		return errNoSummaryToWrite
	}

	in := periodShown(caps, srv.settings.Get().Excluded)
	var summary captureSummary
	if len(in.Windows) == 0 {
		summary.Status = "excluded" // all captures were excluded apps
	} else {
		begun := time.Now()
		e, err := model.SummarizePeriod(ctx, in)
		switch {
		case err == nil:
			summary = captureSummary{Client: e.Client, Project: e.Project, Reference: e.Reference,
				Activity: string(e.Activity), Description: e.Description}
			logrus.Infof("wrote the summary of %s, %d captures, in %s", key, len(caps), time.Since(begun).Round(time.Millisecond))
		case errors.Is(err, apple.ErrDeclined):
			summary.Status = "declined"
		case errors.Is(err, apple.ErrBusy), errors.Is(err, apple.ErrNotReady), errors.Is(err, apple.ErrNotEnabled),
			errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			return err // retry
		default:
			logrus.Errorf("summary of %s: %v", key, err)
			summary.Status = "failed"
		}
	}
	_, err = srv.db.ExecContext(ctx, `INSERT OR REPLACE INTO period_summary
		(start, end, bod, captures, client, project, reference, activity, description, status)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10)`,
		key, start.Add(periodMinutes*time.Minute).Format(time.RFC3339), bod(start).Format(time.RFC3339), len(caps),
		summary.Client, summary.Project, summary.Reference, summary.Activity, summary.Description, summary.Status)
	if err == nil && srv.onPeriodSummary != nil {
		srv.onPeriodSummary(start)
	}
	return err
}

type periodCapture struct {
	Fullpath string `db:"fullpath"`
	App      string `db:"app"`
	Title    string `db:"title"`
	Location string `db:"location"`
	Text     string `db:"text"`
	Hint     string `db:"hint"`
	// Pending: OCR done but no capture summary yet.
	Pending bool `db:"pending"`
}

// periodShown builds the model input for a period, skipping excluded apps.
// Windows are sorted by time in front. OCR lines are de-duplicated and taken
// round-robin across captures so the whole period is represented within the
// budget.
func periodShown(caps []periodCapture, excluded []string) apple.Period {
	type window struct{ app, title, location string }
	counts := map[window]int{}
	var order []window
	var hints []string
	seen := map[string]bool{}  // lines and hints
	paths := map[string]bool{} // unchanged screens share a file
	var fresh [][]string       // new lines per capture
	for _, c := range caps {
		if slices.Contains(excluded, c.App) {
			continue
		}
		w := window{c.App, c.Title, c.Location}
		if counts[w] == 0 {
			order = append(order, w)
		}
		counts[w]++
		if paths[c.Fullpath] {
			continue
		}
		paths[c.Fullpath] = true
		if h := strings.TrimSpace(c.Hint); h != "" && !seen[h] {
			seen[h] = true
			hints = append(hints, h)
		}
		var lines []string
		for _, l := range strings.Split(c.Text, "\n") {
			l = strings.Join(strings.Fields(l), " ")
			if !worthReading(l) || seen[l] {
				continue
			}
			seen[l] = true
			lines = append(lines, l)
		}
		fresh = append(fresh, lines)
	}

	var in apple.Period
	slices.SortStableFunc(order, func(a, b window) int { return cmp.Compare(counts[b], counts[a]) })
	for _, w := range order[:min(len(order), periodWindows)] {
		in.Windows = append(in.Windows, apple.PeriodWindow{App: w.app, Title: w.title, Location: w.location, Captures: counts[w]})
	}

	// Drop every other hint until they fit, to keep coverage of the whole
	// period.
	chars := func(hs []string) (n int) {
		for _, h := range hs {
			n += len(h) + 1
		}
		return n
	}
	for len(hints) > 1 && chars(hints) > periodHintChars {
		var kept []string
		for i := 0; i < len(hints); i += 2 {
			kept = append(kept, hints[i])
		}
		hints = kept
	}
	if chars(hints) <= periodHintChars {
		in.Hints = hints
	}
	budget := periodTextChars - chars(in.Hints)

	// Round-robin one line per capture so the end of the period isn't starved.
	take := make([]int, len(fresh)) // lines taken per capture
	for more := true; more && budget > 0; {
		more = false
		for i, lines := range fresh {
			if take[i] == len(lines) {
				continue
			}
			more = true
			if n := len(lines[take[i]]) + 1; n <= budget {
				budget -= n
				take[i]++
			} else {
				fresh[i] = lines[:take[i]] // doesn't fit, stop taking from this one
			}
		}
	}
	var text strings.Builder
	for i, lines := range fresh {
		for _, l := range lines[:take[i]] {
			text.WriteString(l)
			text.WriteByte('\n')
		}
	}
	in.Text = text.String()
	return in
}

// worthReading filters out OCR noise: lines need at least three letters.
func worthReading(line string) bool {
	letters := 0
	for _, r := range line {
		if unicode.IsLetter(r) {
			if letters++; letters >= 3 {
				return true
			}
		}
	}
	return false
}

// LoadPeriodSummaries returns the day's period summaries, oldest first.
func (srv *server) LoadPeriodSummaries(ctx context.Context, bod time.Time) ([]periodSummary, error) {
	periods := []periodSummary{}
	err := srv.db.SelectContext(ctx, &periods, `SELECT start, end, captures,
		COALESCE(client, '') AS client, COALESCE(project, '') AS project, COALESCE(reference, '') AS reference,
		COALESCE(activity, '') AS activity, COALESCE(description, '') AS description, COALESCE(status, '') AS status
		FROM period_summary WHERE bod = ?1 ORDER BY start`, bod.Format(time.RFC3339))
	return periods, err
}
