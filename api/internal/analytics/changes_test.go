package analytics

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestComputeChanges(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 10, 0, 0, 0, time.UTC) }
	from, to := day(2).Truncate(24*time.Hour), day(30).Truncate(24*time.Hour)
	ptr := func(x time.Time) *time.Time { return &x }

	moved := tasks.Task{
		ID: "T1", Title: "moved", Status: tasks.StatusInProgress, UnitID: "u1", CreatedAt: day(1),
		Responsible:      []tasks.Person{{Email: "a@x"}},
		OriginalDeadline: ptr(day(10)), Deadline: ptr(day(14)),
		DeadlineChanges: []tasks.DeadlineChange{
			{From: ptr(day(10)), To: day(12), By: "chief@x", At: day(3), Status: "in_progress", Role: "chief"},
			{From: ptr(day(12)), To: day(14), By: "a@x", At: day(9), Status: "in_progress", Role: "responsible"},
		},
		FieldChanges: []tasks.FieldChange{
			{Field: tasks.FieldTitle, By: "boss@x", ByName: "Boss", At: day(4), Status: "in_progress", Role: "author"},
			{Field: tasks.FieldPriority, By: "boss@x", At: day(1), Status: "draft", Role: "author"}, // before the period
		},
	}
	people := tasks.Task{
		ID: "T2", Title: "people", Status: tasks.StatusAwaitingReview, UnitID: "u2", CreatedAt: day(1),
		Responsible: []tasks.Person{{Email: "b@x"}}, LinkedProjectID: "P1",
		PeopleChanges: []tasks.PeopleChange{{Field: "responsible", By: "chief@x", At: day(16), Status: "awaiting_review", Role: "chief"}},
	}
	quiet := tasks.Task{ID: "T3", Status: tasks.StatusInProgress, UnitID: "u1", CreatedAt: day(1)}
	finishedBefore := tasks.Task{
		ID: "T4", Status: tasks.StatusClosed, UnitID: "u1", CreatedAt: day(1),
		History: []tasks.HistoryItem{{From: "in_progress", To: "closed", At: day(1).Add(time.Hour)}},
	}
	later := tasks.Task{ID: "T5", Status: tasks.StatusDraft, UnitID: "u1", CreatedAt: day(30)}
	all := []tasks.Task{moved, people, quiet, finishedBefore, later}

	got := computeChanges(all, ChangeFilter{}, from, to)
	if got.Tasks != 3 || got.ChangedTasks != 2 || got.Changes != 4 {
		t.Fatalf("base %d, changed %d, changes %d", got.Tasks, got.ChangedTasks, got.Changes)
	}
	if got.ByField[0].Key != ChangeDeadline || got.ByField[0].Changes != 2 {
		t.Errorf("by field: %+v", got.ByField)
	}
	if got.ByPerson[0].Email != "chief@x" || got.ByPerson[0].Changes != 2 || got.ByPerson[0].Tasks != 2 || got.ByPerson[0].Roles["chief"] != 2 {
		t.Errorf("by person: %+v", got.ByPerson)
	}
	d := got.Deadline
	if d.Moves != 2 || d.TasksMoved != 1 || d.MovedTwice != 1 || d.AvgShiftDays != 4 {
		t.Errorf("deadline: %+v", d)
	}
	if got.List[0].TaskID != "T1" || got.List[0].Changes != 3 || got.List[0].DeadlineMoves != 2 {
		t.Errorf("list: %+v", got.List)
	}
	weekly := 0
	for _, w := range got.Weeks {
		weekly += w.Changes
		if w.Week.Weekday() != time.Monday {
			t.Errorf("week starts %v", w.Week.Weekday())
		}
	}
	if weekly != got.Changes {
		t.Errorf("weeks add up to %d", weekly)
	}

	if got := computeChanges(all, ChangeFilter{ProjectID: "P1"}, from, to); got.Tasks != 1 || got.Changes != 1 {
		t.Errorf("project filter: %+v", got)
	}
	if got := computeChanges(all, ChangeFilter{UnitIDs: []string{"u1"}, Person: "a@x"}, from, to); got.Tasks != 1 || got.ChangedTasks != 1 {
		t.Errorf("unit + person filter: %d / %d", got.Tasks, got.ChangedTasks)
	}
}
