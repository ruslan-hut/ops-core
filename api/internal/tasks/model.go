package tasks

import "time"

// Field names mirror the legacy MVP task shape (see exploration report: gen_ops.py:343-403).
// DB uses snake_case; JSON exposes camelCase for Angular.

type Task struct {
	ID              string `bson:"_id"               json:"id"`
	Title           string `bson:"title"             json:"title"`
	Why             string `bson:"why"               json:"why"`
	SuccessCriteria string `bson:"success_criteria"  json:"successCriteria"`
	Description     string `bson:"description"       json:"description,omitempty"`

	Status   string `bson:"status"   json:"status"`
	Priority string `bson:"priority" json:"priority"`

	Deadline *time.Time `bson:"deadline"  json:"deadline,omitempty"`
	// StartDate marks when work on the task should begin. Optional —
	// most tasks have a deadline only. Surfaced on the calendar so a
	// task with both dates renders as a range.
	StartDate *time.Time `bson:"start_date,omitempty" json:"startDate,omitempty"`
	// OriginalDeadline is the deadline at task-creation time, frozen
	// for the lifetime of the task. The Patch handler refuses any
	// attempt to update it. Lets analytics answer "how often do we
	// slip from our first commitment" without re-deriving from the
	// history slice every time.
	OriginalDeadline *time.Time `bson:"original_deadline,omitempty" json:"originalDeadline,omitempty"`
	KPIBonus         float64    `bson:"kpi_bonus" json:"kpiBonus,omitempty"`

	ProcessName  string `bson:"process_name"  json:"processName,omitempty"`
	ProcessMacro string `bson:"process_macro" json:"processMacro,omitempty"`
	// Subprocess — third tier of the responsibility-map cascade.
	// Optional (most tasks won't have one); validated server-side
	// against the parent process's Subprocesses[] only when both
	// process + subprocess are set. Stored as the raw label so the
	// task is readable without re-joining the map.
	Subprocess string `bson:"subprocess,omitempty" json:"subprocess,omitempty"`
	// OwnerMacroRole is the resolved owner of the task's processMacro at
	// the time the task was created or unpacked, looked up against the
	// responsibility map. Persisted so the permission path doesn't need a
	// per-request map lookup. Empty when processMacro is unset or the
	// macro isn't in the map.
	OwnerMacroRole string `bson:"owner_macro_role,omitempty" json:"ownerMacroRole,omitempty"`
	// UnitID is the org unit (department or position) that owns this work,
	// as pushed from 1C. It superseded the `owner_role` code, which named a
	// *function* where this names a place in the actual org chart — which is
	// what the visibility rules need. That field is gone from this struct:
	// the role-migration apply step still reads it off raw documents to
	// derive UnitID for pre-migration rows, but nothing else does, and
	// leaving it writable meant new tasks could carry a code no reader
	// consults.
	//
	// Backfilled for existing tasks by the role-migration apply step and
	// snapshotted at create time thereafter — a real decision about who
	// owns the work, not derived state, which is why it's stored here while
	// the org tree itself derives everything in memory.
	UnitID     string `bson:"unit_id,omitempty" json:"unitId,omitempty"`
	OwnerEmail string `bson:"owner_email"       json:"ownerEmail,omitempty"`

	Responsible []Person `bson:"responsible" json:"responsible"`
	// Participants — additional people who should see the task and
	// receive @mentions and "added/removed" notifications, but NOT
	// every field-change notification (per Stage-1 spec 2.5: change
	// fan-out goes only to Responsible). Permissions for edit / close
	// are unchanged: see auth.CanManageTask and auth.CanProgressTask.
	// Participants are slightly elevated watchers — visibility rights, but no
	// authority.
	Participants []Person `bson:"participants" json:"participants"`
	Watchers     []Person `bson:"watchers"    json:"watchers"`
	// Reviewer signs the finished work off. With one set, finishing sends
	// the task to awaiting_review and only the reviewer (or an admin)
	// closes it; with none, the doer closes it straight from work. Chosen
	// by the author; defaults to the author, except on ops tasks. Never
	// omitted from the document — null means "no review" — so the boot
	// backfill (mongox.MigrateTaskReviewer) can tell a task it hasn't
	// reached from one whose reviewer was cleared.
	Reviewer *Person `bson:"reviewer" json:"reviewer"`

	// Restricted hides the task from everyone not attached to it except
	// system admins: no department, chief-scope or root-head visibility, no
	// chief notifications, no company reports (auth.TaskZone.Restricted,
	// Visibility). Set at create; only the creator or an admin may change it.
	Restricted bool `bson:"restricted,omitempty" json:"restricted,omitempty"`
	// Visibility lets more people read the task than its unit rule does:
	// "chiefs" (every chief) or "all" (everyone); empty is the unit rule
	// alone. Read access only, ignored while Restricted. Only the creator or
	// an admin may change it.
	Visibility string `bson:"visibility,omitempty" json:"visibility,omitempty"`
	// ProjectVisibility copies the linked project's Visibility so the view
	// rule needs no project lookup. Written whenever the link or the
	// project's level changes; never set directly.
	ProjectVisibility string `bson:"project_visibility,omitempty" json:"projectVisibility,omitempty"`
	// ProjectRestricted / ProjectPeople copy the linked project's closed flag
	// and circle, for the same reason: the view gate and the list filter run
	// off this document alone (auth.TaskZone). Kept in step by Repo.SetProjectAccess.
	ProjectRestricted bool     `bson:"project_restricted,omitempty" json:"projectRestricted,omitempty"`
	ProjectPeople     []string `bson:"project_people,omitempty"     json:"projectPeople,omitempty"`
	// ProjectLeads copies who leads the project (auth.ProjectZone.Leads): they
	// have the rights of the responsible here, without being named on the task.
	ProjectLeads []string `bson:"project_leads,omitempty" json:"projectLeads,omitempty"`

	// ParentLeads copies who holds the task this one is a part of — its
	// responsible, or its author when nobody is responsible. They have the
	// rights of the responsible here, exactly as a project's leads do over
	// the project's tasks and for the same reason: a part is subordinate to
	// its job, so whoever holds the job plans it, and the gate must run off
	// this document alone (auth.TaskZone). Empty for a task that is nobody's
	// part. Kept in step by Repo.SetParentLeads.
	ParentLeads []string `bson:"parent_leads,omitempty" json:"parentLeads,omitempty"`

	IsUnpacked    bool   `bson:"is_unpacked"    json:"isUnpacked"`
	HowTo         string `bson:"how_to"         json:"howTo,omitempty"`
	Resources     string `bson:"resources"      json:"resources,omitempty"`
	ReportTo      string `bson:"report_to"      json:"reportTo,omitempty"`
	BlockedReason string `bson:"blocked_reason" json:"blockedReason,omitempty"`

	// SnoozedUntil defers the task's claim on attention until that moment.
	// A snoozed task drops out of the Today buckets and carries a sleeping
	// mark wherever it is listed, and when the time comes SnoozeSweeper
	// clears the field and writes a snooze_due inbox row to the people on
	// it — which is the whole point: the date is a reminder, not a filter.
	//
	// It is deliberately neither a status nor a deadline. A status would
	// have to be mutually exclusive with blocked and awaiting_review, and
	// "come back to this on Saturday" is a sensible thing to say in either;
	// a deadline is a commitment to the company, while this is a note to
	// oneself and moves the escalation ladder not one bit (Deadline still
	// drives EscalationSweeper and the inbox deadline rows while the task
	// sleeps — a task cannot be snoozed out of being late).
	//
	// Nil on a task nobody deferred.
	SnoozedUntil *time.Time `bson:"snoozed_until,omitempty" json:"snoozedUntil,omitempty"`
	// SnoozeWokeAt is when SnoozeSweeper found the snooze had run out — the
	// dedupe stamp that keeps the reminder from firing twice, and the mark
	// that says the task is waiting to be picked back up.
	//
	// The sweeper stamps rather than clears on purpose. A snooze that
	// emptied itself would leave the woken task exactly where it was before
	// anyone deferred it — invisible, if it has no deadline — and the
	// reminder would live only in the inbox, one dismissal away from being
	// lost. Stamped, the task sits in Today's "came back" bucket until
	// somebody answers it: picks it up (wake), or puts it off again
	// (snooze), either of which clears the stamp. A reminder nobody can
	// drop by not looking is the whole point.
	SnoozeWokeAt *time.Time `bson:"snooze_woke_at,omitempty" json:"snoozeWokeAt,omitempty"`
	// SnoozeReason is what to come back and do, written by whoever deferred
	// the task. Optional — a one-click "until tomorrow" shouldn't demand
	// prose — but it is what the wake-up row carries, so the UI asks for it.
	SnoozeReason string `bson:"snooze_reason,omitempty" json:"snoozeReason,omitempty"`
	// SnoozedBy is who put it to sleep. They hear about the wake-up along
	// with the responsible, which is what makes a chief deferring somebody
	// else's task honest: it comes back to them too.
	SnoozedBy string `bson:"snoozed_by,omitempty" json:"snoozedBy,omitempty"`
	// SnoozeLog is the append-only record of every deferral, cancellation
	// and wake-up. Its own log rather than rows in History for the same
	// reason DeadlineChanges is: History is the status-move record, and a
	// snooze moves no status — a row there would have to claim from == to,
	// which is already how a changed blocked-reason reads.
	SnoozeLog []SnoozeEvent `bson:"snooze_log,omitempty" json:"snoozeLog,omitempty"`

	NotionURL string `bson:"notion_url" json:"notionUrl,omitempty"`
	// DeletedAt / DeletedBy mark a soft-deleted task. Delete is a soft
	// op (COO spec): the task moves to `archived` and these stamps record
	// who removed it and when, so the archive can distinguish a
	// deletion from an ordinary archival. Nil on live tasks.
	DeletedAt *time.Time `bson:"deleted_at,omitempty" json:"deletedAt,omitempty"`
	DeletedBy string     `bson:"deleted_by,omitempty" json:"deletedBy,omitempty"`

	Steps    []Step    `bson:"steps"       json:"steps"`
	Checkins []Checkin `bson:"checkins"    json:"checkins"`

	// TimeEntries is the log of work recorded against this task — one
	// row per stopwatch span or hand-entered amount. Inline on the task
	// for the same reason checkins and escalations are: an entry has no
	// life outside its task, and the whole log travels with the document.
	TimeEntries []TimeEntry `bson:"time_entries,omitempty" json:"timeEntries,omitempty"`
	// TimeTimers holds the stopwatches currently running on this task,
	// at most one per person (several people may work the same task at
	// once). A timer is not an entry: nothing is recorded until it stops.
	TimeTimers []TimeTimer `bson:"time_timers,omitempty" json:"timeTimers,omitempty"`
	// TimeSpentMinutes is the running total of TimeEntries, maintained
	// with $inc on every append/remove. Denormalised so a list read or a
	// report never has to sum the array — the same reason
	// MissedDeadlineCount is a counter rather than a scan of History.
	TimeSpentMinutes int `bson:"time_spent_minutes,omitempty" json:"timeSpentMinutes,omitempty"`

	Escalations []Escalation  `bson:"escalations" json:"escalations"`
	Comments    []Comment     `bson:"comments"    json:"comments"`
	History     []HistoryItem `bson:"history"     json:"history"`

	// DeadlineRequests is the append-only log of "I need more time" asks and
	// the decisions on them. At most one may be pending at a time.
	DeadlineRequests []DeadlineRequest `bson:"deadline_requests,omitempty" json:"deadlineRequests,omitempty"`

	// Acceptance is the append-only log of the author handing the task over and
	// the people named on it taking it or sending it back (acceptance.go).
	// Empty on tasks that never needed it.
	Acceptance []AcceptanceEvent `bson:"acceptance,omitempty" json:"acceptance,omitempty"`
	// AcceptanceReturns counts the times the task was sent back to its author,
	// maintained with $inc so analytics need not scan the log.
	AcceptanceReturns int `bson:"acceptance_returns,omitempty" json:"acceptanceReturns,omitempty"`
	// AcceptedAt is when the last person named on it accepted the task.
	AcceptedAt *time.Time `bson:"accepted_at,omitempty" json:"acceptedAt,omitempty"`

	// DeadlineChanges is the append-only log of every time the deadline
	// moved after creation, whichever path moved it (an edit, an approved
	// request, an escalation resolved with a new date). OriginalDeadline is
	// the first commitment; this is how it got from there to Deadline.
	DeadlineChanges []DeadlineChange `bson:"deadline_changes,omitempty" json:"deadlineChanges,omitempty"`

	// PeopleChanges is the append-only log of every edit of who is on the
	// task — responsible, reviewer, participants — after creation: who did it,
	// when, and who was added and taken off. Acceptance has its own log.
	PeopleChanges []PeopleChange `bson:"people_changes,omitempty" json:"peopleChanges,omitempty"`

	// FieldChanges is the append-only log of every edit of what the task says
	// — title, description, why, success criteria, priority, start date,
	// tags, project, unit, BP — after creation (field_log.go). The deadline
	// and the people have their own logs.
	FieldChanges []FieldChange `bson:"field_changes,omitempty" json:"fieldChanges,omitempty"`

	// Checkpoints break a long task into intermediate dates the team commits
	// to. Required at unpack time when the task spans more than a week — see
	// the unpack handler. Optional otherwise.
	Checkpoints []Checkpoint `bson:"checkpoints" json:"checkpoints,omitempty"`

	// Free-text tags. No backfill / no validation list — they're a flexible
	// filter dimension, not a taxonomy.
	Tags []string `bson:"tags" json:"tags,omitempty"`

	// TargetMetrics — zero or more explicit numeric goals so
	// SuccessCriteria stops being a prose dump like "increase sales by
	// 15%". Optional; when set, analytics can aggregate "% of tasks
	// without a measurable target". Multi-KPI is COO-spec; legacy single
	// `target_metric` documents are lifted into this array at boot by
	// mongox.MigrateTargetMetrics.
	TargetMetrics []TargetMetric `bson:"target_metrics,omitempty" json:"targetMetrics,omitempty"`

	// Kudos is the praise feed (Phase L3). Anyone authenticated can append a
	// kudos entry; they fan out via Telegram to responsible[] + creator. The
	// list is append-only — there's no edit/delete endpoint by design (a
	// public "thank you" you can't take back).
	Kudos []Kudos `bson:"kudos,omitempty" json:"kudos,omitempty"`

	// LearningNote is the optional "what did this teach us" capture set when
	// the task is closed (Phase L3). Surfaced on the dashboard as a feed of
	// recent lessons.
	LearningNote string `bson:"learning_note,omitempty" json:"learningNote,omitempty"`

	// LinkedBpID points at the business process this task instantiates (when
	// the team converted a one-off into a repeatable BP). Backend exposes the
	// reverse via GET /bp/{id}/tasks.
	LinkedBpID string `bson:"linked_bp_id"  json:"linkedBpId,omitempty"`

	// ParentID points at the task this one is a subtask of. Empty for
	// top-level tasks. The depth is unbounded (n-level), but the
	// validator rejects cycles at create+patch time so we can never
	// loop while walking the hierarchy. Subtasks share the same
	// permission model as their parent — visibility, edit, and close
	// rights are independent per task; the parent reference is only a
	// hierarchy hint, not an authority chain.
	ParentID string `bson:"parent_id,omitempty" json:"parentId,omitempty"`
	// LinkedRunID / StepID tie a task to the PlaybookRun and PlaybookStep that
	// created it. Empty for tasks that were not created from a playbook.
	LinkedRunID string `bson:"linked_run_id" json:"linkedRunId,omitempty"`
	StepID      string `bson:"step_id"       json:"stepId,omitempty"`

	// LinkedProjectID groups the task under a user-built Project (the
	// manual playbook-run). Optional and orthogonal to LinkedRunID — a
	// task could in principle be both, but the typical case is one or
	// neither. Cleared when the project is deleted via
	// projects.Handler.Delete → tasks.Repo.ClearProjectID.
	LinkedProjectID string `bson:"linked_project_id,omitempty" json:"linkedProjectId,omitempty"`

	// Color marks the task with one of the palette colours (Colors) so a
	// board or a list can be read by eye. It applies only while the task
	// belongs to no project: in a project the project's colour wins, because
	// the point of the mark is "these cards are one body of work" and a task
	// opting out of its project's colour would say the opposite. The value
	// survives being filed into a project and comes back when the task leaves
	// it. Empty is unmarked.
	Color string `bson:"color,omitempty" json:"color,omitempty"`

	// WikiLinks points the task at /wiki documentation: "article:<slug>"
	// for a handbook article, "doc:<DC…>" for a portal document. Refs only
	// — titles are resolved client-side, so a renamed document or a
	// language switch never leaves a stale label behind. A ref whose
	// target was removed renders as unresolved rather than being pruned.
	WikiLinks []string `bson:"wiki_links,omitempty" json:"wikiLinks,omitempty"`

	// DependsOn lists task IDs this task is gated on (Finish-to-Start).
	// The status-move handler rejects `ready → in_progress` while any
	// listed dep is not in done|archived. Missing IDs (deleted tasks)
	// count as satisfied — referencing a vanished task shouldn't lock
	// the dependent forever. Server validates the list at write time:
	// no self-reference, no cycles, deduped, and every id must resolve
	// to an existing task at the moment of write.
	DependsOn []string `bson:"depends_on,omitempty" json:"dependsOn,omitempty"`

	// MissedDeadlineCount is incremented by the auto-escalation sweeper each
	// time the task's current Deadline passes without the task reaching done /
	// archived. The level of the auto-escalation it spawns mirrors this count
	// (clamped to 3). After a manual L1/L2 resolve sets a new deadline, the
	// sweeper picks up the next miss against that fresh deadline.
	MissedDeadlineCount int        `bson:"missed_deadline_count" json:"missedDeadlineCount,omitempty"`
	LastMissedAt        *time.Time `bson:"last_missed_at"        json:"lastMissedAt,omitempty"`

	// ReviewRequestedAt is when the work was last handed in for review (moved
	// into awaiting_review). It starts the reviewer's grace (ReviewDueAt) and
	// says how much time the doer had left, which a return gives back
	// (DeadlineAfterReturn). Backfilled from History for tasks already in review.
	ReviewRequestedAt *time.Time `bson:"review_requested_at,omitempty" json:"reviewRequestedAt,omitempty"`
	// ReviewMissedAt is when the sweeper escalated a review that waited past
	// ReviewDueAt — one escalation per hand-in: it fires again only for a review
	// requested after it. MissedDeadlineCount is the doer's and stays as it is.
	ReviewMissedAt *time.Time `bson:"review_missed_at,omitempty" json:"reviewMissedAt,omitempty"`

	// Dedupe stamps for the cron notification suite. Each is set the moment
	// the corresponding DM goes out so the next sweep doesn't re-DM the same
	// task again until the underlying state changes.
	NotifiedNoCheckinAt *time.Time `bson:"notified_no_checkin_at" json:"notifiedNoCheckinAt,omitempty"`

	// Inbox-specific dedupe stamps — separate from the Telegram
	// ones above so a flapping Telegram sweep doesn't accidentally
	// swallow an inbox row (and vice versa). InboxDeadlineSoonAt
	// fires once when the task is within 24h of its deadline;
	// InboxDeadlinePassedAt fires once when the deadline crosses
	// into the past with the task still not done.
	InboxDeadlineSoonAt   *time.Time `bson:"inbox_deadline_soon_at"   json:"inboxDeadlineSoonAt,omitempty"`
	InboxDeadlinePassedAt *time.Time `bson:"inbox_deadline_passed_at" json:"inboxDeadlinePassedAt,omitempty"`

	RecurringID string    `bson:"recurring_id" json:"recurringId,omitempty"`
	CreatedBy   string    `bson:"created_by"   json:"createdBy"`
	CreatedAt   time.Time `bson:"created_at"   json:"createdAt"`
	UpdatedAt   time.Time `bson:"updated_at"   json:"updatedAt"`
}

type Person struct {
	Email string `bson:"email" json:"email"`
	Name  string `bson:"name"  json:"name"`
}

// TargetMetric is an optional quantitative goal attached to a task — replaces
// prose like "increase sales by 15%" with three structured fields. The server
// only enforces shape (non-empty Name); analytics interprets the numbers.
type TargetMetric struct {
	Name  string  `bson:"name"  json:"name"`
	Value float64 `bson:"value" json:"value"`
	Unit  string  `bson:"unit"  json:"unit"`
}

type Step struct {
	ID     string     `bson:"id"       json:"id"`
	Title  string     `bson:"title"    json:"title"`
	Done   bool       `bson:"done"     json:"done"`
	DoneBy string     `bson:"done_by"  json:"doneBy,omitempty"`
	DoneAt *time.Time `bson:"done_at"  json:"doneAt,omitempty"`
}

type Checkin struct {
	ID       string    `bson:"id"        json:"id"`
	Author   string    `bson:"author"    json:"author"`
	Name     string    `bson:"name"      json:"name"`
	Progress string    `bson:"progress"  json:"progress"`
	Metric   string    `bson:"metric"    json:"metric,omitempty"`
	Blockers string    `bson:"blockers"  json:"blockers,omitempty"`
	NextStep string    `bson:"next_step" json:"nextStep"`
	At       time.Time `bson:"at"        json:"at"`
}

// TimeEntry is one recorded span of work on a task.
//
// Two ways in, one shape out: a stopwatch that was started and stopped
// (Source == TimeSourceTimer, StartedAt/EndedAt set), or an amount typed in
// after the fact (Source == TimeSourceManual, bounds nil). Keeping both in one
// array means every consumer — the panel, a report, analytics — sums one list
// and doesn't care how the number was arrived at.
type TimeEntry struct {
	ID     string `bson:"id"     json:"id"`
	Author string `bson:"author" json:"author"`
	Name   string `bson:"name"   json:"name"`
	// Minutes is always > 0. A timer stopped after a few seconds rounds
	// up to 1 rather than recording nothing.
	Minutes int    `bson:"minutes" json:"minutes"`
	Comment string `bson:"comment" json:"comment,omitempty"`
	Source  string `bson:"source"  json:"source"`
	// StartedAt / EndedAt are the wall-clock bounds of a timer span, nil
	// for a manual entry. StartedAt is also accepted on a manual entry so
	// "3 hours, last Tuesday" can be back-dated; EndedAt stays nil there
	// because a hand-entered amount has a duration, not an end.
	StartedAt *time.Time `bson:"started_at,omitempty" json:"startedAt,omitempty"`
	EndedAt   *time.Time `bson:"ended_at,omitempty"   json:"endedAt,omitempty"`
	// At is when the row was written — the ordering key for the log.
	At time.Time `bson:"at" json:"at"`
	// AutoStopped says the server stopped the clock, not its owner — the
	// reason, TimerStopEndOfDay. The span then ends at the end of the working
	// day, not when the server got to it.
	AutoStopped string `bson:"auto_stopped,omitempty" json:"autoStopped,omitempty"`
	// Truncated says the span ran past the cap on a timer entry and Minutes
	// is the cap; MeasuredMinutes is what the clock actually measured.
	Truncated       bool `bson:"truncated,omitempty"        json:"truncated,omitempty"`
	MeasuredMinutes int  `bson:"measured_minutes,omitempty" json:"measuredMinutes,omitempty"`
}

// Why the server stopped a clock (TimeEntry.AutoStopped).
const TimerStopEndOfDay = "end_of_day"

// TimeTimer is a stopwatch running right now. It carries no duration: the
// elapsed time is computed at stop, so a client that never calls stop leaves
// no phantom number behind.
type TimeTimer struct {
	Author    string    `bson:"author"     json:"author"`
	Name      string    `bson:"name"       json:"name"`
	StartedAt time.Time `bson:"started_at" json:"startedAt"`
}

// How a TimeEntry was produced.
const (
	TimeSourceTimer  = "timer"
	TimeSourceManual = "manual"
)

// MaxTimeEntryMinutes caps a single hand-entered amount at 24h. A longer span
// is a typo (or a units mix-up) far more often than a real day's work, and the
// user can always add a second entry. Timer spans have their own, lower cap
// (TimerPolicy.CapMinutes): a clock left running over a weekend recorded 146
// hours once, and a forgotten clock is far likelier than a 10-hour stretch.
const MaxTimeEntryMinutes = 24 * 60

type Escalation struct {
	ID            string    `bson:"id"             json:"id"`
	Level         int       `bson:"level"          json:"level"`
	Reason        string    `bson:"reason"         json:"reason"`
	Initiator     string    `bson:"initiator"      json:"initiator"`
	InitiatorName string    `bson:"initiator_name" json:"initiatorName"`
	CreatedAt     time.Time `bson:"created_at"     json:"createdAt"`
	// Kind is EscalationKindReview on the sweeper's late-review escalation
	// (the reviewer's), empty on every other.
	Kind       string     `bson:"kind,omitempty" json:"kind,omitempty"`
	ResolvedAt *time.Time `bson:"resolved_at"    json:"resolvedAt,omitempty"`
	Resolution string     `bson:"resolution"     json:"resolution,omitempty"`
	// ResolvedBy is who resolved it: the person who answered it by hand, the
	// person whose activity cleared an auto-escalation, the one whose move
	// finished the task — or SystemInitiator when nobody is known. Empty on
	// entries resolved before it was recorded.
	ResolvedBy     string `bson:"resolved_by,omitempty"      json:"resolvedBy,omitempty"`
	ResolvedByName string `bson:"resolved_by_name,omitempty" json:"resolvedByName,omitempty"`
}

// EscalationKindReview marks the escalation of a review that waited past its
// due time (Task.ReviewDueAt).
const EscalationKindReview = "review"

// DeadlineRequest is an assignee asking for more time.
//
// The counterpart to the manage/progress split: the responsible person can no
// longer move a deadline themselves, so they ask, and whoever owns the task
// decides. Without this the split would just be a dead end — someone who
// genuinely needs another week would have nowhere to say so, and the honest
// outcome would be a silently missed date.
//
// Inline on the task like checkins/escalations rather than its own collection:
// a request has no life outside its task, and the array keeps the whole
// history of asks and answers in one document.
type DeadlineRequest struct {
	ID            string    `bson:"id"           json:"id"`
	RequestedBy   string    `bson:"requested_by" json:"requestedBy"`
	RequesterName string    `bson:"requester_name" json:"requesterName,omitempty"`
	RequestedAt   time.Time `bson:"requested_at" json:"requestedAt"`
	// ProposedDeadline is the new date being asked for.
	ProposedDeadline time.Time `bson:"proposed_deadline" json:"proposedDeadline"`
	// PreviousDeadline records what the deadline was when the request was
	// raised, so an approved request stays readable after the fact.
	PreviousDeadline *time.Time `bson:"previous_deadline,omitempty" json:"previousDeadline,omitempty"`
	Reason           string     `bson:"reason"                     json:"reason"`

	Status       string     `bson:"status"                  json:"status"` // pending | approved | rejected
	DecidedBy    string     `bson:"decided_by,omitempty"    json:"decidedBy,omitempty"`
	DecidedAt    *time.Time `bson:"decided_at,omitempty"    json:"decidedAt,omitempty"`
	DecisionNote string     `bson:"decision_note,omitempty" json:"decisionNote,omitempty"`
}

// DeadlineChange is one move of a task's deadline.
type DeadlineChange struct {
	// From is nil when an undated (ops) task got its first deadline.
	From   *time.Time `bson:"from,omitempty"    json:"from,omitempty"`
	To     time.Time  `bson:"to"                json:"to"`
	By     string     `bson:"by"                json:"by"`
	ByName string     `bson:"by_name,omitempty" json:"byName,omitempty"`
	At     time.Time  `bson:"at"                json:"at"`
	// Via is how it moved: DeadlineViaEdit, DeadlineViaRequest,
	// DeadlineViaEscalation or DeadlineViaReviewReturn.
	Via    string `bson:"via"              json:"via"`
	Reason string `bson:"reason,omitempty" json:"reason,omitempty"`
	// Status is the task's status when it moved, Role the capacity the
	// mover acted in (auth.EditRole). Rows from before they were recorded
	// carry the status backfilled from History and no role.
	Status string `bson:"status,omitempty" json:"status,omitempty"`
	Role   string `bson:"role,omitempty"   json:"role,omitempty"`
}

// PeopleChange is one edit of one list of people on a task. Field is
// PeopleResponsible, PeopleReviewer or PeopleParticipants.
type PeopleChange struct {
	Field   string    `bson:"field"             json:"field"`
	Added   []Person  `bson:"added,omitempty"   json:"added,omitempty"`
	Removed []Person  `bson:"removed,omitempty" json:"removed,omitempty"`
	By      string    `bson:"by"                json:"by"`
	ByName  string    `bson:"by_name,omitempty" json:"byName,omitempty"`
	At      time.Time `bson:"at"                json:"at"`
	// Status and Role as on DeadlineChange.
	Status string `bson:"status,omitempty" json:"status,omitempty"`
	Role   string `bson:"role,omitempty"   json:"role,omitempty"`
}

// FieldChange is one edit of one field of a task: what it was, what it
// became, who changed it, in which capacity and at which status. From and To
// are the values as text (FieldStartDate as RFC 3339, FieldTags joined by
// ", "); the long texts are cut at FieldTextMax.
type FieldChange struct {
	Field  string    `bson:"field"             json:"field"`
	From   string    `bson:"from,omitempty"    json:"from,omitempty"`
	To     string    `bson:"to,omitempty"      json:"to,omitempty"`
	By     string    `bson:"by"                json:"by"`
	ByName string    `bson:"by_name,omitempty" json:"byName,omitempty"`
	At     time.Time `bson:"at"                json:"at"`
	Status string    `bson:"status,omitempty"  json:"status,omitempty"`
	Role   string    `bson:"role,omitempty"    json:"role,omitempty"`
}

// How a deadline moved (DeadlineChange.Via).
const (
	DeadlineViaEdit       = "edit"
	DeadlineViaRequest    = "request"
	DeadlineViaEscalation = "escalation"
	// DeadlineViaReviewReturn is the time given back when work comes back
	// from review (DeadlineAfterReturn) — not a postponement, so
	// EffectiveMoves leaves it out.
	DeadlineViaReviewReturn = "review_return"
)

// Deadline-request states.
const (
	DeadlineRequestPending  = "pending"
	DeadlineRequestApproved = "approved"
	DeadlineRequestRejected = "rejected"
)

type Comment struct {
	ID     string    `bson:"id"     json:"id"`
	Author string    `bson:"author" json:"author"`
	Name   string    `bson:"name"   json:"name"`
	Text   string    `bson:"text"   json:"text"`
	At     time.Time `bson:"at"     json:"at"`
	// EditedAt is set when the author changes the text after posting.
	EditedAt *time.Time `bson:"edited_at,omitempty" json:"editedAt,omitempty"`
	// Mentions — lower-cased emails of users mentioned via `@` in the
	// comment. The list is the source for both notification fan-out
	// and frontend syntax-highlighting (no scraping the text). Server
	// validates each entry against the task's audience (creator,
	// responsible, participants, watchers, owner_email) so a user
	// can't @-spam someone unrelated to the task. De-duped at write
	// time. Empty / nil for legacy comments.
	Mentions []string `bson:"mentions,omitempty" json:"mentions,omitempty"`
}

// Kudos is a single piece of public praise on a task (Phase L3). Append-only.
type Kudos struct {
	ID     string    `bson:"id"     json:"id"`
	Author string    `bson:"author" json:"author"` // email
	Name   string    `bson:"name"   json:"name"`
	Text   string    `bson:"text"   json:"text"`
	At     time.Time `bson:"at"     json:"at"`
}

// Checkpoint is an intermediate milestone on the way to the deadline. Date is
// stored as a UTC time (we typically use day-precision but never midday-
// precision values, so a full timestamp is harmless and JSON-friendly).
type Checkpoint struct {
	ID     string     `bson:"id"      json:"id"`
	Date   time.Time  `bson:"date"    json:"date"`
	What   string     `bson:"what"    json:"what"`
	DoneAt *time.Time `bson:"done_at" json:"doneAt,omitempty"`
	// DoneBy / DoneByName are who ticked it, stamped by SetCheckpoint. Empty
	// on checkpoints ticked before it recorded them and on those ticked from
	// the unpack form.
	DoneBy     string `bson:"done_by,omitempty"      json:"doneBy,omitempty"`
	DoneByName string `bson:"done_by_name,omitempty" json:"doneByName,omitempty"`
}

// HistoryItem is one audit row. ByName is the actor's display name at the
// time of the move, so the activity feed shows a person rather than an
// email; it is empty for the recurring worker ("system") and for older
// entries the boot backfill could not resolve.
type HistoryItem struct {
	From   string    `bson:"from"                json:"from,omitempty"`
	To     string    `bson:"to"                  json:"to"`
	By     string    `bson:"by"                  json:"by"`
	ByName string    `bson:"by_name,omitempty"   json:"byName,omitempty"`
	At     time.Time `bson:"at"                  json:"at"`
	Reason string    `bson:"reason"              json:"reason,omitempty"`
}

// SnoozeEvent is one row of a task's snooze log: deferred until a date,
// woken by hand, or woken by the sweeper when the date arrived. Via says
// which. Until is the date the task was deferred to — on a "due" row it is
// the date that just passed, so the log reads as a sequence of promises
// kept rather than a field that silently emptied itself.
type SnoozeEvent struct {
	Until  *time.Time `bson:"until,omitempty"   json:"until,omitempty"`
	Reason string     `bson:"reason,omitempty"  json:"reason,omitempty"`
	By     string     `bson:"by"                json:"by"`
	ByName string     `bson:"by_name,omitempty" json:"byName,omitempty"`
	At     time.Time  `bson:"at"                json:"at"`
	Via    string     `bson:"via"               json:"via"`
}

// How a SnoozeEvent came about. SnoozeViaDue is the sweeper's own row and
// the only one with no person behind it — By is empty there.
const (
	SnoozeViaSet    = "set"
	SnoozeViaCancel = "cancel"
	SnoozeViaDue    = "due"
)

// Snoozed reports whether the task is asleep as of `at` — deferred to a
// moment that hasn't arrived. A date already past is awake, whether or not
// the sweeper has got to it yet: every reader agrees with the clock rather
// than waiting on a sweep interval.
func (t Task) Snoozed(at time.Time) bool {
	return t.SnoozedUntil != nil && t.SnoozedUntil.After(at)
}

// SnoozeDue reports whether a deferred task has come back and is waiting to
// be picked up or put off again. True from the moment the date passes, not
// from the moment the sweeper notices, so the task surfaces on the screen
// even on the sweep interval where the reminder hasn't gone out yet.
func (t Task) SnoozeDue(at time.Time) bool {
	return t.SnoozedUntil != nil && !t.SnoozedUntil.After(at)
}

// Statuses — COO workflow model (2026-05):
// draft → awaiting_acceptance → awaiting_start → in_progress → awaiting_review
// → closed, with blocked as a side-state and archived as the terminal sink.
// awaiting_acceptance is skipped when nobody but the author and the sender is
// named responsible (see PendingAcceptors).
const (
	StatusDraft              = "draft"
	StatusAwaitingAcceptance = "awaiting_acceptance"
	StatusAwaitingStart      = "awaiting_start"
	StatusInProgress         = "in_progress"
	StatusBlocked            = "blocked"
	StatusAwaitingReview     = "awaiting_review"
	StatusClosed             = "closed"
	StatusArchived           = "archived"
)

// Priorities from gen_ops.py:246-251.
const (
	PriorityLow      = "low"
	PriorityMedium   = "medium"
	PriorityHigh     = "high"
	PriorityCritical = "critical"
)

func ValidStatus(s string) bool {
	switch s {
	case StatusDraft, StatusAwaitingAcceptance, StatusAwaitingStart, StatusInProgress,
		StatusBlocked, StatusAwaitingReview, StatusClosed, StatusArchived:
		return true
	}
	return false
}

func ValidPriority(p string) bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh, PriorityCritical:
		return true
	}
	return false
}

// Closed reports whether the unit is off as a source of rights over the task,
// through its own flag or its project's: no chief reach, no chief notifications,
// no details on channels outside the app.
func (t Task) Closed() bool { return t.Restricted || t.ProjectRestricted }
