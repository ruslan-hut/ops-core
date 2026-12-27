package tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// leadOrg is a tree with team leads: lead@x leads dev@x's підрозділ UA; nolead@x
// sits in UB, which has none.
type leadOrg struct{ fakeOrgTree }

func (leadOrg) TeamLeadOfEmail(email string) string {
	if strings.EqualFold(email, "dev@x") {
		return "lead@x"
	}
	return ""
}

// The default reviewer on create, as stored: the doer's team lead for an author
// from outside, nobody where the rule says so, and never over the author's choice.
func TestCreateTeamLeadReviewer(t *testing.T) {
	repo := testRepo(t)
	org := leadOrg{fakeOrgTree{orgWithHeads{
		units: map[string]string{"dev@x": "UA", "lead@x": "UA", "nolead@x": "UB", "sales@x": "US", "qa@x": "US"},
		known: map[string]bool{"UA": true, "UB": true, "US": true, "UP": true},
	}}}
	closed := ProjectRef{UnitID: "UP", Responsible: []Person{{Email: "sales@x"}}, Zone: auth.ProjectZone{
		CreatedBy: "sales@x", Responsible: []string{"sales@x"}, Participants: []string{"dev@x"}, UnitID: "UP", Restricted: true,
	}}
	h := NewHandler(repo, nil, nil, nil, nil).WithOrgTree(org).WithProjects(oneProject{closed}).
		WithPersonNames(func(_ context.Context, email string) string {
			if email == "lead@x" {
				return "Lead"
			}
			return ""
		})
	deadline := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)

	sales := &httpx.Claims{Email: "sales@x", Name: "Sales", UnitID: "US"}
	agent := &httpx.Claims{Email: "bot@x", UnitID: "US", SystemRole: auth.SysAgent}
	lead := &httpx.Claims{Email: "lead@x", Name: "Lead", UnitID: "UA", Lead: []string{"UA"}, Dept: []string{"UA"}}
	for _, tc := range []struct {
		name   string
		c      *httpx.Claims
		extra  string
		resp   string
		want   string
		wantNm string
	}{
		{"author from outside: the doer's team lead", sales, ``, "dev@x", "lead@x", "Lead"},
		{"team lead author reviews as the author", lead, ``, "dev@x", "lead@x", "Lead"},
		{"own task", sales, ``, "sales@x", "", ""},
		{"ops task", sales, `,"tags":["ops"]`, "dev@x", "", ""},
		{"unit without a team lead", sales, ``, "nolead@x", "", ""},
		{"team lead is the doer", sales, ``, "lead@x", "", ""},
		{"agent author", agent, ``, "dev@x", "", ""},
		{"explicit reviewer is kept", sales, `,"reviewer":{"email":"qa@x","name":"QA"}`, "dev@x", "qa@x", "QA"},
		{"explicit no review is kept", sales, `,"reviewer":null`, "dev@x", "", ""},
		{"restricted task: no team lead added", sales, `,"restricted":true`, "dev@x", "", ""},
		{"closed project, lead outside its circle: none, and still created", sales, `,"linkedProjectId":"pj"`, "dev@x", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"title":"t","deadline":"` + deadline + `","responsible":[{"email":"` + tc.resp + `"}]` + tc.extra + `}`
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
			h.Create(rec, req.WithContext(httpx.WithClaims(req.Context(), tc.c)))
			if rec.Code != http.StatusCreated {
				t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
			}
			var made Task
			if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil {
				t.Fatal(err)
			}
			stored, err := repo.Get(context.Background(), made.ID)
			if err != nil {
				t.Fatal(err)
			}
			got, name := "", ""
			if stored.Reviewer != nil {
				got, name = stored.Reviewer.Email, stored.Reviewer.Name
			}
			if got != tc.want || name != tc.wantNm {
				t.Fatalf("reviewer = %q (%q), want %q (%q)", got, name, tc.want, tc.wantNm)
			}
		})
	}
}
