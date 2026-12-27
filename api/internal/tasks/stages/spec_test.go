package stages

import (
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// The spec is data; these tests are its compiler. They pin stages.json
// to the live Transitions graph and the closed gate/when/kind/tab
// vocabularies, so a status rename, an illegal move, or a typo'd gate
// fails CI instead of silently rendering a dead button.

func TestSpec_CoversEveryStatusExactly(t *testing.T) {
	s, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for status := range tasks.Transitions {
		if _, ok := s.Stages[status]; !ok {
			t.Errorf("stages.json missing stage for status %q", status)
		}
	}
	for status := range s.Stages {
		if _, ok := tasks.Transitions[status]; !ok {
			t.Errorf("stages.json has stage %q which is not a current status", status)
		}
	}
}

func TestSpec_MoveActionsAreLegalTransitions(t *testing.T) {
	s, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for status, stage := range s.Stages {
		for _, a := range stage.Actions {
			if a.Kind != "move" {
				continue
			}
			if a.To == "" {
				t.Errorf("%s: move action %q has empty `to`", status, a.LabelKey)
				continue
			}
			// A "noReviewer" action may use the direct close a task without
			// a reviewer gets; anything else must be in the base graph.
			task := tasks.Task{Status: status}
			if a.When != "noReviewer" {
				task.Reviewer = &tasks.Person{Email: "qa@x"}
			}
			if !tasks.CanMoveTask(task, a.To) {
				t.Errorf("%s: move action %q targets %q, which is not in Transitions[%s]",
					status, a.LabelKey, a.To, status)
			}
		}
	}
}

func TestSpec_VocabulariesAreClosed(t *testing.T) {
	s, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for status, stage := range s.Stages {
		if stage.MeaningKey == "" {
			t.Errorf("%s: empty meaningKey", status)
		}
		for _, slot := range RequiredLineSlots {
			if stage.Lines[slot] == "" {
				t.Errorf("%s: missing line for role slot %q", status, slot)
			}
		}
		for slot := range stage.Lines {
			found := false
			for _, known := range RequiredLineSlots {
				if slot == known {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s: unknown line slot %q", status, slot)
			}
		}
		for i, a := range stage.Actions {
			if !KnownKinds[a.Kind] {
				t.Errorf("%s action[%d]: unknown kind %q", status, i, a.Kind)
			}
			if !KnownGates[a.Gate] {
				t.Errorf("%s action[%d]: unknown gate %q", status, i, a.Gate)
			}
			if !KnownWhens[a.When] {
				t.Errorf("%s action[%d]: unknown when %q", status, i, a.When)
			}
			if a.Kind == "tab" && !KnownTabs[a.Tab] {
				t.Errorf("%s action[%d]: unknown tab %q", status, i, a.Tab)
			}
			if !KnownComposers[a.Composer] {
				t.Errorf("%s action[%d]: unknown composer %q", status, i, a.Composer)
			}
			if a.Composer != "" && (a.Kind != "tab" || a.Tab != "activity") {
				t.Errorf("%s action[%d]: composer only applies to tab \"activity\"", status, i)
			}
			if a.LabelKey == "" {
				t.Errorf("%s action[%d]: empty labelKey", status, i)
			}
			if !strings.HasPrefix(a.LabelKey, "stages.") {
				t.Errorf("%s action[%d]: labelKey %q must live under the stages.* namespace", status, i, a.LabelKey)
			}
		}
	}
}

func TestSpec_TerminalStageHasNoActions(t *testing.T) {
	s, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := len(s.Stages["archived"].Actions); got != 0 {
		t.Errorf("archived is terminal but spec offers %d actions", got)
	}
}
