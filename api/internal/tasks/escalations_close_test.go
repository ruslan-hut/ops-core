package tasks

import (
	"testing"
	"time"
)

// Finishing a task resolves what it still had open; anything else — and
// reopening in particular — leaves escalations alone.
func TestClosingResolution(t *testing.T) {
	for _, s := range []string{StatusClosed, StatusArchived} {
		if closingResolution(s) == "" {
			t.Errorf("%s: want a resolution", s)
		}
	}
	for _, s := range []string{StatusDraft, StatusAwaitingStart, StatusInProgress, StatusBlocked, StatusAwaitingReview} {
		if got := closingResolution(s); got != "" {
			t.Errorf("%s: want no resolution, got %q", s, got)
		}
	}
}

func TestResolveOpen(t *testing.T) {
	earlier := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	escs := []Escalation{
		{ID: "open"},
		{ID: "done", ResolvedAt: &earlier, Resolution: "moved the date"},
	}
	resolveOpen(escs, "closed", Person{Email: "a@x.test", Name: "A"}, now)
	if escs[0].ResolvedAt == nil || !escs[0].ResolvedAt.Equal(now) || escs[0].Resolution != "closed" {
		t.Errorf("open escalation not resolved: %+v", escs[0])
	}
	if !escs[1].ResolvedAt.Equal(earlier) || escs[1].Resolution != "moved the date" {
		t.Errorf("already-resolved escalation rewritten: %+v", escs[1])
	}
}

// Saving the unpack form round-trips the checkpoints; who ticked one survives.
func TestBuildCheckpointsKeepsWhoTicked(t *testing.T) {
	date := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	done := date.Add(-time.Hour)
	existing := []Checkpoint{{ID: "cp1", Date: date, What: "halfway", DoneAt: &done, DoneBy: "doer@x", DoneByName: "Олена"}}
	out, err := buildCheckpoints([]checkpointDraft{{ID: "cp1", Date: &date, What: "halfway"}}, existing)
	if err != nil {
		t.Fatal(err)
	}
	if out[0].DoneAt == nil || out[0].DoneBy != "doer@x" || out[0].DoneByName != "Олена" {
		t.Errorf("checkpoint lost who ticked it: %+v", out[0])
	}
}
