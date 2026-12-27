package analytics

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestEffectiveMovesDropsAnUndo(t *testing.T) {
	d0 := time.Date(2026, 11, 8, 16, 0, 0, 0, time.UTC)
	d1 := d0.AddDate(0, 0, 3)
	at := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)
	log := []tasks.DeadlineChange{
		{From: &d0, To: d1, By: "a@x", At: at},
		{From: &d1, To: d0, By: "a@x", At: at.Add(time.Minute)}, // Undo
		{From: &d0, To: d1, By: "a@x", At: at.Add(time.Hour)},
		{From: &d1, To: d0, By: "b@x", At: at.Add(time.Hour + time.Minute)}, // someone else: a real move
	}
	if got := tasks.EffectiveMoves(log); len(got) != 2 || !got[0].At.Equal(at.Add(time.Hour)) {
		t.Fatalf("got %+v", got)
	}
}

func TestComputeSlips(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(-Window)
	day := func(n int) time.Time { return now.AddDate(0, 0, n) }
	p := func(t time.Time) *time.Time { return &t }
	mv := func(from, to time.Time, via string, at time.Time) tasks.DeadlineChange {
		return tasks.DeadlineChange{From: p(from), To: to, Via: via, By: "x@x", At: at}
	}
	all := []tasks.Task{
		{ID: "a", Title: "A", UnitID: "u1", Status: tasks.StatusInProgress,
			Responsible:      []tasks.Person{{Email: "Dev@x", Name: "Dev"}},
			OriginalDeadline: p(day(1)), Deadline: p(day(5)),
			DeadlineChanges: []tasks.DeadlineChange{
				mv(day(1), day(3), tasks.DeadlineViaEdit, day(-2)),
				mv(day(3), day(5), tasks.DeadlineViaRequest, day(-1)),
			}},
		{ID: "b", Title: "B", UnitID: "u2", Status: tasks.StatusClosed,
			Responsible:      []tasks.Person{{Email: "dev@x"}},
			OriginalDeadline: p(day(-10)), Deadline: p(day(-3)),
			DeadlineChanges: []tasks.DeadlineChange{mv(day(-10), day(-3), tasks.DeadlineViaEscalation, day(-60))},
			History:         []tasks.HistoryItem{{To: tasks.StatusClosed, At: day(-4)}}},
		{ID: "c", Title: "C", UnitID: "u2", Status: tasks.StatusClosed,
			OriginalDeadline: p(day(-2)), Deadline: p(day(-2)),
			History: []tasks.HistoryItem{{To: tasks.StatusClosed, At: day(-3)}}},
	}
	s := computeSlips(all, cutoff)
	if s.Moves != 2 || s.TasksMoved != 1 || s.ByVia[tasks.DeadlineViaEdit] != 1 || s.ByVia[tasks.DeadlineViaRequest] != 1 || s.ByVia[tasks.DeadlineViaEscalation] != 0 {
		t.Fatalf("counts: %+v", s)
	}
	if s.AvgShiftDays != 2 {
		t.Errorf("avg shift %v, want 2", s.AvgShiftDays)
	}
	if s.ClosedWithOriginal != 2 || s.OnTimeOriginal != 0.5 || s.OnTimeCurrent != 1 {
		t.Errorf("on time: orig %v cur %v base %d", s.OnTimeOriginal, s.OnTimeCurrent, s.ClosedWithOriginal)
	}
	if len(s.ByUnit) != 1 || s.ByUnit[0].UnitID != "u1" || s.ByUnit[0].Moves != 2 {
		t.Errorf("by unit %+v", s.ByUnit)
	}
	if len(s.ByPerson) != 1 || s.ByPerson[0].Email != "dev@x" || s.ByPerson[0].Moves != 2 {
		t.Errorf("by person %+v", s.ByPerson)
	}
	if len(s.TopTasks) != 1 || s.TopTasks[0].TaskID != "a" || s.TopTasks[0].Moves != 2 || s.TopTasks[0].SlipDays != 4 {
		t.Errorf("top tasks %+v", s.TopTasks)
	}
}
