package main

import (
	_ "embed"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/adrg/xdg"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/screencapture"
	"github.com/egoist/mygo/ui"
	"github.com/go-co-op/gocron"
	"github.com/jmoiron/sqlx"
	sloglogrus "github.com/samber/slog-logrus"
	"github.com/sirupsen/logrus"
	"gopkg.in/natefinch/lumberjack.v2"
	_ "modernc.org/sqlite"
)

//go:embed assets/rewind2.png
var trayIconPNG []byte

const (
	titleBarHeight = 52
	captureEvery   = 30 * time.Second
)

// The windows the app shows, and the state of the main one. Main thread only.
var (
	relapse     *App
	mainWin     *mygo.Window
	mainView    *mainUI
	settingsWin *mygo.Window
)

func main() {
	relapse = NewApp()
	relapse.Capture.onSummary = func(fullpath string) {
		mygo.RunOnMain(func() {
			if mainView != nil {
				mainView.summaryWritten(fullpath)
			}
		})
	}
	relapse.Capture.onPeriodSummary = func(start time.Time) {
		mygo.RunOnMain(func() {
			if mainView != nil {
				mainView.periodWritten(start)
			}
		})
	}

	relapse.Scheduler.Every(int(captureEvery / time.Second)).Seconds().SingletonMode().Do(func() {
		// macOS tells an app of a permission given while it runs only once it
		// starts again: until then, capturing would only fail. Nothing is
		// captured while the user is away.
		if !screenRecordingAllowed() || capturePaused.Load() || relapse.Capture.away() {
			return
		}
		logrus.Info("capturing")
		capture, err := relapse.Capture.CaptureScreens()
		if err != nil {
			logrus.Error(err)
			return
		}
		mygo.RunOnMain(func() {
			if mainView != nil {
				mainView.captured(capture)
			}
		})
	})

	// Hourly, and at launch, so that a Mac asleep at midnight does not miss it.
	relapse.Scheduler.Every(1).Hour().Do(func() {
		if err := relapse.Capture.DeleteOldCaptures(time.Now()); err != nil {
			logrus.Error(err)
		}
	})

	mygo.App.WhenReady(func() {
		mygo.App.SetMenu(appMenu())
		captureItem := &mygo.MenuItem{ID: "capture", Label: "Capturing", Type: mygo.MenuItemCheckbox, Checked: true, Click: func(it *mygo.MenuItem, _ *mygo.Window) {
			setCapturePaused(!it.IsChecked())
		}}
		tray, err := mygo.NewTray(mygo.TrayOptions{
			ID:             "relapse",
			Icon:           trayIconPNG,
			IconIsTemplate: true, // macOS tints it to suit a light or dark menu bar
			ToolTip:        "Relapse",
			Menu: mygo.NewMenu([]*mygo.MenuItem{
				{Label: "Show", Click: func(*mygo.MenuItem, *mygo.Window) { showMainWindow() }},
				captureItem,
				{Label: "Settings…", Click: func(*mygo.MenuItem, *mygo.Window) { showSettingsWindow() }},
				mygo.Separator(),
				{Label: "Quit Relapse", Click: func(*mygo.MenuItem, *mygo.Window) { quitApp() }},
			}),
		})
		if err != nil {
			logrus.Error("tray: ", err)
		} else {
			trayShown = true
			// The record dot and macOS's permission change it too.
			tray.OnMenuWillOpen(func() {
				allowed := screenRecordingAllowed()
				captureItem.SetEnabled(allowed)
				captureItem.SetChecked(allowed && !capturePaused.Load())
			})
		}
		showMainWindow()
		go func() {
			// Asks once, the first time; after, macOS only reports.
			allowed := screencapture.Access() || screencapture.RequestAccess()
			screenRecording.Store(allowed)
			if !allowed {
				logrus.Warn("Screen Recording is off for Relapse: no captures until it is allowed and Relapse restarts")
			}
			mygo.RunOnMain(func() {
				if mainView != nil {
					mainView.ctx.Post(func() { mainView.screenRecording.Set(allowed) })
				}
			})
			relapse.Scheduler.StartAsync()
		}()
	})
	// Capturing goes on with every window closed: the tray brings one back.
	// Without a tray, the Dock icon stays to do so.
	mygo.App.OnWindowAllClosed(func() {
		if trayShown {
			mygo.App.Dock.Hide()
		}
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			showMainWindow()
		}
	})
	mygo.App.OnBeforeQuit(quitToBackground)
	mygo.App.OnQuit(relapse.Stop)

	// Ctrl+C, kill and mygo dev end the app, rather than leave it in the tray.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		quitApp()
	}()

	if err := mygo.App.Run(); err != nil {
		logrus.Fatal(err)
	}
}

// trayShown is whether the tray icon is there to bring the app back, and to
// quit it. Main thread only.
var trayShown bool

// quitting is whether the app is to really quit, not go to the background.
var quitting atomic.Bool

// quitApp ends Relapse, and with it capturing.
func quitApp() {
	quitting.Store(true)
	mygo.App.Quit()
}

// quitToBackground has the Dock's Quit only close the windows, while capturing
// goes on from the tray. The app does quit when
// quitApp asks, when the session ends, without a tray to come back from, and
// without the Screen Recording permission: macOS offers to quit and reopen the
// app as the user gives it.
func quitToBackground(e *mygo.QuitEvent) {
	if quitting.Load() || e.SessionEnding || !trayShown || !screenRecordingAllowed() {
		return
	}
	e.PreventDefault()
	for _, win := range []*mygo.Window{settingsWin, mainWin} {
		if win != nil && !win.IsDestroyed() {
			win.Close()
		}
	}
}

// showInDock brings back the Dock icon and menu bar, hidden as the last window closed.
func showInDock() {
	if mygo.App.ActivationPolicy() != mygo.ActivationPolicyRegular {
		mygo.App.Dock.Show()
	}
}

// screenRecording is whether macOS lets Relapse capture the screen, as it
// told at launch.
var screenRecording atomic.Bool

// capturePaused is whether the user has paused capturing, with the record dot
// or from the tray. It outlives the main window, but not the app: a launch starts capturing.
var capturePaused atomic.Bool

// setCapturePaused pauses or resumes capturing from outside the main window,
// and has its record dot show it.
func setCapturePaused(paused bool) {
	capturePaused.Store(paused)
	if m := mainView; m != nil {
		m.ctx.Post(func() { m.paused.Set(paused) })
	}
}

func screenRecordingAllowed() bool { return screenRecording.Load() }

// openScreenRecordingSettings opens Privacy & Security > Screen & System
// Audio Recording in System Settings, where the user allows Relapse.
func openScreenRecordingSettings() {
	if err := mygo.Shell.OpenExternal("x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture"); err != nil {
		logrus.Error("open System Settings: ", err)
	}
}

// onMainView runs fn with the main window's state, if it is open.
func onMainView(fn func(m *mainUI)) func(*mygo.MenuItem, *mygo.Window) {
	return func(*mygo.MenuItem, *mygo.Window) {
		if mainView != nil {
			mainView.ctx.Post(func() { fn(mainView) })
		}
	}
}

func appMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Relapse", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			mygo.Separator(),
			{Label: "Settings…", Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { showSettingsWindow() }},
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			// Cmd+Q only closes the window in front: quitting, which ends
			// capturing, has to be chosen from a menu.
			{Role: mygo.RoleClose, Label: "Close Window", Accelerator: "CmdOrCtrl+Q"},
			{Label: "Quit Relapse", Click: func(*mygo.MenuItem, *mygo.Window) { quitApp() }},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: "View", Submenu: []*mygo.MenuItem{
			{Label: "Zoom In", Accelerator: "CmdOrCtrl+=", Click: onMainView(func(m *mainUI) { m.viewer.zoomBy(1.25) })},
			{Label: "Zoom Out", Accelerator: "CmdOrCtrl+-", Click: onMainView(func(m *mainUI) { m.viewer.zoomBy(0.8) })},
			{Label: "Zoom to Fit", Accelerator: "CmdOrCtrl+0", Click: onMainView(func(m *mainUI) { m.viewer.reset() })},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		// The arrow keys are the main window's shortcuts (see mainUI.view), so
		// that the fields of other windows keep them.
		{Label: "Navigation", Submenu: []*mygo.MenuItem{
			{Label: "Today", Accelerator: "CmdOrCtrl+T", Click: onMainView(func(m *mainUI) { m.today() })},
			mygo.Separator(),
			{Label: "Previous Day  ↑", Click: onMainView(func(m *mainUI) { m.shiftDay(-1) })},
			{Label: "Next Day  ↓", Click: onMainView(func(m *mainUI) { m.shiftDay(1) })},
			mygo.Separator(),
			{Label: "Previous 30 Seconds  ←", Click: onMainView(func(m *mainUI) { m.step(-1) })},
			{Label: "Next 30 Seconds  →", Click: onMainView(func(m *mainUI) { m.step(1) })},
			{Label: "Follow Captures", Accelerator: "CmdOrCtrl+F", Click: onMainView(func(m *mainUI) { m.toggleFollow() })},
		}},
		{Role: mygo.RoleWindowMenu},
	})
}

func showMainWindow() {
	showInDock()
	if mainWin != nil && !mainWin.IsDestroyed() {
		mainWin.Show()
		mainWin.Focus()
		return
	}
	m := newMainUI(relapse.Capture)
	m.screenRecording.Set(screenRecordingAllowed() || !relapse.Scheduler.IsRunning())
	mainWin = mygo.NewWindow(mygo.WindowOptions{
		Title:          "Relapse",
		Width:          1280,
		Height:         820,
		MinWidth:       720,
		MinHeight:      420,
		TitleBarStyle:  mygo.TitleBarHiddenInset,
		TitleBarHeight: titleBarHeight,
		Content:        ui.View(m.view),
	})
	mainView = m
	win := mainWin
	win.OnClosed(func() {
		if mainWin == win {
			mainWin, mainView = nil, nil
		}
	})
}

func showSettingsWindow() {
	showInDock()
	if settingsWin != nil && !settingsWin.IsDestroyed() {
		settingsWin.Show()
		settingsWin.Focus()
		return
	}
	s := newSettingsUI(relapse.Capture)
	settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Settings",
		Width:     760,
		Height:    900,
		MinWidth:  560,
		MinHeight: 520,
		Content:   ui.View(s.view),
	})
	win := settingsWin
	win.OnClosed(func() {
		if settingsWin == win {
			settingsWin = nil
		}
	})
}

type App struct {
	Capture   *server
	Scheduler *gocron.Scheduler

	db     *sqlx.DB
	logger *slog.Logger
}

func (app *App) Stop() {
	app.Scheduler.Stop()
	if err := app.db.Close(); err != nil {
		logrus.Error("db close", err)
	}
}

func NewApp() *App {
	logFilePath, err := xdg.ConfigFile("relapse/relapse-log.log")
	if err != nil {
		log.Fatal(err)
	}

	lumberjackLogger := &lumberjack.Logger{
		Filename:   filepath.ToSlash(logFilePath),
		MaxSize:    5, // MB
		MaxBackups: 10,
		MaxAge:     30, // days
		Compress:   true,
	}

	logFormatter := new(logrus.TextFormatter)
	logFormatter.TimestampFormat = time.RFC1123Z
	logFormatter.FullTimestamp = true

	logrus.SetFormatter(logFormatter)
	logrus.SetLevel(logrus.InfoLevel)
	logrus.SetOutput(io.MultiWriter(os.Stderr, lumberjackLogger))

	logger := slog.New(sloglogrus.Option{Level: slog.LevelDebug, Logger: logrus.StandardLogger()}.NewLogrusHandler())
	slog.SetDefault(logger)

	databaseFilePath, err := xdg.ConfigFile("relapse/relapse.db")
	if err != nil {
		log.Fatal(err)
	}

	db, err := openDB(databaseFilePath)
	if err != nil {
		logrus.Fatal(err)
	}

	return &App{
		Scheduler: gocron.NewScheduler(time.Now().Local().Location()),
		Capture:   NewCaptureServer(db),
		db:        db,
		logger:    logger,
	}
}

// openDB opens the database at path, making the tables it lacks.
func openDB(path string) (*sqlx.DB, error) {
	// Text is written while captures load: wait for a lock, rather than fail.
	db, err := sqlx.Connect("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}

	// Summaries were kept as capture_entry before they were called summaries.
	var old int
	if err := db.Get(&old, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'capture_entry'`); err != nil {
		return nil, fmt.Errorf("look for old tables: %w", err)
	}
	if old > 0 {
		if _, err := db.Exec(`ALTER TABLE capture_entry RENAME TO capture_summary`); err != nil {
			return nil, fmt.Errorf("rename capture_entry: %w", err)
		}
	}

	for _, schema := range []string{`
	CREATE TABLE IF NOT EXISTS capture (
		row_num							INTEGER,
		app_name								TEXT DEFAULT '',
		app_path								TEXT DEFAULT '',
		filepath								TEXT DEFAULT '',
		fullpath								TEXT DEFAULT '',
		capture_size_bytes 			INTEGER,
		is_purged 							BOOLEAN,
		dt											DATETIME,
		bod											DATETIME,
		PRIMARY KEY (dt, row_num)
	);`, `
	CREATE INDEX IF NOT EXISTS "bod_index" ON "capture" ("bod");`, `
	CREATE TABLE IF NOT EXISTS app (
		app_name								TEXT DEFAULT '',
		unique(app_name)
	);`, `
	CREATE TABLE IF NOT EXISTS capture_text (
		fullpath								TEXT PRIMARY KEY,
		text										TEXT,
		lines										BLOB -- []textLine: gzipped JSON
	);`, `
	CREATE TABLE IF NOT EXISTS capture_summary (
		fullpath								TEXT PRIMARY KEY,
		client									TEXT,
		project									TEXT,
		reference								TEXT,
		activity								TEXT,
		description							TEXT,
		status									TEXT -- see captureSummary
	);`, `
	CREATE TABLE IF NOT EXISTS period_summary (
		start										TEXT PRIMARY KEY, -- RFC 3339, see periodSummary
		end											TEXT,
		bod											TEXT,
		captures								INTEGER,
		client									TEXT,
		project									TEXT,
		reference								TEXT,
		activity								TEXT,
		description							TEXT,
		status									TEXT
	);`, `
	CREATE INDEX IF NOT EXISTS "period_bod_index" ON "period_summary" ("bod");`,
	} {
		if _, err := db.Exec(schema); err != nil {
			return nil, fmt.Errorf("create schema: %w", err)
		}
	}
	// Columns added since: the window in front, and the page or file it shows.
	for _, column := range []string{"window_title TEXT", "location TEXT"} {
		if _, err := db.Exec("ALTER TABLE capture ADD COLUMN " + column); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return nil, fmt.Errorf("add column %s: %w", column, err)
		}
	}
	// What the model saw in a capture's image, since it was shown them.
	if _, err := db.Exec("ALTER TABLE capture_summary ADD COLUMN hint TEXT"); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return nil, fmt.Errorf("add column hint: %w", err)
	}
	return db, nil
}
