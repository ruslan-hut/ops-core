package projects

import "testing"

func TestValidStatus(t *testing.T) {
	for _, s := range []string{StatusActive, StatusCompleted, StatusArchived} {
		if !ValidStatus(s) {
			t.Errorf("ValidStatus(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "draft", "Active", "done", "open"} {
		if ValidStatus(s) {
			t.Errorf("ValidStatus(%q) = true, want false", s)
		}
	}
}

func TestValidPriority(t *testing.T) {
	for _, s := range []string{PriorityLow, PriorityMedium, PriorityHigh, PriorityCritical} {
		if !ValidPriority(s) {
			t.Errorf("ValidPriority(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "urgent", "Medium", "none", "p1"} {
		if ValidPriority(s) {
			t.Errorf("ValidPriority(%q) = true, want false", s)
		}
	}
}
