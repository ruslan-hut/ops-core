package mcpserver

import "context"

// listWorkTasksIn converts to WorkTaskFilter: keep both field lists identical.
type listWorkTasksIn struct {
	Lens      string `json:"lens,omitempty" jsonschema:"mine (default) — tasks the caller owns, is responsible for, participates in, watches or reviews (in any status); tasks they only created are not theirs; doing — only those the caller is responsible for (or owns); visible — everything the caller may read"`
	Status    string `json:"status,omitempty" jsonschema:"open (default: draft, awaiting_acceptance, awaiting_start, in_progress, blocked, awaiting_review) | all | one exact status, incl. closed or archived"`
	Due       string `json:"due,omitempty" jsonschema:"optional deadline lens, open tasks only: overdue (deadline already passed while the work is the doers' — work handed in for review is not overdue) | week (deadline within 7 days, overdue included)"`
	Tag       string `json:"tag,omitempty" jsonschema:"optional exact tag"`
	Search    string `json:"search,omitempty" jsonschema:"optional substring of the title, case-insensitive; a task id or its start (Tc32d41b2) also finds that task"`
	Project   string `json:"project,omitempty" jsonschema:"optional project name (list_projects): only that project's tasks; none — only tasks outside any project"`
	Escalated bool   `json:"escalated,omitempty" jsonschema:"true: only tasks with at least one open escalation"`
	Offset    int    `json:"offset,omitempty" jsonschema:"paging offset; each page holds up to 50 rows"`
}

type workTaskIn struct {
	ID string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
}

// The write inputs convert to their CreateWorkTaskIn / UpdateWorkTaskIn /
// MoveWorkTaskIn / CheckinWorkTaskIn twins: keep the field lists identical.
type findPeopleIn struct {
	Query string `json:"query" jsonschema:"a name, part of a name or of an email; every word must match"`
}

// listEmployeesIn converts to EmployeeFilter: keep both field lists identical.
type listEmployeesIn struct {
	Department string `json:"department,omitempty" jsonschema:"optional part of the department (1C unit) name, case-insensitive, e.g. склад; matches any post the person holds, part-time included"`
	Query      string `json:"query,omitempty" jsonschema:"optional name, email or 1C ref words; every word must match"`
	State      string `json:"state,omitempty" jsonschema:"current (default: active and no_login — everyone 1C still lists) | all (adds inactive: deleted in 1C) | active | no_login (no email in 1C, cannot sign in) | inactive"`
	Offset     int    `json:"offset,omitempty" jsonschema:"paging offset; each page holds up to 50 rows"`
}

type createWorkTaskIn struct {
	Title           string   `json:"title" jsonschema:"short imperative title"`
	Responsible     []string `json:"responsible,omitempty" jsonschema:"the people doing the work, by email or by a name that matches exactly one person (find_people) — anyone in the org structure, any department; default: the project's, else the caller"`
	Deadline        string   `json:"deadline,omitempty" jsonschema:"YYYY-MM-DD (18:00 OpsCore time) or RFC 3339; required unless tags include ops"`
	StartDate       string   `json:"startDate,omitempty" jsonschema:"optional, YYYY-MM-DD (09:00 OpsCore time) or RFC 3339, before the deadline"`
	Priority        string   `json:"priority,omitempty" jsonschema:"low | medium (default) | high | critical"`
	Tags            []string `json:"tags,omitempty" jsonschema:"free tags; ops marks a lightweight operations task (no deadline needed, can start and close directly)"`
	Description     string   `json:"description,omitempty" jsonschema:"plain text; one paragraph per line"`
	Why             string   `json:"why,omitempty" jsonschema:"why the task matters"`
	SuccessCriteria string   `json:"successCriteria,omitempty" jsonschema:"what done looks like"`
	Steps           []string `json:"steps,omitempty" jsonschema:"checklist step titles"`
	ParentID        string   `json:"parentId,omitempty" jsonschema:"make it a subtask of this task id"`
	Restricted      bool     `json:"restricted,omitempty" jsonschema:"closed task: visible only to the people on it and system admins, not to the department or chiefs; use for infrastructure details (IPs, accounts, paths). Ignored in a closed project, which already protects its tasks and whose people should see them; to hide a task from them too, close it with update_work_task afterwards"`
	Visibility      string   `json:"visibility,omitempty" jsonschema:"who else may read the task (read only, no rights): chiefs = every chief, all = everyone; omit for the department rule; ignored on a restricted task"`
	Reviewer        string   `json:"reviewer,omitempty" jsonschema:"who signs the finished work off, by email or by a name that matches exactly one person; default: the caller when they head or lead whoever does it, else that person's team lead, else nobody (own, ops and agent tasks get nobody); none = closes without review"`
	Project         string   `json:"project,omitempty" jsonschema:"project name (list_projects) — a product or an initiative; omit when none fits"`
	DependsOn       []string `json:"dependsOn,omitempty" jsonschema:"task ids, short forms or links, omit or [] for no dependencies"`
}

type updateWorkTaskIn struct {
	ID              string   `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	Title           string   `json:"title,omitempty" jsonschema:"new title"`
	Description     string   `json:"description,omitempty" jsonschema:"new description, plain text; one paragraph per line; replaces the current one"`
	Why             string   `json:"why,omitempty" jsonschema:"new why the task matters"`
	SuccessCriteria string   `json:"successCriteria,omitempty" jsonschema:"new definition of done"`
	Priority        string   `json:"priority,omitempty" jsonschema:"low | medium | high | critical"`
	Deadline        string   `json:"deadline,omitempty" jsonschema:"new deadline, YYYY-MM-DD or RFC 3339; cannot be cleared"`
	StartDate       string   `json:"startDate,omitempty" jsonschema:"new start date"`
	Tags            []string `json:"tags,omitempty" jsonschema:"full replacement of the tag list; [] clears; omit to keep"`
	Responsible     []string `json:"responsible,omitempty" jsonschema:"full replacement of the responsible people, by email or by a name that matches exactly one person; up to and including awaiting_review, then admins only"`
	Restricted      *bool    `json:"restricted,omitempty" jsonschema:"open (false) or close (true) the task; whoever manages it. Closing a task in a project hides it from the project's people too"`
	Visibility      string   `json:"visibility,omitempty" jsonschema:"who else may read the task: chiefs | all | default (the department rule); whoever manages it; omit to keep"`
	Reviewer        string   `json:"reviewer,omitempty" jsonschema:"who signs the finished work off, by email or by a name that matches exactly one person; none = no review, the doer closes it; omit to keep"`
	Project         string   `json:"project,omitempty" jsonschema:"move the task into this project (list_projects); none detaches it; omit to keep"`
	DependsOn       []string `json:"dependsOn,omitempty" jsonschema:"task ids, short forms or links, replace visible dependencies, [] clears them, omit to keep. Hidden dependencies stay"`
}

type moveWorkTaskIn struct {
	ID           string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	Status       string `json:"status" jsonschema:"target status: draft | awaiting_acceptance | awaiting_start | in_progress | blocked | awaiting_review | closed | archived"`
	Reason       string `json:"reason,omitempty" jsonschema:"required when moving to blocked (what blocks it) and when returning a task to preparation (why)"`
	LearningNote string `json:"learningNote,omitempty" jsonschema:"optional lesson learned, recorded on close"`
}

type snoozeWorkTaskIn struct {
	ID     string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	Until  string `json:"until,omitempty" jsonschema:"when the task should come back: YYYY-MM-DD (09:00 OpsCore time) or RFC 3339, in the future; omit or leave empty to wake it now"`
	Reason string `json:"reason,omitempty" jsonschema:"what to come back and do — this is the text the reminder carries, so write the check, not 'later'"`
}

type respondWorkTaskIn struct {
	ID       string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	Decision string `json:"decision" jsonschema:"accept | return"`
	Reason   string `json:"reason,omitempty" jsonschema:"required on return: unclear | missing_data | no_criteria | deadline | not_mine | other"`
	Note     string `json:"note,omitempty" jsonschema:"required on return: what is missing or unclear, for the author"`
}

// createProjectIn converts to CreateProjectIn: keep both field lists identical.
type createProjectIn struct {
	Kind            string        `json:"kind" jsonschema:"product (a standing system: a service, an app; never completes) | initiative (work with a goal and an end)"`
	Slug            string        `json:"slug" jsonschema:"stable handle, never changes after create: the repository name for a product (e.g. pick, web-store), a short handle for an initiative; letters, digits, . _ -; unique"`
	Name            string        `json:"name,omitempty" jsonschema:"display name for people; default: the slug"`
	Product         string        `json:"product,omitempty" jsonschema:"initiatives only: slug of the product it belongs to"`
	Description     string        `json:"description,omitempty" jsonschema:"what it is, plain text"`
	Why             string        `json:"why,omitempty" jsonschema:"why it exists or matters"`
	SuccessCriteria string        `json:"successCriteria,omitempty" jsonschema:"initiatives only: what done looks like"`
	StartDate       string        `json:"startDate,omitempty" jsonschema:"initiatives only: YYYY-MM-DD"`
	EndDate         string        `json:"endDate,omitempty" jsonschema:"initiatives only: YYYY-MM-DD"`
	Links           []ProjectLink `json:"links,omitempty" jsonschema:"where it lives: repository, production, docs"`
	Tags            []string      `json:"tags,omitempty" jsonschema:"free tags"`
	Responsible     []string      `json:"responsible,omitempty" jsonschema:"who leads it, by email or by a name that matches exactly one person (find_people); default: the caller. The first one also sets the project's department"`
	Participants    []string      `json:"participants,omitempty" jsonschema:"who is involved, same form as responsible"`
	Priority        string        `json:"priority,omitempty" jsonschema:"low | medium | high | critical; default medium"`
	Restricted      bool          `json:"restricted,omitempty" jsonschema:"closed project: only its author, responsible and participants and system admins see it and its tasks, not the department or chiefs"`
}

type getProjectIn struct {
	Project string `json:"project" jsonschema:"project slug or name from list_projects"`
}

// updateProjectIn converts to UpdateProjectIn: keep both field lists identical.
type updateProjectIn struct {
	Direction       *string       `json:"direction,omitempty" jsonschema:"project direction, empty string clears"`
	Mode            *string       `json:"mode,omitempty" jsonschema:"focus, paused, retiring or empty string for ordinary"`
	RetireOn        *string       `json:"retireOn,omitempty" jsonschema:"YYYY-MM-DD in retiring mode, empty string clears"`
	Name            string        `json:"name,omitempty" jsonschema:"new display name, cannot be cleared"`
	Description     string        `json:"description,omitempty" jsonschema:"description or none to clear"`
	Why             string        `json:"why,omitempty" jsonschema:"purpose or none to clear"`
	SuccessCriteria string        `json:"successCriteria,omitempty" jsonschema:"initiatives only, definition of done or none to clear"`
	StartDate       string        `json:"startDate,omitempty" jsonschema:"initiatives only, YYYY-MM-DD or none to clear"`
	EndDate         string        `json:"endDate,omitempty" jsonschema:"initiatives only, YYYY-MM-DD or none to clear"`
	Product         string        `json:"product,omitempty" jsonschema:"initiatives only, product slug or name, none to detach"`
	Tags            []string      `json:"tags,omitempty" jsonschema:"replace all tags, [] clears"`
	Links           []ProjectLink `json:"links,omitempty" jsonschema:"replace all links, [] clears"`
	Project         string        `json:"project" jsonschema:"the project: its slug, or failing that its name (list_projects)"`
	Status          string        `json:"status,omitempty" jsonschema:"active | completed | archived; a product is never completed"`
	Priority        string        `json:"priority,omitempty" jsonschema:"low | medium | high | critical"`
	Responsible     []string      `json:"responsible,omitempty" jsonschema:"full replacement of who leads it, by email or a name that matches exactly one person"`
	Participants    []string      `json:"participants,omitempty" jsonschema:"full replacement of who is involved, same form"`
	Restricted      *bool         `json:"restricted,omitempty" jsonschema:"open (false) or close (true) the project; its responsible or an admin only. Closing fails while a live task names someone outside its circle"`
}

type attachFileIn struct {
	Task          string `json:"task,omitempty" jsonschema:"the work task to attach to: its id, short form (Tc32d41b2) or link; pass this or project"`
	Project       string `json:"project,omitempty" jsonschema:"the project or initiative to attach to: its slug or name (list_projects); pass this or task"`
	Name          string `json:"name" jsonschema:"file name with its extension, as people will see it"`
	Text          string `json:"text,omitempty" jsonschema:"file content as UTF-8 text; pass this or contentBase64"`
	ContentBase64 string `json:"contentBase64,omitempty" jsonschema:"file content in standard base64, for a binary file; pass this or text"`
}

type listFilesIn struct {
	Task    string `json:"task,omitempty" jsonschema:"the work task: its id, short form (Tc32d41b2) or link; pass this or project"`
	Project string `json:"project,omitempty" jsonschema:"the project or initiative: its slug or name (list_projects); pass this or task"`
}

type commentWorkTaskIn struct {
	ID   string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	Text string `json:"text" jsonschema:"comment text, plain"`
}

type checkinWorkTaskIn struct {
	ID       string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	Progress string `json:"progress" jsonschema:"what was done since the last check-in"`
	NextStep string `json:"nextStep" jsonschema:"what happens next"`
	Metric   string `json:"metric,omitempty" jsonschema:"optional: the number that moved, e.g. 12 of 20 SKU"`
	Blockers string `json:"blockers,omitempty" jsonschema:"optional: what is in the way"`
}

type escalateWorkTaskIn struct {
	ID     string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	Level  int    `json:"level" jsonschema:"1 | 2 | 3; 3 also messages every admin and the chiefs over the task's unit in Telegram"`
	Reason string `json:"reason" jsonschema:"what is wrong and what is needed, plain text"`
}

type resolveEscalationWorkTaskIn struct {
	ID           string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	EscalationID string `json:"escalationId,omitempty" jsonschema:"escalation id from get_work_task (rows of kind escalation, state open); default: the latest open one"`
	Resolution   string `json:"resolution" jsonschema:"what was decided, plain text"`
	Deadline     string `json:"deadline,omitempty" jsonschema:"the new deadline the team commits to, YYYY-MM-DD (18:00 OpsCore time) or RFC 3339, in the future; required for level 1 and 2, ignored for level 3"`
}

type addStepWorkTaskIn struct {
	ID    string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	Title string `json:"title" jsonschema:"text of the new checklist item"`
}

type updateStepWorkTaskIn struct {
	ID     string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	StepID string `json:"stepId" jsonschema:"step id from get_work_task (rows of kind step)"`
	Done   *bool  `json:"done,omitempty" jsonschema:"true ticks the step, false unticks it; omit to keep"`
	Title  string `json:"title,omitempty" jsonschema:"new text of the step; omit to keep"`
}

// stopTimerWorkTaskIn and logTimeWorkTaskIn convert to their
// StopTimerWorkTaskIn / LogTimeWorkTaskIn twins: keep the field lists identical.
type stopTimerWorkTaskIn struct {
	ID      string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	Comment string `json:"comment,omitempty" jsonschema:"optional note on what the time went to, stored on the entry"`
	Discard bool   `json:"discard,omitempty" jsonschema:"true: drop the span instead of recording it (a timer started by mistake or left running)"`
}

type logTimeWorkTaskIn struct {
	ID        string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	Minutes   int    `json:"minutes" jsonschema:"minutes spent, 1 to 1440 (24 hours); a longer span is several entries"`
	StartedAt string `json:"startedAt,omitempty" jsonschema:"when the work was done, for a back-dated entry: YYYY-MM-DD (09:00 OpsCore time) or RFC 3339; not in the future (today's date before 09:00 is — pass RFC 3339 then); default now. The entry counts in reports on this day"`
	Comment   string `json:"comment,omitempty" jsonschema:"optional note on what the time went to"`
}

type deleteTimeEntryWorkTaskIn struct {
	ID      string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	EntryID string `json:"entryId" jsonschema:"time entry id from get_work_task (sections.time)"`
}

type editCommentWorkTaskIn struct {
	ID        string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	CommentID string `json:"commentId" jsonschema:"comment id from get_work_task (rows of kind comment)"`
	Text      string `json:"text" jsonschema:"new comment text, plain; replaces the old one"`
}

type deleteCommentWorkTaskIn struct {
	ID        string `json:"id" jsonschema:"work task: its id, short form (Tc32d41b2) or link"`
	CommentID string `json:"commentId" jsonschema:"comment id from get_work_task (rows of kind comment)"`
}

// workTaskDefs are the opt-in board tools: reads when a TaskSource is
// wired (mcp.work_tasks), writes on top when a TaskWriter is too
// (mcp.work_tasks_write). Projects, the staff directory, the 1C employee
// register, files and project writes each appear only when wired.
// Absent means absent — not answering errors.
func (t *Tools) workTaskDefs() []ToolDef {
	if !t.workTasksOn() {
		return nil
	}
	defs := []ToolDef{
		def("list_work_tasks", "Work tasks (the OpsCore board), nearest deadline first and undated last, 50 per page; numbers.total is the full count. Defaults: the caller's own open tasks; escalated: true keeps those with an open escalation. Rows: key, ref (the short form to cite the task by), title, status, priority, deadline, overdue (late for the doers: deadline passed and the work not handed in for review, closed or archived), reviewOverdue (only when true: in review past max(deadline, handed in + one working day) — the reviewer's delay, not the doers'), updatedAt, responsible, reviewer, project, tags, url. Statuses: draft → awaiting_acceptance → awaiting_start → in_progress ⇄ blocked → awaiting_review → closed → archived (work sent back from review waits in awaiting_start). An empty list means none match — say so.",
			func(ctx context.Context, in listWorkTasksIn) Envelope {
				return t.ListWorkTasks(ctx, WorkTaskFilter(in))
			}),
		def("get_work_task", "One work task, by its id, short form (Tc32d41b2 — what people paste) or link: meta holds the brief (ref = the short form to cite the task by, why, successCriteria, description, deadline, overdue and reviewOverdue as in list_work_tasks, reviewRequestedAt while in review, responsible, reviewer, project, blockedReason, url…; projectMaterials — how many materials its project has, read them with list_materials first) plus moves — the statuses you can take this task to, each one reachable in a single move_work_task call; list holds steps, checkpoints and open escalations (id for resolve_escalation_work_task, level, text, by, at, state open), then the latest 20 comments, check-ins, resolved escalations (state resolved, resolution, resolvedAt, resolvedBy) and changes newest first, each row tagged by kind (a people row: field responsible / reviewer / participants, who changed it, added, removed; a deadline row: from, to, via; a field row: field, from, to — long texts cut; change rows carry status — the task's status then — and role — the capacity it was changed in); meta has originalDeadline (the first commitment) beside deadline, and deadlineMoves when it moved; comment rows carry id and byEmail for edit_comment_work_task / delete_comment_work_task, step rows carry id for update_step_work_task. Beside the list, never cut: sections.time — every time entry in the order written (kind time: id for delete_time_entry_work_task, by, byEmail, minutes, source timer | manual, startedAt, endedAt for a timer span, at = when it was written, comment; truncated with measuredMinutes when a timer span was cut to the cap; autoStopped when the server stopped the clock); sections.status — the complete status history oldest first (kind status: from — absent on the creation row, to, by, byEmail, at, reason; from = to is a blocked reason rewritten), enough to rebuild how long the task spent in each status. numbers.timeSpentMinutes is the logged total, numbers.timeEntries and numbers.statusMoves the counts; meta.timerRunning = true with timerStartedAt when the caller's own timer runs on this task.",
			func(ctx context.Context, in workTaskIn) Envelope { return t.GetWorkTask(ctx, in.ID) }),
	}
	if t.projects != nil {
		if t.projectMap != nil {
			defs = append(defs, t.projectMapReadDef())
		}
		defs = append(defs, def("list_projects", "OpsCore projects visible to the caller: key, slug, name, kind, status, for an initiative its product (slug), and materials — how many project materials (list_materials) the caller may read, when there are any. A product is a standing system (a service, an app) with no end; an initiative is work with a goal and an end, optionally inside a product. The slug (or, failing that, the name) is what the project parameter of list/create/update_work_task takes. Archived projects are left out.",
			func(ctx context.Context, _ emptyIn) Envelope { return t.ListProjects(ctx) }),
			def("get_project", "Read a visible project by slug or name. Meta has its brief, priority, dates and visible parent. Sections hold summary, responsible, participants, tags and links. List shows visible initiatives of a product.",
				func(ctx context.Context, in getProjectIn) Envelope { return t.GetProject(ctx, in.Project) }))
	}
	if t.directory != nil {
		defs = append(defs, def("find_people", "OpsCore staff directory: people whose name or email contains every word of query, in any order (\"Роман\", \"хоменко\", \"роман хоменко\", part of an email) — the same search as the person pickers in the UI. Rows: email, name, position, department, assignable (whether the caller may make them responsible). Use the email in responsible / reviewer; a name there works too when it matches exactly one person. Only accounts that can sign in: someone 1C lists without an email is not here — list_employees has them.",
			func(ctx context.Context, in findPeopleIn) Envelope { return t.FindPeople(ctx, in.Query) }))
	}
	if t.employees != nil {
		defs = append(defs, def("list_employees", "The 1C employee register (Справочник.Сотрудники) as 1C pushes it to OpsCore — every 1C-linked person, including those find_people leaves out: no_login (no email in 1C, cannot sign in) and, with state all, inactive (deleted in 1C). ref is the 1C Справочник.Сотрудники UUID (Ref_Key) that other systems (Pick and the like) keep as the employee's external_id — match on it, not on names. Filters: department (part of the unit name, any post incl. part-time), query (name / email / ref words), state. Sorted by surname, 50 per page, numbers.total is the full count. Rows: ref, name, email (if any), accountState, position and department of the main post (departmentPath when nested, partTime when the main post is a Совместитель one), posts (every post, main first) when there is more than one. No contact or HR data. System admins only — others get E-FORBIDDEN.",
			func(ctx context.Context, in listEmployeesIn) Envelope {
				return t.ListEmployees(ctx, EmployeeFilter(in))
			}))
	}
	if src, ok := t.projects.(conflictSource); ok {
		defs = append(defs, conflictTool(src))
	}
	if t.timeReports != nil {
		defs = append(defs, def("time_report", "Time logged on work tasks over a period (the profile's «Час» and the team screen's report), summed from the tasks' time entries, timer and manual alike; an entry counts on the day it started (else the day it was written) in OpsCore time, closed and archived tasks included. Beside it autoMinutes, the automatic count: time the task spent in progress (blocked and waiting for review excluded), within working hours, less the time it was deferred, each working minute shared equally between a person's tasks in progress at once; it goes to the task's current responsible. Default period: this month to today. A person's report — numbers.totalMinutes, numbers.entries, numbers.autoMinutes, then rows of kind project (project name, or none for work outside projects) and kind task (key, title, status, project, url), minutes and entries each, most time first, each with minutes, entries and autoMinutes; then a row of kind entry for each entry worth a second look (flag: truncated — cut to the 10-hour cap on one timer entry, measuredMinutes is what the clock measured; autoStopped — stopped at the end of the working day; long — a timer entry over 10 hours), with date, minutes, key and title. numbers.flaggedEntries counts them over the whole period; task and person rows carry flagged when they have any. team: true — a row per person the caller answers for (kind person: email, name, minutes, entries, autoMinutes, tasks), nobody left out for logging nothing. A task the caller can't open still counts, as one row with hidden: true. Readable for oneself, one's own people (chief, team lead) and system admins; anyone else is E-FORBIDDEN.",
			func(ctx context.Context, in TimeReportIn) Envelope { return t.TimeReport(ctx, in) }))
	}

	// Writes are a separate opt-in on top of reads (mcp.work_tasks_write).
	if t.taskWriter == nil || !t.on().WorkTasksWrite {
		return defs
	}
	firstWrite := len(defs)
	const writeNote = " Acts as the caller with exactly the rights they have in the OpsCore UI; replies with the task as it now stands. E-REJECTED / E-FORBIDDEN hints carry the server's reason — relay it, do not retry blindly."
	defs = append(defs,
		def("create_work_task", "Create a work task in draft. dependsOn takes task ids, short forms or links. Omit or pass [] for no dependencies. Needs title and a deadline (unless tagged ops). Responsible defaults to the project's, else the caller; the responsible hold the rights on the task, an author who isn't one only reads and comments. The reviewer signs the finished work off. Unless one is named it is the caller when they head or lead whoever does the work, else that person's team lead (from their own department, whatever the project); nobody on a task the caller does themselves, an ops task or an agent's, nor where there is no team lead — then the doer closes it. A subtask (parentId) is signed off by whoever holds the task it is part of. project puts it in a product or initiative by name (list_projects). A task on someone besides the caller is handed over with move_work_task → awaiting_acceptance: each of them accepts it or returns it (respond_work_task), and it reaches awaiting_start once all have accepted; until then it is the author's. A task only the caller does is released straight to awaiting_start with no acceptance; a task an agent's account files on someone is too, unless the agent asks for awaiting_acceptance explicitly (do that when the people named should be able to hand the work to someone else — after acceptance only an admin changes who does it); ops-tagged ones can go straight to in_progress."+writeNote,
			func(ctx context.Context, in createWorkTaskIn) Envelope {
				return t.CreateWorkTask(ctx, CreateWorkTaskIn(in))
			}),
		def("update_work_task", "Change a work task's title, description, why, success criteria, priority, deadline, start date, tags, responsible, reviewer, project or dependsOn. Omitted fields stay. dependsOn replaces visible dependencies, [] clears them. Hidden dependencies stay and numbers.hiddenDependenciesPreserved counts them. Who may: everyone on the task except its participants (watchers) — its author, its responsible, its reviewer — plus the chief or a team lead over its unit or over the unit of any of its responsible, its project's responsible and admins. The responsible can't change or remove an existing reviewer. Responsible, reviewer and participants change up to and including awaiting_review; a closed or archived task only an admin edits at all. Who sees the task (restricted, visibility) stays with whoever manages it. Every change is logged with the task's status at the time and the role it was made in, and shown in get_work_task."+writeNote,
			func(ctx context.Context, in updateWorkTaskIn) Envelope {
				return t.UpdateWorkTask(ctx, UpdateWorkTaskIn(in))
			}),
		def("move_work_task", "Move a work task to another status. Any status listed in meta.moves (get_work_task, and the reply of every write tool) is reachable in ONE call, however far away it is: the server makes the moves between in order and records each one, so a draft can be closed in a single call without walking it. A status outside that list is refused — don't retry it with a nearer one unless meta.moves says so. Statuses: draft → awaiting_acceptance (handed to the people named responsible, who accept it with respond_work_task; skipped when nobody else is responsible; an agent's account releasing a task it filed skips it unless it asks for awaiting_acceptance) → awaiting_start → in_progress ⇄ blocked (reason required) → awaiting_review → closed. awaiting_acceptance → draft is the author taking it back. A chief over the task's unit (or an admin) may return accepted work — from awaiting_start, in_progress or blocked — to preparation: to draft, or to awaiting_acceptance for a new round of acceptance (refused when nobody besides the author and the caller is responsible — return it to draft then); reason required, open parts and dependent tasks are left as they are and noted in a comment. Closing reviewed work is the reviewer's (or an admin's); with no reviewer the doer closes straight from work. Sending reviewed work back (awaiting_review → awaiting_start: it waits there until the doer starts it again), the doer taking their own hand-in back (awaiting_review → in_progress: the deadline stays as it was), returning to preparation and reopening a closed task (→ awaiting_review) are single deliberate moves, never a step on the way; archived only from closed."+writeNote,
			func(ctx context.Context, in moveWorkTaskIn) Envelope { return t.MoveWorkTask(ctx, MoveWorkTaskIn(in)) }),
		def("snooze_work_task", "Defer a work task until a date, or wake it. A deferred task keeps its status, its deadline and its place in every list, but stops claiming attention: it leaves Today's nudges and is marked asleep (meta.snoozedUntil). When the date arrives the server surfaces it by itself and tells the people on it — so this is how you record 'check this again on Friday' instead of writing it in a comment and hoping somebody rereads it. Put the actual check in reason: that text is what the reminder carries. A task that has come back reads meta.snoozeDue = true and stays there until somebody answers it: call this again with no until to pick it up, or with a new until to put it off further. Deferring moves no deadline and stops no escalation — a late task is still late while it sleeps. Needs progress rights (responsible, owner, chief, admin); a closed or archived task is refused."+writeNote,
			func(ctx context.Context, in snoozeWorkTaskIn) Envelope {
				return t.SnoozeWorkTask(ctx, SnoozeWorkTaskIn(in))
			}),
		def("respond_work_task", "Accept a work task handed to the caller (status awaiting_acceptance, meta.canAccept = true), or return it to its author for rework with a reason code and a note saying what is missing. A return sends the whole task back to draft; the last acceptance moves it on to awaiting_start."+writeNote,
			func(ctx context.Context, in respondWorkTaskIn) Envelope {
				return t.RespondWorkTask(ctx, in.ID, in.Decision, in.Reason, in.Note)
			}),
		def("comment_work_task", "Add a comment to a work task — progress notes, findings, the commit or link that fixed it."+writeNote,
			func(ctx context.Context, in commentWorkTaskIn) Envelope {
				return t.CommentWorkTask(ctx, in.ID, in.Text)
			}),
		def("checkin_work_task", "Post a check-in on a work task: progress since the last one and the next step (both required), optionally a metric and blockers. Needs progress rights (responsible, owner, chief, admin)."+writeNote,
			func(ctx context.Context, in checkinWorkTaskIn) Envelope {
				return t.CheckinWorkTask(ctx, CheckinWorkTaskIn(in))
			}),
		def("escalate_work_task", "Raise an escalation on a work task: level 1–3 and the reason. It shows open on the task (get_work_task, rows of kind escalation) until someone resolves it; level 3 also messages every admin and the chiefs over the task's unit in Telegram. Who may: the people on the task, its department and its chiefs."+writeNote,
			func(ctx context.Context, in escalateWorkTaskIn) Envelope {
				return t.EscalateWorkTask(ctx, in.ID, in.Level, in.Reason)
			}),
		def("resolve_escalation_work_task", "Resolve an open escalation of a work task with what was decided — the same as the form in the task's activity. Level 1 and 2 also need the new deadline the team commits to (the deadline moves, logged with via escalation); level 3 takes the resolution alone. Without escalationId the latest open one is resolved. Who resolved it is recorded and shown (resolvedBy). Who may: the responsible, the chief or a team lead over the task's unit, admins. Refusals: missing_deadline, stale_deadline (not in the future), already_resolved, esc_not_found, no_open_escalation (E-REJECTED), forbidden (E-FORBIDDEN)."+writeNote,
			func(ctx context.Context, in resolveEscalationWorkTaskIn) Envelope {
				return t.ResolveEscalationWorkTask(ctx, ResolveEscalationWorkTaskIn(in))
			}),
		def("add_step_work_task", "Add an item to a work task's checklist (steps), not done. Needs progress rights (responsible, owner, chief, admin)."+writeNote,
			func(ctx context.Context, in addStepWorkTaskIn) Envelope {
				return t.AddStepWorkTask(ctx, in.ID, in.Title)
			}),
		def("update_step_work_task", "Tick or untick a checklist item (step) of a work task, or rename it. Step ids are on the rows of kind step in get_work_task. Needs progress rights (responsible, owner, chief, admin)."+writeNote,
			func(ctx context.Context, in updateStepWorkTaskIn) Envelope {
				return t.UpdateStepWorkTask(ctx, UpdateStepWorkTaskIn(in))
			}),
		def("start_timer_work_task", "Start the caller's timer (stopwatch) on a work task — the clock bar of the task panel. One clock per person: when the caller's timer already runs anywhere, this task included, it is refused with timer_running, and meta.runningTaskId / runningTaskRef / runningTaskTitle name the task it runs on — stop that one first. The server stops a forgotten clock itself at the end of the working day. Needs progress rights (responsible, owner, chief, admin)."+writeNote,
			func(ctx context.Context, in workTaskIn) Envelope { return t.StartTimerWorkTask(ctx, in.ID) }),
		def("stop_timer_work_task", "Stop the caller's timer on a work task: the elapsed span becomes a time entry (at least 1 minute; a span past the timer cap is recorded as the cap and marked truncated), with the comment as its note. discard: true drops the span and records nothing. no_timer when the caller's timer isn't running on this task (get_running_timer says where it is). Needs progress rights."+writeNote,
			func(ctx context.Context, in stopTimerWorkTaskIn) Envelope {
				return t.StopTimerWorkTask(ctx, StopTimerWorkTaskIn(in))
			}),
		def("log_time_work_task", "Log time spent on a work task by hand, without the timer — the same as the panel's manual entry: minutes 1–1440, optionally back-dated with startedAt (a past day; a future one is refused with invalid_started_at), optionally a comment. Each call adds one entry under the caller's name; check sections.time in get_work_task first so the same hours aren't logged twice. Needs progress rights (responsible, owner, chief, admin)."+writeNote,
			func(ctx context.Context, in logTimeWorkTaskIn) Envelope {
				return t.LogTimeWorkTask(ctx, LogTimeWorkTaskIn(in))
			}),
		def("delete_time_entry_work_task", "Delete one time entry of a work task (an id from sections.time in get_work_task) — to correct a wrong amount, delete it and log the right one. The entry's author may delete it, and whoever manages the task (responsible, the chief or a team lead over its unit, admins); cannot be undone."+writeNote,
			func(ctx context.Context, in deleteTimeEntryWorkTaskIn) Envelope {
				return t.DeleteTimeEntryWorkTask(ctx, in.ID, in.EntryID)
			}),
		def("get_running_timer", "Where the caller's own timer runs right now: meta.running true with taskId, ref, title (empty when the caller can no longer open that task), url, startedAt and numbers.elapsedMinutes; or meta.running false.",
			func(ctx context.Context, _ emptyIn) Envelope { return t.GetRunningTimer(ctx) }),
		def("edit_comment_work_task", "Replace the text of a comment on a work task. Only the comment's author can."+writeNote,
			func(ctx context.Context, in editCommentWorkTaskIn) Envelope {
				return t.EditCommentWorkTask(ctx, in.ID, in.CommentID, in.Text)
			}),
		def("delete_comment_work_task", "Delete a comment on a work task, with its attached files. Only the comment's author can; cannot be undone."+writeNote,
			func(ctx context.Context, in deleteCommentWorkTaskIn) Envelope {
				return t.DeleteCommentWorkTask(ctx, in.ID, in.CommentID)
			}),
	)
	if t.files != nil {
		defs = append(defs,
			def("attach_file", "Attach a file to a work task or a project (initiative or product): a brief, an analysis, a screenshot. Name one parent, a file name with its extension, and the content as text or contentBase64, at most 2 MiB; larger files go through the web UI. Allowed by content: plain text (Markdown included), PDF, JPEG, PNG, GIF, WebP, MP4, WebM, Excel workbooks (.xlsx, .xlsm) and Word documents (.docx — not .docm with macros, not the old .doc); anything else is E-REJECTED. On a task it takes progress rights; on a project the author, a responsible or a system admin. Attaching the same name twice keeps both files. Acts as the caller with exactly the rights they have in the OpsCore UI; replies with the stored file. E-REJECTED / E-FORBIDDEN hints carry the server's reason — relay it, do not retry blindly.",
				func(ctx context.Context, in attachFileIn) Envelope { return t.AttachFile(ctx, AttachFileIn(in)) }),
			def("list_files", "The files attached directly to a work task or a project: id, name, mimeType, sizeBytes, uploadedBy, uploadedAt. Files attached to a task's comments are not listed. Use it before attach_file to avoid a duplicate.",
				func(ctx context.Context, in listFilesIn) Envelope { return t.ListFiles(ctx, in.Task, in.Project) }),
		)
	}
	if t.projectWriter != nil {
		if t.projectMap != nil && t.projects != nil {
			defs = append(defs, t.projectMapWriteDefs()...)
		}
		defs = append(defs,
			def("create_project", "Create a project: a product (a standing system — a service, an app — no dates, never completes) or an initiative (work with a goal and an end, optionally inside a product). slug is the stable handle tasks link by — the repository name for a product — unique and never changed after create; name is for people. Initiative-only fields (successCriteria, dates, product) are refused for a product. Check list_projects first: a slug can't be reused."+writeNote,
				func(ctx context.Context, in createProjectIn) Envelope {
					return t.CreateProject(ctx, CreateProjectIn(in))
				}),
			def("update_project", "Update a project by slug or name. Omitted fields stay. Use none to clear description, why, successCriteria, startDate, endDate or product. Use [] to clear tags or links. Nonempty people lists replace existing lists."+writeNote,
				func(ctx context.Context, in updateProjectIn) Envelope {
					return t.UpdateProject(ctx, UpdateProjectIn(in))
				}),
		)
	}
	return notForGuideFrom(defs, firstWrite)
}
