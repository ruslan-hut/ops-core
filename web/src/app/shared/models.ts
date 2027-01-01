// Mirrors the Go models in api/internal/*. Keep in sync manually for now.

/** Platform authority — gates user management, password resets,
 *  management-health analytics, future responsibility-map editing. */
export type SystemRole = 'admin' | 'user' | 'agent';

/** One position an employee occupies, resolved to display names. */
export interface UserPost {
  positionId: string;
  positionName?: string;
  departmentId?: string;
  departmentName?: string;
  /** 1C's Совместитель — held in addition to the primary post. */
  secondary?: boolean;
}

export interface AuthUser {
  id: string;
  email: string;
  name: string;
  systemRole: SystemRole;
  /**
   * unitId — the org unit containing this person's position, resolved from
   * the 1C tree. Empty when they have no assignment there, which grants no
   * department read-scope at all.
   *
   * scope — every unit they head, subtree flattened. Empty for a non-chief,
   * which is what makes "is a manager" a length check rather than a stored
   * flag. Both ride in the JWT (`unit` / `scope`) and are mirrored here.
   */
  unitId?: string;
  scope?: string[];
  /** Every unit of their department (the top-level group they sit under),
   *  whose work they read. Session only, like scope (JWT `dept`). */
  dept?: string[];
  /** Units whose work they manage as a team lead (JWT `lead`). */
  lead?: string[];
  /** Heads every root unit: reads every open task, one filed under no unit
   *  too (tasks.CanView). Session only, resolved from the tree. */
  seesEverything?: boolean;
  /**
   * The post this person holds and the department containing it, resolved from
   * the 1C tree on every read rather than stored. Both are absent when the
   * person has no actual assignment — they exist as an account but sit outside
   * the tree, which is what orgstructure reports as `unassigned_employee`.
   *
   * Distinct from `department`, the free-text label an admin can type by hand.
   */
  positionId?: string;
  positionName?: string;
  departmentId?: string;
  departmentName?: string;
  /** Every post this person occupies, primary first — sent only when there is
   *  more than one. A `secondary` entry is 1C's Совместитель: a role held
   *  alongside the main job. Display only; the department comes from the primary
   *  post, and a secondary chief post reaches scope through headship. */
  posts?: UserPost[];
  /** Who the org tree holds accountable for this person — the head of their
   *  department, or the nearest one above. Replaces the hand-set manager. */
  chiefName?: string;
  /** The identity 1C knows this person by. Empty for accounts created by
   *  hand before the integration — those can be merged with a 1C record. */
  onecRef?: string;
  /** Knowledge-graph write grant (admin-managed): may edit edges, concepts,
   *  defects and document cards on /graph and through the MCP write tools. */
  graphEditor?: boolean;
  /** Process-catalog / responsibility-matrix write grant (admin-managed):
   *  may import the sheets and edit the catalog and the matrix. */
  matrixEditor?: boolean;
  /** The admin's grant to keep wiki sections of one's own (api
   *  auth.User.WikiEditor). A post never gives it. */
  wikiEditor?: boolean;
  /** Departments granted on top of the tree-derived scope. Needed because
   *  1C's departments are flat siblings, so "sees everything" and
   *  "also oversees Sales" can't be expressed structurally. */
  extraUnits?: string[];
  accountState?: 'active' | 'no_login' | 'inactive';
  telegramChatId?: string;
  /** Admin-controlled silence flag — link stays bound but no notifications fan out. */
  telegramPaused?: boolean;
  /** When Telegram refused a message to the chat (the bot was blocked); the bot paused the link then. */
  telegramBlockedAt?: string;
  /** The linked chat's @handle without the "@", read from Telegram by the bot. */
  telegramUsername?: string;
  mustChangePassword?: boolean;
  /** Last sign-in or token refresh; sent to admins only. */
  lastSeenAt?: string;
  createdAt: string;
  /** HR fields (Phase H1) — admin-populated, optional. Birthday and
   *  hire date are visible to everyone (drive the birthdays widget +
   *  tenure on the personal cabinet); phone is admin-only. */
  birthDate?: string;
  hireDate?: string;
  position?: string;
  /** Free-text org-unit label, kept from before the 1C integration.
   *  Superseded by unitId; still read by the kanban dept filter. */
  department?: string;
  managerEmail?: string;
  phone?: string;
  /** HR fields (Phase H2) — full HR card. Visible to any /users caller
   *  (admin or manager). Banking and salary live elsewhere (out of
   *  OpsCore scope). */
  contractType?: string;
  address?: string;
  emergencyName?: string;
  emergencyPhone?: string;
  emergencyRelation?: string;
}

export interface Session {
  token: string;
  refreshToken: string;
  expiresIn: number;
  user: AuthUser;
}

export type TaskStatus =
  | 'draft' | 'awaiting_acceptance' | 'awaiting_start' | 'in_progress' | 'blocked'
  | 'awaiting_review' | 'closed' | 'archived';

/** Mirror of tasks.AcceptanceEvent — one entry of the handover log. A round is
 *  the run of events after its `sent`. */
export type AcceptanceKind = 'sent' | 'accepted' | 'returned' | 'recalled';

export interface AcceptanceEvent {
  kind: AcceptanceKind;
  round: number;
  by: string;
  byName?: string;
  at: string;
  /** What the author changed, on a `sent` that an edit in substance opened
   *  after someone had accepted (tasks.EditedFields). */
  edited?: string[];
  /** One of RETURN_REASONS, on a return only. */
  reason?: string;
  note?: string;
}

/** Mirror of tasks.ReturnReasons, in display order. */
export const RETURN_REASONS = ['unclear', 'missing_data', 'no_criteria', 'deadline', 'not_mine', 'other'] as const;
export type ReturnReason = typeof RETURN_REASONS[number];

export interface AcceptanceDecision {
  decision: 'accept' | 'return';
  reason?: ReturnReason;
  note?: string;
}

export type Priority = 'low' | 'medium' | 'high' | 'critical';

export interface Person { email: string; name: string; }

/**
 * An assignee asking for more time.
 *
 * Exists because responsible[] can no longer move a deadline directly — the
 * date is the author's commitment. Without a way to ask, the honest outcome
 * of "I need another week" would be a silently missed date.
 */
/** One move of a task's deadline. `via`: edit | request | escalation. */
export interface DeadlineChange {
  from?: string;
  to: string;
  by: string;
  byName?: string;
  at: string;
  via: 'edit' | 'request' | 'escalation' | 'review_return';
  reason?: string;
  /** The task's status when it moved; backfilled on rows from before. */
  status?: TaskStatus;
  /** The capacity it was moved in (auth.EditRole); absent on old rows. */
  role?: EditRole;
}

/** The capacity a change to a task was made in. Mirrors auth.EditRole*. */
export type EditRole = 'responsible' | 'reviewer' | 'author' | 'project_lead' | 'chief' | 'teamlead' | 'admin';

/** A field whose edits a task logs (tasks.Field*). */
export type LoggedField =
  | 'title' | 'description' | 'why' | 'successCriteria' | 'priority'
  | 'startDate' | 'tags' | 'project' | 'unitId' | 'linkedBpId' | 'dependsOn';

/**
 * One edit of one field of a task (tasks.FieldChange): before and after as
 * text — startDate as RFC 3339, tags joined by ", ", project / unit / BP as
 * ids; description, why and successCriteria cut at 500 characters.
 */
export interface FieldChange {
  field: LoggedField;
  from?: string;
  to?: string;
  by: string;
  byName?: string;
  at: string;
  status?: TaskStatus;
  role?: EditRole;
}

/**
 * One edit of one list of people on a task (tasks.PeopleChange): who was put
 * on it and who was taken off.
 */
export interface PeopleChange {
  field: 'responsible' | 'reviewer' | 'participants';
  added?: Person[];
  removed?: Person[];
  by: string;
  byName?: string;
  at: string;
  status?: TaskStatus;
  role?: EditRole;
}

/**
 * One row of a task's snooze log (tasks.SnoozeEvent). `via`: set (deferred),
 * cancel (woken by hand), due (the server's own wake-up when the date came —
 * the one row with nobody behind it, so `by` is empty).
 *
 * Its own log rather than rows in `history` for the same reason
 * `deadlineChanges` is: history records status moves, and a snooze moves no
 * status.
 */
export interface SnoozeEvent {
  until?: string;
  reason?: string;
  by: string;
  byName?: string;
  at: string;
  via: 'set' | 'cancel' | 'due';
}

export interface DeadlineRequest {
  id: string;
  requestedBy: string;
  requesterName?: string;
  requestedAt: string;
  proposedDeadline: string;
  previousDeadline?: string;
  reason: string;
  status: 'pending' | 'approved' | 'rejected';
  decidedBy?: string;
  decidedAt?: string;
  decisionNote?: string;
}

export interface TargetMetric {
  name: string;
  value: number;
  unit: string;
}

export interface Step {
  id: string;
  title: string;
  done: boolean;
  doneBy?: string;
  doneAt?: string;
}

export interface Checkin {
  id: string;
  author: string;
  name: string;
  progress: string;
  metric?: string;
  blockers?: string;
  nextStep: string;
  at: string;
}

/** How a TimeEntry was produced — a stopwatch, or an amount typed in
 *  after the fact. Mirrors the server's TimeSource* constants. */
export type TimeSource = 'timer' | 'manual';

export interface TimeEntry {
  id: string;
  author: string;
  name: string;
  /** Always > 0. A timer stopped after seconds rounds up to 1. */
  minutes: number;
  comment?: string;
  source: TimeSource;
  /** Wall-clock bounds of a timer span. `startedAt` may also be set on a
   *  manual entry that was back-dated; `endedAt` is timer-only. */
  startedAt?: string;
  endedAt?: string;
  /** When the row was written — the ordering key for the log. */
  at: string;
  /** The server stopped the clock, not its owner: why (`end_of_day`). The
   *  span then ends at the end of the working day. */
  autoStopped?: 'end_of_day';
  /** The span ran past the cap on one entry and `minutes` is the cap;
   *  `measuredMinutes` is what the clock measured. */
  truncated?: boolean;
  measuredMinutes?: number;
}

export interface TimeTimer {
  author: string;
  name: string;
  startedAt: string;
}

/** A single hand-entered amount may not exceed 24h — mirrors the server's
 *  tasks.MaxTimeEntryMinutes so the UI can refuse before the round trip. */
export const MAX_TIME_ENTRY_MINUTES = 24 * 60;

export interface Checkpoint {
  id: string;
  date: string;
  what: string;
  doneAt?: string;
}

export interface Escalation {
  id: string;
  level: 1 | 2 | 3;
  reason: string;
  initiator: string;
  initiatorName: string;
  createdAt: string;
  resolvedAt?: string;
  resolution?: string;
  /** Who resolved it: a person's email, or SYSTEM_INITIATOR. Absent on
   *  entries resolved before it was recorded. */
  resolvedBy?: string;
  resolvedByName?: string;
}

/** Initiator value the server stamps on ladder-driven (auto) escalations. */
export const SYSTEM_INITIATOR = 'system';

export interface Kudos {
  id: string;
  author: string;
  name: string;
  text: string;
  at: string;
}

export interface Comment {
  id: string;
  author: string;
  name: string;
  text: string;
  at: string;
  /** Set when the author changed the text after posting. */
  editedAt?: string;
  /** Lower-cased emails of users mentioned via `@` in this comment.
   *  Audience-validated by the server (anyone outside the task's
   *  audience is dropped). Empty / undefined for legacy comments. */
  mentions?: string[];
}

export interface HistoryItem {
  from?: TaskStatus | '';
  to: TaskStatus;
  by: string;
  /** Actor's display name at the time of the move; absent for "system". */
  byName?: string;
  at: string;
  reason?: string;
}

/** What a list row leaves out of a task — the logs and long texts only the
 *  task card reads (GET /tasks?view=summary; mirror of tasks.summaryDropped). */
export type TaskBodyField =
  | 'description' | 'howTo' | 'resources' | 'reportTo'
  | 'comments' | 'history' | 'checkins' | 'timeEntries' | 'escalations' | 'kudos'
  | 'fieldChanges' | 'peopleChanges' | 'snoozeLog';

/** A task as the lists hold it (tasks.Summary): without TaskBodyField, with
 *  what the lists used to work out from those fields. A full Task is one too,
 *  so a helper typed on TaskSummary takes either; `toSummary` fills the extras. */
export interface TaskSummary extends Omit<Task, TaskBodyField> {
  commentCount?: number;
  /** Escalations not resolved yet. */
  openEscalations?: number;
  /** The newest check-in. */
  lastCheckinAt?: string;
  /** The last move into the status the task is in now. */
  statusSince?: string;
}

const BODY_FIELDS: readonly TaskBodyField[] = [
  'description', 'howTo', 'resources', 'reportTo',
  'comments', 'history', 'checkins', 'timeEntries', 'escalations', 'kudos',
  'fieldChanges', 'peopleChanges', 'snoozeLog',
];

/** The row the server would send for `t` — what a full task from a write or
 *  a realtime event becomes in a list. */
export function toSummary(t: Task): TaskSummary {
  const row: Record<string, unknown> = { ...t };
  for (const f of BODY_FIELDS) delete row[f];
  const latest = (ats: string[]) => ats.reduce<string | undefined>(
    (best, at) => (!best || Date.parse(at) > Date.parse(best) ? at : best), undefined);
  const lastCheckinAt = latest((t.checkins ?? []).map((c) => c.at));
  const statusSince = latest((t.history ?? [])
    .filter((h) => h.to === t.status && h.from !== t.status).map((h) => h.at));
  return {
    ...(row as unknown as TaskSummary),
    commentCount: (t.comments ?? []).length,
    openEscalations: (t.escalations ?? []).filter((e) => !e.resolvedAt).length,
    lastCheckinAt,
    statusSince,
  };
}

export interface Task {
  id: string;
  title: string;
  why: string;
  successCriteria: string;
  description?: string;
  status: TaskStatus;
  priority: Priority;
  deadline?: string;
  /** Optional: when work on the task should begin. */
  startDate?: string;
  /** Frozen deadline at task-creation time. Read-only on the server —
   *  any patch attempt is rejected. Surfaces "shifted-by N days" in
   *  the UI without re-deriving from the history slice. */
  originalDeadline?: string;
  /** Subtask hierarchy. Empty / undefined means top-level. The server
   *  validates existence + rejects cycles at create+patch time. */
  parentId?: string;
  kpiBonus?: number;
  processName?: string;
  processMacro?: string;
  /** Third tier of the responsibility-map cascade (Macro → Process →
   *  Subprocess). Optional; populated when the parent process has
   *  defined subprocesses. Stored as the raw label. */
  subprocess?: string;
  /** The org unit that owns this work — the axis authority derives from.
   *  Supersedes ownerRole / ownerMacroRole, which name a *function* rather
   *  than a place in the actual org chart. */
  unitId?: string;
  ownerEmail?: string;
  responsible: Person[];
  /** Additional people who should see the task and receive
   *  @mention / "added-as-participant" notifications, but NOT every
   *  field-change ping. Distinct from responsible: participants have
   *  visibility but no edit/close authority. */
  participants?: Person[];
  watchers: Person[];
  /** Who signs the finished work off (Task.Reviewer). With one, finishing
   *  sends the task to awaiting_review and only the reviewer (or an admin)
   *  closes it; null — the doer closes it straight from work. */
  reviewer?: Person | null;
  /** Log of "I need more time" asks and the decisions on them. At most one
   *  may be pending. The counterpart to responsible[] no longer being able
   *  to move a deadline directly. */
  deadlineRequests?: DeadlineRequest[];
  /** Handover log: the author sending the task, the people named on it
   *  accepting it or sending it back. Absent on tasks that never needed it. */
  acceptance?: AcceptanceEvent[];
  acceptanceReturns?: number;
  acceptedAt?: string;
  /** Every move of the deadline after creation, oldest first (server-written). */
  deadlineChanges?: DeadlineChange[];
  peopleChanges?: PeopleChange[];
  fieldChanges?: FieldChange[];
  isUnpacked: boolean;
  /** Closed task: only the people on it and system admins see it (Task.Restricted). */
  restricted?: boolean;
  /** Who else may read it — every chief or everyone (Task.Visibility). Read
   *  only; absent is the department rule. Ignored while restricted. */
  visibility?: Visibility;
  /** The linked project's level, copied by the server (Task.ProjectVisibility). */
  projectVisibility?: Visibility;
  /** The linked project is closed: only its circle reaches the task (Task.ProjectRestricted). */
  projectRestricted?: boolean;
  /** The linked project's circle, lower-cased (Task.ProjectPeople). They read the task. */
  projectPeople?: string[];
  /** Who leads the project: the rights of the responsible here (auth.ProjectZone.Leads). */
  projectLeads?: string[];
  /** Who holds the task this one is a part of, lower-cased (Task.ParentLeads):
   *  the rights of the responsible here, restricted or not. */
  parentLeads?: string[];
  howTo?: string;
  resources?: string;
  reportTo?: string;
  blockedReason?: string;
  /** Deferred until this moment (Task.SnoozedUntil). While it is in the
   *  future the task is asleep: it keeps its status, its deadline and its
   *  place in every list, but drops out of Today's nudges. Once it is past,
   *  the task has come back and waits to be picked up or put off again —
   *  see `taskSnoozed` / `taskSnoozeDue` in shared/task-snooze.ts. */
  snoozedUntil?: string;
  /** What to come back and do, written by whoever deferred it. */
  snoozeReason?: string;
  /** Who deferred it. They hear the reminder along with the responsible. */
  snoozedBy?: string;
  /** When the server noticed the snooze had run out and sent the reminder.
   *  Only a person clears it, by waking the task or deferring it again. */
  snoozeWokeAt?: string;
  /** Append-only log of every deferral, cancellation and wake-up. */
  snoozeLog?: SnoozeEvent[];
  notionUrl?: string;
  steps: Step[];
  checkins: Checkin[];
  /** Recorded work — one row per stopwatch span or hand-entered amount. */
  timeEntries?: TimeEntry[];
  /** Stopwatches running right now, at most one per person. A timer is
   *  not an entry: nothing is recorded until it stops. */
  timeTimers?: TimeTimer[];
  /** Server-maintained sum of `timeEntries[].minutes`. Read-only — never
   *  send it back; the API recomputes it with $inc on every write. */
  timeSpentMinutes?: number;
  escalations: Escalation[];
  comments: Comment[];
  history: HistoryItem[];
  checkpoints?: Checkpoint[];
  tags?: string[];
  /** Zero or more quantitative goals — replaces prose like "increase sales by
   *  15%" with N structured rows. Server drops blank-name entries on write. */
  targetMetrics?: TargetMetric[];
  /** Append-only praise feed (Phase L3). */
  kudos?: Kudos[];
  /** Optional "what did this teach us" capture set on close (Phase L3). */
  learningNote?: string;
  linkedBpId?: string;
  linkedRunId?: string;
  stepId?: string;
  /** Set when the task is grouped under a user-built Project (the
   *  manual playbook-run). Orthogonal to linkedRunId. */
  linkedProjectId?: string;
  /** The task's own colour mark (one of `LABEL_COLORS`). It applies only
   *  while the task belongs to no project — in a project the project's
   *  colour wins; `taskColor()` is the one place that rule lives. */
  color?: string;
  /** /wiki documentation the task points at: `article:<slug>` (handbook)
   *  or `doc:<DC id>` (portal document). Titles resolve client-side. */
  wikiLinks?: string[];
  /** Task IDs this task is gated on (Finish-to-Start). Server blocks
   *  the move to `in_progress` unless every listed dep is in done /
   *  archived. Missing IDs (deleted tasks) count as satisfied. */
  dependsOn?: string[];
  missedDeadlineCount?: number;
  lastMissedAt?: string;
  /** When the work was last handed in for review — starts the reviewer's
   *  grace (`reviewDueAt` in shared/task-overdue.ts). */
  reviewRequestedAt?: string;
  /** When the sweeper escalated this hand-in's review as late. */
  reviewMissedAt?: string;
  recurringId?: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}


/* Status / priority / role tables. Labels are i18n keys — resolve via TranslateService.
 * `icon` is a Material Symbols name (use with <ds-icon>) — never emoji. */
export const STATUSES: { key: TaskStatus; labelKey: string; icon: string }[] = [
  { key: 'draft',           labelKey: 'task.status.draft',           icon: 'edit_note' },
  { key: 'awaiting_acceptance', labelKey: 'task.status.awaiting_acceptance', icon: 'how_to_reg' },
  { key: 'awaiting_start',  labelKey: 'task.status.awaiting_start',  icon: 'play_circle' },
  { key: 'in_progress',     labelKey: 'task.status.in_progress',     icon: 'pending' },
  { key: 'blocked',         labelKey: 'task.status.blocked',         icon: 'block' },
  { key: 'awaiting_review', labelKey: 'task.status.awaiting_review', icon: 'rate_review' },
  { key: 'closed',          labelKey: 'task.status.closed',          icon: 'check_circle' },
  { key: 'archived',        labelKey: 'task.status.archived',        icon: 'archive' }
];

export const PRIORITIES: { key: Priority; labelKey: string; icon: string }[] = [
  { key: 'low',      labelKey: 'task.priority.low',      icon: 'circle' },
  { key: 'medium',   labelKey: 'task.priority.medium',   icon: 'circle' },
  { key: 'high',     labelKey: 'task.priority.high',     icon: 'circle' },
  { key: 'critical', labelKey: 'task.priority.critical', icon: 'priority_high' }
];

export const SYSTEM_ROLE_LABELS: Record<SystemRole, string> = {
  admin: 'role.system.admin',
  user:  'role.system.user',
  agent: 'role.system.agent'
};


export type RecurringSchedule = 'daily' | 'weekdays' | 'weekly';

export interface Recurring {
  id: string;
  title: string;
  why?: string;
  successCriteria?: string;
  description?: string;
  processName?: string;
  processMacro?: string;
  ownerRole?: string;
  ownerEmail?: string;
  responsible: Person[];
  priority: Priority;
  schedule: RecurringSchedule;
  weekday: number;    // 0=Sun..6=Sat
  time: string;       // HH:MM
  steps: string[];
  active: boolean;
  lastCreated?: string;
  createdBy: string;
  createdAt: string;
}

export const WEEKDAYS: { idx: number; shortKey: string }[] = [
  { idx: 1, shortKey: 'weekday.mon' }, { idx: 2, shortKey: 'weekday.tue' }, { idx: 3, shortKey: 'weekday.wed' },
  { idx: 4, shortKey: 'weekday.thu' }, { idx: 5, shortKey: 'weekday.fri' }, { idx: 6, shortKey: 'weekday.sat' },
  { idx: 0, shortKey: 'weekday.sun' }
];

export type BpStatus = 'draft' | 'in_progress' | 'done' | 'archived';

export interface BusinessProcess {
  id: string;
  title: string;
  description: string;
  trigger: string;
  steps: string;
  /** Org units that own this process, primary first. A list because real
   *  processes cross departments — pricing is owned jointly by product and
   *  finance, and every listed unit's chief has full review authority. */
  ownerUnitIds?: string[];
  controlMethod: string;
  consequences: string;
  artifactUrl: string;
  status: BpStatus;
  score: number;
  macroProcess?: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
  // 30-day liveness review (Phase C). Populated only while status === 'done'.
  lastReviewAt?: string;
  nextReviewAt?: string;
}

export const BP_STATUSES: { key: BpStatus; labelKey: string; icon: string }[] = [
  { key: 'draft',       labelKey: 'bp.status.draft',       icon: 'edit' },
  { key: 'in_progress', labelKey: 'bp.status.in_progress', icon: 'pending' },
  { key: 'done',        labelKey: 'bp.status.done',        icon: 'check_circle' },
  { key: 'archived',    labelKey: 'bp.status.archived',    icon: 'archive' }
];

export const BP_TRANSITIONS: Record<BpStatus, BpStatus[]> = {
  draft:       ['in_progress', 'archived'],
  in_progress: ['draft', 'done', 'archived'],
  done:        ['in_progress', 'archived'],
  archived:    ['draft']
};

export interface Template {
  id: string;
  name: string;
  processName?: string;
  processMacro?: string;
  ownerRole?: string;
  priority: Priority;
  description?: string;
  steps: string[];
  createdBy: string;
  createdAt: string;
}

export interface PlaybookStep {
  id: string;
  title: string;
  description?: string;
  offsetDays: number;
  durationDays: number;
  /** Legacy process-role code. Kept on old steps; new ones pick a position. */
  ownerRole?: string;
  /** 1C position that owns the step. The launched task is filed under its
   *  department, and per-launch assignments are keyed by it (see playbooks.store stepRoleKey). */
  ownerUnitId?: string;
  /** Saved assignment template — the person who usually does this step.
   *  Used at instantiate time as the responsible unless the launcher
   *  overrides via per-role assignments. */
  defaultResponsible?: Person;
  priority: Priority;
  dependsOn: string[];
  order: number;
}

export interface Playbook {
  id: string;
  name: string;
  description?: string;
  steps: PlaybookStep[];
  archived: boolean;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

export type RunStatus = 'active' | 'completed' | 'cancelled';

export interface PlaybookRun {
  id: string;
  playbookId: string;
  playbookName: string;
  name: string;
  startDate: string;
  status: RunStatus;
  taskCount: number;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

export interface RunTaskRef {
  mine?: boolean;
  responsible?: Person[];
  id: string;
  status: TaskStatus;
  responsibleEmail?: string;
  deadline?: string;
}

export interface RunDepInfo {
  stepId: string;
  taskStatus?: string;
}

export interface RunStepInfo {
  stepId: string;
  stepTitle: string;
  offsetDays: number;
  durationDays: number;
  ownerRole?: string;
  ownerUnitId?: string;
  task?: RunTaskRef;
  dependsOn: RunDepInfo[];
}

export interface RunSummary {
  total: number;
  byStatus: Record<string, number>;
  overdueCount: number;
  blockedCount: number;
  completionPct: number;
  nearestDeadline?: string;
}

export interface PlaybookRef {
  id: string;
  name: string;
}

export interface RunDetail {
  legacy?: boolean;
  run: PlaybookRun;
  playbook: PlaybookRef;
  summary: RunSummary;
  steps: RunStepInfo[];
}

// ── Projects (manual playbook-runs) ─────────────────────────────────────

export type ProjectStatus = 'active' | 'completed' | 'archived';

/** product — a standing system (a service, an app) that never completes:
 *  no dates, success criteria, KPI, target metrics or parent, status only
 *  active | archived. initiative — a piece of work with a goal and an end,
 *  optionally inside a product (`parentId`). */
export type ProjectKind = 'product' | 'initiative';

/** One labelled URL on a project — repository, production, docs. */
export interface ProjectLink {
  label: string;
  url: string;
}

/** A user-built container for tasks. Mirrors PlaybookRun's UX but
 *  without a Playbook template — composed ad-hoc. */
/** Read-only reach beyond the department rule (auth.Visibility*): '' is the
 *  department rule alone. */
export type Visibility = '' | 'chiefs' | 'all';

/** Whether level a admits more readers than level b. Mirrors auth.WiderVisibility. */
export function widerVisibility(a?: Visibility, b?: Visibility): boolean {
  const rank = (v?: Visibility) => (v === 'all' ? 2 : v === 'chiefs' ? 1 : 0);
  return rank(a) > rank(b);
}

/** The level a task reads at: in a project it inherits the project's when it
 *  sets none and may narrow it, never exceed it. Mirrors auth.EffectiveVisibility. */
export function effectiveVisibility(own: Visibility | undefined, project: Visibility | undefined, linked: boolean): Visibility {
  if (!linked) return own ?? '';
  return !own || widerVisibility(own, project) ? (project ?? '') : own;
}

/** One choice in the forms: closed, or a visibility level. */
export type AccessChoice = 'restricted' | Visibility;

/** Who a project admits: its author and its people, lower-cased and
 *  de-duplicated. Mirrors auth.ProjectZone.Circle — the same list the server
 *  copies onto every task of the project as `projectPeople`. */
export function projectCircle(p: {
  createdBy?: string;
  responsible?: { email: string }[];
  participants?: { email: string }[];
}): string[] {
  const out: string[] = [];
  for (const raw of [p.createdBy, ...(p.responsible ?? []).map((x) => x.email), ...(p.participants ?? []).map((x) => x.email)]) {
    const e = (raw ?? '').trim().toLowerCase();
    if (e.includes('@') && !out.includes(e)) out.push(e);
  }
  return out;
}

/** How a project is being run, beside its status; "" is the ordinary mode. */
export type ProjectMode = '' | 'focus' | 'paused' | 'retiring';

/** A dated point a project means to reach. Changed only through its own routes. */
export interface ProjectMilestone {
  id: string;
  title: string;
  date: string;
  doneAt?: string;
  /** Only the tasks the caller may open. Absent from `project.*` events. */
  taskIds?: string[];
  /** How many more of its tasks are out of the caller's sight. */
  hiddenTasks?: number;
}

/** `from` can't finish before `to` · decisions in `from` change the tasks of
 *  `to` · `from` replaces `to`. */
export type ProjectRelationType = 'depends_on' | 'affects' | 'replaces';

export interface ProjectRelation {
  id: string;
  from: string;
  to: string;
  type: ProjectRelationType;
  /** Why the projects are related. */
  note: string;
  fromMilestoneId?: string;
  toMilestoneId?: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

/** An entry of the decision log. Served only to whoever may read every one of
 *  its projects. */
export interface ProjectDecision {
  id: string;
  date: string;
  title: string;
  text?: string;
  projectIds: string[];
  /** As on `ProjectMilestone`. */
  taskIds?: string[];
  hiddenTasks?: number;
  status: 'active' | 'superseded';
  /** Absent on a superseded decision whose successor is closed to the caller. */
  supersededBy?: string;
  /** The tasks it touches were gone over; cleared when it changes. */
  reviewedAt?: string;
  reviewedBy?: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

/** GET /projects/map — the active projects, and every relation and decision the
 *  caller may read (those of completed and archived projects included). */
export interface ProjectMap {
  projects: (Project & { summary: ProjectSummary })[];
  relations: ProjectRelation[];
  decisions: ProjectDecision[];
}

/** One finding of GET /projects/conflicts. `milestoneIds` follow `projectIds`. */
export interface ProjectConflict {
  kind: 'milestone_order' | 'milestone_late_task' | 'retiring_work' | 'plan_gap' | 'decision_not_reviewed' | 'overload';
  severity: 'high' | 'medium' | 'low';
  projectIds: string[];
  relationId?: string;
  milestoneIds?: string[];
  decisionId?: string;
  taskIds?: string[];
  /** Email. */
  person?: string;
  /** Monday, YYYY-MM-DD. */
  weekStart?: string;
  count?: number;
  missing?: string[];
}

/** GET /projects/conflicts. */
export interface ProjectConflicts {
  items: ProjectConflict[];
  generatedAt: string;
}

export interface Project {
  id: string;
  name: string;
  kind: ProjectKind;
  /** Stable handle (the repository name for a product), set at create and
   *  never changed; tasks and MCP link by it. Absent on projects created
   *  before slugs existed. */
  slug?: string;
  /** The product an initiative belongs to; absent on products. */
  parentId?: string;
  links?: ProjectLink[];
  description?: string;
  why?: string;
  successCriteria?: string;
  responsible?: Person[];
  participants?: Person[];
  tags?: string[];
  kpiBonus?: number;
  targetMetrics?: { name: string; value: number; unit: string }[];
  /** Optional planning priority — same scale as tasks (low|medium|high|critical). */
  priority?: Priority;
  /** The colour mark (one of `LABEL_COLORS`) every task in the project
   *  wears — resolved client-side by `taskColor()`, never denormalised
   *  onto the tasks. */
  color?: string;
  /** Process-map placement (descriptive labels; no zone-permission effect). */
  processMacro?: string;
  processName?: string;
  startDate?: string;
  endDate?: string;
  /** Legacy free-text department label, superseded by ownerUnitId; shown
   *  only for projects the migration could not match to a unit. */
  department?: string;
  /** The project's department in the 1C org structure: its chief edits the
   *  project, and tasks filed under it inherit it. */
  ownerUnitId?: string;
  /** The widest its tasks may read at (Project.Visibility). */
  visibility?: Visibility;
  /** Closed to its author, responsible, participants and admins (Project.Restricted). */
  restricted?: boolean;
  /** Free label of where it is headed. An initiative without one shows its
   *  product's. Not a knowledge-graph direction. */
  direction?: string;
  mode?: ProjectMode;
  /** Only with `mode: 'retiring'`. */
  retireOn?: string;
  /** Nearest first. */
  milestones?: ProjectMilestone[];
  status: ProjectStatus;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

export interface ProjectSummary {
  total: number;
  done: number;
  archived: number;
  overdue: number;
  blocked: number;
  completionPct: number;
  nearestDeadline?: string;
}

/** GET /projects/:id response — project metadata + counts of the tasks the
 *  caller may read. The tasks are paged by GET /projects/:id/tasks. */
export interface ProjectDetail extends Project {
  summary: ProjectSummary;
  /** A product's initiatives (products only). */
  initiatives?: Project[];
}

export interface DashboardTotals {
  total: number;
  done: number;
  overdue: number;
  blocked: number;
  inReview: number;
  backlog: number;
}

export interface DashboardUnitCount {
  /** Empty id is the "no owning department" bucket — work the migration could
   *  not route. Labelled by the client, not hidden. */
  unitId: string;
  open: number;
  done: number;
  overdue: number;
}

export interface LearningEntry {
  taskId: string;
  taskTitle: string;
  note: string;
  by: string;
  at: string;
}

export interface BpCandidate {
  id: string;
  triggerKeywords: string[];
  sampleTaskIds: string[];
  sampleTitles: string[];
  /** Org unit owning most of the clustered tasks — a starting point for the
   *  BP's owner list, not a decision. */
  suggestedUnitId?: string;
  createdAt: string;
  dismissedBy?: string;
  dismissedAt?: string;
}

export interface Dashboard {
  totals: DashboardTotals;
  completionRate: number;
  upcomingDeadlines: Task[];
  byUnit: DashboardUnitCount[];
  bpsNeedingReview: BusinessProcess[];
  recentLearnings: LearningEntry[];
  bpCandidates: BpCandidate[];
}

// ── Personal cabinet (/me) ────────────────────────────────────────────────

/** A mirrored 1C payment request as lists show it. Never carries account or card. */
export interface PaymentRequestRow {
  ref: string;
  number: string;
  date: string;
  /** 1C's status name; a new one is shown as it came. */
  status: string;
  statusComment?: string;
  /** 1C's decimal text, kept as a string so money never passes through a float. */
  amount?: string;
  currency?: string;
  firm?: string;
  applicantName?: string;
  unitName?: string;
  approverName?: string;
  recipient?: string;
  /** 1C's catalog for the recipient field: it is not always a counterparty. */
  recipientKind?: string;
  operationKind?: string;
  payMethod?: string;
  purpose?: string;
  changedAt?: string;
  syncedAt: string;
  /** False once 1C marked the request for deletion; it still opens for the same people. */
  active: boolean;
  /** When the deletion mark arrived. */
  deletedAt?: string;
  /** The cash desk the money leaves from, and its account; absent until 1C sends them. */
  cash?: string;
  cashIban?: string;
  /** The last automatic check of the request found something; the card says what. */
  remarks?: boolean;
  /** The last check had no invoice to compare and left the request to finance. */
  manualControl?: boolean;
}

export interface PaymentRequestPage {
  rows: PaymentRequestRow[];
  total: number;
}

/** The list's filter. Dates are calendar days, YYYY-MM-DD, both inclusive; empty filters nothing. */
export interface PaymentRequestFilter {
  from?: string;
  to?: string;
  applicant?: string;
  /** The cash desk's ref. */
  cash?: string;
  /** 1C's status, as it sends it. */
  status?: string;
  /** The search: a part of the number or of the recipient, or the amount. */
  q?: string;
  /** Adds the requests 1C marked for deletion, hidden by default. */
  deleted?: boolean;
  /** Only the caller's own requests; wins over `applicant`. */
  mine?: boolean;
  /** Only the requests whose last automatic check left remarks. */
  remarks?: boolean;
}

/** Someone who wrote a request the caller may see. */
export interface PaymentRequestApplicant {
  ref: string;
  name?: string;
  /** The caller. */
  self?: boolean;
}

/** What the list's cash desk and status filters offer: values of the requests the caller may see. */
export interface PaymentRequestFilterOptions {
  cash: { ref: string; name?: string }[];
  statuses: string[];
}

/** Whether the bank gateway may pay from the request's cash desk account. */
export type PaymentBankAccess = 'connected' | 'not_connected';

export interface PaymentRequestCard extends PaymentRequestRow {
  /** Numbers shown as start***end, enough for a quick check. Absent when there are none. */
  paymentMask?: PaymentRequestDetails;
  /** The page a link-paid request is paid on, as 1C holds it. */
  paymentUrl?: string;
  /** Absent for a cash desk with no account and while the bank is not reachable. */
  bankAccess?: PaymentBankAccess;
}

/** A request's payment details. In full only on request; the server logs each time. */
export interface PaymentRequestDetails {
  account?: string;
  bankName?: string;
  cardNumber?: string;
  /** A number is stored but cannot be decrypted. */
  cardUnreadable?: boolean;
}

/** A field of a request whose value on its invoice differs. IBANs come masked. */
export interface PaymentDiscrepancy {
  field: string;
  request: string;
  document: string;
}

/** A remark of the invoice check that is not a discrepancy. */
export interface PaymentCheckNote {
  kind: string;
  field: string;
}

/**
 * One thing the automatic check found wrong: a field whose value on the
 * invoice differs (`request` / `document`), the invoice itself (`document`
 * field, `code` the reason), or the cash desk's account (`sender_account`).
 */
export interface PaymentRemark {
  field: string;
  request?: string;
  document?: string;
  code?: string;
}

/** One entry of a request's history, oldest first. */
export interface PaymentRequestEvent {
  at: string;
  kind: string;
  /** `opscore`, `1c`, or a person when `actorName` is set. */
  actor: string;
  actorName?: string;
  version?: number;
  from?: string;
  to?: string;
  comment?: string;
  passed?: boolean;
  discrepancies?: PaymentDiscrepancy[];
  notes?: PaymentCheckNote[];
  methods?: string[];
  /** Remarks beyond the invoice: the account the money leaves from. */
  remarks?: PaymentRemark[];
  /** A check with no invoice to compare, left to finance: why there was none. */
  manual?: string;
  /** A check in observation mode: it returned nothing and paid nothing. */
  observed?: boolean;
  code?: string;
  detail?: string;
  bankState?: string;
  bankStatus?: string;
}

/**
 * One field of the last automatic check, matched or not. `note` says why it
 * was not checked (or how it was), `code` why the invoice or the cash desk
 * does not do, `comment` the model's word on the purpose's subject.
 */
export interface PaymentCheckItem {
  field: string;
  state: 'ok' | 'differ' | 'not_checked' | 'manual';
  request?: string;
  document?: string;
  note?: string;
  code?: string;
  comment?: string;
  /** 1C's kind of the document the request stands on (Basis.Kind), on the
   *  invoice_number / invoice_date items. */
  basis?: string;
}

/** Where the automatic processing of a request stands. */
export interface PaymentRequestFlow {
  stage: string;
  outcome?: string;
  version: number;
  wait?: string;
  payment?: { version: number; bankState?: string; bankStatus?: string };
  /** What the last check found; stays until the request is checked again. */
  remarks?: PaymentRemark[];
  /** Every field the last check looked at; absent on flows checked before it listed them. */
  items?: PaymentCheckItem[];
  /** When the last check finished. */
  checkedAt?: string;
  /** Who handed the payment over to the bank from 1C, and when. */
  handover?: { version: number; at: string; by: string };
  updatedAt: string;
}

export interface PaymentRequestHistory {
  events: PaymentRequestEvent[];
  flow?: PaymentRequestFlow;
}

export type PaymentRequestFileKind = 'invoice' | 'payment' | 'other';

/** One invoice file of a request, as copied from 1C (GET /payment-requests/{ref}/files). */
export interface PaymentRequestFile {
  /** Its place in the list: the bytes are at …/files/{n}. */
  n: number;
  name: string;
  mimeType: string;
  sizeBytes: number;
  /** 1C's «Файли» table, or the document the request stands on. */
  source: 'file' | 'basis';
  /** Its role in 1C; absent on requests filed before 1C had one. */
  kind?: PaymentRequestFileKind;
  /** auto: OpsCore laid it out of the request's ZIP archive. */
  origin?: 'manual' | 'auto';
  /** Of the bytes served: an unpacked .p7s carries its document's, not the container's. */
  sha256?: string;
  /** Shown in place (PDF, picture); anything else is only downloaded. */
  viewable: boolean;
}

/** One person's right to payment requests, with where it comes from. Admin only. */
export interface PaymentRequestAccess {
  /** Set by an admin; the only part that can be switched in OpsCore. */
  granted: boolean;
  /** Set by an admin: reads every request, payment details included. */
  viewAll: boolean;
  /** Follows the 1C role; can only be withdrawn in 1C. */
  fromOneC: boolean;
  /** Heads a department or has extra ones, which gives access without any right. */
  byPosition: boolean;
  grantedBy?: string;
  grantedAt?: string;
  /** Who changed the right and when, newest first. */
  log?: PaymentRequestAccessChange[];
}

/** The admin's wiki_editor grant on one person (GET/PUT
 *  /users/:id/wiki-editor): keeps wiki sections of their own. */
export interface WikiEditorAccess {
  granted: boolean;
  grantedBy?: string;
  grantedAt?: string;
}

export interface PaymentRequestAccessChange {
  at: string;
  actor: string;
  /** A switch this change did not touch is absent. */
  granted?: boolean;
  viewAll?: boolean;
}

export interface MeProfile {
  id: string;
  email: string;
  name: string;
  systemRole: SystemRole;
  /** The org unit containing this person's position, from the 1C tree. */
  unitId?: string;
  position?: string;
  department?: string;
  birthDate?: string;
  hireDate?: string;
  phone?: string;
  managerEmail?: string;
  managerName?: string;
  tenureDays: number;
  telegramLinked: boolean;
}

export interface MeMetrics {
  openInProgress: number;
  inReview: number;
  doneThisMonth: number;
  overdue: number;
  backlog: number;
  unpackRate: number;
  createdTaskCount: number;
  checkinsThisWeek: number;
}

export interface MeDeadlineEntry {
  taskId: string;
  title: string;
  status: TaskStatus;
  priority: Priority;
  deadline: string;
  isOverdue: boolean;
}

export interface MeKudosEntry {
  taskId: string;
  taskTitle: string;
  author: string;
  authorName: string;
  text: string;
  at: string;
}

export interface MeLearningEntry {
  taskId: string;
  taskTitle: string;
  note: string;
  at: string;
}

export interface MeEscalationEntry {
  taskId: string;
  taskTitle: string;
  level: number;
  reason: string;
  at: string;
  resolved: boolean;
}

export interface MeEscalationsBlock {
  iInitiated: MeEscalationEntry[];
  onMe: MeEscalationEntry[];
}

export interface MeZoneEmployee {
  email: string;
  name: string;
  openTasks: number;
  overdueTasks: number;
}

export interface MeManagerZoneBlock {
  roles: string[];
  openInZone: number;
  overdueInZone: number;
  noCheckinInZone: number;
  zoneEmployees: MeZoneEmployee[];
}

export interface MeBirthdayEntry {
  email: string;
  name: string;
  date: string;
  daysOff: number;
}

export interface MeRunSummary {
  id: string;
  name: string;
  status: RunStatus;
  startDate: string;
  totalTasks: number;
  myOpen: number;
  myDone: number;
}

export interface MeVacationBalance {
  accrued: number;
  used: number;
  available: number;
  canUseFrom: string;
  eligible: boolean;
  anniversaryDate: string;
  daysUntilAnniversary: number;
  annualLimit: number;
}

export interface MeSickBalance {
  usedThisYear: number;
  usedThisQuarter: number;
  annualLimit: number;
  quarterLimit: number;
  remainingYear: number;
  remainingQuarter: number;
}

export interface SickRecord {
  id: string;
  userEmail: string;
  userName: string;
  date: string;
  days: number;
  notes?: string;
  createdAt: string;
}

export interface SickCreatePayload {
  date?: string;
  days?: number;
  notes?: string;
}

export type VacationStatus = 'pending' | 'approved' | 'rejected' | 'cancelled';

export interface VacationRequest {
  id: string;
  userEmail: string;
  userName: string;
  startDate: string;
  endDate: string;
  days: number;
  atOwnExpense: boolean;
  notes?: string;
  status: VacationStatus;
  approverEmail?: string;
  approverName?: string;
  decidedAt?: string;
  decisionNote?: string;
  createdAt: string;
  updatedAt: string;
}

export interface VacationCreatePayload {
  startDate: string;   // YYYY-MM-DD
  endDate: string;     // YYYY-MM-DD
  atOwnExpense: boolean;
  notes?: string;
}

export interface MeAchievement {
  code: string;
  titleKey: string;
  icon: string;
  tier: 'bronze' | 'silver' | 'gold';
  unlocked: boolean;
  progress: number;
  target: number;
  /** What progress/target count: absent for a plain count, months or years for tenure. */
  unit?: 'month' | 'year';
}

// ── Calendar (unified view of deadlines / leave / runs / birthdays) ─

export type CalendarEventType = 'deadline' | 'vacation' | 'sick' | 'birthday' | 'run_start';
export type CalendarScope = 'me' | 'doing' | 'team' | 'all';

export interface CalendarEvent {
  date: string;        // YYYY-MM-DD
  endDate?: string;    // for ranges
  type: CalendarEventType;
  title: string;       // user-supplied data only — never an i18n key
  subtitle?: string;   // user-supplied data only (e.g. playbook name, sick notes)
  status?: string;     // raw code; component translates via me.vacation.status / task.status
  priority?: Priority;
  atOwnExpense?: boolean; // vacation flag → render me.vacation.atOwnExpenseShort
  userEmail?: string;
  userName?: string;
  refId?: string;
  refType?: 'task' | 'run' | 'user' | 'vacation' | 'sick';
}

export interface CalendarResponse {
  from: string;
  to: string;
  scope: CalendarScope;
  events: CalendarEvent[];
}

// Caller's own slice of the monthly kudos leaderboard. Rank=0 means
// they're not on the board this month; the UI hides the section then.
export interface MeKudosRank {
  period: string;
  rank: number;
  total: number;
  givers: number;
  ranked: number;
}

// One row in the company leaderboard (admin/manager view).
export interface KudosLeaderEntry {
  userEmail: string;
  userName: string;
  received: number;
  givers: number;
}

export interface KudosLeaderboard {
  period: string;
  total: number;
  entries: KudosLeaderEntry[];
}

export interface BonusEntry {
  id: string;
  taskId: string;
  taskTitle: string;
  userEmail: string;
  userName: string;
  baseBonus: number;
  sharedAmong: number;
  multiplier: number;
  effective: number;
  zones: string[];
  period: string;
  earnedAt: string;
}

export interface MeBonusBlock {
  period: string;       // "YYYY-MM"
  total: number;        // sum across entries
  entries: BonusEntry[];
}

export interface MeDashboard {
  profile: MeProfile;
  metrics: MeMetrics;
  upcomingDeadlines: MeDeadlineEntry[];
  recentKudos: MeKudosEntry[];
  myLearnings: MeLearningEntry[];
  escalations: MeEscalationsBlock;
  managerZone?: MeManagerZoneBlock;
  birthdaysThisWeek: MeBirthdayEntry[];
  myRuns: MeRunSummary[];
  vacation: MeVacationBalance;
  sick: MeSickBalance;
  achievements: MeAchievement[];
  bonuses: MeBonusBlock;
  myKudos: MeKudosRank;
}

// Transitions table — must stay in sync with api/internal/tasks/transitions.go.
// Out of draft: awaiting_acceptance when someone besides the author and the
// sender is named responsible, else awaiting_start (needsAcceptance picks;
// an agent's account releasing what it filed skips acceptance).
// awaiting_acceptance → draft is the author's recall; acceptance itself is no
// move (POST /tasks/{id}/acceptance).
// Accepted work goes back to preparation — draft, or awaiting_acceptance for a
// new round — only as a chief's decision with a reason (returnsToPrep).
export const TRANSITIONS: Record<TaskStatus, TaskStatus[]> = {
  draft:               ['awaiting_acceptance', 'awaiting_start'],
  awaiting_acceptance: ['draft'],
  awaiting_start:      ['in_progress', 'draft', 'awaiting_acceptance'],
  in_progress:     ['awaiting_review', 'blocked', 'awaiting_start', 'draft', 'awaiting_acceptance'],
  blocked:         ['in_progress', 'awaiting_start', 'draft', 'awaiting_acceptance'],
  awaiting_review: ['closed', 'awaiting_start', 'in_progress'],
  closed:          ['awaiting_review', 'archived'],
  archived:        []
};

/** Whether the move takes accepted work back to preparation — the chief's
 *  decision (canReturnToPrep), with a reason. Mirror of tasks.ReturnsToPrep. */
export function returnsToPrep(from: TaskStatus, to: TaskStatus): boolean {
  return (from === 'awaiting_start' || from === 'in_progress' || from === 'blocked')
    && (to === 'draft' || to === 'awaiting_acceptance');
}

/** Whether the move is the doer taking back what they handed in
 *  (canRecallReview). Mirror of tasks.RecallsReview. */
export function recallsReview(from: TaskStatus, to: TaskStatus): boolean {
  return from === 'awaiting_review' && to === 'in_progress';
}

/** Whether the server makes this move for one task at a time only and skips it
 *  in a bulk move (tasks.BulkMove): it tells people something, or asks why. */
export function singleTaskMove(from: TaskStatus, to: TaskStatus): boolean {
  return from === 'awaiting_acceptance' || to === 'awaiting_acceptance' || returnsToPrep(from, to) || recallsReview(from, to);
}

/** Lightweight operations task marker — mirror of tasks.OpsTag. An ops task
 *  may be undated, skips unpack, gets OPS_TRANSITIONS on top of TRANSITIONS,
 *  and has no reviewer by default, so the doer closes it. */
export const OPS_TAG = 'ops';

export const OPS_TRANSITIONS: Partial<Record<TaskStatus, TaskStatus[]>> = {
  draft: ['in_progress'],
};

/** Mirror of tasks.NoReviewTransitions: a task without a reviewer is closed
 *  straight from work by whoever does it (canStartTask). */
export const NO_REVIEW_TRANSITIONS: Partial<Record<TaskStatus, TaskStatus[]>> = {
  in_progress: ['closed'],
  blocked:     ['closed'],
};

/** Closed and archived are the two terminal statuses: lists that show
 *  "what is going on" hide them unless asked. */
export function isClosedStatus(status: TaskStatus | string): boolean {
  return status === 'closed' || status === 'archived';
}

export function isOpsTags(tags: readonly string[] | null | undefined): boolean {
  return (tags ?? []).some((t) => t.trim().toLowerCase() === OPS_TAG);
}

type MoveShape = Pick<Task, 'status' | 'tags' | 'reviewer'>;

/** Moves the server accepts for this task (tasks.CanMoveTask). */
export function allowedTransitions(t: MoveShape): TaskStatus[] {
  const out = [...(TRANSITIONS[t.status] ?? [])];
  const extra = [
    ...(isOpsTags(t.tags) ? OPS_TRANSITIONS[t.status] ?? [] : []),
    ...(t.reviewer ? [] : NO_REVIEW_TRANSITIONS[t.status] ?? []),
  ];
  for (const s of extra) if (!out.includes(s)) out.push(s);
  return out;
}

// ---------- Acceptance (mirror of api/internal/tasks/acceptance.go) ----------

type AcceptanceShape = Pick<Task, 'status' | 'createdBy' | 'responsible' | 'acceptance'>;

function normEmail(e: string | null | undefined): string {
  return (e ?? '').trim().toLowerCase();
}

/** Number of the latest acceptance round, 0 when never sent. */
export function acceptanceRound(t: Pick<Task, 'acceptance'>): number {
  let n = 0;
  for (const e of t.acceptance ?? []) if (e.kind === 'sent' && e.round > n) n = e.round;
  return n;
}

function roundSender(t: Pick<Task, 'acceptance'>, round: number): string {
  return (t.acceptance ?? []).find((e) => e.kind === 'sent' && e.round === round)?.by ?? '';
}

/** People a task sent by `sender` waits for: the named responsible minus the
 *  author and the sender. Lower-cased, deduped, in order. */
export function acceptors(t: Pick<Task, 'createdBy' | 'responsible'>, sender: string): string[] {
  const skip = new Set([normEmail(t.createdBy), normEmail(sender)]);
  const out: string[] = [];
  for (const p of t.responsible ?? []) {
    const e = normEmail(p.email);
    if (!e || skip.has(e)) continue;
    skip.add(e);
    out.push(e);
  }
  return out;
}

/** Whether releasing the draft as `sender` has to go through acceptance. */
export function needsAcceptance(t: Pick<Task, 'createdBy' | 'responsible'>, sender: string): boolean {
  return acceptors(t, sender).length > 0;
}

/** People the task still waits for in its current round. */
export function pendingAcceptors(t: AcceptanceShape): string[] {
  if (t.status !== 'awaiting_acceptance') return [];
  const round = acceptanceRound(t);
  const accepted = new Set(
    (t.acceptance ?? []).filter((e) => e.kind === 'accepted' && e.round === round).map((e) => normEmail(e.by)),
  );
  return acceptors(t, roundSender(t, round)).filter((e) => !accepted.has(e));
}

export function awaitsAcceptanceBy(t: AcceptanceShape, me: string | null | undefined): boolean {
  const m = normEmail(me);
  return !!m && pendingAcceptors(t).includes(m);
}

/** The return that sent the task back to draft, while it sits there because
 *  of one; undefined once sent again or recalled. */
export function lastReturn(t: Pick<Task, 'status' | 'acceptance'>): AcceptanceEvent | undefined {
  const log = t.acceptance ?? [];
  if (t.status !== 'draft' || log.length === 0) return undefined;
  const last = log[log.length - 1];
  return last.kind === 'returned' ? last : undefined;
}

/** Fields whose change reopened the current round — set when the author
 *  edited the task after someone had accepted it, so the people asked again
 *  see why. Undefined unless the task waits for acceptance. */
export function roundEdited(t: Pick<Task, 'status' | 'acceptance'>): string[] | undefined {
  if (t.status !== 'awaiting_acceptance') return undefined;
  const round = acceptanceRound(t);
  const sent = (t.acceptance ?? []).find((e) => e.kind === 'sent' && e.round === round);
  return sent?.edited?.length ? sent.edited : undefined;
}

/** Whether anyone has accepted the current round — then an edit in substance
 *  starts it over. */
export function acceptedInRound(t: Pick<Task, 'status' | 'acceptance'>): boolean {
  if (t.status !== 'awaiting_acceptance') return false;
  const round = acceptanceRound(t);
  return (t.acceptance ?? []).some((e) => e.kind === 'accepted' && e.round === round);
}

/** A draft sent back to its author `me`, waiting for them to rework it. */
export function returnedTo(t: AcceptanceShape, me: string | null | undefined): boolean {
  const m = normEmail(me);
  return !!m && !!lastReturn(t) && normEmail(t.createdBy) === m;
}

/** True when the move is the direct close of a task nobody reviews — the
 *  doer's call (canStartTask), not a sign-off. */
export function closesWithoutReview(t: MoveShape, to: TaskStatus): boolean {
  return !t.reviewer && (NO_REVIEW_TRANSITIONS[t.status] ?? []).includes(to);
}


// ---------------------------------------------------------------------------
// Knowledge graph (/graph, api/internal/wikigraph + graph)
// ---------------------------------------------------------------------------

export type GraphKind =
  | 'process' | 'subprocess' | 'task' | 'position' | 'employee'
  | 'document' | 'concept' | 'direction' | 'defect';

export const GRAPH_KINDS: readonly GraphKind[] = [
  'process', 'subprocess', 'task', 'position', 'employee', 'document', 'concept', 'direction', 'defect'
];

/** Display table for node kinds: i18n label + Material Symbols icon. */
export const GRAPH_KIND_META: Record<GraphKind, { labelKey: string; icon: string }> = {
  process:    { labelKey: 'graph.kind.process',    icon: 'account_tree' },
  subprocess: { labelKey: 'graph.kind.subprocess', icon: 'subdirectory_arrow_right' },
  task:       { labelKey: 'graph.kind.task',       icon: 'task_alt' },
  position:   { labelKey: 'graph.kind.position',   icon: 'badge' },
  employee:   { labelKey: 'graph.kind.employee',   icon: 'person' },
  document:   { labelKey: 'graph.kind.document',   icon: 'description' },
  concept:    { labelKey: 'graph.kind.concept',    icon: 'lightbulb' },
  direction:  { labelKey: 'graph.kind.direction',  icon: 'school' },
  defect:     { labelKey: 'graph.kind.defect',     icon: 'report' },
};

/** Link classes of a document / task edge. Covering = a person can work by
 *  the document; concerns and wrong never cover. */
export type LinkClass = 'describes' | 'describes_media' | 'tool' | 'concerns' | 'wrong' | 'unconfirmed';

export const LINK_CLASSES: readonly { value: LinkClass; labelKey: string; token: string; covering: boolean }[] = [
  { value: 'describes',       labelKey: 'graph.class.describes',      token: 'done',    covering: true },
  { value: 'describes_media', labelKey: 'graph.class.describesMedia', token: 'done',    covering: true },
  { value: 'tool',            labelKey: 'graph.class.tool',           token: 'ready',   covering: true },
  { value: 'concerns',        labelKey: 'graph.class.concerns',       token: 'review',  covering: false },
  { value: 'wrong',           labelKey: 'graph.class.wrong',          token: 'blocked', covering: false },
  { value: 'unconfirmed',     labelKey: 'graph.class.unconfirmed',    token: 'backlog', covering: false },
];

export type GraphEdgeType = 'reg' | 'reg_proc' | 'req' | 'defines' | 'assumes' | 'in_dir';

export const DEFECT_KEYS: readonly string[] = [
  'оунер', 'класифікація', 'без_посади', 'без_регламенту', 'помилкові',
  'порожнє_джерело', 'дублі', 'версії', 'без_посилання'
];

export interface GraphPassport { v: string; built: string; srcSum: string; contract: string; builder: string; scope: string; }

/** The uniform access-method envelope. */
export interface GraphEnvelope {
  key: string;
  type: string;
  name?: string;
  numbers?: Record<string, number>;
  meta?: Record<string, string>;
  list: Record<string, unknown>[];
  completeness: { shown: number; total: number };
  defects: string[];
  source: {
    indexVersion: string;
    builtAt: string;
    checksum: string;
    passport?: GraphPassport;
    importedAt?: string;
  };
  content?: string;
  error?: string;
  hint?: string;
}

export interface GraphNbNode {
  key: string;
  graphId?: string;
  kind: GraphKind;
  name: string;
  tasks?: number;
  depth: number;
  extra?: string;
}

export interface GraphNbEdge {
  id?: string;
  r: string;
  from: string;
  to: string;
  class?: LinkClass;
  origin?: string;
  src?: string;
  status?: string;
  local?: boolean;
}

export interface GraphNeighborhood {
  center: string;
  nodes: GraphNbNode[];
  edges: GraphNbEdge[];
  truncated?: boolean;
}

export interface GraphNodeResponse {
  kind: GraphKind;
  card: GraphEnvelope;
  neighborhood: GraphNeighborhood;
}

/** Groupings of the whole-graph map (GET /graph/map?by=). */
export type GraphMapBy = 'process' | 'org' | 'direction' | 'none';

export const GRAPH_MAP_BY: readonly { value: GraphMapBy; labelKey: string; icon: string }[] = [
  { value: 'process',   labelKey: 'graph.map.by.process',   icon: 'account_tree' },
  { value: 'org',       labelKey: 'graph.map.by.org',       icon: 'corporate_fare' },
  { value: 'direction', labelKey: 'graph.map.by.direction', icon: 'school' },
  { value: 'none',      labelKey: 'graph.map.by.none',      icon: 'scatter_plot' },
];

/** One cluster of the map's grouping tree; parent indexes clusters (-1 = top). */
export interface GraphMapCluster {
  id: string;
  parent: number;
  level: number;
  kind: 'all' | 'macro' | 'process' | 'subprocess' | 'unit' | 'direction' | 'section' | 'unassigned';
  /** Set when the cluster is itself a graph node (process, subprocess, direction). */
  key?: string;
  name: string;
  size: number;
  byKind: Partial<Record<GraphKind, number>>;
}

/** One node of the map; c indexes its cluster, alt counts other clusters it fits. */
export interface GraphMapNode {
  key: string;
  kind: GraphKind;
  name: string;
  c: number;
  alt?: number;
  tasks?: number;
}

export interface GraphMap {
  by: GraphMapBy;
  version: string;
  clusters: GraphMapCluster[];
  nodes: GraphMapNode[];
  /** [from, to, rel, class]: indices into nodes, rels, classes (-1 = none). */
  edges: [number, number, number, number][];
  rels: string[];
  classes: string[];
}

export interface GraphRef { kind: GraphKind; key: string; }

export interface GraphEdge {
  id: string;
  r: GraphEdgeType;
  from: GraphRef;
  to: GraphRef;
  class?: LinkClass;
  origin?: string;
  src: string;
  why?: string;
  status?: string;
  by?: string;
  on?: string;
  evidence?: string;
  source: 'import' | 'manual';
  localEdit?: boolean;
  importedAt?: string;
  updatedAt: string;
  updatedBy?: string;
}

export interface GraphConcept {
  id: string;
  name: string;
  kind: string;
  aliases?: string[];
  source: string;
  localEdit?: boolean;
  updatedAt: string;
}

export interface GraphDirection {
  id: string;
  name: string;
  source: string;
  updatedAt: string;
}

export interface GraphDefect {
  id: string;
  ref?: string;
  key: string;
  cls?: string;
  obj: string;
  text: string;
  effect: string;
  src?: string;
  procs?: string[];
  tasks?: string[];
  docs?: string[];
  status: 'open' | 'resolved';
  resolution?: string;
  source: string;
  localEdit?: boolean;
  updatedAt: string;
  updatedBy?: string;
}

export interface GraphHistoryRow {
  id: string;
  at: string;
  by: string;
  action: string;
  kind?: string;
  key?: string;
  note?: string;
  before?: unknown;
  after?: unknown;
}

export interface GraphMismatch { node: string; counter: string; build: number; derived: number; }

export interface GraphMeta {
  passport: GraphPassport;
  importedAt: string;
  importedBy: string;
  consistency?: GraphMismatch[];
  imports: number;
  corrections?: GraphCorrections;
}

export type GraphPlanState = 'new' | 'linked' | 'unchanged' | 'changed' | 'conflict' | 'missing';

export interface GraphPlanItem {
  graphId?: string;
  key: string;
  name: string;
  state: GraphPlanState;
  fields?: { name: string; portal: string; file: string }[];
  local?: boolean;
}

export interface GraphKindPlan {
  new: number;
  linked: number;
  unchanged: number;
  changed: number;
  conflicts: number;
  missing: number;
  items: GraphPlanItem[];
  truncated?: boolean;
}

export interface GraphUnmatched {
  kind: 'position' | 'employee' | 'document';
  graphId: string;
  raw: string;
  result: { raw: string; id?: string; label?: string; confidence: string; reason?: string };
}

export interface GraphPlan {
  sessionId: string;
  passport: GraphPassport;
  kinds: Record<string, GraphKindPlan>;
  consistency: GraphMismatch[];
  unmatched: GraphUnmatched[];
  skippedEdges?: Record<string, number>;
  previous?: GraphPassport;
  remembered: GraphRemembered[];
  sheetDuplicates: GraphSheetDuplicate[];
  emptySubprocesses: GraphEmptySubprocess[];
}

/** A cell filled from an earlier pick (`saved`) or the portal's own links (`portal`). */
export interface GraphRemembered {
  kind: 'position' | 'employee';
  raw: string;
  id: string;
  source: 'saved' | 'portal';
}

/** A Sheets row repeating a graph task under another subprocess. */
export interface GraphSheetDuplicate {
  rowId: string;
  task: string;
  process: string;
  subprocess: string;
  graphId: string;
  graphSubprocess: string;
}

/** A subprocess under a file process with no task; `inFile`: the build places it there too. */
export interface GraphEmptySubprocess {
  processId: string;
  processName: string;
  subprocessId: string;
  subprocessName: string;
  inFile: boolean;
}

export interface GraphDetach { subprocess: string; process: string; }

export interface GraphCorrections {
  positions?: Record<string, string>;
  employees?: Record<string, string>;
  documents?: Record<string, string>;
}

export interface GraphKindResult { written: number; kept: number; deleted: number; detached: number; skipped: number; }

export interface GraphImportResult {
  nodes: GraphKindResult;
  rows: GraphKindResult;
  documents: GraphKindResult;
  concepts: GraphKindResult;
  directions: GraphKindResult;
  defects: GraphKindResult;
  edges: GraphKindResult;
  ids: number;
  retargeted: number;
  passport: GraphPassport;
}
