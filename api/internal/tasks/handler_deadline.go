package tasks

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// Deadline change requests.
//
// The counterpart to the manage/progress split. The assignee can no longer
// move a deadline themselves — that's the author's commitment — so instead
// they ask and the task's owner decides. Without this the split would be a
// dead end: someone who genuinely needs another week would have nowhere to say
// so, and the honest outcome would be a silently missed date.

type deadlineRequestReq struct {
	ProposedDeadline *time.Time `json:"proposedDeadline"`
	Reason           string     `json:"reason"`
}

// RequestDeadlineChange records an assignee's ask for a new deadline.
//
// Gated by CanProgressTask: whoever is doing the work may ask. A reason is
// required — a bare date change with no explanation is exactly the silent slip
// this endpoint exists to surface.
func (h *Handler) RequestDeadlineChange(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req deadlineRequestReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.ProposedDeadline == nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_deadline",
			"proposedDeadline required", nil)
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_reason",
			"say why the deadline needs to move", nil)
		return
	}

	t, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanProgressTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only someone working on this task can request a new deadline", nil)
		return
	}
	// One at a time: a queue of competing asks has no meaningful answer, and
	// the decide endpoint would have to guess which one an approval refers to.
	if pendingDeadlineRequest(t) != nil {
		httpx.Error(w, http.StatusConflict, "deadline_request_pending",
			"there is already a pending deadline request on this task", nil)
		return
	}

	dr := DeadlineRequest{
		ID:               uuid.NewString(),
		RequestedBy:      claims.Email,
		RequesterName:    claims.Name,
		RequestedAt:      nowUTC(),
		ProposedDeadline: req.ProposedDeadline.UTC(),
		PreviousDeadline: t.Deadline,
		Reason:           reason,
		Status:           DeadlineRequestPending,
	}
	if err := h.repo.Update(r.Context(), id,
		bson.M{"updated_at": nowUTC()},
		bson.M{"deadline_requests": dr},
	); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}

	updated, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, updated)
	h.notifyDeadlineRequest(updated, dr, claims)
	httpx.JSON(w, http.StatusCreated, updated)
}

type deadlineDecisionReq struct {
	Approve bool   `json:"approve"`
	Note    string `json:"note"`
}

// DecideDeadlineChange approves or rejects a pending request. Approving moves
// the task's deadline; rejecting leaves it alone. Either way the decision is
// recorded, so the trail of who asked, who answered, and why survives.
//
// Gated by CanManageTask — the same authority that could have moved the
// deadline directly.
func (h *Handler) DecideDeadlineChange(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	reqID := httpx.PathParam(r, "reqId")

	var body deadlineDecisionReq
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	t, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanManageTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the responsible, the chief over this unit or an admin can decide a deadline request", nil)
		return
	}

	idx := -1
	for i, dr := range t.DeadlineRequests {
		if dr.ID == reqID {
			idx = i
			break
		}
	}
	if idx < 0 {
		httpx.Error(w, http.StatusNotFound, "not_found", "deadline request not found", nil)
		return
	}
	if t.DeadlineRequests[idx].Status != DeadlineRequestPending {
		httpx.Error(w, http.StatusConflict, "already_decided",
			"this request has already been decided", nil)
		return
	}

	now := nowUTC()
	status := DeadlineRequestRejected
	if body.Approve {
		status = DeadlineRequestApproved
	}

	// Positional update on the matched array element — rewriting the whole
	// slice would clobber a request added concurrently.
	set := bson.M{
		"updated_at":                            now,
		"deadline_requests.$[dr].status":        status,
		"deadline_requests.$[dr].decided_by":    claims.Email,
		"deadline_requests.$[dr].decided_at":    now,
		"deadline_requests.$[dr].decision_note": strings.TrimSpace(body.Note),
	}
	proposed := t.DeadlineRequests[idx].ProposedDeadline
	if body.Approve {
		set["deadline"] = proposed
		// OriginalDeadline stays frozen on purpose: it's the record of the
		// first commitment, and an approved extension is exactly the thing
		// analytics needs to be able to see against it.
	}

	if err := h.repo.UpdateDeadlineRequest(r.Context(), id, reqID, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}

	// The deadline log records the decision, not the ask — the deadline
	// moving is the audit-relevant event — with the requester's reason.
	moved, didMove := DeadlineChange{}, false
	if body.Approve {
		moved, didMove = newDeadlineChange(t.Deadline, proposed, DeadlineViaRequest,
			t.DeadlineRequests[idx].Reason, claims, now)
		if didMove {
			moved.Status, moved.Role = changeStamp(claims, t)
			if err := h.repo.Update(r.Context(), id, bson.M{}, bson.M{"deadline_changes": moved}); err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "deadline log write failed", nil)
				return
			}
			h.clearAutoEscalations(r.Context(), t, newActivity(activityDeadline, claims.Name, claims.Email, moved.At))
		}
	}

	updated, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, updated)
	h.notifyDeadlineDecision(updated, t.DeadlineRequests[idx], body.Approve, claims)
	if didMove {
		h.notifyDeadlineMoved(updated, moved, claims)
	}
	httpx.JSON(w, http.StatusOK, updated)
}

// pendingDeadlineRequest returns the open request, or nil.
func pendingDeadlineRequest(t Task) *DeadlineRequest {
	for i := range t.DeadlineRequests {
		if t.DeadlineRequests[i].Status == DeadlineRequestPending {
			return &t.DeadlineRequests[i]
		}
	}
	return nil
}

// notifyDeadlineRequest tells the people who can decide that someone is
// asking. Best-effort: the request is already recorded, so a notification
// failure must not fail the write.
func (h *Handler) notifyDeadlineRequest(t Task, dr DeadlineRequest, c *httpx.Claims) {
	if h.mentions == nil {
		return
	}
	recipients := deciderEmails(t, dr.RequestedBy, h.chiefEmailFor(t))
	if len(recipients) == 0 {
		return
	}
	// The date travels as RFC-3339 rather than dd.mm.yyyy: the client
	// formats it in the reader's own locale, the same as every other
	// date in the inbox.
	args := map[string]string{
		"date":   dr.ProposedDeadline.UTC().Format(time.RFC3339),
		"reason": dr.Reason,
	}
	fireAndForget(func(ctx context.Context) {
		if err := h.mentions.WriteChanged(ctx, t.ID, t.Title, c.Email, c.Name,
			changeDeadlineRequested, args, recipients); err != nil {
			slog.Warn("tasks.deadline_request_notify_failed", "task", t.ID, "err", err)
		}
	})
}

// notifyDeadlineDecision tells the requester what was decided.
func (h *Handler) notifyDeadlineDecision(t Task, dr DeadlineRequest, approved bool, c *httpx.Claims) {
	if h.mentions == nil || dr.RequestedBy == "" {
		return
	}
	key := changeDeadlineRejected
	if approved {
		key = changeDeadlineApproved
	}
	fireAndForget(func(ctx context.Context) {
		if err := h.mentions.WriteChanged(ctx, t.ID, t.Title, c.Email, c.Name, key, nil,
			[]string{dr.RequestedBy}); err != nil {
			slog.Warn("tasks.deadline_decision_notify_failed", "task", t.ID, "err", err)
		}
	})
}

// deciderEmails lists who should hear about a request: everyone who could
// actually decide it, minus the person asking.
//
// The chief over the unit is one of them — CanManageTask has said so since the
// permissions moved onto the org tree, but the notification never did, so a
// request whose author had left simply rotted unanswered.
func deciderEmails(t Task, exclude, chiefEmail string) []string {
	seen := map[string]bool{strings.ToLower(exclude): true}
	out := make([]string, 0, 2)
	add := func(email string) {
		key := strings.ToLower(strings.TrimSpace(email))
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, email)
	}
	for _, p := range t.Responsible {
		add(p.Email)
	}
	add(chiefEmail)
	return out
}
