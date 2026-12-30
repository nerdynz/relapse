package main

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerdynz/relapse/modules/apple"
	"github.com/sirupsen/logrus"
)

// cleanDomain is the bare domain of what the user typed: a domain, or an
// address, whatever its scheme, port, path or "www.": "" if it is neither.
func cleanDomain(input string) string {
	d := strings.ToLower(strings.TrimSpace(input))
	if !strings.Contains(d, "://") {
		d = "https://" + d
	}
	u, err := url.Parse(d)
	if err != nil {
		return ""
	}
	host := strings.TrimSuffix(strings.TrimPrefix(u.Hostname(), "www."), ".")
	if !strings.Contains(host, ".") || strings.ContainsAny(host, " _") {
		return ""
	}
	return host
}

// excludedDomain returns the domain among domains that address is on, or on a
// subdomain of: anz.co.nz holds digital.anz.co.nz. "" if none.
func excludedDomain(address string, domains []string) string {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return d
		}
	}
	return ""
}

// excludedPage returns the excluded domain the page in w, the window in
// front, is on; else "". It asks the browser, if the user turned it on, and
// Accessibility, if allowed: either may know the address when the other does
// not. Only the tab in front is known: another window of the browser is not.
func (srv *server) excludedPage(w *ScreenWindow) string {
	domains := srv.settings.Get().AllExcludedDomains()
	if len(domains) == 0 {
		return ""
	}
	if srv.browsers != nil {
		if p, ok := srv.browsers.front(); ok && p.App == w.AppName {
			if d := excludedDomain(p.URL, domains); d != "" {
				return d
			}
		}
	}
	if srv.focus != nil && srv.focus.Trusted(false) {
		if f, err := srv.focus.Front(); err == nil && f.App == w.AppName {
			return excludedDomain(f.Location, domains)
		}
	}
	return ""
}

// browserNames are the apps whose windows are asked, with Accessibility, for
// the page each shows: browsers by the name macOS gives them, and those of
// the browsers Relapse knows installed.
var browserNames = []string{
	"Safari", "Safari Technology Preview", "Google Chrome", "Google Chrome Beta",
	"Google Chrome Dev", "Google Chrome Canary", "Chromium", "Firefox",
	"Firefox Developer Edition", "Firefox Nightly", "Arc", "Dia", "Brave Browser",
	"Microsoft Edge", "Vivaldi", "Opera", "Opera GX", "Orion", "Zen", "Zen Browser",
	"LibreWolf", "Waterfox", "Floorp", "Tor Browser", "Mullvad Browser",
	"DuckDuckGo", "SigmaOS", "Crest",
}

func (srv *server) isBrowser(app string) bool {
	if slices.Contains(browserNames, app) {
		return true
	}
	if srv.browsers != nil {
		for _, b := range srv.browsers.installed() {
			if b.Name == app {
				return true
			}
		}
	}
	return false
}

// excludedWindows returns the windows of wins, those on the screen front
// first, that show a page of an excluded site, with the site: the window in
// front as excludedPage tells, and the browsers' windows behind it as
// Accessibility does, matched by where they are.
func (srv *server) excludedWindows(wins []*ScreenWindow) map[*ScreenWindow]string {
	out := map[*ScreenWindow]string{}
	if len(wins) == 0 {
		return out
	}
	if d := srv.excludedPage(wins[0]); d != "" {
		out[wins[0]] = d
	}
	domains := srv.settings.Get().AllExcludedDomains()
	if len(domains) == 0 || srv.focus == nil || !srv.focus.Trusted(false) {
		return out
	}
	asked := map[string]bool{}
	for _, w := range wins {
		if asked[w.AppName] || !srv.isBrowser(w.AppName) {
			continue
		}
		asked[w.AppName] = true
		appWins, err := srv.focus.Windows(w.AppName)
		if err != nil {
			logrus.Warn("list windows of ", w.AppName, ": ", err)
			continue
		}
		for _, aw := range appWins {
			d := excludedDomain(aw.Location, domains)
			if d == "" {
				continue
			}
			for _, sw := range wins {
				if sw.AppName == w.AppName && sameBounds(sw.Bounds, aw) {
					out[sw] = d
				}
			}
		}
	}
	return out
}

// sameBounds reports whether a window on the screen is the one Accessibility
// tells of: within a few points, as the two round apart.
func sameBounds(b ScreenWindowBounds, w apple.AppWindow) bool {
	near := func(a, b int) bool { return a-b <= 4 && b-a <= 4 }
	return near(b.X, w.X) && near(b.Y, w.Y) && near(b.Width, w.Width) && near(b.Height, w.Height)
}

// filterNote is what greying out cannot promise, shown under the apps and
// the websites.
const filterNote = "We do our best to filter based on the window's position as the capture is taken, " +
	"and the web address of each browser window's active tab. A window that moves as a capture is taken, " +
	"notifications and previews, tabs that are not active, and private windows may still be captured."

// domainsUI is the Settings section for the sites whose pages are greyed out
// of captures: the user's own, then the default banks by region.
func (st *settingsUI) domainsUI() {
	// changed is bumped as the lists do, for the rows to follow them: a slice
	// is no value for a signal.
	changed := ui.NewSignal(0)
	input := ui.NewSignal("")
	update := func(change func(*Settings)) {
		st.srv.updateSettings(change)
		changed.Set(changed.Peek() + 1)
	}
	add := func() {
		d := cleanDomain(input.Peek())
		if d == "" {
			return
		}
		input.Set("")
		update(func(s *Settings) {
			if slices.Contains(defaultBankDomains(), d) {
				// A default bank removed before: back on the list.
				s.RemovedDefaultDomains = slices.DeleteFunc(s.RemovedDefaultDomains, func(x string) bool { return x == d })
			} else if !slices.Contains(s.ExcludedDomains, d) {
				s.ExcludedDomains = append(s.ExcludedDomains, d)
			}
		})
	}
	remove := func(d string) {
		update(func(s *Settings) {
			if slices.Contains(defaultBankDomains(), d) {
				s.RemovedDefaultDomains = addMissing(s.RemovedDefaultDomains, []string{d})
			}
			s.ExcludedDomains = slices.DeleteFunc(s.ExcludedDomains, func(x string) bool { return x == d })
		})
	}
	row := func(d string) {
		ui.Row().Style(appRow).Children(func() {
			ui.Text(d).Style(s.Grow(1), s.NoWrap(true))
			ui.Button("Remove").Label("Remove " + d).OnClick(func() { remove(d) })
		})
	}
	group := func(name string) {
		ui.Text(name).Style(heading, s.Padding(10, 12, 4, 12))
	}

	ui.Column().Style(s.Gap(6)).Children(func() {
		urlAccessWarning(urlAccessCheck(st.srv.urlAccessProblem), st.srv.askURLAccess, nil)
		ui.Text("URL Exclusions").Style(heading)
		ui.Text("We suggest you add your banking websites here. Many banks around the world are already listed. " +
			"A browser window on one of these sites is covered over in captures. This needs URL permission for that browser, or " + accessibilityName() + ".").Style(hint)
		ui.Text(filterNote).Style(hint)
		ui.Row().Style(settingRow).Children(func() {
			ui.TextInput(input).Placeholder("example.com").OnSubmit(add).Label("Website to exclude").Style(s.Grow(1))
			ui.Button("Add").OnClick(add)
		})
		ui.ScrollView().Style(appList).Children(func() {
			ui.Dynamic(func() {
				changed.Get()
				set := st.srv.settings.Get()
				if len(set.ExcludedDomains) > 0 {
					group("Added by you")
					for _, d := range set.ExcludedDomains {
						row(d)
					}
				}
				for _, r := range defaultBanks {
					left := slices.DeleteFunc(slices.Clone(r.Domains), func(d string) bool { return slices.Contains(set.RemovedDefaultDomains, d) })
					if len(left) == 0 {
						continue
					}
					group("Banks: " + r.Name)
					for _, d := range left {
						row(d)
					}
				}
			})
		})
		ui.Dynamic(func() {
			changed.Get()
			if n := len(st.srv.settings.Get().RemovedDefaultDomains); n > 0 {
				ui.Row().Style(settingRow).Children(func() {
					ui.Text(fmt.Sprintf("%d default banks removed.", n)).Style(hint, s.Grow(1))
					ui.Button("Restore").OnClick(func() {
						update(func(s *Settings) { s.RemovedDefaultDomains = nil })
					})
				})
			}
		})
	})
}
