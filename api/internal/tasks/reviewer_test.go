package tasks

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Absent and null mean different things on the wire — default vs no review
// on create, keep vs clear on patch — so the field must tell them apart.
func TestReviewerField(t *testing.T) {
	for _, tc := range []struct {
		name  string
		body  string
		sent  bool
		email string
		ok    bool
	}{
		{"absent", `{}`, false, "", true},
		{"null clears", `{"reviewer":null}`, true, "", true},
		{"blank email clears", `{"reviewer":{"email":"  "}}`, true, "", true},
		{"person", `{"reviewer":{"email":" qa@x ","name":"QA"}}`, true, "qa@x", true},
		{"garbage", `{"reviewer":"qa@x"}`, true, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req patchReq
			if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
				t.Fatal(err)
			}
			if req.Reviewer.sent() != tc.sent {
				t.Fatalf("sent = %v, want %v", req.Reviewer.sent(), tc.sent)
			}
			if !tc.sent {
				return
			}
			p, ok := req.Reviewer.person()
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			got := ""
			if p != nil {
				got = p.Email
			}
			if got != tc.email {
				t.Fatalf("email = %q, want %q", got, tc.email)
			}
		})
	}
}

func TestDefaultReviewer(t *testing.T) {
	// The tree: lead@x leads dev@x and dev2@x; ops@x's unit has no team lead;
	// lead@x has none over themselves. boss@x heads dev@x's unit.
	leads := map[string]string{"dev@x": "lead@x", "dev2@x": "lead@x", "other@x": "lead2@x"}
	leadOf := func(email string) string { return leads[strings.ToLower(email)] }
	bossOversees := func(email string) bool { return strings.EqualFold(email, "dev@x") }
	none := func(string) bool { return false }
	full := func(oversees func(string) bool) ReviewerOrg { return ReviewerOrg{Oversees: oversees, LeadOf: leadOf} }

	for _, tc := range []struct {
		name        string
		author      string
		tags        []string
		responsible []string
		org         ReviewerOrg
		want        string
	}{
		{"chief author over the doer reviews", "boss@x", nil, []string{"dev@x"}, full(bossOversees), "boss@x"},
		{"managing any one of the doers is enough", "boss@x", nil, []string{"peer@x", "dev@x"}, full(bossOversees), "boss@x"},
		{"team lead author reviews", "lead@x", nil, []string{"dev@x"}, full(func(string) bool { return true }), "lead@x"},
		{"team lead author, oversees unknown: still the author", "lead@x", nil, []string{"dev@x"}, full(nil), "lead@x"},
		{"author from outside: the doer's team lead", "sales@x", nil, []string{"dev@x"}, full(none), "lead@x"},
		{"several doers: the lead of the first who has one", "sales@x", nil, []string{"nolead@x", "other@x", "dev@x"}, full(none), "lead2@x"},
		{"cross-department project: the doer's lead, not the project's", "pm@x", nil, []string{"other@x"}, full(none), "lead2@x"},
		{"own task", "dev@x", nil, []string{"dev@x"}, full(none), ""},
		{"own task, case differs", "DEV@x", nil, []string{"dev@x"}, full(none), ""},
		{"ops task", "sales@x", []string{"Ops"}, []string{"dev@x"}, full(none), ""},
		{"unit without a team lead", "sales@x", nil, []string{"nolead@x"}, full(none), ""},
		{"team lead is the doer", "sales@x", nil, []string{"lead@x"}, full(none), ""},
		{"team lead among the doers is skipped", "sales@x", nil, []string{"dev@x", "lead@x"}, full(none), ""},
		{"agent author: no lead", "bot@x", nil, []string{"dev@x"}, ReviewerOrg{Oversees: none}, ""},
		{"system-created task", "system", nil, []string{"dev@x"}, full(none), ""},
		{"no author", "", nil, []string{"dev@x"}, full(none), ""},
		{"no tree", "boss@x", nil, []string{"dev@x"}, ReviewerOrg{}, ""},
		{"restricted task: no lead", "sales@x", nil, []string{"dev@x"}, full(none).Within(true, false, nil), ""},
		{"restricted task: the author over the doer still reviews", "boss@x", nil, []string{"dev@x"}, full(bossOversees).Within(true, false, nil), "boss@x"},
		{"closed project, lead in the circle", "sales@x", nil, []string{"dev@x"}, full(none).Within(false, true, []string{"dev@x", "LEAD@x"}), "lead@x"},
		{"closed project, lead outside the circle", "sales@x", nil, []string{"dev@x"}, full(none).Within(false, true, []string{"dev@x"}), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resp []Person
			for _, e := range tc.responsible {
				resp = append(resp, Person{Email: e})
			}
			got := ""
			if r := DefaultReviewer(tc.author, "", tc.tags, resp, tc.org); r != nil {
				got = r.Email
			}
			if !strings.EqualFold(got, tc.want) {
				t.Fatalf("reviewer = %q, want %q", got, tc.want)
			}
		})
	}
	if r := DefaultReviewer("boss@x", "Boss", nil, []Person{{Email: "dev@x"}}, full(bossOversees)); r == nil || r.Name != "Boss" {
		t.Fatalf("the author keeps their name, got %#v", r)
	}
}

// An agent's account gets no team lead; anyone else does.
func TestClaimsReviewerOrg(t *testing.T) {
	org := leadUnits{mapUnits{"dev@x": "smm"}, map[string]string{"dev@x": "lead@x"}}
	if o := ClaimsReviewerOrg(&httpx.Claims{Email: "sales@x"}, org); o.LeadOf == nil || o.LeadOf("dev@x") != "lead@x" {
		t.Fatal("a person's request carries the team lead lookup")
	}
	if o := ClaimsReviewerOrg(&httpx.Claims{Email: "bot@x", SystemRole: auth.SysAgent}, org); o.LeadOf != nil {
		t.Fatal("an agent's task carries on as its own: no team lead")
	}
	if o := ClaimsReviewerOrg(&httpx.Claims{Email: "sales@x"}, mapUnits{}); o.LeadOf != nil {
		t.Fatal("a lookup that knows no team leads gives none")
	}
	if o := RecordReviewerOrg(org, "sales@x"); o.LeadOf == nil || o.Oversees != nil {
		t.Fatal("from the tree: team leads, and no oversees without ManagesWorkOf")
	}
}

type leadUnits struct {
	mapUnits
	leads map[string]string
}

func (l leadUnits) TeamLeadOfEmail(email string) string { return l.leads[strings.ToLower(email)] }

// ClaimsOverseer reads the caller's chief scope and team lead units.
func TestClaimsOverseer(t *testing.T) {
	org := mapUnits{"smm@x": "mkt-smm", "pr@x": "mkt-pr", "sales@x": "sales"}
	lead := &httpx.Claims{Email: "lead@x", Lead: []string{"mkt-smm"}}
	cmo := &httpx.Claims{Email: "cmo@x", Scope: []string{"mkt", "mkt-smm", "mkt-pr"}}
	peer := &httpx.Claims{Email: "peer@x", UnitID: "mkt-smm", Dept: []string{"mkt", "mkt-smm", "mkt-pr"}}

	if !claimsOverseer(lead, org)("smm@x") {
		t.Fatal("a team lead oversees their підрозділ")
	}
	if claimsOverseer(lead, org)("pr@x") {
		t.Fatal("…and without the department claim, nothing beyond it")
	}
	lead.Dept = []string{"mkt", "mkt-smm", "mkt-pr"}
	if !claimsOverseer(lead, org)("pr@x") {
		t.Fatal("a team lead accepts the work they hand anywhere in their department")
	}
	if claimsOverseer(lead, org)("sales@x") {
		t.Fatal("another department is not a team lead's team")
	}
	if !claimsOverseer(cmo, org)("pr@x") {
		t.Fatal("a chief oversees the units they head")
	}
	if claimsOverseer(peer, org)("smm@x") {
		t.Fatal("sharing a department is not overseeing")
	}
	if claimsOverseer(cmo, nil)("pr@x") {
		t.Fatal("no lookup places nobody")
	}
}

type mapUnits map[string]string

func (m mapUnits) UnitOfEmail(email string) string { return m[strings.ToLower(email)] }
