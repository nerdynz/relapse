package main

import (
	"context"
	"image"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// fakeDays has captures from slot 100 to 200 of every day, and remembers
// the days asked for.
type fakeDays struct {
	mu    sync.Mutex
	asked []string
}

func (f *fakeDays) LoadCapturedDay(bod time.Time) (*CapturedDay, error) {
	day := bod.Format(time.RFC3339)
	f.mu.Lock()
	f.asked = append(f.asked, day)
	f.mu.Unlock()
	caps := make([]*Capture, 86400/30+1)
	for i := range caps {
		caps[i] = &Capture{Bod: day, IsReal: i >= 100 && i <= 200, AppName: "Editor"}
	}
	return &CapturedDay{Bod: day, Captures: caps}, nil
}

func (f *fakeDays) LoadCaptureText(context.Context, string) ([]textLine, error) { return nil, nil }

func (f *fakeDays) LoadPeriodSummaries(context.Context, time.Time) ([]periodSummary, error) {
	return nil, nil
}
func (f *fakeDays) EntryCapture(context.Context, timesheetEntry) (int, bool, error) {
	return 0, false, nil
}
func (f *fakeDays) urlAccessProblem() string { return "" }
func (f *fakeDays) askURLAccess()            {}

func (f *fakeDays) LoadCaptureSummary(context.Context, string) (*captureSummary, error) {
	return nil, nil
}

func (f *fakeDays) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked[len(f.asked)-1]
}

// settle runs frames until the day loading has shown.
func settle(t *testing.T, tt *ui.Tester, m *mainUI, until func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !until() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the day to load")
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
}

func TestTimeline(t *testing.T) {
	days := &fakeDays{}
	m := newMainUI(days)
	tt := ui.NewTester(m.view, 1200, 700)
	settle(t, tt, m, func() bool { return m.day.Peek() != nil })

	// Following opens on the latest capture of today.
	if got := m.index.Peek(); got != 200 {
		t.Fatalf("index %d, want the latest capture, 200", got)
	}
	if !tt.HasText("0h 50m") {
		t.Errorf("no total time in %q", tt.Texts())
	}

	// Pressing the timeline chooses the slot there, and stops following.
	r, ok := tt.Find("Timeline")
	if !ok {
		t.Fatal("no timeline")
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/4, Y: r.Y + 8})
	if got, want := m.index.Peek(), m.slots()/4; got < want-2 || got > want+2 {
		t.Errorf("index %d after pressing a quarter along, want about %d", got, want)
	}
	if m.following.Peek() {
		t.Error("still following after choosing a capture")
	}

	// The arrows step 30 seconds, and change the day.
	at := m.index.Peek()
	tt.Key(0, ui.KeyRight)
	if m.index.Peek() != at+1 {
		t.Errorf("index %d after →, want %d", m.index.Peek(), at+1)
	}
	tt.Key(0, ui.KeyUp)
	yesterday := bod(time.Now()).AddDate(0, 0, -1).Format(time.RFC3339)
	settle(t, tt, m, func() bool { return days.last() == yesterday && m.day.Peek().Bod == yesterday })
	if m.index.Peek() != at+1 {
		t.Errorf("index %d on the day before, want the same time of day, %d", m.index.Peek(), at+1)
	}

	// Following again goes back to today's latest capture.
	if err := tt.Click("Follow Captures (⌘F)"); err != nil {
		t.Fatal(err)
	}
	today := bod(time.Now()).Format(time.RFC3339)
	settle(t, tt, m, func() bool { return m.day.Peek().Bod == today })
	if m.index.Peek() != 200 || !m.following.Peek() {
		t.Errorf("index %d, following %v; want 200, following", m.index.Peek(), m.following.Peek())
	}
}

func TestViewerZoom(t *testing.T) {
	v := newViewer()
	tt := ui.NewTester(func() {
		v.ctx = ui.Current()
		v.view(newMainUI(&fakeDays{}))
	}, 800, 600)
	v.bitmap.Set(ui.NewBitmap(newTestImage(1600, 1000)))
	tt.Frame()

	b := v.el.Bounds()
	before := v.imageRect(v.bitmap.Peek(), b.W, b.H)
	x, y := before.X+before.W/4, before.Y+before.H/4
	v.zoomAt(2, x, y)
	after := v.imageRect(v.bitmap.Peek(), b.W, b.H)
	// The point under the pointer stays put.
	if u := (x - after.X) / after.W; u < 0.249 || u > 0.251 {
		t.Errorf("point moved to %.3f across the image, want 0.25", u)
	}
	if after.W != before.W*2 {
		t.Errorf("width %v, want %v", after.W, before.W*2)
	}
	v.reset()
	if r := v.imageRect(v.bitmap.Peek(), b.W, b.H); r != before {
		t.Errorf("reset shows %v, want %v", r, before)
	}
}

func newTestImage(w, h int) *image.RGBA { return image.NewRGBA(image.Rect(0, 0, w, h)) }

// TestViewerScrollZooms scrolls a touchpad over the capture: up zooms in, down
// out, and with ⌥ it pans instead.
func TestViewerScrollZooms(t *testing.T) {
	v := newViewer()
	tt := ui.NewTester(func() {
		v.ctx = ui.Current()
		v.view(newMainUI(&fakeDays{}))
	}, 800, 600)
	v.bitmap.Set(ui.NewBitmap(newTestImage(1600, 1000)))
	tt.Frame()

	b := v.el.Bounds()
	at := ui.Point{X: b.X + b.W/3, Y: b.Y + b.H/3}
	tt.Scroll(at, 0, -30)
	if z := v.zoom.Peek(); z < 1.09 || z > 1.11 {
		t.Errorf("zoom %.3f after scrolling up 30, want 1.1", z)
	}
	tt.Scroll(at, 0, 60)
	if z := v.zoom.Peek(); z > 0.95 {
		t.Errorf("zoom %.3f after scrolling down 60, want under 1", z)
	}

	z, pan := v.zoom.Peek(), v.pan
	tt.HoldModifiers(ui.Alt)
	tt.Scroll(at, 0, 25)
	tt.HoldModifiers(0)
	if v.zoom.Peek() != z {
		t.Errorf("⌥-scroll zoomed to %.3f, want %.3f", v.zoom.Peek(), z)
	}
	if v.pan.Y != pan.Y-25 {
		t.Errorf("⌥-scroll panned to %v, want 25 up from %v", v.pan, pan)
	}
}

// TestRecordButton pauses and resumes capturing, in the narrowest window.
func TestRecordButton(t *testing.T) {
	t.Cleanup(func() { capturePaused.Store(false) })
	m := newMainUI(&fakeDays{})
	tt := ui.NewTester(m.view, 720, 420)
	settle(t, tt, m, func() bool { return m.day.Peek() != nil })

	for _, want := range []bool{true, false} {
		if err := tt.Click("Capture Screen"); err != nil {
			t.Fatal(err)
		}
		if capturePaused.Load() != want || m.paused.Peek() != want {
			t.Errorf("paused %v, shown %v; want %v", capturePaused.Load(), m.paused.Peek(), want)
		}
	}

	// It does nothing while macOS keeps Relapse from capturing.
	m.screenRecording.Set(false)
	tt.Frame()
	if err := tt.Click("Capture Screen"); err != nil {
		t.Fatal(err)
	}
	if capturePaused.Load() {
		t.Error("paused without the Screen Recording permission")
	}

	for _, label := range []string{"Capture Screen", "Follow Captures (⌘F)"} {
		if r, ok := tt.Find(label); !ok || r.X+r.W > 720 {
			t.Errorf("%s at %v, want it inside the window", label, r)
		}
	}
}

// TestSummaryToggle hides and shows a capture's summary with the
// button beside its time.
func TestSummaryToggle(t *testing.T) {
	m := newMainUI(&fakeDays{})
	tt := ui.NewTester(m.view, 1200, 700)
	settle(t, tt, m, func() bool { return m.day.Peek() != nil })
	if _, ok := tt.Find("Toggle Summary"); ok {
		t.Error("a summary button without a summary")
	}
	m.viewer.summary.Set(&captureSummary{Description: "Review pull request fixing GST rounding", Project: "invoice-api"})
	tt.Frame()
	for _, shown := range []bool{true, false, true} {
		if got := tt.HasText("Review pull request fixing GST rounding"); got != shown {
			t.Fatalf("summary shown %v, want %v", got, shown)
		}
		if tt.Checked("Toggle Summary") != shown {
			t.Errorf("button checked %v, want %v", !shown, shown)
		}
		if err := tt.Click("Toggle Summary"); err != nil {
			t.Fatal(err)
		}
	}
}
