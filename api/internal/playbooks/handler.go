package playbooks

import (
	"context"
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// requireManager gates write paths to system admin or org-role manager.
// Mirrors the spec §2.4: employees may view playbooks/runs, only unit heads
// (and admins) may create/edit/instantiate/reschedule/cancel.
func requireManager(w http.ResponseWriter, r *http.Request) (*httpx.Claims, bool) {
	claims, _ := httpx.FromContext(r.Context())
	if !auth.IsSystemAdmin(claims) && !auth.IsChief(claims) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"admin or unit head required", nil)
		return nil, false
	}
	return claims, true
}

// Broadcaster is the realtime pub/sub hook.
type Broadcaster interface {
	Broadcast(typ string, payload any)
}

// Handler provides HTTP endpoints for Playbooks and PlaybookRuns.
type Handler struct {
	repo  *Repo
	runs  *RunRepo
	bus   Broadcaster
	tasks *tasks.Repo
	org   UnitContainer
	purge TaskPurger
}

// TaskPurger hard-deletes tasks together with everything other packages
// hold about them. Satisfied by (*tasks.Handler).PurgeTasks; nil makes
// DeleteRun refuse rather than leave orphaned inbox rows and files.
type TaskPurger func(ctx context.Context, ids []string) (int64, error)

// WithTaskPurger attaches the cascade DeleteRun removes a run's tasks with.
func (h *Handler) WithTaskPurger(p TaskPurger) *Handler {
	h.purge = p
	return h
}

// UnitContainer maps a step's 1C position onto the department its task
// belongs in. Satisfied by *orgstructure.Resolver; nil leaves the step's
// unit on the task as-is.
type UnitContainer interface {
	ContainerOf(unitID string) string
	// UnitOfEmail places a person, so a run's author is the default reviewer
	// of the steps they manage the work of (tasks.DefaultReviewer).
	UnitOfEmail(email string) string
}

func NewHandler(repo *Repo, runs *RunRepo, bus Broadcaster, taskRepo *tasks.Repo, org UnitContainer) *Handler {
	return &Handler{repo: repo, runs: runs, bus: bus, tasks: taskRepo, org: org}
}

// reviewerOrg is the caller's tasks.ReviewerOrg; a handler with no tree places
// nobody.
func (h *Handler) reviewerOrg(c *httpx.Claims) tasks.ReviewerOrg {
	if h.org == nil {
		return tasks.ReviewerOrg{}
	}
	return tasks.ClaimsReviewerOrg(c, h.org)
}

// taskUnitFor is the unit a step's task is filed under. A step names a 1C
// position; the task goes to the department holding it, the same unit a task
// created by whoever sits in that post would carry. An id the tree doesn't
// know yet is kept verbatim rather than dropped: it is in nobody's scope, so
// it fails closed, and it still says which post was meant.
func (h *Handler) taskUnitFor(step PlaybookStep) string {
	if step.OwnerUnitID == "" || h.org == nil {
		return step.OwnerUnitID
	}
	if c := h.org.ContainerOf(step.OwnerUnitID); c != "" {
		return c
	}
	return step.OwnerUnitID
}

func (h *Handler) broadcast(typ string, payload any) {
	if h.bus != nil {
		h.bus.Broadcast(typ, payload)
	}
}
