package tasks

import (
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type unitsByEmail map[string]string

func (u unitsByEmail) UnitOfEmail(email string) string { return u[email] }

// Create runs every assignee through this, so a plain employee can only put a
// task on themselves and a chief only inside the units they head.
func TestAssignable(t *testing.T) {
	org := unitsByEmail{"a@x": "UA", "b@x": "UB"}
	a := []Person{{Email: "a@x"}}
	b := []Person{{Email: "b@x"}}
	self := []Person{{Email: "ME@x"}}

	emp := &httpx.Claims{Email: "me@x"}
	chief := &httpx.Claims{Email: "me@x", Scope: []string{"UA"}}
	admin := &httpx.Claims{Email: "me@x", SystemRole: "admin"}
	noEmail := &httpx.Claims{}

	tests := []struct {
		name       string
		c          *httpx.Claims
		next, prev []Person
		want       bool
	}{
		{"employee on self", emp, self, nil, true},
		{"employee on a colleague", emp, a, nil, false},
		{"employee on self and a colleague", emp, append(self, a...), nil, false},
		{"chief inside scope", chief, a, nil, true},
		{"chief outside scope", chief, b, nil, false},
		{"chief mixing in and out of scope", chief, append(a, b...), nil, false},
		{"chief keeps an existing assignee", chief, b, b, true},
		{"admin anywhere", admin, b, nil, true},
		{"chief on an unplaced person", chief, []Person{{Email: "ghost@x"}}, nil, false},
		{"empty email is not self", noEmail, []Person{{Email: ""}}, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Assignable(tc.c, org, tc.next, tc.prev); got != tc.want {
				t.Errorf("Assignable = %v, want %v", got, tc.want)
			}
		})
	}
	if Assignable(chief, nil, a, nil) {
		t.Error("no org tree: a chief must not be able to assign others")
	}
}

// A project is a department for the people in it: one member puts work on
// another whatever the org tree says, and nothing else about the gate moves.
func TestAssignableTask(t *testing.T) {
	org := unitsByEmail{"me@x": "UA", "b@x": "UB", "out@x": "UC"}
	circle := []string{"me@x", "ghost@x"}
	emp := &httpx.Claims{Email: "me@x", UnitID: "UA", Dept: []string{"UA"}}
	admin := &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}
	ghost := []Person{{Email: "ghost@x"}}

	if !AssignableTask(emp, org, []Person{{Email: "out@x"}}, nil, nil) {
		t.Error("anyone placed in the structure takes a task from anyone")
	}
	if !AssignableTask(emp, org, []Person{{Email: "b@x"}, {Email: "out@x"}}, nil, nil) {
		t.Error("several departments at once")
	}
	if AssignableTask(emp, org, ghost, nil, nil) {
		t.Error("someone the structure doesn't place stays an admin's call")
	}
	if !AssignableTask(emp, org, ghost, nil, circle) {
		t.Error("unless both are in the project's circle")
	}
	if !AssignableTask(admin, org, ghost, nil, nil) {
		t.Error("an admin assigns anyone")
	}
	if AssignableTask(emp, nil, []Person{{Email: "b@x"}}, nil, nil) {
		t.Error("no structure places nobody")
	}
	if Assignable(emp, org, []Person{{Email: "out@x"}}, nil) {
		t.Error("Assignable must stay the unit rule (projects, owners)")
	}
	if AssignableRoutine(emp, org, []Person{{Email: "out@x"}}, nil) {
		t.Error("a routine is a standing order: still the unit rule")
	}
}
