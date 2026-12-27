// Package calendar serves the unified visual calendar — a per-user
// month-grid that surfaces what's happening *on a date*: task deadlines,
// vacation periods, sick days, birthdays, and playbook-run starts. All
// derived from existing collections; no new data layer.
//
// The handler is read-only and stateless. Callers pick a [from, to]
// window (defaults to the current month) and a scope (me | team | all).
// Team scope is gated to unit heads / admins.
package calendar

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/playbooks"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
	"github.com/ruslan-hut/ops-core/api/internal/vacations"
)

// Event is the response shape — one row per "thing happening on date X".
// All event types fold into this one shape so the frontend renders them
// with a single template and a Type-driven icon/color.
type Event struct {
	Date         string `json:"date"`               // YYYY-MM-DD (UTC day)
	EndDate      string `json:"endDate,omitempty"`  // for ranges (vacations, runs); same as Date for point events
	Type         string `json:"type"`               // deadline | vacation | sick | birthday | run_start
	Title        string `json:"title"`              // user-supplied data (task title, user name, run name); never an i18n label
	Subtitle     string `json:"subtitle,omitempty"` // user-supplied data only; UI labels stay in flags below + frontend i18n
	Status       string `json:"status,omitempty"`   // for tasks: status code; for vacations: pending|approved|rejected|cancelled
	Priority     string `json:"priority,omitempty"`
	AtOwnExpense bool   `json:"atOwnExpense,omitempty"` // vacation flag → frontend renders me.vacation.atOwnExpenseShort
	UserEmail    string `json:"userEmail,omitempty"`
	UserName     string `json:"userName,omitempty"`
	RefID        string `json:"refId,omitempty"`   // back-link to the task/run/user
	RefType      string `json:"refType,omitempty"` // task | run | user | vacation | sick
}

// Event-type constants. Frontend keys icons + colors off these.
const (
	TypeDeadline = "deadline"
	TypeVacation = "vacation"
	TypeSick     = "sick"
	TypeBirthday = "birthday"
	TypeRunStart = "run_start"
)

// Scope values supported on the query string.
const (
	ScopeMe   = "me"
	ScopeTeam = "team"
	// ScopeDoing is "me" narrowed to the deadlines of the tasks the caller
	// does (tasks.Task.IsDoneBy); people events stay the caller's own.
	ScopeDoing = "doing"
	// ScopeAll shows the deadline of every task the caller may read; people
	// events (vacations, sick days, runs) stay at the widest people lens the
	// caller has — team for a unit head or admin, otherwise their own.
	ScopeAll = "all"
)

// OrgSource is everything the calendar needs from the org structure: the
// user-record lookup that resolves the team scope, plus the roots/populated
// signals that task visibility keys off. The resolver satisfies both, so
// requiring them together keeps the two answers derived from one tree.
type OrgSource interface {
	auth.OrgLookup
	tasks.OrgTree
}

type Handler struct {
	users     *auth.Repo
	tasks     *tasks.Repo
	runs      *playbooks.RunRepo
	vacations *vacations.Repo     // nil-safe — when nil, vacation rows skipped
	sicks     *vacations.SickRepo // nil-safe — when nil, sick rows skipped
	org       OrgSource           // nil-safe — team scope falls back to legacy signals
}

func NewHandler(users *auth.Repo, t *tasks.Repo, runs *playbooks.RunRepo, vac *vacations.Repo, sick *vacations.SickRepo) *Handler {
	return &Handler{users: users, tasks: t, runs: runs, vacations: vac, sicks: sick}
}

// WithOrgTree attaches the org structure used to resolve the team scope and to
// scope the task read.
func (h *Handler) WithOrgTree(org OrgSource) *Handler {
	h.org = org
	return h
}

// Get handles GET /calendar/events.
//
// Query params:
//   - from=YYYY-MM-DD  default: first day of current month
//   - to=YYYY-MM-DD    default: last day of current month
//   - scope=me|doing|team|all default: me. team requires a unit head / admin;
//     anything else is 400 invalid_scope.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	from, to, err := parseWindow(r.URL.Query().Get("from"), r.URL.Query().Get("to"), time.Now())
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_window", err.Error(), nil)
		return
	}
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	if scope == "" {
		scope = ScopeMe
	}
	if scope != ScopeMe && scope != ScopeDoing && scope != ScopeTeam && scope != ScopeAll {
		httpx.Error(w, http.StatusBadRequest, "invalid_scope", "scope must be me, doing, team or all", nil)
		return
	}
	// Everyone may ask for scope=team: for tasks it means the caller's own
	// units, which an employee has too. Who they see *people* events for —
	// vacation, sick leave, playbook runs — is the older, wider question and
	// stays with the management tier.
	canTeam := auth.IsSystemAdmin(claims) || auth.LeadsPeople(claims)
	peopleScope := ScopeMe
	if canTeam && scope != ScopeMe && scope != ScopeDoing {
		peopleScope = ScopeTeam
	}

	ctx := r.Context()
	self, err := h.users.FindByEmail(ctx, claims.Email)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			httpx.Error(w, http.StatusUnauthorized, "unauthorized", "user no longer exists", nil)
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "load self", nil)
		return
	}
	allUsers, err := h.users.List(ctx)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list users", nil)
		return
	}

	// "Visible" emails — the people whose vacation, sick leave and runs the
	// caller may see: just themselves, or, for the management tier, everyone
	// under a unit they head and anyone in their department, with the legacy
	// role/manager signals as a fallback. Birthdays stay visible to everyone
	// regardless of scope (per /me §birthdays).
	visible := visibleEmails(peopleScope, self, allUsers, h.org)

	// Pre-scan tasks once so deadline events + scope=me runs share the
	// same task collection (and the same "is this caller involved" check).
	allTasks, err := h.listTasks(ctx, claims)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list tasks", nil)
		return
	}
	myRunIDs := myRunIDsFromTasks(allTasks, strings.ToLower(self.Email))

	events := make([]Event, 0, 64)
	// "Me" is the caller's own work, the same rule as the board's "Mine";
	// "team" is work done by the people they can see; "all" is every task the
	// caller may read (allTasks is already scoped to that).
	touches := func(t tasks.Task) bool { return taskTouchesVisible(t, visible) }
	switch scope {
	case ScopeMe:
		touches = func(t tasks.Task) bool { return t.IsMine(self.Email) }
	case ScopeDoing:
		touches = func(t tasks.Task) bool { return t.IsDoneBy(self.Email) }
	case ScopeTeam:
		// The Work screens' lens: filed under one of my units, or done by
		// someone whose post sits in one.
		mine := unitPeople(claims, allUsers, h.org)
		touches = func(t tasks.Task) bool {
			return auth.InMyUnit(claims, t.UnitID) || taskTouchesVisible(t, mine)
		}
	case ScopeAll:
		touches = func(tasks.Task) bool { return true }
	}
	events = append(events, h.deadlineEventsFrom(allTasks, from, to, touches)...)
	events = append(events, h.vacationEvents(ctx, from, to, visible)...)
	events = append(events, h.sickEvents(ctx, from, to, visible, self.Email)...)
	events = append(events, h.runEvents(ctx, from, to, visible, peopleScope, self.Email, myRunIDs)...)
	events = append(events, birthdayEvents(from, to, allUsers)...)

	sort.Slice(events, func(i, j int) bool {
		if events[i].Date != events[j].Date {
			return events[i].Date < events[j].Date
		}
		return events[i].Type < events[j].Type
	})

	httpx.JSON(w, http.StatusOK, map[string]any{
		"from":   from.Format("2006-01-02"),
		"to":     to.Format("2006-01-02"),
		"scope":  scope,
		"events": events,
	})
}

// ── per-source builders ─────────────────────────────────────────────────

// listTasks returns the tasks this caller may read — the per-source builders
// below then filter by window and by the me/team lens. Returns (nil, nil) when
// no task repo is wired.
//
// Scoped at the database rather than in the lens: the calendar used to load
// every task in the company and narrow afterwards, so a caller's own filter was
// the only thing standing between them and the whole board.
func (h *Handler) listTasks(ctx context.Context, c *httpx.Claims) ([]tasks.Task, error) {
	if h.tasks == nil {
		return nil, nil
	}
	return h.tasks.List(ctx, tasks.Query{Visibility: tasks.VisibilityFor(c, h.org)})
}

// myRunIDsFromTasks collects the LinkedRunID of every task that is the
// caller's own (tasks.Task.IsMine). Used by scope=me so the kick-off bar
// appears for runs the caller has work in, even when they didn't create the
// run themselves.
func myRunIDsFromTasks(all []tasks.Task, selfLower string) map[string]bool {
	out := map[string]bool{}
	if selfLower == "" {
		return out
	}
	for _, t := range all {
		if t.LinkedRunID == "" {
			continue
		}
		if t.IsMine(selfLower) {
			out[t.LinkedRunID] = true
		}
	}
	return out
}

func (h *Handler) deadlineEventsFrom(all []tasks.Task, from, to time.Time, touches func(tasks.Task) bool) []Event {
	out := make([]Event, 0)
	for _, t := range all {
		if t.Deadline == nil {
			continue
		}
		if t.Status == tasks.StatusClosed || t.Status == tasks.StatusArchived {
			continue
		}
		end := t.Deadline.UTC()
		start := end
		if t.StartDate != nil {
			start = t.StartDate.UTC()
		}
		// Overlap with the [from, to] window: include if any part of the
		// range falls inside the window. Point events (start == end)
		// collapse this to the original "deadline in window" check.
		if end.Before(from) || start.After(to) {
			continue
		}
		if !touches(t) {
			continue
		}
		ev := Event{
			Date:     start.Format("2006-01-02"),
			Type:     TypeDeadline,
			Title:    t.Title,
			Status:   t.Status,
			Priority: t.Priority,
			RefID:    t.ID,
			RefType:  "task",
		}
		if t.StartDate != nil {
			ev.EndDate = end.Format("2006-01-02")
		}
		if len(t.Responsible) > 0 {
			ev.UserEmail = t.Responsible[0].Email
			ev.UserName = t.Responsible[0].Name
		}
		out = append(out, ev)
	}
	return out
}

// vacationEvents emits one Event per approved/pending vacation that
// overlaps the window. The Event covers the full vacation date range so
// the frontend can render a multi-day bar.
func (h *Handler) vacationEvents(ctx context.Context, from, to time.Time, visible map[string]bool) []Event {
	if h.vacations == nil {
		return nil
	}
	// Query by overlap: vac.start <= to AND vac.end >= from.
	emails := make([]string, 0, len(visible))
	for e := range visible {
		emails = append(emails, e)
	}
	rows, err := h.vacations.FindOverlappingForUsers(ctx, emails, from, to)
	if err != nil {
		return nil
	}
	out := make([]Event, 0, len(rows))
	for _, v := range rows {
		out = append(out, Event{
			Date:         v.StartDate.UTC().Format("2006-01-02"),
			EndDate:      v.EndDate.UTC().Format("2006-01-02"),
			Type:         TypeVacation,
			Title:        v.UserName,
			Status:       v.Status,
			AtOwnExpense: v.AtOwnExpense,
			UserEmail:    v.UserEmail,
			UserName:     v.UserName,
			RefID:        v.ID,
			RefType:      "vacation",
		})
	}
	return out
}

// sickEvent builds the calendar entry. The notes stay with their author, as in
// GET /sick-records: a team calendar shows that someone is out, not why.
func sickEvent(rec vacations.SickRecord, start, end time.Time, viewer string) Event {
	e := Event{
		Date:      start.Format("2006-01-02"),
		EndDate:   end.Format("2006-01-02"),
		Type:      TypeSick,
		Title:     rec.UserName,
		UserEmail: rec.UserEmail,
		UserName:  rec.UserName,
		RefID:     rec.ID,
		RefType:   "sick",
	}
	if strings.EqualFold(rec.UserEmail, viewer) {
		e.Subtitle = rec.Notes
	}
	return e
}

// sickEvents emits one Event per sick record that intersects the window
// for any visible user. Sick records are 1-5 days; we emit a single
// event per record with both Date and EndDate so the frontend renders
// a bar for multi-day records.
func (h *Handler) sickEvents(ctx context.Context, from, to time.Time, visible map[string]bool, viewer string) []Event {
	if h.sicks == nil {
		return nil
	}
	out := make([]Event, 0)
	for emailLower := range visible {
		recs, err := h.sicks.ListByUser(ctx, emailLower, 100)
		if err != nil {
			continue
		}
		for _, rec := range recs {
			start := rec.Date.UTC()
			end := start.AddDate(0, 0, max(0, rec.Days-1))
			if end.Before(from) || start.After(to) {
				continue
			}
			out = append(out, sickEvent(rec, start, end, viewer))
		}
	}
	return out
}

// runEvents emits one Event per playbook-run-start that lands in the
// window. Runs are interesting calendar markers because they fan out
// dozens of tasks; the calendar shows the kick-off date, then tasks
// from the run appear as their own deadline events on later dates.
func (h *Handler) runEvents(ctx context.Context, from, to time.Time, visible map[string]bool, scope, selfEmail string, myRunIDs map[string]bool) []Event {
	if h.runs == nil {
		return nil
	}
	all, err := h.runs.List(ctx, playbooks.RunQuery{})
	if err != nil {
		return nil
	}
	out := make([]Event, 0)
	for _, r := range all {
		d := r.StartDate.UTC()
		if d.Before(from) || d.After(to) {
			continue
		}
		// scope=me filters to runs the caller created OR has at least one
		// task in (myRunIDs is derived from a single task scan in Get).
		// scope=team includes all runs whose creator is visible.
		if scope == ScopeMe && !strings.EqualFold(r.CreatedBy, selfEmail) && !myRunIDs[r.ID] {
			continue
		}
		if scope == ScopeTeam && !visible[strings.ToLower(r.CreatedBy)] {
			continue
		}
		out = append(out, Event{
			Date:     d.Format("2006-01-02"),
			Type:     TypeRunStart,
			Title:    r.Name,
			Subtitle: r.PlaybookName,
			Status:   r.Status,
			RefID:    r.ID,
			RefType:  "run",
		})
	}
	return out
}

// birthdayEvents projects each user's birthday onto the year of the
// window and emits an Event when the projection falls inside [from, to].
// Birthdays are visible to everyone — same posture as /me §birthdays.
func birthdayEvents(from, to time.Time, allUsers []auth.User) []Event {
	out := make([]Event, 0)
	for _, u := range allUsers {
		if u.BirthDate == nil {
			continue
		}
		bd := *u.BirthDate
		// Try projection onto each year that the [from, to] window
		// touches. With a narrow window (≤1 month) this is at most two
		// candidates, so we don't bother with a generic loop.
		for y := from.Year(); y <= to.Year(); y++ {
			projected := time.Date(y, bd.Month(), bd.Day(), 0, 0, 0, 0, time.UTC)
			if projected.Before(from) || projected.After(to) {
				continue
			}
			out = append(out, Event{
				Date:      projected.Format("2006-01-02"),
				Type:      TypeBirthday,
				Title:     u.Name,
				UserEmail: u.Email,
				UserName:  u.Name,
				RefID:     u.ID,
				RefType:   "user",
			})
		}
	}
	return out
}

// ── helpers ─────────────────────────────────────────────────────────────

func parseWindow(fromStr, toStr string, now time.Time) (time.Time, time.Time, error) {
	var from, to time.Time
	var err error
	if fromStr != "" {
		from, err = time.Parse("2006-01-02", fromStr)
		if err != nil {
			return time.Time{}, time.Time{}, errors.New("from: expected YYYY-MM-DD")
		}
	} else {
		from = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	if toStr != "" {
		to, err = time.Parse("2006-01-02", toStr)
		if err != nil {
			return time.Time{}, time.Time{}, errors.New("to: expected YYYY-MM-DD")
		}
	} else {
		// Last second of current month: month+1 → day 0 = last day of `now`'s month.
		to = time.Date(now.Year(), now.Month()+1, 0, 23, 59, 59, 0, time.UTC)
	}
	if to.Before(from) {
		return time.Time{}, time.Time{}, errors.New("to must be on or after from")
	}
	// Hard cap at 92 days so a runaway client can't request a year.
	if to.Sub(from) > 92*24*time.Hour {
		return time.Time{}, time.Time{}, errors.New("window too wide (max 92 days)")
	}
	return from, to, nil
}

// visibleEmails returns the lowercase email set the caller is allowed to see
// calendar events for. Always includes the caller.
//
// For scope=team the caller additionally sees anyone in a unit they head or in
// their own department — the same "my department and everything under me" rule
// the task list uses. The legacy signals (direct reports via manager_email, shared
// process roles) are kept as a fallback so the team view doesn't empty out for
// anyone not yet in the 1C tree. TRANSITIONAL.
//
// Admins with scope=team see everyone.
func visibleEmails(scope string, self auth.User, allUsers []auth.User, org auth.OrgLookup) map[string]bool {
	out := map[string]bool{strings.ToLower(self.Email): true}
	if scope == ScopeMe {
		return out
	}
	for _, u := range allUsers {
		visible := false
		switch {
		case org != nil && self.OneCRef != "" && u.OneCRef != "" &&
			org.CoversUnit(self.OneCRef, org.UnitFor(u.OneCRef)):
			visible = true // somewhere under a unit the caller heads
		case auth.SameDepartment(self, u, org):
			visible = true // a colleague anywhere in the caller's department
		case strings.EqualFold(u.ManagerEmail, self.Email):
			// manager_email is HR data rather than structure, but it's the
			// only signal for anyone 1C hasn't placed yet.
			visible = true
		}
		if visible {
			out[strings.ToLower(u.Email)] = true
		}
	}
	// System admins with scope=team see the whole company.
	if self.SystemRole == auth.SysAdmin {
		for _, u := range allUsers {
			out[strings.ToLower(u.Email)] = true
		}
	}
	return out
}

// unitPeople is the lowercase addresses of everyone whose post sits in one of
// the caller's own units (auth.InMyUnit) — the people side of the "My team"
// lens. Unlike visibleEmails this needs no management tier: an employee's
// підрозділ is their team.
func unitPeople(c *httpx.Claims, allUsers []auth.User, org auth.OrgLookup) map[string]bool {
	out := make(map[string]bool, 8)
	if c == nil || org == nil {
		return out
	}
	for _, u := range allUsers {
		if u.OneCRef == "" || u.Email == "" {
			continue
		}
		if auth.InMyUnit(c, org.UnitFor(u.OneCRef)) {
			out[strings.ToLower(u.Email)] = true
		}
	}
	return out
}

// taskTouchesVisible — is anyone the caller can see doing this task?
// Checks responsible[] + ownerEmail; the creator doesn't count — creating a
// task doesn't make it the creator's work. The team scope's rule, matching
// the board's "My team"; scope=me uses tasks.Task.IsMine.
func taskTouchesVisible(t tasks.Task, visible map[string]bool) bool {
	if visible[strings.ToLower(t.OwnerEmail)] {
		return true
	}
	for _, p := range t.Responsible {
		if visible[strings.ToLower(p.Email)] {
			return true
		}
	}
	return false
}
