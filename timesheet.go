package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sirupsen/logrus"
)

// timesheetEntry is a stretch of the day's periods worked on one project:
// back-to-back periods of the same project and client make one.
type timesheetEntry struct {
	Start, End time.Time
	// Captured is the time captured in it, 30 seconds a capture: time away
	// from the computer is not.
	Captured  time.Duration
	Client    string
	Project   string
	Reference string
	Activity  string
	// Descriptions is what each of its periods says was done, each once.
	Descriptions []string
}

// details is the entry's project, reference and client, for showing.
func (e timesheetEntry) details() string {
	var parts []string
	for _, p := range []string{e.Project, e.Reference, e.Client} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "  ·  ")
}

// timesheetEntries makes entries of a day's period summaries, the earliest
// first. Periods without a summary (turned off, declined or failed) are left
// out.
func timesheetEntries(periods []periodSummary) []timesheetEntry {
	var out []timesheetEntry
	for _, p := range periods {
		if p.Status != "" || p.Description == "" {
			continue
		}
		start, err1 := time.Parse(time.RFC3339, p.Start)
		end, err2 := time.Parse(time.RFC3339, p.End)
		if err1 != nil || err2 != nil {
			continue
		}
		if n := len(out); n > 0 {
			last := &out[n-1]
			if last.End.Equal(start) && p.Project != "" && p.Project == last.Project && p.Client == last.Client {
				last.End = end
				last.Captured += time.Duration(p.Captures) * captureEvery
				if last.Reference == "" {
					last.Reference = p.Reference
				}
				if !slices.Contains(last.Descriptions, p.Description) {
					last.Descriptions = append(last.Descriptions, p.Description)
				}
				continue
			}
		}
		out = append(out, timesheetEntry{Start: start, End: end, Captured: time.Duration(p.Captures) * captureEvery, Client: p.Client, Project: p.Project,
			Reference: p.Reference, Activity: p.Activity, Descriptions: []string{p.Description}})
	}
	return out
}

func formatDuration(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	if m < 60 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}

var (
	timesheetIcon  = svgIcon(`<rect x="2.5" y="2.5" width="11" height="11" rx="2"/><path d="M5 6h6M5 8.5h6M5 11h3.5"/>`)
	timesheetPanel = s.Of(s.Width(340), s.NoShrink(true), s.MinHeight(0), s.Background(s.Palette.Surface),
		s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 0, 1))
	timesheetRow = s.Of(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(3), s.Padding(10, 14), s.Radius(0),
		s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	timesheetRowNow = s.Of(timesheetRow, s.Background(currentColor.Alpha(0.16)), s.Hover(s.Background(currentColor.Alpha(0.24))))
)

// timesheetButton shows and hides the timesheet.
func (m *mainUI) timesheetButton() {
	tip := func() string {
		if m.showTimesheet.Get() {
			return "Hide Timesheet (⌘T)"
		}
		return "Show Timesheet (⌘T)"
	}
	ui.ButtonBase().Label("Toggle Timesheet (⌘T)").Tooltip(tip).Checked(m.showTimesheet.Get).
		Style(iconButton, s.Dynamic(func() s.Attr {
			if m.showTimesheet.Get() {
				return s.Background(s.Palette.SurfacePressed)
			}
			return s.TextColor(s.Palette.TextMuted)
		})).
		OnClick(m.toggleTimesheet).
		Children(func() { ui.Icon(timesheetIcon).Style(iconSize) })
}

func (m *mainUI) toggleTimesheet() { m.showTimesheet.Set(!m.showTimesheet.Peek()) }

// timesheet is the panel listing the day's entries; a click on one shows its
// first capture.
func (m *mainUI) timesheet() {
	ui.Column().Label("Timesheet").Style(timesheetPanel).Children(func() {
		ui.Show(func() bool { return len(m.entries.Get()) == 0 }, func() {
			ui.Text("Nothing summarised on this day. Each quarter hour is summarised a few minutes after it ends, while Summaries are on in Settings.").
				Style(hint, s.Padding(14))
		})
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.For(m.entries, func(e timesheetEntry) int64 { return e.Start.Unix() }, m.timesheetRow)
		})
	})
}

func (m *mainUI) timesheetRow(e timesheetEntry) {
	label := e.Start.Format("3:04") + " – " + e.End.Format("3:04 PM")
	ui.ButtonBase().Label(label + ": " + strings.Join(e.Descriptions, "; ")).
		Style(s.Dynamic(func() s.Attr {
			// The entry of the capture shown.
			if i := m.index.Get(); i >= 0 {
				if t := m.slotTime(i); !t.Before(e.Start) && t.Before(e.End) {
					return timesheetRowNow
				}
			}
			return timesheetRow
		})).
		OnClick(func() { m.showEntry(e) }).
		Children(func() {
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1), s.NoWrap(true))
				ui.Text(formatDuration(e.Captured)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true)).
					Tooltip("Time at the computer")
			})
			if d := e.details(); d != "" {
				ui.Text(d).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
			for _, d := range e.Descriptions {
				ui.Text(d).Style(s.FontSize(13))
			}
			if e.Activity != "" {
				ui.Text(e.Activity).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
		})
}

// showEntry shows the capture that best shows entry e, else its start.
func (m *mainUI) showEntry(e timesheetEntry) {
	date := m.date.Peek()
	go func() {
		slot, ok, err := m.srv.EntryCapture(context.Background(), e)
		if err != nil {
			logrus.Errorf("capture of entry: %v", err)
		}
		if !ok {
			slot = int(e.Start.Sub(date) / captureEvery)
		}
		m.ctx.Post(func() {
			if m.date.Peek().Equal(date) {
				m.seek(slot)
			}
		})
	}()
}

// loadTimesheet loads the entries of the day shown, off the main thread.
func (m *mainUI) loadTimesheet() {
	m.sheetLoads++
	load, date := m.sheetLoads, m.date.Peek()
	go func() {
		periods, err := m.srv.LoadPeriodSummaries(context.Background(), date)
		m.ctx.Post(func() {
			if load != m.sheetLoads {
				return
			}
			if err != nil {
				logrus.Errorf("load timesheet of %s: %v", date.Format(time.DateOnly), err)
				return
			}
			m.entries.Set(timesheetEntries(periods))
		})
	}()
}

// periodWritten is told of each period summary written, starting at start.
func (m *mainUI) periodWritten(start time.Time) {
	m.ctx.Post(func() {
		if bod(start).Equal(m.date.Peek()) {
			m.loadTimesheet()
		}
	})
}

// entryCapture is a capture of an entry, as bestCapture weighs it.
type entryCapture struct {
	RowNum   int    `db:"row_num"`
	App      string `db:"app"`
	Title    string `db:"title"`
	Location string `db:"location"`
	// TextLen is how much text was read in it.
	TextLen int `db:"text_len"`
}

// EntryCapture returns the slot of the capture that best shows what entry e
// was: see bestCapture. ok is false where it has none.
func (srv *server) EntryCapture(ctx context.Context, e timesheetEntry) (slot int, ok bool, err error) {
	var caps []entryCapture
	err = srv.db.SelectContext(ctx, &caps, `
	SELECT c.row_num, COALESCE(c.app_name, '') AS app, COALESCE(c.window_title, '') AS title,
		COALESCE(c.location, '') AS location, COALESCE(length(t.text), 0) AS text_len
	FROM capture c
	LEFT JOIN capture_text t ON t.fullpath = c.fullpath
	WHERE c.fullpath <> '' AND c.dt >= ?1 AND c.dt < ?2
	ORDER BY c.dt`, e.Start.Format(time.RFC3339), e.End.Format(time.RFC3339))
	if err != nil {
		return 0, false, fmt.Errorf("load captures of %s: %w", e.Start.Format(time.RFC3339), err)
	}
	i := bestCapture(caps, e, srv.settings.Get().Excluded)
	if i < 0 {
		return 0, false, nil
	}
	return caps[i].RowNum, true, nil
}

// bestCapture is the index of the capture of caps that best shows entry e,
// -1 for none: the window in front longest, much more so if its title or
// address names the entry's project or reference; between equals, the one
// with the most text read, the fullest view of the work. Never one of an
// app excluded.
func bestCapture(caps []entryCapture, e timesheetEntry, excluded []string) int {
	type window struct{ app, title string }
	counts := map[window]int{}
	for _, c := range caps {
		counts[window{c.App, c.Title}]++
	}
	names := func(c entryCapture) bool {
		for _, n := range []string{e.Project, e.Reference} {
			n = strings.ToLower(n)
			if n != "" && (strings.Contains(strings.ToLower(c.Title), n) || strings.Contains(strings.ToLower(c.Location), n)) {
				return true
			}
		}
		return false
	}
	best, bestScore := -1, 0
	for i, c := range caps {
		if slices.Contains(excluded, c.App) {
			continue
		}
		score := counts[window{c.App, c.Title}]
		if names(c) {
			score += len(caps) // outweighs any window that does not
		}
		if best < 0 || score > bestScore || score == bestScore && c.TextLen > caps[best].TextLen {
			best, bestScore = i, score
		}
	}
	return best
}
