package svcaccess

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Users finds accounts by id. Satisfied by *auth.Repo.
type Users interface {
	FindByID(ctx context.Context, id string) (auth.User, error)
}

// Setup is what the admin screen tells whoever wires a service in: where the
// issuer is and whether OpsCore can sign for services at all (a signing key
// is configured).
type Setup struct {
	Issuer string `json:"issuer"`
	Ready  bool   `json:"ready"`
}

// Handler serves the admin side of service access. Mounted behind
// RequireSystemAdmin, so every change also lands in the admin journal.
type Handler struct {
	repo  *Repo
	users Users
	setup Setup
	// locks serialise the writes of one service: a role is dropped from the
	// list only when nobody holds it, and a grant names a role on the list.
	locks sync.Map
}

// NewHandler wires the admin handler.
func NewHandler(repo *Repo, users Users, setup Setup) *Handler {
	return &Handler{repo: repo, users: users, setup: setup}
}

func (h *Handler) lock(clientID string) func() {
	m, _ := h.locks.LoadOrStore(clientID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

type actor struct{ id, name string }

func actorOf(r *http.Request) actor {
	if c, ok := httpx.FromContext(r.Context()); ok {
		name := c.Name
		if name == "" {
			name = c.Email
		}
		return actor{c.UserID, name}
	}
	return actor{}
}

// ServiceRow is a service on the list.
type ServiceRow struct {
	Service
	People int `json:"people"`
}

// List answers GET /admin/services.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.repo.Services(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	counts, err := h.repo.CountGrants(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	rows := make([]ServiceRow, 0, len(list))
	for _, s := range list {
		rows = append(rows, ServiceRow{Service: s, People: counts[s.ID]})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"services": rows, "setup": h.setup})
}

type serviceBody struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	RedirectURIs []string `json:"redirectUris"`
	Roles        []Role   `json:"roles"`
	Active       *bool    `json:"active"`
}

func writeFieldError(w http.ResponseWriter, fe *fieldError) {
	httpx.Error(w, http.StatusUnprocessableEntity, fe.code, fe.msg, map[string]any{"field": fe.field})
}

// Create answers POST /admin/services. The secret is in this answer and in no
// other: only its hash is stored.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var body serviceBody
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	if !validClientID(body.ID) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_client_id",
			"client_id is 3–40 characters: lower-case latin, digits and -, starting with a letter", map[string]any{"field": "id"})
		return
	}
	name, uris, roles, fe := normalize(body.Name, body.RedirectURIs, body.Roles)
	if fe != nil {
		writeFieldError(w, fe)
		return
	}
	secret, hash, err := newSecret()
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "server_error", "secret generation failed", nil)
		return
	}
	now := time.Now().UTC()
	s := Service{
		ID: body.ID, Name: name, SecretHash: hash, RedirectURIs: uris, Roles: roles,
		Active: body.Active == nil || *body.Active, CreatedAt: now, CreatedBy: actorOf(r).id, SecretRotatedAt: now,
	}
	if err := h.repo.CreateService(r.Context(), s); err != nil {
		if errors.Is(err, ErrExists) {
			httpx.Error(w, http.StatusConflict, "client_id_taken", "a service with this client_id exists", map[string]any{"field": "id"})
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"service": s, "secret": secret})
}

// PersonGrant is a grant with the person it names.
type PersonGrant struct {
	Grant
	Name   string `json:"name"`
	Email  string `json:"email"`
	Active bool   `json:"active"`
}

func (h *Handler) people(ctx context.Context, grants []Grant) []PersonGrant {
	out := make([]PersonGrant, 0, len(grants))
	for _, g := range grants {
		pg := PersonGrant{Grant: g}
		if u, err := h.users.FindByID(ctx, g.UserID); err == nil {
			pg.Name, pg.Email, pg.Active = u.Name, u.Email, u.CanLogin()
		}
		out = append(out, pg)
	}
	return out
}

// Get answers GET /admin/services/{id}: the service and who holds it.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	s, err := h.repo.Service(r.Context(), httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrNotFound, "service") {
		return
	}
	grants, err := h.repo.Grants(r.Context(), s.ID, "")
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"service": s, "grants": h.people(r.Context(), grants), "setup": h.setup})
}

// Patch answers PATCH /admin/services/{id}: name, redirect URIs, roles,
// active. A role someone holds can't be dropped — change their role first.
func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var body serviceBody
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	defer h.lock(id)()
	s, err := h.repo.Service(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "service") {
		return
	}
	if body.Name != "" {
		s.Name = body.Name
	}
	if body.RedirectURIs != nil {
		s.RedirectURIs = body.RedirectURIs
	}
	prevRoles := s.Roles
	if body.Roles != nil {
		s.Roles = body.Roles
	}
	if body.Active != nil {
		s.Active = *body.Active
	}
	name, uris, roles, fe := normalize(s.Name, s.RedirectURIs, s.Roles)
	if fe != nil {
		writeFieldError(w, fe)
		return
	}
	s.Name, s.RedirectURIs, s.Roles = name, uris, roles
	for _, old := range prevRoles {
		if s.HasRole(old.Code) {
			continue
		}
		inUse, err := h.repo.RoleInUse(r.Context(), id, old.Code)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		}
		if inUse {
			httpx.Error(w, http.StatusConflict, "role_in_use", "people hold this role; change or revoke their access first",
				map[string]any{"field": "roles", "role": old.Code})
			return
		}
	}
	if err := h.repo.UpdateService(r.Context(), id, bson.M{
		"name": s.Name, "redirect_uris": s.RedirectURIs, "roles": s.Roles, "active": s.Active,
	}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"service": s})
}

// RotateSecret answers POST /admin/services/{id}/secret: a new secret, shown
// once; the old one stops working at once.
func (h *Handler) RotateSecret(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	secret, hash, err := newSecret()
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "server_error", "secret generation failed", nil)
		return
	}
	now := time.Now().UTC()
	err = h.repo.UpdateService(r.Context(), id, bson.M{"secret_hash": hash, "secret_rotated_at": now})
	if httpx.LookupError(w, err, ErrNotFound, "service") {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"secret": secret, "secretRotatedAt": now})
}

// PutGrant answers PUT /admin/services/{id}/grants/{userId} with {"role"}:
// gives the person access with that role, or changes their role.
func (h *Handler) PutGrant(w http.ResponseWriter, r *http.Request) {
	id, userID := httpx.PathParam(r, "id"), httpx.PathParam(r, "userId")
	var body struct {
		Role string `json:"role"`
	}
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	defer h.lock(id)()
	s, err := h.repo.Service(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "service") {
		return
	}
	if !s.HasRole(body.Role) {
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_role", "the service has no such role", map[string]any{"field": "role"})
		return
	}
	u, err := h.users.FindByID(r.Context(), userID)
	if httpx.LookupError(w, err, auth.ErrNotFound, "user") {
		return
	}
	prev, had, err := h.repo.Grant(r.Context(), userID, id)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	who := actorOf(r)
	now := time.Now().UTC()
	g := Grant{UserID: userID, ClientID: id, Role: body.Role, GrantedBy: who.id, GrantedByName: who.name, GrantedAt: now, UpdatedAt: now}
	if had {
		if prev.Role == body.Role {
			httpx.JSON(w, http.StatusOK, h.people(r.Context(), []Grant{prev})[0])
			return
		}
		g.GrantedAt = prev.GrantedAt
	}
	if err := h.repo.PutGrant(r.Context(), g); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	ev := Event{Kind: EventGrant, ClientID: id, UserID: userID, UserName: u.Name, ActorID: who.id, ActorName: who.name, Role: body.Role}
	if had {
		ev.Kind, ev.PrevRole = EventRoleChange, prev.Role
	}
	if err := h.repo.Record(r.Context(), ev); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "journal write failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, PersonGrant{Grant: g, Name: u.Name, Email: u.Email, Active: u.CanLogin()})
}

// DeleteGrant answers DELETE /admin/services/{id}/grants/{userId}. The
// person's sessions in the service end at their next token refresh.
func (h *Handler) DeleteGrant(w http.ResponseWriter, r *http.Request) {
	id, userID := httpx.PathParam(r, "id"), httpx.PathParam(r, "userId")
	defer h.lock(id)()
	prev, had, err := h.repo.Grant(r.Context(), userID, id)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	if !had {
		httpx.Error(w, http.StatusNotFound, "not_found", "no such grant", nil)
		return
	}
	if _, err := h.repo.DeleteGrant(r.Context(), userID, id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	who := actorOf(r)
	name := ""
	if u, err := h.users.FindByID(r.Context(), userID); err == nil {
		name = u.Name
	}
	if err := h.repo.Record(r.Context(), Event{Kind: EventRevoke, ClientID: id, UserID: userID, UserName: name,
		ActorID: who.id, ActorName: who.name, PrevRole: prev.Role}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "journal write failed", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UserGrants answers GET /admin/service-grants?user=: one person's access to
// services, for their card.
func (h *Handler) UserGrants(w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("user")
	if userID == "" {
		httpx.Error(w, http.StatusBadRequest, "invalid_request", "user is required", nil)
		return
	}
	grants, err := h.repo.Grants(r.Context(), "", userID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	type row struct {
		Grant
		ServiceName string `json:"serviceName"`
		Roles       []Role `json:"roles"`
	}
	out := make([]row, 0, len(grants))
	for _, g := range grants {
		rw := row{Grant: g}
		if s, err := h.repo.Service(r.Context(), g.ClientID); err == nil {
			rw.ServiceName, rw.Roles = s.Name, s.Roles
		}
		out = append(out, rw)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": out})
}

// Log answers GET /admin/service-log?client=&user=&limit=: the journal of
// grants and sign-ins, newest first.
func (h *Handler) Log(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.ParseInt(q.Get("limit"), 10, 64)
	events, err := h.repo.Events(r.Context(), q.Get("client"), q.Get("user"), limit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"events": events})
}
