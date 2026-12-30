// Package applescript gets the current tab's URL from a browser via Apple
// Events, for summaries.
//
// Kept deliberately narrow for App Store review:
//
//   - Only browsers the user enabled in Settings, only when frontmost, only at
//     capture time. Never a background browser, never launches one.
//   - Reads the active tab's URL and title only. Private windows are skipped
//     where the browser reports them.
//   - Query strings and fragments are stripped.
//   - macOS asks permission once per browser (Privacy & Security >
//     Automation). Permission only prompts when ask is true, from a button in
//     Settings.
//   - Nothing leaves the Mac.
package applescript

import "github.com/egoist/mygo/native"

//mygo:native
type Browsers interface {
	// Installed lists supported browsers that are installed.
	Installed() []Browser
	// Permission returns the Automation permission for a browser. If ask is
	// true it prompts and blocks until answered, so don't call it on the main
	// thread. macOS can only prompt while the browser is running.
	Permission(bundleID string, ask bool) Permission
	// Front returns the active tab of the frontmost app if its bundle ID is in
	// allowed. Otherwise ErrNotAllowed, without sending any events.
	// ErrPrivate for private windows.
	//
	//mygo:mainthread
	Front(allowed []string) (Page, error)
}

type Browser struct {
	BundleID string // e.g. com.apple.Safari
	Name     string
}

// Permission is the Automation permission state for a browser.
type Permission string

const (
	Granted    Permission = "granted"
	Denied     Permission = "denied" // user has to change it in System Settings
	NotAsked   Permission = "not_asked"
	NotRunning Permission = "not_running" // macOS can't tell until it's open
	Unknown    Permission = "unknown"
)

// Page is the active tab of a browser's front window.
type Page struct {
	BundleID string
	App      string
	Title    string
	// URL has no query or fragment. A path for files, "" for a new tab.
	URL string
}

var (
	ErrNotAllowed = native.NewError("not_allowed")
	ErrPrivate    = native.NewError("private")
)
