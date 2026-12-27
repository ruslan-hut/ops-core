package tasks

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ---------- Escalation ----------

type escalationReq struct {
	Level  int    `json:"level"`
	Reason string `json:"reason"`
}

func (h *Handler) AddEscalation(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req escalationReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Level < 1 || req.Level > 3 {
		httpx.Error(w, http.StatusBadRequest, "invalid_level", "level must be 1..3", nil)
		return
	}
	if req.Reason == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_reason", "reason required", nil)
		return
	}
	// Gated on the task's audience rather than on doing the work: flagging a
	// problem is an observability primitive, and a watcher or a colleague in
	// the same department is often the first to notice. What it stops is a
	// stranger — or a mere reader through a visibility level — raising an L3,
	// which DMs every admin and every chief over the unit.
	cur, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !CanDiscuss(claims, cur) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the people on the task, its department and its chiefs can escalate", nil)
		return
	}
	if _, err := h.repo.AddEscalation(r.Context(), id, req.Level, req.Reason, claims.Email, claims.Name); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	t, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t)
	if req.Level == 3 && h.tg != nil {
		t, email, name, reason := t, claims.Email, claims.Name, req.Reason
		fireAndForget(func(ctx context.Context) {
			h.tg.NotifyL3Escalation(ctx, t, email, name, reason)
		})
	}
	httpx.JSON(w, http.StatusCreated, t)
}

// ---------- Resolve escalation ----------

type resolveEscalationReq struct {
	Resolution  string     `json:"resolution"`
	NewDeadline *time.Time `json:"newDeadline"`
}

// ResolveEscalation marks an escalation closed. Per TZ §3.3.3:
//   - L1 / L2 require both a resolution text and a new deadline (the team
//     commits to a new target).
//   - L3 requires a resolution text only.
//
// Permissions: auth.CanManageTask. Who resolved it is stamped on the entry.
// The MCP tool resolve_escalation_work_task replays this handler.
func (h *Handler) ResolveEscalation(w http.ResponseWriter, r *http.Request) {
	taskID := httpx.PathParam(r, "id")
	escID := httpx.PathParam(r, "escId")

	var req resolveEscalationReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Resolution == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_resolution", "resolution text required", nil)
		return
	}

	t, err := h.repo.Get(r.Context(), taskID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanManageTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the responsible, the chief over this unit or an admin can resolve an escalation", nil)
		return
	}

	var target *Escalation
	for i := range t.Escalations {
		if t.Escalations[i].ID == escID {
			target = &t.Escalations[i]
			break
		}
	}
	if target == nil {
		httpx.Error(w, http.StatusNotFound, "esc_not_found", "escalation not found", nil)
		return
	}
	if target.ResolvedAt != nil {
		httpx.Error(w, http.StatusConflict, "already_resolved", "escalation already resolved", nil)
		return
	}

	if target.Level <= 2 {
		if req.NewDeadline == nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_deadline",
				"newDeadline required to resolve L1/L2 escalations", nil)
			return
		}
		if !req.NewDeadline.After(nowUTC()) {
			httpx.Error(w, http.StatusUnprocessableEntity, "stale_deadline",
				"newDeadline must be in the future", nil)
			return
		}
	} else {
		// L3 ignores any client-supplied newDeadline — the resolution is
		// procedural, not a re-commitment to a date.
		req.NewDeadline = nil
	}

	now := nowUTC()
	if err := h.repo.ResolveEscalation(r.Context(), taskID, escID, req.Resolution, claimsPerson(claims), req.NewDeadline, now); err != nil {
		if errors.Is(err, ErrEscalationNotFound) {
			httpx.Error(w, http.StatusConflict, "already_resolved",
				"escalation not found or already resolved", nil)
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "resolve failed", nil)
		return
	}
	moved, didMove := DeadlineChange{}, false
	if req.NewDeadline != nil {
		// Stamped with the resolution's own time: the activity feed folds the
		// deadline row into the escalation it resolved by that match.
		if moved, didMove = newDeadlineChange(t.Deadline, *req.NewDeadline, DeadlineViaEscalation,
			req.Resolution, claims, now); didMove {
			moved.Status, moved.Role = changeStamp(claims, t)
			if err := h.repo.Update(r.Context(), taskID, bson.M{}, bson.M{"deadline_changes": moved}); err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "deadline log write failed", nil)
				return
			}
			h.clearAutoEscalations(r.Context(), t, newActivity(activityDeadline, claims.Name, claims.Email, moved.At))
		}
	}
	updated, err := h.repo.Get(r.Context(), taskID)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, updated)
	if didMove {
		h.notifyDeadlineMoved(updated, moved, claims)
	}
	httpx.JSON(w, http.StatusOK, updated)
}

// claimsPerson is the caller as the person a record names.
func claimsPerson(c *httpx.Claims) Person {
	return Person{Email: c.Email, Name: c.Name}
}
