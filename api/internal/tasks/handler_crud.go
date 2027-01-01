package tasks

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// ---------- List ----------

const (
	// Default when no limit is specified. Fits the M2 scale (≈500–1000 tasks
	// for an active company) in a single round-trip.
	defaultListLimit = 500
	// Hard cap — refuse caller-supplied values above this.
	maxListLimit = 1000
)

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	q := Query{
		// Scoped server-side. GET /tasks used to return every task to every
		// authenticated user, with "my department" applied in the browser —
		// which meant the filter could be bypassed by calling the API
		// directly. This is the enforcement.
		Visibility:  h.visibilityFor(c),
		OwnerEmail:  r.URL.Query().Get("owner_email"),
		CreatedBy:   r.URL.Query().Get("created_by"),
		Search:      strings.TrimSpace(r.URL.Query().Get("search")),
		SearchWide:  true,
		Tags:        csvList(r.URL.Query().Get("tag")),
		LinkedBpID:  r.URL.Query().Get("linked_bp_id"),
		Responsible: r.URL.Query().Get("responsible"),
		DoneByAny:   csvList(r.URL.Query().Get("done_by")),
		WikiDoc:     strings.TrimSpace(r.URL.Query().Get("wiki_doc")),
		Limit:       defaultListLimit,
	}
	statuses := csvList(r.URL.Query().Get("status"))
	for _, s := range statuses {
		if !ValidStatus(s) {
			httpx.Error(w, http.StatusBadRequest, "invalid_status", "unknown status", map[string]any{"status": s})
			return
		}
	}
	if len(statuses) == 1 {
		q.Status = statuses[0]
	} else {
		q.Statuses = statuses
	}
	priorities := csvList(r.URL.Query().Get("priority"))
	for _, p := range priorities {
		if !ValidPriority(p) {
			httpx.Error(w, http.StatusBadRequest, "invalid_priority", "unknown priority", map[string]any{"priority": p})
			return
		}
	}
	if len(priorities) == 1 {
		q.Priority = priorities[0]
	} else {
		q.Priorities = priorities
	}
	q.Open = r.URL.Query().Get("open") == "1"
	for _, bound := range []struct {
		param string
		dst   **time.Time
	}{{"deadline_from", &q.DeadlineFrom}, {"deadline_to", &q.DeadlineTo}} {
		s := r.URL.Query().Get(bound.param)
		if s == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, s)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid_date", "dates are RFC 3339", map[string]any{"param": bound.param})
			return
		}
		at = at.UTC()
		*bound.dst = &at
	}
	if q.Search != "" {
		if us, ok := h.org.(UnitSearcher); ok {
			q.SearchUnitIDs = us.UnitsNamed(q.Search)
		}
	}
	// The Work filters' vocabulary: comma lists, any value within a field.
	// zone=1 adds the units the caller heads — the "my zone" pick.
	units := csvList(r.URL.Query().Get("unit"))
	if c != nil && r.URL.Query().Get("zone") == "1" {
		units = append(units, c.Scope...)
	}
	if len(units) > 0 {
		q.UnitIDs = units
	}
	for _, p := range csvList(r.URL.Query().Get("project")) {
		switch p {
		case "none":
			q.NoProject = true
		case "any":
			q.AnyProject = true
		default:
			q.LinkedProjectIDs = append(q.LinkedProjectIDs, p)
		}
	}
	// lens=mine is sugar for "work I'm personally on", resolved server-side so
	// the client doesn't have to know the five ways a person attaches to a
	// task. Any other value is ignored rather than rejected: an unknown lens
	// should degrade to the caller's full visible set, not to an error.
	if c != nil {
		switch r.URL.Query().Get("lens") {
		case "mine":
			q.AttachedTo = c.Email
		case "doing": // only the work the caller does (Task.IsDoneBy)
			q.DoneBy = c.Email
		case "team": // the caller's own units and their people (auth.InMyUnit)
			q.TeamUnits = withUnit(append(slices.Clone(c.Scope), c.Lead...), c.UnitID)
			if q.TeamUnits == nil {
				q.TeamUnits = []string{}
			}
			if h.team != nil {
				people, err := h.team(r.Context(), c)
				if err != nil {
					httpx.Error(w, http.StatusInternalServerError, "db_error", "team lookup failed", nil)
					return
				}
				q.TeamEmails = people
			}
		}
	}
	if s := r.URL.Query().Get("limit"); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
			if n > maxListLimit {
				n = maxListLimit
			}
			q.Limit = n
		}
	}
	if s := r.URL.Query().Get("offset"); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n >= 0 {
			q.Offset = n
		}
	}

	total, err := h.repo.Count(r.Context(), q)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "count failed", nil)
		return
	}
	// view=summary: rows without the logs only the card reads (Summary).
	var ts any
	if r.URL.Query().Get("view") == "summary" {
		ts, err = h.repo.ListSummaries(r.Context(), q)
	} else {
		ts, err = h.repo.List(r.Context(), q)
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	w.Header().Set("X-Total-Count", strconv.FormatInt(total, 10))
	w.Header().Set("X-Limit", strconv.FormatInt(q.Limit, 10))
	w.Header().Set("X-Offset", strconv.FormatInt(q.Offset, 10))
	httpx.JSON(w, http.StatusOK, ts)
}

// maxListValues bounds a comma-list filter: a done_by address is two regex
// clauses, and nobody picks fifty of anything by hand.
const maxListValues = 50

// csvList splits a comma list, dropping blanks and whatever is past maxListValues.
func csvList(s string) []string {
	var out []string
	for e := range strings.SplitSeq(s, ",") {
		if e = strings.TrimSpace(e); e != "" && len(out) < maxListValues {
			out = append(out, e)
		}
	}
	return out
}

// ---------- Create ----------

type createReq struct {
	Title           string     `json:"title"`
	Why             string     `json:"why"`
	SuccessCriteria string     `json:"successCriteria"`
	Description     string     `json:"description"`
	Priority        string     `json:"priority"`
	Deadline        *time.Time `json:"deadline"`
	StartDate       *time.Time `json:"startDate"`
	KPIBonus        float64    `json:"kpiBonus"`
	ProcessName     string     `json:"processName"`
	ProcessMacro    string     `json:"processMacro"`
	Subprocess      string     `json:"subprocess"`
	OwnerEmail      string     `json:"ownerEmail"`
	Responsible     []Person   `json:"responsible"`
	Participants    []Person   `json:"participants"`
	NotionURL       string     `json:"notionUrl"`
	Steps           []string   `json:"steps"`
	Tags            []string   `json:"tags"`
	LinkedBpID      string     `json:"linkedBpId"`
	// LinkedProjectID groups the task under a user-built Project.
	// Optional — clients omit when the task isn't part of a project.
	LinkedProjectID string `json:"linkedProjectId"`
	// Color — one of Colors, or omitted for unmarked. Only meaningful on a
	// task outside a project (Task.Color).
	Color         string         `json:"color"`
	TargetMetrics []TargetMetric `json:"targetMetrics"`
	ParentID      string         `json:"parentId"`
	// DependsOn — initial Finish-to-Start dependency list. Each id
	// must resolve to an existing task; server rejects self-deps,
	// cycles, and missing direct refs at create time.
	DependsOn []string `json:"dependsOn"`
	// WikiLinks — initial /wiki documentation refs, same shape and rules
	// as on Patch (cleanWikiLinks).
	WikiLinks []string `json:"wikiLinks"`
	// Restricted — see Task.Restricted.
	Restricted bool `json:"restricted"`
	// Visibility — see Task.Visibility. Dropped when Restricted.
	Visibility string `json:"visibility"`
	// Reviewer — who signs the work off (Task.Reviewer). Omit for the
	// default (DefaultReviewer), null for no review.
	Reviewer reviewerField `json:"reviewer"`
	// UnitID files the task under a department chosen in the form (CanRouteTo:
	// an admin, or any chief). Omit to take it from the first responsible.
	UnitID string `json:"unitId"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req createReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	// Lowered the create bar to the three fields that make a task
	// actionable: title, deadline, ≥1 responsible. why / successCriteria
	// were dropped from "required at create" in the COO-spec rev that
	// followed the competitor research — Nielsen + Capterra adoption
	// data both flag every extra required field as an adoption barrier,
	// and forcing "purpose" + "definition of done" before the row even
	// lands punished the most common case: someone catching a TODO in
	// a meeting. Both fields stay on the model and on the unpack flow,
	// so the discipline isn't lost — it's deferred to the moment when
	// the task is being actively worked on.
	if req.Title == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_title", "title required", nil)
		return
	}
	// Ops tasks (OpsTag) may be undated — "check the update log" has no
	// meaningful due date, and an invented one only feeds the escalation
	// ladder noise.
	if req.Deadline == nil && !IsOps(req.Tags) {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_deadline", "deadline required", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	// Subtask: the parent must exist and be readable — one the caller can't
	// read answers like one that isn't there. Cycle detection is unnecessary
	// at create-time (the new task has no children yet), but at Patch time we
	// have to walk up to ensure the new parent isn't a descendant of this task.
	parentID := strings.TrimSpace(req.ParentID)
	linkedProject := strings.TrimSpace(req.LinkedProjectID)
	inheritedProject := false
	var parent *Task
	if parentID != "" {
		p, err := h.repo.Get(r.Context(), parentID)
		if err != nil || !CanView(claims, p) {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_parent",
				"parent task not found", nil)
			return
		}
		parent = &p
		// Splitting a job is reshaping it: the same right as editing it.
		if !auth.CanManageTask(claims, taskZone(p)) {
			httpx.Error(w, http.StatusForbidden, "forbidden",
				"only someone who can edit the task can split it", nil)
			return
		}
		// One level. A part is somebody's piece of this job, not a job of
		// its own to split again: who does what has to stay readable on the
		// task everyone opens, and a tree of parts puts that answer two
		// screens away. The client offers no control for it; this is the
		// rule the client is drawn against.
		if p.ParentID != "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "parent_is_part",
				"a part of a task can't be split further", nil)
			return
		}
		if linkedProject == "" && p.LinkedProjectID != "" {
			linkedProject, inheritedProject = p.LinkedProjectID, true
		} else if p.ProjectRestricted && linkedProject != p.LinkedProjectID {
			httpx.Error(w, http.StatusUnprocessableEntity, "parent_project_mismatch",
				"a subtask of a task in a closed project stays in that project", nil)
			return
		}
		// Nor may a subtask lay open what its parent keeps closed.
		req.Restricted = req.Restricted || p.Restricted
	}
	// A task filed under a project: only an admin, a chief or one of the
	// project's own people may put it there, and it inherits the project's
	// people and department unless the caller chose others. Inherited people are
	// the project's own leads, so they pass the assignment gate. A subtask
	// following its parent needs no such say-so.
	var projectPeople []Person
	var projectAccess ProjectAccess
	inheritedUnit := ""
	if linkedProject != "" && h.projects != nil {
		ref, err := h.projects.ProjectRef(r.Context(), linkedProject)
		// A closed project the caller is outside of answers like a missing one.
		if errors.Is(err, ErrNotFound) || (err == nil && !auth.CanViewProject(claims, ref.Zone)) {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_project", "project not found", nil)
			return
		}
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
			return
		}
		mayAdd := CanAddToProject(claims, ref)
		if !inheritedProject && !mayAdd {
			httpx.Error(w, http.StatusForbidden, "project_forbidden",
				"only an admin, a chief or one of the project's own people can add tasks to it", nil)
			return
		}
		if ref.Zone.Restricted {
			req.Visibility = "" // the circle decides; a level would do nothing
		} else if auth.WiderVisibility(req.Visibility, ref.Visibility) {
			httpx.Error(w, http.StatusUnprocessableEntity, "visibility_exceeds_project",
				"a task can't be open to more people than its project", nil)
			return
		}
		projectAccess = ref.Access()
		// The leads pass the gate for those who run the project or its parent
		// task. Someone who only reads the parent can't drop work on them: the
		// subtask stays in the project, under the ordinary assignment rule.
		if mayAdd || (parent != nil && auth.CanProgressTask(claims, taskZone(*parent))) {
			projectPeople = ref.Responsible
			if len(req.Responsible) == 0 {
				req.Responsible = cleanPeople(ref.Responsible)
			}
		}
		if strings.TrimSpace(req.UnitID) == "" {
			inheritedUnit = ref.UnitID
		}
	}
	// Nobody named and no project to take them from: the author does it.
	if len(req.Responsible) == 0 {
		req.Responsible = []Person{{Email: claims.Email, Name: claims.Name}}
	}
	if req.Priority == "" {
		req.Priority = PriorityMedium
	}
	if !ValidPriority(req.Priority) {
		httpx.Error(w, http.StatusBadRequest, "invalid_priority", "bad priority value", nil)
		return
	}
	if !auth.ValidVisibility(req.Visibility) {
		httpx.Error(w, http.StatusBadRequest, "invalid_visibility", "visibility must be empty, chiefs or all", nil)
		return
	}

	// Creating a task is assigning it: the same gate as reassignment and
	// recurring specs, checked against each assignee's own unit. Without it
	// anyone could drop work on anyone, over REST and MCP alike.
	if !AssignableTask(claims, h.org, req.Responsible, projectPeople, projectAccess.People) {
		httpx.Error(w, http.StatusForbidden, "assign_forbidden",
			"this person is not in the org structure: only an admin, or a member of the same project, can put a task on them", nil)
		return
	}
	// The owner may move the work along, so naming one is handing out that right:
	// it takes an admin or a chief, under the same gate as naming the responsible.
	req.OwnerEmail = strings.TrimSpace(req.OwnerEmail)
	if req.OwnerEmail != "" && !(auth.IsSystemAdmin(claims) || (auth.IsChief(claims) &&
		Assignable(claims, h.org, []Person{{Email: req.OwnerEmail}}, projectPeople))) {
		httpx.Error(w, http.StatusForbidden, "owner_forbidden",
			"only an admin or a chief can name a task's owner", nil)
		return
	}
	if unit := strings.TrimSpace(req.UnitID); unit != "" && !CanRouteTo(claims, h.lookup(), unit) {
		httpx.Error(w, http.StatusForbidden, "route_forbidden",
			"only an admin or a chief can file a task under a department", nil)
		return
	}
	if inheritedUnit != "" {
		req.UnitID = inheritedUnit // checked above only when the caller chose it
	}
	reviewerOrg := ClaimsReviewerOrg(claims, h.lookup()).Within(req.Restricted, projectAccess.Restricted, projectAccess.People)
	reviewer := h.namedReviewer(r.Context(), DefaultReviewer(claims.Email, claims.Name, req.Tags, req.Responsible, reviewerOrg))
	// A part answers to its job, and the sign-off is the one rule of
	// subordination: whoever holds the job checks the part, whoever filed it.
	if parent != nil && !IsOps(req.Tags) {
		if rev := partReviewer(*parent, req.Responsible); rev != nil {
			reviewer = rev
		}
	}
	if req.Reviewer.sent() {
		var ok bool
		if reviewer, ok = req.Reviewer.person(); !ok {
			httpx.Error(w, http.StatusBadRequest, "invalid_reviewer", "reviewer must be {email, name} or null", nil)
			return
		}
		if reviewer != nil && isAmong(reviewer.Email, req.Responsible) {
			httpx.Error(w, http.StatusUnprocessableEntity, "reviewer_is_responsible",
				"the reviewer can't be one of the people doing the work", nil)
			return
		}
	}
	// Nobody lands on a closed project's task from outside its circle: they
	// could not open it. Their place in the circle is the project's call.
	if projectAccess.Restricted {
		named := append(personEmails(req.Responsible), personEmails(req.Participants)...)
		named = append(named, req.OwnerEmail, claims.Email)
		if reviewer != nil {
			named = append(named, reviewer.Email)
		}
		if out := peopleOutsideCircle(claims, named, projectAccess.People); len(out) > 0 {
			writePeopleOutside(w, out)
			return
		}
	}
	now := nowUTC()
	// KPI bonus is a managerial lever — only unit heads / system admins may
	// attach one (COO spec).
	// Rejected rather than silently zeroed, so the UI can say why.
	if req.KPIBonus > 0 && !auth.IsChief(claims) && !auth.IsSystemAdmin(claims) {
		httpx.Error(w, http.StatusForbidden, "kpi_bonus_forbidden",
			"only unit heads can attach a KPI bonus", nil)
		return
	}
	// Validate StartDate ≤ Deadline if both are set. A start after the
	// deadline is a data-entry mistake; reject early instead of letting
	// it enter the system.
	if req.StartDate != nil && req.Deadline != nil && !req.StartDate.Before(*req.Deadline) {
		httpx.Error(w, http.StatusUnprocessableEntity, "start_after_deadline",
			"start date must be before the deadline", nil)
		return
	}
	// OriginalDeadline is frozen at creation. Copy from Deadline so
	// analytics can compare initial commitment vs current state without
	// re-deriving from history. Nil for an undated ops task.
	var originalDeadline *time.Time
	if req.Deadline != nil {
		d := *req.Deadline
		originalDeadline = &d
	}
	// Pre-allocate the new ID so dep validation can reject self-refs
	// even at create time (someone copy-pasted an id into both fields).
	newID := h.repo.NewID(r.Context())
	cleanedDeps, depErr := validateDepGraph(r.Context(), h.repo, newID, req.DependsOn)
	if depErr == nil && hidesNewDep(r.Context(), h.repo, claims, cleanedDeps, nil) {
		depErr = ErrDepMissing
	}
	if depErr != nil {
		code, msg := mapDepError(depErr)
		httpx.Error(w, http.StatusUnprocessableEntity, code, msg, nil)
		return
	}
	wikiLinks, ok := cleanWikiLinks(req.WikiLinks)
	if !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_wiki_link",
			"wiki links must be article:<slug> or doc:<id>, at most 20", nil)
		return
	}
	color := strings.TrimSpace(req.Color)
	if color != "" && !ValidColor(color) {
		httpx.Error(w, http.StatusBadRequest, "invalid_color", "bad colour value", nil)
		return
	}
	t := Task{
		ID:                newID,
		Title:             req.Title,
		Why:               req.Why,
		SuccessCriteria:   req.SuccessCriteria,
		Description:       req.Description,
		Status:            StatusDraft,
		Priority:          req.Priority,
		Deadline:          req.Deadline,
		StartDate:         req.StartDate,
		OriginalDeadline:  originalDeadline,
		KPIBonus:          req.KPIBonus,
		ProcessName:       req.ProcessName,
		ProcessMacro:      req.ProcessMacro,
		Subprocess:        strings.TrimSpace(req.Subprocess),
		OwnerMacroRole:    h.resolveMacro(r.Context(), req.ProcessMacro),
		UnitID:            h.unitForNewTask(claims, req),
		OwnerEmail:        req.OwnerEmail,
		Responsible:       req.Responsible,
		Participants:      cleanPeople(req.Participants),
		Watchers:          []Person{},
		Reviewer:          reviewer,
		NotionURL:         req.NotionURL,
		Tags:              cleanTags(req.Tags),
		LinkedBpID:        req.LinkedBpID,
		LinkedProjectID:   linkedProject,
		Color:             color,
		TargetMetrics:     cleanTargetMetrics(req.TargetMetrics),
		Steps:             stepsFromTitles(req.Steps),
		Checkins:          []Checkin{},
		Escalations:       []Escalation{},
		Comments:          []Comment{},
		History:           []HistoryItem{{To: StatusDraft, By: claims.Email, ByName: claims.Name, At: now}},
		ParentID:          parentID,
		ParentLeads:       parentLeads(parent),
		DependsOn:         cleanedDeps,
		WikiLinks:         wikiLinks,
		Restricted:        req.Restricted,
		Visibility:        visibilityUnlessRestricted(req.Visibility, req.Restricted),
		ProjectVisibility: projectAccess.Visibility,
		ProjectRestricted: projectAccess.Restricted,
		ProjectPeople:     projectAccess.People,
		ProjectLeads:      projectAccess.Leads,
		CreatedBy:         claims.Email,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := h.repo.Insert(r.Context(), t); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcastTask(realtime.EventTaskCreated, t)
	// What the job gains by being split: its new part's doer among its
	// participants, and the sign-off a coordinator's own job was born without.
	if parent != nil {
		h.jobGainedPart(r.Context(), parent.ID, t.Responsible)
	}
	// Fan "you were assigned" inbox rows to every responsible that
	// isn't the creator. Participants deliberately get NOTHING here —
	// COO notification policy: by default only the author and the
	// responsible hear about a task; participants are pinged solely
	// when someone @mentions them. Sink is best-effort — the task is
	// already saved.
	if h.mentions != nil {
		assignedResp := emailsExcept(personEmails(t.Responsible), claims.Email)
		if len(assignedResp) > 0 {
			_ = h.mentions.WriteAssigned(r.Context(), t.ID, t.Title, claims.Email, claims.Name, "responsible", assignedResp)
		}
	}
	httpx.JSON(w, http.StatusCreated, t)
}

// changedRecipients builds the audience for a "task changed" inbox
// ping: responsible[] plus the creator (COO policy — the author hears
// about changes by default), de-duped, minus the actor who made the
// change. Participants are deliberately absent — they only hear via
// @mentions.
func changedRecipients(t Task, actorEmail, chiefEmail string) []string {
	out := personEmails(t.Responsible)
	// The author and the chief accountable for the unit both need to know,
	// and neither is necessarily on the task. Passed in rather than resolved
	// here so this stays a pure function of its arguments.
	for _, extra := range []string{t.CreatedBy, chiefEmail} {
		out = appendMissing(out, extra)
	}
	return emailsExcept(out, actorEmail)
}

// samePeople reports whether two lists name the same people, in any order
// (case-insensitive, blanks and repeats ignored).
func samePeople(a, b []Person) bool {
	x, y := personEmails(a), personEmails(b)
	if len(x) != len(y) {
		return false
	}
	return len(intersectEmails(x, y)) == len(x)
}

// intersectEmails keeps the addresses of a that are also in b
// (case-insensitive).
func intersectEmails(a, b []string) []string {
	var out []string
	for _, e := range a {
		for _, x := range b {
			if strings.EqualFold(e, x) {
				out = append(out, e)
				break
			}
		}
	}
	return out
}

// appendMissing adds email to the list unless it is empty or already there
// (case-insensitive).
func appendMissing(list []string, email string) []string {
	if email == "" {
		return list
	}
	for _, e := range list {
		if strings.EqualFold(e, email) {
			return list
		}
	}
	return append(list, email)
}

// personEmails extracts the email field from a Person slice,
// lower-cased and de-duped. Empty emails are dropped.
func personEmails(ppl []Person) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ppl))
	for _, p := range ppl {
		e := strings.ToLower(strings.TrimSpace(p.Email))
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	return out
}

// emailsExcept returns `in` minus the single email `skip`, case-
// insensitive. Used to drop the actor from a notification recipient
// list — no one wants a "you assigned yourself" ping.
func emailsExcept(in []string, skip string) []string {
	s := strings.ToLower(strings.TrimSpace(skip))
	out := make([]string, 0, len(in))
	for _, e := range in {
		if strings.ToLower(e) == s {
			continue
		}
		out = append(out, e)
	}
	return out
}

// newEmails returns the entries of `after` absent from `before`,
// case-insensitive — who was added by a list replacement.
func newEmails(before, after []string) []string {
	had := make(map[string]bool, len(before))
	for _, e := range before {
		had[strings.ToLower(e)] = true
	}
	out := make([]string, 0, len(after))
	for _, e := range after {
		if !had[strings.ToLower(e)] {
			out = append(out, e)
		}
	}
	return out
}

// cleanPeople drops entries with no email and de-duplicates by email
// (lower-cased). Used for participants[] where the wire payload comes
// straight from the picker — keeps the list tidy without forcing the
// frontend to do server-side dedup logic.
func cleanPeople(in []Person) []Person {
	if len(in) == 0 {
		return []Person{}
	}
	seen := map[string]bool{}
	out := make([]Person, 0, len(in))
	for _, p := range in {
		em := strings.ToLower(strings.TrimSpace(p.Email))
		if em == "" || seen[em] {
			continue
		}
		seen[em] = true
		out = append(out, p)
	}
	return out
}

// cleanTags drops empty entries and duplicates while preserving order. The
// task model treats tags as a set — keeping them unique avoids the kanban
// chip rendering the same label twice.
func cleanTags(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// cleanTargetMetrics trims and drops entries whose Name is empty after
// trim. Returns a non-nil slice so the JSON encodes [] rather than null
// when the caller passed an array but every entry was blank — matters
// for the patch-clear path, where the wire shape stays consistent.
func cleanTargetMetrics(in []TargetMetric) []TargetMetric {
	out := make([]TargetMetric, 0, len(in))
	for _, m := range in {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			continue
		}
		out = append(out, TargetMetric{
			Name:  name,
			Value: m.Value,
			Unit:  strings.TrimSpace(m.Unit),
		})
	}
	return out
}

func stepsFromTitles(titles []string) []Step {
	out := make([]Step, 0, len(titles))
	for _, tt := range titles {
		if tt == "" {
			continue
		}
		out = append(out, Step{ID: "s" + uuid.NewString(), Title: tt})
	}
	return out
}

// ---------- Get ----------

// Get returns one task, gated by the same rule that scopes the list.
//
// The two must agree: repo.go documents that a task readable here but absent
// from GET /tasks is a bug, and for a long time every authenticated user could
// read any task by id — including its history, comments and kpiBonus.
//
// A caller who may not see the task gets 404, not 403. Distinguishing "exists
// but forbidden" from "does not exist" would let anyone enumerate task ids.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	t, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !CanView(claims, t) {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

// ---------- Patch ----------

type patchReq struct {
	// Title — rename in place (inline edit in the task panel). Must be
	// non-empty after trim; a task can't lose its name.
	Title *string `json:"title"`
	// Description — the rich-text body, stored as sent exactly like on
	// Create (Angular sanitises it at render). Empty string clears.
	Description *string `json:"description"`
	// Why / SuccessCriteria — purpose and definition of done, editable in
	// place instead of only through unpack. Unpack requires both, so an
	// unpacked task may not have either cleared.
	Why             *string `json:"why"`
	SuccessCriteria *string `json:"successCriteria"`
	// Priority — one of the ValidPriority values (same check as Create).
	Priority *string `json:"priority"`
	// Deadline — set a new deadline. Clearing is not allowed (deadline
	// is required at create and the escalation machinery keys off it),
	// so the wire shape is a plain pointer: omitted = no-op, value =
	// set. OriginalDeadline stays frozen, preserving the audit trail.
	Deadline   *time.Time `json:"deadline"`
	Tags       *[]string  `json:"tags"`
	LinkedBpID *string    `json:"linkedBpId"`
	// TargetMetrics — full replacement on patch. Pointer-to-slice so we
	// can distinguish omitted (no-op) from [] (clear) from set.
	TargetMetrics *[]TargetMetric `json:"targetMetrics"`
	// StartDate has three states on the wire: omitted (no-op), null (clear),
	// or a value (set). OriginalDeadline is deliberately absent — it's frozen
	// at creation and immutable.
	StartDate startDateField `json:"startDate"`
	// ParentID — re-parent a subtask, or clear (empty string) to make
	// it a top-level task. Validated against existence + cycle.
	ParentID *string `json:"parentId"`
	// LinkedProjectID — move the task into / out of a Project. Empty
	// string clears the link; a non-empty value sets it. Server does
	// NOT validate that the target project exists at write time —
	// keeps the path simple and matches LinkedBpID's permissive shape.
	LinkedProjectID *string `json:"linkedProjectId"`
	// Color — one of Colors, or "" to clear the mark (Task.Color).
	Color *string `json:"color"`
	// DependsOn — full replacement of the Finish-to-Start dependency
	// list. Pass [] to clear, omit to keep current. Server dedupes,
	// rejects self-refs / cycles / missing direct ids (422).
	DependsOn *[]string `json:"dependsOn"`
	// Participants — full replacement on patch. Pass [] to clear,
	// omit to keep current. De-duped by email server-side.
	Participants *[]Person `json:"participants"`
	// Responsible — reassign the task. Full replacement; must stay
	// non-empty, since a task with nobody responsible is unactionable (the
	// same rule Create enforces).
	//
	// Until now there was no mutation path for this field at all: a task's
	// assignee was fixed at creation, which made moving work between people
	// or departments impossible without deleting and recreating it.
	Responsible *[]Person `json:"responsible"`
	// UnitID — move the task to a different org unit. Empty string clears
	// the routing. Gated separately by CanAssignTask against the *target*
	// unit, so a chief can pull work into a team they run but not push it
	// into one they don't.
	UnitID *string `json:"unitId"`
	// WikiLinks — full replacement of the /wiki documentation refs. Pass
	// [] to clear, omit to keep current. See cleanWikiLinks for the shape.
	WikiLinks *[]string `json:"wikiLinks"`
	// Restricted — open or close the task (Task.Restricted): whoever manages it.
	Restricted *bool `json:"restricted"`
	// Visibility — widen who may read the task (Task.Visibility); "" is the
	// unit rule alone. Dropped while restricted.
	Visibility *string `json:"visibility"`
	// Reviewer — change who signs the work off; null clears it, so the
	// task closes without review. Same manage gate as the rest of the
	// patch: the author's call, not the assignee's.
	Reviewer reviewerField `json:"reviewer"`
}

// startDateField is the wire shape of `startDate` on patch. A plain **time.Time
// can't carry it: encoding/json sets the outer pointer to nil on null, which
// made a request to clear the date look like one that never mentioned it.
type startDateField struct {
	sent bool
	at   *time.Time
}

func (f *startDateField) UnmarshalJSON(b []byte) error {
	f.sent = true
	f.at = nil
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return nil
	}
	return json.Unmarshal(b, &f.at)
}

// after is the start date in effect once the patch applies to current.
func (f startDateField) after(current *time.Time) *time.Time {
	if f.sent {
		return f.at
	}
	return current
}

// maxWikiLinks caps the list — it is a pointer to the reading, not a
// bibliography, and an unbounded array is an unbounded document.
const maxWikiLinks = 20

var (
	wikiArticleRef = regexp.MustCompile(`^article:[a-z0-9][a-z0-9-]{0,63}$`)
	wikiDocRef     = regexp.MustCompile(`^doc:DC[0-9a-fA-F-]{1,64}(#[\p{L}\p{N}-]{1,80})?$`)
)

// cleanWikiLinks trims and de-dupes refs, keeping input order. Any ref
// that is not "article:<slug>", "doc:<DC id>" or "doc:<DC id>#<anchor>" (a
// section of the document — a review report's finding, documents.
// BuildReviewOutline) fails the whole patch:
// unlike a dangling 1C reference these are picked from our own lists, so
// a malformed one is a client bug, not data arriving out of order.
// Existence is deliberately not checked — handbook articles are static
// assets the API never sees, and a deleted document should read as
// "unresolved" on the task rather than block an unrelated edit.
func cleanWikiLinks(in []string) ([]string, bool) {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, ref := range in {
		ref = strings.TrimSpace(ref)
		if ref == "" || seen[ref] {
			continue
		}
		if !wikiArticleRef.MatchString(ref) && !wikiDocRef.MatchString(ref) {
			return nil, false
		}
		seen[ref] = true
		out = append(out, ref)
	}
	return out, len(out) <= maxWikiLinks
}

// Patch updates fields that don't fit the move/unpack/checkin/escalation
// flows: title, description, why, success criteria, tags, linked BP id,
// target metric, start date, parent id, linked project id, dependency list,
// and participants. Permissions: CanEditTask (whoever manages it, plus its
// author and reviewer); who sees it takes CanManageTask, its people the
// CanChange* gates. Every change is logged with the caller's role and the
// task's status (deadline_changes, people_changes, field_changes).
func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req patchReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	t, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanEditTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the people on the task or a chief or team lead over it can edit it", nil)
		return
	}
	// Who sees the task stays with whoever manages it.
	if (req.Restricted != nil && *req.Restricted != t.Restricted ||
		req.Visibility != nil && *req.Visibility != t.Visibility) && !auth.CanManageTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the responsible or a chief over this task can change who sees it", nil)
		return
	}
	// Taking the task out of its project or off its job drops the rights the
	// project's leads and the job's holders have on it: that is whoever
	// manages the task, like who sees it. Filing it into one stays an edit.
	if leavesHolder(req.LinkedProjectID, t.LinkedProjectID) || leavesHolder(req.ParentID, t.ParentID) {
		if !auth.CanManageTask(claims, taskZone(t)) {
			httpx.Error(w, http.StatusForbidden, "forbidden",
				"only the responsible or a chief over this task can take it out of its project or job", nil)
			return
		}
	}
	// The sign-off exists to check the responsible's work, so they can't take it off.
	if req.Reviewer.sent() && !auth.CanChangeReviewer(claims, taskZone(t)) {
		if next, ok := req.Reviewer.person(); ok && !sameReviewer(t.Reviewer, next) {
			httpx.Error(w, http.StatusForbidden, "reviewer_forbidden",
				"the people doing the work can't change who checks it; on a closed task only an admin can", nil)
			return
		}
	}
	// A closed task keeps its people. A list sent back unchanged (a whole form
	// saved) is not a change.
	if req.Responsible != nil && !samePeople(*req.Responsible, t.Responsible) &&
		!auth.CanChangeResponsible(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "responsible_locked",
			"the task is closed: only an admin can change who does it", nil)
		return
	}
	if req.Participants != nil && !samePeople(*req.Participants, t.Participants) &&
		!auth.CanChangeParticipants(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "participants_locked",
			"the task is closed: only an admin can change who is on it", nil)
		return
	}
	// Moving the task between departments is a second, narrower gate on top of
	// the edit gate, checked against the unit it is moving *to*. Handing the work
	// to another department's chief takes the task there, unless the caller chose
	// the unit themselves.
	if req.Responsible != nil && req.UnitID == nil {
		if unit := handOffUnit(claims, h.lookup(), *req.Responsible, t.Responsible); unit != "" {
			req.UnitID = &unit
		}
	}
	if req.UnitID != nil {
		if !CanRouteTo(claims, h.lookup(), strings.TrimSpace(*req.UnitID)) {
			httpx.Error(w, http.StatusForbidden, "forbidden",
				"only an admin or a chief over the target unit can reassign this task", nil)
			return
		}
	}
	visibilityMoved := req.Visibility != nil && *req.Visibility != t.Visibility
	if req.Visibility != nil && !auth.ValidVisibility(*req.Visibility) {
		httpx.Error(w, http.StatusBadRequest, "invalid_visibility", "visibility must be empty, chiefs or all", nil)
		return
	}
	set := bson.M{"updated_at": nowUTC()}
	if req.Restricted != nil {
		set["restricted"] = *req.Restricted
	}
	if req.Restricted != nil || req.Visibility != nil {
		level := t.Visibility
		if req.Visibility != nil {
			level = *req.Visibility
		}
		restricted := t.Restricted
		if req.Restricted != nil {
			restricted = *req.Restricted
		}
		set["visibility"] = visibilityUnlessRestricted(level, restricted)
	}
	if req.Responsible != nil {
		resp := cleanPeople(*req.Responsible)
		if len(resp) == 0 {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_responsible",
				"a task needs at least one responsible person", nil)
			return
		}
		set["responsible"] = resp
		// The author handing their own task to others becomes its reviewer,
		// unless this same request says who reviews.
		if !req.Reviewer.sent() {
			if rev := handedOffReviewer(t, resp, h.authorReviewerOrg(claims, t)); rev != nil {
				set["reviewer"] = h.namedReviewer(r.Context(), rev)
			}
		}
	}
	if req.UnitID != nil {
		set["unit_id"] = strings.TrimSpace(*req.UnitID)
	}
	if req.Reviewer.sent() {
		rev, ok := req.Reviewer.person()
		if !ok {
			httpx.Error(w, http.StatusBadRequest, "invalid_reviewer", "reviewer must be {email, name} or null", nil)
			return
		}
		set["reviewer"] = rev
	}
	// Checked against the people in effect after this patch — the request
	// may change the reviewer and the responsible at once.
	if rev, resp := effectiveReviewer(t, set), effectiveResponsible(t, set); rev != nil && isAmong(rev.Email, resp) {
		if req.Reviewer.sent() || req.Responsible != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "reviewer_is_responsible",
				"the reviewer can't be one of the people doing the work", nil)
			return
		}
	}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_title", "title required", nil)
			return
		}
		set["title"] = title
	}
	if req.Description != nil {
		set["description"] = strings.TrimSpace(*req.Description)
	}
	for _, f := range []struct {
		val   *string
		field string
	}{{req.Why, "why"}, {req.SuccessCriteria, "success_criteria"}} {
		if f.val == nil {
			continue
		}
		v := strings.TrimSpace(*f.val)
		if v == "" && t.IsUnpacked {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_purpose",
				"an unpacked task must keep why and successCriteria", nil)
			return
		}
		set[f.field] = v
	}
	if req.Priority != nil {
		if !ValidPriority(*req.Priority) {
			httpx.Error(w, http.StatusBadRequest, "invalid_priority", "bad priority value", nil)
			return
		}
		set["priority"] = *req.Priority
	}
	if req.Color != nil {
		v := strings.TrimSpace(*req.Color)
		if v != "" && !ValidColor(v) {
			httpx.Error(w, http.StatusBadRequest, "invalid_color", "bad colour value", nil)
			return
		}
		set["color"] = v
	}
	if req.Deadline != nil {
		// Validate against the start date that will be in effect after
		// this patch — the request may move both fields at once.
		effStart := req.StartDate.after(t.StartDate)
		if effStart != nil && !effStart.Before(*req.Deadline) {
			httpx.Error(w, http.StatusUnprocessableEntity, "start_after_deadline",
				"start date must be before the deadline", nil)
			return
		}
		set["deadline"] = *req.Deadline
	}
	var push bson.M
	moved, didMove := DeadlineChange{}, false
	if req.Deadline != nil {
		if moved, didMove = newDeadlineChange(t.Deadline, *req.Deadline, DeadlineViaEdit, "", claims, nowUTC()); didMove {
			moved.Status, moved.Role = changeStamp(claims, t)
			push = bson.M{"deadline_changes": moved}
		}
	}
	if req.Tags != nil {
		set["tags"] = cleanTags(*req.Tags)
	}
	if req.LinkedBpID != nil {
		set["linked_bp_id"] = *req.LinkedBpID
	}
	// The project access in effect after this patch.
	access := ProjectAccess{Visibility: t.ProjectVisibility, Restricted: t.ProjectRestricted, People: t.ProjectPeople, Leads: t.ProjectLeads}
	linkedProject := t.LinkedProjectID
	filed := false
	if req.LinkedProjectID != nil {
		pid := strings.TrimSpace(*req.LinkedProjectID)
		if pid != t.LinkedProjectID && t.ProjectRestricted {
			// Leaving a closed project is its editors' call, and the task stays
			// closed on its own: its contents were the circle's, and moving it
			// must not publish them to a department.
			if !h.canLeaveProject(r.Context(), claims, t) {
				httpx.Error(w, http.StatusForbidden, "project_forbidden",
					"only those who edit this closed project can take a task out of it", nil)
				return
			}
			set["restricted"] = true
			set["visibility"] = ""
		}
		if pid != "" && pid != t.LinkedProjectID && h.projects != nil {
			ref, err := h.projects.ProjectRef(r.Context(), pid)
			if errors.Is(err, ErrNotFound) || (err == nil && !auth.CanViewProject(claims, ref.Zone)) {
				httpx.Error(w, http.StatusUnprocessableEntity, "invalid_project", "project not found", nil)
				return
			}
			if err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
				return
			}
			if !CanAddToProject(claims, ref) {
				httpx.Error(w, http.StatusForbidden, "project_forbidden",
					"only an admin, a chief or one of the project's own people can add tasks to it", nil)
				return
			}
			access = ref.Access()
			filed = true
		}
		if pid == "" {
			access = ProjectAccess{}
		}
		linkedProject = pid
		set["project_visibility"] = access.Visibility
		set["project_restricted"] = access.Restricted
		set["project_people"] = access.People
		set["project_leads"] = access.Leads
		set["linked_project_id"] = pid
	}
	// Each newly added assignee must be someone the caller may put work on,
	// judged against the project the task is in *once this patch lands*: the
	// circle a task is leaving must not be the one that admits a newcomer, and
	// a member of the project it is moving into must pass. Hence here, where
	// `access` is settled, rather than beside the other gates above.
	if req.Responsible != nil && !AssignableTask(claims, h.org, *req.Responsible, t.Responsible, access.People) {
		httpx.Error(w, http.StatusForbidden, "assign_forbidden",
			"this person is not in the org structure: only an admin, or a member of the same project, can put a task on them", nil)
		return
	}
	// A task's own level never exceeds its project's. Asking for more is refused;
	// a task arriving with more comes down to the project's level. A closed
	// project ignores levels, so none stays stored.
	if linkedProject != "" {
		own := t.Visibility
		if v, ok := set["visibility"].(string); ok {
			own = v
		}
		switch {
		case access.Restricted:
			if own != "" {
				set["visibility"] = ""
			}
		case auth.WiderVisibility(own, access.Visibility):
			if visibilityMoved {
				httpx.Error(w, http.StatusUnprocessableEntity, "visibility_exceeds_project",
					"a task can't be open to more people than its project", nil)
				return
			}
			if filed {
				set["visibility"] = access.Visibility
			}
		}
	}
	if req.DependsOn != nil {
		cleaned, derr := validateDepGraph(r.Context(), h.repo, t.ID, *req.DependsOn)
		if derr == nil && hidesNewDep(r.Context(), h.repo, claims, cleaned, t.DependsOn) {
			derr = ErrDepMissing
		}
		if derr != nil {
			code, msg := mapDepError(derr)
			httpx.Error(w, http.StatusUnprocessableEntity, code, msg, nil)
			return
		}
		set["depends_on"] = cleaned
	}
	if req.TargetMetrics != nil {
		// Pointer non-nil ⇒ caller is replacing the list. cleanTargetMetrics
		// drops blank-name entries; an all-blank input therefore writes an
		// empty array (== "no targets") rather than leaving the previous
		// values in place — same intent as the old "{name:''} clears" rule
		// generalised to N rows.
		set["target_metrics"] = cleanTargetMetrics(*req.TargetMetrics)
	}
	if req.StartDate.sent {
		if req.StartDate.at == nil {
			set["start_date"] = nil
		} else {
			// Belt-and-suspenders: if the patch supplies a start date
			// past the deadline in effect after this patch, reject —
			// same rule as Create.
			effDeadline := t.Deadline
			if req.Deadline != nil {
				effDeadline = req.Deadline
			}
			if effDeadline != nil && !req.StartDate.at.Before(*effDeadline) {
				httpx.Error(w, http.StatusUnprocessableEntity, "start_after_deadline",
					"start date must be before the deadline", nil)
				return
			}
			set["start_date"] = *req.StartDate.at
		}
	}
	if req.Participants != nil {
		set["participants"] = cleanPeople(*req.Participants)
	}
	if req.WikiLinks != nil {
		links, ok := cleanWikiLinks(*req.WikiLinks)
		if !ok {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_wiki_link",
				"wiki links must be article:<slug> or doc:<id>, at most 20", nil)
			return
		}
		set["wiki_links"] = links
	}
	if req.ParentID != nil {
		newParent := strings.TrimSpace(*req.ParentID)
		if newParent == "" {
			set["parent_id"] = ""
			set["parent_leads"] = []string{} // no job above it any more
		} else if newParent == t.ID {
			httpx.Error(w, http.StatusUnprocessableEntity, "self_parent",
				"a task can't be its own parent", nil)
			return
		} else {
			// Walk up from newParent — if we hit t.ID anywhere, the
			// re-parent would create a cycle (newParent is a descendant
			// of t).
			ancestor := newParent
			for hops := 0; hops < 100; hops++ {
				p, err := h.repo.Get(r.Context(), ancestor)
				// A parent the caller can't read answers like a missing one;
				// the rest of the chain only serves the cycle check.
				if err != nil || (hops == 0 && !CanView(claims, p)) {
					httpx.Error(w, http.StatusUnprocessableEntity, "invalid_parent",
						"parent task not found", nil)
					return
				}
				if hops == 0 && !auth.CanManageTask(claims, taskZone(p)) {
					httpx.Error(w, http.StatusForbidden, "forbidden",
						"only someone who can edit the task can split it", nil)
					return
				}
				if hops == 0 {
					set["parent_leads"] = jobHolders(p)
				}
				if hops == 0 && p.ParentID != "" {
					httpx.Error(w, http.StatusUnprocessableEntity, "parent_is_part",
						"a part of a task can't be split further", nil)
					return
				}
				if hops == 0 && p.ProjectRestricted && p.LinkedProjectID != linkedProject {
					httpx.Error(w, http.StatusUnprocessableEntity, "parent_project_mismatch",
						"a subtask of a task in a closed project stays in that project", nil)
					return
				}
				if p.ParentID == "" {
					break
				}
				if p.ParentID == t.ID {
					httpx.Error(w, http.StatusUnprocessableEntity, "cycle",
						"this re-parent would create a cycle", nil)
					return
				}
				ancestor = p.ParentID
			}
			set["parent_id"] = newParent
		}
	}
	// Whoever this patch puts on a closed project's task must be in its circle
	// — everyone on the task when it is only now being filed there.
	if access.Restricted {
		named := addedPeople(t, set)
		if filed {
			named = append(named, namedOnTask(t)...)
		}
		if out := peopleOutsideCircle(claims, named, access.People); len(out) > 0 {
			writePeopleOutside(w, out)
			return
		}
	}
	if len(set) == 1 {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "no fields to update", nil)
		return
	}
	peopleMoved := peopleChanges(t, set, claims, nowUTC())
	if len(peopleMoved) > 0 {
		if push == nil {
			push = bson.M{}
		}
		push["people_changes"] = bson.M{"$each": peopleMoved}
	}
	if edited := fieldChanges(t, set, claims, nowUTC()); len(edited) > 0 {
		if push == nil {
			push = bson.M{}
		}
		push["field_changes"] = bson.M{"$each": edited}
	}
	if expected, ok := r.Context().Value(expectedDependenciesKey{}).([]string); ok && req.DependsOn != nil {
		cond := bson.M{"depends_on": expected}
		if len(expected) == 0 {
			cond = bson.M{"$or": bson.A{bson.M{"depends_on": nil}, bson.M{"depends_on": bson.M{"$size": 0}}}}
		}
		update := bson.M{"$set": set}
		if len(push) > 0 {
			update["$push"] = push
		}
		matched, err := h.repo.UpdateWhere(r.Context(), id, cond, update)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
		if !matched {
			httpx.Error(w, http.StatusConflict, "dependencies_changed", "dependencies changed, reload the task and retry", nil)
			return
		}
	} else if err := h.repo.Update(r.Context(), id, set, push); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	if didMove {
		h.clearAutoEscalations(r.Context(), t, newActivity(activityDeadline, claims.Name, claims.Email, moved.At))
	}
	updated, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	// Who holds this job decides on its parts, so the copy they read it
	// through follows the list. Best-effort: the patch itself is done, and the
	// boot sync picks up whatever a failure here left behind.
	if _, ok := set["responsible"]; ok {
		if err := h.repo.SetParentLeads(r.Context(), id, jobHolders(updated)); err != nil {
			slog.Warn("parts not told who holds the job now", "task_id", id, "err", err)
		}
	}
	// A task waiting for acceptance waits for whoever is named now: dropping
	// the last person yet to accept leaves nobody to wait for, and someone
	// newly named has to accept it too.
	var askedToAccept []string
	if _, ok := set["responsible"]; ok && updated.Status == StatusAwaitingAcceptance {
		askedToAccept = emailsExcept(intersectEmails(
			newEmails(personEmails(t.Responsible), personEmails(updated.Responsible)),
			updated.PendingAcceptors()), claims.Email)
		if u2, done, err := h.completeAcceptance(r.Context(), updated, claims); err != nil {
			slog.Warn("acceptance not completed after edit", "task_id", id, "err", err)
		} else {
			updated = u2
			if done {
				// Nobody left to wait for: the people on it learn it is theirs.
				if sent, ok := updated.roundSent(); ok {
					h.pushAcceptance(updated, sent, changeAcceptanceCompleted, nil,
						emailsExcept(appendMissing(personEmails(updated.Responsible), sent.By), claims.Email), claims)
				}
			}
		}
		if sent, ok := updated.roundSent(); ok && len(askedToAccept) > 0 && updated.Status == StatusAwaitingAcceptance {
			h.pushAcceptance(updated, sent, changeAcceptanceRequested,
				map[string]string{"round": strconv.Itoa(sent.Round)}, askedToAccept, claims)
		}
	}
	// Changed in substance after someone accepted it: everyone accepts again,
	// told so on its own rather than through the generic "changed" ping.
	updated, toldOfReset := h.reopenAcceptance(r.Context(), t, updated, claims)
	h.broadcastTask(realtime.EventTaskUpdated, updated)
	// The chiefs hear about a moved deadline on its own — from, to, and how
	// many times now — so they are left out of the generic "changed" ping.
	var toldOfDeadline []string
	if didMove {
		toldOfDeadline = h.notifyDeadlineMoved(updated, moved, claims)
	}
	toldOfPeople := h.notifyPeopleChanged(updated, peopleMoved, claims)
	toggled := req.Restricted != nil && *req.Restricted != t.Restricted ||
		req.LinkedProjectID != nil ||
		taskZone(updated).Visibility != taskZone(t).Visibility
	audienceMoved := updated.Closed() && (req.Responsible != nil || req.Participants != nil || req.UnitID != nil)
	if toggled || audienceMoved {
		// People who just lost (or gained) sight of the task get no task
		// event for it — tell every client to refetch its scoped lists.
		h.broadcast(realtime.EventTasksReload, nil)
	}
	// Inbox trigger — changed. Best-effort, never blocks or fails the
	// patch. COO notification policy: by default the responsible AND
	// the author hear about changes; participants hear nothing unless
	// @mentioned (the "added as participant" ping was dropped together
	// with the create-time one — being looped in for visibility isn't
	// an event worth interrupting someone for).
	if h.mentions != nil {
		// People who just became responsible get the same "you were
		// assigned" row Create sends, and are left out of the generic
		// "changed" ping below so they don't hear about it twice.
		var assigned []string
		if req.Responsible != nil {
			assigned = emailsExcept(newEmails(personEmails(t.Responsible), personEmails(updated.Responsible)), claims.Email)
			for _, e := range askedToAccept {
				assigned = emailsExcept(assigned, e)
			}
			if len(assigned) > 0 {
				_ = h.mentions.WriteAssigned(r.Context(), updated.ID, updated.Title, claims.Email, claims.Name, "responsible", assigned)
			}
		}
		if fields := summariseChanges(req); len(fields) > 0 {
			recipients := changedRecipients(updated, claims.Email, h.chiefEmailFor(updated))
			for _, e := range append(append(assigned, toldOfReset...), toldOfPeople...) {
				recipients = emailsExcept(recipients, e)
			}
			if len(fields) == 1 && fields[0] == "deadline" {
				for _, e := range toldOfDeadline {
					recipients = emailsExcept(recipients, e)
				}
			}
			if len(recipients) > 0 {
				_ = h.mentions.WriteChanged(r.Context(), updated.ID, updated.Title, claims.Email, claims.Name,
					changeFields, map[string]string{"fields": strings.Join(fields, ",")}, recipients)
			}
		}
	}
	httpx.JSON(w, http.StatusOK, updated)
}

// summariseChanges lists which fields landed on a Patch, as codes the
// client translates (`notifications.field.*`) rather than as English
// words — the reader's language is not knowable here. An empty slice
// means "nothing notification-worthy changed" (e.g. only tags or
// target metric — quality-of-life edits that don't deserve a fan-out).
func summariseChanges(req patchReq) []string {
	bits := make([]string, 0, 4)
	if req.Title != nil {
		bits = append(bits, "title")
	}
	if req.Description != nil {
		bits = append(bits, "description")
	}
	if req.Why != nil {
		bits = append(bits, "why")
	}
	if req.SuccessCriteria != nil {
		bits = append(bits, "successCriteria")
	}
	if req.Deadline != nil {
		bits = append(bits, "deadline")
	}
	if req.Priority != nil {
		bits = append(bits, "priority")
	}
	if req.StartDate.sent {
		bits = append(bits, "startDate")
	}
	if req.ParentID != nil {
		bits = append(bits, "parentTask")
	}
	if req.Participants != nil {
		bits = append(bits, "participants")
	}
	if req.Responsible != nil {
		bits = append(bits, "responsible")
	}
	if req.UnitID != nil {
		bits = append(bits, "unit")
	}
	if req.Reviewer.sent() {
		bits = append(bits, "reviewer")
	}
	if req.LinkedProjectID != nil {
		bits = append(bits, "project")
	}
	if req.Color != nil {
		bits = append(bits, "color")
	}
	if req.DependsOn != nil {
		bits = append(bits, "dependencies")
	}
	return bits
}

// ---------- Delete ----------

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	t, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanDeleteTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only whoever manages this task can delete it; once work with a reviewer is under way, the reviewer or an admin", nil)
		return
	}
	// Soft delete: the task moves to `archived` and keeps its document
	// (and attached files) so it survives in the archive (COO spec). The
	// deleted_at/deleted_by stamps let the archive distinguish a
	// deletion from an ordinary archival. Already-archived tasks are
	// re-stamped idempotently.
	now := nowUTC()
	set := bson.M{
		"status":     StatusArchived,
		"deleted_at": now,
		"deleted_by": claims.Email,
		"updated_at": now,
	}
	push := bson.M{"history": HistoryItem{
		From:   t.Status,
		To:     StatusArchived,
		By:     claims.Email,
		ByName: claims.Name,
		At:     now,
		Reason: "deleted",
	}}
	if err := h.repo.Update(r.Context(), id, set, push); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.resolveEscalationsOnFinish(r.Context(), []string{id}, StatusArchived, claimsPerson(claims))
	resolveOpen(t.Escalations, closingResolution(StatusArchived), claimsPerson(claims), now)
	// The task survives in the archive, but its notifications don't: a
	// deleted task has nothing left to tell anyone. The archive is already
	// written, so a failed cleanup is logged rather than failing the call.
	for _, hook := range h.deleteHooks {
		if err := hook(r.Context(), []string{id}); err != nil {
			slog.Warn("task delete cleanup failed", "task", id, "err", err)
		}
	}
	// Broadcast as an update (not a delete): the row stays in every
	// client's store and moves to the `archived` column rather than
	// vanishing, so it survives in the archive view. The acting client
	// mirrors this optimistically (tasks.store.delete).
	t.Status = StatusArchived
	t.DeletedAt = &now
	t.DeletedBy = claims.Email
	h.broadcastTask(realtime.EventTaskUpdated, t)
	w.WriteHeader(http.StatusNoContent)
}

// leavesHolder reports whether a patched link (project or parent) moves the
// task away from the one it has.
func leavesHolder(sent *string, current string) bool {
	return sent != nil && current != "" && strings.TrimSpace(*sent) != current
}
