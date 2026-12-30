package main

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestDeleteOldCaptures(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dir := t.TempDir()
	srv := &server{db: db, settings: newSettings(Settings{KeepDays: 30, ReadText: true})}
	now := time.Date(2026, 12, 27, 14, 0, 0, 0, time.Local)
	paths := map[int]string{}
	for _, age := range []int{0, 30, 31, 200} {
		day := bod(now).AddDate(0, 0, -age)
		path := filepath.Join(dir, day.Format("2006_Jan_02"), "a.webp")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		// Two captures that share a file.
		for row := range 2 {
			db.MustExec(`INSERT INTO capture (row_num, fullpath, bod) VALUES (?, ?, ?)`, row, path, day.Format(time.RFC3339))
		}
		db.MustExec(`INSERT INTO capture_text VALUES (?, 'text', '')`, path)
		db.MustExec(`INSERT INTO capture_summary (fullpath, description) VALUES (?, 'Work')`, path)
		paths[age] = path
	}
	if err := srv.DeleteOldCaptures(now); err != nil {
		t.Fatal(err)
	}
	for age, path := range paths {
		_, err := os.Stat(filepath.Dir(path))
		if kept := err == nil; kept != (age <= 30) {
			t.Errorf("%d days old: kept %v", age, kept)
		}
	}
	var rows int
	if err := db.Get(&rows, `SELECT count(*) FROM capture`); err != nil || rows != 4 {
		t.Errorf("%d rows left, want 4 (%v)", rows, err)
	}
	if err := db.Get(&rows, `SELECT count(*) FROM capture_text`); err != nil || rows != 2 {
		t.Errorf("text of %d captures left, want 2 (%v)", rows, err)
	}
	if err := db.Get(&rows, `SELECT count(*) FROM capture_summary`); err != nil || rows != 2 {
		t.Errorf("summaries of %d captures left, want 2 (%v)", rows, err)
	}
}

func TestUnchangedScreenSharesFile(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv := &server{db: db, capturePath: t.TempDir(), capturer: &ScreenCapturer{}}
	img := image.NewRGBA(image.Rect(0, 0, 2000, 1000))
	draw.Draw(img, img.Rect, image.White, image.Point{}, draw.Src)
	_, first, _, size, err := srv.saveImage(img, nil)
	if err != nil || size == 0 {
		t.Fatalf("first: %d bytes, %v", size, err)
	}
	var read string
	if err := db.Get(&read, `SELECT fullpath FROM capture_text`); err != nil || read != first {
		t.Errorf("text kept for %q, want %q (%v)", read, first, err)
	}
	if _, again, _, size, err := srv.saveImage(img, nil); err != nil || again != first || size != 0 {
		t.Errorf("unchanged: %s, %d bytes, %v", again, size, err)
	}
	// About a word of text.
	draw.Draw(img, image.Rect(100, 100, 180, 124), image.NewUniform(color.Black), image.Point{}, draw.Src)
	if _, _, _, size, err := srv.saveImage(img, nil); err != nil || size == 0 {
		t.Errorf("changed: %d bytes, %v", size, err)
	}

	// With reading text off, none is kept. (The captures of a test share a
	// slot of 30 seconds, and so a file name: the one before's text goes.)
	db.MustExec(`DELETE FROM capture_text`)
	srv.settings = newSettings(Settings{})
	draw.Draw(img, image.Rect(300, 100, 380, 124), image.NewUniform(color.Black), image.Point{}, draw.Src)
	_, off, _, _, err := srv.saveImage(img, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := -1; db.Get(&n, `SELECT count(*) FROM capture_text WHERE fullpath = ?`, off) != nil || n != 0 {
		t.Errorf("text kept with reading off")
	}
}

// TestDefaultExclusions gives a new settings file the password manager apps, an
// older one them too, once, and keeps one turned back on.
func TestDefaultExclusions(t *testing.T) {
	dir := t.TempDir()
	fresh := loadSettings(filepath.Join(dir, "new.json")).Get()
	if !slices.Contains(fresh.Excluded, "1Password") || !slices.Contains(fresh.AllExcludedDomains(), "anz.co.nz") || len(fresh.ExcludedDomains) != 0 {
		t.Errorf("new settings without the defaults: %+v", fresh)
	}

	old := filepath.Join(dir, "old.json")
	if err := os.WriteFile(old, []byte(`{"RetainForXDays": 12, "Rejections": ["Spotify"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := loadSettings(old).Get()
	if got.KeepDays != 12 || !slices.Contains(got.Excluded, "Spotify") || !slices.Contains(got.Excluded, "KeePassXC") {
		t.Errorf("old settings, merged: %+v", got)
	}

	loadSettings(old).Update(func(s *Settings) {
		s.Excluded = slices.DeleteFunc(s.Excluded, func(a string) bool { return a == "1Password" })
	})
	if slices.Contains(loadSettings(old).Get().Excluded, "1Password") {
		t.Error("a default turned back on came back")
	}
}

// TestBankDefaults keeps the default banks out of the user's list: a list a
// build copied them into loses them, still excluded; one removed stays
// removed, and comes back when added.
func TestBankDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"Rejections": ["Spotify"], "ExcludedDomains": ["example.com", "chase.com", "anz.co.nz"], "Defaults": 2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := loadSettings(path).Get()
	if !slices.Equal(got.ExcludedDomains, []string{"example.com"}) {
		t.Errorf("own domains %v, want only example.com", got.ExcludedDomains)
	}
	if all := got.AllExcludedDomains(); !slices.Contains(all, "chase.com") || !slices.Contains(all, "example.com") {
		t.Errorf("all domains without chase.com or example.com")
	}
	if slices.Contains(got.Excluded, "1Password") {
		t.Error("a password manager turned back on came back")
	}

	loadSettings(path).Update(func(s *Settings) { s.RemovedDefaultDomains = []string{"chase.com"} })
	if slices.Contains(loadSettings(path).Get().AllExcludedDomains(), "chase.com") {
		t.Error("a removed bank came back")
	}
}
