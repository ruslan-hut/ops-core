package auth

import (
	"slices"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// This file is the canonical permission gate. Handlers MUST go through these
// helpers and never compare claims fields directly.
//
// Authority comes from the org tree pushed in from 1C: a caller's `unit` is
// where they sit, their `scope` is every unit they head (including everything
// beneath). Both are baked into the token, so every helper here is a pure
// function of *Claims and the whole file is testable without a database.
//
// There used to be a second axis — an `org_role` flag plus a set of
// process-role codes (CEO / CPO / «Кер. складу» …) — and a fallback path
// through it in every helper below. It's gone. The tree answers the same
// questions from data the company already maintains, and a single source
// removes the class of bug where the two disagreed about who could do what.
//
// Two families of helper, and the split matters:
//
//   - Claims-based (InScope, InDepartment, Can*) — pure functions of the token.
//   - User-record-based (UserCoversTask, SameDepartment, UserIsChief) — for paths
//     that work from stored rows rather than a token: notification fan-out,
//     digests, dashboards, the calendar. They take an OrgLookup.
//
// Don't add a third way to ask "is this person over that work". There were
// four once, in four packages, and they had drifted into different answers.

// IsSystemAdmin reports whether the caller is a platform admin — the role that
// gates user management, password resets, management-health analytics, and
// integration settings.
func IsSystemAdmin(c *httpx.Claims) bool {
	return c != nil && c.SystemRole == SysAdmin
}

// IsAgent reports whether the caller is an AI agent's account.
func IsAgent(c *httpx.Claims) bool {
	return c != nil && c.SystemRole == SysAgent
}

// IsChief reports whether the caller heads at least one org unit.
//
// The tree-native "is a manager": authority derived from actually running
// something, rather than from a stored flag that can drift from the org chart.
// Scope covers the units they hold the chief post for, plus any granted through
// User.ExtraUnits — 1C's departments are flat siblings, so cross-department
// reach has to be granted rather than inferred.
func IsChief(c *httpx.Claims) bool {
	return c != nil && len(c.Scope) > 0
}

// InScope reports whether a unit falls under the caller's chief authority. The
// scope claim is already the flattened subtree, so this is a membership test
// rather than a tree walk.
//
// An empty unitID never matches: an unrouted artifact must not become
// manageable by every chief in the company.
func InScope(c *httpx.Claims, unitID string) bool {
	return c != nil && unitID != "" && slices.Contains(c.Scope, unitID)
}

// InDepartment reports whether a unit belongs to the caller's department: the
// top-level unit of the staffing schedule their post sits under, with every
// підрозділ inside it. This is what grants an employee *read* access to their
// department's work — visibility into what colleagues are doing, without
// authority over it. The claim is already the flattened subtree.
//
// The caller's own unit always counts, Dept or not: it is inside the
// department by construction, and a token signed before the claim existed
// keeps the read it had until it is refreshed.
func InDepartment(c *httpx.Claims, unitID string) bool {
	if c == nil || unitID == "" {
		return false
	}
	return unitID == c.UnitID || slices.Contains(c.Dept, unitID)
}

// IsTeamLead reports whether the caller leads at least one unit as a team lead
// (1C's `Тимлид`): a chief's assistant in a підрозділ, with management of its
// work and none of headship's other reach.
func IsTeamLead(c *httpx.Claims) bool {
	return c != nil && len(c.Lead) > 0
}

// InLead reports whether a unit falls under the caller's team lead posts — the
// unit each post sits in and everything beneath.
func InLead(c *httpx.Claims, unitID string) bool {
	return c != nil && unitID != "" && slices.Contains(c.Lead, unitID)
}

// ManagesUnit reports whether the caller manages the work filed under a unit:
// as its chief, or as a team lead over it. Management of tasks and projects —
// the rest of headship (InScope) stays the chief's.
func ManagesUnit(c *httpx.Claims, unitID string) bool {
	return InScope(c, unitID) || InLead(c, unitID)
}

// InMyUnit reports whether a unit's work is the caller's own team's: a unit
// they head, a unit they lead, or the unit their own post sits in.
//
// This is the "My team" lens on the Work screens, and it is a підрозділ rather
// than a department on purpose — a designer means Бренд-дизайн by "my team",
// not the whole Маркетинговий відділ, and so does the team lead over it. The
// department is what the "All" lens shows. Distinct from InTeam, which is the
// wider authority rule a team lead reads their department's work by.
func InMyUnit(c *httpx.Claims, unitID string) bool {
	if c == nil || unitID == "" {
		return false
	}
	return unitID == c.UnitID || ManagesUnit(c, unitID)
}

// LeadsPeople reports whether the caller has a team to look at: a chief, or a
// team lead, whose team is their whole department.
func LeadsPeople(c *httpx.Claims) bool {
	return IsChief(c) || IsTeamLead(c)
}

// InTeam reports whether a unit's people are the caller's team: under a unit
// they head, or — for a team lead — anywhere in their department.
func InTeam(c *httpx.Claims, unitID string) bool {
	return InScope(c, unitID) || (IsTeamLead(c) && InDepartment(c, unitID))
}

// sameEmail compares two addresses case-insensitively.
//
// Casing is not meaningful for identity, and this codebase used to compare
// three different ways (exact here, EqualFold in vacations, lower-cased in the
// kanban) — so a mixed-case address could pass one gate and fail another.
// Empty never matches anything.
func sameEmail(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(a, b)
}

// isOneOf reports whether the caller's address appears in the list.
func isOneOf(c *httpx.Claims, emails []string) bool {
	if c == nil {
		return false
	}
	for _, e := range emails {
		if sameEmail(e, c.Email) {
			return true
		}
	}
	return false
}

// TaskZone is the minimum surface needed to evaluate a caller's rights over a
// task. Defined here so the import direction stays one-way: `tasks` and `bp`
// import `auth`, never the reverse.
type TaskZone struct {
	CreatedBy   string
	OwnerEmail  string
	Responsible []string // emails
	// Participants / Watchers carry visibility but no authority — only the
	// view gate consults them.
	Participants []string
	Watchers     []string
	// Reviewer signs the finished work off. Empty means the task closes
	// without review, by whoever is doing it.
	Reviewer string
	// UnderWay: the work has started and isn't signed off yet. Only then is there
	// a sign-off that deleting the task could skip.
	UnderWay bool
	// Draft: the task is still being written and is nobody's work yet. Only
	// then does authorship carry authority (CanManageTask) — see there.
	Draft bool
	// Pending: the task has been sent to the people named on it and waits for
	// each of them to accept it. It is still the author's: the responsible
	// read it, comment, accept it or send it back (CanAcceptTask), nothing more.
	Pending bool
	// PendingAcceptors are the people who still have to accept it — named
	// responsible, minus its author, its sender and whoever already accepted.
	PendingAcceptors []string
	// Finished: the task is closed or archived. Who was on it is the record
	// of who did it, so nobody but an admin changes its people any more.
	Finished bool
	// ResponsibleUnits are the units the posts of the people doing the task sit
	// in, derived from the org tree at check time (never stored): the chief or a
	// team lead over any of them manages the task like the one over UnitID.
	ResponsibleUnits []string
	// UnitID is the org unit that owns the work: its chief has the rights of the
	// responsible. Empty means unrouted, reachable only by admins and the people
	// on the task.
	UnitID string
	// Restricted switches the unit off as a source of rights: colleagues and
	// chiefs over the unit neither see nor manage the task. Only the people
	// attached to it and system admins remain.
	Restricted bool
	// Visibility widens who may read the task beyond its unit: the level in
	// effect once the task's project has capped it (EffectiveVisibility). Read
	// access only — it grants no authority, no discussion and no notifications,
	// and a restricted task ignores it.
	Visibility string
	// ProjectRestricted: the task's project is closed. Being named on the task
	// is then not enough — only the project's circle reaches it at all, so a
	// task can't hold its contents open wider than the project does.
	ProjectRestricted bool
	// ProjectPeople is the circle of the task's project (ProjectZone.Circle):
	// they read every task of the project except one closed on its own.
	ProjectPeople []string
	// ProjectLeads is who leads that project (ProjectZone.Leads): they have the
	// rights of the responsible on every task of it, except one closed on its own.
	ProjectLeads []string
	// ParentLeads is who holds the task this one is a part of: they have the
	// rights of the responsible on it, the same subordination a project's
	// leads have over its tasks. Unlike those, a restricted part does not cut
	// them off — a part inherits its job's restriction, and the job's holder
	// is not an outsider to what they restricted; they are attached to the
	// part through the job, which is what the unit rules are switched off in
	// favour of.
	ParentLeads []string
}

// closed reports whether the unit is switched off as a source of rights, by the
// task's own flag or its project's.
func (t TaskZone) closed() bool { return t.Restricted || t.ProjectRestricted }

// responsibleFor reports whether the caller holds the rights of the responsible
// on the task through being named, through holding the job it is a part of, or
// through leading its project. A task nobody is responsible for (imported rows)
// falls to its author.
func responsibleFor(c *httpx.Claims, t TaskZone) bool {
	// Being named counts once the work is accepted. While it waits for
	// acceptance the named responsible only decide whether to take it.
	if !t.Pending && isOneOf(c, t.Responsible) {
		return true
	}
	if isOneOf(c, t.ParentLeads) ||
		(!t.Restricted && isOneOf(c, t.ProjectLeads)) {
		return true
	}
	return len(t.Responsible) == 0 && sameEmail(c.Email, t.CreatedBy)
}

// outsideProject reports whether a closed project shuts the caller out of the
// task whatever the task says about them. Admins are never outside.
func outsideProject(c *httpx.Claims, t TaskZone) bool {
	return t.ProjectRestricted && !IsSystemAdmin(c) && !isOneOf(c, t.ProjectPeople)
}

// Visibility levels for a task or a project. The default (empty) is the unit
// rule alone; the others add readers on top of it, never remove any.
const (
	VisibilityChiefs = "chiefs" // every chief of any unit
	VisibilityAll    = "all"    // every user
)

// ValidVisibility reports whether v is a level a task or project may carry.
func ValidVisibility(v string) bool {
	return v == "" || v == VisibilityChiefs || v == VisibilityAll
}

func visibilityRank(v string) int {
	switch v {
	case VisibilityAll:
		return 2
	case VisibilityChiefs:
		return 1
	}
	return 0
}

// WiderVisibility reports whether level a admits more readers than level b.
func WiderVisibility(a, b string) bool { return visibilityRank(a) > visibilityRank(b) }

// EffectiveVisibility is the level a task reads at. A task in a project inherits
// the project's level when it sets none and may narrow it, never exceed it. A
// task outside any project reads at its own level.
func EffectiveVisibility(own, project string, linked bool) string {
	if !linked {
		return own
	}
	if own == "" || WiderVisibility(own, project) {
		return project
	}
	return own
}

// CanViewTask gates *reading* a task, and drives the server-side scoping of
// GET /tasks: the task's audience (InTaskAudience), plus whoever its
// Visibility level adds — every chief, or everyone. A restricted task is read
// by its audience alone. The circle of the task's project also reads it, unless
// the task is closed on its own; a closed project admits nobody else.
func CanViewTask(c *httpx.Claims, t TaskZone) bool {
	if InTaskAudience(c, t) {
		return true
	}
	if c == nil || t.Restricted {
		return false
	}
	if isOneOf(c, t.ProjectPeople) {
		return true
	}
	if t.ProjectRestricted {
		return false
	}
	switch t.Visibility {
	case VisibilityAll:
		return true
	case VisibilityChiefs:
		return IsChief(c)
	}
	return false
}

// CanCommentTask gates commenting: the task's audience, plus any chief who can
// read it, however they came to. A chief who sees the work may say something
// about it. Only comments: escalations and kudos stay with the audience.
func CanCommentTask(c *httpx.Claims, t TaskZone) bool {
	return InTaskAudience(c, t) || (IsChief(c) && CanViewTask(c, t))
}

// InTaskAudience reports whether the caller belongs to the task's audience —
// the people who may discuss it, not just read it. Admins always do. Everyone
// else does when they're involved in it (creator, responsible, owner,
// participant, watcher, reviewer), when it belongs to a unit they head, or
// when it belongs to their own department (any підрозділ of it) — the last
// being the "see what my colleagues are working on" rule, read-only. A team
// lead is in the audience of the work they manage, like a chief.
//
// The author stays in the audience whoever does the work now: they read and
// comment, and that is all authorship gives. A project's leads belong too.
//
// A task with no unit and nobody attached belongs only to admins and its
// creator. A restricted task drops the unit rules entirely, and a closed project
// shuts out anyone beyond its circle, named on the task or not. Fails closed.
func InTaskAudience(c *httpx.Claims, t TaskZone) bool {
	if c == nil {
		return false
	}
	if IsSystemAdmin(c) {
		return true
	}
	if outsideProject(c, t) {
		return false
	}
	if sameEmail(c.Email, t.CreatedBy) || sameEmail(c.Email, t.OwnerEmail) || sameEmail(c.Email, t.Reviewer) {
		return true
	}
	if isOneOf(c, t.Responsible) || isOneOf(c, t.Participants) || isOneOf(c, t.Watchers) {
		return true
	}
	if isOneOf(c, t.ParentLeads) {
		return true
	}
	if !t.Restricted && isOneOf(c, t.ProjectLeads) {
		return true
	}
	if t.closed() {
		return false
	}
	return InDepartment(c, t.UnitID) || ManagesUnit(c, t.UnitID)
}

// CanManageTask gates everything about a task but its sign-off: its content and
// deadline, who does it, who sees it, deleting it.
//
// The responsible hold it, and that is the highest role on a task: admins aside,
// nobody outranks them. The chief over the owning unit — or over the unit of any
// of the people doing it — has the same rights, and so does a team lead over
// it, not on a closed task, where neither has a view. So do the leads of its
// project. Authorship gives no rights once the task is real: an author who isn't
// responsible reads and comments (InTaskAudience), and one who handed the work
// off signs it off as its reviewer (CanFinalCloseTask).
//
// The one exception is a draft. Until it is released the task is the author's
// unfinished writing and nobody's work, so they hold it however junior they
// are — they wrote it, they finish it, they release it (CanReleaseTask). An
// employee could otherwise file a task and then be unable to touch it, which
// is what the rest of this rule is meant to prevent, not to cause. The same
// holds while a sent task waits for acceptance: until everyone named on it has
// taken it, it is still the author's, and the named responsible have no rights
// over it but the decision (CanAcceptTask).
func CanManageTask(c *httpx.Claims, t TaskZone) bool {
	if c == nil {
		return false
	}
	if IsSystemAdmin(c) {
		return true
	}
	if outsideProject(c, t) {
		return false
	}
	// A draft is the author's own unfinished writing, not yet anybody's work:
	// they finish it and release it, whatever their post. Authorship stops
	// counting the moment the task is accepted and becomes the responsible's.
	if (t.Draft || t.Pending) && sameEmail(c.Email, t.CreatedBy) {
		return true
	}
	if responsibleFor(c, t) {
		return true
	}
	return chiefOver(c, t)
}

// chiefOver reports whether the caller manages the task as the chief or a team
// lead over its unit or over the unit of anyone doing it. A restricted task, or
// one in a closed project, switches the units off.
func chiefOver(c *httpx.Claims, t TaskZone) bool {
	if t.closed() || outsideProject(c, t) {
		return false
	}
	if ManagesUnit(c, t.UnitID) {
		return true
	}
	// Over a doer's unit only on a task they can read: managing what one can't
	// open would act on it unseen (and GET answers 404 there).
	for _, u := range t.ResponsibleUnits {
		if ManagesUnit(c, u) {
			return CanViewTask(c, t)
		}
	}
	return false
}

// CanEditTask gates changing what a task says — its fields, its deadline and,
// up to review, its people (CanChangeResponsible, CanChangeReviewer,
// CanChangeParticipants): everyone who manages it (CanManageTask), plus its
// author and its reviewer, who are people on the task. Participants and
// watchers read and comment only. Every change is logged with the role it was
// made in (EditRole). Moves, deleting, unpacking and who sees the task stay
// with CanManageTask.
func CanEditTask(c *httpx.Claims, t TaskZone) bool {
	// A closed or archived task is the record: only an admin corrects it.
	if IsSystemAdmin(c) {
		return true
	}
	if t.Finished {
		return false
	}
	if CanManageTask(c, t) {
		return true
	}
	if c == nil || outsideProject(c, t) {
		return false
	}
	// An agent's authorship lets it carry on with the work, not reshape it.
	return (sameEmail(c.Email, t.CreatedBy) && !IsAgent(c)) || sameEmail(c.Email, t.Reviewer)
}

// Roles a change to a task is logged under (EditRole).
const (
	EditRoleResponsible = "responsible"
	EditRoleReviewer    = "reviewer"
	EditRoleAuthor      = "author"
	EditRoleProjectLead = "project_lead"
	EditRoleChief       = "chief"
	EditRoleTeamLead    = "teamlead"
	EditRoleAdmin       = "admin"
)

// EditRole names the capacity the caller changes the task in, the closest one
// first: named on it, signing it off, having written it, leading its project or
// job, heading or leading a unit over it, then the admin role. Empty when none
// applies (an agent or the legacy owner moving it along).
func EditRole(c *httpx.Claims, t TaskZone) string {
	if c == nil {
		return ""
	}
	switch {
	case isOneOf(c, t.Responsible):
		return EditRoleResponsible
	case sameEmail(c.Email, t.Reviewer):
		return EditRoleReviewer
	case sameEmail(c.Email, t.CreatedBy):
		return EditRoleAuthor
	case isOneOf(c, t.ProjectLeads) || isOneOf(c, t.ParentLeads):
		return EditRoleProjectLead
	}
	if !t.closed() && !outsideProject(c, t) {
		units := append([]string{t.UnitID}, t.ResponsibleUnits...)
		for _, u := range units {
			if InScope(c, u) {
				return EditRoleChief
			}
		}
		for _, u := range units {
			if InLead(c, u) {
				return EditRoleTeamLead
			}
		}
	}
	if IsSystemAdmin(c) {
		return EditRoleAdmin
	}
	return ""
}

// CanChangeReviewer gates naming, replacing or removing a task's reviewer, up to
// and including review: whoever may edit the task (CanEditTask) — except the
// people doing the work, unless they edit it in another capacity too: the
// sign-off exists to check their work, so they can't take it off. A closed task
// keeps its reviewer: an admin only.
func CanChangeReviewer(c *httpx.Claims, t TaskZone) bool {
	if c == nil {
		return false
	}
	if IsSystemAdmin(c) {
		return true
	}
	if t.Finished || !CanEditTask(c, t) {
		return false
	}
	if t.Reviewer == "" {
		return true
	}
	return sameEmail(c.Email, t.Reviewer) || sameEmail(c.Email, t.CreatedBy) ||
		isOneOf(c, t.ProjectLeads) || isOneOf(c, t.ParentLeads) || chiefOver(c, t)
}

// CanProgressTask gates moving the work forward: status transitions, checklist
// steps, check-ins, escalations, learning notes.
//
// Whoever can manage the task, plus its owner: a legacy field that moves the work
// along and asks for more time, without the rights of the responsible. And an
// agent on a task it filed: authorship gives a person no rights, but an agent
// files work and carries on with it, without reshaping it.
func CanProgressTask(c *httpx.Claims, t TaskZone) bool {
	if c == nil {
		return false
	}
	if !outsideProject(c, t) && (sameEmail(c.Email, t.OwnerEmail) || agentAuthor(c, t)) {
		return true
	}
	return CanManageTask(c, t)
}

func agentAuthor(c *httpx.Claims, t TaskZone) bool {
	return IsAgent(c) && sameEmail(c.Email, t.CreatedBy)
}

// CanReleaseTask gates moving a draft into work: whoever manages the task, and
// the agent that filed it. Every other move of theirs is CanProgressTask.
func CanReleaseTask(c *httpx.Claims, t TaskZone) bool {
	return CanManageTask(c, t) || (c != nil && !outsideProject(c, t) && agentAuthor(c, t))
}

// CanAssignTask gates putting work on someone, or moving it between
// departments: admins, plus chiefs over the *target* unit. You can hand work
// to a team you run, not to one you don't.
//
// An empty target is admin-only, so an unrouted assignment can't be used to
// sidestep the check.
func CanAssignTask(c *httpx.Claims, targetUnitID string) bool {
	if c == nil {
		return false
	}
	if IsSystemAdmin(c) {
		return true
	}
	return InScope(c, targetUnitID)
}

// CanStartTask gates the "start / send for review" transitions
// (→ in_progress, → awaiting_review).
//
// The people who move work along: whoever is doing it, and the chief accountable for the unit that owns it. A chief needs this to
// rescue a stalled task — if the assignee leaves and the author is gone,
// somebody accountable must still be able to pick the work up.
//
// This is now the same set as CanProgressTask, so the layer no longer narrows
// anything. The name survives because `start` is a pinned gate in the stage
// spec (tasks/stages/stages.json) and reads correctly at the call site.
func CanStartTask(c *httpx.Claims, t TaskZone) bool {
	return CanProgressTask(c, t)
}

// CanFinalCloseTask gates the sign-off: awaiting_review → closed.
//
// The one layer that still narrows. With a reviewer on the task the sign-off is
// theirs alone, plus admins as the way out when the reviewer has left: nobody who
// manages the task gets to skip that check. With no reviewer (a task that reached
// review before the field existed, or was sent there anyway) it falls back to
// whoever manages it. A task without a reviewer that is closed straight from work
// goes through CanStartTask instead.
func CanFinalCloseTask(c *httpx.Claims, t TaskZone) bool {
	if c == nil {
		return false
	}
	if t.Reviewer != "" {
		return IsSystemAdmin(c) || (!outsideProject(c, t) && sameEmail(c.Email, t.Reviewer))
	}
	return CanManageTask(c, t)
}

// CanReturnTask gates sending reviewed work back: awaiting_review →
// awaiting_start. Whoever submitted it may pull it back, and whoever signs it
// off may reject it.
func CanReturnTask(c *httpx.Claims, t TaskZone) bool {
	return CanStartTask(c, t) || CanFinalCloseTask(c, t)
}

// CanRecallReview gates the doer taking back what they handed in:
// awaiting_review → in_progress. Only the people doing the work (the agent that
// filed the task included): it puts the work under way again with the deadline
// it had, which nobody does on a doer's behalf — a reviewer, a chief or an admin
// sends it back instead (CanReturnTask).
func CanRecallReview(c *httpx.Claims, t TaskZone) bool {
	return c != nil && !outsideProject(c, t) &&
		(isOneOf(c, t.Responsible) || sameEmail(c.Email, t.OwnerEmail) || agentAuthor(c, t))
}

// CanReturnToPrep gates taking accepted work back to preparation (awaiting_start,
// in_progress or blocked → draft or awaiting_acceptance): an admin, or the chief
// whose scope holds the task's unit. Narrower than CanManageTask on purpose —
// undoing an agreement is a head's decision, not a team lead's, a project
// lead's, the responsible's or the author's. A restricted task, or a closed
// project the chief is not in, gives them nothing.
func CanReturnToPrep(c *httpx.Claims, t TaskZone) bool {
	if c == nil {
		return false
	}
	return IsSystemAdmin(c) || (!outsideProject(c, t) && !t.closed() && InScope(c, t.UnitID))
}

// CanAcceptTask gates the acceptance decision — taking the task or sending it
// back to its author: only the people it still waits for, each for themselves.
// Nobody accepts on someone else's behalf, admins included: the point is that
// the person doing the work agreed to it.
func CanAcceptTask(c *httpx.Claims, t TaskZone) bool {
	return c != nil && t.Pending && !outsideProject(c, t) && isOneOf(c, t.PendingAcceptors)
}

// CanChangeResponsible gates changing who does the task: whoever may edit it
// (CanEditTask), up to and including review — before acceptance the author
// handing it to someone else is part of writing it, after it a newcomer is not
// asked to accept, that is on whoever made the change, and the change is
// logged. A closed or archived task keeps its people: an admin only.
func CanChangeResponsible(c *httpx.Claims, t TaskZone) bool {
	if c == nil {
		return false
	}
	if IsSystemAdmin(c) {
		return true
	}
	return !t.Finished && CanEditTask(c, t)
}

// CanChangeParticipants gates the participants (shown as watchers): whoever
// may edit the task, until it is closed or archived; then an admin only.
func CanChangeParticipants(c *httpx.Claims, t TaskZone) bool {
	if IsSystemAdmin(c) {
		return true
	}
	return !t.Finished && CanEditTask(c, t)
}

// CanUnpackTask gates the unpack endpoint (how_to / resources / report_to):
// whoever manages this task, so not every chief in the company.
func CanUnpackTask(c *httpx.Claims, t TaskZone) bool {
	return CanManageTask(c, t)
}

// CanDeleteTask gates the (soft) delete: whoever manages the task. Work under way
// with a reviewer is the exception: the status graph reaches `archived` only from
// `closed`, so deleting would be the one way around the sign-off, and it also
// releases whatever depends on the task. There it takes the reviewer or an admin.
func CanDeleteTask(c *httpx.Claims, t TaskZone) bool {
	if t.UnderWay && t.Reviewer != "" {
		return CanFinalCloseTask(c, t)
	}
	return CanManageTask(c, t)
}

// ProjectZone is the minimum surface needed to evaluate a caller's rights over a
// project, in the same one-way import direction as TaskZone.
type ProjectZone struct {
	CreatedBy    string
	Responsible  []string // emails
	Participants []string // emails
	UnitID       string
	// Restricted closes the project to its circle and system admins: the unit,
	// its chief and the visibility levels no longer reach it or its tasks.
	Restricted bool
}

// Circle is who a project admits: its author and its people. Lower-cased and
// de-duplicated, because tasks carry it and the Mongo filter matches it exactly.
func (p ProjectZone) Circle() []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(p.Responsible)+len(p.Participants)+1)
	add := func(e string) {
		e = strings.ToLower(strings.TrimSpace(e))
		// "system" and the like author imported rows; they are not people.
		if strings.Contains(e, "@") && !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	add(p.CreatedBy)
	for _, e := range p.Responsible {
		add(e)
	}
	for _, e := range p.Participants {
		add(e)
	}
	return out
}

// Leads is who leads a project: its responsible, lower-cased because tasks carry
// the list. A project nobody leads falls to its author.
func (p ProjectZone) Leads() []string {
	list := p.Responsible
	if len(list) == 0 {
		list = []string{p.CreatedBy}
	}
	out := make([]string, 0, len(list))
	for _, raw := range list {
		if e := strings.ToLower(strings.TrimSpace(raw)); strings.Contains(e, "@") {
			out = append(out, e)
		}
	}
	return out
}

// CanViewProject gates reading a project: open ones are read by everyone, a
// closed one by its circle and system admins. A failure answers 404.
func CanViewProject(c *httpx.Claims, p ProjectZone) bool {
	if c == nil {
		return false
	}
	return !p.Restricted || IsSystemAdmin(c) || isOneOf(c, p.Circle())
}

// InProjectCircle reports whether the caller is one of a project's own people:
// its author, its responsible or its participants. This is membership, not a
// view right — an open project is read by everyone and that confers nothing —
// and it is what lets members hand work to each other across the org tree
// (tasks.CanAddToProject, tasks.AssignableInProject).
func InProjectCircle(c *httpx.Claims, p ProjectZone) bool {
	return c != nil && isOneOf(c, p.Circle())
}

// CanLeadProject gates what is a project's leads' alone: who sees it, deleting it.
// Admins aside, the highest role on a project, as on a task. Its author reads it.
func CanLeadProject(c *httpx.Claims, p ProjectZone) bool {
	return c != nil && (IsSystemAdmin(c) || isOneOf(c, p.Leads()))
}

// CanEditProject gates changing a project: its leads, an admin, or the chief over
// its department, not of a closed one, where the chief has no view either. Who
// leads it and who is in it stay with CanLeadProject: those are rights over every
// task of the project, other departments' included.
func CanEditProject(c *httpx.Claims, p ProjectZone) bool {
	return CanLeadProject(c, p) || (c != nil && !p.Restricted && ManagesUnit(c, p.UnitID))
}

// BPZone mirrors TaskZone for business processes.
type BPZone struct {
	CreatedBy string
	// OwnerUnitIDs is a list because a process can genuinely be owned by more
	// than one department — pricing sits with both product and finance, and
	// forcing a single owner there just records a fiction. Any one of them
	// confers full authority; there is no primary among them for permissions.
	OwnerUnitIDs []string
}

// CanReviewBP gates patch / move / the 30-day liveness review.
func CanReviewBP(c *httpx.Claims, b BPZone) bool {
	if c == nil {
		return false
	}
	if IsSystemAdmin(c) {
		return true
	}
	if sameEmail(c.Email, b.CreatedBy) {
		return true
	}
	return InAnyScope(c, b.OwnerUnitIDs)
}

// InAnyScope reports whether *any* of the units falls under the caller's chief
// authority. The co-ownership counterpart to InScope — an empty list matches
// nothing, so an unowned process stays admin-and-creator only.
func InAnyScope(c *httpx.Claims, unitIDs []string) bool {
	for _, u := range unitIDs {
		if InScope(c, u) {
			return true
		}
	}
	return false
}

// CanDeleteOwnedArtifact gates "delete a thing the caller created" — used for
// templates and recurring specs, where there's no zone concept.
func CanDeleteOwnedArtifact(c *httpx.Claims, createdBy string) bool {
	if c == nil {
		return false
	}
	return IsSystemAdmin(c) || sameEmail(c.Email, createdBy)
}

// CanEditGraph gates every write to the company knowledge graph — edges,
// concepts, directions, defects, node fields and the graph.json import.
// System admins always; otherwise the explicit graph_editor grant carried
// in the token. Chiefs get nothing by virtue of heading a unit: re-wiring
// which document regulates which task is cross-departmental knowledge work,
// handed out by name.
func CanEditGraph(c *httpx.Claims) bool {
	return c != nil && (IsSystemAdmin(c) || c.GraphEditor)
}

// PersonZone is the minimum surface needed to decide whether a caller may see
// a specific person's metrics.
type PersonZone struct {
	Email  string
	UnitID string
}

// CanViewPerson decides whether the caller may see a person's per-person
// metrics (workload, performance, drill-down).
//
// Mirrors task visibility: admins see everyone; you see yourself; a chief sees
// anyone in a unit they run; colleagues in the same department see each other.
func CanViewPerson(c *httpx.Claims, p PersonZone) bool {
	if c == nil {
		return false
	}
	if IsSystemAdmin(c) {
		return true
	}
	if sameEmail(c.Email, p.Email) {
		return true
	}
	return InScope(c, p.UnitID) || InDepartment(c, p.UnitID)
}

// SeesEverything reports whether the caller's reads should go unscoped.
//
// True for admins, and for anyone whose scope covers **every** top-level unit.
//
// The "every" is load-bearing. 1C's structure is a flat list of sibling
// departments, not one root containing the company — so heading a single
// top-level unit means running one department, not the business. An earlier
// version returned true if *any* root was in scope, which silently granted
// every department head company-wide read access.
//
// In practice nobody reaches this through the tree alone; company-wide
// visibility comes from explicitly granting a user every department (see
// User.ExtraUnits). An empty `roots` list grants nothing.
func SeesEverything(c *httpx.Claims, roots []string) bool {
	if IsSystemAdmin(c) {
		return true
	}
	if len(roots) == 0 {
		return false
	}
	for _, root := range roots {
		if !InScope(c, root) {
			return false
		}
	}
	return true
}

// ---------- User-record equivalents ----------
//
// Notification fan-out, digests, dashboards and the calendar work from stored
// User rows rather than from a token, so they can't use the Claims helpers
// above. They used to each carry their own copy of the zone rule — three
// copies that had drifted into three different answers. These are the single
// implementation they all call now.

// OrgLookup is the User-record view of the org tree. Satisfied by
// *orgstructure.Resolver; an interface so `auth` doesn't import it.
type OrgLookup interface {
	// CoversUnit reports whether the person's chief scope includes the unit.
	CoversUnit(onecRef, unitID string) bool
	// UnitFor returns the unit containing the person's position.
	UnitFor(onecRef string) string
	// HeadsAnyUnit reports whether the person runs anything at all — the
	// User-record counterpart of IsChief.
	HeadsAnyUnit(onecRef string) bool
	// LeadsUnit reports whether the person manages the unit's work as a team
	// lead — the User-record counterpart of InLead.
	LeadsUnit(onecRef, unitID string) bool
	// DepartmentFor returns the department of the person's post.
	DepartmentFor(onecRef string) string
}

// UserIsChief reports whether u heads at least one unit. Nil-safe on the
// lookup, so a caller with no tree wired simply gets false.
func UserIsChief(u User, org OrgLookup) bool {
	return org != nil && u.OneCRef != "" && org.HeadsAnyUnit(u.OneCRef)
}

// TaskUnit is the ownership reference needed to place a task, without dragging
// in the whole tasks package.
type TaskUnit struct {
	UnitID string
	// Restricted tasks are in nobody's management reach (TaskZone.Restricted).
	Restricted bool
}

// UserCoversTask reports whether u has management reach over the task — the
// User-record counterpart of CanManageTask's unit arm (ManagesUnit): its chief,
// or a team lead over it.
func UserCoversTask(u User, t TaskUnit, org OrgLookup) bool {
	return org != nil && !t.Restricted && u.OneCRef != "" && t.UnitID != "" &&
		(org.CoversUnit(u.OneCRef, t.UnitID) || org.LeadsUnit(u.OneCRef, t.UnitID))
}

// SameDepartment reports whether two people sit in the same department, in any
// of its підрозділи. Empty never matches — two people who are both unplaced
// are not colleagues.
func SameDepartment(a, b User, org OrgLookup) bool {
	if org == nil || a.OneCRef == "" || b.OneCRef == "" {
		return false
	}
	da := org.DepartmentFor(a.OneCRef)
	return da != "" && da == org.DepartmentFor(b.OneCRef)
}
