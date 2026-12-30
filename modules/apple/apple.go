// Package apple is what Relapse uses of Apple's frameworks that Go cannot
// call itself: Accessibility, for what the focused window shows, input and
// power state, for whether anyone is at the computer, and Apple
// Intelligence's on-device model, for summaries of captures. Both are Swift
// (swift/), with no cgo.
package apple

import (
	"context"

	"github.com/egoist/mygo/native"
)

// Focus tells what the window in front shows.
//
//mygo:native
type Focus interface {
	// Trusted reports whether macOS lets Relapse read other apps' windows
	// (System Settings, Privacy & Security, Accessibility). With ask, macOS
	// asks the user to allow it, once.
	Trusted(ask bool) bool
	// Front returns the frontmost app and what its focused window shows.
	Front() (Front, error)
	// Windows returns the windows of the running app named app, in front or
	// not, with where they are and the web page or file each shows: none
	// without Accessibility.
	Windows(app string) ([]AppWindow, error)
}

// Presence tells whether someone is at the computer.
//
//mygo:native
type Presence interface {
	// IdleSeconds is the time since the last keyboard, mouse or trackpad
	// input.
	IdleSeconds() float64
	// DisplayKeptAwake reports whether an app is keeping the display from
	// sleeping, as video players and calls do while no one touches anything.
	DisplayKeptAwake() bool
	// Locked reports whether the screen is locked, or another user's session
	// is in front.
	Locked() bool
}

// AppWindow is a window of an app, where it is on the desktop, in points from
// the top left of the main display.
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
	// App is the app's name, as the Dock shows it.
	App string
	// Title is the window's title, "" when it has none.
	Title string
	// Location is the web page's URL, or the file's, that the window shows,
	// "" when it tells neither.
	Location string
}

// Model summarises captures with Apple Intelligence's on-device model.
//
//mygo:native
type Model interface {
	// Ready returns nil once the model can be used, else ErrNotEnabled,
	// ErrNotReady or errors.ErrUnsupported.
	Ready() error
	// Summarize says what a capture shows being worked on, with the fields a
	// timesheet takes.
	Summarize(ctx context.Context, in Shown) (Summary, error)
	// SummarizePeriod says what a stretch of captures, minutes of them,
	// shows being worked on, as one timesheet entry.
	SummarizePeriod(ctx context.Context, in Period) (Summary, error)
}

// Period is what the captures of a stretch of time show: the windows in
// front, the longest first, what was seen in them and the text read on the
// screen.
type Period struct {
	Windows []PeriodWindow
	// Hints is what was seen in its captures' images, each once.
	Hints []string
	// Text is the lines read in its captures, each once, cut to what the
	// model can take.
	Text string
}

// PeriodWindow is a window that was in front, and for how many captures.
type PeriodWindow struct {
	App      string
	Title    string
	Location string
	Captures int
}

// Shown is what a capture shows: the app in front, its window, the text
// read on the screen and the capture's image file.
type Shown struct {
	App      string
	Title    string
	Location string
	Text     string
	// Image is the path of the capture's image, which the model looks at
	// where it can see images (macOS 27); "" for none.
	Image string
}

// Summary is what a capture shows being worked on. A field the capture does
// not show is "".
type Summary struct {
	Client      string
	Project     string
	Reference   string
	Activity    Activity
	Description string
	// Hint is what the model saw in the capture's image: "" where it was
	// not given one, or cannot see images.
	Hint string
}

// Activity is the kind of work.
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
	// ErrNotEnabled is Apple Intelligence being off in System Settings.
	ErrNotEnabled = native.NewError("not_enabled")
	// ErrNotReady is the model still downloading.
	ErrNotReady = native.NewError("not_ready")
	// ErrBusy is macOS limiting how often an app in the background uses the
	// model: try again later.
	ErrBusy = native.NewError("busy")
	// ErrDeclined is the model declining the capture, for its content: it
	// would decline it again.
	ErrDeclined = native.NewError("declined")
)
