package notices

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Handler serves the admin side: who receives each type, and the trace of
// recent events. Mounted behind RequireSystemAdmin.
type Handler struct {
	repo  *Repo
	users Directory
}

// Directory finds accounts by id and by address. Satisfied by *auth.Repo.
type Directory interface {
	Users
	FindByEmail(ctx context.Context, email string) (auth.User, error)
}

// NewHandler wires the admin handler.
func NewHandler(repo *Repo, users Directory) *Handler {
	return &Handler{repo: repo, users: users}
}

// Person is a recipient as the admin screen shows them.
type Person struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Active   bool   `json:"active"`
	Telegram bool   `json:"telegram"`
}

// TypeView is one notice type with its recipients.
type TypeView struct {
	Type       string   `json:"type"`
	Recipients []Person `json:"recipients"`
}

func (h *Handler) view(r *http.Request, typ string, ids []string) TypeView {
	v := TypeView{Type: typ, Recipients: make([]Person, 0, len(ids))}
	for _, id := range ids {
		u, err := h.users.FindByID(r.Context(), id)
		if err != nil {
			// A removed account stays listed so the admin sees the setting
			// as stored and can drop it.
			v.Recipients = append(v.Recipients, Person{ID: id})
			continue
		}
		v.Recipients = append(v.Recipients, Person{ID: u.ID, Name: u.Name, Email: u.Email,
			Active: eligible(u), Telegram: u.TelegramActive()})
	}
	return v
}

// List answers GET /admin/notices.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	set, err := h.repo.Recipients(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	types := make([]TypeView, 0, len(Types))
	for _, t := range Types {
		types = append(types, h.view(r, t, set[t]))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"types":            types,
		"dedupWindowHours": int(DedupWindow.Hours()),
	})
}

// SetRecipients answers PUT /admin/notices/{type}/recipients with
// {"emails": [...]}: the whole list, replacing the stored one. People are
// stored by account id, so a later change of address keeps them on it.
func (h *Handler) SetRecipients(w http.ResponseWriter, r *http.Request) {
	typ := httpx.PathParam(r, "type")
	if !KnownType(typ) {
		httpx.Error(w, http.StatusNotFound, "unknown_type", "unknown notice type", nil)
		return
	}
	var body struct {
		Emails []string `json:"emails"`
	}
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(body.Emails))
	for _, email := range body.Emails {
		email = auth.NormalizeEmail(email)
		if email == "" {
			continue
		}
		u, err := h.users.FindByEmail(r.Context(), email)
		if errors.Is(err, auth.ErrNotFound) {
			httpx.Error(w, http.StatusUnprocessableEntity, "unknown_user", "no such user", map[string]any{"email": email})
			return
		}
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "user lookup failed", nil)
			return
		}
		if !eligible(u) {
			httpx.Error(w, http.StatusUnprocessableEntity, "user_inactive",
				"the account can't sign in or is an agent's", map[string]any{"email": email})
			return
		}
		if seen[u.ID] {
			continue
		}
		seen[u.ID] = true
		ids = append(ids, u.ID)
	}
	by := ""
	if c, ok := httpx.FromContext(r.Context()); ok {
		by = c.Email
	}
	if err := h.repo.SetRecipients(r.Context(), typ, ids, by); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, h.view(r, typ, ids))
}

// Events answers GET /admin/notices/events?limit=: the dedup keys last
// seen, with how often each came back.
func (h *Handler) Events(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.ParseInt(r.URL.Query().Get("limit"), 10, 64)
	rows, err := h.repo.Recent(r.Context(), limit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"events": rows})
}
