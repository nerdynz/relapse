package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sirupsen/logrus"
)

// urlAccessProblem explains why we can't read URLs (needed for site
// exclusions), or "". Accessibility or browser permission is enough. Each
// new differently-signed build loses both.
func (srv *server) urlAccessProblem() string {
	if srv.focus == nil && srv.browsers == nil {
		return ""
	}
	if srv.focus != nil && srv.focus.Trusted(false) {
		return ""
	}
	if srv.browsers != nil {
		if len(srv.browsers.allowed()) > 0 {
			return ""
		}
	}
	return "Relapse can't read web addresses, so excluded websites, such as your bank, are not covered in captures."
}

// askURLAccess resets stale permissions from earlier builds and asks again.
func (srv *server) askURLAccess() {
	logrus.Info("asking again for URL access")
	go func() {
		srv.askAccessibility("Accessibility", "AppleEvents")
		if srv.browsers != nil {
			for _, b := range srv.browsers.installed() {
				// Blocks until the user answers.
				go func() {
					logrus.Infof("URL permission for %s: %v", b.BundleID, srv.browsers.browsers.Permission(b.BundleID, true))
				}()
			}
		}
	}()
}

// askAccessibility resets TCC for each service, asks for Accessibility and
// opens System Settings. macOS only prompts once, and not at all while an
// old build is listed, so we always open the page. Blocks on tccutil, so call
// off the main thread.
func (srv *server) askAccessibility(services ...string) {
	if id := bundleID(); id != "" {
		for _, service := range services {
			// May fail in the sandbox; asking again still helps.
			out, err := exec.Command("/usr/bin/tccutil", "reset", service, id).CombinedOutput()
			if err != nil {
				logrus.Warnf("reset %s permission for %s: %v %s", service, id, err, out)
			} else {
				logrus.Infof("reset %s permission for %s: %s", service, id, strings.TrimSpace(string(out)))
			}
		}
	} else {
		logrus.Warn("reset permissions: no bundle identifier")
	}
	if srv.focus != nil {
		logrus.Info("Accessibility trusted: ", srv.focus.Trusted(true))
	}
	openAccessibilitySettings()
}

// bundleID is "" when not running from a bundle.
func bundleID() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	plist, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "..", "Info.plist"))
	if err != nil {
		return ""
	}
	if m := regexp.MustCompile(`<key>CFBundleIdentifier</key>\s*<string>([^<]+)</string>`).FindSubmatch(plist); m != nil {
		return string(m[1])
	}
	return ""
}

// macOS 27 renamed Accessibility to System & App Protection Override.
func accessibilityName() string {
	v, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		return "Accessibility"
	}
	major, _, _ := strings.Cut(v, ".")
	if n, err := strconv.Atoi(major); err == nil && n >= 27 {
		return "System & App Protection Override"
	}
	return "Accessibility"
}

func openAccessibilitySettings() {
	if err := mygo.Shell.OpenExternal("x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"); err != nil {
		logrus.Error("open System Settings: ", err)
	}
}

// urlAccessCheck polls urlAccessProblem off the main thread, since macOS
// doesn't notify on permission changes.
func urlAccessCheck(check func() string) *ui.Signal[string] {
	problem := ui.NewSignal("")
	c := ui.Current()
	var cancel func()
	var poll func()
	poll = func() {
		go func() {
			p := check()
			c.Post(func() { problem.Set(p) })
		}()
		cancel = c.After(5*time.Second, poll)
	}
	poll()
	ui.OnCleanup(func() { cancel() })
	return problem
}

// urlAccessWarning is the banner shown while URLs can't be read.
func urlAccessWarning(problem *ui.Signal[string], ask func(), settings func()) {
	asked := ui.NewSignal(false)
	ui.Show(func() bool { return problem.Get() != "" }, func() {
		ui.Row().Style(banner).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				ui.Text(problem.Get).Style(s.FontWeight(s.Semibold))
				ui.Text(func() string {
					if asked.Get() {
						return "Asked again: turn on Relapse in System Settings > Privacy & Security > " + accessibilityName() + ", " +
							"or allow it when your browser asks."
					}
					return "Allow " + accessibilityName() + " for Relapse, or URL permission for your browser. " +
						"After an update macOS may still list Relapse as allowed: Ask Again clears that and asks afresh."
				}).Style(hint)
			})
			if settings != nil {
				ui.Button("Settings…").OnClick(settings)
			}
			ui.PrimaryButton("Ask Again").OnClick(func() {
				asked.Set(true)
				ask()
			})
		})
	})
}
