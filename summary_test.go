package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nerdynz/relapse/modules/apple"
)

// fakeModel writes a summary naming the app, or returns the error given for
// it.
type fakeModel struct {
	ready   error
	errs    map[string]error
	shown   []apple.Shown
	periods []apple.Period
}

func (f *fakeModel) Ready() error { return f.ready }

func (f *fakeModel) Summarize(_ context.Context, in apple.Shown) (apple.Summary, error) {
	f.shown = append(f.shown, in)
	if err := f.errs[in.App]; err != nil {
		return apple.Summary{}, err
	}
	e := apple.Summary{Project: "p-" + in.App, Activity: apple.Coding, Description: "Work in " + in.App}
	if in.Image != "" {
		e.Hint = "Screen of " + in.App
	}
	return e, nil
}

func (f *fakeModel) SummarizePeriod(_ context.Context, in apple.Period) (apple.Summary, error) {
	f.periods = append(f.periods, in)
	if err := f.errs[in.Windows[0].App]; err != nil {
		return apple.Summary{}, err
	}
	return apple.Summary{Project: "p-" + in.Windows[0].App, Activity: apple.Coding, Description: "Period in " + in.Windows[0].App}, nil
}

func TestWriteSummaries(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv := &server{db: db, settings: newSettings(Settings{Excluded: []string{"1Password"}, ReadText: true})}
	ctx := context.Background()
	if err := srv.writeSummary(ctx, &fakeModel{}); !errors.Is(err, errSummariesOff) {
		t.Errorf("with summaries off by default: %v, want errSummariesOff", err)
	}
	srv.settings.Update(func(s *Settings) { s.Summaries = true })
	for _, c := range []struct{ dt, path, app, title, location string }{
		{"2026-12-27T10:00:00+13:00", "a.webp", "Zed", "tax.go — invoice-api", "/src/invoice-api/tax.go"},
		{"2026-12-27T10:00:30+13:00", "b.webp", "1Password", "Vault", ""},
		{"2026-12-27T10:01:00+13:00", "c.webp", "Mail", "Offsite", ""},
		// Unchanged since: the same file, and its summary.
		{"2026-12-27T10:01:30+13:00", "c.webp", "Mail", "Offsite", ""},
		{"2026-12-27T10:02:00+13:00", "unread.webp", "Zed", "", ""},
	} {
		db.MustExec(`INSERT INTO capture (row_num, dt, fullpath, app_name, window_title, location) VALUES (0, ?, ?, ?, ?, ?)`,
			c.dt, c.path, c.app, c.title, c.location)
	}
	for _, path := range []string{"a.webp", "b.webp", "c.webp"} {
		db.MustExec(`INSERT INTO capture_text (fullpath, text) VALUES (?, 'screen text')`, path)
	}

	model := &fakeModel{ready: apple.ErrNotReady}
	if err := srv.writeSummary(ctx, model); !errors.Is(err, apple.ErrNotReady) {
		t.Errorf("before the model is ready: %v, want ErrNotReady", err)
	}

	model = &fakeModel{errs: map[string]error{"Mail": apple.ErrDeclined}}
	var written []string
	srv.onSummary = func(path string) { written = append(written, path) }
	for range 5 {
		if err := srv.writeSummary(ctx, model); errors.Is(err, errNoSummaryToWrite) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	// The newest first; none asked of an app turned off.
	if len(model.shown) != 2 || model.shown[0].App != "Mail" || model.shown[1].App != "Zed" {
		t.Fatalf("asked of %+v, want Mail then Zed", model.shown)
	}
	if s := model.shown[1]; s.Title != "tax.go — invoice-api" || s.Location != "/src/invoice-api/tax.go" || s.Text != "screen text" || s.Image != "a.webp" {
		t.Errorf("shown %+v, want the window title, location, text and image", s)
	}
	if len(written) != 3 {
		t.Errorf("told of %v, want the 3 captures read", written)
	}
	for path, want := range map[string]captureSummary{
		"a.webp": {Project: "p-Zed", Activity: "coding", Description: "Work in Zed", Hint: "Screen of Zed"},
		"b.webp": {Status: "excluded"},
		"c.webp": {Status: "declined"},
	} {
		if got, err := srv.LoadCaptureSummary(ctx, path); err != nil || got == nil || *got != want {
			t.Errorf("summary of %s: %+v, %v; want %+v", path, got, err, want)
		}
	}
	if got, err := srv.LoadCaptureSummary(ctx, "unread.webp"); got != nil || err != nil {
		t.Errorf("summary of a capture not read: %+v, %v; want none", got, err)
	}

	// Busy is tried again later: nothing is kept.
	db.MustExec(`INSERT INTO capture (row_num, dt, fullpath, app_name) VALUES (0, '2026-12-27T10:03:00+13:00', 'd.webp', 'Safari')`)
	db.MustExec(`INSERT INTO capture_text (fullpath, text) VALUES ('d.webp', 'x')`)
	model.errs["Safari"] = apple.ErrBusy
	if err := srv.writeSummary(ctx, model); !errors.Is(err, apple.ErrBusy) {
		t.Errorf("busy: %v", err)
	}
	if got, _ := srv.LoadCaptureSummary(ctx, "d.webp"); got != nil {
		t.Errorf("kept %+v while busy", got)
	}
}

type fakeFocus struct {
	trusted bool
	front   apple.Front
	windows []fakeWindow
}

type fakeWindow struct {
	app string
	apple.AppWindow
}

func (f *fakeFocus) Trusted(bool) bool           { return f.trusted }
func (f *fakeFocus) Front() (apple.Front, error) { return f.front, nil }
func (f *fakeFocus) Windows(app string) ([]apple.AppWindow, error) {
	var out []apple.AppWindow
	for _, w := range f.windows {
		if w.app == app {
			out = append(out, w.AppWindow)
		}
	}
	return out, nil
}

func TestFrontWindow(t *testing.T) {
	srv := &server{settings: newSettings(Settings{Excluded: []string{"1Password"}, Summaries: true})}
	zed := &ScreenWindow{AppName: "Zed", Title: "tax.go"}
	front := apple.Front{App: "Zed", Title: "tax.go — invoice-api", Location: "/src/tax.go"}
	for _, c := range []struct {
		name            string
		focus           apple.Focus
		w               *ScreenWindow
		title, location string
	}{
		{"no Accessibility", nil, zed, "tax.go", ""},
		{"not allowed", &fakeFocus{front: front}, zed, "tax.go", ""},
		{"allowed", &fakeFocus{trusted: true, front: front}, zed, "tax.go — invoice-api", "/src/tax.go"},
		{"another app in front", &fakeFocus{trusted: true, front: apple.Front{App: "Mail", Location: "x"}}, zed, "tax.go", ""},
		{"summaries off", &fakeFocus{trusted: true, front: front}, zed, "", ""},
		{"turned off", &fakeFocus{trusted: true, front: apple.Front{App: "1Password", Title: "Vault"}}, &ScreenWindow{AppName: "1Password", Title: "Vault"}, "", ""},
	} {
		srv.focus = c.focus
		srv.settings.Update(func(s *Settings) { s.Summaries = c.name != "summaries off" })
		if title, location := srv.frontWindow(c.w); title != c.title || location != c.location {
			t.Errorf("%s: %q, %q; want %q, %q", c.name, title, location, c.title, c.location)
		}
	}
}

// TestSettingsReading turns summaries on, which start off, and text
// reading off, which starts on.
func TestSettingsReading(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	path := filepath.Join(t.TempDir(), "settings.json")
	srv := &server{db: db, settings: loadSettings(path), model: &fakeModel{}}
	st := newSettingsUI(srv)
	tt := ui.NewTester(st.view, 760, 1400)
	deadline := time.Now().Add(2 * time.Second)
	for !tt.HasText("Write summaries") {
		if time.Now().After(deadline) {
			t.Fatalf("no settings in %q", tt.Texts())
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	saved := func() Settings { return loadSettings(path).Get() }
	switches := func() (text, summaries ui.AccessInfo) {
		text, _ = tt.AccessByRole(ui.RoleSwitch, "Read text in captures")
		summaries, _ = tt.AccessByRole(ui.RoleSwitch, "Write summaries")
		return
	}
	// By the switches: tt.Checked and tt.Click find the headings, of the
	// same text.
	click := func(name string) {
		t.Helper()
		sw, ok := tt.AccessByRole(ui.RoleSwitch, name)
		if !ok {
			t.Fatalf("no switch %q", name)
		}
		tt.Advance(time.Second) // apart, not a double click
		tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	}
	if text, summaries := switches(); !text.Checked || summaries.Checked || summaries.Disabled {
		t.Fatalf("switches: text on %v, summaries on %v, disabled %v; want on, off, enabled", text.Checked, summaries.Checked, summaries.Disabled)
	}
	click("Write summaries")
	if !saved().Summaries || !srv.writesSummaries() {
		t.Error("summaries turned on are not saved")
	}
	click("Read text in captures")
	if s := saved(); s.ReadText || !s.Summaries || srv.readsText() {
		t.Errorf("text reading turned off: saved %+v", s)
	}
	// Summaries need text: turned off, they cannot be turned on again.
	click("Write summaries")
	click("Write summaries")
	if saved().Summaries {
		t.Error("summaries turned on again without text")
	}
	if _, summaries := switches(); !summaries.Disabled {
		t.Error("summaries can be turned on without text")
	}
	if !tt.HasText("Needs reading text in captures.") {
		t.Errorf("no reason given in %q", tt.Texts())
	}
}

// TestOldEntriesTable keeps the summaries kept before they were called
// summaries, in capture_entry.
func TestOldEntriesTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	db.MustExec(`ALTER TABLE capture_summary RENAME TO capture_entry`)
	db.MustExec(`INSERT INTO capture_entry (fullpath, description) VALUES ('a.webp', 'Review pull request')`)
	db.Close()
	if db, err = openDB(path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv := &server{db: db}
	if got, err := srv.LoadCaptureSummary(context.Background(), "a.webp"); err != nil || got == nil || got.Description != "Review pull request" {
		t.Errorf("summary %+v, %v; want the one kept as an entry", got, err)
	}
	if db, err := openDB(path); err != nil {
		t.Errorf("opened again: %v", err)
	} else {
		db.Close()
	}
}
