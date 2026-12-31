package playbooks

import (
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

// ── Playbook CRUD ─────────────────────────────────────────────────────────────

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	archived := r.URL.Query().Get("archived") == "true"
	list, err := h.repo.List(r.Context(), archived)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, list)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	p, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "playbook") {
		return
	}
	httpx.JSON(w, http.StatusOK, p)
}

type createReq struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Steps       []PlaybookStep `json:"steps"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireManager(w, r)
	if !ok {
		return
	}
	var req createReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_name", "name required", nil)
		return
	}
	now := time.Now().UTC()

	steps, vErr := validateSteps(req.Steps)
	if vErr != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, vErr.code, vErr.msg, nil)
		return
	}
	p := Playbook{
		ID:          "pb" + uuid.NewString(),
		Name:        req.Name,
		Description: req.Description,
		Steps:       steps,
		Archived:    false,
		CreatedBy:   claims.Email,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := h.repo.Insert(r.Context(), p); err != nil {
		slog.Error("playbooks.create", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcast(realtime.EventPlaybookCreated, p)
	httpx.JSON(w, http.StatusCreated, p)
}

type patchReq struct {
	Name        *string        `json:"name"`
	Description *string        `json:"description"`
	Steps       []PlaybookStep `json:"steps"`
}

func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireManager(w, r)
	if !ok {
		return
	}
	id := httpx.PathParam(r, "id")

	p, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "playbook") {
		return
	}

	if !auth.CanDeleteOwnedArtifact(claims, p.CreatedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only creator or admin can edit", nil)
		return
	}

	var req patchReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}

	now := time.Now().UTC()
	set := bson.M{"updated_at": now}
	if req.Name != nil {
		if strings.TrimSpace(*req.Name) == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_name", "name required", nil)
			return
		}
		p.Name = *req.Name
		set["name"] = *req.Name
	}
	if req.Description != nil {
		p.Description = *req.Description
		set["description"] = *req.Description
	}
	if req.Steps != nil {
		steps, vErr := validateSteps(req.Steps)
		if vErr != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, vErr.code, vErr.msg, nil)
			return
		}
		p.Steps = steps
		set["steps"] = steps
	}
	if err := h.repo.Update(r.Context(), id, set); err != nil {
		slog.Error("playbooks.patch", "id", id, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	p.UpdatedAt = now
	h.broadcast(realtime.EventPlaybookUpdated, p)
	httpx.JSON(w, http.StatusOK, p)
}

func (h *Handler) Archive(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireManager(w, r)
	if !ok {
		return
	}
	id := httpx.PathParam(r, "id")

	p, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "playbook") {
		return
	}
	if !auth.CanDeleteOwnedArtifact(claims, p.CreatedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only creator or admin can archive", nil)
		return
	}
	if err := h.repo.Update(r.Context(), id, bson.M{
		"archived":   true,
		"updated_at": time.Now().UTC(),
	}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "archive failed", nil)
		return
	}
	h.broadcast(realtime.EventPlaybookArchived, map[string]string{"id": id})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireManager(w, r)
	if !ok {
		return
	}
	id := httpx.PathParam(r, "id")

	p, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "playbook") {
		return
	}
	if !auth.CanDeleteOwnedArtifact(claims, p.CreatedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only creator or admin can delete", nil)
		return
	}
	if err := h.repo.Delete(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.broadcast(realtime.EventPlaybookDeleted, map[string]string{"id": id})
	w.WriteHeader(http.StatusNoContent)
}
