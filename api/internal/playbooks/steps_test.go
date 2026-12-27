package playbooks

import (
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestResolveResponsibleKeysByPosition(t *testing.T) {
	ann := tasks.Person{Email: "ann@x", Name: "Ann"}
	bob := tasks.Person{Email: "bob@x", Name: "Bob"}
	assignments := map[string]tasks.Person{"POS1": ann, "CMO": bob}

	cases := []struct {
		name string
		step PlaybookStep
		want string
	}{
		{"position wins over legacy code", PlaybookStep{OwnerUnitID: "POS1", OwnerRole: "CMO"}, "ann@x"},
		{"legacy code when no position", PlaybookStep{OwnerRole: "CMO"}, "bob@x"},
		{"unassigned position falls to default", PlaybookStep{OwnerUnitID: "POS2", DefaultResponsible: &bob}, "bob@x"},
		{"nothing set", PlaybookStep{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveResponsible(tc.step, assignments, nil)
			email := ""
			if len(got) > 0 {
				email = got[0].Email
			}
			if email != tc.want {
				t.Fatalf("got %q, want %q", email, tc.want)
			}
		})
	}
}

type fakeContainers map[string]string

func (f fakeContainers) ContainerOf(id string) string { return f[id] }
func (f fakeContainers) UnitOfEmail(string) string    { return "" }

func TestTaskUnitForFilesUnderDepartment(t *testing.T) {
	h := &Handler{org: fakeContainers{"POS1": "DEP1"}}
	if got := h.taskUnitFor(PlaybookStep{OwnerUnitID: "POS1"}); got != "DEP1" {
		t.Fatalf("known position: got %q, want DEP1", got)
	}
	if got := h.taskUnitFor(PlaybookStep{OwnerUnitID: "GONE"}); got != "GONE" {
		t.Fatalf("unknown id is kept verbatim: got %q", got)
	}
	if got := h.taskUnitFor(PlaybookStep{}); got != "" {
		t.Fatalf("no position: got %q, want empty", got)
	}
	if got := (&Handler{}).taskUnitFor(PlaybookStep{OwnerUnitID: "POS1"}); got != "POS1" {
		t.Fatalf("nil resolver: got %q, want POS1", got)
	}
}
