package tasks

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// AcceptanceNotifier pushes the acceptance events to Telegram. Optional on top
// of EscalationNotifier (*tg.Bot implements both), so the notifier stubs in
// tests need not grow.
type AcceptanceNotifier interface {
	NotifyAcceptance(ctx context.Context, t Task, e AcceptanceEvent, recipients []string)
}

const (
	decisionAccept = "accept"
	decisionReturn = "return"
)

type acceptanceReq struct {
	Decision string `json:"decision"` // accept | return
	Reason   string `json:"reason"`   // one of ReturnReasons, on return
	Note     string `json:"note"`     // required on return
}

// RespondAcceptance records one person's decision on a task sent to them:
// accept it, or send it back to its author with a reason and a comment.
//
// A return takes the whole task back to draft at once — the author reworks it
// and sends it again. An acceptance waits for the others; the last one takes
// the task on to awaiting_start.
func (h *Handler) RespondAcceptance(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req acceptanceReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	note := strings.TrimSpace(req.Note)
	switch req.Decision {
	case decisionAccept:
	case decisionReturn:
		if !ValidReturnReason(req.Reason) {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_reason",
				"reason must be one of "+strings.Join(ReturnReasons, ", "), nil)
			return
		}
		if note == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_note",
				"say what is missing or unclear", nil)
			return
		}
	default:
		httpx.Error(w, http.StatusBadRequest, "invalid_decision", "decision must be accept or return", nil)
		return
	}

	t, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !CanView(claims, t) {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	if t.Status != StatusAwaitingAcceptance {
		httpx.Error(w, http.StatusUnprocessableEntity, "not_awaiting_acceptance",
			"the task is not waiting for acceptance", map[string]any{"status": t.Status})
		return
	}
	// Nobody left to wait for — an earlier completion that failed half-way, or
	// an edit that raced the send: finish it rather than leave it stuck.
	if len(t.PendingAcceptors()) == 0 {
		if !isAmong(claims.Email, t.Responsible) && !auth.CanManageTask(claims, taskZone(t)) {
			httpx.Error(w, http.StatusForbidden, "forbidden",
				"only the people the task waits for can accept it or send it back", nil)
			return
		}
		t2, _, err := h.completeAcceptance(r.Context(), t, claims)
		if httpx.ReloadError(w, err) {
			return
		}
		h.broadcastTask(realtime.EventTaskUpdated, t2)
		httpx.JSON(w, http.StatusOK, t2)
		return
	}
	if !auth.CanAcceptTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the people the task waits for can accept it or send it back", nil)
		return
	}

	now := nowUTC()
	me := auth.NormalizeEmail(claims.Email)
	round := t.AcceptanceRound()
	ev := AcceptanceEvent{Round: round, By: me, ByName: claims.Name, At: now, Note: note}
	// The decision is on the round the caller read: a task returned and sent
	// again meanwhile is a new round they haven't seen.
	sameRound := inRound(round)
	open := bson.M{"status": StatusAwaitingAcceptance, "acceptance": sameRound}

	if req.Decision == decisionReturn {
		ev.Kind, ev.Reason = AcceptanceReturned, req.Reason
		ok, err := h.repo.UpdateWhere(r.Context(), id, open, bson.M{
			"$set": bson.M{"status": StatusDraft, "updated_at": now},
			"$inc": bson.M{"acceptance_returns": 1},
			"$push": bson.M{
				"acceptance": ev,
				"history":    HistoryItem{From: StatusAwaitingAcceptance, To: StatusDraft, By: claims.Email, ByName: claims.Name, At: now, Reason: note},
			},
		})
		if !h.decided(w, r, id, ok, err) {
			return
		}
	} else {
		ev.Kind = AcceptanceAccepted
		// Guarded against a double click: one acceptance per person a round.
		cond := bson.M{
			"status": StatusAwaitingAcceptance,
			"$and": bson.A{
				bson.M{"acceptance": sameRound},
				bson.M{"acceptance": bson.M{"$not": bson.M{"$elemMatch": bson.M{"kind": AcceptanceAccepted, "round": round, "by": me}}}},
			},
		}
		ok, err := h.repo.UpdateWhere(r.Context(), id, cond, bson.M{
			"$set":  bson.M{"updated_at": now},
			"$push": bson.M{"acceptance": ev},
		})
		if !h.decided(w, r, id, ok, err) {
			return
		}
	}

	t2, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	completed := false
	if ev.Kind == AcceptanceAccepted {
		if t2, completed, err = h.completeAcceptance(r.Context(), t2, claims); httpx.ReloadError(w, err) {
			return
		}
	}
	h.broadcastTask(realtime.EventTaskUpdated, t2)
	h.notifyAcceptanceDecision(t2, ev, completed, claims)
	httpx.JSON(w, http.StatusOK, t2)
}

// inRound matches a task whose acceptance log has opened no round after this
// one.
func inRound(round int) bson.M {
	return bson.M{"$not": bson.M{"$elemMatch": bson.M{"kind": AcceptanceSent, "round": bson.M{"$gt": round}}}}
}

// decided answers a guarded decision write that did not land: a db error, or
// a task that moved or was already decided on by this person meanwhile.
// Reports whether the handler should carry on.
func (h *Handler) decided(w http.ResponseWriter, r *http.Request, id string, ok bool, err error) bool {
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return false
	}
	if ok {
		return true
	}
	cur, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return false
	}
	httpx.Error(w, http.StatusConflict, "acceptance_changed",
		"the task changed while this decision was being made; read it again",
		map[string]any{"status": cur.Status})
	return false
}

// completeAcceptance moves the task on to awaiting_start once nobody is left to
// accept it. Called after an acceptance, and after an edit of who is
// responsible, which can leave nobody left. Idempotent: of two concurrent last
// acceptances one moves the task, the other finds it moved. Reports whether
// this call moved it.
//
// The write is conditional on the version the pending set was computed from
// (updated_at): somebody named responsible in between must accept too, so a
// lost race re-reads and decides again.
func (h *Handler) completeAcceptance(ctx context.Context, t Task, c *httpx.Claims) (Task, bool, error) {
	for attempt := 0; attempt < 3; attempt++ {
		if t.Status != StatusAwaitingAcceptance || len(t.PendingAcceptors()) > 0 {
			return t, false, nil
		}
		now := nowUTC()
		moved, err := h.repo.UpdateWhere(ctx, t.ID,
			bson.M{"status": StatusAwaitingAcceptance, "updated_at": t.UpdatedAt},
			bson.M{
				"$set":  bson.M{"status": StatusAwaitingStart, "accepted_at": now, "updated_at": now},
				"$push": bson.M{"history": HistoryItem{From: StatusAwaitingAcceptance, To: StatusAwaitingStart, By: c.Email, ByName: c.Name, At: now}},
			})
		if err != nil {
			return t, false, err
		}
		if t, err = h.repo.Get(ctx, t.ID); err != nil || moved {
			return t, moved, err
		}
	}
	return t, false, nil
}

// reopenAcceptance starts the round over when the author changed the task in
// substance (EditedFields) after someone had already accepted it: they agreed
// to a task that no longer exists. A new round from the same sender, so it
// waits for the same people; the edit is recorded on its "sent" event. Those
// people are told the task changed and has to be accepted again — so a second
// request to accept reads as what it is, not as a glitch. Reports whether it
// reopened, and who was told.
func (h *Handler) reopenAcceptance(ctx context.Context, before, after Task, c *httpx.Claims) (Task, []string) {
	if after.Status != StatusAwaitingAcceptance {
		return after, nil
	}
	round := after.AcceptanceRound()
	if len(after.acceptedIn(round)) == 0 {
		return after, nil
	}
	fields := EditedFields(before, after)
	if len(fields) == 0 {
		return after, nil
	}
	sent, ok := after.roundSent()
	if !ok {
		return after, nil
	}
	ev := AcceptanceEvent{Kind: AcceptanceSent, Round: round + 1, By: sent.By, ByName: sent.ByName, At: nowUTC(), Edited: fields}
	moved, err := h.repo.UpdateWhere(ctx, after.ID,
		bson.M{"status": StatusAwaitingAcceptance, "acceptance": inRound(round)},
		bson.M{"$push": bson.M{"acceptance": ev}})
	if err != nil || !moved {
		if err != nil {
			slog.Warn("acceptance not reopened after edit", "task_id", after.ID, "err", err)
		}
		return after, nil
	}
	t2, err := h.repo.Get(ctx, after.ID)
	if err != nil {
		return after, nil
	}
	told := emailsExcept(t2.PendingAcceptors(), c.Email)
	h.pushAcceptance(t2, ev, changeAcceptanceReset,
		map[string]string{"round": strconv.Itoa(ev.Round), "fields": strings.Join(fields, ",")}, told, c)
	return t2, told
}

// roundSent is the event that opened the task's current round.
func (t Task) roundSent() (AcceptanceEvent, bool) {
	round := t.AcceptanceRound()
	for _, e := range t.Acceptance {
		if e.Kind == AcceptanceSent && e.Round == round {
			return e, true
		}
	}
	return AcceptanceEvent{}, false
}

// acceptedIn lists who accepted in the round.
func (t Task) acceptedIn(round int) []string {
	var out []string
	for _, e := range t.Acceptance {
		if e.Kind == AcceptanceAccepted && e.Round == round {
			out = append(out, e.By)
		}
	}
	return out
}

// notifyAcceptanceMove tells people about a move into or out of acceptance:
// the people it now waits for when it is sent, those it waited for when the
// author takes it back.
func (h *Handler) notifyAcceptanceMove(t Task, from, to string, c *httpx.Claims) {
	switch {
	case to == StatusAwaitingAcceptance:
		ev, ok := t.roundSent()
		if !ok {
			return
		}
		h.pushAcceptance(t, ev, changeAcceptanceRequested, map[string]string{"round": strconv.Itoa(ev.Round)},
			emailsExcept(t.PendingAcceptors(), c.Email), c)
	case from == StatusAwaitingAcceptance && to == StatusDraft && len(t.Acceptance) > 0:
		ev := t.Acceptance[len(t.Acceptance)-1]
		if ev.Kind != AcceptanceRecalled {
			return
		}
		h.pushAcceptance(t, ev, changeAcceptanceRecalled, nil,
			emailsExcept(t.Acceptors(t.roundSender(ev.Round)), c.Email), c)
	}
}

// notifyAcceptanceDecision tells the author and the sender what was decided.
func (h *Handler) notifyAcceptanceDecision(t Task, ev AcceptanceEvent, completed bool, c *httpx.Claims) {
	to := emailsExcept(appendMissing([]string{auth.NormalizeEmail(t.CreatedBy)}, auth.NormalizeEmail(t.roundSender(ev.Round))), c.Email)
	switch {
	case ev.Kind == AcceptanceReturned:
		// Whoever accepted already hears too: the task they took is back in draft.
		for _, e := range t.acceptedIn(ev.Round) {
			to = appendMissing(to, e)
		}
		h.pushAcceptance(t, ev, changeAcceptanceReturned, map[string]string{"reason": ev.Reason, "note": ev.Note}, emailsExcept(to, c.Email), c)
	case completed:
		h.pushAcceptance(t, ev, changeAcceptanceCompleted, nil, to, c)
	default:
		h.pushAcceptance(t, ev, changeAcceptanceAccepted, nil, to, c)
	}
}

// pushAcceptance writes the inbox rows and, for whoever has Telegram linked,
// the push. Best-effort: the decision is already recorded.
func (h *Handler) pushAcceptance(t Task, ev AcceptanceEvent, key string, args map[string]string, recipients []string, c *httpx.Claims) {
	if len(recipients) == 0 {
		return
	}
	email, name := c.Email, c.Name
	fireAndForget(func(ctx context.Context) {
		if h.mentions != nil {
			if err := h.mentions.WriteChanged(ctx, t.ID, t.Title, email, name, key, args, recipients); err != nil {
				slog.Warn("tasks.acceptance_notify_failed", "task", t.ID, "key", key, "err", err)
			}
		}
		if n, ok := h.tg.(AcceptanceNotifier); ok && n != nil {
			// The completion is news of its own in Telegram; a single
			// acceptance among several stays in the inbox.
			if key == changeAcceptanceAccepted {
				return
			}
			n.NotifyAcceptance(ctx, t, ev, recipients)
		}
	})
}
