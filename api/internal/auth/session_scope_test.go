package auth

import "testing"

// treeStub places one person and names the roots.
type treeStub struct {
	scope     map[string]OrgScope
	roots     []string
	populated bool
}

func (s treeStub) ScopeFor(ref string) OrgScope      { return s.scope[ref] }
func (s treeStub) ExpandUnits(ids []string) []string { return ids }
func (s treeStub) Roots() []string                   { return s.roots }
func (s treeStub) Populated() bool                   { return s.populated }

// The session tells the client who heads the whole company, from the same
// SeesEverything the server reads tasks by; an empty tree tells nobody.
func TestSessionSeesEverything(t *testing.T) {
	tree := treeStub{
		scope: map[string]OrgScope{
			"CEO":  {UnitID: "root", Scope: []string{"root", "a"}},
			"HEAD": {UnitID: "a", Scope: []string{"a"}},
		},
		roots: []string{"root"}, populated: true,
	}
	for _, c := range []struct {
		ref       string
		populated bool
		want      bool
	}{
		{"CEO", true, true},
		{"HEAD", true, false},
		{"", true, false},
		{"CEO", false, false},
	} {
		tree.populated = c.populated
		h := (&Handler{}).WithScopeResolver(tree)
		if got := h.withScope(User{Email: "x@x", OneCRef: c.ref}).SeesEverything; got != c.want {
			t.Errorf("%s populated=%v: %v", c.ref, c.populated, got)
		}
	}
	if (&Handler{}).withScope(User{OneCRef: "CEO"}).SeesEverything {
		t.Error("no tree wired, nobody sees everything")
	}
}
