package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adrg/xdg"
	"github.com/jmoiron/sqlx"
	"github.com/nerdynz/relapse/modules/apple"
	"github.com/nerdynz/relapse/modules/applescript"
	"github.com/sirupsen/logrus"
	_ "modernc.org/sqlite"
)

// Capture is one 30-second slot of a day: a screenshot, or none (IsReal
// false) where nothing was captured.
type Capture struct {
	RowNum           int
	AppName          string
	Filepath         string
	Fullpath         string
	CaptureSizeBytes int64
	Dt               string // RFC 3339
	Bod              string // RFC 3339, midnight of its day
	IsReal           bool
}

// CapturedDay is a day's slots, one every 30 seconds from midnight.
type CapturedDay struct {
	Bod      string
	Captures []*Capture
}

// CapturedMinutes is the time captured in the day: two captures a minute.
func (d *CapturedDay) CapturedMinutes() int {
	n := 0
	for _, c := range d.Captures {
		if c.IsReal {
			n++
		}
	}
	return n / 2
}

type server struct {
	capturePath string
	db          *sqlx.DB
	settings    *settingsStore
	capturer    *ScreenCapturer

	// lastImage is the capture last written, to lastPath: captures the screen
	// has not changed since share its file.
	lastImage image.Image
	lastPath  string

	// focus tells the page or file the window in front shows; nil where
	// Relapse cannot ask. summaryWake wakes writeSummaries, which is told of each
	// summary written by onSummary.
	focus apple.Focus
	model apple.Model
	// presence tells whether the user is at the computer, nil where Relapse
	// cannot ask; wasAway is what it last told, for the log.
	presence apple.Presence
	wasAway  bool
	// browsers asks the browsers macOS allows for the tab in front,
	// with AppleScript; nil where Relapse cannot.
	browsers    *browserAccess
	summaryWake chan struct{}
	onSummary   func(fullpath string)
	// onPeriodSummary is told of each period's summary written.
	onPeriodSummary func(start time.Time)
}

func NewCaptureServer(db *sqlx.DB) *server {
	settingsPath, err := xdg.ConfigFile("relapse/relapse-settings.json")
	if err != nil {
		logrus.Fatal(err)
	}
	dataPath := filepath.Dir(settingsPath) + string(filepath.Separator)
	srv := &server{
		db:          db,
		capturePath: dataPath,
		capturer:    &ScreenCapturer{},
		settings:    loadSettings(settingsPath),
		summaryWake: make(chan struct{}, 1),
	}
	if f, err := apple.NewFocus(); err == nil {
		srv.focus = f
	} else {
		logrus.Infof("no window locations: %v", err)
	}
	if p, err := apple.NewPresence(); err == nil {
		srv.presence = p
	} else {
		logrus.Infof("no idle time: %v", err)
	}
	if b, err := applescript.NewBrowsers(); err == nil {
		srv.browsers = &browserAccess{browsers: b}
	} else {
		logrus.Infof("no browser addresses: %v", err)
	}
	if m, err := apple.NewModel(); err == nil {
		srv.model = m
		go srv.writeSummaries(m, srv.summaryWake)
	} else {
		logrus.Infof("no summaries: %v", err)
	}
	return srv
}

// updateSettings changes the settings and saves them.
func (srv *server) updateSettings(change func(*Settings)) {
	if srv.settings.Update(change) {
		srv.wakeSummaries()
	}
}

// capturedApps is every app seen in a capture, and every app turned off, for
// Settings to list: sorted, without case.
func (srv *server) capturedApps() ([]string, error) {
	apps := []string{}
	err := srv.db.Select(&apps, `SELECT app_name FROM app GROUP BY app_name`)
	for _, app := range srv.settings.Get().Excluded {
		if !slices.Contains(apps, app) {
			apps = append(apps, app)
		}
	}
	slices.SortFunc(apps, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return apps, err
}

// LoadCapturedDay returns the slots of the day starting at bod.
func (srv *server) LoadCapturedDay(bod time.Time) (*CapturedDay, error) {
	day := bod.Format(time.RFC3339)
	rows, err := srv.db.Query(`
	SELECT row_num, COALESCE(app_name, ''), COALESCE(filepath, ''), COALESCE(fullpath, ''),
		dt, bod, COALESCE(capture_size_bytes, -1), (fullpath IS NOT NULL)
	FROM capture WHERE bod = ?1 ORDER BY dt DESC`, day)
	if err != nil {
		return nil, fmt.Errorf("load captures: %w", err)
	}
	defer rows.Close()

	caps := make([]*Capture, 86400/30+1)
	for i := range caps {
		caps[i] = &Capture{RowNum: i, Bod: day, Dt: bod.Add(time.Duration(i) * captureEvery).Format(time.RFC3339)}
	}
	for rows.Next() {
		c := &Capture{}
		if err := rows.Scan(&c.RowNum, &c.AppName, &c.Filepath, &c.Fullpath, &c.Dt, &c.Bod, &c.CaptureSizeBytes, &c.IsReal); err != nil {
			return nil, fmt.Errorf("read capture: %w", err)
		}
		if c.RowNum >= 0 && c.RowNum < len(caps) {
			caps[c.RowNum] = c
		}
	}
	return &CapturedDay{Bod: day, Captures: caps}, rows.Err()
}

func (srv *server) CaptureScreens() (*Capture, error) {
	ctx := context.Background()
	screenWindows, err := srv.capturer.GetScreenInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("list windows: %w", err)
	}
	if len(screenWindows) == 0 {
		return nil, errors.New("no windows on the screen")
	}
	screenWindow := screenWindows[0]

	img, screens, scale, err := srv.capturer.CaptureImage(ctx)
	if err != nil {
		return nil, fmt.Errorf("capture image: %w", err)
	}

	// manage rejections
	gp := NewGlimpsePool(img, screens)
	if err := gp.SetDebugColor(srv.settings.Get().CoverColor()); err != nil {
		logrus.Error("exclusion color: ", err)
	}
	// A page on an excluded site covers its window, labelled by the site:
	// the window in front, or a browser window behind it.
	sites := srv.excludedWindows(screenWindows)
	for _, sw := range screenWindows {
		str := strconv.Itoa(int(sw.Layer))
		str = str + "00"
		layer, err := strconv.Atoi(str)
		if err != nil {
			return nil, err
		}
		r := sw.Bounds.ToRectangle()
		label := sw.AppName
		if site, ok := sites[sw]; ok {
			label = site
		}
		gp.AddFromRect(label, layer, image.Rect(r.Min.X*scale, r.Min.Y*scale, r.Max.X*scale, r.Max.Y*scale))
	}

	grey := srv.settings.Get().Excluded
	for _, site := range sites {
		grey = append(grey, site)
	}
	gp.GreyOutFromLabels(grey)

	filepath, fullpath, captureTime, size, err := srv.saveImage(img, screens)
	if err != nil {
		return nil, fmt.Errorf("Save image failed: %v", err)
	}

	bod := bod(time.Now())
	capture := &Capture{
		AppName:          screenWindow.AppName,
		RowNum:           int((captureTime.Unix() - bod.Unix()) / 30),
		Filepath:         filepath,
		Fullpath:         fullpath,
		Dt:               captureTime.Format(time.RFC3339),
		Bod:              bod.Format(time.RFC3339),
		CaptureSizeBytes: size,
	}

	tx, err := srv.db.Beginx()
	if err != nil {
		return nil, fmt.Errorf("DB trans begin failed: %v", err)
	}

	for _, screenWindow := range screenWindows {
		_, err = tx.NamedExec("INSERT INTO app (app_name) VALUES (:app_name) ON CONFLICT (app_name) do NOTHING", screenWindow)
		if err != nil {
			return nil, fmt.Errorf("app db insert failed : %v", err)
		}
	}

	title, location := srv.frontWindow(screenWindow)
	_, err = tx.Exec(`INSERT INTO capture (row_num, app_name, filepath, fullpath, dt, bod, capture_size_bytes, window_title, location)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9) ON CONFLICT (row_num, dt) DO NOTHING`,
		capture.RowNum, capture.AppName, capture.Filepath, capture.Fullpath, capture.Dt, capture.Bod, capture.CaptureSizeBytes, title, location)
	if err != nil {
		logrus.Errorf("Capture db insert failed: %v", err)
		return nil, fmt.Errorf("Capture db insert failed : %v", err)
	}
	err = tx.Commit()
	if err != nil {
		return nil, fmt.Errorf("DB trans commit failed: %v", err)
	}
	srv.wakeSummaries()

	return capture, nil
}

// saveImage reads the text in img, whose displays are at screens, then shrinks,
// compresses and saves it. Apps turned off in Settings must be greyed out of
// img already, so that their text is never kept. It returns the name and path of its file, its time, and
// the bytes it added: none when the screen is as it was, and the capture shares
// the file of the one before.
func (srv *server) saveImage(img *image.RGBA, screens []image.Rectangle) (string, string, time.Time, int64, error) {
	now := time.Now()
	seconds := 0
	if now.Second() > 30 {
		seconds = 30
	}
	captureTime := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), now.Minute(), seconds, 0, time.Local)
	folder := filepath.Join(srv.capturePath, captureTime.Format("2006_Jan_02"))
	fileName := captureTime.Format("20060102_150405") + ".webp"
	logrus.Infof("Capturing at %s", captureTime.Format("Mon Jan 2 2006 15:04:05 -0700 MST "))

	small := shrink(img)
	// Only within a day: a day's files are deleted with it.
	if srv.lastImage != nil && filepath.Dir(srv.lastPath) == folder && sameScreen(srv.lastImage, small) {
		if _, err := os.Stat(srv.lastPath); err == nil {
			return filepath.Base(srv.lastPath), srv.lastPath, captureTime, 0, nil
		}
	}

	// From img, at the screen's own size: small text is lost once shrunk. A
	// capture is worth saving without its text.
	var lines []textLine
	textErr := errTextReadingOff
	if srv.readsText() {
		start := time.Now()
		if lines, textErr = readText(img, screens); textErr != nil {
			logrus.Errorf("read text: %v", textErr)
		} else {
			logrus.Infof("read %d lines of text in %s", len(lines), time.Since(start).Round(time.Millisecond))
		}
	}

	fullpath, err := srv.capturer.SaveWebp(folder, fileName, small)
	if err != nil {
		return "", "", captureTime, 0, err
	}
	stat, err := os.Stat(fullpath)
	if err != nil {
		return "", "", captureTime, 0, err
	}
	if textErr == nil {
		if err := srv.saveCaptureText(fullpath, lines); err != nil {
			logrus.Errorf("save text of %s: %v", fullpath, err)
		}
	}
	srv.lastImage, srv.lastPath = small, fullpath
	return fileName, fullpath, captureTime, stat.Size(), nil
}

// DeleteOldCaptures deletes, for good, the captures of the days before the
// last RetainForXDays, with their files, the text read in them and their
// summaries, and the summaries of their periods.
func (srv *server) DeleteOldCaptures(now time.Time) error {
	keep := srv.settings.Get().KeepDays
	if keep < 1 {
		return nil // not a number of days the Settings window gives
	}
	// bod starts with the local date, whatever its offset from UTC.
	cutoff := bod(now).AddDate(0, 0, -keep).Format(time.DateOnly)
	paths := []string{}
	if err := srv.db.Select(&paths, `SELECT DISTINCT fullpath FROM capture WHERE substr(bod, 1, 10) < ?1 AND fullpath <> ''`, cutoff); err != nil {
		return fmt.Errorf("list old captures: %w", err)
	}
	folders := map[string]bool{}
	for _, path := range paths {
		// The rows stay if a file does, for the next run to try again.
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("delete old capture: %w", err)
		}
		folders[filepath.Dir(path)] = true
	}
	for folder := range folders {
		_ = os.Remove(folder) // fails, as it should, on one that is not empty
	}
	if _, err := srv.db.Exec(`DELETE FROM capture_summary WHERE fullpath IN (SELECT fullpath FROM capture WHERE substr(bod, 1, 10) < ?1)`, cutoff); err != nil {
		return fmt.Errorf("delete summaries of old captures: %w", err)
	}
	if _, err := srv.db.Exec(`DELETE FROM period_summary WHERE substr(bod, 1, 10) < ?1`, cutoff); err != nil {
		return fmt.Errorf("delete summaries of old periods: %w", err)
	}
	if _, err := srv.db.Exec(`DELETE FROM capture_text WHERE fullpath IN (SELECT fullpath FROM capture WHERE substr(bod, 1, 10) < ?1)`, cutoff); err != nil {
		return fmt.Errorf("delete text of old captures: %w", err)
	}
	if _, err := srv.db.Exec(`DELETE FROM capture WHERE substr(bod, 1, 10) < ?1`, cutoff); err != nil {
		return fmt.Errorf("delete old captures: %w", err)
	}
	if len(paths) > 0 {
		logrus.Infof("deleted %d capture files from before %s", len(paths), cutoff)
	}
	return nil
}

func bod(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, t.Location())
}
