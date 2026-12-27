package timereport

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// kt is a Kyiv wall-clock time in late November 2026 (Mon 23 … Sun 29).
func kt(day, hour, min int) time.Time {
	return time.Date(2026, 11, day, hour, min, 0, 0, kyiv)
}

func moves(steps ...any) []tasks.HistoryItem {
	var out []tasks.HistoryItem
	for i := 0; i < len(steps); i += 2 {
		out = append(out, tasks.HistoryItem{To: steps[i].(string), At: steps[i+1].(time.Time)})
	}
	return out
}

func week() Period { return Period{From: kt(23, 0, 0), To: kt(30, 0, 0)} }

func minutesOf(ss []span) int {
	var d time.Duration
	for _, s := range ss {
		d += s.to.Sub(s.from)
	}
	return int(d / time.Minute)
}

func TestInProgressSpans(t *testing.T) {
	now := kt(27, 12, 0)
	tk := tasks.Task{History: moves(
		tasks.StatusDraft, kt(23, 8, 0),
		tasks.StatusInProgress, kt(23, 10, 0),
		tasks.StatusBlocked, kt(23, 11, 0), // waiting: not counted
		tasks.StatusInProgress, kt(23, 14, 0),
		tasks.StatusAwaitingReview, kt(23, 15, 30), // waiting for review: not counted
		tasks.StatusInProgress, kt(24, 9, 0), // sent back: a new stretch
		tasks.StatusClosed, kt(24, 10, 0),
	)}
	got := inProgressSpans(tk, now)
	if len(got) != 3 || minutesOf(got) != 60+90+60 {
		t.Errorf("spans = %v (%d min)", got, minutesOf(got))
	}

	open := tasks.Task{History: moves(tasks.StatusInProgress, kt(27, 10, 0))}
	if got := inProgressSpans(open, now); minutesOf(got) != 120 {
		t.Errorf("still in progress: %d min, want up to now", minutesOf(got))
	}

	// Sent back from review it waits in awaiting_start: nothing counts until
	// the doer presses Start.
	back := tasks.Task{History: moves(
		tasks.StatusInProgress, kt(23, 10, 0),
		tasks.StatusAwaitingReview, kt(23, 11, 0),
		tasks.StatusAwaitingStart, kt(23, 12, 0),
		tasks.StatusInProgress, kt(24, 9, 0),
		tasks.StatusAwaitingReview, kt(24, 9, 30),
		tasks.StatusAwaitingStart, kt(24, 10, 0), // sent back again, not started yet
	)}
	if got := inProgressSpans(back, now); len(got) != 2 || minutesOf(got) != 60+30 {
		t.Errorf("sent back: spans = %v (%d min), want only the started stretches", got, minutesOf(got))
	}
}

func TestWorkingHoursAndWeekend(t *testing.T) {
	w := defaultWorkDay()
	// In progress from Friday 17:00 to Monday 10:00: an hour on Friday,
	// nothing on the weekend, an hour on Monday.
	tk := tasks.Task{History: moves(tasks.StatusInProgress, kt(27, 17, 0), tasks.StatusClosed, time.Date(2026, 11, 30, 10, 0, 0, 0, kyiv))}
	p := Period{From: kt(23, 0, 0), To: time.Date(2026, 12, 1, 0, 0, 0, 0, kyiv)}
	got := workingSpans(tk, w.windows(p, kyiv), kt(30, 23, 0))
	if minutesOf(got) != 120 {
		t.Errorf("got %d min over %v, want 120", minutesOf(got), got)
	}
	// Cut by the period: only Friday's hour belongs to this week.
	if got := workingSpans(tk, w.windows(week(), kyiv), kt(30, 23, 0)); minutesOf(got) != 60 {
		t.Errorf("week cut: %d min", minutesOf(got))
	}
}

func TestDaylightSavingDayStillStartsAtNine(t *testing.T) {
	// 2026-10-25 (Sunday) is the autumn change in Kyiv; Monday 26 still
	// opens at 9:00 and lasts nine hours.
	w := defaultWorkDay()
	p := Period{From: time.Date(2026, 10, 26, 0, 0, 0, 0, kyiv), To: time.Date(2026, 10, 27, 0, 0, 0, 0, kyiv)}
	ws := w.windows(p, kyiv)
	if len(ws) != 1 || ws[0].from.Hour() != 9 || ws[0].to.Sub(ws[0].from) != 9*time.Hour {
		t.Errorf("windows = %v", ws)
	}
}

func TestSnoozeIsSubtracted(t *testing.T) {
	until := kt(24, 12, 0)
	later := kt(25, 12, 0)
	tk := tasks.Task{
		History: moves(tasks.StatusInProgress, kt(23, 9, 0), tasks.StatusClosed, kt(25, 18, 0)),
		SnoozeLog: []tasks.SnoozeEvent{
			// Deferred Monday 12:00 until Tuesday 12:00 …
			{Via: tasks.SnoozeViaSet, At: kt(23, 12, 0), Until: &until},
			// … the sweeper's own row a few minutes late changes nothing.
			{Via: tasks.SnoozeViaDue, At: kt(24, 12, 4), Until: &until},
			// Deferred again Wednesday 10:00 until Thursday, cancelled at 11:00.
			{Via: tasks.SnoozeViaSet, At: kt(25, 10, 0), Until: &later},
			{Via: tasks.SnoozeViaCancel, At: kt(25, 11, 0)},
		},
	}
	got := workingSpans(tk, defaultWorkDay().windows(week(), kyiv), kt(29, 0, 0))
	// Mon 9–12 (3h), Tue 12–18 (6h), Wed 9–10 and 11–18 (8h).
	if minutesOf(got) != (3+6+8)*60 {
		t.Errorf("got %d min over %v", minutesOf(got), got)
	}
}

func TestSnoozeMovedWhileAsleep(t *testing.T) {
	first, second := kt(24, 18, 0), kt(23, 15, 0)
	tk := tasks.Task{
		History: moves(tasks.StatusInProgress, kt(23, 9, 0), tasks.StatusClosed, kt(23, 18, 0)),
		SnoozeLog: []tasks.SnoozeEvent{
			{Via: tasks.SnoozeViaSet, At: kt(23, 10, 0), Until: &first},
			// Re-deferred at 11:00 to 15:00: asleep 10–15 in all.
			{Via: tasks.SnoozeViaSet, At: kt(23, 11, 0), Until: &second},
		},
	}
	got := workingSpans(tk, defaultWorkDay().windows(week(), kyiv), kt(29, 0, 0))
	if minutesOf(got) != 60+180 {
		t.Errorf("got %d min over %v, want 9–10 and 15–18", minutesOf(got), got)
	}
}

func TestShareSplitsParallelWork(t *testing.T) {
	got := share(map[string][]span{
		"A": {{kt(23, 9, 0), kt(23, 13, 0)}},
		"B": {{kt(23, 11, 0), kt(23, 15, 0)}},
	})
	// 9–11 A alone, 11–13 shared, 13–15 B alone.
	if got["A"] != 3*3600 || got["B"] != 3*3600 {
		t.Errorf("share = %v", got)
	}
}

func TestToMinutesNeverExceedsTheTotal(t *testing.T) {
	// Three tasks sharing 10 minutes: 200 s each.
	got := toMinutes(map[string]float64{"A": 200, "B": 200, "C": 200})
	if got["A"]+got["B"]+got["C"] != 10 {
		t.Errorf("minutes = %v, want 10 in all", got)
	}
	if got := toMinutes(map[string]float64{"A": 20}); len(got) != 0 {
		t.Errorf("a third of a minute: %v", got)
	}
}

func TestAutoTime(t *testing.T) {
	me := []tasks.Person{{Email: "Dev@x"}}
	both := []tasks.Person{{Email: "dev@x"}, {Email: "qa@x"}}
	ts := []tasks.Task{
		{ID: "T1", Title: "One", LinkedProjectID: "P1", Responsible: me,
			History: moves(tasks.StatusInProgress, kt(23, 9, 0), tasks.StatusClosed, kt(23, 13, 0))},
		{ID: "T2", Title: "Two", Responsible: both,
			History: moves(tasks.StatusInProgress, kt(23, 11, 0), tasks.StatusAwaitingReview, kt(23, 15, 0))},
		{ID: "T3", Title: "Secret", Restricted: true, Responsible: me,
			History: moves(tasks.StatusInProgress, kt(24, 9, 0), tasks.StatusClosed, kt(24, 10, 0))},
		{ID: "T4", Title: "Someone else's", Responsible: []tasks.Person{{Email: "other@x"}},
			History: moves(tasks.StatusInProgress, kt(23, 9, 0), tasks.StatusClosed, kt(23, 18, 0))},
	}
	people := map[string]bool{"dev@x": true, "qa@x": true}
	got := autoTime(ts, people, week(), defaultWorkDay(), kyiv, kt(29, 0, 0), func(t tasks.Task) bool { return !t.Restricted })

	by := map[string]autoShare{}
	for _, a := range got {
		key := a.Author + "/" + a.TaskID
		if a.Hidden {
			key = a.Author + "/hidden"
		}
		by[key] = a
	}
	// dev: 9–11 T1 alone, 11–13 shared with T2, 13–15 T2 alone.
	if by["dev@x/T1"].Minutes != 180 || by["dev@x/T2"].Minutes != 180 {
		t.Errorf("dev = %+v", by)
	}
	// qa has only T2, the whole 11–15.
	if by["qa@x/T2"].Minutes != 240 {
		t.Errorf("qa = %+v", by["qa@x/T2"])
	}
	if h := by["dev@x/hidden"]; h.Minutes != 60 || h.TaskID != "" || h.TaskTitle != "" {
		t.Errorf("hidden leaks or misses: %+v", h)
	}
	if _, ok := by["other@x/T4"]; ok {
		t.Error("someone outside the report counted")
	}
	if by["dev@x/T1"].ProjectID != "P1" {
		t.Errorf("project lost: %+v", by["dev@x/T1"])
	}
}

func TestParseWorkDay(t *testing.T) {
	w, err := ParseWorkDay("08:30", "17:00", []int{1, 2, 3, 4, 5, 6})
	if err != nil || w.Start != 8*time.Hour+30*time.Minute || !w.Days[time.Saturday] || w.Days[time.Sunday] {
		t.Errorf("w = %+v, err %v", w, err)
	}
	for _, bad := range []struct {
		start, end string
		days       []int
	}{
		{"18:00", "09:00", []int{1}},
		{"9", "18:00", []int{1}},
		{"09:00", "18:00", nil},
		{"09:00", "18:00", []int{0}},
	} {
		if _, err := ParseWorkDay(bad.start, bad.end, bad.days); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}
