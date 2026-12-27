// Package orgstructure owns the company org tree as pushed from 1C.
//
// Two collections back it, and both store *exactly* what 1C sent — no
// derived fields:
//
//   - `org_units`         — ШтатноеРасписание rows (departments and the
//     positions inside them), a parent-pointer tree.
//   - `onec_assignments`  — ДолжностиСотрудников rows binding an employee
//     to a position.
//
// Everything structural (subtree closure, "which department is this
// person in", "who is their chief") is derived in memory by Build into an
// immutable Tree, cached by Resolver. Nothing derived is persisted.
//
// That is a deliberate choice, not an oversight. The ingest endpoints are
// per-entity upserts, so a write can arrive before the row it references —
// a position before its department, an assignment before its employee. If
// a materialised path lived in Mongo, every such write would leave it
// stale and we would need a repair pass plus a way to detect that the
// repair didn't run. Deriving on read removes that whole failure class:
// there is no stale state to be stale. Broken references are *reported*
// (Tree.Problems) rather than repaired.
package orgstructure

import "time"

// Unit kinds. Advisory / display only — no permission logic branches on
// Kind. See the note on Tree.UnitOf for why the tree is treated as
// homogeneous when resolving scope.
const (
	KindDepartment = "department"
	KindPosition   = "position"
)

// ZeroGUID is 1C's empty-reference sentinel. Normalised to "" on ingest so
// the rest of the codebase can use the ordinary empty-string check.
const ZeroGUID = "00000000-0000-0000-0000-000000000000"

// Unit is one ШтатноеРасписание row: a department (ParentID == "") or a
// position inside one.
type Unit struct {
	ID       string `bson:"_id"       json:"id"`       // 1C Ref_Key
	ParentID string `bson:"parent_id" json:"parentId"` // "" for a root; 1C's zero-GUID normalised
	Name     string `bson:"name"      json:"name"`     // Description
	Kind     string `bson:"kind"      json:"kind"`     // display only
	// IsChiefPosition mirrors 1C's `Руководитель`, which is a **flag on a
	// position row**, not a reference: within a department exactly one
	// position carries `true`, and that post is the department's head.
	// Department rows themselves carry null.
	//
	// So a department's head is whoever currently holds its chief position,
	// resolved through ДолжностиСотрудников rather than stored here. Marking
	// the post instead of the person is the point — a change of staff needs
	// no structure change.
	IsChiefPosition bool `bson:"is_chief_position" json:"isChiefPosition"`
	// IsTeamLeadPosition mirrors 1C's `Тимлид`: the post of a chief's
	// assistant inside a подразделение. Whoever holds it manages the work of
	// the unit the post sits in and everything beneath it — no chief scope, so
	// nothing that hangs off headship (payment requests, vacation approval)
	// reaches them. Unlike the chief post, a unit may have several.
	IsTeamLeadPosition bool      `bson:"is_team_lead_position" json:"isTeamLeadPosition,omitempty"`
	Active             bool      `bson:"active"            json:"active"` // false = soft-deleted; never removed
	SyncedAt           time.Time `bson:"synced_at"         json:"syncedAt"`
}

// Assignment is one ДолжностиСотрудников row.
//
// The composite (EmployeeRef, PositionRef) is the identity — 1C sends no
// Ref_Key for this entity — so re-pushing the same pair is an update, not
// a duplicate.
type Assignment struct {
	ID          string    `bson:"_id"          json:"id"`
	EmployeeRef string    `bson:"employee_ref" json:"employeeRef"` // Сотрудник_Key
	PositionRef string    `bson:"position_ref" json:"positionRef"` // Должность_Key → a Unit
	Actual      bool      `bson:"actual"       json:"actual"`      // Актуальность
	PartTime    bool      `bson:"part_time"    json:"partTime"`    // Совместитель
	Period      time.Time `bson:"period"       json:"period"`
	SyncedAt    time.Time `bson:"synced_at"    json:"syncedAt"`
}

// Post is one position an employee actually occupies, derived from an actual
// ДолжностиСотрудников row. Someone can hold several: 1C's Совместитель marks
// the ones held alongside a main job.
//
// Display only. Permissions read the primary post's department (Tree.UnitOf) and
// headship, never this. A secondary post adds authority only when it is a chief
// post, and then through headship — see the note on Tree.assignEmployees.
type Post struct {
	PositionID   string `json:"positionId"`
	DepartmentID string `json:"departmentId"`
	// Secondary mirrors Совместитель: a post held in addition to a main one.
	Secondary bool      `json:"secondary,omitempty"`
	Period    time.Time `json:"period,omitzero"`
}

// AssignmentID builds the composite _id for an assignment. Callers must
// use this rather than concatenating by hand so the key shape stays in
// one place.
func AssignmentID(employeeRef, positionRef string) string {
	return employeeRef + ":" + positionRef
}

// ProblemKind enumerates the ways pushed data can fail to make a tree.
// Each value doubles as the slog message key (prefixed "orgtree.") so a
// log search and an API response use the same vocabulary.
type ProblemKind string

const (
	// ProblemDanglingParent — a unit points at a parent we don't have.
	// The unit is treated as a root until the parent arrives.
	ProblemDanglingParent ProblemKind = "dangling_parent"
	// ProblemSelfParent — a unit is its own parent.
	ProblemSelfParent ProblemKind = "self_parent"
	// ProblemCycle — a unit's ancestor chain loops back on itself. Every
	// node in the loop is reported and treated as a root, so one bad 1C
	// row can't take down permission checks for the whole company.
	ProblemCycle ProblemKind = "cycle"
	// ProblemDepthExceeded — ancestor chain longer than MaxDepth.
	ProblemDepthExceeded ProblemKind = "depth_exceeded"
	// ProblemUnknownPosition — an assignment points at a unit we don't
	// have. The employee gets no department until it arrives.
	ProblemUnknownPosition ProblemKind = "unknown_position"
	// ProblemUnknownEmployee — an assignment references an employee with
	// no OpsCore user row.
	ProblemUnknownEmployee ProblemKind = "unknown_employee"
	// ProblemUnassignedEmployee — a known employee with no actual
	// assignment, so they sit outside the tree entirely.
	ProblemUnassignedEmployee ProblemKind = "unassigned_employee"
	// ProblemHeadlessUnit — a unit has members but no head anywhere up
	// its ancestor chain, so nobody has chief scope over them and
	// vacation requests have no approver.
	ProblemHeadlessUnit ProblemKind = "headless_unit"
	// ProblemVacantChiefPosition — a department's chief position exists but
	// nobody is assigned to it, so the department is headless despite being
	// correctly structured. Distinct from headless_unit because the fix is
	// different: staff the post, don't mark one.
	ProblemVacantChiefPosition ProblemKind = "vacant_chief_position"
	// ProblemMultipleChiefPositions — more than one position in the same
	// department is flagged as chief. 1C should allow only one; the tree
	// picks the lowest id for determinism and reports the rest.
	ProblemMultipleChiefPositions ProblemKind = "multiple_chief_positions"
)

// Problem is one broken reference, carrying the offending 1C Ref_Key so an
// operator can look it up on the 1C side.
//
// Detail is prose for the log. It is deliberately *not* what the admin
// screen renders — a Ref_Key is a GUID, which names nothing to the person
// reading it, so the screen phrases the row from Kind and pairs each key
// with a resolved name where one exists (see onecsync's health handler).
type Problem struct {
	Kind ProblemKind `json:"kind"`
	Ref  string      `json:"ref"`
	// RelatedRef is the second key involved when a problem is about a pair:
	// the parent a unit points at and we don't have, the employee whose
	// assignment names a missing unit. Carried as a field rather than left
	// inside Detail so a client can name it instead of parsing prose.
	RelatedRef string `json:"relatedRef,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// MaxDepth caps the ancestor walk. A malformed push must not be able to
// spin the builder; anything deeper than this is reported and truncated.
const MaxDepth = 32
