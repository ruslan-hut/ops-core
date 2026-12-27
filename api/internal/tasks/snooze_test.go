package tasks

import (
	"testing"
	"time"
)

// Asleep and come-back are read off the clock, not off the sweeper's stamp:
// the sweep interval must not decide for up to five minutes that a task
// promised back at noon is still deferred.
func TestTaskSnoozedAndDue(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	for _, tc := range []struct {
		name             string
		until, woke      *time.Time
		asleep, comeBack bool
	}{
		{"never snoozed", nil, nil, false, false},
		{"asleep", at(time.Hour), nil, true, false},
		{"due, sweeper hasn't run", at(-time.Minute), nil, false, true},
		{"due, reminder fired", at(-time.Minute), at(-30 * time.Second), false, true},
		{"exactly now", &now, nil, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := Task{SnoozedUntil: tc.until, SnoozeWokeAt: tc.woke}
			if got := task.Snoozed(now); got != tc.asleep {
				t.Errorf("Snoozed = %v, want %v", got, tc.asleep)
			}
			if got := task.SnoozeDue(now); got != tc.comeBack {
				t.Errorf("SnoozeDue = %v, want %v", got, tc.comeBack)
			}
		})
	}
}

// Whoever set the reminder hears it go off, even if the work isn't theirs —
// that is what keeps a chief deferring somebody else's task honest.
func TestSnoozeRecipients(t *testing.T) {
	for _, tc := range []struct {
		name string
		task Task
		want []string
	}{
		{"responsible only", Task{
			Responsible: []Person{{Email: "Doer@X"}},
		}, []string{"doer@x"}},
		{"deferred by a chief", Task{
			Responsible: []Person{{Email: "doer@x"}}, SnoozedBy: "Chief@X",
		}, []string{"doer@x", "chief@x"}},
		{"deferred by the doer", Task{
			Responsible: []Person{{Email: "doer@x"}}, SnoozedBy: "doer@x",
		}, []string{"doer@x"}},
		{"nobody responsible", Task{SnoozedBy: "author@x"}, []string{"author@x"}},
		{"nobody at all", Task{}, nil},
		// Named on a task of a project that closed around them: they can't
		// open it, so the reminder would be a dead end.
		{"outside a closed project", Task{
			Responsible:       []Person{{Email: "doer@x"}, {Email: "in@x"}},
			ProjectRestricted: true, ProjectPeople: []string{"in@x"},
		}, []string{"in@x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := snoozeRecipients(tc.task)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}
