package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerdynz/relapse/modules/apple"
	"github.com/sirupsen/logrus"
)

// Settings is saved as JSON. Missing keys keep their defaults.
type Settings struct {
	KeepDays  int      `json:"RetainForXDays"`
	Excluded  []string `json:"Rejections"` // app names
	ReadText  bool     // OCR
	Summaries bool     // Apple Intelligence
	// ExcludedDomains are user-added (subdomains included).
	// RemovedDefaultDomains are default banks the user removed.
	// See AllExcludedDomains.
	ExcludedDomains       []string
	RemovedDefaultDomains []string `json:",omitempty"`
	// Defaults is the defaultsVersion last merged in.
	Defaults int
	// ExclusionColor is "#rrggbb", or "" for defaultExclusionColor.
	ExclusionColor string `json:",omitempty"`
}

const defaultExclusionColor = "#ff1493"

func (s Settings) CoverColor() string {
	if _, err := ParseHexColor(s.ExclusionColor); err != nil {
		return defaultExclusionColor
	}
	return s.ExclusionColor
}

// defaultsVersion: bump when defaultExcluded grows so it's merged in once.
// Banks aren't merged, see defaultBanks.
const defaultsVersion = 1

// defaultExcluded is password managers and macOS password prompts.
var defaultExcluded = []string{
	"1Password", "1Password 7", "Bitwarden", "Dashlane", "Enpass", "KeePassXC",
	"KeePassium", "Keeper Password Manager", "Keychain Access", "LastPass",
	"MacPass", "NordPass", "Passwords", "Proton Pass", "RoboForm", "Strongbox",
	"SecurityAgent",
}

func defaultSettings() Settings {
	return Settings{
		KeepDays: 30,
		ReadText: true,
		Excluded: slices.Clone(defaultExcluded),
		Defaults: defaultsVersion,
	}
}

// settingsStore is goroutine safe and saves to path on change ("" = memory
// only).
type settingsStore struct {
	path string
	mu   sync.Mutex
	s    Settings
}

func loadSettings(path string) *settingsStore {
	st := &settingsStore{path: path, s: defaultSettings()}
	if b, err := os.ReadFile(path); err == nil {
		// Old files have no Defaults key.
		st.s.Defaults = 0
		if err := json.Unmarshal(b, &st.s); err != nil {
			logrus.Error("read settings: ", err)
		}
	}
	st.Update(func(s *Settings) {
		// Only once, so apps the user re-enabled stay enabled.
		if s.Defaults < 1 {
			s.Excluded = addMissing(s.Excluded, defaultExcluded)
		}
		s.Defaults = max(s.Defaults, defaultsVersion)
		// An earlier build copied the default banks into the user's list.
		banks := defaultBankDomains()
		s.ExcludedDomains = slices.DeleteFunc(s.ExcludedDomains, func(d string) bool { return slices.Contains(banks, d) })
	})
	return st
}

// AllExcludedDomains is the user's domains plus the default banks they kept.
func (s Settings) AllExcludedDomains() []string {
	all := slices.Clone(s.ExcludedDomains)
	for _, d := range defaultBankDomains() {
		if !slices.Contains(s.RemovedDefaultDomains, d) && !slices.Contains(all, d) {
			all = append(all, d)
		}
	}
	return all
}

func addMissing(list, more []string) []string {
	for _, x := range more {
		if !slices.Contains(list, x) {
			list = append(list, x)
		}
	}
	return list
}

// newSettings is an in-memory store for tests.
func newSettings(s Settings) *settingsStore { return &settingsStore{s: s} }

// Get returns a copy. A nil store returns the defaults.
func (st *settingsStore) Get() Settings {
	if st == nil {
		return defaultSettings()
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	s := st.s
	s.Excluded = slices.Clone(s.Excluded)
	s.ExcludedDomains = slices.Clone(s.ExcludedDomains)
	s.RemovedDefaultDomains = slices.Clone(s.RemovedDefaultDomains)
	return s
}

// Update applies change and saves. Returns false if nothing changed.
func (st *settingsStore) Update(change func(*Settings)) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	s := st.s
	s.Excluded = slices.Clone(s.Excluded)
	s.ExcludedDomains = slices.Clone(s.ExcludedDomains)
	s.RemovedDefaultDomains = slices.Clone(s.RemovedDefaultDomains)
	change(&s)
	if reflect.DeepEqual(s, st.s) {
		return false
	}
	st.s = s
	if st.path != "" {
		if err := writeFileAtomic(st.path, s); err != nil {
			logrus.Error("save settings: ", err)
		}
	}
	return true
}

// writeFileAtomic writes v as JSON via a temp file and rename.
func writeFileAtomic(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// settingsUI is the Settings window. Controls save immediately.
type settingsUI struct {
	srv *server
	// apps is every app ever captured. Valid once loaded is true.
	apps   []string
	loaded *ui.Signal[bool]
}

func newSettingsUI(srv *server) *settingsUI {
	return &settingsUI{srv: srv, loaded: ui.NewSignal(false)}
}

var (
	settingsPage = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Padding(20), s.Gap(18))
	heading      = s.Of(s.FontSize(13), s.FontWeight(s.Semibold))
	hint         = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	appList      = s.Of(s.Height(320), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	sectionCard  = s.Of(s.Background(s.Palette.Surface), s.Radius(10), s.Padding(16), s.Gap(16),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	sectionTitle = s.Of(s.FontSize(16), s.FontWeight(s.Semibold))
	settingRow   = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12))
	appRow       = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Padding(6, 12), s.Gap(8),
		s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0))
)

func section(title string, body func()) {
	ui.Column().Style(sectionCard).Children(func() {
		ui.Text(title).Style(sectionTitle)
		body()
	})
}

func (st *settingsUI) view() {
	c := ui.Current()
	go func() {
		apps, err := st.srv.capturedApps()
		if err != nil {
			logrus.Error("load captured apps: ", err)
		}
		c.Post(func() {
			st.apps = apps
			st.loaded.Set(true)
		})
	}()

	set := st.srv.settings.Get()
	ui.Column().Style(settingsPage).Children(func() {
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
				if st.srv.loginItem != nil {
					section("General", func() { st.openAtLogin(st.srv.loginItem) })
				}
				section("Captures", func() {
					st.keeping(set)
					st.coverColor(set)
					st.apps_(set)
				})
				section("Reading", func() { st.reading(set) })
				section("Browsers", func() {
					st.browsersUI()
					st.domainsUI()
				})
			})
		})
	})
}

// openAtLogin is off by default (App Review requirement). macOS owns the
// state and it can change in System Settings, so poll it.
func (st *settingsUI) openAtLogin(item apple.LoginItem) {
	status := ui.NewSignal(item.Status())
	on := ui.NewSignal(status.Peek() != apple.LoginOff)
	ui.Watch(on.Get, func(want, _ bool) {
		if want == (status.Peek() != apple.LoginOff) {
			return // synced from macOS, not a user change
		}
		if err := item.SetEnabled(want); err != nil {
			logrus.Error("open at login: ", err)
		}
		status.Set(item.Status())
		on.Set(status.Peek() != apple.LoginOff)
	})
	c := ui.Current()
	var cancel func()
	var poll func()
	poll = func() {
		status.Set(item.Status())
		on.Set(status.Peek() != apple.LoginOff)
		cancel = c.After(2*time.Second, poll)
	}
	cancel = c.After(2*time.Second, poll)
	ui.OnCleanup(func() { cancel() })

	ui.Row().Style(settingRow).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text("Open at login").Style(heading)
			ui.Text(func() string {
				if status.Get() == apple.LoginNeedsApproval {
					return "Allow Relapse in System Settings, Login Items, so it opens when you log in."
				}
				return "Open Relapse when you log in, so no part of your day is missed."
			}).Style(hint)
		})
		ui.Show(func() bool { return status.Get() == apple.LoginNeedsApproval }, func() {
			ui.Button("Open Login Items…").OnClick(item.OpenSettings)
		})
		ui.Switch(on, "").Label("Open at login")
	})
}

func (st *settingsUI) keeping(set Settings) {
	days := ui.NewSignal(float64(set.KeepDays))
	ui.Watch(days.Get, func(v, _ float64) {
		st.srv.updateSettings(func(s *Settings) { s.KeepDays = int(v) })
	})
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("Keep captures for").Style(heading)
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.NumberInput(days, 6, 91, 1).Label("Days to keep captures").Style(s.Width(110))
			ui.Text("days")
		})
	})
}

func (st *settingsUI) coverColor(set Settings) {
	color := ui.NewSignal(s.Hex(set.CoverColor()))
	ui.Watch(color.Get, func(c, _ s.Color) {
		// Drop alpha so the cover is always opaque.
		hex := fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
		st.srv.updateSettings(func(s *Settings) { s.ExclusionColor = hex })
	})
	ui.Row().Style(settingRow).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text("Exclusion color").Style(heading)
			ui.Text("Excluded apps and sites are covered in this color.").Style(hint)
		})
		ui.ColorWell(color).Label("Exclusion color")
	})
}

func (st *settingsUI) apps_(set Settings) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("Capture these apps").Style(heading)
		ui.Text("Windows of an app turned off are covered over in captures. Password managers and macOS's password prompts are off by default.").Style(hint)
		ui.Text(filterNote).Style(hint)
		ui.ScrollView().Style(appList).Children(func() {
			ui.Show(func() bool { return !st.loaded.Get() }, func() { ui.Spinner() }, func() {
				st.appRows(st.apps, set.Excluded)
			})
		})
	})
}

func (st *settingsUI) appRows(apps, excluded []string) {
	if len(apps) == 0 {
		ui.Text("No apps captured yet.").Style(hint, s.Padding(12))
	}
	for _, name := range apps {
		on := ui.NewSignal(!slices.Contains(excluded, name))
		ui.Watch(on.Get, func(capturing, _ bool) {
			st.srv.updateSettings(func(s *Settings) {
				s.Excluded = slices.DeleteFunc(s.Excluded, func(x string) bool { return x == name })
				if !capturing {
					s.Excluded = append(s.Excluded, name)
				}
			})
		})
		ui.Row().Style(appRow).Children(func() {
			ui.Text(name).Style(s.Grow(1), s.NoWrap(true))
			ui.Switch(on, "").Label("Capture " + name)
		})
	}
}

func (st *settingsUI) reading(set Settings) {
	text := ui.NewSignal(textReading && set.ReadText)
	summaries := ui.NewSignal(st.srv.model != nil && set.Summaries)
	ui.Watch(text.Get, func(on, _ bool) {
		if textReading {
			st.srv.updateSettings(func(s *Settings) { s.ReadText = on })
		}
	})
	ui.Watch(summaries.Get, func(on, _ bool) {
		if st.srv.model != nil {
			st.srv.updateSettings(func(s *Settings) { s.Summaries = on })
		}
	})

	// why returns the reason summaries can't be enabled, or "". Polled, since
	// macOS doesn't notify on System Settings changes.
	why := func() string {
		switch {
		case runtime.GOOS != "darwin":
			return "Needs macOS."
		case st.srv.model == nil:
			return "Needs macOS 26 on a Mac with Apple silicon."
		case !text.Peek():
			// Peek, not Get: Get would rebuild the section (and the switch)
			// on every toggle. The Watch below handles updates.
			return "Needs reading text in captures."
		}
		switch err := st.srv.model.Ready(); {
		case err == nil:
			return ""
		case errors.Is(err, apple.ErrNotEnabled):
			return "Turn on Apple Intelligence in System Settings first."
		case errors.Is(err, apple.ErrNotReady):
			return "Apple Intelligence is still downloading its model."
		default:
			return "Apple Intelligence is not available on this Mac."
		}
	}
	blocked := ui.NewSignal(why())
	var allowed *ui.Signal[bool]
	if st.srv.focus != nil {
		allowed = ui.NewSignal(st.srv.focus.Trusted(false))
	}
	c := ui.Current()
	var cancel func()
	var poll func()
	poll = func() {
		blocked.Set(why())
		if allowed != nil {
			allowed.Set(st.srv.focus.Trusted(false))
		}
		cancel = c.After(2*time.Second, poll)
	}
	cancel = c.After(2*time.Second, poll)
	ui.OnCleanup(func() { cancel() })
	ui.Watch(text.Get, func(bool, bool) { blocked.Set(why()) })

	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Row().Style(settingRow).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				ui.Text("Read text in captures").Style(heading)
				ui.Text(func() string {
					if !textReading {
						return "Needs macOS."
					}
					return "Select and copy text in captures. Read on this Mac, with Apple's Vision."
				}).Style(hint)
			})
			ui.Switch(text, "").Label("Read text in captures").Disabled(!textReading)
		})
		ui.Row().Style(settingRow).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				ui.Text("Write summaries").Style(heading)
				ui.Text(func() string {
					if b := blocked.Get(); b != "" {
						return b
					}
					return "Apple Intelligence summarises each quarter hour: the task, project and ticket, for Day at a Glance. On this Mac."
				}).Style(hint)
			})
			ui.Switch(summaries, "").Label("Write summaries").
				Disabled(func() bool { return blocked.Get() != "" && !summaries.Get() })
		})
		if allowed != nil {
			ui.Show(summaries.Get, func() {
				ui.Row().Style(settingRow).Children(func() {
					ui.Text(func() string {
						if allowed.Get() {
							return "✓ Summaries can see the address of the web page you're on and the file you have open, not just the window title."
						}
						return "Summaries only see window titles. Allow " + accessibilityName() + " so they can also see the address of the web page you're on and the file you have open."
					}).Style(hint, s.Grow(1))
					ui.Show(func() bool { return !allowed.Get() }, func() {
						ui.Button("Allow…").OnClick(func() {
							logrus.Info("asking for Accessibility")
							go st.srv.askAccessibility("Accessibility")
						})
					})
				})
			})
		}
	})
}
