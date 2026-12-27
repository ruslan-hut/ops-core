package tasks

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// ---------- Unpack (4+4 rule) ----------

type unpackReq struct {
	// Why / SuccessCriteria were dropped from required-on-create when
	// the quick-add flow shipped (Nielsen / Capterra adoption data —
	// every extra required field is a barrier). They land here instead:
	// unpack is the moment the task gets fully "packed" for execution,
	// so the discipline still bites, just at the right moment.
	// Optional in the payload — if the task already carries them from
	// an earlier Patch, the caller doesn't have to re-send.
	Why             string            `json:"why"`
	SuccessCriteria string            `json:"successCriteria"`
	HowTo           string            `json:"howTo"`
	Resources       string            `json:"resources"`
	ReportTo        string            `json:"reportTo"`
	Checkpoints     []checkpointDraft `json:"checkpoints"`
}

// checkpointDraft is the wire shape — caller doesn't supply IDs, the server
// stamps them. Existing checkpoints (already saved) round-trip via their
// optional `id` field so they keep stable identities through edits.
type checkpointDraft struct {
	ID     string     `json:"id"`
	Date   *time.Time `json:"date"`
	What   string     `json:"what"`
	DoneAt *time.Time `json:"doneAt"`
}

// longTaskThreshold matches TZ §3.1.3: tasks that span more than a week MUST
// land at least one checkpoint at unpack time so the team has a mid-task
// signal before the deadline burns.
const longTaskThreshold = 7 * 24 * time.Hour

func (h *Handler) Unpack(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req unpackReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	// Fetch before gating: CanUnpackTask is scoped to the task's own unit,
	// so there is nothing to decide until we know which unit that is.
	cur, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanUnpackTask(claims, taskZone(cur)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only an admin, the responsible or the chief over this unit can unpack this task", nil)
		return
	}
	if req.HowTo == "" || req.Resources == "" || req.ReportTo == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_fields",
			"howTo, resources, reportTo required", nil)
		return
	}

	// Why / SuccessCriteria — accept from the payload OR fall back to
	// whatever the task already carries (e.g. set via an earlier Patch
	// from the kanban). After this merge they must both be non-empty:
	// a task can't be fully "unpacked" without a stated purpose and a
	// definition of done.
	why := strings.TrimSpace(req.Why)
	if why == "" {
		why = cur.Why
	}
	success := strings.TrimSpace(req.SuccessCriteria)
	if success == "" {
		success = cur.SuccessCriteria
	}
	if why == "" || success == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_purpose",
			"why and successCriteria required to unpack", nil)
		return
	}

	checkpoints, err := buildCheckpoints(req.Checkpoints, cur.Checkpoints)
	if err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_checkpoint", err.Error(), nil)
		return
	}

	// TZ §3.1.3: long task (>7d) with a real owner must have ≥1 checkpoint.
	if cur.Deadline != nil && len(cur.Responsible) > 0 &&
		cur.Deadline.Sub(cur.CreatedAt) > longTaskThreshold &&
		len(checkpoints) == 0 {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_checkpoints",
			"tasks longer than 7 days require at least one checkpoint", nil)
		return
	}

	set := bson.M{
		"why":              why,
		"success_criteria": success,
		"how_to":           req.HowTo,
		"resources":        req.Resources,
		"report_to":        req.ReportTo,
		"is_unpacked":      true,
		"checkpoints":      checkpoints,
		"updated_at":       nowUTC(),
	}
	if err := h.repo.Update(r.Context(), id, set, nil); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	t, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	t, _ = h.reopenAcceptance(r.Context(), cur, t, claims)
	h.broadcastTask(realtime.EventTaskUpdated, t)
	httpx.JSON(w, http.StatusOK, t)
}

// buildCheckpoints validates the wire payload and stamps IDs on new entries
// while preserving existing IDs (and their `doneAt` history) on round-trips.
func buildCheckpoints(drafts []checkpointDraft, existing []Checkpoint) ([]Checkpoint, error) {
	prev := map[string]Checkpoint{}
	for _, c := range existing {
		prev[c.ID] = c
	}
	out := make([]Checkpoint, 0, len(drafts))
	for _, d := range drafts {
		if d.Date == nil {
			return nil, errors.New("checkpoint date required")
		}
		what := strings.TrimSpace(d.What)
		if what == "" {
			return nil, errors.New("checkpoint what required")
		}
		c := Checkpoint{Date: d.Date.UTC(), What: what, DoneAt: d.DoneAt}
		if d.ID != "" {
			if existed, ok := prev[d.ID]; ok {
				c.ID = existed.ID
				if c.DoneAt == nil {
					c.DoneAt = existed.DoneAt
				}
				if c.DoneAt != nil && existed.DoneAt != nil {
					c.DoneBy, c.DoneByName = existed.DoneBy, existed.DoneByName
				}
			} else {
				c.ID = d.ID
			}
		} else {
			c.ID = "cp" + uuid.NewString()
		}
		out = append(out, c)
	}
	return out, nil
}
