package recurring

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

type Broadcaster interface {
	Broadcast(typ string, payload any)
	BroadcastWhere(typ string, payload any, allow func(*httpx.Claims) bool)
}

type Handler struct {
	repo *Repo
	bus  Broadcaster
	org  OrgTree // nil-safe; no structure ⇒ only admins may assign others
}

func NewHandler(repo *Repo, bus Broadcaster) *Handler {
	return &Handler{repo: repo, bus: bus}
}

// WithOrgTree attaches the org structure used to check who a chief may put a
// routine on.
func (h *Handler) WithOrgTree(org OrgTree) *Handler {
	h.org = org
	return h
}

// assignable reports whether the caller may put this routine's work on every
// person in `next` — the same rule as task create (tasks.Assignable).
func (h *Handler) assignable(c *httpx.Claims, next, prev []tasks.Person) bool {
	var org tasks.UnitLookup
	if h.org != nil {
		org = h.org
	}
	return tasks.AssignableRoutine(c, org, next, prev)
}

func (h *Handler) broadcast(typ string, payload any) {
	if h.bus != nil {
		h.bus.Broadcast(typ, payload)
	}
}

// pushRoutine sends a routine to those GET /recurring would show it to.
func (h *Handler) pushRoutine(typ string, rec Recurring) {
	if h.bus != nil {
		h.bus.BroadcastWhere(typ, rec, func(c *httpx.Claims) bool {
			return len(visibleTo(c, []Recurring{rec})) > 0
		})
	}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	rs, err := h.repo.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	httpx.JSON(w, http.StatusOK, visibleTo(claims, rs))
}

// visibleTo narrows the routine list for an employee. Admins and chiefs keep
// the whole library — they author routines for their people. Anyone else sees
// the routines they wrote and the ones that put work on them; opening the
// screen to every user must not turn it into a directory of every
// department's schedule.
func visibleTo(c *httpx.Claims, rs []Recurring) []Recurring {
	if auth.IsSystemAdmin(c) || auth.IsChief(c) {
		return rs
	}
	out := make([]Recurring, 0, len(rs))
	for _, rec := range rs {
		if concerns(c, rec) {
			out = append(out, rec)
		}
	}
	return out
}

func concerns(c *httpx.Claims, rec Recurring) bool {
	if c == nil || c.Email == "" {
		return false
	}
	if auth.CanDeleteOwnedArtifact(c, rec.CreatedBy) || strings.EqualFold(c.Email, rec.OwnerEmail) {
		return true
	}
	for _, p := range rec.Responsible {
		if strings.EqualFold(c.Email, p.Email) {
			return true
		}
	}
	return false
}

type upsertReq struct {
	Title           string         `json:"title"`
	Why             string         `json:"why"`
	SuccessCriteria string         `json:"successCriteria"`
	Description     string         `json:"description"`
	ProcessName     string         `json:"processName"`
	ProcessMacro    string         `json:"processMacro"`
	OwnerRole       string         `json:"ownerRole"`
	OwnerEmail      string         `json:"ownerEmail"`
	Responsible     []tasks.Person `json:"responsible"`
	Priority        string         `json:"priority"`
	Schedule        string         `json:"schedule"`
	Weekday         int            `json:"weekday"`
	Time            string         `json:"time"`
	Steps           []string       `json:"steps"`
	Active          bool           `json:"active"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req upsertReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Title == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_title", "title required", nil)
		return
	}
	if !ValidSchedule(req.Schedule) {
		httpx.Error(w, http.StatusBadRequest, "invalid_schedule",
			"schedule must be daily, weekdays or weekly", nil)
		return
	}
	if req.Time == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_time", "time (HH:MM) required", nil)
		return
	}
	if req.Priority == "" {
		req.Priority = "medium"
	}

	claims, _ := httpx.FromContext(r.Context())
	if !mayNameOwner(claims, req.OwnerEmail, "") {
		writeOwnerForbidden(w)
		return
	}
	if !h.assignable(claims, req.Responsible, nil) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only an admin or a chief over their unit can put a routine on someone else", nil)
		return
	}
	rec := Recurring{
		ID:              "r" + uuid.NewString(),
		Title:           req.Title,
		Why:             req.Why,
		SuccessCriteria: req.SuccessCriteria,
		Description:     req.Description,
		ProcessName:     req.ProcessName,
		ProcessMacro:    req.ProcessMacro,
		OwnerRole:       req.OwnerRole,
		OwnerEmail:      req.OwnerEmail,
		Responsible:     req.Responsible,
		Priority:        req.Priority,
		Schedule:        req.Schedule,
		Weekday:         req.Weekday,
		Time:            req.Time,
		Steps:           append([]string(nil), req.Steps...),
		Active:          req.Active,
		CreatedBy:       claims.Email,
		CreatedAt:       time.Now().UTC(),
	}
	if rec.Responsible == nil {
		rec.Responsible = []tasks.Person{}
	}
	if err := h.repo.Insert(r.Context(), rec); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.pushRoutine(realtime.EventRecurringCreated, rec)
	httpx.JSON(w, http.StatusCreated, rec)
}

// mayNameOwner gates the owner a routine's tasks will carry, who may move them
// along: the same rule as on a task. A spec keeps the owner it already has.
func mayNameOwner(c *httpx.Claims, next, had string) bool {
	next = strings.TrimSpace(next)
	return next == "" || strings.EqualFold(next, had) || auth.IsSystemAdmin(c) || auth.IsChief(c)
}

func writeOwnerForbidden(w http.ResponseWriter) {
	httpx.Error(w, http.StatusForbidden, "owner_forbidden", "only an admin or a chief can name a routine's owner", nil)
}

// SetActive changes only scheduling state, even when the caller's list is stale.
func (h *Handler) SetActive(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req struct {
		Active *bool `json:"active"`
	}
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Active == nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_active", "active required", nil)
		return
	}
	if _, ok := h.editable(w, r, id); ok {
		h.update(w, r, id, bson.M{"active": *req.Active})
	}
}

func (h *Handler) editable(w http.ResponseWriter, r *http.Request, id string) (Recurring, bool) {
	cur, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "recurring") {
		return Recurring{}, false
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanDeleteOwnedArtifact(claims, cur.CreatedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the creator or a system admin can edit a recurring spec", nil)
		return Recurring{}, false
	}
	return cur, true
}

func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req upsertReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	cur, ok := h.editable(w, r, id)
	if !ok {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !mayNameOwner(claims, req.OwnerEmail, cur.OwnerEmail) {
		writeOwnerForbidden(w)
		return
	}
	if !h.assignable(claims, req.Responsible, cur.Responsible) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only an admin or a chief over their unit can put a routine on someone else", nil)
		return
	}
	if req.Schedule != "" && !ValidSchedule(req.Schedule) {
		httpx.Error(w, http.StatusBadRequest, "invalid_schedule", "bad schedule", nil)
		return
	}

	set := bson.M{
		"title":            req.Title,
		"why":              req.Why,
		"success_criteria": req.SuccessCriteria,
		"description":      req.Description,
		"process_name":     req.ProcessName,
		"process_macro":    req.ProcessMacro,
		"owner_role":       req.OwnerRole,
		"owner_email":      req.OwnerEmail,
		"responsible":      req.Responsible,
		"priority":         req.Priority,
		"schedule":         req.Schedule,
		"weekday":          req.Weekday,
		"time":             req.Time,
		"steps":            req.Steps,
		"active":           req.Active,
	}
	h.update(w, r, id, set)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request, id string, set bson.M) {
	if err := h.repo.Update(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	rec, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.pushRoutine(realtime.EventRecurringUpdated, rec)
	httpx.JSON(w, http.StatusOK, rec)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	cur, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "recurring") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanDeleteOwnedArtifact(claims, cur.CreatedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the creator or a system admin can delete a recurring spec", nil)
		return
	}
	if err := h.repo.Delete(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.broadcast(realtime.EventRecurringDeleted, map[string]string{"id": id})
	w.WriteHeader(http.StatusNoContent)
}
