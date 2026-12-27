package paymentreq

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func TestViewerSection(t *testing.T) {
	tests := []struct {
		name string
		v    Viewer
		want bool
	}{
		{"nobody", Viewer{EmployeeRef: "e1"}, false},
		{"admin's grant", Viewer{Granted: true}, true},
		{"view all", Viewer{ViewAll: true}, true},
		{"1C role", Viewer{FromOneC: true}, true},
		{"chief by post, no right needed", Viewer{Scope: []string{"u1"}}, true},
		{"named on a request, no right and no post", Viewer{EmployeeRef: "deputy", NamedApprover: true}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.v.CanOpenSection(); got != tc.want {
				t.Errorf("CanOpenSection = %v", got)
			}
		})
	}
}

func TestViewerCanView(t *testing.T) {
	q := Request{ApplicantRef: "author", ApproverRef: "deputy", UnitRef: "u1"}

	tests := []struct {
		name string
		v    Viewer
		want bool
	}{
		{"author with the right", Viewer{EmployeeRef: "author", Granted: true}, true},
		{"author who lost the right", Viewer{EmployeeRef: "author"}, false},
		{"approver named on the request", Viewer{EmployeeRef: "deputy"}, true},
		{"chief of the applicant's department", Viewer{EmployeeRef: "boss", Scope: []string{"u1"}}, true},
		{"chief of another department", Viewer{EmployeeRef: "boss", Scope: []string{"u2"}}, false},
		{"colleague with the right sees only their own", Viewer{EmployeeRef: "other", Granted: true}, false},
		{"view all reaches anyone's request", Viewer{ViewAll: true}, true},
		{"unlinked account does not match empty refs", Viewer{Granted: true}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.v.CanView(q); got != tc.want {
				t.Errorf("CanView = %v", got)
			}
		})
	}

	t.Run("no approver on the request does not let an unlinked account in", func(t *testing.T) {
		if (Viewer{}).CanView(Request{ApplicantRef: "author"}) {
			t.Error("unlinked viewer sees a request with no approver")
		}
	})
	t.Run("a request with no unit is in nobody's scope", func(t *testing.T) {
		if (Viewer{EmployeeRef: "boss", Scope: []string{""}}).CanView(Request{ApplicantRef: "author"}) {
			t.Error("an empty unit matched a scope")
		}
	})
}

func TestUserJSONHidesTheGrant(t *testing.T) {
	now := time.Now()
	raw, err := json.Marshal(auth.User{
		ID: "1", PaymentRequestsGrant: true, PaymentRequestsGrantBy: "admin@x", PaymentRequestsGrantAt: &now,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"aymentRequests", "admin@x"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("user JSON exposes %q, /users is open to chiefs: %s", leak, raw)
		}
	}
}

type fakeAccessUsers struct {
	users   map[string]auth.User
	updates []bson.M
}

func (f *fakeAccessUsers) FindByID(_ context.Context, id string) (auth.User, error) {
	u, ok := f.users[id]
	if !ok {
		return auth.User{}, auth.ErrNotFound
	}
	return u, nil
}

func (f *fakeAccessUsers) Update(_ context.Context, id string, fields bson.M) error {
	f.updates = append(f.updates, fields)
	u := f.users[id]
	if v, ok := fields["payment_requests_grant"].(bool); ok {
		u.PaymentRequestsGrant = v
	}
	f.users[id] = u
	return nil
}

type fakeOneCAccess map[string]bool

func (f fakeOneCAccess) HasOneCAccess(_ context.Context, ref string) (bool, error) {
	return f[ref], nil
}

// IsNamedApprover answers for refs prefixed "approver:" in the same map.
func (f fakeOneCAccess) IsNamedApprover(_ context.Context, ref string) (bool, error) {
	return f["approver:"+ref], nil
}

type fakeOrg struct{ chiefs map[string]bool }

func (f fakeOrg) CoversUnit(string, string) bool { return false }
func (f fakeOrg) UnitFor(string) string          { return "" }
func (f fakeOrg) LeadsUnit(string, string) bool  { return false }
func (f fakeOrg) DepartmentFor(string) string    { return "" }
func (f fakeOrg) HeadsAnyUnit(ref string) bool   { return f.chiefs[ref] }

func accessFixture() (*fakeAccessUsers, *AccessHandler) {
	users := &fakeAccessUsers{users: map[string]auth.User{
		"plain": {ID: "plain", OneCRef: "e-plain"},
		"role":  {ID: "role", OneCRef: "e-role"},
		"chief": {ID: "chief", OneCRef: "e-chief"},
		"extra": {ID: "extra", OneCRef: "e-extra", ExtraUnits: []string{"u9"}},
	}}
	h := NewAccessHandler(users, fakeOneCAccess{"e-role": true}, fakeOrg{chiefs: map[string]bool{"e-chief": true}})
	return users, h
}

// accessRouter mirrors the wiring in main: reading and switching the right sit
// behind RequireSystemAdmin, the caller's own answer does not.
func accessRouter(h *AccessHandler, c *httpx.Claims) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(httpx.WithClaims(req.Context(), c)))
		})
	})
	r.Get("/me/payment-request-access", h.Mine)
	r.Group(func(r chi.Router) {
		r.Use(httpx.RequireSystemAdmin)
		r.Get("/users/{id}/payment-request-access", h.Get)
		r.Put("/users/{id}/payment-request-access", h.Set)
	})
	return r
}

func call(t *testing.T, h http.Handler, method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestAdminSeesSources(t *testing.T) {
	_, h := accessFixture()
	admin := &httpx.Claims{UserID: "admin", Email: "admin@x", SystemRole: auth.SysAdmin}
	router := accessRouter(h, admin)

	tests := []struct {
		id                 string
		fromOneC, position bool
	}{
		{"plain", false, false},
		{"role", true, false},
		{"chief", false, true},
		{"extra", false, true},
	}
	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			rec, out := call(t, router, http.MethodGet, "/users/"+tc.id+"/payment-request-access", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			if out["fromOneC"] != tc.fromOneC || out["byPosition"] != tc.position || out["granted"] != false {
				t.Errorf("got %v", out)
			}
		})
	}

	if rec, _ := call(t, router, http.MethodGet, "/users/nobody/payment-request-access", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown user: status %d", rec.Code)
	}
}

func TestAdminSwitchesOnlyTheGrant(t *testing.T) {
	users, h := accessFixture()
	admin := &httpx.Claims{UserID: "admin", Email: "admin@x", SystemRole: auth.SysAdmin}
	router := accessRouter(h, admin)

	rec, out := call(t, router, http.MethodPut, "/users/role/payment-request-access", `{"granted":true}`)
	if rec.Code != http.StatusOK || out["granted"] != true || out["fromOneC"] != true {
		t.Fatalf("grant: %d %v", rec.Code, out)
	}
	if got := users.updates[0]["payment_requests_grant_by"]; got != "admin@x" {
		t.Errorf("who changed it was not recorded: %v", got)
	}

	rec, out = call(t, router, http.MethodPut, "/users/role/payment-request-access", `{"granted":false}`)
	if rec.Code != http.StatusOK || out["granted"] != false {
		t.Fatalf("revoke: %d %v", rec.Code, out)
	}
	if out["fromOneC"] != true {
		t.Error("the admin's switch must not touch the right that comes from 1C")
	}

	for _, update := range users.updates {
		if _, touched := update["onec_ref"]; touched {
			t.Errorf("update touched the 1C link: %v", update)
		}
	}

	if rec, _ := call(t, router, http.MethodPut, "/users/role/payment-request-access", `{}`); rec.Code != http.StatusBadRequest {
		t.Errorf("missing value: status %d", rec.Code)
	}
	if rec, _ := call(t, router, http.MethodPut, "/users/nobody/payment-request-access", `{"granted":true}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown user: status %d", rec.Code)
	}
}

func TestOnlyASystemAdminManagesTheRight(t *testing.T) {
	users, h := accessFixture()
	chief := &httpx.Claims{UserID: "chief", Email: "chief@x", SystemRole: auth.SysUser, Scope: []string{"u1"}}
	router := accessRouter(h, chief)

	if rec, _ := call(t, router, http.MethodPut, "/users/plain/payment-request-access", `{"granted":true}`); rec.Code != http.StatusForbidden {
		t.Errorf("chief switching: status %d", rec.Code)
	}
	if rec, _ := call(t, router, http.MethodGet, "/users/plain/payment-request-access", ""); rec.Code != http.StatusForbidden {
		t.Errorf("chief reading: status %d", rec.Code)
	}
	if len(users.updates) != 0 {
		t.Errorf("writes happened: %v", users.updates)
	}
}

func TestMine(t *testing.T) {
	users, h := accessFixture()
	users.users["admin"] = auth.User{ID: "admin", OneCRef: "e-admin", SystemRole: auth.SysAdmin}

	tests := []struct {
		name   string
		claims *httpx.Claims
		want   bool
	}{
		{"no right", &httpx.Claims{UserID: "plain"}, false},
		{"1C role", &httpx.Claims{UserID: "role"}, true},
		{"chief by post", &httpx.Claims{UserID: "chief", Scope: []string{"u1"}}, true},
		{"system admin gets nothing for the system role", &httpx.Claims{UserID: "admin", SystemRole: auth.SysAdmin}, false},
		{"system admin who heads a department", &httpx.Claims{UserID: "admin", SystemRole: auth.SysAdmin, Scope: []string{"it"}}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec, out := call(t, accessRouter(h, tc.claims), http.MethodGet, "/me/payment-request-access", "")
			if rec.Code != http.StatusOK || out["canOpen"] != tc.want {
				t.Errorf("%d %v", rec.Code, out)
			}
		})
	}

	t.Run("a withdrawn grant stops working at once, whatever the token says", func(t *testing.T) {
		u := users.users["plain"]
		u.PaymentRequestsGrant = true
		users.users["plain"] = u
		claims := &httpx.Claims{UserID: "plain"}
		if _, out := call(t, accessRouter(h, claims), http.MethodGet, "/me/payment-request-access", ""); out["canOpen"] != true {
			t.Fatalf("granted: %v", out)
		}
		u.PaymentRequestsGrant = false
		users.users["plain"] = u
		if _, out := call(t, accessRouter(h, claims), http.MethodGet, "/me/payment-request-access", ""); out["canOpen"] != false {
			t.Errorf("withdrawn: %v", out)
		}
	})
}

func TestAdminSwitchesViewAllApartFromTheGrant(t *testing.T) {
	users, h := accessFixture()
	admin := &httpx.Claims{UserID: "admin", Email: "admin@x", SystemRole: auth.SysAdmin}
	router := accessRouter(h, admin)

	rec, _ := call(t, router, http.MethodPut, "/users/plain/payment-request-access", `{"viewAll":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	update := users.updates[len(users.updates)-1]
	if update["payment_requests_view_all"] != true || update["payment_requests_grant_by"] != "admin@x" {
		t.Errorf("update = %v", update)
	}
	if _, touched := update["payment_requests_grant"]; touched {
		t.Errorf("view all changed the entry right: %v", update)
	}
}

func TestUserJSONHidesViewAll(t *testing.T) {
	raw, err := json.Marshal(auth.User{PaymentRequestsViewAll: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "viewall") {
		t.Errorf("exposed: %s", raw)
	}
}

func TestVisibleFilterViewAllNarrowsNothing(t *testing.T) {
	filter, ok := visibleFilter(Viewer{ViewAll: true})
	if !ok {
		t.Fatal("view all reaches nothing")
	}
	if len(filter) != 0 {
		t.Errorf("filter = %v", filter)
	}
	ListFilter{}.apply(filter)
	if len(filter) != 1 || filter["active"] != true {
		t.Errorf("the list hides deleted requests by default: %v", filter)
	}
}

type fakeJournal struct {
	rows []AccessChange
	fail bool
}

func (f *fakeJournal) RecordAccessChange(_ context.Context, c AccessChange) error {
	if f.fail {
		return errors.New("down")
	}
	f.rows = append(f.rows, c)
	return nil
}

func (f *fakeJournal) AccessChanges(context.Context, string, int64) ([]AccessChange, error) {
	return f.rows, nil
}

// Every change leaves a row that the next one doesn't overwrite, and a change
// that can't be recorded doesn't happen.
func TestAccessChangesAreJournaled(t *testing.T) {
	admin := &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}
	put := func(h *AccessHandler, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/users/plain/payment-request-access", strings.NewReader(body))
		accessRouter(h, admin).ServeHTTP(rec, req)
		return rec
	}

	users, h := accessFixture()
	j := &fakeJournal{}
	h.WithJournal(j)
	if rec := put(h, `{"viewAll":true}`); rec.Code != http.StatusOK {
		t.Fatalf("first change: %d %s", rec.Code, rec.Body)
	}
	rec := put(h, `{"granted":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("second change: %d %s", rec.Code, rec.Body)
	}
	if len(j.rows) != 2 || j.rows[0].Actor != "root@x" || j.rows[0].UserID != "plain" ||
		j.rows[0].ViewAll == nil || !*j.rows[0].ViewAll || j.rows[0].Granted != nil ||
		j.rows[1].Granted == nil || j.rows[1].ViewAll != nil {
		t.Fatalf("journal: %+v", j.rows)
	}
	if !strings.Contains(rec.Body.String(), `"log":[`) {
		t.Errorf("the admin's view must carry the journal: %s", rec.Body)
	}

	before := len(users.updates)
	j.fail = true
	if rec := put(h, `{"viewAll":false}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("journal down: %d", rec.Code)
	}
	if len(users.updates) != before {
		t.Error("a change the journal refused must not be applied")
	}
}

func TestNobodySwitchesTheirOwnAccess(t *testing.T) {
	users, h := accessFixture()
	me := &httpx.Claims{UserID: "plain", Email: "plain@x", SystemRole: auth.SysAdmin}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/users/plain/payment-request-access", strings.NewReader(`{"viewAll":true}`))
	accessRouter(h, me).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "self_grant") {
		t.Fatalf("own access: %d %s", rec.Code, rec.Body)
	}
	if len(users.updates) != 0 {
		t.Error("nothing may change")
	}
}
