package tg

import (
	"context"
	"net/http"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Handler serves the caller's own Telegram connection: where to find the
// bot, whether their chat is linked, and any code the bot is waiting for
// them to read off the portal. Everything is keyed on the JWT — there is no
// user id in the path, so nobody can read another person's pending code.
type Handler struct {
	bot   *Bot // nil when the bot is disabled
	users *auth.Repo
	links *LinkCodeRepo
}

func NewHandler(bot *Bot, users *auth.Repo, links *LinkCodeRepo) *Handler {
	return &Handler{bot: bot, users: users, links: links}
}

type pendingCodeDTO struct {
	Code      string    `json:"code"`
	Requester string    `json:"requester,omitempty"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type connectionDTO struct {
	// Enabled is false when no bot token is configured; the UI then hides
	// every Telegram affordance rather than pointing at a bot that isn't there.
	Enabled bool `json:"enabled"`
	// Username is the bot's handle without "@", taken from getMe at startup.
	Username string `json:"username,omitempty"`
	// Link is the t.me deep link; "?start=link" makes Telegram open the chat
	// with the Start button ready.
	Link    string           `json:"link,omitempty"`
	Linked  bool             `json:"linked"`
	Paused  bool             `json:"paused"`
	Pending []pendingCodeDTO `json:"pending"`
}

// Get returns the caller's connection state.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	u, ok := h.caller(w, r)
	if !ok {
		return
	}
	dto, err := h.connection(r.Context(), u)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "load failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, dto)
}

type pauseReq struct {
	Paused bool `json:"paused"`
}

// SetPaused mutes or resumes the caller's own notifications without
// unlinking the chat.
func (h *Handler) SetPaused(w http.ResponseWriter, r *http.Request) {
	u, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req pauseReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if u.TelegramChatID == "" {
		httpx.Error(w, http.StatusConflict, "not_linked", "telegram is not linked", nil)
		return
	}
	if err := h.users.Update(r.Context(), u.ID, bson.M{"telegram_paused": req.Paused, "telegram_blocked_at": nil}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	u.TelegramPaused, u.TelegramBlockedAt = req.Paused, nil
	h.respond(w, r, u)
}

// Unlink detaches the caller's chat. They can link again through the bot.
func (h *Handler) Unlink(w http.ResponseWriter, r *http.Request) {
	u, ok := h.caller(w, r)
	if !ok {
		return
	}
	if err := h.users.Update(r.Context(), u.ID, bson.M{
		"telegram_chat_id":    "",
		"telegram_paused":     false,
		"telegram_blocked_at": nil,
	}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	u.TelegramChatID, u.TelegramPaused, u.TelegramBlockedAt = "", false, nil
	h.respond(w, r, u)
}

func (h *Handler) respond(w http.ResponseWriter, r *http.Request, u auth.User) {
	dto, err := h.connection(r.Context(), u)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "reload failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, dto)
}

func (h *Handler) caller(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	claims, ok := httpx.FromContext(r.Context())
	if !ok || claims.UserID == "" {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return auth.User{}, false
	}
	u, err := h.users.FindByID(r.Context(), claims.UserID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return auth.User{}, false
	}
	return u, true
}

func (h *Handler) connection(ctx context.Context, u auth.User) (connectionDTO, error) {
	dto := connectionDTO{
		Linked:  u.TelegramChatID != "",
		Paused:  u.TelegramPaused,
		Pending: []pendingCodeDTO{},
	}
	name := h.bot.Username()
	if name == "" {
		return dto, nil
	}
	dto.Enabled = true
	dto.Username = name
	dto.Link = "https://t.me/" + name + "?start=link"
	rows, err := h.links.PortalCodesFor(ctx, u.ID)
	if err != nil {
		return dto, err
	}
	for _, row := range rows {
		dto.Pending = append(dto.Pending, pendingCodeDTO{
			Code:      row.PortalCode,
			Requester: row.Requester,
			ExpiresAt: row.ExpiresAt,
		})
	}
	return dto, nil
}
