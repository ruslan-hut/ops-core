package tasks

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Broadcaster is the subset of realtime.Hub the handler needs.
// Declared as an interface so tests / alternative backends can plug in.
type Broadcaster interface {
	Broadcast(typ string, payload any)
	BroadcastWhere(typ string, payload any, allow func(*httpx.Claims) bool)
}

// EscalationNotifier is satisfied by *tg.Bot — lets us DM admins on L3
// without a direct dependency on the bot package. NotifyAutoEscalation is
// used by the sweeper for ladder-driven L1/L2/L3 fan-out. NotifyKudos
// fans a praise entry out to creator + responsible[] (Phase L3).
type EscalationNotifier interface {
	NotifyL3Escalation(ctx context.Context, t Task, initiatorEmail, initiatorName, reason string)
	NotifyAutoEscalation(ctx context.Context, t Task, level int)
	NotifyKudos(ctx context.Context, t Task, k Kudos)
	NotifyTaskReleased(ctx context.Context, t Task, actorEmail, actorName string)
	NotifyReviewRequested(ctx context.Context, t Task, actorEmail, actorName string)
	NotifyComment(ctx context.Context, t Task, c Comment, recipients []string)
}

// MacroOwnerResolver returns the owner role code of a process macro, or
// "" if unknown / map unavailable. Satisfied by *responsibility.Repo so
// tasks doesn't import responsibility directly.
type MacroOwnerResolver interface {
	OwnerOf(ctx context.Context, macro string) string
}

// BonusRecorder fires per-task close bonus payouts. Satisfied by
// *bonuses.Recorder; declared as an interface so the tasks package
// doesn't import bonuses directly (avoids circular potential when
// bonuses grows analytics over tasks). nil-safe: when the recorder is
// nil, the close path proceeds without writing any records.
type BonusRecorder interface {
	RecordTaskClose(ctx context.Context, t Task) error
}

// MentionSink writes one notifications row per @mentioned recipient.
// Satisfied by *notifications.InboxSink via a thin adapter in main;
// the tasks package keeps the interface narrow so it doesn't import
// the notifications package directly. nil-safe — when the sink is
// nil the comment still saves, just without inbox fan-out.
//
// Embeds two more methods used by the task-lifecycle triggers
// (assigned, changed) so a single bolt-on dependency covers every
// real-time notification kind a task mutation can produce.
type MentionSink interface {
	WriteMentions(ctx context.Context, taskID, taskTitle, actorEmail, actorName, excerpt, text string, recipients []string) error
	WriteAssigned(ctx context.Context, taskID, taskTitle, actorEmail, actorName, role string, recipients []string) error
	WriteChanged(ctx context.Context, taskID, taskTitle, actorEmail, actorName, changeKey string, args map[string]string, recipients []string) error
	WriteComment(ctx context.Context, taskID, taskTitle, actorEmail, actorName, excerpt string, recipients []string) error
}

// Change keys handed to MentionSink.WriteChanged — they say what the
// notification is about, in place of the English sentence this package
// used to write into the row (the reader's language isn't knowable
// here, and "in_progress" is a code, not a label).
//
// The full vocabulary is documented on notifications.Payload.ChangeKey;
// the keys are plain strings on both sides so this package doesn't have
// to import that one, the same trade the frontend makes with the
// TRANSITIONS table. Each key has an entry under `notifications.change.*`
// in both i18n dictionaries — adding one here means adding it there too.
const (
	changeStatus            = "status"
	changeFields            = "fields"
	changeDeadlineRequested = "deadlineRequested"
	changeDeadlineApproved  = "deadlineApproved"
	changeDeadlineRejected  = "deadlineRejected"
	// Taken off a task (args: role — responsible, reviewer, participant).
	changeRoleRemoved = "roleRemoved"
	// The end of the working day stopped the recipient's clock (args: time,
	// minutes recorded).
	changeTimerAutoStopped = "timerAutoStopped"
	// Acceptance: sent to the recipient to accept; one person accepted; the
	// last one did and the task is theirs; sent back to the author (args:
	// reason, note); taken back by the author.
	changeAcceptanceRequested = "acceptanceRequested"
	changeAcceptanceAccepted  = "acceptanceAccepted"
	changeAcceptanceCompleted = "acceptanceCompleted"
	changeAcceptanceReturned  = "acceptanceReturned"
	changeAcceptanceRecalled  = "acceptanceRecalled"
	// The task changed after some had accepted it: a new round, everyone
	// accepts again (args: round, fields).
	changeAcceptanceReset = "acceptanceReset"
	// A chief took accepted work back to preparation (args: status, reason).
	changeReturnedToPrep = "returnedToPrep"
)

// OrgTree is the slice of the org structure the task handler needs.
//
// Roots identifies the top of the company so a caller whose scope covers a
// root can read unscoped — that is what replaces the old CEO/COO special
// case. Populated reports whether any structure exists at all. UnitOfEmail
// answers "which department does this person belong to", used to route a new
// task to the unit of whoever it's assigned to.
type OrgTree interface {
	Roots() []string
	Populated() bool
	UnitOfEmail(email string) string
	// ChiefEmailForUnit names the person accountable for a unit, so the
	// notification fan-out can reach whoever the permission layer would let
	// act. Empty when the unit is unrouted or its chain is headless.
	ChiefEmailForUnit(unitID string) string
}

type Handler struct {
	personName func(ctx context.Context, email string) string
	repo       *Repo
	bus        Broadcaster
	tg         EscalationNotifier
	macros     MacroOwnerResolver // nil-safe; resolveMacro returns "" when nil
	bonuses    BonusRecorder      // nil-safe; close just doesn't fire payouts
	mentions   MentionSink        // nil-safe; comment still saves without inbox
	org        OrgTree            // nil-safe; no structure ⇒ list reads stay unscoped
	ai         AIGenerator        // nil-safe; the suggest endpoint answers ai_disabled
	projects   ProjectSource      // nil-safe; without it project links are not checked
	team       TeamLookup         // nil-safe; lens=team then counts units only
	loc        *time.Location     // business time zone, set with WithAI
	timers     TimerPolicy        // stopwatch cap and working day, WithTimerPolicy

	purgeHooks  []PurgeHook
	deleteHooks []PurgeHook
	// commentHooks run after a comment is deleted (its attached files).
	commentHooks []CommentHook
}

// CommentHook removes whatever another package stores against a deleted
// comment. Must be idempotent.
type CommentHook func(ctx context.Context, commentID string) error

// WithCommentDeleteHooks attaches the cleanup run when a comment is deleted.
func (h *Handler) WithCommentDeleteHooks(hooks ...CommentHook) *Handler {
	h.commentHooks = append(h.commentHooks, hooks...)
	return h
}

// PurgeHook removes whatever another package stores about the given
// tasks (inbox rows, attached files, bonus records). Run after a hard
// delete; must be idempotent.
type PurgeHook func(ctx context.Context, taskIDs []string) error

// WithPurgeHooks attaches the cleanup run by the admin hard delete.
func (h *Handler) WithPurgeHooks(hooks ...PurgeHook) *Handler {
	h.purgeHooks = append(h.purgeHooks, hooks...)
	return h
}

// WithDeleteHooks attaches the cleanup run by the ordinary (soft) delete.
// Narrower than the purge set: the archived task keeps its files, only
// what points people at it (inbox rows) goes.
func (h *Handler) WithDeleteHooks(hooks ...PurgeHook) *Handler {
	h.deleteHooks = append(h.deleteHooks, hooks...)
	return h
}

func NewHandler(repo *Repo, bus Broadcaster, notifier EscalationNotifier, macros MacroOwnerResolver, bonuses BonusRecorder) *Handler {
	return &Handler{repo: repo, bus: bus, tg: notifier, macros: macros, bonuses: bonuses}
}

// WithMentions attaches a MentionSink and returns the receiver. Kept
// separate from NewHandler so the existing five-arg constructor stays
// unchanged — adding a sixth required arg would touch every test that
// stubs out tasks.Handler.
func (h *Handler) WithMentions(sink MentionSink) *Handler {
	h.mentions = sink
	return h
}

// WithPersonNames lets a reviewer the server picks carry a name, not just an
// address. Without it they show by address.
func (h *Handler) WithPersonNames(name func(ctx context.Context, email string) string) *Handler {
	h.personName = name
	return h
}

// TeamLookup names the people of the caller's own units, lower-cased — the
// "My team" lens (auth.InMyUnit). users.Handler.TeamEmails, shared with the
// dashboard so both lenses answer alike.
type TeamLookup func(ctx context.Context, c *httpx.Claims) ([]string, error)

// WithTeam attaches the lookup behind GET /tasks?lens=team.
func (h *Handler) WithTeam(team TeamLookup) *Handler {
	h.team = team
	return h
}

// UnitSearcher finds the units whose name contains a term, case-insensitively.
// Optional on the OrgTree: without it a search doesn't reach unit names.
type UnitSearcher interface {
	UnitsNamed(term string) []string
}

// WithOrgTree attaches the org structure used to scope list reads.
func (h *Handler) WithOrgTree(org OrgTree) *Handler {
	h.org = org
	return h
}

// ProjectRef is what a task needs to know about the project it joins: the
// department and the people who lead it.
type ProjectRef struct {
	UnitID      string
	Responsible []Person
	Visibility  string // copied onto its tasks as ProjectVisibility
	// Zone is the project's own access surface. Its closed flag and circle are
	// copied onto its tasks too.
	Zone auth.ProjectZone
}

// Access is what a task copies from this project.
func (p ProjectRef) Access() ProjectAccess {
	return ProjectAccess{Visibility: p.Visibility, Restricted: p.Zone.Restricted, People: p.Zone.Circle(), Leads: p.Zone.Leads()}
}

// ProjectSource resolves a project id for the task handler. The projects
// package imports this one, so the adapter lives in cmd/api.
type ProjectSource interface {
	// ProjectRef returns ErrNotFound for an unknown id.
	ProjectRef(ctx context.Context, id string) (ProjectRef, error)
}

// WithProjects lets task create and patch check and inherit from the
// project a task is filed under.
func (h *Handler) WithProjects(ps ProjectSource) *Handler {
	h.projects = ps
	return h
}

// CanAddToProject reports whether the caller may file a task under a project:
// an admin, whoever leads it, anyone in its circle, or a chief. Not just any
// chief for a closed project: only one in its circle.
//
// Its own people are here because a project is their department: they work on
// one thing across however many of the real ones, and the work between them is
// theirs to hand out (AssignableInProject).
func CanAddToProject(c *httpx.Claims, p ProjectRef) bool {
	if c == nil {
		return false
	}
	if auth.CanLeadProject(c, p.Zone) || auth.InProjectCircle(c, p.Zone) {
		return true
	}
	return auth.IsChief(c) && (!p.Zone.Restricted || auth.CanViewProject(c, p.Zone))
}

// DefaultUnit is the unit new work lands in when nobody chose one: the first
// of `people` placed in the structure — the unit a chief heads, else the unit
// of their post — and failing that the author's own unit.
func DefaultUnit(org UnitLookup, author string, people []Person) string {
	if org == nil {
		return ""
	}
	for _, p := range people {
		if unit := headedUnit(org, p.Email); unit != "" {
			return unit
		}
		if unit := org.UnitOfEmail(p.Email); unit != "" {
			return unit
		}
	}
	if author != "" {
		return org.UnitOfEmail(author)
	}
	return ""
}

// lookup is h.org as a UnitLookup, nil when no structure is attached.
func (h *Handler) lookup() UnitLookup {
	if h.org == nil {
		return nil
	}
	return h.org
}

// unitForNewTask decides which org unit owns a newly created task.
//
// The first responsible person's department, falling back to the creator's.
// That matches how work is actually delegated — you hand a task to someone,
// and it becomes their team's — and it means the routing is right without the
// creator having to think about org structure.
//
// Empty is a valid answer: with no tree, or an assignee who isn't in it, the
// task stays unrouted and is visible only to the people attached to it. That
// fails closed, and the role-migration backfill can route it later.
func (h *Handler) unitForNewTask(c *httpx.Claims, req createReq) string {
	if unit := strings.TrimSpace(req.UnitID); unit != "" {
		return unit // chosen in the form (CanRouteTo), or the project's
	}
	// From someone who runs nothing, another unit's chief among the
	// assignees makes it a request into that unit, whoever comes first.
	if unit := requestUnit(c, h.lookup(), req.Responsible); unit != "" {
		return unit
	}
	// Work put on a chief belongs to the unit they run, so that chief
	// manages it — not to wherever their own post happens to sit.
	author := ""
	if c != nil {
		author = c.Email
	}
	return DefaultUnit(h.lookup(), author, req.Responsible)
}

// UnitLookup answers "which department is this person in". Satisfied by the
// org resolver, and by both packages' OrgTree.
type UnitLookup interface {
	UnitOfEmail(email string) string
}

// HeadLookup is the optional half of an org lookup that knows who heads what.
// The org resolver has it; lookups without it place no chiefs, so the
// chief-to-chief hand-off below simply does not apply through them.
type HeadLookup interface {
	// HeadedUnitOfEmail is the unit the person heads; empty for a non-chief.
	HeadedUnitOfEmail(email string) string
}

// UnitChecker is the optional half of an org lookup that can tell a real unit
// from a typo. Lookups without it accept any non-empty id.
type UnitChecker interface {
	HasUnit(unitID string) bool
}

func headedUnit(org UnitLookup, email string) string {
	if hl, ok := org.(HeadLookup); ok {
		return hl.HeadedUnitOfEmail(email)
	}
	return ""
}

func unitKnown(org UnitLookup, unitID string) bool {
	if unitID == "" {
		return false
	}
	if uc, ok := org.(UnitChecker); ok {
		return uc.HasUnit(unitID)
	}
	return true
}

// CanRouteTo reports whether the caller may file a task under unitID: what
// auth.CanAssignTask allows (an admin, a chief over the unit), and besides
// that any chief to any existing unit — a chief hands work to another
// department, whose chief then runs it.
func CanRouteTo(c *httpx.Claims, org UnitLookup, unitID string) bool {
	if auth.CanAssignTask(c, unitID) {
		return true
	}
	return auth.IsChief(c) && unitKnown(org, unitID)
}

// handOffUnit is where a reassignment moves the task when the caller names no
// unit: the unit of the first newly added chief who runs a unit outside the
// caller's reach — the work is handed to their department. Empty when the
// caller is not a chief or nobody like that was added. Reassigning existing
// work across units stays a chief's move; filing a new request is anyone's
// (requestUnit).
func handOffUnit(c *httpx.Claims, org UnitLookup, next, prev []Person) string {
	if !auth.IsChief(c) {
		return ""
	}
	return chiefUnitOutside(c, org, next, prev)
}

// requestUnit is where a new task from someone who runs nothing goes when it
// names another unit's chief: into that unit, as a request the chief hands
// on (the event manager asks the design lead, not the head of marketing).
// Chiefs and admins keep the ordinary routing (DefaultUnit), so a chief's
// joint task with a peer stays in the unit they head.
func requestUnit(c *httpx.Claims, org UnitLookup, people []Person) string {
	if c == nil || auth.IsChief(c) || auth.IsSystemAdmin(c) {
		return ""
	}
	return chiefUnitOutside(c, org, people, nil)
}

// chiefUnitOutside is the unit of the first person in next, not already in
// prev and not the caller, who heads a unit outside the caller's scope.
func chiefUnitOutside(c *httpx.Claims, org UnitLookup, next, prev []Person) string {
	for _, p := range next {
		if isAmong(p.Email, prev) || (c.Email != "" && strings.EqualFold(p.Email, c.Email)) {
			continue
		}
		if u := headedUnit(org, p.Email); u != "" && !auth.InScope(c, u) {
			return u
		}
	}
	return ""
}

// Assignable reports whether the caller may put work on every person in
// `next`. Anyone may assign themselves, a colleague from their own department
// (any підрозділ of it — a team lead's reach for handing work out), or
// the chief of any unit (a request into that unit — see requestUnit). Anyone
// else takes auth.CanAssignTask against that person's unit — an admin
// anywhere, a chief inside the units they head. People
// already on the work (`prev`) are not re-checked, so an edit still goes
// through after a re-org moved an assignee out of the caller's scope. A nil
// org places nobody, so only admins may assign others.
//
// The rule for everything but a task's own doers: a project's responsible, a
// task's owner, the recurring specs (AssignableRoutine). A task itself is put
// on anyone (AssignableTask) — the person accepts it or not.
func Assignable(c *httpx.Claims, org UnitLookup, next, prev []Person) bool {
	return assignable(c, org, next, prev, true, nil)
}

// AssignableTask reports whether the caller may name every person in `next`
// as responsible for a task: anyone may put a task on anyone placed in the org
// structure, whatever their department. That is safe because the work is not
// theirs until they accept it (acceptance.go) — they can send it back, with
// "not mine" among the reasons — and it is filed under their unit
// (unitForNewTask), so their own chief manages it.
//
// Someone the structure doesn't place (no 1C post, an inactive account) is
// still taken only through the narrower rule — an admin, or the project the
// work sits in: one member of its circle (auth.ProjectZone.Circle, carried on
// the task as ProjectPeople) may put work on another, the caller being in it
// too. A closed project additionally keeps out anyone beyond its circle, which
// create and patch check on their own.
func AssignableTask(c *httpx.Claims, org UnitLookup, next, prev []Person, circle []string) bool {
	var rest []Person
	for _, p := range next {
		if !placed(org, p.Email) {
			rest = append(rest, p)
		}
	}
	return assignable(c, org, rest, prev, true, circle)
}

// placed reports whether the org structure knows the person: a post, or a unit
// they head.
func placed(org UnitLookup, email string) bool {
	if org == nil || strings.TrimSpace(email) == "" {
		return false
	}
	return org.UnitOfEmail(email) != "" || headedUnit(org, email) != ""
}

// AssignableRoutine is Assignable for recurring specs: a routine files work
// on its schedule, every day or week, so only a chief may point one at
// another unit's chief — one request is not a standing order.
func AssignableRoutine(c *httpx.Claims, org UnitLookup, next, prev []Person) bool {
	return assignable(c, org, next, prev, auth.IsChief(c), nil)
}

func assignable(c *httpx.Claims, org UnitLookup, next, prev []Person, toChiefs bool, circle []string) bool {
	inCircle := c != nil && c.Email != "" && isAmongEmails(c.Email, circle)
	for _, p := range next {
		if c != nil && c.Email != "" && strings.EqualFold(p.Email, c.Email) {
			continue
		}
		if isAmong(p.Email, prev) {
			continue
		}
		if inCircle && isAmongEmails(p.Email, circle) {
			continue
		}
		unit := ""
		if org != nil {
			unit = org.UnitOfEmail(p.Email)
		}
		if auth.CanAssignTask(c, unit) || auth.InDepartment(c, unit) {
			continue
		}
		if toChiefs && headedUnit(org, p.Email) != "" {
			continue
		}
		return false
	}
	return true
}

// chiefEmailFor names the chief accountable for a task's unit, or "" when there
// isn't one (no tree wired, unrouted work, a headless chain, or a head with no
// account). Nil-safe so handlers can call it unconditionally.
func (h *Handler) chiefEmailFor(t Task) string {
	// A restricted task's chief is not in its audience (auth.TaskZone).
	if h.org == nil || t.Closed() {
		return ""
	}
	return h.org.ChiefEmailForUnit(t.UnitID)
}

// resolveMacro looks up the owner role of a macro via the injected
// resolver, or returns "" when the resolver is nil or the macro is empty.
// Used to populate Task.OwnerMacroRole on create and unpack.
func (h *Handler) resolveMacro(ctx context.Context, macro string) string {
	if h.macros == nil || macro == "" {
		return ""
	}
	return h.macros.OwnerOf(ctx, macro)
}

// Zone is the auth.TaskZone of t, for permission checks outside this
// package — one projection, so no caller can drop a field (files used to
// build its own without participants, watchers or unit).
func Zone(t Task) auth.TaskZone { return taskZone(t) }

// visibilityUnlessRestricted keeps a visibility level only on an open task: a
// restricted one is read by its audience alone, so a level stored on it would
// be a setting that does nothing.
func visibilityUnlessRestricted(level string, restricted bool) string {
	if restricted {
		return ""
	}
	return level
}

// CanComment reports whether the caller may comment on the task, and edit or
// delete their own comments: auth.CanCommentTask's rule — the audience, plus
// any chief who can read it — with reading as CanView decides it.
func CanComment(c *httpx.Claims, t Task) bool {
	return auth.InTaskAudience(c, taskZone(t)) || (auth.IsChief(c) && CanView(c, t))
}

// CanAccept reports whether the caller may accept the task or send it back:
// it waits for them (auth.CanAcceptTask).
func CanAccept(c *httpx.Claims, t Task) bool { return auth.CanAcceptTask(c, taskZone(t)) }

// CanDiscuss reports whether the caller may give kudos or raise an
// escalation: its audience (auth.InTaskAudience). Reading it through a
// visibility level is not enough.
func CanDiscuss(c *httpx.Claims, t Task) bool { return auth.InTaskAudience(c, taskZone(t)) }

// doerUnits is the org lookup taskZone places the people doing a task with
// (auth.TaskZone.ResponsibleUnits). One per process, set at start (UseOrg):
// taskZone is called from every package that checks a task right, most of
// them without a handler at hand. Unset, nobody is placed — the chief over
// the task's own unit is still found through UnitID.
var doerUnits atomic.Pointer[UnitLookup]

// UseOrg sets the lookup taskZone places the people doing a task with and,
// when it is a whole OrgTree, the tree CanView decides company-wide reading by.
func UseOrg(org UnitLookup) {
	if org == nil {
		doerUnits.Store(nil)
		viewTree.Store(nil)
		return
	}
	doerUnits.Store(&org)
	if t, ok := org.(OrgTree); ok {
		viewTree.Store(&t)
	} else {
		viewTree.Store(nil)
	}
}

// responsibleUnits is the units the posts of the people doing t sit in,
// de-duplicated, derived per check from the tree and never stored.
func responsibleUnits(t Task) []string {
	p := doerUnits.Load()
	if p == nil || len(t.Responsible) == 0 {
		return nil
	}
	var out []string
	for _, r := range t.Responsible {
		if u := (*p).UnitOfEmail(r.Email); u != "" && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

// taskZone snapshots a task into the auth.TaskZone shape so permission
// helpers can evaluate it without importing tasks.
func taskZone(t Task) auth.TaskZone {
	return auth.TaskZone{
		ResponsibleUnits: responsibleUnits(t),
		CreatedBy:        t.CreatedBy,
		OwnerEmail:       t.OwnerEmail,
		Responsible:      emails(t.Responsible),
		Participants:     emails(t.Participants),
		Watchers:         emails(t.Watchers),
		Reviewer:         reviewerEmail(t),
		UnderWay:         t.Status == StatusInProgress || t.Status == StatusBlocked || t.Status == StatusAwaitingReview,
		Draft:            t.Status == StatusDraft,
		Pending:          t.Status == StatusAwaitingAcceptance,
		PendingAcceptors: t.PendingAcceptors(),
		Finished:         t.Status == StatusClosed || t.Status == StatusArchived,
		UnitID:           t.UnitID,
		Restricted:       t.Restricted,
		Visibility:       auth.EffectiveVisibility(t.Visibility, t.ProjectVisibility, t.LinkedProjectID != ""),

		ProjectRestricted: t.ProjectRestricted,
		ProjectPeople:     t.ProjectPeople,
		ProjectLeads:      t.ProjectLeads,
		ParentLeads:       t.ParentLeads,
	}
}

// reviewerEmail is the task's reviewer address, "" when nobody reviews it.
func reviewerEmail(t Task) string {
	if t.Reviewer == nil {
		return ""
	}
	return t.Reviewer.Email
}

func emails(ps []Person) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		if p.Email != "" {
			out = append(out, p.Email)
		}
	}
	return out
}

// broadcast is for payloads that carry no task content (ids, reload hints).
func (h *Handler) broadcast(typ string, payload any) {
	if h.bus != nil {
		h.bus.Broadcast(typ, payload)
	}
}

// broadcastTask pushes a task only to the sockets of people who may read it
// (CanView) — the realtime twin of GET /tasks/{id}.
func (h *Handler) broadcastTask(typ string, t Task) {
	if h.bus != nil {
		h.bus.BroadcastWhere(typ, t, func(c *httpx.Claims) bool { return CanView(c, t) })
	}
}
