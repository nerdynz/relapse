package main

import (
	"context"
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

// writeSummaries is the summary loop. It writes any finished periods, then
// sleeps until just after the next one ends, or until woken by a settings
// change.
func (srv *server) writeSummaries(model apple.Model, wake <-chan struct{}) {
	var last error
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		err := srv.writePeriodSummary(ctx, model, time.Now())
		cancel()
		if err == nil {
			last = nil
			continue
		}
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
		case <-time.After(untilNextPeriod(time.Now())):
		}
	}
}

// untilNextPeriod is how long until a minute after the current period ends,
// so its last capture is saved.
func untilNextPeriod(now time.Time) time.Duration {
	return now.Truncate(periodMinutes * time.Minute).Add(periodMinutes*time.Minute + time.Minute).Sub(now)
}

func (srv *server) wakeSummaries() {
	select {
	case srv.summaryWake <- struct{}{}:
	default:
	}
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
