package main

import (
	"errors"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerdynz/relapse/modules/applescript"
	"github.com/sirupsen/logrus"
)

// browserAccess gets the front tab via AppleScript where the user has
// allowed it. Keeps the last page read so Settings can show exactly what's
// stored.
type browserAccess struct {
	browsers applescript.Browsers

	mu     sync.Mutex
	last   applescript.Page
	lastAt time.Time

	installedOnce sync.Once
	installedList []applescript.Browser
}

// installed is cached after the first call.
func (a *browserAccess) installed() []applescript.Browser {
	a.installedOnce.Do(func() { a.installedList = a.browsers.Installed() })
	return a.installedList
}

// allowed returns installed browsers with permission, without prompting.
func (a *browserAccess) allowed() []string {
	var ids []string
	for _, b := range a.installed() {
		if a.browsers.Permission(b.BundleID, false) == applescript.Granted {
			ids = append(ids, b.BundleID)
		}
	}
	return ids
}

// front returns the front tab if the front app is an allowed browser.
// Never prompts.
func (a *browserAccess) front() (page applescript.Page, ok bool) {
	allowed := a.allowed()
	if len(allowed) == 0 {
		return page, false
	}
	page, err := a.browsers.Front(allowed)
	switch {
	case errors.Is(err, applescript.ErrNotAllowed), errors.Is(err, applescript.ErrPrivate):
		return page, false
	case err != nil:
		logrus.Warn("ask browser for its tab: ", err)
		return page, false
	}
	a.mu.Lock()
	a.last, a.lastAt = page, time.Now()
	a.mu.Unlock()
	return page, true
}

func (a *browserAccess) lastRead() (applescript.Page, time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.last, a.lastAt
}

func (st *settingsUI) browsersUI() {
	a := st.srv.browsers
	if a == nil || len(a.installed()) == 0 {
		return
	}
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("Web addresses").Style(heading)
		ui.Row().Style(settingRow).Children(func() {
			ui.Text("Allow access to each browser app for tracking the current URL at time of capture. "+
				"It is read-only, and used for summaries and to exclude websites.").Style(hint, s.Grow(1))
			ui.Button("Add Browsers…").OnClick(func() { go a.askAll() })
		})
		last := ui.NewSignal("")
		c := ui.Current()
		var cancel func()
		var poll func()
		poll = func() {
			if p, at := a.lastRead(); !at.IsZero() {
				addr := p.URL
				if addr == "" {
					addr = "no address"
				}
				last.Set("Last read, at " + at.Format("15:04:05") + ": " + p.App + ", " + addr)
			}
			cancel = c.After(2*time.Second, poll)
		}
		poll()
		ui.OnCleanup(func() { cancel() })
		ui.Show(func() bool { return last.Get() != "" }, func() {
			ui.Text(last.Get).Style(hint)
		})
	})
}

// askAll prompts for each open browser not yet asked, then opens System
// Settings for the rest. Blocks on the user, so call off the main thread.
func (a *browserAccess) askAll() {
	for _, b := range a.installed() {
		if a.browsers.Permission(b.BundleID, false) == applescript.NotAsked {
			logrus.Infof("URL permission for %s: %v", b.BundleID, a.browsers.Permission(b.BundleID, true))
		}
	}
	openBrowserSettings()
}

// openBrowserSettings opens Automation (or System & App Protection Override
// on macOS 27+).
func openBrowserSettings() {
	if accessibilityName() != "Accessibility" {
		openAccessibilitySettings()
		return
	}
	if err := mygo.Shell.OpenExternal("x-apple.systempreferences:com.apple.preference.security?Privacy_Automation"); err != nil {
		logrus.Error("open System Settings: ", err)
	}
}
