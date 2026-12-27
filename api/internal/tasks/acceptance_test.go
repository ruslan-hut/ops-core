package tasks

import (
	"strings"
	"testing"
	"time"
)

func TestEditedFields(t *testing.T) {
	d1 := time.Date(2026, 11, 20, 18, 0, 0, 0, time.UTC)
	d2 := d1.Add(24 * time.Hour)
	base := Task{Title: "t", Deadline: &d1, Checkpoints: []Checkpoint{{ID: "c", Date: d1, What: "draft"}}}

	same := base
	same.Tags = []string{"x"}
	same.Visibility = "all"
	same.Checkpoints = []Checkpoint{{ID: "c", Date: d1, What: "draft", DoneAt: &d2}}
	if got := EditedFields(base, same); len(got) != 0 {
		t.Errorf("nothing they agreed to changed, got %v", got)
	}

	moved := base
	moved.Deadline = &d2
	moved.HowTo = "like this"
	if got := strings.Join(EditedFields(base, moved), ","); got != "deadline,howTo" {
		t.Errorf("edited = %q", got)
	}
	cleared := base
	cleared.Deadline = nil
	if got := EditedFields(base, cleared); len(got) != 1 || got[0] != "deadline" {
		t.Errorf("a cleared deadline is a change: %v", got)
	}
}
