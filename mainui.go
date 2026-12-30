package main

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sirupsen/logrus"
)

// mainUI is the state of the main window: the day shown, the capture chosen
// on its timeline, and the viewer showing it. Its methods run on the main
// thread.
type mainUI struct {
	srv dayLoader
	ctx *ui.Context

	// date is midnight of the day shown; the date input edits it.
	date *ui.Signal[time.Time]
	// day is the day's captures once loaded: a slot every 30 seconds.
	day *ui.Signal[*CapturedDay]
	// index is the slot chosen, -1 until a day has loaded; hover the slot
	// under the pointer, -1 when it is off the timeline.
	index *ui.Signal[int]
	hover *ui.Signal[int]
	// following jumps to each new capture as it is taken.
	following *ui.Signal[bool]
	// screenRecording is false while macOS keeps Relapse from capturing.
	screenRecording *ui.Signal[bool]
	// paused is whether the user has paused capturing: see capturePaused.
	paused *ui.Signal[bool]

	viewer *viewer

	// entries is the day's timesheet, which shows while showTimesheet.
	entries       *ui.Signal[[]timesheetEntry]
	showTimesheet *ui.Signal[bool]

	// loads counts the loads started: a load that finishes after a later
	// one started is dropped. toLatest has the next load go to the day's
	// latest capture.
	loads    int
	toLatest bool
	// sheetLoads counts the timesheet's loads, as loads does the day's.
	sheetLoads int
}

// dayLoader loads a day's captures and their text: the server, or a test's.
type dayLoader interface {
	LoadCapturedDay(bod time.Time) (*CapturedDay, error)
	LoadCaptureText(ctx context.Context, fullpath string) ([]textLine, error)
	LoadCaptureSummary(ctx context.Context, fullpath string) (*captureSummary, error)
	LoadPeriodSummaries(ctx context.Context, bod time.Time) ([]periodSummary, error)
	EntryCapture(ctx context.Context, e timesheetEntry) (slot int, ok bool, err error)
	urlAccessProblem() string
	askURLAccess()
}

func newMainUI(srv dayLoader) *mainUI {
	v := newViewer()
	v.loadText = srv.LoadCaptureText
	v.loadSummary = srv.LoadCaptureSummary
	return &mainUI{
		srv:       srv,
		date:      ui.NewSignal(bod(time.Now())),
		day:       ui.NewSignal[*CapturedDay](nil),
		index:     ui.NewSignal(-1),
		hover:     ui.NewSignal(-1),
		following: ui.NewSignal(true),
		// Allowed until told otherwise, so the banner doesn't flash at launch.
		screenRecording: ui.NewSignal(true),
		paused:          ui.NewSignal(capturePaused.Load()),
		viewer:          v,
		// Each load is new: no two are compared.
		entries:       ui.NewSignalFunc[[]timesheetEntry](nil, func(a, b []timesheetEntry) bool { return false }),
		showTimesheet: ui.NewSignal(true),
		toLatest:      true,
	}
}

var (
	timeColor    = s.Hex("#86DA9D") // captured
	currentColor = s.Hex("#f2ae57") // the capture shown
	hoverColor   = s.Hex("#F65C26") // under the pointer
	recordColor  = s.Hex("#e5484d") // the record dot, capturing
	trackColor   = s.LightDark(s.Hex("#d6d6d6"), s.Hex("#2a2a2a"))
	tickColor    = s.LightDark(s.RGBA(0, 0, 0, 0.35), s.RGBA(255, 255, 255, 0.35))

	fill     = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
	barStyle = s.Of(s.Direction(s.Horizontal), s.NoShrink(true), s.Align(s.Center), s.Gap(4),
		s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0))
	iconButton = s.Of(s.Width(30), s.Height(28), s.Radius(6), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(s.Palette.Text), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	// The Live pill: on, it follows each new capture, and is tinted.
	livePill = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(24), s.Padding(0, 10), s.Radius(12),
		s.NoShrink(true), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	livePillOn = s.Of(livePill, s.Background(timeColor.Alpha(0.22)), s.BorderColor(timeColor), s.TextColor(s.Palette.Text),
		s.Hover(s.Background(timeColor.Alpha(0.32))), s.Pressed(s.Background(timeColor.Alpha(0.4))))
	// The record dot: solid red while capturing, a hollow ring while not.
	recordDot   = s.Of(s.Width(12), s.Height(12), s.Radius(6), s.BorderWidth(1.5), s.BorderColor(s.Palette.TextMuted))
	recordDotOn = s.Of(recordDot, s.Background(recordColor), s.BorderColor(recordColor))
	iconSize    = s.Of(s.Width(16), s.Height(16))
	clockLabel  = s.Of(s.Width(86), s.NoShrink(true), s.FontSize(13), s.TextAlign(s.Center), s.NoWrap(true))
	banner      = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(10, 16), s.NoShrink(true),
		s.Background(s.Palette.Warning.Alpha(0.18)), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0))
	totalLabel = s.Of(s.NoShrink(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.Padding(0, 0, 0, 6))
)

func svgIcon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	prevDayIcon = svgIcon(`<path d="M8.5 4 4.5 8l4 4M12.5 4l-4 4 4 4"/>`)
	nextDayIcon = svgIcon(`<path d="M7.5 4l4 4-4 4M3.5 4l4 4-4 4"/>`)
	prevIcon    = svgIcon(`<path d="M10 4 6 8l4 4"/>`)
	nextIcon    = svgIcon(`<path d="M6 4l4 4-4 4"/>`)
	fitIcon     = svgIcon(`<path d="M6 3H3v3M10 3h3v3M13 10v3h-3M6 13H3v-3"/>`)
)

func (m *mainUI) view() {
	c := ui.Current()
	m.ctx = c
	m.viewer.ctx = c

	// The date input sets any time of the day: keep its midnight, and load
	// the day whenever it changes.
	ui.Watch(m.date.Get, func(v, _ time.Time) {
		if b := bod(v); !b.Equal(v) {
			m.date.Set(b)
			return
		}
		m.load()
		m.loadTimesheet()
	})
	// Show the capture chosen.
	ui.Watch(func() string {
		if c := m.current(); c != nil && c.IsReal {
			return c.Fullpath
		}
		return ""
	}, func(path, _ string) { m.viewer.show(path) })

	ui.Shortcut(0, ui.KeyLeft, func() { m.step(-1) })
	ui.Shortcut(0, ui.KeyRight, func() { m.step(1) })
	ui.Shortcut(ui.Shift, ui.KeyLeft, func() { m.step(-10) })
	ui.Shortcut(ui.Shift, ui.KeyRight, func() { m.step(10) })
	ui.Shortcut(0, ui.KeyUp, func() { m.shiftDay(-1) })
	ui.Shortcut(0, ui.KeyDown, func() { m.shiftDay(1) })
	ui.Shortcut(ui.Cmd, ui.KeyT, m.toggleTimesheet)

	ui.Column().Style(fill).Children(func() {
		m.bar(c.TitleBar())
		ui.Show(func() bool { return !m.screenRecording.Get() }, m.permissionBanner)
		urlAccessWarning(urlAccessCheck(m.srv.urlAccessProblem), m.srv.askURLAccess, showSettingsWindow)
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			m.viewer.view(m)
			ui.Show(m.showTimesheet, m.timesheet)
		})
	})
}

// bar is the title bar: the timeline and the controls around it, clear of
// the window controls.
func (m *mainUI) bar(titleBar ui.Reader[ui.TitleBar]) {
	ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := titleBar.Get()
		return s.Of(barStyle, s.Height(max(b.Height, titleBarHeight)), s.Padding(0, b.Right+12, 0, b.Left+12))
	})).Children(func() {
		button(prevDayIcon, "Previous Day (↑)", func() { m.shiftDay(-1) })
		button(prevIcon, "Previous 30 Seconds (←)", func() { m.step(-1) })
		m.timeline()

		ui.Text(m.clockText).Style(clockLabel)
		ui.DateInput(m.date).Label("Day").Style(s.Width(118), s.NoShrink(true), s.AlignSelf(s.Center))
		button(nextIcon, "Next 30 Seconds (→)", func() { m.step(1) })
		button(nextDayIcon, "Next Day (↓)", func() { m.shiftDay(1) })
		m.recordButton()
		m.liveButton()
		ui.Text(m.totalText).Style(totalLabel).Tooltip("Time captured on this day")
		m.timesheetButton()
	})
}

// permissionBanner says why nothing is being captured, and how to fix it.
func (m *mainUI) permissionBanner() {
	ui.Row().Style(banner).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text("Relapse isn't capturing: Screen Recording is turned off for it.").Style(s.FontWeight(s.Semibold))
			ui.Text("Turn on " + mygo.App.Name() + " in Screen & System Audio Recording, then restart Relapse.").Style(hint)
		})
		ui.Button("Open System Settings").OnClick(openScreenRecordingSettings)
		ui.PrimaryButton("Restart Relapse").OnClick(func() { mygo.App.Relaunch() })
	})
}

// recordButton pauses and resumes capturing. While macOS keeps Relapse from
// capturing it shows as off and does nothing: the banner says how to fix that.
func (m *mainUI) recordButton() {
	tip := func() string {
		switch {
		case !m.screenRecording.Get():
			return "Not capturing: Screen Recording is turned off for Relapse"
		case m.paused.Get():
			return "Capturing is paused: click to resume"
		}
		return "Capturing: click to pause"
	}
	ui.ButtonBase().Label("Capture Screen").Tooltip(tip).Style(iconButton).
		OnClick(m.togglePaused).
		Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				if m.screenRecording.Get() && !m.paused.Get() {
					return recordDotOn
				}
				return recordDot
			}))
		})
}

func (m *mainUI) togglePaused() {
	if !m.screenRecording.Peek() {
		return
	}
	paused := !m.paused.Peek()
	capturePaused.Store(paused)
	m.paused.Set(paused)
}

// liveButton follows new captures as they are taken, jumping to the latest,
// as a video player's Live does; choosing another capture turns it off.
func (m *mainUI) liveButton() {
	tip := func() string {
		if m.following.Get() {
			return "Following new captures (⌘F to stop)"
		}
		return "Jump to the latest capture and follow new ones (⌘F)"
	}
	ui.ButtonBase().Label("Follow Captures (⌘F)").Tooltip(tip).
		Style(s.Dynamic(func() s.Attr {
			if m.following.Get() {
				return livePillOn
			}
			return livePill
		})).
		OnClick(m.toggleFollow).
		Children(func() {
			ui.Text("Live").Style(s.FontSize(12), s.FontWeight(s.Semibold))
		})
}

func button(icon *ui.SVG, label string, onClick func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).Style(iconButton).OnClick(onClick).
		Children(func() { ui.Icon(icon).Style(iconSize) })
}

// timeline draws the day's captures as a track, a slot every 30 seconds,
// with the hours under it. Pressing or dragging on it chooses a capture,
// scrolling over it steps through them.
func (m *mainUI) timeline() {
	var el ui.Element
	slotAt := func(x float32) int {
		n := m.slots()
		w := el.Bounds().W
		if n == 0 || w <= 0 {
			return -1
		}
		return clamp(int(x/w*float32(n)), 0, n-1)
	}
	dragging := false
	var scrolled float32
	el = ui.Box().Label("Timeline").
		Style(s.Grow(1), s.MinWidth(160), s.Height(34), s.Margin(0, 6), s.Cursor(s.CursorPointer)).
		Draw(m.drawTimeline).
		OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button == 0 {
					dragging = true
					m.seek(slotAt(ev.X))
				}
			case ui.PointerMove:
				if dragging {
					i := slotAt(ev.X)
					m.seek(i)
					m.hover.Set(i)
				}
			case ui.PointerRelease, ui.PointerCancel:
				dragging = false
			}
		}).
		OnPointerMove(func(x, _ float32) { m.hover.Set(slotAt(x)) }).
		OnHover(func(in bool) {
			if !in {
				m.hover.Set(-1)
			}
		}).
		OnScroll(func(ev ui.ScrollEvent) bool {
			// A slot for every 10 DIPs scrolled, either way: a wheel's notch
			// moves 2 minutes.
			scrolled += ev.DX + ev.DY
			if steps := int(scrolled / 10); steps != 0 {
				scrolled -= float32(steps) * 10
				m.step(steps)
			}
			return true
		})
	ui.Effect(func() {
		m.day.Get()
		m.index.Get()
		m.hover.Get()
		el.Repaint()
	})
}

const hourLabelHeight = 11

func (m *mainUI) drawTimeline(p *ui.Painter, r ui.Rect) {
	track := ui.Rect{X: r.X, Y: r.Y + 2, W: r.W, H: r.H - hourLabelHeight - 4}
	p.Fill(track, trackColor, 4)
	day := m.day.Peek()
	if day == nil || len(day.Captures) == 0 {
		return
	}
	caps := day.Captures
	n := len(caps)
	slot := track.W / float32(n)
	slotX := func(i int) float32 { return track.X + float32(i)*slot }

	// One rectangle per run of captures.
	p.Clip(track, 4, func() {
		start := -1
		for i := 0; i <= n; i++ {
			real := i < n && caps[i].IsReal
			if real && start < 0 {
				start = i
			} else if !real && start >= 0 {
				p.Fill(ui.Rect{X: slotX(start), Y: track.Y, W: float32(i-start) * slot, H: track.H}, timeColor, 0)
				start = -1
			}
		}
	})

	// The hours, labelled as often as they fit.
	every := 1
	for _, e := range []int{1, 2, 3, 4, 6, 12} {
		every = e
		if track.W/24*float32(e) >= 34 {
			break
		}
	}
	labelY := track.Y + track.H + 2
	for h := 0; h <= 24; h++ {
		x := track.X + track.W*float32(h)/24
		if h > 0 && h < 24 {
			p.Fill(ui.Rect{X: x - 0.5, Y: track.Y + track.H - 4, W: 1, H: 4}, tickColor, 0)
		}
		if h%every != 0 || h == 24 {
			continue
		}
		l := p.ShapeText(hourLabel(h), s.FontSize(9), 0)
		lx := min(max(x-l.Width/2, r.X), r.X+r.W-l.Width)
		p.Text(l, lx, labelY, s.Palette.TextMuted)
	}

	if i := m.hover.Peek(); i >= 0 && i < n {
		w := max(slot, 1.5)
		p.Fill(ui.Rect{X: slotX(i) + (slot-w)/2, Y: track.Y, W: w, H: track.H}, hoverColor, 0)
	}
	if i := m.index.Peek(); i >= 0 && i < n {
		w := max(slot, 3)
		p.Fill(ui.Rect{X: slotX(i) + (slot-w)/2, Y: track.Y - 2, W: w, H: track.H + 4}, currentColor, 1.5)
	}
}

func hourLabel(h int) string {
	switch {
	case h == 0:
		return "12AM"
	case h < 12:
		return fmt.Sprintf("%dAM", h)
	case h == 12:
		return "12PM"
	default:
		return fmt.Sprintf("%dPM", h-12)
	}
}

// clockText is the time of the slot under the pointer, else the one chosen.
func (m *mainUI) clockText() string {
	i := m.hover.Get()
	if i < 0 {
		i = m.index.Get()
	}
	if i < 0 {
		return ""
	}
	return m.slotTime(i).Format("3:04:05 PM")
}

func (m *mainUI) totalText() string {
	day := m.day.Get()
	if day == nil {
		return "0h 00m"
	}
	mins := day.CapturedMinutes()
	return fmt.Sprintf("%dh %02dm", mins/60, mins%60)
}

func (m *mainUI) slots() int {
	if day := m.day.Peek(); day != nil {
		return len(day.Captures)
	}
	return 0
}

func (m *mainUI) slotTime(i int) time.Time {
	return m.date.Get().Add(time.Duration(i) * captureEvery)
}

// current is the capture chosen, nil while none is.
func (m *mainUI) current() *Capture {
	day, i := m.day.Get(), m.index.Get()
	if day == nil || i < 0 || i >= len(day.Captures) {
		return nil
	}
	return day.Captures[i]
}

// seek chooses slot i, which stops following new captures.
func (m *mainUI) seek(i int) {
	if i < 0 {
		return
	}
	m.index.Set(i)
	if i != latestCapture(m.day.Peek()) {
		m.following.Set(false)
	}
}

func (m *mainUI) step(by int) {
	if n := m.slots(); n > 0 {
		m.seek(clamp(m.index.Peek()+by, 0, n-1))
	}
}

// shiftDay shows the day before or after, at the same time of day.
func (m *mainUI) shiftDay(by int) {
	m.following.Set(false)
	m.date.Set(m.date.Peek().AddDate(0, 0, by))
}

func (m *mainUI) today() {
	m.goToLatest()
}

func (m *mainUI) toggleFollow() {
	if m.following.Peek() {
		m.following.Set(false)
		return
	}
	m.following.Set(true)
	m.goToLatest()
}

// goToLatest shows today's latest capture.
func (m *mainUI) goToLatest() {
	today := bod(time.Now())
	m.toLatest = true
	if m.date.Peek().Equal(today) {
		m.load()
		return
	}
	m.date.Set(today)
}

// captured is told of each capture taken.
func (m *mainUI) captured(c *Capture) {
	m.ctx.Post(func() {
		if m.following.Peek() {
			m.goToLatest()
		} else if c.Bod == m.date.Peek().Format(time.RFC3339) {
			m.load()
		}
	})
}

// summaryWritten is told of each capture whose summary is written.
func (m *mainUI) summaryWritten(fullpath string) {
	m.ctx.Post(func() { m.viewer.summaryWritten(fullpath) })
}

// load loads the day of date off the main thread, and shows it.
func (m *mainUI) load() {
	m.loads++
	load, date := m.loads, m.date.Peek()
	go func() {
		day, err := m.srv.LoadCapturedDay(date)
		m.ctx.Post(func() {
			if load != m.loads {
				return
			}
			if err != nil {
				logrus.Errorf("load day %s: %v", date.Format(time.DateOnly), err)
				return
			}
			m.show(day)
		})
	}()
}

func (m *mainUI) show(day *CapturedDay) {
	m.day.Set(day)
	n := len(day.Captures)
	i := m.index.Peek()
	switch {
	case m.toLatest || m.following.Peek():
		i = latestCapture(day)
	case i < 0:
		i = earliestCapture(day)
	}
	m.toLatest = false
	if i < 0 {
		// Nothing captured: the time it is, on today, else midnight.
		i = 0
		if m.date.Peek().Equal(bod(time.Now())) {
			i = int(time.Since(m.date.Peek()) / captureEvery)
		}
	}
	m.index.Set(clamp(i, 0, n-1))
}

func earliestCapture(day *CapturedDay) int {
	if day != nil {
		for i, c := range day.Captures {
			if c.IsReal {
				return i
			}
		}
	}
	return -1
}

func latestCapture(day *CapturedDay) int {
	if day != nil {
		for i := len(day.Captures) - 1; i >= 0; i-- {
			if day.Captures[i].IsReal {
				return i
			}
		}
	}
	return -1
}

func clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }
