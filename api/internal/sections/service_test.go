package sections

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type memStore struct {
	rules   map[string]Rule
	changes []Change
}

func (m *memStore) All(context.Context) ([]Rule, error) {
	out := []Rule{}
	for _, r := range m.rules {
		out = append(out, r)
	}
	return out, nil
}
func (m *memStore) Put(_ context.Context, r Rule) error { m.rules[r.Key] = r; return nil }
func (m *memStore) Record(_ context.Context, c Change) error {
	m.changes = append(m.changes, c)
	return nil
}
func (m *memStore) Changes(_ context.Context, s string, _ int64) ([]Change, error) {
	var out []Change
	for _, c := range m.changes {
		if c.Section == s {
			out = append(out, c)
		}
	}
	return out, nil
}

// IT holds two sub-units; Sales sits beside it.
var tree = map[string][]string{"IT": {"IT", "IT-dev", "IT-ops"}, "Sales": {"Sales"}}

func closure(ids ...string) []string {
	var out []string
	for _, id := range ids {
		out = append(out, tree[id]...)
	}
	return out
}

func newService(t *testing.T, rules ...Rule) (*Service, *memStore) {
	t.Helper()
	m := &memStore{rules: map[string]Rule{}}
	for _, r := range rules {
		m.rules[r.Key] = r
	}
	s := NewService(m, closure)
	if err := s.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, m
}

func TestAllowed(t *testing.T) {
	s, _ := newService(t, Rule{Key: Review, UnitIDs: []string{"IT"}, UserIDs: []string{"u-ceo"}})
	tests := []struct {
		name string
		c    *httpx.Claims
		key  string
		want bool
	}{
		{"unit itself", &httpx.Claims{UserID: "u1", UnitID: "IT"}, Review, true},
		{"unit beneath", &httpx.Claims{UserID: "u2", UnitID: "IT-dev"}, Review, true},
		{"other unit", &httpx.Claims{UserID: "u3", UnitID: "Sales"}, Review, false},
		{"named person outside the unit", &httpx.Claims{UserID: "u-ceo", UnitID: "Sales"}, Review, true},
		{"no unit, not named", &httpx.Claims{UserID: "u4"}, Review, false},
		{"system admin is not let in by the role", &httpx.Claims{UserID: "root", SystemRole: "admin", UnitID: "Sales"}, Review, false},
		{"section with no rule is closed", &httpx.Claims{UserID: "u1", UnitID: "IT"}, Influence, false},
		{"module-managed section is the module's", &httpx.Claims{UserID: "u-ceo"}, PaymentRequests, false},
		{"unknown section", &httpx.Claims{UserID: "u1", UnitID: "IT"}, "nope", false},
		{"no claims", nil, Review, false},
	}
	for _, tt := range tests {
		if got := s.Allowed(tt.c, tt.key); got != tt.want {
			t.Errorf("%s: Allowed = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestGrantNamesTheWayIn(t *testing.T) {
	s, _ := newService(t,
		Rule{Key: Review, UnitIDs: []string{"Sales", "IT"}, UserIDs: []string{"u-ceo"}},
		Rule{Key: KnowledgeGraph, UserIDs: []string{"u1"}},
	)
	tests := []struct {
		name     string
		c        *httpx.Claims
		key      string
		wantVia  Via
		wantUnit string
	}{
		{"by the unit it sits beneath", &httpx.Claims{UserID: "u2", UnitID: "IT-dev"}, Review, ViaUnit, "IT"},
		{"named beats the unit", &httpx.Claims{UserID: "u-ceo", UnitID: "IT"}, Review, ViaPerson, ""},
		{"admin by role where admins are in", &httpx.Claims{UserID: "root", SystemRole: "admin"}, KnowledgeGraph, ViaRole, ""},
		{"admin named nowhere else", &httpx.Claims{UserID: "root", SystemRole: "admin"}, Review, ViaNone, ""},
		{"outsider", &httpx.Claims{UserID: "u9", UnitID: "Ops"}, Review, ViaNone, ""},
	}
	for _, tt := range tests {
		via, unit := s.Grant(tt.c, tt.key)
		if via != tt.wantVia || unit != tt.wantUnit {
			t.Errorf("%s: Grant = (%q, %q), want (%q, %q)", tt.name, via, unit, tt.wantVia, tt.wantUnit)
		}
		if s.Allowed(tt.c, tt.key) != (via != ViaNone) {
			t.Errorf("%s: Allowed disagrees with Grant", tt.name)
		}
	}
}

func TestMine(t *testing.T) {
	s, _ := newService(t,
		Rule{Key: Review, UnitIDs: []string{"IT"}},
		Rule{Key: Influence, UserIDs: []string{"u1"}},
	)
	got := s.Mine(&httpx.Claims{UserID: "u1", UnitID: "IT-ops"})
	if want := []string{Review, Influence}; !reflect.DeepEqual(got, want) {
		t.Errorf("Mine = %v, want %v", got, want)
	}
	if got := s.Mine(&httpx.Claims{UserID: "u9", UnitID: "Sales"}); len(got) != 0 {
		t.Errorf("Mine for an outsider = %v", got)
	}
}

func TestSetJournalsAndAppliesAtOnce(t *testing.T) {
	s, m := newService(t, Rule{Key: Review, UnitIDs: []string{"Sales"}, UserIDs: []string{"u1"}})
	if _, err := s.Set(context.Background(), Review, []string{" IT ", "IT", ""}, []string{"u1", "u2"}, "admin@x"); err != nil {
		t.Fatal(err)
	}
	if !s.Allowed(&httpx.Claims{UserID: "x", UnitID: "IT-dev"}, Review) {
		t.Error("the new rule must apply to the next request")
	}
	if s.Allowed(&httpx.Claims{UserID: "y", UnitID: "Sales"}, Review) {
		t.Error("the removed unit must lose access at once")
	}
	if got := m.rules[Review].UnitIDs; !reflect.DeepEqual(got, []string{"IT"}) {
		t.Errorf("stored units = %v", got)
	}
	if len(m.changes) != 1 {
		t.Fatalf("journal rows = %d", len(m.changes))
	}
	c := m.changes[0]
	if c.Actor != "admin@x" || !reflect.DeepEqual(c.AddedUnits, []string{"IT"}) || !reflect.DeepEqual(c.RemovedUnits, []string{"Sales"}) ||
		!reflect.DeepEqual(c.AddedUsers, []string{"u2"}) || len(c.RemovedUsers) != 0 {
		t.Errorf("journal row = %+v", c)
	}
	// The same rule again changes nothing and journals nothing.
	if _, err := s.Set(context.Background(), Review, []string{"IT"}, []string{"u2", "u1"}, "admin@x"); err != nil {
		t.Fatal(err)
	}
	if len(m.changes) != 1 {
		t.Errorf("a no-op set must not journal, rows = %d", len(m.changes))
	}
}

func TestSetRefusesModuleAndUnknownSections(t *testing.T) {
	s, _ := newService(t)
	if _, err := s.Set(context.Background(), PaymentRequests, []string{"IT"}, nil, "a"); err != ErrManagedByModule {
		t.Errorf("module-managed: %v", err)
	}
	if _, err := s.Set(context.Background(), "nope", nil, nil, "a"); err != ErrUnknownSection {
		t.Errorf("unknown: %v", err)
	}
}

func TestRequire(t *testing.T) {
	s, _ := newService(t, Rule{Key: Review, UnitIDs: []string{"IT"}})
	h := Require(s, Review)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		c    *httpx.Claims
		want int
	}{
		{&httpx.Claims{UserID: "a", UnitID: "IT-dev"}, http.StatusNoContent},
		{&httpx.Claims{UserID: "b", UnitID: "Sales"}, http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodGet, "/review", nil).WithContext(httpx.WithClaims(context.Background(), tc.c))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("unit %s: status %d, want %d", tc.c.UnitID, rec.Code, tc.want)
		}
	}
}

func TestRegistryKeysUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range Registry {
		if s.Key == "" || s.Path == "" || seen[s.Key] {
			t.Errorf("bad registry entry %+v", s)
		}
		seen[s.Key] = true
	}
}

// The knowledge graph lets admins in by role; everyone else needs the rule.
func TestAdminsInSectionAdmitsAdminsByRole(t *testing.T) {
	s, _ := newService(t, Rule{Key: KnowledgeGraph, UserIDs: []string{"dev"}})
	admin := &httpx.Claims{UserID: "root", SystemRole: "admin"}
	if !s.Allowed(admin, KnowledgeGraph) {
		t.Error("admin must enter the knowledge graph by role")
	}
	if s.Allowed(admin, Review) {
		t.Error("the role still opens nothing else")
	}
	if !s.Allowed(&httpx.Claims{UserID: "dev"}, KnowledgeGraph) {
		t.Error("a named person must enter")
	}
	if s.Allowed(&httpx.Claims{UserID: "other", UnitID: "Sales"}, KnowledgeGraph) {
		t.Error("anyone else stays out")
	}
	if got := s.Mine(admin); len(got) != 2 || got[0] != KnowledgeGraph || got[1] != Security {
		t.Errorf("admin's sections: %v", got)
	}
}
