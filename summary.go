package main

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/nerdynz/relapse/modules/apple"
	"github.com/sirupsen/logrus"
)

// captureSummary is what Apple's model wrote of a capture: what was being
// worked on, with the fields a timesheet takes.
type captureSummary struct {
	Client      string `db:"client"`
	Project     string `db:"project"`
	Reference   string `db:"reference"`
	Activity    string `db:"activity"`
	Description string `db:"description"`
	// Hint is what the model saw in the capture's image, "" where it saw none.
	Hint string `db:"hint"`
	// Status is "" for a summary written; else why there is none: "excluded"
	// for an app turned off in Settings, "declined" for one the model would
	// not write, "failed" for an error.
	Status string `db:"status"`
}

// details is the summary's fields but its description, for showing.
func (e *captureSummary) details() string {
	var parts []string
	for _, p := range []string{e.Project, e.Reference, e.Client} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "  ·  ")
}

// errNoSummaryToWrite is every capture read having its summary;
// errSummariesOff summaries being off in Settings.
var (
	errNoSummaryToWrite = errors.New("no summary to write")
	errSummariesOff     = errors.New("summaries are off")
)

// writesSummaries reports whether summaries are written, as Settings
// has it: off until turned on.
func (srv *server) writesSummaries() bool {
	return srv.settings.Get().Summaries
}

// writeSummaries writes the summaries of the periods over, then of the
// captures whose text has been read, the newest first, for as long as the app
// runs. It waits for wake, sent as
// each capture is saved, when there is none to write or the model cannot be
// used.
func (srv *server) writeSummaries(model apple.Model, wake <-chan struct{}) {
	var last error
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		err := srv.writePeriodSummary(ctx, model, time.Now())
		if errors.Is(err, errNoSummaryToWrite) {
			err = srv.writeSummary(ctx, model)
		}
		cancel()
		if err == nil {
			last = nil
			continue
		}
		wait := 10 * time.Minute
		switch {
		case errors.Is(err, errNoSummaryToWrite), errors.Is(err, errSummariesOff):
		case errors.Is(err, apple.ErrBusy):
			// macOS limits an app in the background: back off, whatever wakes.
			time.Sleep(2 * time.Minute)
			continue
		default:
			if last == nil || err.Error() != last.Error() {
				logrus.Warnf("summaries wait: %v", err)
			}
		}
		last = err
		select {
		case <-wake:
		case <-time.After(wait):
		}
	}
}

// writeSummary writes the summary of the newest capture without one.
func (srv *server) writeSummary(ctx context.Context, model apple.Model) error {
	if !srv.writesSummaries() {
		return errSummariesOff
	}
	if err := model.Ready(); err != nil {
		return err
	}
	var c struct {
		Fullpath string `db:"fullpath"`
		Text     string `db:"text"`
		App      string `db:"app"`
		Title    string `db:"title"`
		Location string `db:"location"`
	}
	err := srv.db.GetContext(ctx, &c, `
	SELECT t.fullpath, COALESCE(t.text, '') AS text, COALESCE(c.app_name, '') AS app,
		COALESCE(c.window_title, '') AS title, COALESCE(c.location, '') AS location
	FROM capture_text t
	JOIN capture c ON c.fullpath = t.fullpath
	LEFT JOIN capture_summary e ON e.fullpath = t.fullpath
	WHERE e.fullpath IS NULL
	ORDER BY c.dt DESC
	LIMIT 1`)
	if errors.Is(err, sql.ErrNoRows) {
		return errNoSummaryToWrite
	}
	if err != nil {
		return err
	}

	var summary captureSummary
	if slices.Contains(srv.settings.Get().Excluded, c.App) {
		// Its window is greyed out: the text left is of what is behind it.
		summary.Status = "excluded"
	} else {
		start := time.Now()
		e, err := model.Summarize(ctx, apple.Shown{App: c.App, Title: c.Title, Location: c.Location, Text: c.Text, Image: c.Fullpath})
		switch {
		case err == nil:
			summary = captureSummary{Client: e.Client, Project: e.Project, Reference: e.Reference,
				Activity: string(e.Activity), Description: e.Description, Hint: e.Hint}
			logrus.Infof("wrote the summary of %s in %s", c.Fullpath, time.Since(start).Round(time.Millisecond))
		case errors.Is(err, apple.ErrDeclined):
			summary.Status = "declined"
		case errors.Is(err, apple.ErrBusy), errors.Is(err, apple.ErrNotReady), errors.Is(err, apple.ErrNotEnabled),
			errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			return err // to try again
		default:
			logrus.Errorf("summary of %s: %v", c.Fullpath, err)
			summary.Status = "failed"
		}
	}
	_, err = srv.db.ExecContext(ctx, `INSERT OR REPLACE INTO capture_summary
		(fullpath, client, project, reference, activity, description, hint, status) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)`,
		c.Fullpath, summary.Client, summary.Project, summary.Reference, summary.Activity, summary.Description, summary.Hint, summary.Status)
	if err == nil && srv.onSummary != nil {
		srv.onSummary(c.Fullpath)
	}
	return err
}

// wakeSummaries has writeSummaries look for a capture to summarise.
func (srv *server) wakeSummaries() {
	select {
	case srv.summaryWake <- struct{}{}:
	default:
	}
}

// LoadCaptureSummary returns the summary of the capture at fullpath, nil while it
// has none.
func (srv *server) LoadCaptureSummary(ctx context.Context, fullpath string) (*captureSummary, error) {
	e := &captureSummary{}
	err := srv.db.GetContext(ctx, e, `SELECT COALESCE(client, '') AS client, COALESCE(project, '') AS project,
		COALESCE(reference, '') AS reference, COALESCE(activity, '') AS activity,
		COALESCE(description, '') AS description, COALESCE(hint, '') AS hint, COALESCE(status, '') AS status
		FROM capture_summary WHERE fullpath = ?1`, fullpath)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return e, err
}

// frontWindow returns the title of the window in front, w, and the web page
// or file it shows, as far as macOS tells: none of an app turned off in
// Settings, nor any while summaries are off, which alone use them.
func (srv *server) frontWindow(w *ScreenWindow) (title, location string) {
	if !srv.writesSummaries() || slices.Contains(srv.settings.Get().Excluded, w.AppName) {
		return "", ""
	}
	title = w.Title
	// The browser itself, if the user turned it on, knows its tab best.
	if srv.browsers != nil {
		if p, ok := srv.browsers.front(); ok && p.App == w.AppName {
			if excludedDomain(p.URL, srv.settings.Get().AllExcludedDomains()) != "" {
				return "", ""
			}
			if p.Title != "" {
				title = p.Title
			}
			if p.URL != "" {
				return title, p.URL
			}
		}
	}
	if srv.focus != nil && srv.focus.Trusted(false) {
		// Only if Accessibility's app in front is the window's.
		if f, err := srv.focus.Front(); err == nil && f.App == w.AppName {
			if f.Title != "" {
				title = f.Title
			}
			location = f.Location
		}
	}
	// Accessibility's address too: nothing of an excluded site is kept.
	if excludedDomain(location, srv.settings.Get().AllExcludedDomains()) != "" {
		return "", ""
	}
	return title, location
}
