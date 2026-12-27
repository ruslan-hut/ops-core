package admin

import (
	"reflect"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
)

// fakeScopes places each 1C ref in a unit; "ref-chief" heads Finance.
type fakeScopes struct{}

func (fakeScopes) ScopeFor(ref string) auth.OrgScope {
	switch ref {
	case "ref-it":
		return auth.OrgScope{UnitID: "IT"}
	case "ref-chief":
		return auth.OrgScope{UnitID: "Finance", Scope: []string{"Finance"}}
	}
	return auth.OrgScope{}
}
func (fakeScopes) ExpandUnits(ids []string) []string { return ids }

// fakeSections opens review to the IT unit and the knowledge graph to admins.
type fakeSections struct{}

func (fakeSections) Grant(c *httpx.Claims, key string) (sections.Via, string) {
	switch {
	case key == sections.Review && c.UnitID == "IT":
		return sections.ViaUnit, "IT"
	case key == sections.KnowledgeGraph && auth.IsSystemAdmin(c):
		return sections.ViaRole, ""
	}
	return sections.ViaNone, ""
}

func TestMatrix(t *testing.T) {
	users := []auth.User{
		{ID: "admin", SystemRole: auth.SysAdmin},
		{ID: "dev", SystemRole: auth.SysUser, OneCRef: "ref-it", GraphEditor: true},
		{ID: "chief", SystemRole: auth.SysUser, OneCRef: "ref-chief"},
		{ID: "clerk", SystemRole: auth.SysUser, OneCRef: "ref-clerk", PaymentRequestsGrant: true, WikiEditor: true},
		{ID: "approver", SystemRole: auth.SysUser, OneCRef: "ref-appr", MatrixEditor: true},
		{ID: "plain", SystemRole: auth.SysUser},
		{ID: "gone", SystemRole: auth.SysAdmin, AccountState: auth.AccountInactive},
		{ID: "nologin", SystemRole: auth.SysUser, AccountState: auth.AccountNoLogin},
	}
	oneC := set([]string{"ref-clerk"})
	named := set([]string{"ref-appr"})
	got := map[string]map[string]Cell{}
	for _, row := range matrix(users, fakeScopes{}, fakeSections{}, oneC, named) {
		got[row.ID] = row.Access
	}

	want := map[string]map[string]Cell{
		"admin": {
			ColAdmin:                {Via: []string{"role"}},
			sections.KnowledgeGraph: {Via: []string{"role"}},
		},
		"dev": {
			sections.Review: {Via: []string{"unit"}, Unit: "IT"},
			ColGraphEditor:  {Via: []string{ViaGrant}},
		},
		"chief": {
			sections.PaymentRequests: {Via: []string{ViaPosition}},
		},
		"clerk": {
			sections.PaymentRequests: {Via: []string{ViaGrant, ViaOneC}},
			ColWikiEditor:            {Via: []string{ViaGrant}},
		},
		"approver": {
			sections.PaymentRequests: {Via: []string{ViaApprover}},
			ColMatrixEditor:          {Via: []string{ViaGrant}},
		},
		"plain": {},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("matrix =\n%+v\nwant\n%+v", got, want)
	}
}

func TestColumnsFollowTheRegistry(t *testing.T) {
	cols := columns()
	if cols[0] != ColAdmin || cols[len(cols)-1] != ColMatrixEditor {
		t.Fatalf("columns = %v", cols)
	}
	if len(cols) != len(sections.Registry)+4 {
		t.Fatalf("columns = %v, want every section plus four", cols)
	}
}
