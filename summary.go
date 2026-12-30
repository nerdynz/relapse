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

type captureSummary struct {
	Client      string `db:"client"`
	Project     string `db:"project"`
	Reference   string `db:"reference"`
	Activity    string `db:"activity"`
	Description string `db:"description"`
	// Hint is the model's description of the image.
	Hint string `db:"hint"`
	// Status is "" on success, otherwise "excluded", "declined" (model
	// refused) or "failed".
	Status string `db:"status"`
}

// details joins project, reference and client for display.
func (e *captureSummary) details() string {
	var parts []string
	for _, p := range []string{e.Project, e.Reference, e.Client} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "  ·  ")
}

var (
	errNoSummaryToWrite = errors.New("no summary to write")
	errSummariesOff     = errors.New("summaries are off")
)

func (srv *server) writesSummaries() bool {
	return srv.settings.Get().Summaries
}

// writeSummaries is the summary loop. Periods first, then captures, newest
// first. When idle or blocked it sleeps until woken (each capture) or 10 min.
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
			// Rate limited in the background. Back off regardless of wakes.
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

// writeSummary summarises the newest OCR'd capture without a summary.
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
		// Window is covered, so any text is from whatever is behind it.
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
			return err // retry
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

func (srv *server) wakeSummaries() {
	select {
	case srv.summaryWake <- struct{}{}:
	default:
	}
}

// LoadCaptureSummary returns nil, nil if there's no summary yet.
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

// frontWindow returns the title and URL/file of the front window. Empty for
// excluded apps/sites, or when summaries are off (nothing else uses them).
func (srv *server) frontWindow(w *ScreenWindow) (title, location string) {
	if !srv.writesSummaries() || slices.Contains(srv.settings.Get().Excluded, w.AppName) {
		return "", ""
	}
	title = w.Title
	// Prefer asking the browser directly, if enabled.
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
		// Make sure Accessibility is looking at the same app.
		if f, err := srv.focus.Front(); err == nil && f.App == w.AppName {
			if f.Title != "" {
				title = f.Title
			}
			location = f.Location
		}
	}
	// Check the Accessibility URL against exclusions too.
	if excludedDomain(location, srv.settings.Get().AllExcludedDomains()) != "" {
		return "", ""
	}
	return title, location
}
