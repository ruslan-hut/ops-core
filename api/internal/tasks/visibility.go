package tasks

import (
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Who may read a task, in its two forms side by side: CanView for one task
// (GET /tasks/{id} and every other single-task check) and Visibility.filter for
// a list (GET /tasks, the board, the project and profile lists). They must
// answer the same; visibility_integration_test.go holds them equal.
//
// Both are auth.CanViewTask — the claims-only rule — widened by one thing the
// token can't tell: whoever heads every root unit (auth.SeesEverything) reads
// every task that is neither restricted nor in a closed project, a task filed
// under no unit included.

// viewTree is the org tree CanView asks seesAll with — set by UseOrg, the
// same resolver the handlers hand VisibilityFor.
var viewTree atomic.Pointer[OrgTree]

// seesAll reports whether the caller reads the whole company's open work: a
// populated tree whose every root they head. No tree, or an empty one, grants
// nothing — an empty 1C sync never widens anyone's reading.
func seesAll(c *httpx.Claims, org OrgTree) bool {
	// Only a chief can head every root; the check keeps the tree (Roots sorts
	// on every call) out of the many reads that reject a task.
	if c == nil || org == nil || !auth.IsChief(c) {
		return false
	}
	return org.Populated() && auth.SeesEverything(c, org.Roots())
}

// CanView reports whether the caller may read t — the GET /tasks/{id} rule,
// for every reader in and outside this package (the MCP work-task tools, files,
// realtime fan-out, reports).
func CanView(c *httpx.Claims, t Task) bool {
	var org OrgTree
	if p := viewTree.Load(); p != nil {
		org = *p
	}
	return canViewIn(c, t, org)
}

// canViewIn is CanView against a given tree — what VisibilityFor(c, org)
// filters by.
func canViewIn(c *httpx.Claims, t Task, org OrgTree) bool {
	if auth.CanViewTask(c, taskZone(t)) {
		return true
	}
	return !t.Closed() && seesAll(c, org)
}

// visibilityFor decides how much of the task list a caller may read.
//
// Returns nil — meaning unscoped — for a system admin, and for no claims
// (shouldn't happen behind JWTAuth). Returns All — every task except
// restricted ones and closed projects' — when the caller heads every root unit
// of a populated tree (seesAll). Otherwise the caller sees work they're
// attached to, work in their own department, and work anywhere in a unit they
// head or lead.
func (h *Handler) visibilityFor(c *httpx.Claims) *Visibility {
	return VisibilityFor(c, h.org)
}

// VisibilityFor is the package-level form, for the other packages that read the
// tasks collection — the dashboard aggregate and the calendar. They must scope
// by exactly the same rule as GET /tasks, and the only way to guarantee that is
// to share the implementation rather than copy it.
//
// A nil org is treated the same as an unpopulated one (logged): nobody is All,
// so an empty 1C sync narrows the list to what the token grants, never widens
// it. Only a system admin is fully unscoped (nil).
func VisibilityFor(c *httpx.Claims, org OrgTree) *Visibility {
	if c == nil || auth.IsSystemAdmin(c) {
		return nil
	}
	// No tree means nobody can be shown to cover the whole company: an empty 1C
	// sync narrows the list to what the token itself grants, it never widens it.
	if org != nil {
		if !org.Populated() {
			slog.Warn("tasks.list_no_org_tree", "email", c.Email)
		} else if seesAll(c, org) {
			return &Visibility{Email: c.Email, All: true}
		}
	}
	return &Visibility{
		Email: c.Email,
		Dept:  withUnit(c.Dept, c.UnitID),
		Scope: c.Scope,
		Lead:  c.Lead,
		Chief: auth.IsChief(c),
	}
}

// withUnit is the department's units with the caller's own one added, which
// auth.InDepartment counts whatever the claim says — the filter must agree.
func withUnit(dept []string, unit string) []string {
	if unit == "" || slices.Contains(dept, unit) {
		return dept
	}
	return append(append(make([]string, 0, len(dept)+1), dept...), unit)
}

// Visibility scopes a list query to what one caller is allowed to read.
//
// Nil means unscoped — reserved for system admins. Whoever heads every root
// unit (auth.SeesEverything) gets All: everything except other people's
// restricted tasks and closed projects, a task under no unit included. It is
// the server-side enforcement of the rule CanView applies to a single task, and
// the two must be kept in step: a task readable via GET /tasks/{id} but absent
// from GET /tasks (or the reverse) is a bug.
type Visibility struct {
	Email string
	// Dept is every unit of the caller's department: they read its work.
	Dept []string
	// Scope is the caller's flattened chief subtree.
	Scope []string
	// Lead is the units the caller manages as a team lead. Inside Dept in
	// practice; listed so the filter answers what CanView does regardless.
	Lead []string
	// All widens the unit rule to every unit — but, like the unit rule
	// itself, never to a restricted task the caller isn't attached to.
	All bool
	// Chief adds the tasks whose visibility level is open to chiefs.
	Chief bool
}

// notProjectRestricted lets a task through whoever asks: only a closed project
// narrows the people named on a task.
var notProjectRestricted = bson.M{"project_restricted": bson.M{"$ne": true}}

// filter renders the visibility clause, the Mongo form of CanView:
// "I'm attached to it" (and no closed project shuts me out), "I'm in its
// project's circle" (and it isn't closed on its own), "it belongs to a unit I
// run or sit in" or its level admits me (and it is closed by neither).
func (v Visibility) filter() bson.M {
	// The circle is stored lower-cased (auth.ProjectZone.Circle).
	inCircle := bson.M{"project_people": strings.ToLower(v.Email)}
	or := []bson.M{
		{
			"$or": []bson.M{
				{"created_by": emailIs(v.Email)},
				{"owner_email": emailIs(v.Email)},
				{"responsible.email": emailIs(v.Email)},
				{"participants.email": emailIs(v.Email)},
				{"watchers.email": emailIs(v.Email)},
				{"reviewer.email": emailIs(v.Email)},
				// Holding a job carries the rights of the responsible on its
				// parts, so it has to carry the read too — CanViewTask and
				// this filter must answer the same. Stored lower-cased.
				{"parent_leads": strings.ToLower(v.Email)},
			},
			"$and": []bson.M{{"$or": []bson.M{notProjectRestricted, inCircle}}},
		},
		{"project_people": strings.ToLower(v.Email), "restricted": bson.M{"$ne": true}},
	}

	// The department grants read access to its work; scope and team lead posts
	// grant it to everything beneath a unit the caller heads or leads.
	units := make([]string, 0, len(v.Dept)+len(v.Scope)+len(v.Lead))
	seen := map[string]bool{}
	for _, list := range [][]string{v.Dept, v.Scope, v.Lead} {
		for _, u := range list {
			if u != "" && !seen[u] {
				seen[u] = true
				units = append(units, u)
			}
		}
	}
	switch {
	case v.All:
		or = append(or, bson.M{"restricted": bson.M{"$ne": true}, "project_restricted": bson.M{"$ne": true}})
	case len(units) > 0:
		or = append(or, bson.M{"unit_id": bson.M{"$in": units}, "restricted": bson.M{"$ne": true}, "project_restricted": bson.M{"$ne": true}})
	}
	if !v.All {
		// Visibility levels (auth.EffectiveVisibility). Outside a project the
		// task's own level decides. In one, the project's level must admit the
		// caller, and the task's own, if it set one, must too: it narrows the
		// project's, never widens it.
		open := []string{auth.VisibilityAll}
		if v.Chief {
			open = append(open, auth.VisibilityChiefs)
		}
		or = append(or,
			bson.M{
				"linked_project_id": bson.M{"$in": bson.A{nil, ""}},
				"visibility":        bson.M{"$in": open},
				"restricted":        bson.M{"$ne": true},
			},
			bson.M{
				"linked_project_id":  bson.M{"$nin": bson.A{nil, ""}},
				"project_visibility": bson.M{"$in": open},
				"visibility":         bson.M{"$in": append(bson.A{nil, ""}, toA(open)...)},
				"restricted":         bson.M{"$ne": true},
				"project_restricted": bson.M{"$ne": true},
			},
		)
	}

	return bson.M{"$or": or}
}

// toA converts for a bson $in list.
func toA(in []string) bson.A {
	out := make(bson.A, 0, len(in))
	for _, s := range in {
		out = append(out, s)
	}
	return out
}
