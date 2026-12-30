package main

import (
	"testing"
)

func TestTimesheetEntries(t *testing.T) {
	p := func(start, end, project, desc, status string) periodSummary {
		return periodSummary{Start: "2026-12-30T" + start + ":00+13:00", End: "2026-12-30T" + end + ":00+13:00", Captures: 20,
			captureSummary: captureSummary{Project: project, Description: desc, Status: status}}
	}
	got := timesheetEntries([]periodSummary{
		// Back to back on relapse: one entry, each description once.
		p("09:00", "09:15", "relapse", "Period summaries", ""),
		p("09:15", "09:30", "relapse", "Image hints", ""),
		p("09:30", "09:45", "relapse", "Image hints", ""),
		// Another project, then relapse again after it: entries of their own.
		p("09:45", "10:00", "cliq", "Time entries", ""),
		p("10:00", "10:15", "relapse", "Timesheet panel", ""),
		// Not back to back: its own.
		p("10:30", "10:45", "relapse", "Timesheet panel", ""),
		// No project: never merged.
		p("10:45", "11:00", "", "Email", ""),
		p("11:00", "11:15", "", "Email", ""),
		// No summary: left out.
		p("11:15", "11:30", "", "", "declined"),
	})
	want := []struct {
		start, end string
		descs      int
	}{{"9:00", "9:45", 2}, {"9:45", "10:00", 1}, {"10:00", "10:15", 1}, {"10:30", "10:45", 1}, {"10:45", "11:00", 1}, {"11:00", "11:15", 1}}
	if len(got) != len(want) {
		t.Fatalf("%d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		e := got[i]
		if e.Start.Format("3:04") != w.start || e.End.Format("3:04") != w.end || len(e.Descriptions) != w.descs {
			t.Errorf("entry %d: %s–%s %q, want %s–%s with %d descriptions", i,
				e.Start.Format("3:04"), e.End.Format("3:04"), e.Descriptions, w.start, w.end, w.descs)
		}
	}
	// The time captured, not the periods': 10 minutes of each 15.
	if d := got[0].Captured; formatDuration(d) != "30m" || formatDuration(d*3) != "1h 30m" {
		t.Errorf("durations %s, %s; want 30m, 1h 30m", formatDuration(d), formatDuration(d*3))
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
	// The project's window, over the one in front longer; the most text of it.
	if i := bestCapture(caps, timesheetEntry{Project: "relapse"}, []string{"1Password"}); i != 4 {
		t.Errorf("for relapse: %d, want 4", i)
	}
	// Naming nothing: the window in front longest.
	if i := bestCapture(caps, timesheetEntry{Project: "cliq"}, []string{"1Password"}); i != 0 {
		t.Errorf("for cliq: %d, want 0", i)
	}
	if i := bestCapture(caps[5:], timesheetEntry{}, []string{"1Password"}); i != -1 {
		t.Errorf("of an app excluded alone: %d, want -1", i)
	}
}
