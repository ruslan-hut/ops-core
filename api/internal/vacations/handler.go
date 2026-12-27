package vacations

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Broadcaster is the realtime hook. nil-safe — the handler just won't push when
// no hub is wired. Addressed delivery only: absences are personal data, and the
// reads are limited to the person and whoever decides (canSeeRequest).
type Broadcaster interface {
	BroadcastTo(email, typ string, payload any)
}

// Handler owns the HTTP surface for vacation requests.
type Handler struct {
	repo  *Repo
	users *auth.Repo
	bus   Broadcaster
	org   OrgChief

	// userLocks serialises Create per user-email so the read-balance →
	// insert window can't be raced. Single-instance API; no need for a
	// distributed lock. Keys are lowercased emails.
	userLocks sync.Map // map[string]*sync.Mutex
}

func NewHandler(repo *Repo, users *auth.Repo, bus Broadcaster) *Handler {
	return &Handler{repo: repo, users: users, bus: bus}
}

// OrgChief answers the one question this package asks of the org tree: who is
// accountable for this person. Narrowed to an interface so the handler doesn't
// depend on the whole resolver.
type OrgChief interface {
	ChiefRefFor(onecRef string) string
}

// WithOrgTree supplies the chief resolver used to route a new request to an
// approver. Optional: without it, routing falls back to the stored
// manager_email and then to the system-admin queue.
func (h *Handler) WithOrgTree(o OrgChief) *Handler {
	h.org = o
	return h
}

func (h *Handler) lockUser(email string) func() {
	key := strings.ToLower(email)
	v, _ := h.userLocks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// notify pushes a request to the person it's about and to its approver.
func (h *Handler) notify(typ string, req Request) {
	if h.bus == nil {
		return
	}
	h.bus.BroadcastTo(req.UserEmail, typ, req)
	if !strings.EqualFold(req.ApproverEmail, req.UserEmail) {
		h.bus.BroadcastTo(req.ApproverEmail, typ, req)
	}
}

// Realtime event names — kept here rather than in realtime/hub.go so the
// vacations package owns its own vocabulary. Other modules just match on
// the string when they need to react.
const (
	EventVacationCreated   = "vacation.created"
	EventVacationApproved  = "vacation.approved"
	EventVacationRejected  = "vacation.rejected"
	EventVacationCancelled = "vacation.cancelled"
)

// ── Create ──────────────────────────────────────────────────────────────

type createReq struct {
	StartDate    string `json:"startDate"` // YYYY-MM-DD
	EndDate      string `json:"endDate"`   // YYYY-MM-DD
	AtOwnExpense bool   `json:"atOwnExpense"`
	Notes        string `json:"notes"`
}

// Create handles POST /vacation-requests. The caller is always the
// requesting employee (no "submit on behalf of" — admin still has it for
// exceptional cases via the same body, since claims.Email is theirs).
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())

	var req createReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	start, err := parseDay(req.StartDate)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_start_date", err.Error(), nil)
		return
	}
	end, err := parseDay(req.EndDate)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_end_date", err.Error(), nil)
		return
	}
	if end.Before(start) {
		httpx.Error(w, http.StatusUnprocessableEntity, "end_before_start",
			"endDate must be on or after startDate", nil)
		return
	}
	now := time.Now().UTC()

	// 14-day notice rule — system admins skip the check (they're handling
	// exceptions). Note: this catches both retroactive submissions
	// (start < now) and "not enough notice" (start within 14d).
	isAdmin := auth.IsSystemAdmin(claims)
	if !isAdmin {
		minStart := truncDayUTC(now).AddDate(0, 0, NoticeDays)
		if start.Before(minStart) {
			httpx.Error(w, http.StatusUnprocessableEntity, "insufficient_notice",
				fmt.Sprintf("requests must be filed at least %d days in advance", NoticeDays),
				map[string]any{"earliestStart": minStart.Format("2006-01-02")})
			return
		}
	}

	// Fetch self for snapshot fields + 6-month gate + manager resolution.
	self, err := h.users.FindByEmail(r.Context(), claims.Email)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "load self", nil)
		return
	}

	// 6-month gate applies only to PAID leave (the doc lets unpaid leave
	// be taken at any time; the only constraint there is approver
	// agreement).
	if !req.AtOwnExpense && self.HireDate != nil {
		eligibleFrom := addMonthsCalendar(*self.HireDate, MinTenureBeforeUseMonths)
		if start.Before(eligibleFrom) {
			httpx.Error(w, http.StatusUnprocessableEntity, "before_eligibility",
				fmt.Sprintf("paid leave eligibility starts %s", eligibleFrom.Format("2006-01-02")),
				map[string]any{"eligibleFrom": eligibleFrom.Format("2006-01-02")})
			return
		}
	}

	days := CalendarDays(start, end)

	// Serialise the count→insert window per user so two concurrent
	// requests can't both pass the balance check and overdraw the quota.
	unlock := h.lockUser(self.Email)
	defer unlock()

	// Balance gate (paid leave only). Compute the user's current vacation-
	// year bounds and check that the requested days fit alongside what's
	// already booked.
	if !req.AtOwnExpense && self.HireDate != nil {
		yearStart, yearEnd := vacationYearBounds(truncDayUTC(*self.HireDate), truncDayUTC(now))
		used, err := h.repo.CountUsedThisYear(r.Context(), self.Email, yearStart, yearEnd)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "count used", nil)
			return
		}
		balance := ComputeBalance(self.HireDate, now, used)
		if days > balance.Available {
			httpx.Error(w, http.StatusUnprocessableEntity, "insufficient_balance",
				"not enough vacation days on the balance",
				map[string]any{"requested": days, "available": balance.Available})
			return
		}
	}

	// Approver — the chief the org tree names for this person. Falls back to
	// the stored manager_email for anyone 1C hasn't placed yet (TRANSITIONAL:
	// the HR field is no longer editable in the UI, so this only ever matches
	// data entered before the tree existed), and finally to the system-admin
	// queue, which is what an empty approver means downstream.
	approverEmail, approverName := "", ""
	if h.org != nil && self.OneCRef != "" {
		if ref := h.org.ChiefRefFor(self.OneCRef); ref != "" {
			if chief, err := h.users.FindByOneCRef(r.Context(), ref); err == nil {
				approverEmail, approverName = chief.Email, chief.Name
			}
		}
	}
	if approverEmail == "" {
		approverEmail = strings.TrimSpace(self.ManagerEmail)
		approverName = ""
	}
	if approverEmail != "" && approverName == "" {
		if mgr, err := h.users.FindByEmail(r.Context(), approverEmail); err == nil {
			approverName = mgr.Name
		}
	}

	doc := Request{
		ID:            "vac" + uuid.NewString(),
		UserEmail:     strings.ToLower(self.Email),
		UserName:      self.Name,
		StartDate:     start,
		EndDate:       end,
		Days:          days,
		AtOwnExpense:  req.AtOwnExpense,
		Notes:         strings.TrimSpace(req.Notes),
		Status:        StatusPending,
		ApproverEmail: strings.ToLower(approverEmail),
		ApproverName:  approverName,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := h.repo.Insert(r.Context(), doc); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.notify(EventVacationCreated, doc)
	httpx.JSON(w, http.StatusCreated, doc)
}

// ── List ────────────────────────────────────────────────────────────────

// List handles GET /vacation-requests. Visibility:
//   - employee  → only their own requests
//   - manager   → their own + every request where they're the approver
//   - admin     → all requests
//
// Optional `?status=pending` filter reduces the result; default is all
// statuses.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	statusFilter := r.URL.Query().Get("status")
	if statusFilter != "" && !ValidStatus(statusFilter) {
		httpx.Error(w, http.StatusBadRequest, "invalid_status", "unknown status", nil)
		return
	}

	q := ListQuery{Status: statusFilter}
	switch {
	case auth.IsSystemAdmin(claims):
		// no extra filter — admin sees everything.
	case auth.IsChief(claims):
		// Unit-head view — return BOTH their own requests and the queue
		// they're expected to decide. Two-pass merge below since List
		// takes a single filter.
		mine := q
		mine.UserEmail = claims.Email
		myList, err := h.repo.List(r.Context(), mine)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
			return
		}
		queue := q
		queue.ApproverEmail = claims.Email
		queueList, err := h.repo.List(r.Context(), queue)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
			return
		}
		// Merge + dedupe by ID, keep newest-first ordering by CreatedAt.
		seen := map[string]struct{}{}
		out := make([]Request, 0, len(myList)+len(queueList))
		for _, x := range myList {
			seen[x.ID] = struct{}{}
			out = append(out, x)
		}
		for _, x := range queueList {
			if _, dup := seen[x.ID]; dup {
				continue
			}
			out = append(out, x)
		}
		// Already sorted desc within each slice; one more pass to keep
		// the merged list stable across the boundary.
		sortByCreatedDesc(out)
		httpx.JSON(w, http.StatusOK, out)
		return
	default:
		// Plain employee — only their own.
		q.UserEmail = claims.Email
	}

	list, err := h.repo.List(r.Context(), q)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, list)
}

// Get handles GET /vacation-requests/:id. Visibility same as List —
// employee sees own, manager sees own + their queue, admin sees all.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	req, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "request") {
		return
	}
	if !canSeeRequest(claims, req) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "you can't view this request", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, req)
}

// ── Decisions ──────────────────────────────────────────────────────────

type decisionReq struct {
	Note string `json:"note"`
	// Force = true tells the handler to skip the same-department
	// overlap check. Set after the UI shows the conflict list and the
	// approver confirms they want to override the "one person per
	// department at a time" rule from the company doc.
	Force bool `json:"force"`
}

// ConflictDetail is the per-conflict shape inside the 409 response when
// approving a vacation runs into another approved/pending leave from the
// same approver's queue.
type ConflictDetail struct {
	UserEmail string `json:"userEmail"`
	UserName  string `json:"userName"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	Status    string `json:"status"`
}

// Approve handles POST /vacation-requests/:id/approve. Allowed only to
// the named approver, the requester's manager (if approver is empty),
// or system admin. The approver's name + decision note get snapshotted.
func (h *Handler) Approve(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, StatusApproved)
}

// Reject — same gating as Approve.
func (h *Handler) Reject(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, StatusRejected)
}

func (h *Handler) decide(w http.ResponseWriter, r *http.Request, target string) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	req, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "request") {
		return
	}
	if req.Status != StatusPending {
		httpx.Error(w, http.StatusUnprocessableEntity, "not_pending",
			"request is "+req.Status, nil)
		return
	}

	if !canDecide(claims, req) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the assigned approver or a system admin can decide", nil)
		return
	}

	var body decisionReq
	if !httpx.ReadJSON(w, r, &body) {
		return
	}

	// "One person per department at a time" overlap check — only on
	// approve, only on paid leave (unpaid quota is small enough that
	// stacking isn't a coverage issue). Same approver = same department
	// in our model: managers handle their own reports, so requests
	// sharing an approver_email come from siblings.
	//
	// Force flag (body.force=true) skips the check — set after the UI
	// surfaces the conflict and the approver confirms an override.
	if target == StatusApproved && !req.AtOwnExpense && !body.Force {
		conflicts, err := h.findApproveConflicts(r.Context(), req)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "overlap check", nil)
			return
		}
		if len(conflicts) > 0 {
			httpx.Error(w, http.StatusConflict, "overlap_in_department",
				"another teammate is already on leave during these dates",
				map[string]any{"conflicts": conflicts})
			return
		}
	}

	now := time.Now().UTC()
	set := bson.M{
		"status":         target,
		"approver_email": strings.ToLower(claims.Email),
		"approver_name":  claims.Name,
		"decided_at":     now,
		"decision_note":  strings.TrimSpace(body.Note),
	}
	if err := h.repo.Update(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	updated, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "reload failed", nil)
		return
	}
	switch target {
	case StatusApproved:
		h.notify(EventVacationApproved, updated)
	case StatusRejected:
		h.notify(EventVacationRejected, updated)
	}
	httpx.JSON(w, http.StatusOK, updated)
}

// Cancel handles POST /vacation-requests/:id/cancel. The author can
// always cancel; an admin can cancel any request. A request that's
// already approved can still be cancelled if the start date is in the
// future — useful when plans change.
func (h *Handler) Cancel(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	req, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "request") {
		return
	}

	isAuthor := strings.EqualFold(req.UserEmail, claims.Email)
	isAdmin := auth.IsSystemAdmin(claims)
	if !isAuthor && !isAdmin {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the author or an admin can cancel a request", nil)
		return
	}

	switch req.Status {
	case StatusPending:
		// Always cancellable.
	case StatusApproved:
		// Only if the start date hasn't arrived yet.
		now := time.Now().UTC()
		if !req.StartDate.After(truncDayUTC(now)) {
			httpx.Error(w, http.StatusUnprocessableEntity, "already_started",
				"can't cancel a vacation that has already started", nil)
			return
		}
	default:
		httpx.Error(w, http.StatusUnprocessableEntity, "not_cancellable",
			"request is "+req.Status, nil)
		return
	}

	now := time.Now().UTC()
	if err := h.repo.Update(r.Context(), id, bson.M{
		"status":     StatusCancelled,
		"decided_at": now,
	}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	updated, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "reload failed", nil)
		return
	}
	h.notify(EventVacationCancelled, updated)
	httpx.JSON(w, http.StatusOK, updated)
}

// ── helpers ─────────────────────────────────────────────────────────────

// findApproveConflicts returns other paid-leave requests in the same
// approver's queue (siblings by org-chart definition) whose dates
// overlap req's [StartDate, EndDate] window. Excludes req itself.
//
// Approved + pending both count — pending here means another sibling has
// also asked for time off but hasn't been decided yet, and the company
// rule is one at a time. The decision-maker should see both.
func (h *Handler) findApproveConflicts(ctx context.Context, req Request) ([]ConflictDetail, error) {
	rows, err := h.repo.FindOverlappingByApprover(ctx, req.ApproverEmail, req.ID, req.StartDate, req.EndDate)
	if err != nil {
		return nil, err
	}
	out := make([]ConflictDetail, 0, len(rows))
	for _, c := range rows {
		out = append(out, ConflictDetail{
			UserEmail: c.UserEmail,
			UserName:  c.UserName,
			StartDate: c.StartDate.Format("2006-01-02"),
			EndDate:   c.EndDate.Format("2006-01-02"),
			Status:    c.Status,
		})
	}
	return out, nil
}

// canSeeRequest mirrors the visibility rules from List.
func canSeeRequest(c *httpx.Claims, req Request) bool {
	if auth.IsSystemAdmin(c) {
		return true
	}
	if strings.EqualFold(req.UserEmail, c.Email) {
		return true
	}
	if auth.IsChief(c) && strings.EqualFold(req.ApproverEmail, c.Email) {
		return true
	}
	return false
}

// canDecide returns true when claims represents the assigned approver or a
// system admin. A request with no approver is the system-admin queue (Create
// falls back to it when the tree names no chief), and only that queue lists
// it — no chief sees it, so none decides it.
func canDecide(c *httpx.Claims, req Request) bool {
	if auth.IsSystemAdmin(c) {
		return true
	}
	return auth.IsChief(c) && req.ApproverEmail != "" && strings.EqualFold(req.ApproverEmail, c.Email)
}

func parseDay(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New("date required")
	}
	// Try "YYYY-MM-DD" first, fall back to RFC3339 because some clients
	// send the full timestamp. truncDayUTC normalises either to midnight UTC.
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return truncDayUTC(t), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return truncDayUTC(t), nil
	}
	return time.Time{}, errors.New("expected YYYY-MM-DD or RFC3339")
}

func truncDayUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// addMonthsCalendar reuses the balance-package helper without exposing
// it. Same logic: snap day to last-of-month if needed.
func addMonthsCalendar(t time.Time, n int) time.Time { return addMonths(t, n) }

// sortByCreatedDesc — small in-place sort for the merged manager list.
// Insertion sort is fine — the manager queue is rarely huge, and
// importing sort just for this would bloat the import surface.
func sortByCreatedDesc(s []Request) {
	for i := 1; i < len(s); i++ {
		j := i
		for j > 0 && s[j-1].CreatedAt.Before(s[j].CreatedAt) {
			s[j-1], s[j] = s[j], s[j-1]
			j--
		}
	}
}
