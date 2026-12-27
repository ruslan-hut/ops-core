package onecaudit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func asCaller(r *http.Request, email, role string) *http.Request {
	return r.WithContext(httpx.WithClaims(r.Context(), &httpx.Claims{Email: email, SystemRole: role}))
}

// An agent's account gets no people back, however it calls: every by / …By
// field is dropped, deep inside arrays too; a person's answer is untouched.
func TestReplyDropsPeopleForAgent(t *testing.T) {
	body := map[string]any{
		"object": Object{ID: "AO1", CreatedBy: "owner@x", Acceptance: &Acceptance{State: AcceptanceReturned, By: "owner@x", Comment: "c"}},
		"checks": []Check{{ID: "AC1", ProposedBy: "agent@x", DecidedBy: "owner@x",
			Comments: []Comment{{By: "owner@x", ByRole: RoleOwner, Text: "t"}},
			History:  []Event{{By: "owner@x", ByRole: RoleOwner, What: "approved"}}}},
	}
	for _, c := range []struct {
		role   string
		emails bool
	}{{"agent", false}, {"user", true}} {
		w := httptest.NewRecorder()
		reply(w, asCaller(httptest.NewRequest(http.MethodGet, "/", nil), "x@x", c.role), http.StatusOK, body)
		out := w.Body.String()
		if got := strings.Contains(out, "@x"); got != c.emails {
			t.Errorf("%s: emails in answer = %v: %s", c.role, got, out)
		}
		if !strings.Contains(out, `"byRole":"owner"`) {
			t.Errorf("%s: the role must stay: %s", c.role, out)
		}
	}
}

func TestResolveRefusesAgent(t *testing.T) {
	h := NewHandler(nil, NewCachedResolver(nil))
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/onec-audit/resolve", strings.NewReader(`{"refs":[]}`))
	h.Resolve(w, asCaller(r, "agent@x", "agent"))
	if w.Code != http.StatusForbidden {
		t.Errorf("agent resolve = %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodPost, "/onec-audit/resolve", strings.NewReader(`{"refs":["User:`+uA+`"]}`))
	h.Resolve(w, asCaller(r, "owner@x", "user"))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"configured":false`) {
		t.Errorf("owner resolve = %d %s", w.Code, w.Body)
	}
}
