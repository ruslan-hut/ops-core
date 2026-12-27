package orgstructure

import (
	"reflect"
	"testing"
	"time"
)

// Builders mirror what the ingest layer produces from ШтатноеРасписание: a row
// with no parent is a department, a row with one is a position inside it, and
// exactly one position per department carries `Руководитель: true`.
func dept(id, name string) Unit {
	return Unit{ID: id, Name: name, Kind: KindDepartment, Active: true}
}

func sub(id, name, parent string) Unit {
	return Unit{ID: id, ParentID: parent, Name: name, Kind: KindPosition, Active: true}
}

// chiefPos is the post whose holder runs the department.
func chiefPos(id, name, parent string) Unit {
	u := sub(id, name, parent)
	u.IsChiefPosition = true
	return u
}

func assign(employee, position string, actual, partTime bool) Assignment {
	return Assignment{
		ID:          AssignmentID(employee, position),
		EmployeeRef: employee,
		PositionRef: position,
		Actual:      actual,
		PartTime:    partTime,
	}
}

func hasProblem(t *testing.T, tree *Tree, kind ProblemKind, ref string) bool {
	t.Helper()
	for _, p := range tree.Problems() {
		if p.Kind == kind && p.Ref == ref {
			return true
		}
	}
	return false
}

func contains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

// company mirrors the real 1C shape: departments are **flat siblings** (there
// is no single root), each holding positions, one of which is the chief post.
//
//	it              (department)
//	├── it-chief    chief post — held by cto
//	└── dev-pos                — held by emp-dev
//	sales           (department)
//	├── sales-chief chief post — VACANT
//	└── sales-pos              — held by emp-sales
func company() Input {
	return Input{
		Units: []Unit{
			dept("it", "IT-відділ"),
			chiefPos("it-chief", "Керівник IT-відділу", "it"),
			sub("dev-pos", "Розробник", "it"),
			dept("sales", "Продажі"),
			chiefPos("sales-chief", "Керівник продажів", "sales"),
			sub("sales-pos", "Менеджер з продажу", "sales"),
		},
		Assignments: []Assignment{
			assign("cto", "it-chief", true, false),
			assign("emp-dev", "dev-pos", true, false),
			assign("emp-sales", "sales-pos", true, false),
		},
		EmployeeRefs: []string{"cto", "emp-dev", "emp-sales"},
	}
}

func TestBuildClosure(t *testing.T) {
	tree := Build(company())

	tests := []struct {
		name string
		unit string
		want []string
	}{
		{"a department covers its own positions", "it", []string{"dev-pos", "it", "it-chief"}},
		{"and nothing from a sibling department", "sales", []string{"sales", "sales-chief", "sales-pos"}},
		{"a position is just itself", "dev-pos", []string{"dev-pos"}},
		{"unknown unit yields nothing", "nope", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tree.Closure(tc.unit); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Closure(%q) = %v, want %v", tc.unit, got, tc.want)
			}
		})
	}

	t.Run("multiple units are unioned without duplicates", func(t *testing.T) {
		got := tree.Closure("it", "it-chief")
		want := []string{"dev-pos", "it", "it-chief"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Closure(it, it-chief) = %v, want %v", got, want)
		}
	})

	// The consequence that matters upstream: with a flat structure no unit's
	// subtree is the whole company, so company-wide visibility cannot be
	// derived from the tree — it has to be granted explicitly.
	t.Run("departments are siblings, so no unit covers the company", func(t *testing.T) {
		roots := tree.Roots()
		if len(roots) != 2 {
			t.Fatalf("Roots() = %v, want the two departments", roots)
		}
		for _, r := range roots {
			if len(tree.Closure(r)) == tree.Size() {
				t.Fatalf("%q covers the whole tree — the fixture is no longer flat", r)
			}
		}
	})
}

// The head of a department is whoever holds its chief position. 1C marks the
// post, not the person, so this is a two-hop resolution and the most likely
// thing to get wrong.
func TestHeadsComeFromChiefPositionHolders(t *testing.T) {
	tree := Build(company())

	if got := tree.HeadOf("it"); got != "cto" {
		t.Fatalf("HeadOf(it) = %q, want the holder of the chief post", got)
	}
	if got := tree.HeadOf("dev-pos"); got != "cto" {
		t.Fatalf("HeadOf(dev-pos) = %q — a position inherits its department's head", got)
	}
	if got := tree.ScopeOf("cto"); !reflect.DeepEqual(got, []string{"dev-pos", "it", "it-chief"}) {
		t.Fatalf("ScopeOf(cto) = %v, want the department and its positions", got)
	}
	// Holding an ordinary post grants nothing.
	if got := tree.ScopeOf("emp-dev"); len(got) != 0 {
		t.Fatalf("ScopeOf(emp-dev) = %v, want empty so IsChief is a len()>0 check", got)
	}
	// A chief of one department has no reach into a sibling.
	for _, unit := range []string{"sales", "sales-pos"} {
		if contains(tree.ScopeOf("cto"), unit) {
			t.Fatalf("cto's scope leaked into %q", unit)
		}
	}
}

func TestVacantChiefPositionIsReported(t *testing.T) {
	tree := Build(company())

	if !hasProblem(t, tree, ProblemVacantChiefPosition, "sales-chief") {
		t.Fatal("a chief post with no holder must be reported — the department is headless")
	}
	if got := tree.HeadOf("sales"); got != "" {
		t.Fatalf("HeadOf(sales) = %q, want empty while the post is vacant", got)
	}
	if !hasProblem(t, tree, ProblemHeadlessUnit, "sales") {
		t.Fatal("a department with members and no head must be reported")
	}
}

func TestMultipleChiefPositionsReportedAndResolvedDeterministically(t *testing.T) {
	in := company()
	in.Units = append(in.Units, chiefPos("it-chief-2", "Другий керівник", "it"))
	in.Assignments = append(in.Assignments, assign("usurper", "it-chief-2", true, false))
	in.EmployeeRefs = append(in.EmployeeRefs, "usurper")

	tree := Build(in)
	if !hasProblem(t, tree, ProblemMultipleChiefPositions, "it-chief-2") {
		t.Fatal("a second chief post in the same department must be reported")
	}
	// Lowest id wins, so authority can't depend on map iteration order.
	if got := tree.HeadOf("it"); got != "cto" {
		t.Fatalf("HeadOf(it) = %q, want the lowest-id chief post's holder", got)
	}
}

// Nested departments aren't in the current 1C export, but the walk-up must work
// if they appear: a sub-unit with no chief post reports to the nearest head above.
func TestChiefAuthorityReachesDownASubUnit(t *testing.T) {
	in := Input{
		Units: []Unit{
			dept("it", "IT"),
			chiefPos("it-chief", "Керівник IT", "it"),
			sub("it-sub", "Розробка", "it"),
			sub("dev-pos", "Розробник", "it-sub"),
		},
		Assignments: []Assignment{
			assign("cto", "it-chief", true, false),
			assign("emp-dev", "dev-pos", true, false),
		},
		EmployeeRefs: []string{"cto", "emp-dev"},
	}
	tree := Build(in)
	if got := tree.HeadOf("dev-pos"); got != "cto" {
		t.Fatalf("HeadOf(dev-pos) = %q, want the head two levels up", got)
	}
	if !contains(tree.ScopeOf("cto"), "dev-pos") {
		t.Fatal("a chief's scope must reach the whole subtree beneath their department")
	}
}

// An ordinary secondary post (1C's Совместитель) is a display concern only. If
// it ever starts feeding unitOf or members, someone gains read access to a
// second department by virtue of a part-time role — so this pins the split.
func TestSecondaryPostsAreListedButDoNotWidenScope(t *testing.T) {
	in := company()
	// emp-dev picks up a part-time post in the sales department.
	in.Assignments = append(in.Assignments, assign("emp-dev", "sales-pos", true, true))

	tree := Build(in)

	posts := tree.PostsOf("emp-dev")
	if len(posts) != 2 {
		t.Fatalf("PostsOf(emp-dev) = %d posts, want both the primary and the secondary", len(posts))
	}
	if posts[0].Secondary {
		t.Fatal("the full-time post must sort first and must not be flagged secondary")
	}
	if !posts[1].Secondary {
		t.Fatal("the Совместитель post must be flagged secondary")
	}

	// The load-bearing half: nothing about scope changed.
	if got := tree.UnitOf("emp-dev"); got != "it" {
		t.Fatalf("UnitOf(emp-dev) = %q, want the primary post's department", got)
	}
	if contains(tree.MembersOf("sales"), "emp-dev") {
		t.Fatal("a secondary post must not make someone a member of that department")
	}
	if got := tree.ScopeOf("emp-dev"); len(got) != 0 {
		t.Fatalf("ScopeOf(emp-dev) = %v, want empty — an ordinary post grants no scope", got)
	}
}

// A chief post held as Совместитель makes its holder the department's head:
// 1C marks the post, and staffing it is an explicit grant of authority. Seen in
// production as a CMO who also runs the product department part-time and could
// only see marketing.
func TestChiefPostHeldPartTimeGrantsHeadship(t *testing.T) {
	in := company()
	in.Assignments = append(in.Assignments, assign("cto", "sales-chief", true, true))

	tree := Build(in)

	if got := tree.HeadOf("sales"); got != "cto" {
		t.Fatalf("HeadOf(sales) = %q, want the part-time holder of the chief post", got)
	}
	want := []string{"dev-pos", "it", "it-chief", "sales", "sales-chief", "sales-pos"}
	if got := tree.ScopeOf("cto"); !reflect.DeepEqual(got, want) {
		t.Fatalf("ScopeOf(cto) = %v, want both departments", got)
	}
	if got := tree.ChiefOf("emp-sales"); got != "cto" {
		t.Fatalf("ChiefOf(emp-sales) = %q, want the part-time head", got)
	}
	if hasProblem(t, tree, ProblemVacantChiefPosition, "sales-chief") {
		t.Fatal("a chief post staffed part-time is not vacant")
	}
	if got := tree.HoldersOf("sales-chief"); !reflect.DeepEqual(got, []string{"cto"}) {
		t.Fatalf("HoldersOf(sales-chief) = %v, want the part-time holder", got)
	}

	// Membership stays with the primary post.
	if got := tree.UnitOf("cto"); got != "it" {
		t.Fatalf("UnitOf(cto) = %q, want the primary post's department", got)
	}
	if contains(tree.MembersOf("sales"), "cto") {
		t.Fatal("heading a department part-time must not make someone a member of it")
	}
}

// A double-staffed chief post resolves to the full-time holder, however the
// refs sort, so a Совместитель row can't displace the department's own head.
func TestFullTimeHolderBeatsPartTimeOnChiefPost(t *testing.T) {
	in := company()
	in.Assignments = append(in.Assignments, assign("aaa", "it-chief", true, true))
	in.EmployeeRefs = append(in.EmployeeRefs, "aaa")

	tree := Build(in)
	if got := tree.HeadOf("it"); got != "cto" {
		t.Fatalf("HeadOf(it) = %q, want the full-time holder", got)
	}
	if got := tree.HoldersOf("it-chief"); !reflect.DeepEqual(got, []string{"aaa", "cto"}) {
		t.Fatalf("HoldersOf(it-chief) = %v, want both holders", got)
	}
}

// A single-post employee returns their one post, so callers don't have to treat
// "one" and "several" as different shapes.
func TestPostsOfSinglePost(t *testing.T) {
	tree := Build(company())
	if got := tree.PostsOf("emp-dev"); len(got) != 1 {
		t.Fatalf("PostsOf(emp-dev) = %d, want 1", len(got))
	}
	if got := tree.PostsOf("nobody"); got != nil {
		t.Fatalf("PostsOf(unknown) = %v, want nil", got)
	}
}

// ChiefOf must not answer "yourself" for someone who heads their own
// department, or a leave request would route back to the requester.
func TestChiefOfSkipsSelfAndWalksUp(t *testing.T) {
	in := Input{
		Units: []Unit{
			dept("div", "Division"),
			chiefPos("div-chief", "Head of division", "div"),
			// IT nests under the division, so there is somewhere to walk up to.
			sub("it", "IT", "div"),
			chiefPos("it-chief", "Head of IT", "it"),
			sub("it-pos", "Dev", "it"),
		},
		Assignments: []Assignment{
			assign("boss", "div-chief", true, false),
			assign("cto", "it-chief", true, false),
			assign("emp", "it-pos", true, false),
		},
		EmployeeRefs: []string{"boss", "cto", "emp"},
	}

	tree := Build(in)
	if got := tree.ChiefOf("emp"); got != "cto" {
		t.Fatalf("ChiefOf(emp) = %q, want their department head", got)
	}
	// cto heads IT, so their own chief is the head above, not themselves.
	if got := tree.ChiefOf("cto"); got != "boss" {
		t.Fatalf("ChiefOf(cto) = %q, want the head above — never self", got)
	}
	// boss heads the top unit; nobody is above them.
	if got := tree.ChiefOf("boss"); got != "" {
		t.Fatalf("ChiefOf(boss) = %q, want empty at the top of the chain", got)
	}
	if got := tree.ChiefOf("stranger"); got != "" {
		t.Fatalf("ChiefOf(unknown) = %q, want empty", got)
	}
}

func TestUnitOf(t *testing.T) {
	t.Run("employee lands in the department containing their position", func(t *testing.T) {
		tree := Build(company())
		if got := tree.UnitOf("emp-dev"); got != "it" {
			t.Fatalf("UnitOf(emp-dev) = %q, want %q", got, "it")
		}
		// A chief sits in their department too, not in their own post.
		if got := tree.UnitOf("cto"); got != "it" {
			t.Fatalf("UnitOf(cto) = %q, want %q", got, "it")
		}
	})

	t.Run("full-time wins over Совместитель", func(t *testing.T) {
		in := company()
		in.Assignments = []Assignment{
			assign("emp-dev", "sales-pos", true, true), // part-time in sales
			assign("emp-dev", "dev-pos", true, false),  // full-time in IT
		}
		if got := Build(in).UnitOf("emp-dev"); got != "it" {
			t.Fatalf("UnitOf = %q, want the full-time position's department", got)
		}
	})

	t.Run("most recent period wins between equal rows", func(t *testing.T) {
		older := assign("emp-dev", "sales-pos", true, false)
		older.Period = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		newer := assign("emp-dev", "dev-pos", true, false)
		newer.Period = time.Date(2026, 7, 13, 0, 0, 0, 0, time.UTC)

		in := company()
		in.Assignments = []Assignment{older, newer}
		if got := Build(in).UnitOf("emp-dev"); got != "it" {
			t.Fatalf("UnitOf = %q, want the newer assignment's department", got)
		}
	})

	t.Run("non-actual rows are ignored", func(t *testing.T) {
		in := company()
		in.Assignments = []Assignment{assign("emp-dev", "dev-pos", false, false)}
		tree := Build(in)
		if got := tree.UnitOf("emp-dev"); got != "" {
			t.Fatalf("UnitOf = %q, want empty — Актуальность:false is not a current post", got)
		}
		if !hasProblem(t, tree, ProblemUnassignedEmployee, "emp-dev") {
			t.Fatal("an employee with no actual assignment must be reported")
		}
	})

	t.Run("employee assigned straight to a department belongs to it", func(t *testing.T) {
		in := Input{
			Units:        []Unit{dept("it", "IT")},
			Assignments:  []Assignment{assign("emp", "it", true, false)},
			EmployeeRefs: []string{"emp"},
		}
		if got := Build(in).UnitOf("emp"); got != "it" {
			t.Fatalf("UnitOf = %q, want %q — a parentless node is its own container", got, "it")
		}
	})
}

func TestBuildIsOrderIndependent(t *testing.T) {
	forward := company()
	reversed := Input{
		Units:        append([]Unit(nil), forward.Units...),
		Assignments:  append([]Assignment(nil), forward.Assignments...),
		EmployeeRefs: append([]string(nil), forward.EmployeeRefs...),
	}
	for i, j := 0, len(reversed.Units)-1; i < j; i, j = i+1, j-1 {
		reversed.Units[i], reversed.Units[j] = reversed.Units[j], reversed.Units[i]
	}

	a, b := Build(forward), Build(reversed)
	for _, unit := range []string{"it", "sales", "dev-pos"} {
		if !reflect.DeepEqual(a.Closure(unit), b.Closure(unit)) {
			t.Fatalf("closure for %q depends on input order", unit)
		}
	}
	if a.UnitOf("emp-dev") != b.UnitOf("emp-dev") {
		t.Fatal("UnitOf depends on input order — ingest arrives in arbitrary order")
	}
	if !reflect.DeepEqual(a.ScopeOf("cto"), b.ScopeOf("cto")) {
		t.Fatal("ScopeOf depends on input order")
	}
	if a.HeadOf("it") != b.HeadOf("it") {
		t.Fatal("HeadOf depends on input order")
	}
}

func TestDanglingParentBecomesRoot(t *testing.T) {
	in := Input{
		Units:        []Unit{sub("orphan-pos", "Посада", "not-sent-yet")},
		Assignments:  []Assignment{assign("emp", "orphan-pos", true, false)},
		EmployeeRefs: []string{"emp"},
	}
	tree := Build(in)

	if !hasProblem(t, tree, ProblemDanglingParent, "orphan-pos") {
		t.Fatal("a unit whose parent hasn't arrived must be reported, not dropped")
	}
	if got := tree.Closure("orphan-pos"); !reflect.DeepEqual(got, []string{"orphan-pos"}) {
		t.Fatalf("orphan closure = %v, want it treated as a root", got)
	}
	// It becomes its own container, so the employee still resolves — with no
	// wider scope, which is the fail-closed behaviour we want.
	if got := tree.UnitOf("emp"); got != "orphan-pos" {
		t.Fatalf("UnitOf = %q, want %q", got, "orphan-pos")
	}
}

func TestCycleIsReportedNotFatal(t *testing.T) {
	in := Input{
		Units: []Unit{
			{ID: "a", ParentID: "b", Name: "A", Active: true},
			{ID: "b", ParentID: "a", Name: "B", Active: true},
			dept("healthy", "Healthy"),
			chiefPos("healthy-chief", "Boss post", "healthy"),
		},
		Assignments:  []Assignment{assign("boss", "healthy-chief", true, false)},
		EmployeeRefs: []string{"boss"},
	}
	tree := Build(in)

	for _, id := range []string{"a", "b"} {
		if !hasProblem(t, tree, ProblemCycle, id) {
			t.Fatalf("every node in a cycle must be reported; %q wasn't", id)
		}
	}
	// The critical property: one bad row must not break the rest of the tree.
	want := []string{"healthy", "healthy-chief"}
	if got := tree.ScopeOf("boss"); !reflect.DeepEqual(got, want) {
		t.Fatalf("permission checks broken by a cycle elsewhere: %v", got)
	}
}

func TestSelfParentIsReported(t *testing.T) {
	tree := Build(Input{Units: []Unit{{ID: "a", ParentID: "a", Name: "A", Active: true}}})
	if !hasProblem(t, tree, ProblemSelfParent, "a") {
		t.Fatal("a self-parenting unit must be reported")
	}
	if got := tree.Closure("a"); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("self-parent closure = %v, want it treated as a root", got)
	}
}

func TestDepthIsCapped(t *testing.T) {
	units := []Unit{dept("u0", "u0")}
	for i := 1; i < MaxDepth+8; i++ {
		units = append(units, sub(idAt(i), idAt(i), idAt(i-1)))
	}
	tree := Build(Input{Units: units})

	for _, p := range tree.Problems() {
		if p.Kind == ProblemDepthExceeded {
			return
		}
	}
	t.Fatalf("a chain of %d units must trip the MaxDepth guard", len(units))
}

func TestUnknownReferencesAreReported(t *testing.T) {
	in := Input{
		Units:        []Unit{dept("it", "IT")},
		Assignments:  []Assignment{assign("ghost", "missing-pos", true, false)},
		EmployeeRefs: []string{"known"},
	}
	tree := Build(in)

	if !hasProblem(t, tree, ProblemUnknownPosition, "missing-pos") {
		t.Fatal("an assignment pointing at an absent unit must be reported")
	}
	if !hasProblem(t, tree, ProblemUnassignedEmployee, "known") {
		t.Fatal("a known employee with no assignment must be reported")
	}
}

func TestUnassignedSkipsPeopleWhoLeft(t *testing.T) {
	tests := []struct {
		name     string
		inactive []string
		want     bool
	}{
		{"active employee with no post is reported", nil, true},
		{"employee who left is not reported", []string{"gone"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tree := Build(Input{
				Units:        []Unit{dept("it", "IT"), sub("pos", "Посада", "it")},
				Assignments:  []Assignment{assign("gone", "pos", false, false)},
				EmployeeRefs: []string{"gone"},
				InactiveRefs: tt.inactive,
			})
			if got := hasProblem(t, tree, ProblemUnassignedEmployee, "gone"); got != tt.want {
				t.Fatalf("unassigned_employee reported = %v, want %v", got, tt.want)
			}
			if hasProblem(t, tree, ProblemUnknownEmployee, "gone") {
				t.Fatal("a retired assignment of a known person must not read as an unknown employee")
			}
		})
	}
}

func TestRetiredUnitsAreNotReported(t *testing.T) {
	retired := func(u Unit) Unit { u.Active = false; return u }
	tests := []struct {
		name string
		in   Input
		kind ProblemKind
		ref  string
	}{
		{
			name: "vacant retired chief post",
			in:   Input{Units: []Unit{dept("it", "IT"), retired(chiefPos("old", "Test", "it"))}},
			kind: ProblemVacantChiefPosition, ref: "old",
		},
		{
			name: "retired unit with a missing parent",
			in:   Input{Units: []Unit{retired(sub("old", "Test", "nowhere"))}},
			kind: ProblemDanglingParent, ref: "old",
		},
		{
			name: "retired unit that is its own parent",
			in:   Input{Units: []Unit{retired(sub("old", "Test", "old"))}},
			kind: ProblemSelfParent, ref: "old",
		},
		{
			name: "second chief post retired",
			in: Input{
				Units:       []Unit{dept("it", "IT"), chiefPos("a", "Chief", "it"), retired(chiefPos("b", "Test", "it"))},
				Assignments: []Assignment{assign("boss", "a", true, false)},
			},
			kind: ProblemMultipleChiefPositions, ref: "b",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if hasProblem(t, Build(tt.in), tt.kind, tt.ref) {
				t.Fatalf("%s must not be reported for a unit 1C deleted", tt.kind)
			}
		})
	}
}

// A retired chief post with the lower id must not take headship from the
// live one, or the department would read as vacant.
func TestRetiredChiefPostDoesNotOutrankLiveOne(t *testing.T) {
	old := chiefPos("a-old", "Old chief", "it")
	old.Active = false
	tree := Build(Input{
		Units:       []Unit{dept("it", "IT"), old, chiefPos("b-new", "Chief", "it")},
		Assignments: []Assignment{assign("boss", "b-new", true, false)},
	})
	if got := tree.HeadOf("it"); got != "boss" {
		t.Fatalf("head of it = %q, want boss", got)
	}
	if hasProblem(t, tree, ProblemVacantChiefPosition, "b-new") || hasProblem(t, tree, ProblemVacantChiefPosition, "a-old") {
		t.Fatal("no chief post is vacant here")
	}
}

// Distinct from a *vacant* chief post: here 1C never marked one at all. The
// fixes differ — mark a post vs. staff the one that exists — so the two are
// reported separately.
func TestDepartmentWithNoChiefPostIsHeadless(t *testing.T) {
	in := Input{
		Units:        []Unit{dept("it", "IT"), sub("pos", "Посада", "it")},
		Assignments:  []Assignment{assign("emp", "pos", true, false)},
		EmployeeRefs: []string{"emp"},
	}
	tree := Build(in)
	if !hasProblem(t, tree, ProblemHeadlessUnit, "it") {
		t.Fatal("a department with members but no chief post must be reported — nobody can approve their leave")
	}
	if hasProblem(t, tree, ProblemVacantChiefPosition, "pos") {
		t.Fatal("an ordinary position must not be reported as a vacant chief post")
	}
}

func idAt(i int) string { return "u" + itoa(i) }

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

// teamLeadPos is a team lead's post (`Тимлид`) inside a підрозділ.
func teamLeadPos(id, name, parent string) Unit {
	u := sub(id, name, parent)
	u.IsTeamLeadPosition = true
	return u
}

// marketing mirrors production: a department whose підрозділи 1C sends as
// rows with children (no kind of their own), one nested a level deeper.
//
//	mkt                      department, chief post mkt-chief (cmo)
//	├── mkt-chief
//	├── mkt-acc              post straight in the department (acc)
//	├── smm                  підрозділ
//	│   ├── smm-lead         team lead post (lead; also part-time pt)
//	│   ├── smm-mgr          (mgr)
//	│   └── video            підрозділ inside smm
//	│       └── video-ed     (ed)
//	└── pr                   підрозділ
//	    ├── pr-lead          team lead post (prl), retired twin pr-lead-old
//	    └── pr-mgr           (prm)
func marketing() Input {
	retired := teamLeadPos("pr-lead-old", "Old lead", "pr")
	retired.Active = false
	return Input{
		Units: []Unit{
			dept("mkt", "Marketing"),
			chiefPos("mkt-chief", "CMO", "mkt"),
			sub("mkt-acc", "Accountant", "mkt"),
			sub("smm", "SMM", "mkt"),
			teamLeadPos("smm-lead", "SMM lead", "smm"),
			sub("smm-mgr", "SMM manager", "smm"),
			sub("video", "Video", "smm"),
			sub("video-ed", "Editor", "video"),
			sub("pr", "PR", "mkt"),
			teamLeadPos("pr-lead", "PR lead", "pr"),
			retired,
			sub("pr-mgr", "PR manager", "pr"),
			dept("sales", "Sales"),
			sub("sales-mgr", "Sales manager", "sales"),
		},
		Assignments: []Assignment{
			assign("cmo", "mkt-chief", true, false),
			assign("acc", "mkt-acc", true, false),
			assign("lead", "smm-lead", true, false),
			assign("pt", "sales-mgr", true, false),
			assign("pt", "smm-lead", true, true),
			assign("mgr", "smm-mgr", true, false),
			assign("ed", "video-ed", true, false),
			assign("prl", "pr-lead", true, false),
			assign("old", "pr-lead-old", true, false),
			assign("prm", "pr-mgr", true, false),
		},
	}
}

func TestDepartmentIsTheTopLevelGroup(t *testing.T) {
	tree := Build(marketing())

	for _, ref := range []string{"cmo", "acc", "lead", "mgr", "ed", "prl", "prm"} {
		if got := tree.DepartmentOfPerson(ref); got != "mkt" {
			t.Errorf("%s: department = %q, want mkt whatever підрозділ they sit in", ref, got)
		}
	}
	if got := tree.UnitOf("ed"); got != "video" {
		t.Fatalf("placement stays the unit the post sits in, got %q", got)
	}
	units := tree.DepartmentUnitsOf("ed")
	for _, want := range []string{"mkt", "smm", "video", "pr", "pr-mgr"} {
		if !contains(units, want) {
			t.Errorf("department units miss %s: %v", want, units)
		}
	}
	if contains(units, "sales") {
		t.Fatal("another department leaked into the department")
	}
	if tree.DepartmentUnitsOf("nobody") != nil || tree.DepartmentOf("ghost") != "" {
		t.Fatal("someone outside the tree has no department")
	}
}

func TestTeamLeadsTheirSubdivision(t *testing.T) {
	tree := Build(marketing())

	scope := tree.LeadScopeOf("lead")
	for _, want := range []string{"smm", "smm-mgr", "video", "video-ed"} {
		if !contains(scope, want) {
			t.Errorf("team lead scope misses %s: %v", want, scope)
		}
	}
	for _, not := range []string{"mkt", "pr", "pr-mgr"} {
		if contains(scope, not) {
			t.Errorf("team lead scope reaches %s outside their підрозділ", not)
		}
	}
	if !reflect.DeepEqual(tree.LedBy("pt"), []string{"smm"}) {
		t.Fatalf("a part-time holder of the post leads too, got %v", tree.LedBy("pt"))
	}
	if len(tree.LedBy("old")) != 0 {
		t.Fatal("a retired team lead post leads nothing")
	}
	if len(tree.ScopeOf("lead")) != 0 || len(tree.HeadedBy("lead")) != 0 {
		t.Fatal("a team lead is not a head")
	}
	if tree.ChiefOf("mgr") != "cmo" {
		t.Fatalf("the chief stays the department's head, got %q", tree.ChiefOf("mgr"))
	}
}

func TestIsGroup(t *testing.T) {
	tree := Build(marketing())
	for id, want := range map[string]bool{
		"mkt": true, "smm": true, "video": true, "pr": true,
		"smm-lead": false, "mkt-acc": false, "ghost": false,
	} {
		if got := tree.IsGroup(id); got != want {
			t.Errorf("IsGroup(%s) = %v, want %v", id, got, want)
		}
	}
}

func TestTeamLeadOf(t *testing.T) {
	tree := Build(marketing())
	for _, tc := range []struct {
		name, ref, want string
	}{
		{"post in the led підрозділ", "mgr", "lead"},
		{"nested підрозділ walks up to the lead above", "ed", "lead"},
		{"full-time holder over a Совместитель one", "mgr", "lead"},
		{"another підрозділ has its own lead", "prm", "prl"},
		{"department with no lead over the post", "acc", ""},
		{"chief of a department without one", "cmo", ""},
		{"the lead themselves", "lead", ""},
		{"a Совместитель lead is placed by their primary post", "pt", ""},
		{"no lead in another department", "nobody", ""},
		{"empty ref", "", ""},
	} {
		if got := tree.TeamLeadOf(tc.ref); got != tc.want {
			t.Errorf("%s: TeamLeadOf(%q) = %q, want %q", tc.name, tc.ref, got, tc.want)
		}
	}

	// A department with a team lead post beside its chief post: the lead runs
	// the people's work, not the chief's.
	in := Input{
		Units: []Unit{dept("ops", "Ops"), chiefPos("ops-chief", "COO", "ops"), teamLeadPos("ops-lead", "Ops lead", "ops"), sub("ops-mgr", "Manager", "ops")},
		Assignments: []Assignment{
			assign("coo", "ops-chief", true, false), assign("olead", "ops-lead", true, false), assign("omgr", "ops-mgr", true, false),
		},
	}
	flat := Build(in)
	if got := flat.TeamLeadOf("coo"); got != "" {
		t.Errorf("a unit's head has no team lead over them, got %q", got)
	}
	if got := flat.TeamLeadOf("omgr"); got != "olead" {
		t.Errorf("a post beside the chief's: the unit's team lead, got %q", got)
	}
}
