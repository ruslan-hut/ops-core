package bp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// validArtifactURL guards the 7th BP-checklist field. Per the
// process methodology, the artifact must be a real link to
// an external doc, table, or video — not free-text "see Notion". Empty is
// fine (the field stays unticked); when set, it must parse as an absolute
// http(s) URL.
func validArtifactURL(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return true
	}
	u, err := url.Parse(v)
	if err != nil || !u.IsAbs() {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

type Broadcaster interface {
	Broadcast(typ string, payload any)
}

type Handler struct {
	repo       *Repo
	reviews    *ReviewRepo
	candidates *CandidateRepo // optional — nil disables dismiss/get
	bus        Broadcaster
	// taskVisible says whether the caller may open a task; a candidate's
	// sample tasks are shown only where it does. Nil shows none.
	taskVisible func(ctx context.Context, c *httpx.Claims, taskID string) bool
}

func NewHandler(repo *Repo, reviews *ReviewRepo, candidates *CandidateRepo, bus Broadcaster) *Handler {
	return &Handler{repo: repo, reviews: reviews, candidates: candidates, bus: bus}
}

// WithTaskVisibility wires the task check GetCandidate filters samples by.
func (h *Handler) WithTaskVisibility(f func(ctx context.Context, c *httpx.Claims, taskID string) bool) *Handler {
	h.taskVisible = f
	return h
}

func (h *Handler) broadcast(typ string, payload any) {
	if h.bus != nil {
		h.bus.Broadcast(typ, payload)
	}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	bs, err := h.repo.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, bs)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	b, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "BP") {
		return
	}
	httpx.JSON(w, http.StatusOK, b)
}

type upsertReq struct {
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Trigger       string   `json:"trigger"`
	Steps         string   `json:"steps"`
	OwnerUnitIDs  []string `json:"ownerUnitIds"`
	ControlMethod string   `json:"controlMethod"`
	Consequences  string   `json:"consequences"`
	ArtifactURL   string   `json:"artifactUrl"`
	MacroProcess  string   `json:"macroProcess"`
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
	if !validArtifactURL(req.ArtifactURL) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_artifact_url",
			"artifactUrl must be an absolute http(s) URL", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	now := time.Now().UTC()
	b := BusinessProcess{
		ID:            "BP" + uuid.NewString(),
		Title:         req.Title,
		Description:   req.Description,
		Trigger:       req.Trigger,
		Steps:         req.Steps,
		OwnerUnitIDs:  cleanUnitIDs(req.OwnerUnitIDs),
		ControlMethod: req.ControlMethod,
		Consequences:  req.Consequences,
		ArtifactURL:   req.ArtifactURL,
		MacroProcess:  req.MacroProcess,
		Status:        StatusDraft,
		CreatedBy:     claims.Email,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	b.Score = ComputeScore(b)
	if err := h.repo.Insert(r.Context(), b); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcast(realtime.EventBpCreated, b)
	httpx.JSON(w, http.StatusCreated, b)
}

// cleanUnitIDs trims, drops blanks and dedupes while preserving order — the
// first entry is the primary owner. Existence isn't validated: a unit may be
// named before 1C has pushed it, and rejecting would make the ordering of two
// independent systems matter.
func cleanUnitIDs(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req upsertReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	cur, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "BP not found", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanReviewBP(claims, auth.BPZone{CreatedBy: cur.CreatedBy, OwnerUnitIDs: cur.OwnerUnitIDs}) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the creator, a system admin, or a manager in zone can edit this BP", nil)
		return
	}
	if !validArtifactURL(req.ArtifactURL) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_artifact_url",
			"artifactUrl must be an absolute http(s) URL", nil)
		return
	}

	// Merge: every field is patched to whatever the request carries. Empty
	// strings are meaningful (intentional clearing), so we don't treat them
	// as "leave alone".
	cur.Title = req.Title
	cur.Description = req.Description
	cur.Trigger = req.Trigger
	cur.Steps = req.Steps
	cur.OwnerUnitIDs = cleanUnitIDs(req.OwnerUnitIDs)
	cur.ControlMethod = req.ControlMethod
	cur.Consequences = req.Consequences
	cur.ArtifactURL = req.ArtifactURL
	cur.MacroProcess = req.MacroProcess
	cur.Score = ComputeScore(cur)
	cur.UpdatedAt = time.Now().UTC()

	set := bson.M{
		"title":          cur.Title,
		"description":    cur.Description,
		"trigger":        cur.Trigger,
		"steps":          cur.Steps,
		"owner_unit_ids": cur.OwnerUnitIDs,
		"control_method": cur.ControlMethod,
		"consequences":   cur.Consequences,
		"artifact_url":   cur.ArtifactURL,
		"macro_process":  cur.MacroProcess,
		"score":          cur.Score,
		"updated_at":     cur.UpdatedAt,
	}
	if err := h.repo.Update(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.broadcast(realtime.EventBpUpdated, cur)
	httpx.JSON(w, http.StatusOK, cur)
}

type moveReq struct {
	Status string `json:"status"`
}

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
	cur, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "BP not found", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanReviewBP(claims, auth.BPZone{CreatedBy: cur.CreatedBy, OwnerUnitIDs: cur.OwnerUnitIDs}) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the creator, a system admin, or a manager in zone can move this BP", nil)
		return
	}
	if !CanMove(cur.Status, req.Status) {
		httpx.Error(w, http.StatusUnprocessableEntity, "illegal_transition",
			"cannot move from "+cur.Status+" to "+req.Status, nil)
		return
	}
	// Cannot reach Done without 7/7.
	if req.Status == StatusDone && ComputeScore(cur) < 7 {
		httpx.Error(w, http.StatusUnprocessableEntity, "incomplete",
			"BP requires all 7 fields filled before moving to done", nil)
		return
	}
	// Defence-in-depth: block done if the artefact field carries free-text
	// instead of a real URL. Patch already validates new writes, but a
	// pre-validation BP could still be sitting in draft with bad data.
	if req.Status == StatusDone && !validArtifactURL(cur.ArtifactURL) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_artifact_url",
			"artifactUrl must be an absolute http(s) URL before moving to done", nil)
		return
	}
	now := time.Now().UTC()
	set := bson.M{"status": req.Status, "updated_at": now}
	switch req.Status {
	case StatusDone:
		// Entering "done" schedules the 30-day liveness check.
		next := now.Add(ReviewInterval)
		set["next_review_at"] = next
		// Fresh schedule clears any stale reminder dedupe.
		set["notified_review_at"] = nil
		cur.NextReviewAt = &next
		cur.NotifiedReviewAt = nil
	default:
		if cur.Status == StatusDone {
			// Leaving "done" — drop the schedule so cron + dashboard stop
			// flagging it. last_review_at is preserved as history.
			set["next_review_at"] = nil
			set["notified_review_at"] = nil
			cur.NextReviewAt = nil
			cur.NotifiedReviewAt = nil
		}
	}
	if err := h.repo.Update(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	cur.Status = req.Status
	cur.UpdatedAt = now
	h.broadcast(realtime.EventBpUpdated, cur)
	httpx.JSON(w, http.StatusOK, cur)
}

type reviewReq struct {
	IsAlive bool   `json:"isAlive"`
	Notes   string `json:"notes"`
}

// Review records a 30-day liveness check on a done BP.
//
// IsAlive=true   → keeps the BP in done; reschedules next_review_at +30d.
// IsAlive=false  → moves the BP back to in_progress; broadcasts bp.reverted
//
//	so the UI can flag that ops needs to act on it.
//
// Either way the audit row is written to bp_reviews.
//
// Permission: admin / manager OR the BP creator.
func (h *Handler) Review(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req reviewReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	cur, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "BP not found", nil)
		return
	}
	if cur.Status != StatusDone {
		httpx.Error(w, http.StatusUnprocessableEntity, "not_done",
			"only BPs marked done can be reviewed", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	if !auth.CanReviewBP(claims, auth.BPZone{CreatedBy: cur.CreatedBy, OwnerUnitIDs: cur.OwnerUnitIDs}) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the creator, a system admin, or a manager whose process roles cover this BP may review", nil)
		return
	}

	now := time.Now().UTC()
	rv := Review{
		ID:         "RV" + uuid.NewString(),
		BpID:       id,
		IsAlive:    req.IsAlive,
		Notes:      req.Notes,
		ReviewedBy: claims.Email,
		ReviewedAt: now,
	}
	if h.reviews != nil {
		if err := h.reviews.Insert(r.Context(), rv); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "review insert failed", nil)
			return
		}
	}

	set := bson.M{
		"updated_at":         now,
		"last_review_at":     now,
		"notified_review_at": nil,
	}
	cur.UpdatedAt = now
	cur.LastReviewAt = &now
	cur.NotifiedReviewAt = nil

	if req.IsAlive {
		next := now.Add(ReviewInterval)
		set["next_review_at"] = next
		cur.NextReviewAt = &next
	} else {
		// Revert to in_progress so the team picks it back up. next_review_at
		// is irrelevant outside done.
		set["status"] = StatusInProgress
		set["next_review_at"] = nil
		cur.Status = StatusInProgress
		cur.NextReviewAt = nil
	}
	if err := h.repo.Update(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}

	if !req.IsAlive {
		h.broadcast(realtime.EventBpReverted, cur)
	}
	h.broadcast(realtime.EventBpUpdated, cur)
	httpx.JSON(w, http.StatusOK, cur)
}

// Delete removes a business process. Mirrors task-delete authority: only the
// system admin or the BP's original creator. Manager-in-zone gets the full
// edit/review surface but destructive ops keep the legacy authority bar.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	cur, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "bp not found", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanDeleteOwnedArtifact(claims, cur.CreatedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the creator or a system admin can delete a business process", nil)
		return
	}
	if err := h.repo.Delete(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.broadcast(realtime.EventBpDeleted, map[string]string{"id": id})
	w.WriteHeader(http.StatusNoContent)
}

// ── BP candidates (Phase L4) ──────────────────────────────────────────────

// GetCandidate returns a single un-dismissed candidate by ID. Used by the
// "Pre-fill BP from candidate" flow on the frontend.
func (h *Handler) GetCandidate(w http.ResponseWriter, r *http.Request) {
	if h.candidates == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "candidate not found", nil)
		return
	}
	id := httpx.PathParam(r, "id")
	c, err := h.candidates.Get(r.Context(), id)
	if errors.Is(err, ErrCandidateNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "candidate not found", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "get failed", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	httpx.JSON(w, http.StatusOK, c.VisibleTo(func(id string) bool {
		return h.taskVisible != nil && h.taskVisible(r.Context(), claims, id)
	}))
}

// DismissCandidate flips a candidate to dismissed. Admin/manager gate is
// applied in the route registration via httpx.RequireSystemAdminOrManager —
// we don't repeat the check here.
func (h *Handler) DismissCandidate(w http.ResponseWriter, r *http.Request) {
	if h.candidates == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "candidate not found", nil)
		return
	}
	id := httpx.PathParam(r, "id")
	claims, _ := httpx.FromContext(r.Context())
	err := h.candidates.Dismiss(r.Context(), id, claims.Email, time.Now().UTC())
	if errors.Is(err, ErrCandidateNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "candidate not found or already dismissed", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "dismiss failed", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
