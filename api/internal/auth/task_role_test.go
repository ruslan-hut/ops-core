package auth

import "testing"

// The role matrix the stage-guidance copy slots depend on. Priorities
// matter as much as membership — a creator who also watches must read
// the creator copy, so order is asserted explicitly.
func TestTaskRoleFor_Matrix(t *testing.T) {
	aud := TaskAudience{
		TaskZone: TaskZone{
			CreatedBy:   "creator@x",
			OwnerEmail:  "owner@x",
			UnitID:      "it-dev",
			Responsible: []string{"resp@x"},
		},
		Participants: []string{"part@x"},
		Watchers:     []string{"watch@x"},
	}

	if got := TaskRoleFor(unplaced("creator@x"), aud); got != RoleCreator {
		t.Errorf("creator: got %s", got)
	}
	if got := TaskRoleFor(unplaced("owner@x"), aud); got != RoleResponsible {
		t.Errorf("owner_email folds into responsible: got %s", got)
	}
	if got := TaskRoleFor(unplaced("resp@x"), aud); got != RoleResponsible {
		t.Errorf("responsible: got %s", got)
	}
	if got := TaskRoleFor(chiefClaims("cto@x", "it", "it-dev"), aud); got != RoleManager {
		t.Errorf("chief over the task's unit: got %s", got)
	}
	if got := TaskRoleFor(chiefClaims("other@x", "sales"), aud); got != RoleBystander {
		t.Errorf("a chief of another unit must read the bystander copy: got %s", got)
	}
	if got := TaskRoleFor(unplaced("part@x"), aud); got != RoleParticipant {
		t.Errorf("participant: got %s", got)
	}
	if got := TaskRoleFor(unplaced("watch@x"), aud); got != RoleParticipant {
		t.Errorf("watcher folds into participant: got %s", got)
	}
	if got := TaskRoleFor(unplaced("nobody@x"), aud); got != RoleBystander {
		t.Errorf("bystander: got %s", got)
	}
	if got := TaskRoleFor(adminClaims(), aud); got != RoleManager {
		t.Errorf("structurally-unrelated admin reads manager copy: got %s", got)
	}
	if got := TaskRoleFor(nil, aud); got != RoleBystander {
		t.Errorf("nil claims: got %s", got)
	}
}

// Priority: structural ties beat the admin fallback, and doing the work beats
// having written it when one person is both.
func TestTaskRoleFor_Priority(t *testing.T) {
	aud := TaskAudience{
		TaskZone: TaskZone{
			CreatedBy:   "both@x",
			Responsible: []string{"both@x"},
		},
	}
	if got := TaskRoleFor(unplaced("both@x"), aud); got != RoleResponsible {
		t.Errorf("creator+responsible must resolve responsible: got %s", got)
	}

	adminCreator := adminClaims()
	aud2 := TaskAudience{TaskZone: TaskZone{CreatedBy: adminCreator.Email}}
	if got := TaskRoleFor(adminCreator, aud2); got != RoleCreator {
		t.Errorf("admin who created the task reads creator copy: got %s", got)
	}
}
