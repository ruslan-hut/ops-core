package tasks

import (
	"testing"
	"time"
)

func TestAddWorkday(t *testing.T) {
	UseWorkCalendar(time.UTC, [7]bool{})
	t.Cleanup(func() { calendar.Store(nil) })
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC) } // 7 Dec 2026 is a Monday
	for _, c := range []struct {
		name     string
		from, to time.Time
	}{
		{"monday", at(7, 15), at(8, 15)},
		{"thursday", at(10, 15), at(11, 15)},
		{"friday to monday", at(11, 15), at(14, 15)},
		{"saturday to monday", at(12, 15), at(14, 15)},
		{"sunday to monday", at(13, 15), at(14, 15)},
	} {
		if got := AddWorkday(c.from); !got.Equal(c.to) {
			t.Errorf("%s: AddWorkday(%v) = %v, want %v", c.name, c.from, got, c.to)
		}
	}
}

func TestAddWorkdayInOpsCoreZone(t *testing.T) {
	kyiv, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Skip(err)
	}
	UseWorkCalendar(kyiv, [7]bool{})
	t.Cleanup(func() { calendar.Store(nil) })
	// Friday 23:30 in Kyiv is still Friday there, though Friday 21:30 UTC.
	fri := time.Date(2026, 12, 11, 23, 30, 0, 0, kyiv)
	want := time.Date(2026, 12, 14, 23, 30, 0, 0, kyiv)
	if got := AddWorkday(fri.UTC()); !got.Equal(want) {
		t.Errorf("AddWorkday = %v, want %v", got.In(kyiv), want)
	}
}

// The doer and the reviewer: a deadline counts against the doer only while the
// work is theirs, and a review is late only past max(deadline, handed in + one
// working day).
func TestOverdueForDoerAndReviewer(t *testing.T) {
	UseWorkCalendar(time.UTC, [7]bool{})
	t.Cleanup(func() { calendar.Store(nil) })
	at := func(d, h int) *time.Time { x := time.Date(2026, 12, d, h, 0, 0, 0, time.UTC); return &x } // Mon 7 Dec
	reviewer := &Person{Email: "lead@x"}
	for _, c := range []struct {
		name         string
		task         Task
		now          time.Time
		doer, review bool
	}{
		{"in work before deadline", Task{Status: StatusInProgress, Deadline: at(8, 16)}, *at(8, 12), false, false},
		{"in work past deadline", Task{Status: StatusInProgress, Deadline: at(8, 16)}, *at(8, 17), true, false},
		{"blocked past deadline", Task{Status: StatusBlocked, Deadline: at(8, 16)}, *at(9, 9), true, false},
		{"closed past deadline", Task{Status: StatusClosed, Deadline: at(8, 16)}, *at(9, 9), false, false},
		{"no deadline", Task{Status: StatusInProgress}, *at(9, 9), false, false},
		// Handed in an hour before the deadline: the reviewer has a working day.
		{"handed in before deadline, deadline passed, within grace",
			Task{Status: StatusAwaitingReview, Reviewer: reviewer, Deadline: at(8, 16), ReviewRequestedAt: at(8, 15)},
			*at(8, 17), false, false},
		{"handed in before deadline, past grace",
			Task{Status: StatusAwaitingReview, Reviewer: reviewer, Deadline: at(8, 16), ReviewRequestedAt: at(8, 15)},
			*at(9, 16), false, true},
		// Handed in days ahead: the deadline is the later bound.
		{"handed in early, before deadline",
			Task{Status: StatusAwaitingReview, Reviewer: reviewer, Deadline: at(11, 16), ReviewRequestedAt: at(7, 10)},
			*at(10, 10), false, false},
		{"handed in early, past deadline",
			Task{Status: StatusAwaitingReview, Reviewer: reviewer, Deadline: at(11, 16), ReviewRequestedAt: at(7, 10)},
			*at(11, 17), false, true},
		// Handed in after the deadline (the doer's miss was recorded while in
		// work): the reviewer still gets their working day.
		{"handed in after deadline, within grace",
			Task{Status: StatusAwaitingReview, Reviewer: reviewer, Deadline: at(8, 16), ReviewRequestedAt: at(9, 10)},
			*at(9, 18), false, false},
		{"handed in after deadline, past grace",
			Task{Status: StatusAwaitingReview, Reviewer: reviewer, Deadline: at(8, 16), ReviewRequestedAt: at(9, 10)},
			*at(10, 11), false, true},
		{"handed in on friday, monday morning",
			Task{Status: StatusAwaitingReview, Reviewer: reviewer, Deadline: at(11, 16), ReviewRequestedAt: at(11, 15)},
			*at(14, 9), false, false},
		{"hand-in time unknown counts from the deadline",
			Task{Status: StatusAwaitingReview, Reviewer: reviewer, Deadline: at(8, 16)},
			*at(8, 17), false, true},
		{"review without deadline", Task{Status: StatusAwaitingReview, Reviewer: reviewer, ReviewRequestedAt: at(1, 9)},
			*at(9, 9), false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.task.OverdueForDoer(c.now); got != c.doer {
				t.Errorf("OverdueForDoer = %v, want %v", got, c.doer)
			}
			if got := c.task.ReviewOverdue(c.now); got != c.review {
				t.Errorf("ReviewOverdue = %v, want %v", got, c.review)
			}
		})
	}
}

// Work sent back gets the time the doer had left when they handed it in,
// counted from the return, never less than a working day and never earlier
// than the deadline it had.
func TestDeadlineAfterReturn(t *testing.T) {
	UseWorkCalendar(time.UTC, [7]bool{})
	t.Cleanup(func() { calendar.Store(nil) })
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC) } // Mon 7 Dec
	ptr := func(x time.Time) *time.Time { return &x }
	for _, c := range []struct {
		name      string
		deadline  time.Time
		submitted *time.Time
		returned  time.Time
		want      time.Time
		moved     bool
	}{
		{"returned before deadline, two days had been left",
			at(10, 16), ptr(at(8, 16)), at(9, 10), at(11, 10), true},
		{"returned after deadline, two days had been left",
			at(10, 16), ptr(at(8, 16)), at(11, 10), at(14, 10), true}, // 48h from Friday is Sunday: a working day floors it
		{"handed in an hour before, returned at once: a working day",
			at(8, 16), ptr(at(8, 15)), at(8, 15), at(9, 15), true},
		{"handed in after the deadline: a working day from the return",
			at(8, 16), ptr(at(9, 10)), at(10, 12), at(11, 12), true},
		{"returned on friday: monday",
			at(11, 16), ptr(at(11, 15)), at(11, 17), at(14, 17), true},
		{"hand-in unknown: a working day",
			at(8, 16), nil, at(9, 12), at(10, 12), true},
		{"returned at the moment of hand-in with days left: unchanged",
			at(10, 16), ptr(at(8, 16)), at(8, 16), at(10, 16), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, moved := DeadlineAfterReturn(c.deadline, c.submitted, c.returned)
			if moved != c.moved || !got.Equal(c.want) {
				t.Errorf("DeadlineAfterReturn = %v, %v; want %v, %v", got, moved, c.want, c.moved)
			}
		})
	}
}

func TestReviewEscalationManager(t *testing.T) {
	leads := map[string]string{"lead@x": "lead@x", "rev@x": "boss-lead@x"}
	chiefs := map[string]string{"lead@x": "chief@x", "rev@x": "chief@x"}
	leadOf := func(e string) string { return leads[e] }
	chiefOf := func(e string) string { return chiefs[e] }
	for _, c := range []struct {
		name string
		task Task
		want string
	}{
		{"the reviewer's team lead", Task{Reviewer: &Person{Email: "rev@x"}}, "boss-lead@x"},
		{"a team lead reviewing: their chief", Task{Reviewer: &Person{Email: "lead@x"}}, "chief@x"},
		{"no reviewer", Task{}, ""},
		{"restricted", Task{Reviewer: &Person{Email: "rev@x"}, Restricted: true}, ""},
		{"closed project, outside the circle",
			Task{Reviewer: &Person{Email: "rev@x"}, ProjectRestricted: true, ProjectPeople: []string{"rev@x", "chief@x"}}, "chief@x"},
	} {
		if got := ReviewEscalationManager(c.task, leadOf, chiefOf); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	if got := ReviewEscalationManager(Task{Reviewer: &Person{Email: "rev@x"}}, nil, nil); got != "" {
		t.Errorf("no tree: got %q", got)
	}
}

func TestLastHandIn(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 12, 7, h, 0, 0, 0, time.UTC) }
	h := []HistoryItem{
		{From: StatusInProgress, To: StatusAwaitingReview, At: at(9)},
		{From: StatusAwaitingReview, To: StatusAwaitingStart, At: at(10)},
		{From: StatusAwaitingStart, To: StatusInProgress, At: at(11)},
		{From: StatusInProgress, To: StatusAwaitingReview, At: at(12)},
	}
	if got := LastHandIn(h); got == nil || !got.Equal(at(12)) {
		t.Errorf("LastHandIn = %v, want %v", got, at(12))
	}
	if got := LastHandIn(h[1:3]); got != nil {
		t.Errorf("LastHandIn without a hand-in = %v", got)
	}
}

func TestEffectiveMovesLeavesOutReviewReturn(t *testing.T) {
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	log := []DeadlineChange{
		{To: at, Via: DeadlineViaEdit, By: "a@x", At: at},
		{To: at.Add(48 * time.Hour), Via: DeadlineViaReviewReturn, By: "lead@x", At: at.Add(time.Hour)},
	}
	if got := EffectiveMoves(log); len(got) != 1 || got[0].Via != DeadlineViaEdit {
		t.Errorf("EffectiveMoves = %+v", got)
	}
}
