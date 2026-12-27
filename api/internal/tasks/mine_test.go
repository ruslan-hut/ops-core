package tasks

import "testing"

func TestIsMine(t *testing.T) {
	me := Person{Email: "me@x"}
	for _, tc := range []struct {
		name string
		t    Task
		want bool
	}{
		{"responsible", Task{Responsible: []Person{me}}, true},
		{"owner", Task{OwnerEmail: "ME@x"}, true},
		{"participant", Task{Participants: []Person{me}}, true},
		{"watcher", Task{Watchers: []Person{me}}, true},
		{"only the author", Task{CreatedBy: "me@x", Responsible: []Person{{Email: "w@x"}}}, false},
		{"reviewer, waiting for me", Task{Status: StatusAwaitingReview, Reviewer: &me}, true},
		{"reviewer, still in work", Task{Status: StatusInProgress, Reviewer: &me}, true},
		{"reviewer, draft", Task{Status: StatusDraft, Reviewer: &Person{Email: "ME@x"}}, true},
		{"someone else reviews", Task{Status: StatusAwaitingReview, Reviewer: &Person{Email: "boss@x"}}, false},
	} {
		if got := tc.t.IsMine("me@x"); got != tc.want {
			t.Errorf("%s: IsMine = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestIsDoneBy(t *testing.T) {
	me := Person{Email: "me@x"}
	for _, tc := range []struct {
		name string
		t    Task
		want bool
	}{
		{"responsible", Task{Responsible: []Person{{Email: "ME@x"}}}, true},
		{"one of several responsible", Task{Responsible: []Person{{Email: "w@x"}, me}}, true},
		{"owner", Task{OwnerEmail: "me@x"}, true},
		{"participant only", Task{Participants: []Person{me}}, false},
		{"watcher only", Task{Watchers: []Person{me}}, false},
		{"reviewer only", Task{Status: StatusAwaitingReview, Reviewer: &me}, false},
		{"author only", Task{CreatedBy: "me@x"}, false},
	} {
		if got := tc.t.IsDoneBy("me@x"); got != tc.want {
			t.Errorf("%s: IsDoneBy = %v, want %v", tc.name, got, tc.want)
		}
	}
	if (Task{Responsible: []Person{me}}).IsDoneBy("") {
		t.Error("no email does nothing")
	}
}
