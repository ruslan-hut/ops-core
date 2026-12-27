package tasks

import (
	"strings"
	"testing"
)

type chiefsByEmail map[string]string

func (c chiefsByEmail) UnitOfEmail(string) string        { return "" }
func (c chiefsByEmail) ChiefOfEmail(email string) string { return c[email] }

func TestChiefOfDoers(t *testing.T) {
	org := chiefsByEmail{"dev@x": "lead@x", "lead@x": "ceo@x", "ops@x": "lead@x"}
	dev := []Person{{Email: "dev@x"}}
	for _, tc := range []struct {
		name string
		t    Task
		want string
	}{
		{"the doer's chief", Task{Responsible: dev}, "lead@x"},
		{"a chief doing it too is passed over", Task{Responsible: []Person{{Email: "dev@x"}, {Email: "lead@x"}}}, "ceo@x"},
		{"nobody above", Task{Responsible: []Person{{Email: "ceo@x"}}}, ""},
		{"ops tasks have none", Task{Responsible: dev, Tags: []string{OpsTag}}, ""},
		{"closed on its own: not opened to anyone", Task{Responsible: dev, Restricted: true}, ""},
		{"closed project: chief outside its circle", Task{Responsible: dev, ProjectRestricted: true, ProjectPeople: []string{"dev@x"}}, ""},
		{"closed project: chief inside", Task{Responsible: dev, ProjectRestricted: true, ProjectPeople: []string{"dev@x", "LEAD@x"}}, "lead@x"},
	} {
		if got := chiefOfDoers(org, tc.t); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := chiefOfDoers(nil, Task{Responsible: dev}); got != "" {
		t.Errorf("no org: got %q", got)
	}
}

// From L1 the doer's team lead, from L2 also the doer's chief; nobody twice,
// nobody on a task they couldn't open.
func TestEscalationManagers(t *testing.T) {
	leads := map[string]string{"dev@x": "lead@x", "nochief@x": "lead@x"}
	chiefs := map[string]string{"dev@x": "cmo@x", "lead@x": "cmo@x", "solo@x": "lead@x"}
	leadOf := func(e string) string { return leads[e] }
	chiefOf := func(e string) string { return chiefs[e] }
	dev := []Person{{Email: "dev@x"}}
	for _, tc := range []struct {
		name  string
		t     Task
		level int
		want  []string
	}{
		{"L1: the team lead", Task{Responsible: dev}, 1, []string{"lead@x"}},
		{"L2: the team lead and the chief", Task{Responsible: dev}, 2, []string{"lead@x", "cmo@x"}},
		{"L3: the same as L2", Task{Responsible: dev}, 3, []string{"lead@x", "cmo@x"}},
		{"a chief who is also the lead counts once", Task{Responsible: []Person{{Email: "solo@x"}}}, 2, []string{"lead@x"}},
		{"no team lead at L1", Task{Responsible: []Person{{Email: "cmo@x"}}}, 1, nil},
		{"the team lead doing it: their chief at L2 only", Task{Responsible: []Person{{Email: "lead@x"}}}, 2, []string{"cmo@x"}},
		{"closed on its own", Task{Responsible: dev, Restricted: true}, 3, nil},
		{"closed project, lead inside, chief outside", Task{Responsible: dev, ProjectRestricted: true, ProjectPeople: []string{"dev@x", "lead@x"}}, 2, []string{"lead@x"}},
		{"ops task", Task{Responsible: dev, Tags: []string{OpsTag}}, 2, nil},
		{"level 0", Task{Responsible: dev}, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := EscalationManagers(tc.t, tc.level, leadOf, chiefOf)
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
	if got := EscalationManagers(Task{Responsible: dev}, 3, nil, nil); got != nil {
		t.Fatalf("no tree: got %v", got)
	}
}
