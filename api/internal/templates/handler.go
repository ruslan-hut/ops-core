package templates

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

type Broadcaster interface {
	Broadcast(typ string, payload any)
}

type Handler struct {
	repo *Repo
	bus  Broadcaster
}

func NewHandler(repo *Repo, bus Broadcaster) *Handler {
	return &Handler{repo: repo, bus: bus}
}

func (h *Handler) broadcast(typ string, payload any) {
	if h.bus != nil {
		h.bus.Broadcast(typ, payload)
	}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	ts, err := h.repo.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, ts)
}

type createReq struct {
	Name         string   `json:"name"`
	ProcessName  string   `json:"processName"`
	ProcessMacro string   `json:"processMacro"`
	OwnerRole    string   `json:"ownerRole"`
	Priority     string   `json:"priority"`
	Description  string   `json:"description"`
	Steps        []string `json:"steps"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req createReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Name == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_name", "name required", nil)
		return
	}
	if req.Priority == "" {
		req.Priority = "medium"
	}
	claims, _ := httpx.FromContext(r.Context())
	t := Template{
		ID:           "tpl" + uuid.NewString(),
		Name:         req.Name,
		ProcessName:  req.ProcessName,
		ProcessMacro: req.ProcessMacro,
		OwnerRole:    req.OwnerRole,
		Priority:     req.Priority,
		Description:  req.Description,
		Steps:        append([]string{}, req.Steps...),
		CreatedBy:    claims.Email,
		CreatedAt:    time.Now().UTC(),
	}
	if err := h.repo.Insert(r.Context(), t); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcast(realtime.EventTemplateCreated, t)
	httpx.JSON(w, http.StatusCreated, t)
}

type patchReq struct {
	Name         *string   `json:"name"`
	ProcessName  *string   `json:"processName"`
	ProcessMacro *string   `json:"processMacro"`
	OwnerRole    *string   `json:"ownerRole"`
	Priority     *string   `json:"priority"`
	Description  *string   `json:"description"`
	Steps        *[]string `json:"steps"`
}

// Patch updates a template. Authorisation matches Delete — the
// creator or a system admin. Pointer-semantics on every field so a
// missing key means "leave alone", not "clear".
func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req patchReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	claims, _ := httpx.FromContext(r.Context())

	cur, err := h.repo.Get(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "template not found", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	if !auth.CanDeleteOwnedArtifact(claims, cur.CreatedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the creator or a system admin can edit a template", nil)
		return
	}

	set := bson.M{}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_name", "name cannot be blank", nil)
			return
		}
		set["name"] = name
	}
	if req.ProcessName != nil {
		set["process_name"] = strings.TrimSpace(*req.ProcessName)
	}
	if req.ProcessMacro != nil {
		set["process_macro"] = strings.TrimSpace(*req.ProcessMacro)
	}
	if req.OwnerRole != nil {
		set["owner_role"] = strings.TrimSpace(*req.OwnerRole)
	}
	if req.Priority != nil {
		p := strings.TrimSpace(*req.Priority)
		if p == "" {
			p = "medium"
		}
		set["priority"] = p
	}
	if req.Description != nil {
		set["description"] = *req.Description
	}
	if req.Steps != nil {
		set["steps"] = append([]string{}, (*req.Steps)...)
	}
	if len(set) == 0 {
		httpx.JSON(w, http.StatusOK, cur)
		return
	}

	updated, err := h.repo.Update(r.Context(), id, set)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.broadcast(realtime.EventTemplateUpdated, updated)
	httpx.JSON(w, http.StatusOK, updated)
}

// Delete is permitted to the creator or any admin.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	claims, _ := httpx.FromContext(r.Context())

	cur, err := h.repo.Get(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "template not found", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	if !auth.CanDeleteOwnedArtifact(claims, cur.CreatedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the creator or a system admin can delete a template", nil)
		return
	}
	if err := h.repo.Delete(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.broadcast(realtime.EventTemplateDeleted, map[string]string{"id": id})
	w.WriteHeader(http.StatusNoContent)
}
