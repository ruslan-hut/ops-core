package tasks

import (
	"context"
	"fmt"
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

// ---------- Move ----------

type moveReq struct {
	Status       string `json:"status"`
	Reason       string `json:"reason"`
	LearningNote string `json:"learningNote"` // Phase L3 — captured on close
	// WithOpenParts finishes a job split between people while somebody's
	// part is still open. Refused without it, so that leaving a person's
	// work behind is always a decision somebody took (see parts.go).
	WithOpenParts bool `json:"withOpenParts"`
}

// Move takes a task to another status. The status may be any the caller can
// reach: one legal move away, or several, in which case the moves between are
// made in order and in one write (see Route and applyMove). A single legal move
// is checked exactly as it was before routes existed — same checks, same order,
// same messages — because that is the shape every other caller of this endpoint
// already knows.
func (h *Handler) Move(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req moveReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if !ValidStatus(req.Status) {
		httpx.Error(w, http.StatusBadRequest, "invalid_status", "bad status", nil)
		return
	}
	t, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())

	// A legal single move keeps its own path: authority is checked below,
	// after the reason and the dependencies, which is the order the API has
	// always answered in. Routing is for a status no single move reaches.
	path := []string{req.Status}
	gated := false
	if !CanMoveTask(t, req.Status) {
		p, _ := Route(t, req.Status, func(from, to string) bool {
			st := t
			st.Status = from
			return CanMoveAs(claims, st, to)
		})
		if p == nil {
			h.refuseRoute(w, t, req.Status, claims)
			return
		}
		path, gated = p, true
	}

	if req.Status == StatusBlocked && req.Reason == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_reason",
			"blocked_reason required to move to blocked", nil)
		return
	}
	if ReturnsToPrep(t.Status, req.Status) && strings.TrimSpace(req.Reason) == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_reason",
			"a reason is required to return a task to preparation", nil)
		return
	}

	// Finish-to-Start gate: starting work (moving INTO in_progress)
	// requires every dep to be in done|archived. Other transitions
	// stay free — once started, a task can react to the world
	// regardless of dep state. Missing deps (deleted tasks) count as
	// satisfied per the DependsOn doc-comment. One probe covers a whole
	// route: DepsSatisfied reads this task's dependsOn and the other tasks'
	// statuses, neither of which a step of this route changes. Taking a
	// hand-in back starts nothing: the work was under way before it.
	if contains(path, StatusInProgress) && !RecallsReview(t.Status, req.Status) && len(t.DependsOn) > 0 &&
		!DepsSatisfied(r.Context(), h.repo, t) {
		httpx.Error(w, http.StatusUnprocessableEntity, "deps_not_satisfied",
			"this task has unfinished dependencies — close them before starting", nil)
		return
	}

	if !gated {
		// A round with nobody in it is a 422 for whoever may return the task
		// at all; moveDenied refuses it too, so it is never offered.
		if ReturnsToPrep(t.Status, req.Status) && auth.CanReturnToPrep(claims, taskZone(t)) &&
			nobodyToAccept(claims, t, req.Status) {
			httpx.Error(w, http.StatusUnprocessableEntity, "nobody_to_accept",
				"nobody else is named responsible, so there is nobody to accept this task; return it to draft", nil)
			return
		}
		if msg := moveDenied(claims, t, req.Status); msg != "" {
			httpx.Error(w, http.StatusForbidden, "not_authorized", msg, nil)
			return
		}
	}
	// Finishing a job while a part of it is still open leaves that person's
	// work behind. Asked after the authority check: a caller who may not
	// close the task learns nothing about what hangs under it. Asked of the
	// target alone, because a finishing status is always the last step of a
	// route — the only moves out of one are decisions, which never are.
	if finishes(req.Status) && !req.WithOpenParts {
		if open := openPartCount(r.Context(), h.repo, id); open > 0 {
			httpx.Error(w, http.StatusUnprocessableEntity, "parts_open",
				"this job still has open parts", map[string]any{"open": open})
			return
		}
	}

	h.applyMove(w, r, t, path, req, claims)
}

// refuseRoute answers an unreachable status: 422 when no chain of moves leads
// there at all, 403 when one does but a step of it is not the caller's to make
// — the same two answers a single move gives, and the gate's own words for the
// step that stopped it.
func (h *Handler) refuseRoute(w http.ResponseWriter, t Task, to string, claims *httpx.Claims) {
	free, _ := Route(t, to, func(string, string) bool { return true })
	if free == nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "illegal_transition",
			"cannot move from "+t.Status+" to "+to, nil)
		return
	}
	msg := "only the responsible, owner, or a chief over this unit can move this task"
	from := t.Status
	for _, step := range free {
		st := t
		st.Status = from
		if m := moveDenied(claims, st, step); m != "" {
			msg = m
			break
		}
		from = step
	}
	httpx.Error(w, http.StatusForbidden, "not_authorized", msg, nil)
}

// applyMove writes the whole route in one update — the task lands on the last
// status of the path and history gets a row per step — then fires the move's
// side effects once, from the route's ends. The write is conditional on the
// status the route was planned against: the plan is only valid from there, and
// without the condition a move that raced another would push history rows
// describing transitions that never happened. A status-only condition doesn't
// catch a concurrent write to some other field (a reviewer named while a
// no-review close is in flight) — that race is older than this and left alone.
func (h *Handler) applyMove(w http.ResponseWriter, r *http.Request, t Task, path []string, req moveReq, claims *httpx.Claims) {
	target := path[len(path)-1]
	base := nowUTC()
	// A millisecond apart, because the activity feed sorts on the timestamp
	// and BSON keeps milliseconds: equal stamps would render the route's
	// steps oldest-first inside a newest-first feed.
	last := base.Add(time.Duration(len(path)-1) * time.Millisecond)

	set := bson.M{"status": target, "updated_at": last}
	if target == StatusBlocked {
		set["blocked_reason"] = req.Reason
	} else if t.BlockedReason != "" {
		// What blocked a task is only true while it is blocked; left behind,
		// it reads as the task's current state on every surface.
		set["blocked_reason"] = ""
	}
	if target == StatusClosed {
		// Persist the optional learning note captured by the close dialog. An
		// empty value is fine — the field stays unset so the dashboard feed
		// just doesn't list this task.
		if note := strings.TrimSpace(req.LearningNote); note != "" {
			set["learning_note"] = note
		}
	}
	if reopens(t.Status, target) {
		// Re-opening a closed task: clear the prior learning note so it doesn't
		// auto-resurface in the "Recent Lessons" feed if the task is later
		// re-closed without a fresh note.
		set["learning_note"] = ""
	}

	hist := make([]HistoryItem, 0, len(path))
	var accEvents []AcceptanceEvent
	round := t.AcceptanceRound()
	from := t.Status
	for i, to := range path {
		at := base.Add(time.Duration(i) * time.Millisecond)
		switch {
		case to == StatusAwaitingAcceptance:
			// A return opens a new round like any send: what was accepted in
			// the old one no longer counts (PendingAcceptors reads this round).
			round++
			ev := AcceptanceEvent{Kind: AcceptanceSent, Round: round, By: claims.Email, ByName: claims.Name, At: at}
			if ReturnsToPrep(from, to) {
				ev.Note = req.Reason
			}
			accEvents = append(accEvents, ev)
		case from == StatusAwaitingAcceptance && to == StatusDraft:
			accEvents = append(accEvents, AcceptanceEvent{Kind: AcceptanceRecalled, Round: round, By: claims.Email, ByName: claims.Name, At: at, Note: req.Reason})
		}
		reason := ""
		if i == len(path)-1 {
			// The reason belongs to the status that was asked for.
			reason = req.Reason
		}
		hist = append(hist, HistoryItem{
			From: from, To: to, By: claims.Email, ByName: claims.Name,
			At: at, Reason: reason,
		})
		from = to
	}

	push := bson.M{"history": bson.M{"$each": hist}}
	reviewSet, returned := reviewMoveFields(t, target, last, claims)
	for k, v := range reviewSet {
		set[k] = v
	}
	if returned != nil {
		push["deadline_changes"] = *returned
	}
	if len(accEvents) > 0 {
		push["acceptance"] = bson.M{"$each": accEvents}
	}
	if ReturnsToPrep(t.Status, target) {
		if c, ok := h.leftOpenNote(r.Context(), t.ID, claims, last); ok {
			push["comments"] = c
		}
	}
	moved, err := h.repo.UpdateIfStatus(r.Context(), t.ID, t.Status, set, push)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	if !moved {
		// Somebody moved it first. If they moved it where this caller was
		// going, that is the outcome they asked for — say so rather than
		// inventing a conflict.
		cur, getErr := h.repo.Get(r.Context(), t.ID)
		if getErr == nil && cur.Status == target {
			httpx.JSON(w, http.StatusOK, cur)
			return
		}
		if getErr != nil {
			httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
			return
		}
		httpx.Error(w, http.StatusConflict, "status_changed",
			"the task moved to "+cur.Status+" while this move was being prepared; read it again",
			map[string]any{"status": cur.Status})
		return
	}

	if closingResolution(target) != "" {
		h.resolveEscalationsOnFinish(r.Context(), []string{t.ID}, target, claimsPerson(claims))
	} else {
		h.clearAutoEscalations(r.Context(), t, newActivity(activityStatus, claims.Name, claims.Email, last))
	}
	t2, err := h.repo.Get(r.Context(), t.ID)
	if httpx.ReloadError(w, err) {
		return
	}
	// Sent with nobody left to wait for (the responsible were changed while
	// this move was in flight): it is accepted already.
	if target == StatusAwaitingAcceptance {
		if t3, _, err := h.completeAcceptance(r.Context(), t2, claims); err == nil {
			t2 = t3
		}
	}
	h.broadcastTask(realtime.EventTaskUpdated, t2)
	// The first step, so a route that released the task says so even when it
	// carried on past awaiting_start.
	h.notifyReleased(t2, t.Status, path[0], claims)
	h.notifyAcceptanceMove(t2, t.Status, target, claims)
	// The target, so a route that only passed through review does not ask the
	// reviewer to sign off work that is already signed off.
	h.notifyReviewRequested(t2, target, claims)

	// Inbox: status change is the most user-facing "task changed"
	// signal. Fire `changed` to every responsible plus the author (COO
	// policy — the creator hears about movement by default; e.g. the
	// responsible sends the work to review, the author gets pinged to
	// come and check). Participants stay out unless @mentioned. One ping
	// for the whole route: the news is where the task ended up.
	// Best-effort.
	// A move into or out of acceptance has its own notice (notifyAcceptanceMove).
	// A return to preparation is news for everyone on the task whichever way
	// it goes, and the reason is the point of it; the people a returned task
	// waits for get the acceptance request on top.
	if h.mentions != nil && ReturnsToPrep(t.Status, target) {
		if recipients := changedRecipients(t2, claims.Email, h.chiefEmailFor(t2)); len(recipients) > 0 {
			_ = h.mentions.WriteChanged(r.Context(), t2.ID, t2.Title, claims.Email, claims.Name,
				changeReturnedToPrep, map[string]string{"status": target, "reason": req.Reason}, recipients)
		}
	} else if h.mentions != nil && target != StatusAwaitingAcceptance && t.Status != StatusAwaitingAcceptance {
		recipients := changedRecipients(t2, claims.Email, h.chiefEmailFor(t2))
		// Work sent for review is the reviewer's cue to come and sign it off.
		if target == StatusAwaitingReview && t2.Reviewer != nil {
			recipients = emailsExcept(appendMissing(recipients, t2.Reviewer.Email), claims.Email)
		}
		// And work taken back is no longer theirs to check.
		if RecallsReview(t.Status, target) && t2.Reviewer != nil {
			recipients = emailsExcept(appendMissing(recipients, t2.Reviewer.Email), claims.Email)
		}
		if len(recipients) > 0 {
			_ = h.mentions.WriteChanged(r.Context(), t2.ID, t2.Title, claims.Email, claims.Name,
				changeStatus, map[string]string{"status": target}, recipients)
		}
	}

	// Cross-functional bonus payout — fires once per close, only when
	// transitioning into done (re-opening + re-closing creates a fresh
	// snapshot, which is desired). Recorder is nil-safe: when the
	// bonuses package isn't wired, the close path proceeds normally.
	// Errors are logged via the recorder's caller and don't abort the
	// response — bonus accounting is bookkeeping, not gating.
	if t.Status != StatusClosed && target == StatusClosed && h.bonuses != nil {
		if err := h.bonuses.RecordTaskClose(r.Context(), t2); err != nil {
			// Don't surface to the user — the close itself succeeded.
			// Logged so the operator can investigate; bonus accounting
			// is reconcilable from history if a record was missed.
			slog.Error("bonus record on close",
				"task_id", t2.ID, "err", err)
		}
	}

	httpx.JSON(w, http.StatusOK, t2)
}

// leftOpenNote is the comment a return to preparation leaves when the task
// still has open parts or open tasks waiting on it. The return touches none of
// them — whoever reworks the task decides — but it has to be on record that
// they were left as they were. ok is false when nothing is open; a failed
// lookup counts as nothing, the return must not hang on it.
func (h *Handler) leftOpenNote(ctx context.Context, id string, c *httpx.Claims, at time.Time) (Comment, bool) {
	parts := openPartCount(ctx, h.repo, id)
	deps, err := h.repo.CountOpenDependents(ctx, id)
	if err != nil {
		deps = 0
	}
	if parts == 0 && deps == 0 {
		return Comment{}, false
	}
	var what []string
	if parts > 0 {
		what = append(what, fmt.Sprintf("відкриті частини: %d", parts))
	}
	if deps > 0 {
		what = append(what, fmt.Sprintf("відкриті задачі, що від неї залежать: %d", deps))
	}
	return Comment{
		ID: "c" + uuid.NewString(), Author: c.Email, Name: c.Name, At: at,
		Text: "Задачу повернуто на підготовку. Залишено як є — " + strings.Join(what, "; ") + ".",
	}, true
}

type blockedReasonReq struct {
	Reason string `json:"reason"`
}

// SetBlockedReason rewrites why a blocked task is stuck, which can change while
// it stays blocked. It sits outside Patch because the reason is the assignee's
// report on the work (CanProgressTask), not the shape of the task. The old
// reason stays in the history row of the move or change that set it.
func (h *Handler) SetBlockedReason(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req blockedReasonReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	t, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanProgressTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the people on this task can change why it is blocked", nil)
		return
	}
	if t.Status != StatusBlocked {
		httpx.Error(w, http.StatusUnprocessableEntity, "not_blocked", "task is not blocked", nil)
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_reason", "blocked reason required", nil)
		return
	}
	if reason == t.BlockedReason {
		httpx.JSON(w, http.StatusOK, t)
		return
	}
	now := nowUTC()
	set := bson.M{"blocked_reason": reason, "updated_at": now}
	hist := HistoryItem{From: StatusBlocked, To: StatusBlocked, By: claims.Email, ByName: claims.Name, At: now, Reason: reason}
	if err := h.repo.Update(r.Context(), id, set, bson.M{"history": hist}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	t2, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t2)
	if h.mentions != nil {
		if recipients := changedRecipients(t2, claims.Email, h.chiefEmailFor(t2)); len(recipients) > 0 {
			_ = h.mentions.WriteChanged(r.Context(), t2.ID, t2.Title, claims.Email, claims.Name,
				changeFields, map[string]string{"fields": "blockedReason"}, recipients)
		}
	}
	httpx.JSON(w, http.StatusOK, t2)
}

// resolveEscalationsOnFinish resolves the open escalations of tasks that just
// moved into closed or archived; any other status is a no-op, so reopening
// leaves them as they are. Runs after the status write: the move has already
// happened, so a failure here is logged and left to the boot-time backfill
// (Repo.ResolveEscalationsOfFinished) rather than failing the request.
func (h *Handler) resolveEscalationsOnFinish(ctx context.Context, ids []string, status string, by Person) {
	resolution := closingResolution(status)
	if resolution == "" || len(ids) == 0 {
		return
	}
	if _, err := h.repo.ResolveOpenEscalations(ctx, bson.M{"_id": bson.M{"$in": ids}}, resolution, by); err != nil {
		slog.Warn("resolve escalations on finish failed", "tasks", ids, "status", status, "err", err)
	}
}

// reopens reports whether a move takes a closed task back into work.
// Archiving is not a reopen: the task stays finished and keeps its learning
// note (BulkMove never cleared it either).
func reopens(from, to string) bool {
	return from == StatusClosed && to != StatusClosed && to != StatusArchived
}

// CanMoveAs reports whether the caller may make this move now: the transition is
// legal and within their authority. For clients deciding what to offer; the move
// itself still runs every gate.
func CanMoveAs(c *httpx.Claims, t Task, to string) bool {
	return CanMoveTask(t, to) && moveDenied(c, t, to) == ""
}

// notifyReleased tells the people on a task it has come to them, when the move
// is the release from draft. A return to "awaiting start" from work is not news.
func (h *Handler) notifyReleased(t Task, from, to string, c *httpx.Claims) {
	if h.tg == nil || from != StatusDraft || to != StatusAwaitingStart {
		return
	}
	email, name := c.Email, c.Name
	fireAndForget(func(ctx context.Context) {
		h.tg.NotifyTaskReleased(ctx, t, email, name)
	})
}

// notifyReviewRequested tells the reviewer that work has come to them to sign
// off, unless they sent it there themselves.
func (h *Handler) notifyReviewRequested(t Task, to string, c *httpx.Claims) {
	if h.tg == nil || to != StatusAwaitingReview || t.Reviewer == nil ||
		strings.EqualFold(t.Reviewer.Email, c.Email) {
		return
	}
	email, name := c.Email, c.Name
	fireAndForget(func(ctx context.Context) {
		h.tg.NotifyReviewRequested(ctx, t, email, name)
	})
}

// moveDenied is the authority check on a status move, shared by Move and
// BulkMove so a batch can never do what single moves can't. The transition
// itself must already be legal (CanMoveTask). Returns "" when allowed,
// otherwise why not.
func moveDenied(claims *httpx.Claims, t Task, to string) string {
	z := taskZone(t)
	switch {
	case ReturnsToPrep(t.Status, to):
		// Undoing what the doers agreed to is the head's decision, not part
		// of doing the work, so CanProgressTask below is no way in.
		if !auth.CanReturnToPrep(claims, z) {
			return "only a chief over this unit or an admin can return this task to preparation"
		}
		if nobodyToAccept(claims, t, to) {
			return "nobody else is named responsible, so there is nobody to accept this task; return it to draft"
		}
		return ""
	case t.Status == StatusAwaitingAcceptance && to == StatusDraft:
		// Taking a sent task back is the author's (or whoever manages it);
		// the people it waits for send it back through acceptance instead,
		// with a reason.
		if !auth.CanManageTask(claims, z) {
			return "only the author, a chief over this unit, or an admin can take this task back; to send it back, return it from acceptance"
		}
		return ""
	case t.Status == StatusDraft && to == StatusAwaitingAcceptance:
		// An agent's own draft skips acceptance by default, but the agent may
		// ask for the round when it wants the people named to decide who does
		// the work — responsible are only changed before acceptance.
		if !t.NeedsAcceptance(senderEmail(claims)) {
			return "nobody else is named responsible, so there is nobody to accept this task; release it to awaiting_start"
		}
		if !auth.CanReleaseTask(claims, z) {
			return "only the author, a chief over this unit, or an admin can send this task for acceptance"
		}
		return ""
	case t.Status == StatusDraft && ReleaseNeedsAcceptance(claims, t):
		// Any other way out of a draft — the release, the ops shortcut —
		// would hand the work to people who have not taken it.
		return "the people named responsible have to accept this task first: send it to awaiting_acceptance"
	case t.Status == StatusAwaitingReview && to == StatusClosed:
		// The sign-off: the reviewer's, or the manager's when there is none.
		if !auth.CanFinalCloseTask(claims, z) {
			return "only the reviewer or an admin can sign this task off"
		}
		return ""
	case t.Status == StatusAwaitingReview && to == StatusAwaitingStart:
		// Pulled back by whoever submitted it, or rejected by the reviewer. It
		// waits for the doer to start it again.
		if !auth.CanReturnTask(claims, z) {
			return "only the responsible person, the reviewer, or an admin can return this task"
		}
		return ""
	case RecallsReview(t.Status, to):
		if !auth.CanRecallReview(claims, z) {
			return "only the people doing this task can take it back from review; to send it back, return it to awaiting_start"
		}
		return ""
	}
	// Moving a task along is the assignee's job, so responsible / owner
	// qualify even though they can't reshape the task (CanManageTask).
	if !auth.CanProgressTask(claims, z) {
		return "only the responsible, owner, or a chief over this unit can move this task"
	}
	switch {
	case to == StatusInProgress || to == StatusAwaitingReview:
		if !auth.CanStartTask(claims, z) {
			return "only the responsible person, a chief over this unit, or an admin can start or submit this task"
		}
	case to == StatusClosed && closesWithoutReview(t, to):
		// Nobody reviews this task, so acceptance is the doer's — a support
		// ticket filed by an agent is closed by whoever fixed it.
		if !auth.CanStartTask(claims, z) {
			return "only the responsible person, a chief over this unit, or an admin can close this task"
		}
	case to == StatusClosed:
		// Any other way into closed (none in the graph today) is a sign-off.
		if !auth.CanFinalCloseTask(claims, z) {
			return "only the reviewer or an admin can close this task"
		}
	case t.Status == StatusDraft && to == StatusAwaitingStart:
		// Release takes the rights of the responsible, not merely
		// CanProgressTask. Unpacking is optional — a task may be released packed.
		if !auth.CanReleaseTask(claims, z) {
			return "only the responsible, a chief over this unit, or an admin can release this task"
		}
	}
	return ""
}

// ReleaseNeedsAcceptance reports whether c releasing the draft t has to go
// through acceptance: someone besides its author and c is named responsible,
// and c isn't an AI agent's account releasing a task it wrote. A bot doesn't
// answer a task returned from acceptance, so by default its task goes straight
// to awaiting_start; it may still send it to awaiting_acceptance explicitly.
func ReleaseNeedsAcceptance(c *httpx.Claims, t Task) bool {
	if auth.IsAgent(c) && strings.EqualFold(strings.TrimSpace(c.Email), strings.TrimSpace(t.CreatedBy)) {
		return false
	}
	return t.NeedsAcceptance(senderEmail(c))
}

// nobodyToAccept reports whether returning accepted work to awaiting_acceptance
// would open a round with nobody in it: the caller sends it, so the acceptors
// are the responsible minus its author and the caller. Such a round would be
// completed on the spot (completeAcceptance) and the task would land back in
// awaiting_start — a return that returned nothing.
func nobodyToAccept(c *httpx.Claims, t Task, to string) bool {
	return to == StatusAwaitingAcceptance && !t.NeedsAcceptance(senderEmail(c))
}

// senderEmail is the caller's address, "" without claims.
func senderEmail(c *httpx.Claims) string {
	if c == nil {
		return ""
	}
	return c.Email
}

// ---------- Bulk ----------

// maxBulkIDs caps the number of ids accepted by bulk endpoints. Keeps a
// runaway client from issuing a giant $in query and, in BulkMove, from
// triggering an arbitrarily long per-task validation loop.
const maxBulkIDs = 200

type bulkMoveReq struct {
	IDs    []string `json:"ids"`
	Status string   `json:"status"`
	Reason string   `json:"reason"`
}

// BulkMove applies the same gates as the single-task Move to every id:
// transition graph, blocked-reason requirement, and moveDenied.
// Tasks the caller cannot legally move are skipped (counted under "skipped")
// rather than failing the whole batch.
func (h *Handler) BulkMove(w http.ResponseWriter, r *http.Request) {
	var req bulkMoveReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if !ValidStatus(req.Status) || len(req.IDs) == 0 {
		httpx.Error(w, http.StatusBadRequest, "invalid_args", "ids and valid status required", nil)
		return
	}
	if len(req.IDs) > maxBulkIDs {
		httpx.Error(w, http.StatusBadRequest, "too_many_ids",
			"too many ids in one bulk request", nil)
		return
	}
	if req.Status == StatusBlocked && req.Reason == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_reason",
			"blocked_reason required to move to blocked", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	ctx := r.Context()
	var updated int
	skipped := 0
	moved := make([]string, 0, len(req.IDs))
	for _, id := range req.IDs {
		t, err := h.repo.Get(ctx, id)
		if err != nil {
			skipped++
			continue
		}
		if !CanMoveTask(t, req.Status) {
			skipped++
			continue
		}
		// The same gates single-task Move applies. They used to be missing
		// here, which made the batch endpoint a way around the sign-off.
		if moveDenied(claims, t, req.Status) != "" {
			skipped++
			continue
		}
		// Same FS gate as single-task Move — unsatisfied deps block
		// the start. Skipped here rather than failing the whole batch
		// so the caller can retry after closing the deps.
		if req.Status == StatusInProgress && len(t.DependsOn) > 0 &&
			!DepsSatisfied(ctx, h.repo, t) {
			skipped++
			continue
		}
		// Handing a task over, or taking it back, is one task at a time: it
		// opens or closes a round of the acceptance log and tells the people
		// on it, which this write does not do.
		if req.Status == StatusAwaitingAcceptance || t.Status == StatusAwaitingAcceptance {
			skipped++
			continue
		}
		// So is taking accepted work back: it tells the people on it why and
		// notes what it leaves open, which this write does not do either.
		if ReturnsToPrep(t.Status, req.Status) {
			skipped++
			continue
		}
		// And taking work back from review: the reviewer is told, which this
		// write does not do.
		if RecallsReview(t.Status, req.Status) {
			skipped++
			continue
		}
		// And the same open-parts gate. Skipped rather than failing the
		// batch, and without the single-task opt-out: a job whose parts are
		// still open is finished one at a time, where the person is told
		// whose work they are leaving behind.
		if finishes(req.Status) && openPartCount(ctx, h.repo, id) > 0 {
			skipped++
			continue
		}
		now := nowUTC()
		set := bson.M{"status": req.Status, "updated_at": now}
		if req.Status == StatusBlocked {
			set["blocked_reason"] = req.Reason
		} else if t.BlockedReason != "" {
			set["blocked_reason"] = ""
		}
		hist := HistoryItem{From: t.Status, To: req.Status, By: claims.Email, ByName: claims.Name, At: now, Reason: req.Reason}
		push := bson.M{"history": hist}
		reviewSet, returned := reviewMoveFields(t, req.Status, now, claims)
		for k, v := range reviewSet {
			set[k] = v
		}
		if returned != nil {
			push["deadline_changes"] = *returned
		}
		// On the status it was read at: what the move writes beside the status
		// (a return's new deadline) was worked out from that read.
		ok, err := h.repo.UpdateIfStatus(ctx, id, t.Status, set, push)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
		if !ok {
			skipped++
			continue
		}
		moved = append(moved, id)
		updated++
		if closingResolution(req.Status) == "" {
			h.clearAutoEscalations(ctx, t, newActivity(activityStatus, claims.Name, claims.Email, now))
		}
		h.notifyReleased(t, t.Status, req.Status, claims)
		h.notifyReviewRequested(t, req.Status, claims)
	}
	h.resolveEscalationsOnFinish(ctx, moved, req.Status, claimsPerson(claims))
	h.broadcast(realtime.EventTasksReload, nil)
	httpx.JSON(w, http.StatusOK, map[string]any{"updated": updated, "skipped": skipped})
}

type bulkPriorityReq struct {
	IDs      []string `json:"ids"`
	Priority string   `json:"priority"`
}

// BulkPriority gates each id with CanManageTask: system admin, the
// creator, responsible[], owner_email, or a manager in zone. Tasks the
// caller cannot manage are counted under "skipped" rather than failing
// the whole batch — same shape as BulkMove.
func (h *Handler) BulkPriority(w http.ResponseWriter, r *http.Request) {
	var req bulkPriorityReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if !ValidPriority(req.Priority) || len(req.IDs) == 0 {
		httpx.Error(w, http.StatusBadRequest, "invalid_args", "ids and valid priority required", nil)
		return
	}
	if len(req.IDs) > maxBulkIDs {
		httpx.Error(w, http.StatusBadRequest, "too_many_ids",
			"too many ids in one bulk request", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	ctx := r.Context()
	// Each changed task logs the change like a PATCH does (field_changes).
	allowed := map[string][]FieldChange{}
	skipped := 0
	now := time.Now().UTC()
	for _, id := range req.IDs {
		t, err := h.repo.Get(ctx, id)
		if err != nil {
			skipped++
			continue
		}
		if !auth.CanManageTask(claims, taskZone(t)) {
			skipped++
			continue
		}
		allowed[id] = fieldChanges(t, map[string]any{"priority": req.Priority}, claims, now)
	}
	var n int64
	if len(allowed) > 0 {
		var err error
		n, err = h.repo.BulkPriority(ctx, allowed, req.Priority)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
	}
	h.broadcast(realtime.EventTasksReload, nil)
	httpx.JSON(w, http.StatusOK, map[string]any{"updated": n, "skipped": skipped})
}

type bulkDeleteReq struct {
	IDs []string `json:"ids"`
}

// BulkDelete permanently removes every task whose id is in the request
// body, together with everything other packages hold about it (see
// purge). The route is gated to system admins only — this is the
// cleanup tool for test data before release, not part of the everyday
// flow, which is the soft archive in Delete. Per-task gates are
// bypassed by design; non-admin callers never reach this handler
// because the route group requires RequireSystemAdmin.
func (h *Handler) BulkDelete(w http.ResponseWriter, r *http.Request) {
	var req bulkDeleteReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 {
		httpx.Error(w, http.StatusBadRequest, "invalid_args", "ids required", nil)
		return
	}
	if len(req.IDs) > maxBulkIDs {
		httpx.Error(w, http.StatusBadRequest, "too_many_ids",
			"too many ids in one bulk request", nil)
		return
	}
	n, err := h.purge(r.Context(), req.IDs)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"deleted": n})
}

// Purge permanently removes one task — the single-task sibling of
// BulkDelete, same admin-only route group. Unlike Delete it leaves no
// archived row behind: the task vanishes from every list, inbox,
// file store and bonus ledger.
func (h *Handler) Purge(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	n, err := h.purge(r.Context(), []string{id})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	if n == 0 {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PurgeTasks is purge for other packages — the playbook run delete
// removes a run's tasks through it so they get the same cascade.
func (h *Handler) PurgeTasks(ctx context.Context, ids []string) (int64, error) {
	return h.purge(ctx, ids)
}

// purge hard-deletes the tasks, then runs every purge hook so the
// notifications, files and bonus records pointing at them go too — a
// purged test task must not linger in anyone's inbox or payout.
// Hooks run even when some ids were already gone, so a retry after a
// partial failure finishes the cleanup.
func (h *Handler) purge(ctx context.Context, ids []string) (int64, error) {
	n, err := h.repo.Purge(ctx, ids)
	if err != nil {
		return n, err
	}
	for _, hook := range h.purgeHooks {
		if err := hook(ctx, ids); err != nil {
			return n, err
		}
	}
	h.broadcast(realtime.EventTasksPurged, map[string]any{"ids": ids})
	return n, nil
}

// finishes reports whether a move ends the work — the two statuses that
// declare a task done with and without a sign-off.
func finishes(status string) bool {
	return status == StatusClosed || status == StatusAwaitingReview
}
