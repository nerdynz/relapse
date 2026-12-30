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

// browserAccess asks the browser in front for its tab, with AppleScript,
// when macOS allows it: the user allows each browser in System Settings.
// It keeps the last page read, which Settings shows, so the user sees
// exactly what is kept.
type browserAccess struct {
	browsers applescript.Browsers

	mu     sync.Mutex
	last   applescript.Page
	lastAt time.Time

	installedOnce sync.Once
	installedList []applescript.Browser
}

// installed is the browsers Relapse knows on this Mac, looked up once.
func (a *browserAccess) installed() []applescript.Browser {
	a.installedOnce.Do(func() { a.installedList = a.browsers.Installed() })
	return a.installedList
}

// allowed is the bundle IDs of the installed browsers macOS lets Relapse
// ask, without asking the user anything.
func (a *browserAccess) allowed() []string {
	var ids []string
	for _, b := range a.installed() {
		if a.browsers.Permission(b.BundleID, false) == applescript.Granted {
			ids = append(ids, b.BundleID)
		}
	}
	return ids
}

// front returns the tab in front, if the app in front is a browser macOS
// lets Relapse ask; else ok is false, without asking anything.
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

// browsersUI is the Settings section on reading the address of the tab in
// front: the user allows each browser in System Settings.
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

// askAll has macOS ask the user about each open browser not yet answered,
// then opens the page of System Settings where the user allows the rest. It waits on the user: call it off the main thread.
func (a *browserAccess) askAll() {
	for _, b := range a.installed() {
		if a.browsers.Permission(b.BundleID, false) == applescript.NotAsked {
			logrus.Infof("URL permission for %s: %v", b.BundleID, a.browsers.Permission(b.BundleID, true))
		}
	}
	openBrowserSettings()
}

// openBrowserSettings opens the page of Privacy & Security where the user
// allows or stops Relapse sending each browser Apple Events: from macOS 27,
// System & App Protection Override, where Relapse lists the apps it may
// control; before, Automation.
func openBrowserSettings() {
	if accessibilityName() != "Accessibility" {
		openAccessibilitySettings()
		return
	}
	if err := mygo.Shell.OpenExternal("x-apple.systempreferences:com.apple.preference.security?Privacy_Automation"); err != nil {
		logrus.Error("open System Settings: ", err)
	}
}
