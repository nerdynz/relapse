package main

import (
	"testing"
	"time"
)

func TestGlanceEntries(t *testing.T) {
	p := func(start, end, project, desc, status string) periodSummary {
		return periodSummary{Start: "2026-12-30T" + start + ":00+13:00", End: "2026-12-30T" + end + ":00+13:00", Captures: 20,
			captureSummary: captureSummary{Project: project, Description: desc, Status: status}}
	}
	got := glanceEntries([]periodSummary{
		// Back to back, same project and description: still separate.
		p("09:00", "09:15", "relapse", "Image hints", ""),
		p("09:15", "09:30", "relapse", "Image hints", ""),
		p("09:30", "09:45", "cliq", "Time entries", ""),
		// No summary: skipped.
		p("09:45", "10:00", "", "", "declined"),
	})
	if len(got) != 3 {
		t.Fatalf("%d entries, want 3, one a period: %+v", len(got), got)
	}
	for i, w := range []string{"9:00", "9:15", "9:30"} {
		if e := got[i]; e.Start.Format("3:04") != w || e.End.Sub(e.Start) != 15*time.Minute {
			t.Errorf("entry %d: %s–%s, want the period from %s", i, e.Start.Format("3:04"), e.End.Format("3:04"), w)
		}
	}
	// Captured time, not period length: 10 of 15 minutes.
	if d := got[0].Captured; formatDuration(d) != "10m" || formatDuration(d*9) != "1h 30m" {
		t.Errorf("durations %s, %s; want 10m, 1h 30m", formatDuration(d), formatDuration(d*9))
	}
}

func TestBestCapture(t *testing.T) {
	caps := []entryCapture{
		{RowNum: 0, App: "Slack", Title: "general", TextLen: 900},
		{RowNum: 1, App: "Slack", Title: "general", TextLen: 900},
		{RowNum: 2, App: "Slack", Title: "general", TextLen: 900},
		{RowNum: 3, App: "Zed", Title: "periods.go — relapse", TextLen: 200},
		{RowNum: 4, App: "Zed", Title: "periods.go — relapse", TextLen: 800},
		{RowNum: 5, App: "1Password", Title: "relapse", TextLen: 5000},
	}
	// Window naming the project beats the longest window; most text wins ties.
	if i := bestCapture(caps, glanceEntry{Project: "relapse"}, []string{"1Password"}); i != 4 {
		t.Errorf("for relapse: %d, want 4", i)
	}
	// No name match: longest window wins.
	if i := bestCapture(caps, glanceEntry{Project: "cliq"}, []string{"1Password"}); i != 0 {
		t.Errorf("for cliq: %d, want 0", i)
	}
	if i := bestCapture(caps[5:], glanceEntry{}, []string{"1Password"}); i != -1 {
		t.Errorf("of an app excluded alone: %d, want -1", i)
	}
}
