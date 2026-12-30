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

// glanceEntry is one row in Day at a Glance. Periods are never merged, even
// back to back on the same project, or short bits of other work disappear.
type glanceEntry struct {
	Start, End time.Time
	// Captured excludes time away from the computer.
	Captured    time.Duration
	Client      string
	Project     string
	Reference   string
	Activity    string
	Description string
}

func (e glanceEntry) details() string {
	var parts []string
	for _, p := range []string{e.Project, e.Reference, e.Client} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "  ·  ")
}

// glanceEntries skips periods with no summary (excluded, declined, failed).
func glanceEntries(periods []periodSummary) []glanceEntry {
	var out []glanceEntry
	for _, p := range periods {
		if p.Status != "" || p.Description == "" {
			continue
		}
		start, err1 := time.Parse(time.RFC3339, p.Start)
		end, err2 := time.Parse(time.RFC3339, p.End)
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, glanceEntry{Start: start, End: end, Captured: time.Duration(p.Captures) * captureEvery,
			Client: p.Client, Project: p.Project, Reference: p.Reference, Activity: p.Activity, Description: p.Description})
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
	glanceIcon  = svgIcon(`<rect x="2.5" y="2.5" width="11" height="11" rx="2"/><path d="M5 6h6M5 8.5h6M5 11h3.5"/>`)
	glancePanel = s.Of(s.Width(340), s.NoShrink(true), s.MinHeight(0), s.Background(s.Palette.Surface),
		s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 0, 1))
	glanceRow = s.Of(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(3), s.Padding(10, 14), s.Radius(0),
		s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	glanceRowNow = s.Of(glanceRow, s.Background(currentColor.Alpha(0.16)), s.Hover(s.Background(currentColor.Alpha(0.24))))
)

func (m *mainUI) glanceButton() {
	tip := func() string {
		if m.showGlance.Get() {
			return "Hide Day at a Glance (⌘T)"
		}
		return "Show Day at a Glance (⌘T)"
	}
	ui.ButtonBase().Label("Toggle Day at a Glance (⌘T)").Tooltip(tip).Checked(m.showGlance.Get).
		Style(iconButton, s.Dynamic(func() s.Attr {
			if m.showGlance.Get() {
				return s.Background(s.Palette.SurfacePressed)
			}
			return s.TextColor(s.Palette.TextMuted)
		})).
		OnClick(m.toggleGlance).
		Children(func() { ui.Icon(glanceIcon).Style(iconSize) })
}

func (m *mainUI) toggleGlance() { m.showGlance.Set(!m.showGlance.Peek()) }

// glance is the side panel. Clicking an entry jumps to its best capture.
func (m *mainUI) glance() {
	ui.Column().Label("Day at a Glance").Style(glancePanel).Children(func() {
		ui.Show(func() bool { return len(m.entries.Get()) == 0 }, func() {
			ui.Text("Nothing summarised on this day. Each quarter hour is summarised a few minutes after it ends, while Summaries are on in Settings.").
				Style(hint, s.Padding(14))
		})
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.For(m.entries, func(e glanceEntry) int64 { return e.Start.Unix() }, m.glanceRow)
		})
	})
}

func (m *mainUI) glanceRow(e glanceEntry) {
	label := e.Start.Format("3:04") + " – " + e.End.Format("3:04 PM")
	ui.ButtonBase().Label(label + ": " + e.Description).
		Style(s.Dynamic(func() s.Attr {
			// Highlight the entry containing the selected capture.
			if i := m.index.Get(); i >= 0 {
				if t := m.slotTime(i); !t.Before(e.Start) && t.Before(e.End) {
					return glanceRowNow
				}
			}
			return glanceRow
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
			ui.Text(e.Description).Style(s.FontSize(13))
			if e.Activity != "" {
				ui.Text(e.Activity).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
		})
}

// showEntry jumps to e's best capture, or its start if none.
func (m *mainUI) showEntry(e glanceEntry) {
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

func (m *mainUI) loadGlance() {
	m.sheetLoads++
	load, date := m.sheetLoads, m.date.Peek()
	go func() {
		periods, err := m.srv.LoadPeriodSummaries(context.Background(), date)
		m.ctx.Post(func() {
			if load != m.sheetLoads {
				return
			}
			if err != nil {
				logrus.Errorf("load day at a glance of %s: %v", date.Format(time.DateOnly), err)
				return
			}
			m.entries.Set(glanceEntries(periods))
		})
	}()
}

func (m *mainUI) periodWritten(start time.Time) {
	m.ctx.Post(func() {
		if bod(start).Equal(m.date.Peek()) {
			m.loadGlance()
		}
	})
}

type entryCapture struct {
	RowNum   int    `db:"row_num"`
	App      string `db:"app"`
	Title    string `db:"title"`
	Location string `db:"location"`
	TextLen  int    `db:"text_len"` // OCR text length
}

// EntryCapture returns the slot of bestCapture for e.
func (srv *server) EntryCapture(ctx context.Context, e glanceEntry) (slot int, ok bool, err error) {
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

// bestCapture picks the most representative capture for e, or -1.
// Score is how long that window was in front, with a big bonus if its title
// or URL mentions the project or reference. Ties go to the most OCR text.
// Excluded apps are skipped.
func bestCapture(caps []entryCapture, e glanceEntry, excluded []string) int {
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
			score += len(caps) // always beats a non-match
		}
		if best < 0 || score > bestScore || score == bestScore && c.TextLen > caps[best].TextLen {
			best, bestScore = i, score
		}
	}
	return best
}
