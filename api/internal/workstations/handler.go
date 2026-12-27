package workstations

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// maxReportBytes bounds one report; a real one is about 500 bytes.
const maxReportBytes = 16 << 10

// Handler serves the script's ingest and the security section's page.
type Handler struct {
	repo *Repo
	svc  *Service
	now  func() time.Time
}

// NewHandler wires the handler.
func NewHandler(repo *Repo, svc *Service) *Handler {
	return &Handler{repo: repo, svc: svc, now: func() time.Time { return time.Now().UTC() }}
}

// PostRun answers POST /integrations/workstations/cleanup-runs: one run
// report. 201 when stored, 200 when the PC already reported that run id —
// the script resends from its outbox until it sees a 2xx, and drops the
// report on 400/409/413/422, so only a body no retry can fix gets those.
func (h *Handler) PostRun(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxReportBytes)
	var rep Report
	if err := json.NewDecoder(r.Body).Decode(&rep); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large", "report is larger than 16 KiB", nil)
			return
		}
		httpx.Error(w, http.StatusBadRequest, "invalid_json", "invalid body", nil)
		return
	}
	run, err := rep.Run()
	if err != nil {
		var inv *Invalid
		errors.As(err, &inv)
		httpx.Error(w, http.StatusUnprocessableEntity, "validation", err.Error(), map[string]any{"field": inv.Field})
		return
	}
	run.ReceivedAt = h.now()
	run.SourceIP = httpx.ClientIP(r)
	created, err := h.repo.AddRun(r.Context(), run)
	if err != nil {
		slog.Error("workstations.add_run", "computer", run.Computer, "run", run.RunID, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "store failed", nil)
		return
	}
	if !created {
		httpx.JSON(w, http.StatusOK, map[string]any{"status": "duplicate", "runId": run.RunID})
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"status": "created", "runId": run.RunID})
}

// List answers GET /security/workstations: every PC with its status, and
// the daily check's last pass.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	sts, err := h.svc.Statuses(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	st, err := h.repo.State(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	check := map[string]any{"silentWorkdays": h.svc.SilentWorkdays()}
	if !st.RanAt.IsZero() {
		check["lastRunAt"] = st.RanAt
		check["findings"] = st.Findings
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"workstations": sts, "check": check, "canEdit": canEdit(r)})
}

// Get answers GET /security/workstations/{computer}: the PC's status and
// its runs, newest first (?limit, default 200, at most 1000).
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	computer := NormalizeComputer(chi.URLParam(r, "computer"))
	st, err := h.svc.Status(r.Context(), computer)
	if errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "no such workstation", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	limit := int64(200)
	if v, err := strconv.ParseInt(r.URL.Query().Get("limit"), 10, 64); err == nil && v > 0 {
		limit = min(v, 1000)
	}
	runs, err := h.repo.History(r.Context(), computer, limit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"workstation": st, "runs": runs, "canEdit": canEdit(r)})
}

// Patch answers PATCH /security/workstations/{computer}: active, the mode
// it should run in, the note. Admins only — a PC taken out of the check is
// a PC nobody watches, and the section's other readers are its auditors.
func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	if !canEdit(r) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only an admin changes a workstation", nil)
		return
	}
	var p Patch
	if !httpx.ReadJSON(w, r, &p) {
		return
	}
	if err := p.Validate(); err != nil {
		var inv *Invalid
		errors.As(err, &inv)
		httpx.Error(w, http.StatusUnprocessableEntity, "validation", err.Error(), map[string]any{"field": inv.Field})
		return
	}
	computer := NormalizeComputer(chi.URLParam(r, "computer"))
	if _, err := h.repo.Update(r.Context(), computer, p, c.Email); err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.Error(w, http.StatusNotFound, "not_found", "no such workstation", nil)
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	st, err := h.svc.Status(r.Context(), computer)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "reload failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"workstation": st})
}

func canEdit(r *http.Request) bool {
	c, ok := httpx.FromContext(r.Context())
	return ok && auth.IsSystemAdmin(c)
}
