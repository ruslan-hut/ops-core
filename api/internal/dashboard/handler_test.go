package dashboard

import (
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestScopeMatcher(t *testing.T) {
	team := []string{"dev@x"}
	mine := tasks.Task{Responsible: []tasks.Person{{Email: "Me@x"}}}
	reviewing := tasks.Task{Reviewer: &tasks.Person{Email: "me@x"}}
	authored := tasks.Task{CreatedBy: "me@x"}
	assigned := tasks.Task{Responsible: []tasks.Person{{Email: "DEV@x"}}}
	owned := tasks.Task{OwnerEmail: "dev@x"}
	watched := tasks.Task{Watchers: []tasks.Person{{Email: "dev@x"}}}
	other := tasks.Task{Responsible: []tasks.Person{{Email: "other@x"}}}
	// Filed under the caller's own unit, nobody of theirs on it.
	myUnit := tasks.Task{UnitID: "U1", Responsible: []tasks.Person{{Email: "other@x"}}}
	otherUnit := tasks.Task{UnitID: "U9", Responsible: []tasks.Person{{Email: "other@x"}}}
	claims := &httpx.Claims{Email: "me@x", UnitID: "U1"}

	tests := []struct {
		name  string
		scope string
		task  tasks.Task
		want  bool
	}{
		{"mine: responsible", "mine", mine, true},
		{"mine: reviewer", "mine", reviewing, true},
		{"mine: author only is not mine", "mine", authored, false},
		{"mine: someone else's", "mine", other, false},
		{"team: responsible", "team", assigned, true},
		{"team: owner", "team", owned, true},
		{"team: watcher is not team work", "team", watched, false},
		{"team: my own task", "team", mine, false},
		{"team: filed under my unit", "team", myUnit, true},
		{"team: another unit's work", "team", otherUnit, false},
		{"all", "all", other, true},
		{"no scope reads as all", "", other, true},
		{"unknown scope reads as all", "nope", other, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scopeMatcher(tt.scope, "me@x", team, claims)(tt.task); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestScopeMatcherTeamEmpty(t *testing.T) {
	if scopeMatcher("team", "me@x", nil, &httpx.Claims{Email: "me@x"})(tasks.Task{}) {
		t.Error("a task with no owner matched an empty team")
	}
}
