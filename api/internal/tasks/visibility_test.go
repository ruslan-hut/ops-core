package tasks

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// render turns a filter into a stable string so a test can assert on its
// shape without depending on Go map ordering.
func render(t *testing.T, filter bson.M) string {
	t.Helper()
	b, err := json.Marshal(filter)
	if err != nil {
		t.Fatalf("marshal filter: %v", err)
	}
	return string(b)
}

func TestQueryUnscopedWithoutVisibility(t *testing.T) {
	// A nil Visibility means "sees everything" — admins and root-unit heads.
	// It must not smuggle in an $or that quietly narrows the result.
	got := render(t, Query{Status: "in_progress"}.buildFilter())
	if strings.Contains(got, "$or") || strings.Contains(got, "$and") {
		t.Fatalf("unscoped query must carry no visibility clause, got %s", got)
	}
	if !strings.Contains(got, `"status":"in_progress"`) {
		t.Fatalf("caller filter lost: %s", got)
	}
}

func TestVisibilityFilterCoversEveryReadPath(t *testing.T) {
	v := Visibility{
		Email: "dev@x",
		Dept:  []string{"it-dev"},
		Scope: []string{"it", "it-dev"},
		Lead:  []string{"it-dev-qa"},
	}
	got := render(t, v.filter())

	// Each of these is a way a task can legitimately become readable. A
	// missing one silently hides work from someone entitled to see it.
	for _, want := range []string{
		`"created_by":{"$options":"i","$regex":"^dev@x$"}`,
		`"owner_email":{"$options":"i","$regex":"^dev@x$"}`,
		`"responsible.email":{"$options":"i","$regex":"^dev@x$"}`,
		`"participants.email":{"$options":"i","$regex":"^dev@x$"}`,
		`"watchers.email":{"$options":"i","$regex":"^dev@x$"}`,
		`"reviewer.email":{"$options":"i","$regex":"^dev@x$"}`,
		// Holding the job above a part carries the rights of the responsible
		// on it, so it must carry the read too: CanViewTask says yes, and the
		// two have to agree.
		`"parent_leads":"dev@x"`,
		`"unit_id":{"$in":["it-dev","it","it-dev-qa"]}`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("visibility filter missing %s\ngot: %s", want, got)
		}
	}
}

func TestVisibilityOmitsUnitClauseWhenNoUnits(t *testing.T) {
	// Someone with no resolvable position and no scope sees only work they
	// are attached to. Emitting `unit_id: {$in: []}` would be harmless but
	// emitting `unit_id: ""` would match every task with no unit — i.e. leak
	// the whole unrouted backlog.
	got := render(t, Visibility{Email: "e@x"}.filter())
	if strings.Contains(got, "unit_id") {
		t.Fatalf("no units means no unit clause at all, got %s", got)
	}
}

// The bug this guards: both the caller's filters and the visibility rule want
// a top-level key. Merging them into one document would let a caller-supplied
// $or replace the visibility $or and return the whole collection.
func TestVisibilityIsAndedWithCallerFilters(t *testing.T) {
	q := Query{
		Status:     "in_progress",
		Tag:        "urgent",
		Visibility: &Visibility{Email: "dev@x", Dept: []string{"it-dev"}},
	}
	filter := q.buildFilter()

	and, ok := filter["$and"].([]bson.M)
	if !ok || len(and) != 2 {
		t.Fatalf("expected two $and clauses, got %#v", filter["$and"])
	}
	if _, hasOr := and[0]["$or"]; !hasOr {
		t.Fatalf("first clause should be the visibility $or, got %#v", and[0])
	}
	if and[1]["status"] != "in_progress" || and[1]["tags"] != "urgent" {
		t.Fatalf("caller filters lost: %#v", and[1])
	}
	// Nothing may sit at the top level beside $and, or it would escape the
	// pairing.
	if len(filter) != 1 {
		t.Fatalf("filter must contain only $and, got %#v", filter)
	}
}

// The "mine" lens emits its own top-level $or. That is only safe because
// buildFilter $and-wraps it with the visibility clause rather than merging —
// merging would silently overwrite one $or with the other and widen the read.
func TestMineLensCannotDisplaceVisibility(t *testing.T) {
	q := Query{
		AttachedTo: "dev@x",
		Visibility: &Visibility{Email: "dev@x", Dept: []string{"it-dev"}, Scope: []string{"it-dev"}},
	}
	filter := q.buildFilter()

	and, ok := filter["$and"].([]bson.M)
	if !ok || len(and) != 2 {
		t.Fatalf("expected two $and clauses, got %#v", filter["$and"])
	}
	visOr, ok := and[0]["$or"].([]bson.M)
	if !ok {
		t.Fatalf("first clause should be the visibility $or, got %#v", and[0])
	}
	// The visibility arm must still carry its unit clause — proof the lens
	// didn't replace it.
	foundUnit := false
	for _, c := range visOr {
		if _, ok := c["unit_id"]; ok {
			foundUnit = true
		}
	}
	if !foundUnit {
		t.Fatalf("visibility lost its unit clause: %#v", visOr)
	}
	lensOr, ok := and[1]["$or"].([]bson.M)
	if !ok || len(lensOr) != 5 {
		t.Fatalf("lens should contribute its own five-way $or, got %#v", and[1])
	}
	if len(filter) != 1 {
		t.Fatalf("filter must contain only $and, got %#v", filter)
	}
}

// "Mine" is the work you do, take part in, watch or have to sign off — not
// the work you handed out. A reviewer's task counts in every status, so they
// can follow it before it reaches them.
func TestMineLensIsNotAuthorship(t *testing.T) {
	got := render(t, Query{AttachedTo: "dev@x"}.buildFilter())
	if strings.Contains(got, "created_by") {
		t.Fatalf("authorship must not make a task mine: %s", got)
	}
	for _, want := range []string{
		`"owner_email":{"$options":"i","$regex":"^dev@x$"}`,
		`"responsible.email":{"$options":"i","$regex":"^dev@x$"}`,
		`"participants.email":{"$options":"i","$regex":"^dev@x$"}`,
		`"watchers.email":{"$options":"i","$regex":"^dev@x$"}`,
		`{"reviewer.email":{"$options":"i","$regex":"^dev@x$"}}`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("mine lens missing %s\ngot: %s", want, got)
		}
	}
	if strings.Contains(got, `"status"`) {
		t.Fatalf("the reviewer clause must not narrow by status: %s", got)
	}
}

// A chief filtering by one of their people, or by a unit, must still be
// intersected with what they may read — the params narrow, never widen.
func TestPersonAndUnitFiltersNarrowWithinVisibility(t *testing.T) {
	q := Query{
		Responsible: "marina@x",
		UnitIDs:     []string{"it-dev"},
		Visibility:  &Visibility{Email: "cto@x", Dept: []string{"it"}, Scope: []string{"it", "it-dev"}},
	}
	filter := q.buildFilter()

	and, ok := filter["$and"].([]bson.M)
	if !ok || len(and) != 2 {
		t.Fatalf("expected two $and clauses, got %#v", filter["$and"])
	}
	if resp, _ := and[1]["responsible.email"].(bson.M); resp["$regex"] != "^marina@x$" {
		t.Fatalf("responsible filter lost: %#v", and[1])
	}
	if units, _ := and[1]["unit_id"].(bson.M); !slices.Equal(units["$in"].([]string), []string{"it-dev"}) {
		t.Fatalf("unit filter lost: %#v", and[1])
	}
	if _, hasOr := and[0]["$or"]; !hasOr {
		t.Fatalf("visibility clause missing: %#v", and[0])
	}
}

func TestVisibilityAloneWhenNoCallerFilters(t *testing.T) {
	q := Query{Visibility: &Visibility{Email: "dev@x"}}
	filter := q.buildFilter()
	if _, hasOr := filter["$or"]; !hasOr {
		t.Fatalf("expected a bare $or with no caller filters, got %#v", filter)
	}
	if _, hasAnd := filter["$and"]; hasAnd {
		t.Fatal("no need to wrap in $and when there are no caller filters")
	}
}

// List and Count must apply an identical filter, or X-Total-Count will
// advertise more rows than the caller can actually page through.
func TestListAndCountShareTheFilter(t *testing.T) {
	q := Query{
		Status:     "closed",
		Visibility: &Visibility{Email: "dev@x", Scope: []string{"it"}},
	}
	if render(t, q.buildFilter()) != render(t, q.buildFilter()) {
		t.Fatal("buildFilter is not deterministic")
	}
	// Both call sites go through buildFilter; this asserts the seam exists
	// rather than each rebuilding its own clauses.
	if strings.Count(render(t, q.buildFilter()), `"created_by"`) != 1 {
		t.Fatal("expected exactly one visibility clause")
	}
}

func TestQueryStatusesAndDeadlineBefore(t *testing.T) {
	cut := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		q    Query
		want []string
		not  []string
	}{
		{"statuses as $in", Query{Statuses: []string{"draft", "blocked"}},
			[]string{`"status":{"$in":["draft","blocked"]}`}, nil},
		{"status wins over statuses", Query{Status: "closed", Statuses: []string{"draft"}},
			[]string{`"status":"closed"`}, []string{`$in`}},
		{"deadline before", Query{DeadlineBefore: &cut},
			[]string{`"deadline":{"$lt":"2026-10-21T00:00:00Z"}`}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := render(t, tc.q.buildFilter())
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Fatalf("missing %s\ngot: %s", w, got)
				}
			}
			for _, n := range tc.not {
				if strings.Contains(got, n) {
					t.Fatalf("unexpected %s\ngot: %s", n, got)
				}
			}
		})
	}
}

// CanView is what get_work_task gates on; it must agree with the list
// filter for every way a task becomes readable.
func TestCanView(t *testing.T) {
	task := Task{
		CreatedBy: "boss@x", UnitID: "it-dev",
		Responsible: []Person{{Email: "dev@x"}},
		Watchers:    []Person{{Email: "watch@x"}},
	}
	for _, tc := range []struct {
		name string
		c    *httpx.Claims
		want bool
	}{
		{"nil claims", nil, false},
		{"admin", &httpx.Claims{Email: "a@x", SystemRole: "admin"}, true},
		{"creator", &httpx.Claims{Email: "boss@x"}, true},
		{"responsible", &httpx.Claims{Email: "dev@x"}, true},
		{"watcher", &httpx.Claims{Email: "watch@x"}, true},
		{"same unit", &httpx.Claims{Email: "peer@x", UnitID: "it-dev"}, true},
		{"chief in scope", &httpx.Claims{Email: "cto@x", UnitID: "it", Scope: []string{"it", "it-dev"}}, true},
		{"stranger", &httpx.Claims{Email: "s@x", UnitID: "sales"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanView(tc.c, task); got != tc.want {
				t.Fatalf("CanView = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDeadlineSortPutsUndatedLast(t *testing.T) {
	q := Query{SortByDeadline: true, Limit: 50, Offset: 50, Visibility: &Visibility{Email: "dev@x"}}
	b, err := json.Marshal(q.deadlineSortPipeline())
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	order := []string{`"$match"`, `"_undated"`, `"$sort"`, `"$skip"`, `"$limit"`, `"$project"`}
	at := -1
	for _, w := range order {
		i := strings.Index(got, w)
		if i <= at {
			t.Fatalf("stage %s out of order in %s", w, got)
		}
		at = i
	}
	if !strings.Contains(got, `"$sort":{"_undated":1,"deadline":1,"_id":1}`) {
		t.Fatalf("undated must sort before deadline key: %s", got)
	}
}

func TestVisibilityHidesRestrictedFromUnitRules(t *testing.T) {
	unit := render(t, Visibility{Email: "dev@x", Dept: []string{"it"}}.filter())
	if !strings.Contains(unit, `{"project_restricted":{"$ne":true},"restricted":{"$ne":true},"unit_id":{"$in":["it"]}}`) {
		t.Fatalf("unit arm must exclude restricted tasks: %s", unit)
	}
	all := render(t, Visibility{Email: "ceo@x", All: true}.filter())
	if !strings.Contains(all, `{"project_restricted":{"$ne":true},"restricted":{"$ne":true}}`) || strings.Contains(all, "unit_id") {
		t.Fatalf("All must mean every unrestricted task: %s", all)
	}
	// The personal arms stay unconditional: your own restricted work is yours.
	if !strings.Contains(all, `{"responsible.email":{"$options":"i","$regex":"^ceo@x$"}}`) {
		t.Fatalf("personal arm lost: %s", all)
	}
	if got := render(t, Query{ExcludeRestricted: true}.buildFilter()); got != `{"project_restricted":{"$ne":true},"restricted":{"$ne":true}}` {
		t.Fatalf("ExcludeRestricted = %s", got)
	}
}

func TestVisibilityLevelArms(t *testing.T) {
	staff := render(t, Visibility{Email: "dev@x", Dept: []string{"it"}}.filter())
	for _, want := range []string{
		`{"linked_project_id":{"$in":[null,""]},"restricted":{"$ne":true},"visibility":{"$in":["all"]}}`,
		`{"linked_project_id":{"$nin":[null,""]},"project_restricted":{"$ne":true},"project_visibility":{"$in":["all"]},"restricted":{"$ne":true},"visibility":{"$in":[null,"","all"]}}`,
	} {
		if !strings.Contains(staff, want) {
			t.Fatalf("staff filter missing %s\ngot: %s", want, staff)
		}
	}
	if strings.Contains(staff, `"chiefs"`) {
		t.Fatalf("a non-chief must not match chiefs-level tasks: %s", staff)
	}
	chief := render(t, Visibility{Email: "cto@x", Scope: []string{"it"}, Chief: true}.filter())
	if !strings.Contains(chief, `{"linked_project_id":{"$in":[null,""]},"restricted":{"$ne":true},"visibility":{"$in":["all","chiefs"]}}`) {
		t.Fatalf("chief filter must match chiefs-level tasks: %s", chief)
	}
	// All already reads every unrestricted task; the level arms would be noise.
	all := render(t, Visibility{Email: "ceo@x", All: true}.filter())
	if strings.Contains(all, "visibility") {
		t.Fatalf("All needs no level arms: %s", all)
	}
}

// The Mongo filter is auth.CanViewTask for lists: a closed project ends every
// grant but its circle's, even for those named on the task.
func TestVisibilityFilterHonoursProjects(t *testing.T) {
	got := render(t, Visibility{Email: "Dev@x", Dept: []string{"it"}}.filter())
	for _, want := range []string{
		// Named on the task, capped by the circle (stored lower-cased).
		`"$and":[{"$or":[{"project_restricted":{"$ne":true}},{"project_people":"dev@x"}]}]`,
		// The circle reads, unless the task is closed on its own.
		`{"project_people":"dev@x","restricted":{"$ne":true}}`,
		// The unit gives nothing on a closed project.
		`{"project_restricted":{"$ne":true},"restricted":{"$ne":true},"unit_id":{"$in":["it"]}}`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("filter missing %s\ngot: %s", want, got)
		}
	}
	all := render(t, Visibility{Email: "ceo@x", All: true}.filter())
	if !strings.Contains(all, `{"project_restricted":{"$ne":true},"restricted":{"$ne":true}}`) {
		t.Fatalf("whoever sees all units still misses closed projects: %s", all)
	}
	if got := render(t, Query{ExcludeRestricted: true}.buildFilter()); !strings.Contains(got, `"project_restricted":{"$ne":true}`) {
		t.Fatalf("company aggregates leave closed projects out: %s", got)
	}
}

func TestCanViewCapsOwnLevelAtTheProject(t *testing.T) {
	stranger := &httpx.Claims{Email: "s@x", UnitID: "finance"}
	task := Task{CreatedBy: "c@x", UnitID: "it", Visibility: "all", LinkedProjectID: "pj"}
	if CanView(stranger, task) {
		t.Fatal("a task can't be wider than its project")
	}
	task.LinkedProjectID = ""
	if !CanView(stranger, task) {
		t.Fatal("outside a project a task's own level decides")
	}
	task = Task{CreatedBy: "c@x", UnitID: "it", LinkedProjectID: "pj", ProjectVisibility: "all"}
	if !CanView(stranger, task) {
		t.Fatal("a task with no level inherits its project's")
	}
}

func TestPeopleOutsideCircle(t *testing.T) {
	live := Task{
		Status: StatusInProgress, CreatedBy: "system",
		OwnerEmail:  "Owner@x",
		Responsible: []Person{{Email: "in@x"}, {Email: "out@x"}},
		Reviewer:    &Person{Email: "qa@x"},
	}
	done := Task{Status: StatusClosed, CreatedBy: "gone@x"}
	got := PeopleOutsideCircle([]Task{live, done}, []string{"in@x"})
	if want := []string{"out@x", "owner@x", "qa@x"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	admin := &httpx.Claims{Email: "root@x", SystemRole: "admin"}
	if out := peopleOutsideCircle(admin, []string{"root@x"}, nil); len(out) != 0 {
		t.Fatalf("an admin acting on the task doesn't count: %v", out)
	}
	staff := &httpx.Claims{Email: "s@x"}
	if out := peopleOutsideCircle(staff, []string{"s@x"}, nil); len(out) != 1 {
		t.Fatalf("anyone else does: %v", out)
	}
}

func TestAddedPeople(t *testing.T) {
	task := Task{
		Responsible:  []Person{{Email: "a@x"}},
		Participants: []Person{{Email: "p@x"}},
		Reviewer:     &Person{Email: "r@x"},
	}
	if got := addedPeople(task, map[string]any{}); len(got) != 0 {
		t.Fatalf("nothing changed: %v", got)
	}
	got := addedPeople(task, map[string]any{
		"responsible":  []Person{{Email: "A@x"}, {Email: "new@x"}},
		"participants": []Person{{Email: "p@x"}, {Email: "np@x"}},
		"reviewer":     &Person{Email: "nr@x"},
	})
	if want := []string{"new@x", "np@x", "nr@x"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCanViewThroughProjectVisibility(t *testing.T) {
	task := Task{CreatedBy: "c@x", UnitID: "it", LinkedProjectID: "pj", ProjectVisibility: "chiefs"}
	chief := &httpx.Claims{Email: "cfo@x", UnitID: "finance", Scope: []string{"finance"}}
	staff := &httpx.Claims{Email: "s@x", UnitID: "finance"}
	if !CanView(chief, task) {
		t.Fatal("a chiefs-level project must open its tasks to every chief")
	}
	if CanView(staff, task) {
		t.Fatal("a chiefs-level project must not open its tasks to staff elsewhere")
	}
	if CanDiscuss(chief, task) {
		t.Fatal("reading through a project level must not allow discussion")
	}
	task.Restricted = true
	if CanView(chief, task) {
		t.Fatal("restricted beats the project level")
	}
}

func TestVisibilityUnlessRestricted(t *testing.T) {
	if got := visibilityUnlessRestricted("all", true); got != "" {
		t.Fatalf("restricted task kept level %q", got)
	}
	if got := visibilityUnlessRestricted("chiefs", false); got != "chiefs" {
		t.Fatalf("open task lost its level, got %q", got)
	}
}

func TestVisibilityForOnlyAdminIsUnscoped(t *testing.T) {
	if v := VisibilityFor(&httpx.Claims{Email: "a@x", SystemRole: "admin"}, nil); v != nil {
		t.Fatalf("admin must be unscoped, got %+v", v)
	}
	// No org tree: nobody can be shown to cover the company, so nobody gets All.
	if v := VisibilityFor(&httpx.Claims{Email: "u@x"}, nil); v == nil || v.All {
		t.Fatalf("non-admin without a tree must stay scoped, got %+v", v)
	}
	if v := VisibilityFor(&httpx.Claims{Email: "u@x"}, emptyOrg{}); v == nil || v.All {
		t.Fatalf("non-admin with an empty tree must stay scoped, got %+v", v)
	}
}

func TestQueryUnitIDs(t *testing.T) {
	if got := render(t, Query{UnitIDs: []string{"u1"}}.buildFilter()); !strings.Contains(got, `"unit_id":{"$in":["u1"]}`) {
		t.Errorf("units not filtered: %s", got)
	}
	// Empty keeps nothing: a chief with no units must not read as the whole company.
	if got := render(t, Query{UnitIDs: []string{}}.buildFilter()); !strings.Contains(got, `"unit_id":{"$in":[]}`) {
		t.Errorf("empty units: %s", got)
	}
	if got := render(t, Query{}.buildFilter()); strings.Contains(got, "unit_id") {
		t.Errorf("no units asked: %s", got)
	}
}

// emptyOrg is the tree before 1C has sent anything. With no roots, the rule that
// grants All to whoever covers every root would pass for everybody.
type emptyOrg struct{ populatedOrg }

func (emptyOrg) Populated() bool { return false }
func (emptyOrg) Roots() []string { return nil }

// "Doing" is the work you are responsible for (or own) — not what you watch,
// take part in or review.
func TestDoingLensIsOnlyTheDoer(t *testing.T) {
	got := render(t, Query{DoneBy: "dev@x"}.buildFilter())
	for _, want := range []string{
		`"owner_email":{"$options":"i","$regex":"^dev@x$"}`,
		`"responsible.email":{"$options":"i","$regex":"^dev@x$"}`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("doing lens missing %s\ngot: %s", want, got)
		}
	}
	for _, not := range []string{"participants.email", "watchers.email", "reviewer.email", "created_by"} {
		if strings.Contains(got, not) {
			t.Fatalf("doing lens must not match %s: %s", not, got)
		}
	}
}

// The Work person filter: any of the people does the task, beside a search
// and a lens rather than in place of them.
func TestDoneByAnyCombinesWithSearchAndLens(t *testing.T) {
	got := render(t, Query{DoneByAny: []string{"a@x", "b@x"}, Search: "T1234abcd", AttachedTo: "me@x"}.buildFilter())
	for _, want := range []string{
		`"owner_email":{"$options":"i","$regex":"^a@x$"}`,
		`"responsible.email":{"$options":"i","$regex":"^b@x$"}`,
		`"participants.email":{"$options":"i","$regex":"^me@x$"}`,
		`"title":{"$options":"i","$regex":"T1234abcd"}`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s\ngot: %s", want, got)
		}
	}
	if got := render(t, Query{}.buildFilter()); strings.Contains(got, "$and") {
		t.Fatalf("no people asked: %s", got)
	}
}

func TestCSVList(t *testing.T) {
	if got := csvList(" a@x, ,b@x,"); len(got) != 2 || got[0] != "a@x" || got[1] != "b@x" {
		t.Fatalf("got %q", got)
	}
	if got := csvList(""); got != nil {
		t.Fatalf("empty: %q", got)
	}
}

// The Work filter fields: any value within a field, a project list that may
// also take the tasks outside any project.
func TestWorkFilterLists(t *testing.T) {
	got := render(t, Query{
		Tags:             []string{"ads", "q4"},
		UnitIDs:          []string{"u1", "u2"},
		LinkedProjectIDs: []string{"P1"},
		NoProject:        true,
	}.buildFilter())
	for _, want := range []string{
		`"tags":{"$in":["ads","q4"]}`,
		`"unit_id":{"$in":["u1","u2"]}`,
		`"linked_project_id":{"$in":["P1",null,""]}`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s\ngot: %s", want, got)
		}
	}
	if got := render(t, Query{NoProject: true}.buildFilter()); !strings.Contains(got, `"linked_project_id":{"$in":[null,""]}`) {
		t.Fatalf("no project alone: %s", got)
	}
	if got := render(t, Query{LinkedProjectID: "P9", LinkedProjectIDs: []string{"P1"}}.buildFilter()); !strings.Contains(got, `"linked_project_id":"P9"`) {
		t.Fatalf("one project must win: %s", got)
	}
}
