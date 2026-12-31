package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nerdynz/relapse/modules/apple"
)

// fakeModel returns a summary naming the app, or the configured error.
type fakeModel struct {
	ready   error
	errs    map[string]error
	periods []apple.Period
}

func (f *fakeModel) Ready() error { return f.ready }

func (f *fakeModel) Summarize(context.Context, apple.Shown) (apple.Summary, error) {
	panic("captures aren't summarised")
}

func (f *fakeModel) SummarizePeriod(_ context.Context, in apple.Period) (apple.Summary, error) {
	f.periods = append(f.periods, in)
	if err := f.errs[in.Windows[0].App]; err != nil {
		return apple.Summary{}, err
	}
	return apple.Summary{Project: "p-" + in.Windows[0].App, Activity: apple.Coding, Description: "Period in " + in.Windows[0].App}, nil
}

func TestUntilNextPeriod(t *testing.T) {
	for _, c := range []struct {
		now  string
		want time.Duration
	}{
		{"2026-12-27T10:00:00+13:00", 16 * time.Minute},
		{"2026-12-27T10:14:30+13:00", 90 * time.Second},
		{"2026-12-27T10:15:30+13:00", 15*time.Minute + 30*time.Second},
		{"2026-12-27T10:59:00+05:45", 2 * time.Minute},
	} {
		now, _ := time.Parse(time.RFC3339, c.now)
		if got := untilNextPeriod(now); got != c.want {
			t.Errorf("at %s: %s, want %s", c.now, got, c.want)
		}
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

// TestSettingsReading: summaries start off, OCR starts on.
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
	// Use the switches: tt.Checked and tt.Click match the headings, which have
	// the same text.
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
	// Summaries need OCR: with it off, summaries can't be enabled.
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

// TestOldEntriesTable migrates the old capture_entry table.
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
	var got string
	if err := db.Get(&got, `SELECT description FROM capture_summary WHERE fullpath = 'a.webp'`); err != nil || got != "Review pull request" {
		t.Errorf("summary %q, %v; want the one kept as an entry", got, err)
	}
	if db, err := openDB(path); err != nil {
		t.Errorf("opened again: %v", err)
	} else {
		db.Close()
	}
}
