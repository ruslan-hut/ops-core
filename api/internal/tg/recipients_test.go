package tg

import (
	"reflect"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestAudienceEmails(t *testing.T) {
	task := tasks.Task{
		Responsible:  []tasks.Person{{Email: "Resp@x"}},
		Participants: []tasks.Person{{Email: "part@x"}},
		Watchers:     []tasks.Person{{Email: "watch@x"}},
		CreatedBy:    "author@x",
		OwnerEmail:   "owner@x",
		Reviewer:     &tasks.Person{Email: "review@x"},
	}
	tests := []struct {
		name string
		task tasks.Task
		aud  Audience
		want map[string]bool
	}{
		{"responsible only", task, AudResponsible, map[string]bool{"resp@x": true}},
		{"no author, participants or watchers", task, AudOnTask, map[string]bool{
			"resp@x": true, "owner@x": true, "review@x": true,
		}},
		{"manual L3 names the same people", task, AudManualL3, map[string]bool{
			"resp@x": true, "owner@x": true, "review@x": true,
		}},
		{"no reviewer", tasks.Task{OwnerEmail: "owner@x"}, AudOnTask, map[string]bool{"owner@x": true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := audienceEmails(tt.task, tt.aud); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// escalationOrg answers who leads and who heads a doer; the rest of the lookup
// is never asked here.
type escalationOrg struct {
	auth.OrgLookup
	leads, chiefs map[string]string
}

func (o escalationOrg) TeamLeadOfEmail(e string) string { return o.leads[e] }
func (o escalationOrg) ChiefOfEmail(e string) string    { return o.chiefs[e] }

func TestEscalationManagersThroughTheTree(t *testing.T) {
	b := &Bot{org: escalationOrg{leads: map[string]string{"dev@x": "lead@x"}, chiefs: map[string]string{"dev@x": "cmo@x"}}}
	task := tasks.Task{Responsible: []tasks.Person{{Email: "dev@x"}}}
	for level, want := range map[int][]string{1: {"lead@x"}, 2: {"lead@x", "cmo@x"}, 3: {"lead@x", "cmo@x"}} {
		if got := b.escalationManagers(task, level); !reflect.DeepEqual(got, want) {
			t.Errorf("L%d: got %v, want %v", level, got, want)
		}
	}
	if got := (&Bot{}).escalationManagers(task, 3); got != nil {
		t.Errorf("no tree: got %v", got)
	}
}
