package projects

import (
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// The author, an admin and the chief over the project's department edit it.
func TestCanEdit(t *testing.T) {
	p := Project{CreatedBy: "author@x", OwnerUnitID: "UB"}
	cases := []struct {
		name string
		c    *httpx.Claims
		want bool
	}{
		{"author", &httpx.Claims{Email: "author@x"}, true},
		{"admin", &httpx.Claims{Email: "root@x", SystemRole: "admin"}, true},
		{"chief of the department", &httpx.Claims{Email: "chiefb@x", Scope: []string{"UB"}}, true},
		{"chief of another department", &httpx.Claims{Email: "chiefa@x", Scope: []string{"UA"}}, false},
		{"employee", &httpx.Claims{Email: "b1@x", UnitID: "UB"}, false},
	}
	for _, tc := range cases {
		if got := CanEdit(tc.c, p); got != tc.want {
			t.Errorf("%s: CanEdit = %v, want %v", tc.name, got, tc.want)
		}
	}
	if CanEdit(&httpx.Claims{Email: "chief@x", Scope: []string{"UB"}}, Project{CreatedBy: "author@x"}) {
		t.Error("a project with no department is not any chief's")
	}
}

// A closed project's chief is outside it, and its tasks copy its circle.
func TestClosedProject(t *testing.T) {
	p := Project{
		CreatedBy: "Author@x", OwnerUnitID: "UB", Restricted: true, Visibility: "",
		Responsible:  []Person{{Email: "lead@x"}},
		Participants: []Person{{Email: "member@x"}},
	}
	chief := &httpx.Claims{Email: "chiefb@x", Scope: []string{"UB"}}
	if CanEdit(chief, p) || CanView(chief, p) {
		t.Error("the chief over a closed project's unit neither sees nor edits it")
	}
	if !CanView(&httpx.Claims{Email: "member@x"}, p) {
		t.Error("its circle reads it")
	}
	got := visibleTo(chief, []Project{p, {CreatedBy: "x@x"}})
	if len(got) != 1 || got[0].Restricted {
		t.Errorf("list must drop only the closed project: %+v", got)
	}
	a := p.Access()
	if !a.Restricted || len(a.People) != 3 || a.People[0] != "author@x" {
		t.Errorf("Access = %+v", a)
	}
}
