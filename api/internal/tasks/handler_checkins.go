package tasks

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// ---------- Checkin ----------

type checkinReq struct {
	Progress string `json:"progress"`
	Metric   string `json:"metric"`
	Blockers string `json:"blockers"`
	NextStep string `json:"nextStep"`
}

func (h *Handler) AddCheckin(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req checkinReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Progress == "" || req.NextStep == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_fields",
			"progress and nextStep required", nil)
		return
	}
	// A check-in is a progress report on work in flight, so it belongs to the
	// people actually doing it (plus anyone who can manage the task). This was
	// ungated for a long time while the docs claimed otherwise.
	cur, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanProgressTask(claims, taskZone(cur)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only someone working on this task can check in", nil)
		return
	}
	c := Checkin{
		ID: "ck" + uuid.NewString(), Author: claims.Email, Name: claims.Name,
		Progress: req.Progress, Metric: req.Metric, Blockers: req.Blockers,
		NextStep: req.NextStep, At: nowUTC(),
	}
	err = h.repo.Update(r.Context(), id,
		bson.M{"updated_at": c.At},
		bson.M{"checkins": c})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.clearAutoEscalations(r.Context(), cur, newActivity(activityCheckin, c.Name, c.Author, c.At))
	t, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t)
	httpx.JSON(w, http.StatusCreated, t)
}

// ---------- Comment ----------

type commentReq struct {
	Text     string   `json:"text"`
	Mentions []string `json:"mentions"`
}

func (h *Handler) AddComment(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req commentReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Text == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_text", "text required", nil)
		return
	}
	// We need the task to validate mentions against the audience —
	// server gate so a user can't @-ping someone unrelated to the
	// task. Cheap because we already need the up-to-date copy to
	// broadcast at the end.
	t, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	// Comments belong to the task's audience and to any chief who can read it.
	// For anyone else reading through a visibility level is not enough; and
	// without a gate at all, posting a comment was itself a way to read a task,
	// since the handler returns the full document.
	if !CanComment(claims, t) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the people on the task, its department and chiefs who can see it can comment", nil)
		return
	}
	mentions := filterMentions(req.Mentions, t)
	c := Comment{
		ID: "c" + uuid.NewString(), Author: claims.Email, Name: claims.Name,
		Text: req.Text, At: nowUTC(),
		Mentions: mentions,
	}
	err = h.repo.Update(r.Context(), id,
		bson.M{"updated_at": c.At},
		bson.M{"comments": c})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.clearAutoEscalations(r.Context(), t, newActivity(activityComment, c.Name, c.Author, c.At))
	t, err = h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t)
	// Fan mentions + a creator ping out to the inbox. Skipped silently
	// when sink is nil (tests, dev without notifications wired).
	// Errors are logged via slog at the sink boundary — don't fail
	// the comment because inbox writes hiccupped.
	if h.mentions != nil {
		excerpt := req.Text
		if len(excerpt) > 140 {
			excerpt = excerpt[:140] + "…"
		}
		// Filter out the author from the mention recipient list — no
		// point in pinging yourself even if you @-mention your own
		// email.
		out := make([]string, 0, len(mentions))
		for _, m := range mentions {
			if strings.EqualFold(m, claims.Email) {
				continue
			}
			out = append(out, m)
		}
		if len(out) > 0 {
			_ = h.mentions.WriteMentions(r.Context(), t.ID, t.Title, claims.Email, claims.Name, excerpt, req.Text, out)
		}
		if inbox := commentInboxRecipients(t, claims.Email, mentions); len(inbox) > 0 {
			_ = h.mentions.WriteComment(r.Context(), t.ID, t.Title, claims.Email, claims.Name, excerpt, inbox)
		}
	}
	if recipients := commentResponsibleRecipients(t, claims.Email, mentions); h.tg != nil && len(recipients) > 0 {
		t, c := t, c
		fireAndForget(func(ctx context.Context) {
			h.tg.NotifyComment(ctx, t, c, recipients)
		})
	}
	httpx.JSON(w, http.StatusCreated, t)
}

// reachable reports whether a comment's text may go to this person. Someone named
// on a task of a closed project but outside its circle can't open it, which
// happens when finished work is reopened: closing a project ignores finished
// tasks. An admin in that spot reads the task but isn't pinged about it.
func reachable(t Task, email string) bool {
	return !t.ProjectRestricted || isAmongEmails(email, t.ProjectPeople)
}

func isAmongEmails(email string, list []string) bool {
	for _, e := range list {
		if strings.EqualFold(strings.TrimSpace(e), email) {
			return true
		}
	}
	return false
}

// commentResponsibleRecipients is who a comment is pushed to with its text: the
// task's responsible, without the author and without anyone @-mentioned in it,
// who hear through the stronger mention signal instead.
func commentResponsibleRecipients(t Task, author string, mentions []string) []string {
	skip := map[string]bool{strings.ToLower(strings.TrimSpace(author)): true}
	for _, m := range mentions {
		skip[strings.ToLower(strings.TrimSpace(m))] = true
	}
	var out []string
	for _, p := range t.Responsible {
		e := strings.ToLower(strings.TrimSpace(p.Email))
		if e == "" || skip[e] || !reachable(t, e) {
			continue
		}
		skip[e] = true
		out = append(out, e)
	}
	return out
}

// commentInboxRecipients is the responsible recipients plus the task's creator,
// so a comment pushed during quiet hours still waits for them in the inbox.
func commentInboxRecipients(t Task, author string, mentions []string) []string {
	out := commentResponsibleRecipients(t, author, mentions)
	creator := strings.ToLower(strings.TrimSpace(t.CreatedBy))
	if creator == "" || strings.EqualFold(creator, strings.TrimSpace(author)) || !reachable(t, creator) {
		return out
	}
	for _, m := range mentions {
		if strings.EqualFold(strings.TrimSpace(m), creator) {
			return out
		}
	}
	for _, e := range out {
		if e == creator {
			return out
		}
	}
	return append(out, creator)
}

// filterMentions trims, lower-cases, de-dupes, and validates every
// mention email against the task's audience. Audience = creator +
// owner_email + responsible[] + participants[] + watchers[]. Anyone
// outside the audience is dropped silently — keeps a malicious /
// stale frontend from blowing notifications to arbitrary users.
func filterMentions(in []string, t Task) []string {
	if len(in) == 0 {
		return nil
	}
	allowed := map[string]bool{}
	add := func(e string) {
		e = strings.ToLower(strings.TrimSpace(e))
		if e != "" {
			allowed[e] = true
		}
	}
	add(t.CreatedBy)
	add(t.OwnerEmail)
	for _, p := range t.Responsible {
		add(p.Email)
	}
	for _, p := range t.Participants {
		add(p.Email)
	}
	for _, p := range t.Watchers {
		add(p.Email)
	}

	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		em := strings.ToLower(strings.TrimSpace(raw))
		if em == "" || seen[em] || !allowed[em] || !reachable(t, em) {
			continue
		}
		seen[em] = true
		out = append(out, em)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ---------- Kudos (Phase L3) ----------

type kudosReq struct {
	Text string `json:"text"`
}

// AddKudos appends a kudos entry. Any authenticated user can give kudos —
// it's a feed of public "thank you" notes meant to surface good work,
// as the people-management methodology asks. The bot fans
// out a DM to responsible[] + creator (deduped by chat) so the recipient
// sees it without opening OpsCore.
func (h *Handler) AddKudos(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req kudosReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_text", "text required", nil)
		return
	}
	cur, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	// Kudos are public praise, from the task's audience: a hidden task answers
	// exactly like a missing one, and reading it through a visibility level
	// adds no voice, as with comments.
	if !CanDiscuss(claims, cur) {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	k := Kudos{
		ID: "k" + uuid.NewString(), Author: claims.Email, Name: claims.Name,
		Text: text, At: nowUTC(),
	}
	if err := h.repo.Update(r.Context(), id,
		bson.M{"updated_at": k.At},
		bson.M{"kudos": k}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	t2, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t2)
	if h.tg != nil {
		t, kk := t2, k
		fireAndForget(func(ctx context.Context) {
			h.tg.NotifyKudos(ctx, t, kk)
		})
	}
	httpx.JSON(w, http.StatusCreated, t2)
}

// ---------- Comment edit / delete ----------

// commentEditReq replaces a comment's text. Mentions go through the same
// audience filter as on AddComment; omitted (null) keeps the current list.
type commentEditReq struct {
	Text     string   `json:"text"`
	Mentions []string `json:"mentions"`
}

// ownComment loads the task and one of its comments for a change by the
// caller. Only the author may edit or delete a comment — they are their
// words, and no other role gets to put text in someone's mouth. A task the
// caller can't see answers 404, like GET /tasks/{id}.
func (h *Handler) ownComment(w http.ResponseWriter, r *http.Request) (Task, Comment, *httpx.Claims, bool) {
	t, err := h.repo.Get(r.Context(), httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return Task{}, Comment{}, nil, false
	}
	claims, _ := httpx.FromContext(r.Context())
	if !CanComment(claims, t) {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return Task{}, Comment{}, nil, false
	}
	cid := httpx.PathParam(r, "commentId")
	for _, c := range t.Comments {
		if c.ID != cid {
			continue
		}
		if !strings.EqualFold(c.Author, claims.Email) {
			httpx.Error(w, http.StatusForbidden, "forbidden", "only the author can change a comment", nil)
			return Task{}, Comment{}, nil, false
		}
		return t, c, claims, true
	}
	httpx.Error(w, http.StatusNotFound, "not_found", "comment not found", nil)
	return Task{}, Comment{}, nil, false
}

// EditComment is PATCH /tasks/{id}/comments/{commentId}. People mentioned
// for the first time by the edit are notified; those already mentioned are
// not pinged again.
func (h *Handler) EditComment(w http.ResponseWriter, r *http.Request) {
	var req commentEditReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_text", "text required", nil)
		return
	}
	t, c, claims, ok := h.ownComment(w, r)
	if !ok {
		return
	}
	mentions := c.Mentions
	if req.Mentions != nil {
		mentions = filterMentions(req.Mentions, t)
	}
	now := nowUTC()
	found, err := h.repo.UpdateComment(r.Context(), t.ID, c.ID,
		bson.M{"text": text, "mentions": mentions, "edited_at": now})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	if !found {
		httpx.Error(w, http.StatusNotFound, "not_found", "comment not found", nil)
		return
	}
	updated, err := h.repo.Get(r.Context(), t.ID)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, updated)
	if h.mentions != nil {
		before := map[string]bool{}
		for _, m := range c.Mentions {
			before[strings.ToLower(m)] = true
		}
		fresh := make([]string, 0, len(mentions))
		for _, m := range mentions {
			if !before[strings.ToLower(m)] && !strings.EqualFold(m, claims.Email) {
				fresh = append(fresh, m)
			}
		}
		if len(fresh) > 0 {
			excerpt := text
			if len(excerpt) > 140 {
				excerpt = excerpt[:140] + "…"
			}
			_ = h.mentions.WriteMentions(r.Context(), t.ID, t.Title, claims.Email, claims.Name, excerpt, text, fresh)
		}
	}
	httpx.JSON(w, http.StatusOK, updated)
}

// DeleteComment is DELETE /tasks/{id}/comments/{commentId}. The comment is
// removed outright and its attached files with it — nothing else points at
// a comment. Answers 200 with the task, not 204, so the MCP layer (which
// decodes the task from every write) can replay it.
func (h *Handler) DeleteComment(w http.ResponseWriter, r *http.Request) {
	t, c, _, ok := h.ownComment(w, r)
	if !ok {
		return
	}
	if err := h.repo.DeleteComment(r.Context(), t.ID, c.ID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	for _, hook := range h.commentHooks {
		if err := hook(r.Context(), c.ID); err != nil {
			slog.Warn("tasks.comment_delete_hook", "task", t.ID, "comment", c.ID, "err", err)
		}
	}
	updated, err := h.repo.Get(r.Context(), t.ID)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, updated)
	httpx.JSON(w, http.StatusOK, updated)
}
