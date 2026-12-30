package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWritePeriodSummaries(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv := &server{db: db, settings: newSettings(Settings{Excluded: []string{"1Password"}, ReadText: true, Summaries: true})}
	ctx := context.Background()
	for _, c := range []struct{ dt, path, app, title, text string }{
		// 10:00 to 10:15: mostly Zed, a look at Mail, and 1Password.
		{"2026-12-27T10:00:00+13:00", "a.webp", "Zed", "tax.go — invoice-api", "func tax()\nFile Edit View\n12"},
		{"2026-12-27T10:00:30+13:00", "a.webp", "Zed", "tax.go — invoice-api", "func tax()\nFile Edit View\n12"},
		{"2026-12-27T10:05:00+13:00", "b.webp", "1Password", "Vault", "secret password"},
		{"2026-12-27T10:14:30+13:00", "c.webp", "Mail", "Invoice from Acme", "Dear Bob\nFile Edit View"},
		// 10:15 to 10:30: Mail alone.
		{"2026-12-27T10:15:00+13:00", "d.webp", "Mail", "Offsite", "See you there"},
		// 10:30, not over yet.
		{"2026-12-27T10:30:00+13:00", "e.webp", "Zed", "", ""},
	} {
		db.MustExec(`INSERT INTO capture (row_num, dt, bod, fullpath, app_name, window_title) VALUES (0, ?, '2026-12-27T00:00:00+13:00', ?, ?, ?)`,
			c.dt, c.path, c.app, c.title)
		db.MustExec(`INSERT OR IGNORE INTO capture_text (fullpath, text) VALUES (?, ?)`, c.path, c.text)
	}
	// Every capture's summary written but 10:15's.
	for _, c := range []struct{ path, hint string }{
		{"a.webp", "Code editor with Go"}, {"b.webp", ""}, {"c.webp", "An email from Acme"}, {"e.webp", ""},
	} {
		db.MustExec(`INSERT INTO capture_summary (fullpath, hint) VALUES (?, ?)`, c.path, c.hint)
	}
	now, _ := time.Parse(time.RFC3339, "2026-12-27T10:31:00+13:00")

	model := &fakeModel{}
	// 10:15 waits for its capture's summary; 10:00 is not looked at before it.
	if err := srv.writePeriodSummary(ctx, model, now); !errors.Is(err, errNoSummaryToWrite) || len(model.periods) != 0 {
		t.Fatalf("with 10:15's capture not summarised: %v, asked of %d", err, len(model.periods))
	}
	// Then goes without.
	now = now.Add(periodWait)
	for range 5 {
		if err := srv.writePeriodSummary(ctx, model, now); errors.Is(err, errNoSummaryToWrite) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	// The newest over first; none of the period not over.
	if len(model.periods) != 2 {
		t.Fatalf("asked of %d periods, want 2: %+v", len(model.periods), model.periods)
	}
	if w := model.periods[0].Windows; len(w) != 1 || w[0].App != "Mail" {
		t.Errorf("10:15 windows %+v, want Mail", w)
	}
	p := model.periods[1]
	if len(p.Windows) != 2 || p.Windows[0].App != "Zed" || p.Windows[0].Captures != 2 || p.Windows[1].Title != "Invoice from Acme" {
		t.Errorf("10:00 windows %+v, want Zed for 2 captures, then Mail", p.Windows)
	}
	// Each line once, none of 1Password, none without words.
	if p.Text != "func tax()\nFile Edit View\nDear Bob\n" {
		t.Errorf("10:00 text %q", p.Text)
	}
	if strings.Join(p.Hints, "|") != "Code editor with Go|An email from Acme" {
		t.Errorf("10:00 hints %q, want each capture's, none of 1Password", p.Hints)
	}

	got, err := srv.LoadPeriodSummaries(ctx, time.Date(2026, 12, 27, 0, 0, 0, 0, now.Location()))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Start != "2026-12-27T10:00:00+13:00" || got[0].End != "2026-12-27T10:15:00+13:00" ||
		got[0].Captures != 4 || got[0].Description != "Period in Zed" || got[1].Start != "2026-12-27T10:15:00+13:00" {
		t.Errorf("loaded %+v", got)
	}
}

func TestPeriodShownText(t *testing.T) {
	// Far more text than the model takes: some of the last capture's too.
	long := strings.Repeat("words of a very long line\n", 1000)
	in := periodShown([]periodCapture{
		{Fullpath: "a", App: "Zed", Text: long},
		{Fullpath: "b", App: "Zed", Text: strings.ReplaceAll(long, "words", "other")},
	}, nil)
	if len(in.Text) > periodTextChars || !strings.Contains(in.Text, "words of") || !strings.Contains(in.Text, "other words") && !strings.Contains(in.Text, "other of") {
		t.Errorf("text of %d chars, want at most %d from both captures", len(in.Text), periodTextChars)
	}
	if in.Windows[0].Captures != 2 {
		t.Errorf("windows %+v", in.Windows)
	}
}

func TestPeriodShownHints(t *testing.T) {
	// More seen than fits: taken from across the period, not its start alone.
	var caps []periodCapture
	for i := range 40 {
		caps = append(caps, periodCapture{Fullpath: string(rune('a' + i)), App: "Figma",
			Hint: strings.Repeat("x", 90) + string(rune('A'+i))})
	}
	in := periodShown(caps, nil)
	n := 0
	for _, h := range in.Hints {
		n += len(h) + 1
	}
	if n > periodHintChars || len(in.Hints) < 5 || in.Hints[0] != caps[0].Hint || in.Hints[len(in.Hints)-1] == caps[len(in.Hints)-1].Hint {
		t.Errorf("%d hints of %d chars, want them spread across the period within %d", len(in.Hints), n, periodHintChars)
	}
}
