package orgstructure

import (
	"slices"
	"sort"
)

// Input is everything Build needs. Kept as a struct so the builder stays a
// pure function of its arguments — no Mongo, no clock — which is what lets
// tree_test.go run without a database.
//
// EmployeeRefs is the set of onec_ref values OpsCore actually has user rows
// for. It is used *only* for problem reporting (unknown / unassigned
// employees); pass nil to skip those checks.
//
// InactiveRefs is the subset of EmployeeRefs who have left. 1C retires their
// positions on purpose, so they are never reported as unassigned; they still
// count as known, so an old assignment of theirs isn't an unknown employee.
type Input struct {
	Units        []Unit
	Assignments  []Assignment
	EmployeeRefs []string
	InactiveRefs []string
}

// Tree is an immutable snapshot of the org structure. Build produces it;
// nothing mutates it afterwards, which is what makes it safe to publish
// through an atomic.Pointer and share across requests without a lock.
//
// Inactive (soft-deleted) units stay in the tree so historical references
// still resolve to a name, and so deactivating a mid-tree node doesn't
// orphan its children. Scope may therefore include an inactive unit —
// harmless, because no active employee resolves into one.
type Tree struct {
	units      map[string]Unit
	parent     map[string]string   // normalised: self-parents, cycles and dangling refs become roots
	children   map[string][]string // sorted
	closure    map[string][]string // unitID → subtree incl. self, sorted
	unitOf     map[string]string   // employeeRef → the unit that contains their position
	positionOf map[string]string   // employeeRef → their primary position unit
	postsOf    map[string][]Post   // employeeRef → every actual post, primary first
	holders    map[string][]holder // positionID → everyone actually in it, primary post or not
	ownHead    map[string]string   // unitID → the employee holding its chief position
	members    map[string][]string // unitID → employeeRefs, sorted
	headed     map[string][]string // employeeRef → units they head directly, sorted
	headOf     map[string]string   // unitID → nearest head walking up, incl. self
	deptOf     map[string]string   // unitID → its department: the top-level unit above it, incl. self
	led        map[string][]string // employeeRef → units they lead as a team lead, sorted
	leads      map[string][]holder // unitID → whoever holds a team lead post in it
	problems   []Problem
}

// Build derives the tree. It never fails: malformed input is recorded in
// Problems and the offending nodes are degraded (treated as roots, or left
// without a department) rather than aborting the build. One bad 1C row must
// not take down every permission check in the system.
func Build(in Input) *Tree {
	t := &Tree{
		units:      make(map[string]Unit, len(in.Units)),
		parent:     make(map[string]string, len(in.Units)),
		children:   make(map[string][]string),
		closure:    make(map[string][]string, len(in.Units)),
		unitOf:     make(map[string]string),
		positionOf: make(map[string]string),
		postsOf:    make(map[string][]Post),
		holders:    make(map[string][]holder),
		ownHead:    make(map[string]string),
		members:    make(map[string][]string),
		headed:     make(map[string][]string),
		headOf:     make(map[string]string, len(in.Units)),
		deptOf:     make(map[string]string, len(in.Units)),
		led:        make(map[string][]string),
		leads:      make(map[string][]holder),
		problems:   make([]Problem, 0),
	}

	for _, u := range in.Units {
		if u.ID == "" {
			continue
		}
		t.units[u.ID] = u
	}

	t.normaliseParents()
	t.breakCycles()
	t.capDepth()
	t.buildChildren()
	t.buildClosure()
	t.buildDepartments()
	// Assignments before heads: a department's head is whoever holds its
	// chief position, so we can't know who that is until positions are
	// staffed.
	t.assignEmployees(in.Assignments, in.EmployeeRefs, in.InactiveRefs)
	t.buildHeads()
	t.buildLeads()
	t.reportHeadless()

	return t
}

// normaliseParents rewrites every unresolvable parent pointer to "" (root)
// and records why.
func (t *Tree) normaliseParents() {
	for id, u := range t.units {
		p := u.ParentID
		switch {
		case p == "" || p == ZeroGUID:
			t.parent[id] = ""
		case p == id:
			t.problem(ProblemSelfParent, id, "unit is its own parent")
			t.parent[id] = ""
		default:
			if _, ok := t.units[p]; !ok {
				t.problemRelated(ProblemDanglingParent, id, p, "parent "+p+" not found")
				t.parent[id] = ""
				continue
			}
			t.parent[id] = p
		}
	}
}

// breakCycles cuts any loop in the parent graph, reporting every node that
// participates.
//
// Iterative DFS with a three-state marker: 0 unseen, 1 on the current
// walk, 2 settled. Meeting a node marked 1 means we've closed a loop.
// Termination doesn't need a depth bound: each step reaches a root, a
// settled node, or a loop, so a walk is bounded by the node count.
func (t *Tree) breakCycles() {
	const (
		unseen = 0
		onPath = 1
		done   = 2
	)
	state := make(map[string]int, len(t.units))

	ids := t.sortedIDs()
	for _, start := range ids {
		if state[start] != unseen {
			continue
		}
		var path []string
		cur := start
		for {
			if cur == "" {
				break
			}
			if state[cur] == done {
				break
			}
			if state[cur] == onPath {
				// Closed a loop: every node from cur onwards in path is
				// in it. Cut them all so each becomes a root.
				at := indexOf(path, cur)
				for _, id := range path[at:] {
					t.problem(ProblemCycle, id, "ancestor chain loops")
					t.parent[id] = ""
				}
				break
			}
			state[cur] = onPath
			path = append(path, cur)
			cur = t.parent[cur]
		}
		for _, id := range path {
			state[id] = done
		}
	}
}

// capDepth walks down from the roots and cuts anything deeper than
// MaxDepth, so a pathological push can't produce a tree whose ancestor
// walks are effectively unbounded.
//
// Measuring depth from the root is the point: an upward walk stops as soon
// as it meets an already-settled node, so counting steps there would say
// "1" for every node in a 10,000-deep chain. A cut node becomes a root and
// its own subtree is re-measured from zero.
func (t *Tree) capDepth() {
	kids := make(map[string][]string)
	for _, id := range t.sortedIDs() {
		if p := t.parent[id]; p != "" {
			kids[p] = append(kids[p], id)
		}
	}

	type step struct {
		id    string
		depth int
	}
	queue := make([]step, 0, len(t.units))
	for _, id := range t.sortedIDs() {
		if t.parent[id] == "" {
			queue = append(queue, step{id, 0})
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range kids[cur.id] {
			if cur.depth+1 > MaxDepth {
				t.problem(ProblemDepthExceeded, child, "ancestor chain deeper than MaxDepth — treated as a root")
				t.parent[child] = ""
				queue = append(queue, step{child, 0})
				continue
			}
			queue = append(queue, step{child, cur.depth + 1})
		}
	}
}

func (t *Tree) buildChildren() {
	for _, id := range t.sortedIDs() {
		if p := t.parent[id]; p != "" {
			t.children[p] = append(t.children[p], id)
		}
	}
	for p := range t.children {
		t.children[p] = t.sortByName(t.children[p])
	}
}

// buildClosure precomputes each unit's full subtree so the permission hot
// path (InScope, and the {unit_id: {$in: scope}} task filter) is a map read
// rather than a graph walk.
//
// O(nodes × subtree size) in the worst case. The tree is dozens of nodes —
// low hundreds even after growth — so this is microseconds, and it buys a
// constant-time read on every request.
func (t *Tree) buildClosure() {
	for _, id := range t.sortedIDs() {
		if _, ok := t.closure[id]; !ok {
			t.closureOf(id)
		}
	}
}

func (t *Tree) closureOf(id string) []string {
	if c, ok := t.closure[id]; ok {
		return c
	}
	// Placeholder guards against re-entry; the graph is acyclic by now,
	// so this is belt-and-braces rather than load-bearing.
	t.closure[id] = []string{id}
	seen := map[string]bool{id: true}
	out := []string{id}
	for _, child := range t.children[id] {
		for _, d := range t.closureOf(child) {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	sort.Strings(out)
	t.closure[id] = out
	return out
}

// buildHeads resolves who runs each unit.
//
// 1C marks the *post*, not the person: inside a department exactly one
// position row carries `Руководитель: true`. So a department's head is
// whoever currently holds that position — which means staffing changes flow
// through automatically, and a vacant chief post shows up as a reported
// problem rather than as a silently headless department.
func (t *Tree) buildHeads() {
	for _, id := range t.sortedIDs() {
		chiefs := make([]string, 0, 1)
		for _, child := range t.children[id] {
			// A retired post runs nothing; left in, it could outrank the live one.
			if u := t.units[child]; u.IsChiefPosition && u.Active {
				chiefs = append(chiefs, child)
			}
		}
		if len(chiefs) == 0 {
			continue
		}
		sort.Strings(chiefs)
		// 1C should permit only one. If it didn't, pick deterministically and
		// report the rest — guessing silently would make authority depend on
		// map iteration order.
		for _, extra := range chiefs[1:] {
			t.problem(ProblemMultipleChiefPositions, extra,
				"another position in this unit is already flagged as chief")
		}

		holder := t.holderOf(chiefs[0])
		if holder == "" {
			t.problem(ProblemVacantChiefPosition, chiefs[0],
				"chief position has nobody assigned — the unit has no head")
			continue
		}
		t.ownHead[id] = holder
		t.headed[holder] = append(t.headed[holder], id)
	}
	for h := range t.headed {
		t.headed[h] = t.sortByName(t.headed[h])
	}
	for _, id := range t.sortedIDs() {
		t.headOf[id] = t.nearestHead(id)
	}
}

// buildDepartments records each unit's department: the top-level unit of the
// staffing schedule it sits under. That is what "відділ" means everywhere in
// OpsCore — everyone in it reads its work — however deep 1C nests the
// підрозділи inside. Walks the normalised parents, so a cut or cyclic node is
// its own department, like any other root.
func (t *Tree) buildDepartments() {
	for _, id := range t.sortedIDs() {
		cur := id
		for hops := 0; t.parent[cur] != "" && hops <= MaxDepth; hops++ {
			cur = t.parent[cur]
		}
		t.deptOf[id] = cur
	}
}

// buildLeads resolves who leads which unit as a team lead.
//
// Like the chief, 1C marks the post (`Тимлид`), not the person, and the post
// leads the unit it sits in — its peers at that level and everything beneath.
// Unlike the chief, any number of posts may carry it and every holder counts,
// Совместитель included. A vacant one leads nothing and isn't a problem: the
// chief above runs the unit either way.
func (t *Tree) buildLeads() {
	for _, id := range t.sortedIDs() {
		u := t.units[id]
		if !u.IsTeamLeadPosition || !u.Active {
			continue
		}
		unit := t.ContainerOf(id)
		for _, h := range t.holders[id] {
			if !slices.Contains(t.led[h.ref], unit) {
				t.led[h.ref] = append(t.led[h.ref], unit)
			}
			t.leads[unit] = append(t.leads[unit], h)
		}
	}
	for ref := range t.led {
		t.led[ref] = t.sortByName(t.led[ref])
	}
}

// holder is one employee actually occupying a position.
type holder struct {
	ref      string
	partTime bool
}

// holderOf returns the employee occupying a position, or "" when vacant.
//
// Any actual post counts, Совместитель included: 1C marks the chief *post*, so
// whoever 1C staffs it with runs the department, whether it is their main job
// or not. If a post is somehow double-staffed, a full-time holder beats a
// Совместитель one, then lowest ref, so the answer is stable across rebuilds.
func (t *Tree) holderOf(positionID string) string { return firstHolder(t.holders[positionID]) }

// firstHolder picks one of several holders the same way every time: full-time
// over Совместитель, then the lowest ref. "" for none.
func firstHolder(hs []holder) string {
	var best *holder
	for i, h := range hs {
		switch {
		case best == nil,
			best.partTime && !h.partTime,
			best.partTime == h.partTime && h.ref < best.ref:
			best = &hs[i]
		}
	}
	if best == nil {
		return ""
	}
	return best.ref
}

// nearestHead walks up from id (inclusive) to the first unit that has a head.
// A position inherits its department's head; a sub-department with a vacant
// chief post inherits the one above it — which is what keeps vacation
// approval and chief scope working in a partially-staffed tree.
func (t *Tree) nearestHead(id string) string {
	for cur, hops := id, 0; cur != "" && hops <= MaxDepth; cur, hops = t.parent[cur], hops+1 {
		if h := t.ownHead[cur]; h != "" {
			return h
		}
	}
	return ""
}

// assignEmployees resolves each employee to the unit containing their
// position. Primary assignment wins: actual rows only, full-time over
// Совместитель, then the most recent Period, then lowest position id for
// a stable answer.
//
// Every actual post is also recorded in postsOf, primary first, so the UI can
// show someone's secondary roles, and in holders, so a chief post held as
// Совместитель still makes its holder the department's head (buildHeads).
// Only the *primary* one contributes to unitOf and members: membership,
// headcount and the delete guard stay single-valued, so an ordinary secondary
// post grants no read access to a second department.
func (t *Tree) assignEmployees(assignments []Assignment, employeeRefs, inactiveRefs []string) {
	known := make(map[string]bool, len(employeeRefs))
	for _, ref := range employeeRefs {
		if ref != "" {
			known[ref] = true
		}
	}

	byEmployee := make(map[string][]Assignment)
	for _, a := range assignments {
		if a.EmployeeRef == "" || a.PositionRef == "" {
			continue
		}
		if _, ok := t.units[a.PositionRef]; !ok {
			t.problemRelated(ProblemUnknownPosition, a.PositionRef, a.EmployeeRef,
				"assignment for employee "+a.EmployeeRef+" points at a unit we don't have")
			continue
		}
		if len(known) > 0 && !known[a.EmployeeRef] {
			t.problem(ProblemUnknownEmployee, a.EmployeeRef, "assignment references an employee with no user row")
		}
		if !a.Actual {
			continue
		}
		byEmployee[a.EmployeeRef] = append(byEmployee[a.EmployeeRef], a)
	}

	for ref, rows := range byEmployee {
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].PartTime != rows[j].PartTime {
				return !rows[i].PartTime // full-time first
			}
			if !rows[i].Period.Equal(rows[j].Period) {
				return rows[i].Period.After(rows[j].Period) // most recent first
			}
			return rows[i].PositionRef < rows[j].PositionRef
		})
		unit := t.ContainerOf(rows[0].PositionRef)
		if unit == "" {
			continue
		}
		t.positionOf[ref] = rows[0].PositionRef
		t.unitOf[ref] = unit
		t.members[unit] = append(t.members[unit], ref)

		posts := make([]Post, 0, len(rows))
		for _, a := range rows {
			container := t.ContainerOf(a.PositionRef)
			if container == "" {
				continue
			}
			t.holders[a.PositionRef] = append(t.holders[a.PositionRef], holder{ref: ref, partTime: a.PartTime})
			posts = append(posts, Post{
				PositionID:   a.PositionRef,
				DepartmentID: container,
				// Secondary iff 1C marked it Совместитель. The primary row is
				// whatever sorted first, which for a part-timer with no
				// full-time post is itself a Совместитель row — so this is not
				// simply "index > 0".
				Secondary: a.PartTime,
				Period:    a.Period,
			})
		}
		t.postsOf[ref] = posts
	}
	for u := range t.members {
		sort.Strings(t.members[u])
	}

	left := make(map[string]bool, len(inactiveRefs))
	for _, ref := range inactiveRefs {
		left[ref] = true
	}
	for _, ref := range employeeRefs {
		if ref == "" || left[ref] {
			continue
		}
		if _, ok := t.unitOf[ref]; !ok {
			t.problem(ProblemUnassignedEmployee, ref, "no actual assignment — employee sits outside the tree")
		}
	}
}

// ContainerOf answers "which unit does a person assigned to this node
// belong to". A position sits inside its parent; a node with no parent is
// itself the container.
//
// Deliberately kind-agnostic: it reads the structure rather than trusting
// the Kind label, so it still gives a sensible answer if 1C's staffing
// schedule turns out to nest deeper than department → position. Empty for
// an id the tree has never seen.
func (t *Tree) ContainerOf(unitID string) string {
	if _, ok := t.units[unitID]; !ok {
		return ""
	}
	if p := t.parent[unitID]; p != "" {
		return p
	}
	return unitID
}

// reportHeadless flags units that have people in them but nobody
// accountable for them anywhere up the chain.
func (t *Tree) reportHeadless() {
	for _, id := range t.sortedIDs() {
		if len(t.members[id]) == 0 {
			continue
		}
		if t.headOf[id] == "" {
			t.problem(ProblemHeadlessUnit, id, "unit has members but no head up the chain")
		}
	}
}

// problem records an issue, except on a unit 1C has deleted: it stays in the
// tree so old references resolve, but nobody needs to fix it.
func (t *Tree) problem(kind ProblemKind, ref, detail string) {
	if t.retired(ref) {
		return
	}
	t.problems = append(t.problems, Problem{Kind: kind, Ref: ref, Detail: detail})
}

// problemRelated records a problem that is about a pair of refs. See
// Problem.RelatedRef for why the second key travels in a field of its own.
func (t *Tree) problemRelated(kind ProblemKind, ref, related, detail string) {
	if t.retired(ref) {
		return
	}
	t.problems = append(t.problems, Problem{Kind: kind, Ref: ref, RelatedRef: related, Detail: detail})
}

// retired reports whether ref is a unit 1C has deleted. Employee refs and
// refs to units we never received are not units here, so they never match.
func (t *Tree) retired(ref string) bool {
	u, ok := t.units[ref]
	return ok && !u.Active
}

func (t *Tree) sortedIDs() []string {
	out := make([]string, 0, len(t.units))
	for id := range t.units {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// sortByName orders sibling ids by display name, falling back to id, so
// the rendered tree is stable and readable.
func (t *Tree) sortByName(ids []string) []string {
	sort.Slice(ids, func(i, j int) bool {
		ni, nj := t.units[ids[i]].Name, t.units[ids[j]].Name
		if ni != nj {
			return ni < nj
		}
		return ids[i] < ids[j]
	})
	return ids
}

func indexOf(ss []string, want string) int {
	for i, s := range ss {
		if s == want {
			return i
		}
	}
	return 0
}

// ---------- read API ----------

// Closure returns the union of the given units' subtrees, each inclusive
// of itself, deduped and sorted. This is the value that becomes a caller's
// `scope` JWT claim and the $in list for the task-visibility filter.
func (t *Tree) Closure(unitIDs ...string) []string {
	if len(unitIDs) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, id := range unitIDs {
		for _, d := range t.closure[id] {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	sort.Strings(out)
	return out
}

// UnitOf returns the unit containing the employee's primary position, or
// "" when they have no resolvable assignment. An empty result means no
// department read-scope — the caller still sees their own work. Fails
// closed by construction.
func (t *Tree) UnitOf(employeeRef string) string { return t.unitOf[employeeRef] }

// PositionOf returns the unit id of the employee's primary position — the post
// they hold, as opposed to UnitOf's department that contains it. Empty when
// they have no actual assignment.
//
// Display only: no permission logic reads it. Scope is derived from the
// department (UnitOf) and from headship, never from the post itself.
func (t *Tree) PositionOf(employeeRef string) string { return t.positionOf[employeeRef] }

// PostsOf returns every position the employee actually occupies, primary first,
// with Совместитель rows flagged Secondary. Empty when they have no actual
// assignment.
//
// Display only. Authority from a secondary post flows through headship
// (ScopeOf) when it is a chief post, never through this list.
func (t *Tree) PostsOf(employeeRef string) []Post {
	posts := t.postsOf[employeeRef]
	if len(posts) == 0 {
		return nil
	}
	return append([]Post(nil), posts...)
}

// HoldersOf returns every employee actually occupying the position, whether it
// is their primary post or a Совместитель one, sorted. Display only.
func (t *Tree) HoldersOf(positionID string) []string {
	hs := t.holders[positionID]
	if len(hs) == 0 {
		return nil
	}
	out := make([]string, 0, len(hs))
	for _, h := range hs {
		out = append(out, h.ref)
	}
	sort.Strings(out)
	return out
}

// HeadedBy returns the units this employee heads directly (not the
// subtree — use ScopeOf for that).
func (t *Tree) HeadedBy(employeeRef string) []string { return clone(t.headed[employeeRef]) }

// ScopeOf returns every unit an employee has chief authority over: the
// units they head plus everything beneath them. Empty for a non-chief,
// which is exactly what makes auth.IsChief a `len(scope) > 0` check.
func (t *Tree) ScopeOf(employeeRef string) []string {
	return t.Closure(t.headed[employeeRef]...)
}

// LedBy returns the units this employee leads as a team lead directly (not the
// subtree — use LeadScopeOf for that).
func (t *Tree) LedBy(employeeRef string) []string { return clone(t.led[employeeRef]) }

// LeadScopeOf returns every unit whose work a team lead manages: the units their
// team lead posts sit in plus everything beneath. Kept apart from ScopeOf on
// purpose — it is management of tasks, not headship.
func (t *Tree) LeadScopeOf(employeeRef string) []string {
	return t.Closure(t.led[employeeRef]...)
}

// DepartmentOf returns the department a unit belongs to: the top-level unit
// above it, or itself when it is one. Empty for an id the tree has never seen.
func (t *Tree) DepartmentOf(unitID string) string { return t.deptOf[unitID] }

// DepartmentOfPerson returns the department of the employee's primary post.
// Empty when they sit outside the tree — no department read-scope, fail closed.
func (t *Tree) DepartmentOfPerson(employeeRef string) string {
	return t.deptOf[t.unitOf[employeeRef]]
}

// DepartmentUnitsOf returns every unit of the employee's department, which is
// what they read the work of. Empty when they sit outside the tree.
func (t *Tree) DepartmentUnitsOf(employeeRef string) []string {
	if d := t.DepartmentOfPerson(employeeRef); d != "" {
		return t.Closure(d)
	}
	return nil
}

// IsGroup reports whether a unit is a department or a підрозділ rather than a
// post: a top-level unit, or one with units inside it. 1C sends no kind, and
// the one stored at ingest (from the parent pointer alone) calls a підрозділ a
// position — so anything that shows the structure asks this instead.
func (t *Tree) IsGroup(unitID string) bool {
	if _, ok := t.units[unitID]; !ok {
		return false
	}
	return t.parent[unitID] == "" || len(t.children[unitID]) > 0
}

// HeadOf returns the employee ref accountable for a unit — its own head,
// or the nearest one above it.
func (t *Tree) HeadOf(unitID string) string { return t.headOf[unitID] }

// ChiefOf returns the employee accountable for a *person*: the head of the unit
// containing their primary position, or the nearest head above it.
//
// Not the same as HeadOf(UnitOf(ref)): somebody who heads their own department
// would come back as their own chief, so the walk skips them and continues
// upward. That is what makes "my chief approves this" terminate instead of
// pointing at the requester.
//
// Empty when they sit outside the tree, or when nobody above them has a head —
// which callers should read as "no approver", not as "approve it yourself".
func (t *Tree) ChiefOf(employeeRef string) string {
	if employeeRef == "" {
		return ""
	}
	unit := t.unitOf[employeeRef]
	if unit == "" {
		return ""
	}
	for cur, hops := unit, 0; cur != "" && hops <= MaxDepth; cur, hops = t.parent[cur], hops+1 {
		if h := t.ownHead[cur]; h != "" && h != employeeRef {
			return h
		}
	}
	return ""
}

// TeamLeadOf returns the team lead over a person: a holder of a team lead post
// in the nearest unit, walking up from the one their primary post sits in,
// that has one — so within their department. With several, firstHolder picks.
//
// Empty when they sit outside the tree, when no unit above them has a team
// lead, when they are themselves a team lead of that nearest unit — a team
// lead's own work has no team lead over it — and when they head a unit: a
// chief answers to the chief above, never to a team lead who may be their own.
func (t *Tree) TeamLeadOf(employeeRef string) string {
	if employeeRef == "" || len(t.headed[employeeRef]) > 0 {
		return ""
	}
	for cur, hops := t.unitOf[employeeRef], 0; cur != "" && hops <= MaxDepth; cur, hops = t.parent[cur], hops+1 {
		hs := t.leads[cur]
		if len(hs) == 0 {
			continue
		}
		if slices.ContainsFunc(hs, func(h holder) bool { return h.ref == employeeRef }) {
			return ""
		}
		return firstHolder(hs)
	}
	return ""
}

// MembersOf returns the employee refs whose primary position sits directly
// in this unit (not its subtree).
func (t *Tree) MembersOf(unitID string) []string { return clone(t.members[unitID]) }

// ChildrenOf returns the unit's direct children, name-sorted.
func (t *Tree) ChildrenOf(unitID string) []string { return clone(t.children[unitID]) }

// Roots returns the top-level units, name-sorted. Whoever heads a root
// unit has the whole company in scope — which is why there is no separate
// "top exec" special case in the permission layer.
func (t *Tree) Roots() []string {
	out := make([]string, 0)
	for _, id := range t.sortedIDs() {
		if t.parent[id] == "" {
			out = append(out, id)
		}
	}
	return t.sortByName(out)
}

// Lookup returns the stored unit.
func (t *Tree) Lookup(id string) (Unit, bool) {
	u, ok := t.units[id]
	return u, ok
}

// Units returns every unit, id-sorted.
func (t *Tree) Units() []Unit {
	out := make([]Unit, 0, len(t.units))
	for _, id := range t.sortedIDs() {
		out = append(out, t.units[id])
	}
	return out
}

// Size reports the unit count — used by the health endpoint.
func (t *Tree) Size() int { return len(t.units) }

// Problems returns every broken reference found during the build.
func (t *Tree) Problems() []Problem { return append([]Problem(nil), t.problems...) }

func clone(ss []string) []string {
	if len(ss) == 0 {
		return nil
	}
	return append([]string(nil), ss...)
}
