package sections

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func TestSetPersonGrantsAndRevokesOnTheNextRequest(t *testing.T) {
	ctx := context.Background()
	s, m := newService(t, Rule{Key: Review, UnitIDs: []string{"IT"}, UserIDs: []string{"u-ceo"}})
	caller := &httpx.Claims{UserID: "u-sales", UnitID: "Sales"}
	if s.Allowed(caller, Review) {
		t.Fatal("closed before the switch")
	}

	r, err := s.SetPerson(ctx, Review, "u-sales", true, "admin@x")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.UserIDs, []string{"u-ceo", "u-sales"}) || !reflect.DeepEqual(r.UnitIDs, []string{"IT"}) {
		t.Fatalf("rule after grant = %+v: the rest of the rule must stay", r)
	}
	// Same claims, no new token: the next request is let in.
	if !s.Allowed(caller, Review) {
		t.Fatal("granted person still closed out")
	}

	if _, err := s.SetPerson(ctx, Review, "u-sales", false, "admin@x"); err != nil {
		t.Fatal(err)
	}
	if s.Allowed(caller, Review) {
		t.Fatal("revoked person still let in")
	}
	if got := m.rules[Review].UserIDs; !reflect.DeepEqual(got, []string{"u-ceo"}) {
		t.Fatalf("stored people = %v", got)
	}

	if len(m.changes) != 2 {
		t.Fatalf("journal = %+v, want two rows", m.changes)
	}
	if c := m.changes[0]; !reflect.DeepEqual(c.AddedUsers, []string{"u-sales"}) || c.Actor != "admin@x" || c.At.IsZero() {
		t.Fatalf("grant row = %+v", c)
	}
	if c := m.changes[1]; !reflect.DeepEqual(c.RemovedUsers, []string{"u-sales"}) {
		t.Fatalf("revoke row = %+v", c)
	}
}

func TestSetPersonNoChangeWritesNothing(t *testing.T) {
	s, m := newService(t, Rule{Key: Review, UserIDs: []string{"u-ceo"}})
	if _, err := s.SetPerson(context.Background(), Review, "u-ceo", true, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetPerson(context.Background(), Review, "u-x", false, "a"); err != nil {
		t.Fatal(err)
	}
	if len(m.changes) != 0 {
		t.Fatalf("journal = %+v, want nothing", m.changes)
	}
}

func TestSetPersonRefusesModuleAndUnknownSections(t *testing.T) {
	s, _ := newService(t)
	if _, err := s.SetPerson(context.Background(), PaymentRequests, "u", true, "a"); !errors.Is(err, ErrManagedByModule) {
		t.Fatalf("payment requests: err = %v", err)
	}
	if _, err := s.SetPerson(context.Background(), "nope", "u", true, "a"); !errors.Is(err, ErrUnknownSection) {
		t.Fatalf("unknown: err = %v", err)
	}
}

type oneUser struct{ id string }

func (o oneUser) FindByID(_ context.Context, id string) (auth.User, error) {
	if id == o.id {
		return auth.User{ID: id, Email: id + "@x"}, nil
	}
	return auth.User{}, errors.New("not found")
}

func TestPutPerson(t *testing.T) {
	s, _ := newService(t)
	h := NewHandler(s, nil, oneUser{"u1"})
	call := func(key, id, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/admin/sections/"+key+"/people/"+id, strings.NewReader(body))
		req = req.WithContext(httpx.WithClaims(req.Context(), &httpx.Claims{UserID: "root", Email: "root@x", SystemRole: auth.SysAdmin}))
		rc := chi.NewRouteContext()
		rc.URLParams.Add("key", key)
		rc.URLParams.Add("id", id)
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
		rec := httptest.NewRecorder()
		h.PutPerson(rec, req)
		return rec
	}
	if rec := call(Review, "u1", `{"on":true}`); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}
	if !s.Allowed(&httpx.Claims{UserID: "u1"}, Review) {
		t.Fatal("grant did not apply")
	}
	if rec := call(Review, "ghost", `{"on":true}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown person: %d", rec.Code)
	}
	// A departed account's id must still come out of a rule.
	if rec := call(Review, "ghost", `{"on":false}`); rec.Code != http.StatusOK {
		t.Fatalf("remove unknown person: %d", rec.Code)
	}
	if rec := call(Review, "u1", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing on: %d", rec.Code)
	}
	if rec := call(PaymentRequests, "u1", `{"on":true}`); rec.Code != http.StatusConflict {
		t.Fatalf("module section: %d", rec.Code)
	}
	if rec := call("nope", "u1", `{"on":true}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown section: %d", rec.Code)
	}
}
