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

// A period is a quarter of an hour of captures, from :00, :15, :30 or :45,
// summarised as one, from the text read in all of them: a timesheet entry.
const periodMinutes = 15

const (
	// periodWindows is the most windows a period's summary is told of.
	periodWindows = 8
	// periodTextChars is the most screen text a period's summary is given,
	// what was seen in its images first, then the text read: Apple's model
	// takes 4,096 tokens, the windows and its answer included.
	periodTextChars = 6000
	periodHintChars = 1500
	// periodWait is how long after its end a period waits for its captures'
	// summaries, and what was seen in them, before it is summarised without.
	periodWait = 5 * time.Minute
)

// periodStartSQL is the start of the period of capture c, as RFC 3339 in
// the capture's own offset: its dt with the minutes rounded down.
var periodStartSQL = fmt.Sprintf(`substr(c.dt, 1, 14) || printf('%%02d', CAST(substr(c.dt, 15, 2) AS INTEGER) / %d * %d) || ':00' || substr(c.dt, 20)`,
	periodMinutes, periodMinutes)

// periodSummary is a period's summary, with its time.
type periodSummary struct {
	Start string `db:"start"` // RFC 3339
	End   string `db:"end"`   // RFC 3339
	// Captures is how many captures were summarised, 30 seconds each.
	Captures int `db:"captures"`
	captureSummary
}

// writePeriodSummary writes the summary of the newest period that is over
// and has none, from the windows, images and text of its captures. Only periods of
// the last hour: summaries are kept up with, not written of the past.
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
	// Its captures' summaries are written as they are taken, so are wanted
	// only a moment, unless the model is held up.
	if slices.ContainsFunc(caps, func(c periodCapture) bool { return c.Pending }) &&
		now.Before(start.Add(periodMinutes*time.Minute+periodWait)) {
		return errNoSummaryToWrite
	}

	in := periodShown(caps, srv.settings.Get().Excluded)
	var summary captureSummary
	if len(in.Windows) == 0 {
		summary.Status = "excluded" // every capture of an app turned off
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
			return err // to try again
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

// periodCapture is a capture of a period, with the text read in it and
// what the model saw in its image.
type periodCapture struct {
	Fullpath string `db:"fullpath"`
	App      string `db:"app"`
	Title    string `db:"title"`
	Location string `db:"location"`
	Text     string `db:"text"`
	Hint     string `db:"hint"`
	// Pending is its text read and its summary not written yet.
	Pending bool `db:"pending"`
}

// periodShown is what the captures of a period show, but of the apps
// excluded, whose windows are greyed out: the text left is of what is behind
// them. Its windows are the longest in front first; its text each line once,
// taken evenly from across the period until there is as much as the model
// takes, in the order it was read.
func periodShown(caps []periodCapture, excluded []string) apple.Period {
	type window struct{ app, title, location string }
	counts := map[window]int{}
	var order []window
	var hints []string
	seen := map[string]bool{}  // lines and hints taken already
	paths := map[string]bool{} // captures read already: unchanged screens share a file
	var fresh [][]string       // each capture's lines not seen before it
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

	// Every other hint dropped until they fit, so that they are of the whole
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

	// A line from each capture in turn, so that the end of the period is told
	// of as well as its start.
	take := make([]int, len(fresh)) // how many of each capture's lines are taken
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
				fresh[i] = lines[:take[i]] // none longer from it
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

// worthReading is whether a line of a screen's text says anything: at least
// three letters, not a lone number or a menu's letter.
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

// LoadPeriodSummaries returns the summaries of the periods of the day
// starting at bod, the earliest first.
func (srv *server) LoadPeriodSummaries(ctx context.Context, bod time.Time) ([]periodSummary, error) {
	periods := []periodSummary{}
	err := srv.db.SelectContext(ctx, &periods, `SELECT start, end, captures,
		COALESCE(client, '') AS client, COALESCE(project, '') AS project, COALESCE(reference, '') AS reference,
		COALESCE(activity, '') AS activity, COALESCE(description, '') AS description, COALESCE(status, '') AS status
		FROM period_summary WHERE bod = ?1 ORDER BY start`, bod.Format(time.RFC3339))
	return periods, err
}
