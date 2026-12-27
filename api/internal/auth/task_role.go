package auth

import "github.com/ruslan-hut/ops-core/api/internal/httpx"

// TaskRole is the caller's structural relationship to one task — the
// display-time derivative the stage-guidance UI uses to pick which
// copy slot to render ("your next move" reads differently for the
// creator and a bystander opening the same task).
//
// This is NOT a permission. The Can* helpers stay the authoritative
// gates on every mutation; TaskRoleFor is a read-only lookup that can
// never grant authority — at worst a mismatched frontend mirror hides
// a button the server would have allowed.
type TaskRole string

const (
	RoleCreator     TaskRole = "creator"
	RoleResponsible TaskRole = "responsible"
	RoleManager     TaskRole = "manager"
	RoleParticipant TaskRole = "participant"
	RoleBystander   TaskRole = "bystander"
)

// TaskAudience extends TaskZone with the visibility-only people lists
// so role resolution can recognise participants and watchers. Both
// fold into RoleParticipant — the distinction has no copy difference.
type TaskAudience struct {
	TaskZone
	Participants []string // emails
	Watchers     []string // emails
}

// TaskRoleFor resolves the most specific structural role, most
// privileged first, so an author still doing the work reads the responsible
// copy:
//
//	responsible (incl. owner_email) → manager-in-zone or project lead →
//	creator → participant/watcher → bystander
//
// Two deliberate choices:
//   - A system admin with no structural tie resolves to RoleManager —
//     operationally they read the manager copy, and their extra
//     authority (e.g. final close) is granted by the gates, not the
//     role slot.
//   - A manager OUTSIDE the task's zone resolves to RoleBystander even
//     though the (deliberately permissive) CanUnpackTask would let any
//     manager unpack. The guidance shouldn't advertise cross-zone
//     intervention; the unpack tab stays reachable for them through
//     the normal panel chrome.
func TaskRoleFor(c *httpx.Claims, a TaskAudience) TaskRole {
	if c == nil || c.Email == "" {
		if IsSystemAdmin(c) {
			return RoleManager
		}
		return RoleBystander
	}
	if outsideProject(c, a.TaskZone) {
		return RoleBystander
	}
	if sameEmail(c.Email, a.OwnerEmail) {
		return RoleResponsible
	}
	if isOneOf(c, a.Responsible) || isOneOf(c, a.ParentLeads) {
		return RoleResponsible
	}
	if (!a.closed() && ManagesUnit(c, a.UnitID)) || (!a.Restricted && isOneOf(c, a.ProjectLeads)) {
		return RoleManager
	}
	if sameEmail(c.Email, a.CreatedBy) {
		return RoleCreator
	}
	if isOneOf(c, a.Participants) || isOneOf(c, a.Watchers) {
		return RoleParticipant
	}
	if IsSystemAdmin(c) {
		return RoleManager
	}
	return RoleBystander
}
