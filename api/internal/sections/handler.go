package sections

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// journalLimit is how much of a section's journal the admin's screen shows.
const journalLimit = 50

// UnitNameFunc names an org unit; ok is false for a unit the tree does not hold.
type UnitNameFunc func(unitID string) (name string, ok bool)

// UserLookup finds a person by id.
type UserLookup interface {
	FindByID(ctx context.Context, id string) (auth.User, error)
}

// Handler serves the caller's sections (for the menu) and the admin's screen.
type Handler struct {
	svc   *Service
	units UnitNameFunc
	users UserLookup
}

// NewHandler wires the handler.
func NewHandler(svc *Service, units UnitNameFunc, users UserLookup) *Handler {
	return &Handler{svc: svc, units: units, users: users}
}

// Require lets through only callers who may open the section; others get 403.
func (h *Handler) Require(key string) func(http.Handler) http.Handler {
	return Require(h.svc, key)
}

// Require is the middleware form of Service.Allowed.
func Require(svc *Service, key string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, _ := httpx.FromContext(r.Context())
			if !svc.Allowed(c, key) {
				httpx.Error(w, http.StatusForbidden, "section_forbidden", "this section is not open to you", map[string]string{"section": key})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Mine handles GET /me/sections: the sections the caller may open.
func (h *Handler) Mine(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	httpx.JSON(w, http.StatusOK, map[string]any{"sections": h.svc.Mine(c)})
}

// UnitRef and UserRef name the ids of a rule for the admin's screen.
type UnitRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Missing marks a unit the org tree no longer holds: it grants nothing.
	Missing bool `json:"missing,omitempty"`
}

type UserRef struct {
	ID      string `json:"id"`
	Email   string `json:"email,omitempty"`
	Name    string `json:"name,omitempty"`
	Missing bool   `json:"missing,omitempty"`
}

// View is one section on the admin's screen.
type View struct {
	Section
	Units     []UnitRef `json:"units"`
	Users     []UserRef `json:"users"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
	UpdatedBy string    `json:"updatedBy,omitempty"`
}

func (h *Handler) view(ctx context.Context, sec Section) View {
	r := h.svc.Rule(sec.Key)
	v := View{Section: sec, Units: []UnitRef{}, Users: []UserRef{}, UpdatedAt: r.UpdatedAt, UpdatedBy: r.UpdatedBy}
	for _, id := range r.UnitIDs {
		ref := UnitRef{ID: id}
		if h.units != nil {
			name, ok := h.units(id)
			ref.Name, ref.Missing = name, !ok
		}
		v.Units = append(v.Units, ref)
	}
	for _, id := range r.UserIDs {
		ref := UserRef{ID: id, Missing: true}
		if h.users != nil {
			if u, err := h.users.FindByID(ctx, id); err == nil {
				ref = UserRef{ID: id, Email: u.Email, Name: u.Name}
			}
		}
		v.Users = append(v.Users, ref)
	}
	return v
}

// List handles GET /admin/sections: every section with its rule.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	out := make([]View, 0, len(Registry))
	for _, sec := range Registry {
		out = append(out, h.view(r.Context(), sec))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"sections": out})
}

// Put handles PUT /admin/sections/{key} {unitIds, userIds}: replaces the rule.
// Every unit must be in the org tree and every person must exist; a rule that
// names nothing closes the section to everyone.
func (h *Handler) Put(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	key := httpx.PathParam(r, "key")
	sec, ok := Lookup(key)
	if !ok {
		httpx.Error(w, http.StatusNotFound, "not_found", "section not found", nil)
		return
	}
	if sec.ManagedByModule {
		httpx.Error(w, http.StatusConflict, "managed_by_module", "access to this section is set in its own module", nil)
		return
	}
	var req struct {
		UnitIDs []string `json:"unitIds"`
		UserIDs []string `json:"userIds"`
	}
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	req.UnitIDs, req.UserIDs = clean(req.UnitIDs), clean(req.UserIDs)
	if h.units != nil {
		for _, id := range req.UnitIDs {
			if _, ok := h.units(id); !ok {
				httpx.Error(w, http.StatusUnprocessableEntity, "unknown_unit", "unit is not in the org structure", map[string]string{"id": id})
				return
			}
		}
	}
	if h.users != nil {
		for _, id := range req.UserIDs {
			if _, err := h.users.FindByID(r.Context(), id); err != nil {
				httpx.Error(w, http.StatusUnprocessableEntity, "unknown_user", "user not found", map[string]string{"id": id})
				return
			}
		}
	}
	actor := ""
	if c != nil {
		actor = c.Email
	}
	if _, err := h.svc.Set(r.Context(), key, req.UnitIDs, req.UserIDs, actor); err != nil {
		if errors.Is(err, ErrManagedByModule) || errors.Is(err, ErrUnknownSection) {
			httpx.Error(w, http.StatusConflict, "managed_by_module", err.Error(), nil)
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, h.view(r.Context(), sec))
}

// PutPerson handles PUT /admin/sections/{key}/people/{id} {on}: names one
// person in the rule or takes them out of it, the rest of the rule untouched.
// Answers the section as it now stands.
func (h *Handler) PutPerson(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	key := httpx.PathParam(r, "key")
	id := httpx.PathParam(r, "id")
	sec, ok := Lookup(key)
	if !ok {
		httpx.Error(w, http.StatusNotFound, "not_found", "section not found", nil)
		return
	}
	if sec.ManagedByModule {
		httpx.Error(w, http.StatusConflict, "managed_by_module", "access to this section is set in its own module", nil)
		return
	}
	var req struct {
		On *bool `json:"on"`
	}
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.On == nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_body", "on is required", nil)
		return
	}
	// Taking someone out needs no lookup: a departed account's id must still
	// be removable from a rule.
	if *req.On && h.users != nil {
		if _, err := h.users.FindByID(r.Context(), id); err != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "unknown_user", "user not found", map[string]string{"id": id})
			return
		}
	}
	actor := ""
	if c != nil {
		actor = c.Email
	}
	if _, err := h.svc.SetPerson(r.Context(), key, id, *req.On, actor); err != nil {
		if errors.Is(err, ErrManagedByModule) || errors.Is(err, ErrUnknownSection) {
			httpx.Error(w, http.StatusConflict, "managed_by_module", err.Error(), nil)
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, h.view(r.Context(), sec))
}

// Log handles GET /admin/sections/{key}/log: who changed the rule and how.
func (h *Handler) Log(w http.ResponseWriter, r *http.Request) {
	key := httpx.PathParam(r, "key")
	if !Known(key) {
		httpx.Error(w, http.StatusNotFound, "not_found", "section not found", nil)
		return
	}
	changes, err := h.svc.Changes(r.Context(), key, journalLimit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "journal read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"changes": changes})
}
