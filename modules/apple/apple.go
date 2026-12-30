// Package apple wraps the macOS APIs Go can't call directly: Accessibility,
// idle/lock state, login items and the on-device Apple Intelligence model.
// Implemented in Swift (swift/), no cgo.
package apple

import (
	"context"

	"github.com/egoist/mygo/native"
)

// Focus reads the frontmost window.
//
//mygo:native
type Focus interface {
	// Trusted reports whether Relapse has Accessibility permission. If ask is
	// true, macOS prompts the user (once).
	Trusted(ask bool) bool
	// Front returns the frontmost app and its focused window.
	Front() (Front, error)
	// Windows returns every window of the named app. Empty without
	// Accessibility.
	Windows(app string) ([]AppWindow, error)
}

// Presence reports whether someone is at the computer.
//
//mygo:native
type Presence interface {
	// IdleSeconds is the time since the last keyboard/mouse/trackpad input.
	IdleSeconds() float64
	// DisplayKeptAwake is true when an app (video, calls) is holding the
	// display awake.
	DisplayKeptAwake() bool
	// Locked is true when the screen is locked or another user is switched in.
	Locked() bool
}

// LoginItem controls open-at-login (SMAppService.mainApp). macOS owns the
// state and the user can change it in System Settings, so always ask Status.
//
//mygo:native
type LoginItem interface {
	Status() LoginStatus
	// SetEnabled may leave Status as LoginNeedsApproval.
	SetEnabled(on bool) error
	// OpenSettings opens System Settings > Login Items.
	OpenSettings()
}

type LoginStatus string

const (
	LoginOff           LoginStatus = "off"
	LoginOn            LoginStatus = "on"
	LoginNeedsApproval LoginStatus = "needs approval"
)

// AppWindow is a window and its frame, in points from the top left of the
// main display.
type AppWindow struct {
	Title    string
	Location string
	X        int
	Y        int
	Width    int
	Height   int
}

// Front is the frontmost app's focused window.
type Front struct {
	App   string
	Title string
	// Location is the URL or file path the window shows, if any.
	Location string
}

// Model summarises captures with the on-device Apple Intelligence model.
//
//mygo:native
type Model interface {
	// Ready returns nil, ErrNotEnabled, ErrNotReady or errors.ErrUnsupported.
	Ready() error
	// Summarize summarises a single capture.
	Summarize(ctx context.Context, in Shown) (Summary, error)
	// SummarizePeriod summarises a 15 minute period as one entry.
	SummarizePeriod(ctx context.Context, in Period) (Summary, error)
}

// Period is the input for a period summary.
type Period struct {
	// Windows is sorted longest first.
	Windows []PeriodWindow
	// Hints are the de-duplicated image descriptions from its captures.
	Hints []string
	// Text is the de-duplicated OCR text, trimmed to fit the model.
	Text string
}

type PeriodWindow struct {
	App      string
	Title    string
	Location string
	Captures int
}

// Shown is the input for a capture summary.
type Shown struct {
	App      string
	Title    string
	Location string
	Text     string
	// Image is the capture's image path, used on macOS 27+. "" for none.
	Image string
}

// Summary is a timesheet-style entry. Unknown fields are "".
type Summary struct {
	Client      string
	Project     string
	Reference   string
	Activity    Activity
	Description string
	// Hint is the model's description of the image, if it was given one.
	Hint string
}

type Activity string

const (
	Coding     Activity = "coding"
	Debugging  Activity = "debugging"
	CodeReview Activity = "code review"
	Email      Activity = "email"
	Chat       Activity = "chat"
	Meeting    Activity = "meeting"
	Writing    Activity = "writing"
	Research   Activity = "research"
	Design     Activity = "design"
	Admin      Activity = "admin"
	Other      Activity = "other"
)

var (
	// ErrNotEnabled: Apple Intelligence is off.
	ErrNotEnabled = native.NewError("not_enabled")
	// ErrNotReady: the model is still downloading.
	ErrNotReady = native.NewError("not_ready")
	// ErrBusy: macOS is rate limiting background use. Retry later.
	ErrBusy = native.NewError("busy")
	// ErrDeclined: the model refused the content. Don't retry.
	ErrDeclined = native.NewError("declined")
)
