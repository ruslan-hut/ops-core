package auth

import (
	"slices"
	"strings"
)

// Who has access to a task or project, as a list a person can read. Derived from
// the same zones the gates in perm.go take, and audience_test.go checks the list
// against those gates for every combination, so the helper can't promise what
// the server refuses or hide what it allows.

// Right is the most a group or person may do, each including the ones below.
type Right string

const (
	RightRead    Right = "read"    // CanViewTask / CanViewProject
	RightComment Right = "comment" // CanCommentTask
	RightAct     Right = "act"     // CanProgressTask
	RightManage  Right = "manage"  // CanManageTask / CanEditProject
)

func (r Right) rank() int {
	return slices.Index([]Right{RightRead, RightComment, RightAct, RightManage}, r)
}

// AudienceKind names a group, or a person.
type AudienceKind string

const (
	AudEveryone   AudienceKind = "everyone"
	AudAllChiefs  AudienceKind = "allChiefs"
	AudUnit       AudienceKind = "unit"       // everyone in the unit's department (InDepartment)
	AudUnitChiefs AudienceKind = "unitChiefs" // chiefs and team leads over the unit (ManagesUnit)
	// AudCompanyHeads is whoever heads every root unit (SeesEverything): they
	// read every open task, one filed under no unit too (tasks.CanView). Named
	// only for a task without a unit — for the others AudUnitChiefs covers them.
	AudCompanyHeads AudienceKind = "companyHeads"
	AudPerson       AudienceKind = "person"
	AudAdmins       AudienceKind = "admins"
)

// Scope of an entry on a project: the project's tasks rather than the project.
const AudienceScopeTasks = "tasks"

// Why a person is on the list.
const (
	AudRoleCreator     = "creator"
	AudRoleOwner       = "owner"
	AudRoleResponsible = "responsible"
	AudRoleReviewer    = "reviewer"
	AudRoleParticipant = "participant"
	AudRoleWatcher     = "watcher"
	AudRoleProject     = "project"     // in the circle of the task's project
	AudRoleProjectLead = "projectLead" // leads the task's project
	AudRoleParentLead  = "parentLead"  // holds the task this one is a part of
)

// AudienceEntry is one row of the list.
type AudienceEntry struct {
	Kind   AudienceKind
	Right  Right
	Scope  string
	Email  string   // AudPerson
	Roles  []string // AudPerson
	UnitID string   // AudUnit, AudUnitChiefs
}

// people collects persons in first-seen order, one row each, at their highest
// right.
type people struct {
	rows []AudienceEntry
	skip func(email string) bool
}

func (ps *people) add(email, role string, right Right) {
	email = strings.ToLower(strings.TrimSpace(email))
	// "system" and the like author imported rows; they are not people.
	if !strings.Contains(email, "@") || (ps.skip != nil && ps.skip(email)) {
		return
	}
	for i := range ps.rows {
		if ps.rows[i].Email == email {
			ps.rows[i].Roles = append(ps.rows[i].Roles, role)
			if right.rank() > ps.rows[i].Right.rank() {
				ps.rows[i].Right = right
			}
			return
		}
	}
	ps.rows = append(ps.rows, AudienceEntry{Kind: AudPerson, Right: right, Email: email, Roles: []string{role}})
}

func (ps *people) addAll(emails []string, role string, right Right) {
	for _, e := range emails {
		ps.add(e, role, right)
	}
}

// WhoSeesTask lists who has access to a task, widest group first. isAgent says
// whether its author is an agent's account, which acts on what it filed. isChief says
// whether a person runs a unit: a chief in a project's circle may also comment.
func WhoSeesTask(z TaskZone, isChief, isAgent func(email string) bool) []AudienceEntry {
	var out []AudienceEntry
	if !z.closed() {
		if z.Visibility == VisibilityAll {
			out = append(out, AudienceEntry{Kind: AudEveryone, Right: RightRead})
		}
		if z.Visibility == VisibilityAll || z.Visibility == VisibilityChiefs {
			out = append(out, AudienceEntry{Kind: AudAllChiefs, Right: RightComment})
		}
		if z.UnitID != "" {
			out = append(out,
				AudienceEntry{Kind: AudUnit, Right: RightComment, UnitID: z.UnitID},
				AudienceEntry{Kind: AudUnitChiefs, Right: RightManage, UnitID: z.UnitID})
		} else {
			out = append(out, AudienceEntry{Kind: AudCompanyHeads, Right: RightComment})
		}
	}
	ps := people{}
	if z.ProjectRestricted {
		// Named on the task but outside a closed project's circle: no access.
		ps.skip = func(email string) bool {
			return !slices.ContainsFunc(z.ProjectPeople, func(e string) bool { return strings.EqualFold(e, email) })
		}
	}
	author := RightComment
	if isAgent != nil && isAgent(z.CreatedBy) {
		author = RightAct // agentAuthor
	}
	if z.Draft || len(z.Responsible) == 0 {
		// A draft is its author's own writing, and so is a task nobody is
		// responsible for (CanManageTask, responsibleFor).
		author = RightManage
	}
	ps.add(z.CreatedBy, AudRoleCreator, author)
	ps.add(z.OwnerEmail, AudRoleOwner, RightAct)
	ps.addAll(z.Responsible, AudRoleResponsible, RightManage)
	ps.add(z.Reviewer, AudRoleReviewer, RightComment)
	ps.addAll(z.Participants, AudRoleParticipant, RightComment)
	ps.addAll(z.Watchers, AudRoleWatcher, RightComment)
	// Whoever holds the job a part belongs to plans the part too, restricted
	// or not: the part's restriction is the job's own (perm.go, ParentLeads).
	ps.addAll(z.ParentLeads, AudRoleParentLead, RightManage)
	if !z.Restricted {
		ps.addAll(z.ProjectLeads, AudRoleProjectLead, RightManage)
		for _, e := range z.ProjectPeople {
			right := RightRead
			if isChief != nil && isChief(e) {
				right = RightComment
			}
			ps.add(e, AudRoleProject, right)
		}
	}
	out = append(out, ps.rows...)
	return append(out, AudienceEntry{Kind: AudAdmins, Right: RightManage})
}

// ProjectPeopleLeftOut reports whether a task closed on its own hides it from
// someone in its project's circle, which the list alone can't say: it shows who
// has access, not who is missing.
func ProjectPeopleLeftOut(z TaskZone, entries []AudienceEntry) bool {
	if !z.Restricted {
		return false
	}
	for _, e := range z.ProjectPeople {
		listed := slices.ContainsFunc(entries, func(row AudienceEntry) bool { return strings.EqualFold(row.Email, e) })
		if !listed {
			return true
		}
	}
	return false
}

// WhoSeesProject lists who has access to a project, widest group first. level is
// the project's visibility: what it opens are the project's tasks, so those rows
// carry AudienceScopeTasks.
func WhoSeesProject(p ProjectZone, level string) []AudienceEntry {
	var out []AudienceEntry
	if !p.Restricted {
		out = append(out, AudienceEntry{Kind: AudEveryone, Right: RightRead})
		if level == VisibilityAll {
			out = append(out, AudienceEntry{Kind: AudEveryone, Right: RightRead, Scope: AudienceScopeTasks})
		}
		if level == VisibilityAll || level == VisibilityChiefs {
			out = append(out, AudienceEntry{Kind: AudAllChiefs, Right: RightComment, Scope: AudienceScopeTasks})
		}
		if p.UnitID != "" {
			out = append(out, AudienceEntry{Kind: AudUnitChiefs, Right: RightManage, UnitID: p.UnitID})
		}
	}
	ps := people{}
	ps.add(p.CreatedBy, AudRoleCreator, RightRead)
	ps.addAll(p.Leads(), AudRoleResponsible, RightManage)
	ps.addAll(p.Participants, AudRoleParticipant, RightRead)
	out = append(out, ps.rows...)
	return append(out, AudienceEntry{Kind: AudAdmins, Right: RightManage})
}
