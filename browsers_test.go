package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nerdynz/relapse/modules/apple"
	"github.com/nerdynz/relapse/modules/applescript"
)

// fakeBrowsers answers for Chrome in front, as the real module does: only
// when it is allowed. Chrome is allowed unless denied.
type fakeBrowsers struct {
	front  applescript.Page
	err    error
	asked  int
	denied bool
}

func (f *fakeBrowsers) Installed() []applescript.Browser {
	return []applescript.Browser{{BundleID: "com.google.Chrome", Name: "Google Chrome"}}
}

func (f *fakeBrowsers) Permission(string, bool) applescript.Permission {
	if f.denied {
		return applescript.Denied
	}
	return applescript.Granted
}

func (f *fakeBrowsers) Front(allowed []string) (applescript.Page, error) {
	f.asked++
	if !slices.Contains(allowed, f.front.BundleID) {
		return applescript.Page{}, applescript.ErrNotAllowed
	}
	return f.front, f.err
}

func TestFrontWindowBrowser(t *testing.T) {
	chrome := applescript.Page{BundleID: "com.google.Chrome", App: "Google Chrome", Title: "PR #12", URL: "https://github.com/acme/api/pull/12"}
	w := &ScreenWindow{AppName: "Google Chrome", Title: "Chrome"}
	for _, c := range []struct {
		name            string
		allowed         bool
		page            applescript.Page
		err             error
		w               *ScreenWindow
		title, location string
		asked           int
	}{
		{"not allowed: never asked", false, chrome, nil, w, "Chrome", "", 0},
		{"allowed", true, chrome, nil, w, "PR #12", "https://github.com/acme/api/pull/12", 1},
		{"private window", true, chrome, applescript.ErrPrivate, w, "Chrome", "", 1},
		{"another app in front", true, chrome, nil, &ScreenWindow{AppName: "Zed", Title: "x"}, "x", "", 1},
		{"turned off in Settings", true, chrome, nil, &ScreenWindow{AppName: "1Password", Title: "Vault"}, "", "", 0},
	} {
		fake := &fakeBrowsers{front: c.page, err: c.err, denied: !c.allowed}
		settings := newSettings(Settings{Summaries: true, Excluded: []string{"1Password"}})
		srv := &server{settings: settings, browsers: &browserAccess{browsers: fake}}
		if title, location := srv.frontWindow(c.w); title != c.title || location != c.location {
			t.Errorf("%s: %q, %q; want %q, %q", c.name, title, location, c.title, c.location)
		}
		if fake.asked != c.asked {
			t.Errorf("%s: asked the browser %d times, want %d", c.name, fake.asked, c.asked)
		}
	}
}

func TestCleanDomain(t *testing.T) {
	for in, want := range map[string]string{
		"anz.co.nz":                          "anz.co.nz",
		"  ANZ.co.nz ":                       "anz.co.nz",
		"https://www.anz.co.nz/personal?x=1": "anz.co.nz",
		"digital.anz.co.nz:443/login":        "digital.anz.co.nz",
		"localhost":                          "",
		"two words.com":                      "",
		"":                                   "",
	} {
		if got := cleanDomain(in); got != want {
			t.Errorf("cleanDomain(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExcludedDomain(t *testing.T) {
	domains := []string{"anz.co.nz"}
	for addr, want := range map[string]string{
		"https://digital.anz.co.nz/preauth/web/service/login": "anz.co.nz",
		"https://anz.co.nz/":          "anz.co.nz",
		"https://notanz.co.nz/":       "",
		"https://anz.co.nz.evil.com/": "",
		"https://github.com/acme":     "",
		"":                            "",
	} {
		if got := excludedDomain(addr, domains); got != want {
			t.Errorf("excludedDomain(%q) = %q, want %q", addr, got, want)
		}
	}
}

// TestExcludedPage greys out, and keeps nothing of, a page on an excluded site
// in the browser in front, and only when macOS allows that browser.
func TestExcludedPage(t *testing.T) {
	bank := applescript.Page{BundleID: "com.google.Chrome", App: "Google Chrome", Title: "ANZ Internet Banking", URL: "https://digital.anz.co.nz/preauth/web/service/login"}
	w := &ScreenWindow{AppName: "Google Chrome", Title: "ANZ Internet Banking"}
	for _, c := range []struct {
		name    string
		allowed bool
		w       *ScreenWindow
		want    string
	}{
		{"browser allowed", true, w, "anz.co.nz"},
		{"browser not allowed: cannot tell", false, w, ""},
		{"another app in front", true, &ScreenWindow{AppName: "Zed"}, ""},
	} {
		settings := newSettings(Settings{Summaries: true, ExcludedDomains: []string{"anz.co.nz"}})
		srv := &server{settings: settings, browsers: &browserAccess{browsers: &fakeBrowsers{front: bank, denied: !c.allowed}}}
		if got := srv.excludedPage(c.w); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// Nothing of the page is kept: no title, no address.
	settings := newSettings(Settings{Summaries: true, ExcludedDomains: []string{"anz.co.nz"}})
	srv := &server{settings: settings, browsers: &browserAccess{browsers: &fakeBrowsers{front: bank}}}
	if title, location := srv.frontWindow(w); title != "" || location != "" {
		t.Errorf("kept %q, %q of an excluded page", title, location)
	}
}

// TestBankDomainsClean has each default bank as a user would add it.
func TestBankDomainsClean(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range defaultBankDomains() {
		if cleanDomain(d) != d {
			t.Errorf("%q is %q once cleaned", d, cleanDomain(d))
		}
		if seen[d] {
			t.Errorf("%q twice", d)
		}
		seen[d] = true
	}
}

// TestSettingsBankRemove removes a default bank in Settings, which stays
// removed, and restores it.
func TestSettingsBankRemove(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	path := filepath.Join(t.TempDir(), "settings.json")
	srv := &server{db: db, settings: loadSettings(path)}
	tt := ui.NewTester(newSettingsUI(srv).view, 520, 1600)
	click := func(role ui.AccessRole, name string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			if b, ok := tt.AccessByRole(role, name); ok {
				tt.Advance(time.Second)
				tt.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
				tt.Frame()
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %q in %q", name, tt.Texts())
			}
			time.Sleep(time.Millisecond)
			tt.Frame()
		}
	}
	if !tt.HasText("Banks: New Zealand") {
		t.Fatalf("no New Zealand banks in %q", tt.Texts())
	}
	click(ui.RoleButton, "Remove anz.co.nz")
	if got := loadSettings(path).Get(); !slices.Contains(got.RemovedDefaultDomains, "anz.co.nz") || slices.Contains(got.AllExcludedDomains(), "anz.co.nz") {
		t.Fatalf("removed bank saved as %+v", got.RemovedDefaultDomains)
	}
	if !tt.HasText("1 default banks removed.") {
		t.Errorf("no count of removed banks in %q", tt.Texts())
	}
	click(ui.RoleButton, "Restore")
	if got := loadSettings(path).Get(); len(got.RemovedDefaultDomains) != 0 {
		t.Errorf("restored, still removed: %v", got.RemovedDefaultDomains)
	}
}

// TestExcludedPageAccessibility excludes a site Accessibility knows the
// address of, when the browser cannot be asked, and keeps nothing of it.
func TestExcludedPageAccessibility(t *testing.T) {
	front := apple.Front{App: "Crest", Title: "ANZ Internet Banking", Location: "https://secure.anz.co.nz/IBCS/service/home"}
	w := &ScreenWindow{AppName: "Crest", Title: "ANZ Internet Banking"}
	srv := &server{settings: newSettings(Settings{Summaries: true}), focus: &fakeFocus{trusted: true, front: front}}
	if got := srv.excludedPage(w); got != "anz.co.nz" {
		t.Errorf("excluded %q, want anz.co.nz", got)
	}
	if title, location := srv.frontWindow(w); title != "" || location != "" {
		t.Errorf("kept %q, %q of an excluded page", title, location)
	}
	srv.focus = &fakeFocus{front: front} // Accessibility not allowed
	if got := srv.excludedPage(w); got != "" {
		t.Errorf("excluded %q without Accessibility", got)
	}
}

// TestExcludedWindowsBehind covers a browser window on an excluded site that
// is not in front, found by where it is, and leaves the others.
func TestExcludedWindowsBehind(t *testing.T) {
	zed := &ScreenWindow{AppName: "Zed", Bounds: ScreenWindowBounds{X: 0, Y: 0, Width: 800, Height: 600}}
	bank := &ScreenWindow{AppName: "Crest", Bounds: ScreenWindowBounds{X: 400, Y: 100, Width: 1200, Height: 900}}
	docs := &ScreenWindow{AppName: "Crest", Bounds: ScreenWindowBounds{X: 50, Y: 50, Width: 1000, Height: 700}}
	focus := &fakeFocus{trusted: true, front: apple.Front{App: "Zed"}, windows: []fakeWindow{
		{"Crest", apple.AppWindow{Location: "https://secure.anz.co.nz/IBCS/service/home", X: 401, Y: 100, Width: 1200, Height: 899}},
		{"Crest", apple.AppWindow{Location: "https://go.dev/doc/", X: 50, Y: 50, Width: 1000, Height: 700}},
	}}
	srv := &server{settings: newSettings(Settings{}), focus: focus}
	got := srv.excludedWindows([]*ScreenWindow{zed, bank, docs})
	if len(got) != 1 || got[bank] != "anz.co.nz" {
		t.Errorf("excluded %v, want only the bank window", got)
	}
	focus.trusted = false
	if got := srv.excludedWindows([]*ScreenWindow{zed, bank, docs}); len(got) != 0 {
		t.Errorf("excluded %v without Accessibility", got)
	}
}

// TestURLAccessProblem warns while neither Accessibility nor a browser's
// permission lets Relapse read web addresses.
func TestURLAccessProblem(t *testing.T) {
	settings := newSettings(Settings{})
	srv := &server{settings: settings, focus: &fakeFocus{}}
	if srv.urlAccessProblem() == "" {
		t.Error("no warning without Accessibility or a browser")
	}
	srv.focus = &fakeFocus{trusted: true}
	if p := srv.urlAccessProblem(); p != "" {
		t.Errorf("warning with Accessibility: %q", p)
	}
	srv.focus = &fakeFocus{}
	srv.browsers = &browserAccess{browsers: &fakeBrowsers{}} // Permission: Granted
	if p := srv.urlAccessProblem(); p != "" {
		t.Errorf("warning with the browser allowed: %q", p)
	}
	if p := (&server{settings: settings}).urlAccessProblem(); p != "" {
		t.Errorf("warning where Relapse never could read addresses: %q", p)
	}
}

// TestAskAgain asks once a click, and says what to do next.
func TestAskAgain(t *testing.T) {
	asked := 0
	tt := ui.NewTester(func() {
		urlAccessWarning(urlAccessCheck(func() string { return "problem" }), func() { asked++ }, nil)
	}, 900, 200)
	deadline := time.Now().Add(2 * time.Second)
	for tt.Click("Ask Again") != nil {
		if time.Now().After(deadline) {
			t.Fatal("no Ask Again button")
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	if asked != 1 {
		t.Errorf("asked %d times, want 1", asked)
	}
}
