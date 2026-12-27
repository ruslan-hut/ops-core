package timereport

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

var kyiv = mustLoc("Europe/Kyiv")

func mustLoc(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}

func TestParsePeriod(t *testing.T) {
	now := time.Date(2026, 11, 24, 23, 30, 0, 0, time.UTC) // already the 25th in Kyiv
	tests := []struct {
		name, from, to   string
		wantFrom, wantTo string
		err              bool
	}{
		{name: "default is this month to today, local", wantFrom: "2026-11-01", wantTo: "2026-11-25"},
		{name: "explicit", from: "2026-10-01", to: "2026-10-31", wantFrom: "2026-10-01", wantTo: "2026-10-31"},
		{name: "one day", from: "2026-10-05", to: "2026-10-05", wantFrom: "2026-10-05", wantTo: "2026-10-05"},
		{name: "only from", from: "2026-11-10", wantFrom: "2026-11-10", wantTo: "2026-11-25"},
		{name: "only to: its month's 1st", to: "2026-10-20", wantFrom: "2026-10-01", wantTo: "2026-10-20"},
		{name: "reversed", from: "2026-11-10", to: "2026-11-01", err: true},
		{name: "garbage", from: "10.11.2026", err: true},
		{name: "a year is fine", from: "2025-11-25", to: "2026-11-25", wantFrom: "2025-11-25", wantTo: "2026-11-25"},
		{name: "past a year", from: "2025-01-01", to: "2026-11-25", err: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := parsePeriod(tt.from, tt.to, now, kyiv)
			if tt.err {
				if !errors.Is(err, errBadPeriod) {
					t.Fatalf("err = %v, want ErrBadPeriod", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if p.FromDay() != tt.wantFrom || p.ToDay() != tt.wantTo {
				t.Errorf("got %s..%s, want %s..%s", p.FromDay(), p.ToDay(), tt.wantFrom, tt.wantTo)
			}
			if p.From.Location() != kyiv || p.From.Hour() != 0 {
				t.Errorf("from %v is not local midnight", p.From)
			}
		})
	}
}

func ptr(t time.Time) *time.Time { return &t }

func TestEntryDay(t *testing.T) {
	// Written on the 2nd, started late on the 1st local time: the 1st.
	started := time.Date(2026, 10, 31, 22, 30, 0, 0, time.UTC) // 00:30 on Nov 1 in Kyiv
	e := tasks.TimeEntry{StartedAt: &started, At: time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)}
	if got := entryDay(e, kyiv).Format(time.DateOnly); got != "2026-11-01" {
		t.Errorf("by StartedAt: %s", got)
	}
	e.StartedAt = nil
	if got := entryDay(e, kyiv).Format(time.DateOnly); got != "2026-11-02" {
		t.Errorf("by At: %s", got)
	}
}

func entry(id, author string, minutes int, at time.Time) tasks.TimeEntry {
	return tasks.TimeEntry{ID: id, Author: author, Name: author, Minutes: minutes, Source: tasks.TimeSourceManual, At: at, Comment: "c-" + id}
}

func fixture() []tasks.Task {
	nov := func(d, h int) time.Time { return time.Date(2026, 11, d, h, 0, 0, 0, time.UTC) }
	return []tasks.Task{
		{ID: "T1", Title: "Open one", Status: tasks.StatusInProgress, LinkedProjectID: "P1", TimeSpentMinutes: 90 + 30 + 15,
			TimeEntries: []tasks.TimeEntry{
				entry("a", "Me@x", 90, nov(3, 10)),
				entry("b", "other@x", 30, nov(3, 11)),
				entry("c", "me@x", 15, time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)), // before the period
			}},
		{ID: "T2", Title: "Archived", Status: tasks.StatusArchived, TimeSpentMinutes: 60,
			TimeEntries: []tasks.TimeEntry{entry("d", "me@x", 60, nov(10, 10))}},
		{ID: "T3", Title: "Secret", Status: tasks.StatusClosed, LinkedProjectID: "P2", Restricted: true, TimeSpentMinutes: 45 + 5,
			TimeEntries: []tasks.TimeEntry{entry("e", "me@x", 45, nov(12, 10)), entry("f", "me@x", 5, nov(13, 10))}},
		{ID: "T4", Title: "Second secret", Restricted: true, TimeSpentMinutes: 10,
			TimeEntries: []tasks.TimeEntry{entry("g", "me@x", 10, nov(14, 10))}},
	}
}

func novPeriod() Period {
	return Period{From: time.Date(2026, 11, 1, 0, 0, 0, 0, kyiv), To: time.Date(2026, 12, 1, 0, 0, 0, 0, kyiv)}
}

func TestCollectAndGroup(t *testing.T) {
	canView := func(t tasks.Task) bool { return !t.Restricted }
	rows := collect(fixture(), map[string]bool{"me@x": true}, novPeriod(), kyiv, canView)

	total, n := totals(rows)
	if total != 90+60+45+5+10 || n != 5 {
		t.Fatalf("totals = %d/%d", total, n)
	}

	names := map[string]string{"P1": "Alpha"}
	byTask := byTask(pieces(rows, nil), names)
	if len(byTask) != 3 {
		t.Fatalf("tasks = %+v, want T1, T2 and one hidden line", byTask)
	}
	if byTask[0].TaskID != "T1" || byTask[0].ProjectName != "Alpha" || byTask[0].Minutes != 90 {
		t.Errorf("first = %+v", byTask[0])
	}
	var hidden TaskLine
	for _, l := range byTask {
		if l.Hidden {
			hidden = l
		}
	}
	if hidden.Minutes != 60 || hidden.Entries != 3 || hidden.TaskID != "" || hidden.Title != "" || hidden.ProjectID != "" {
		t.Errorf("hidden line leaks or misses: %+v", hidden)
	}

	byProject := byProject(pieces(rows, nil), names)
	got := map[string]int{}
	for _, p := range byProject {
		key := p.ProjectID
		if p.Hidden {
			key = "hidden"
		}
		got[key] = p.Minutes
	}
	if got["P1"] != 90 || got[""] != 60 || got["hidden"] != 60 || len(got) != 3 {
		t.Errorf("by project = %v", got)
	}

	recs := records(rows, names)
	if recs[0].ID != "g" || recs[len(recs)-1].ID != "a" {
		t.Errorf("records not newest first: %s..%s", recs[0].ID, recs[len(recs)-1].ID)
	}
	for _, r := range recs {
		if r.Hidden && (r.Comment != "" || r.TaskTitle != "") {
			t.Errorf("hidden record leaks: %+v", r)
		}
	}

	if f := filterProject(rows, "P1"); len(f) != 1 {
		t.Errorf("project filter = %d rows", len(f))
	}
	if f := filterProject(rows, "-"); len(f) != 1 || f[0].TaskID != "T2" {
		t.Errorf("no-project filter = %+v", f)
	}
}

// Over all time and every author, the report is the task's own total.
func TestTotalsMatchTimeSpent(t *testing.T) {
	all := Period{From: time.Date(2000, 1, 1, 0, 0, 0, 0, kyiv), To: time.Date(2100, 1, 1, 0, 0, 0, 0, kyiv)}
	for _, tk := range fixture() {
		authors := map[string]bool{}
		for _, e := range tk.TimeEntries {
			authors[strings.ToLower(e.Author)] = true
		}
		rows := collect([]tasks.Task{tk}, authors, all, kyiv, func(tasks.Task) bool { return true })
		if m, _ := totals(rows); m != tk.TimeSpentMinutes {
			t.Errorf("%s: report %d, task %d", tk.ID, m, tk.TimeSpentMinutes)
		}
	}
}

func TestHours(t *testing.T) {
	for m, want := range map[int]float64{0: 0, 1: 0.02, 30: 0.5, 50: 0.83, 90: 1.5, 125: 2.08} {
		if got := hours(m); got != want {
			t.Errorf("Hours(%d) = %v, want %v", m, got, want)
		}
	}
}

func TestFileName(t *testing.T) {
	p := Period{From: time.Date(2026, 11, 1, 0, 0, 0, 0, kyiv), To: time.Date(2026, 11, 25, 0, 0, 0, 0, kyiv)}
	if got := fileName("Ivan.Petrenko+x", p, "tasks"); got != "time_ivan.petrenko-x_2026-11-01_2026-11-24_tasks.xlsx" {
		t.Errorf("got %s", got)
	}
	if got := fileName("", p, "entries"); got != "time_person_2026-11-01_2026-11-24_entries.xlsx" {
		t.Errorf("got %s", got)
	}
}

func TestEntryFlag(t *testing.T) {
	timer := func(min int) tasks.TimeEntry { return tasks.TimeEntry{Minutes: min, Source: tasks.TimeSourceTimer} }
	cut := timer(600)
	cut.Truncated, cut.AutoStopped = true, tasks.TimerStopEndOfDay
	stopped := timer(480)
	stopped.AutoStopped = tasks.TimerStopEndOfDay
	for _, c := range []struct {
		name string
		e    tasks.TimeEntry
		want string
	}{
		{"cut wins over stopped", cut, FlagTruncated},
		{"stopped at day end", stopped, FlagAutoStopped},
		{"a forgotten clock from before the cap", timer(8781), FlagLong},
		{"exactly 10 hours", timer(600), ""},
		{"a long manual entry is the person's own number", tasks.TimeEntry{Minutes: 900, Source: tasks.TimeSourceManual}, ""},
	} {
		if got := entryFlag(c.e); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}

	rows := []Row{{TaskID: "T1", Author: "a@x", Entry: timer(8781)}, {TaskID: "T1", Author: "a@x", Entry: timer(30)}}
	if n := flaggedCount(rows); n != 1 {
		t.Errorf("flagged %d", n)
	}
	lines := byTask(pieces(rows, nil), nil)
	if len(lines) != 1 || lines[0].Flagged != 1 || lines[0].Entries != 2 {
		t.Errorf("task line %+v", lines)
	}
	if recs := records(rows, nil); recs[0].Flag == "" && recs[1].Flag == "" {
		t.Errorf("records carry no flag: %+v", recs)
	}
}
