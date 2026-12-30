// Package applescript asks a web browser, with AppleScript (Apple Events),
// for the address of the tab it shows, for summaries.
//
// It is built to be plain about what it does, as the Mac App Store asks:
//
//   - It asks only browsers the user turned on in Settings, and only the one
//     in front, when Relapse takes a capture. It never asks a browser in the
//     background, and never opens one.
//   - It reads the active tab of the front window: its address and title,
//     nothing else, and skips private (incognito) windows where the browser
//     tells them.
//   - The address is cut to its site and path: no query or fragment, which
//     may hold tokens and searches.
//   - macOS asks the user, once per browser, before Relapse may send it Apple
//     Events (System Settings, Privacy & Security, Automation). Permission
//     only reads what macOS decided; it asks only when told to, from a button
//     in Settings.
//   - What it reads stays on the Mac, with the capture.
package applescript

import "github.com/egoist/mygo/native"

// Browsers asks web browsers for the tab they show.
//
//mygo:native
type Browsers interface {
	// Installed lists the browsers Relapse knows how to ask that are on this
	// Mac.
	Installed() []Browser
	// Permission tells whether macOS lets Relapse send Apple Events to the
	// browser with the bundle identifier given. With ask, macOS asks the
	// user if they have not answered yet, and Permission waits for the
	// answer: never call it so on the main thread. macOS can only ask while
	// the browser is open (NotRunning).
	Permission(bundleID string, ask bool) Permission
	// Front asks the app in front for its active tab, if it is one of the
	// browsers allowed, by bundle identifier. It returns ErrNotAllowed for an
	// app in front not allowed, or not a browser, without asking it anything,
	// and ErrPrivate for a private window.
	//
	//mygo:mainthread
	Front(allowed []string) (Page, error)
}

// Browser is a browser Relapse knows how to ask.
type Browser struct {
	// BundleID is its bundle identifier, such as com.apple.Safari.
	BundleID string
	// Name is its name, as the Dock shows it.
	Name string
}

// Permission is what macOS decided about Relapse sending a browser Apple
// Events.
type Permission string

const (
	// Granted is the user allowing it.
	Granted Permission = "granted"
	// Denied is the user declining it: they change it in System Settings.
	Denied Permission = "denied"
	// NotAsked is macOS not having asked the user yet.
	NotAsked Permission = "not_asked"
	// NotRunning is the browser not open, when macOS cannot tell.
	NotRunning Permission = "not_running"
	// Unknown is any other answer.
	Unknown Permission = "unknown"
)

// Page is the active tab of a browser's front window.
type Page struct {
	// BundleID and App are the browser's bundle identifier and name.
	BundleID string
	App      string
	// Title is the tab's title.
	Title string
	// URL is the tab's address, without its query and fragment; a file's
	// path for a file. "" when the tab has none, as a new tab.
	URL string
}

var (
	// ErrNotAllowed is the app in front not being a browser the user allowed.
	ErrNotAllowed = native.NewError("not_allowed")
	// ErrPrivate is the front window being private: it is not read.
	ErrPrivate = native.NewError("private")
)
