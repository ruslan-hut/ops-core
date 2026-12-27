// Package admin serves the administration console's view of the installation
// itself: what is configured and how its outside connections are doing — the
// parts no feature package reports on its own. Read-only; mounted behind
// RequireSystemAdmin.
package admin

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/config"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mailer"
	"github.com/ruslan-hut/ops-core/api/internal/oauth"
	"github.com/ruslan-hut/ops-core/api/internal/tg"
)

// BotStatus is the Telegram bot's state; *tg.Bot satisfies it, nil-safe.
type BotStatus interface {
	Status(now time.Time) tg.Status
}

// ClientLister lists registered OAuth clients; *oauth.ClientRepo satisfies it.
type ClientLister interface {
	List(ctx context.Context) ([]oauth.Client, error)
}

// Mailer is the live mail client; *mailer.Client satisfies it, nil-safe.
type Mailer interface {
	Enabled() bool
	Send(ctx context.Context, m mailer.Message) error
}

// MailSettings is outgoing mail's configuration in force and where it comes
// from. The key itself never leaves the server.
type MailSettings struct {
	InForce       mailer.Config
	Custom        bool
	KeyFromPortal bool
	KeySetAt      time.Time
	KeySetBy      string
}

// TelegramSettings is the bot's behaviour in force and whether an admin
// changed it from the configuration.
type TelegramSettings struct {
	MentionPush bool
	QuietFrom   int
	QuietTo     int
	Custom      bool
}

// MCPSettings are the MCP tool groups in force and whether an admin changed
// them from the configuration.
type MCPSettings struct {
	WorkTasks      bool
	WorkTasksWrite bool
	Materials      bool
	MaterialsWrite bool
	GraphWrite     bool
	Custom         bool
}

// Handler serves GET /admin/system.
type Handler struct {
	mailSettings func() MailSettings
	tgSettings   func() TelegramSettings
	mcpSettings  func() MCPSettings
	cfg          *config.Config
	bot          BotStatus
	mail         Mailer
	clients      ClientLister
	now          func() time.Time
}

// NewHandler returns the admin system handler.
func NewHandler(cfg *config.Config, bot BotStatus, mail Mailer, clients ClientLister) *Handler {
	h := &Handler{cfg: cfg, bot: bot, mail: mail, clients: clients, now: time.Now}
	h.tgSettings = func() TelegramSettings {
		return TelegramSettings{MentionPush: cfg.Telegram.MentionPush, QuietFrom: cfg.Telegram.QuietFrom, QuietTo: cfg.Telegram.QuietTo}
	}
	h.mailSettings = func() MailSettings {
		m := cfg.Mailer
		return MailSettings{InForce: mailer.Config{Enabled: m.Enabled, APIKey: m.APIKey, SenderEmail: m.SenderEmail, SenderName: m.SenderName, ReplyTo: m.ReplyTo}}
	}
	h.mcpSettings = func() MCPSettings {
		m := cfg.MCP
		return MCPSettings{WorkTasks: m.WorkTasks, WorkTasksWrite: m.WorkTasksWrite, Materials: m.Materials, MaterialsWrite: m.MaterialsWrite, GraphWrite: m.GraphWrite}
	}
	return h
}

// WithMailSettings reads the mail configuration in force (runtime overrides
// over the configuration) instead of the configuration alone.
func (h *Handler) WithMailSettings(f func() MailSettings) *Handler {
	h.mailSettings = f
	return h
}

// WithMCPSettings reads the tool groups in force (runtime overrides over the
// configuration) instead of the configuration alone.
func (h *Handler) WithMCPSettings(f func() MCPSettings) *Handler {
	h.mcpSettings = f
	return h
}

// WithTelegramSettings reads the bot's settings in force (runtime overrides
// over the configuration) instead of the configuration alone.
func (h *Handler) WithTelegramSettings(f func() TelegramSettings) *Handler {
	h.tgSettings = f
	return h
}

// TelegramInfo is the bot's state plus the settings that shape it: those in
// force, whether an admin changed them, and the configuration's defaults.
type TelegramInfo struct {
	tg.Status
	MentionPush bool             `json:"mentionPush"`
	QuietFrom   int              `json:"quietFrom"`
	QuietTo     int              `json:"quietTo"`
	Custom      bool             `json:"custom"`
	Defaults    TelegramDefaults `json:"defaults"`
}

// TelegramDefaults are the yaml values a reset returns to.
type TelegramDefaults struct {
	MentionPush bool `json:"mentionPush"`
	QuietFrom   int  `json:"quietFrom"`
	QuietTo     int  `json:"quietTo"`
}

// MailInfo is the outgoing mail configuration in force. The key is never
// reported — only where it comes from.
type MailInfo struct {
	// Enabled: mail actually goes out right now.
	Enabled    bool   `json:"enabled"`
	Switch     bool   `json:"switch"`
	Provider   string `json:"provider,omitempty"`
	Sender     string `json:"sender,omitempty"`
	SenderName string `json:"senderName,omitempty"`
	ReplyTo    string `json:"replyTo,omitempty"`
	// KeySource is portal, config or none.
	KeySource string       `json:"keySource"`
	KeySetAt  *time.Time   `json:"keySetAt,omitempty"`
	KeySetBy  string       `json:"keySetBy,omitempty"`
	Custom    bool         `json:"custom"`
	Defaults  MailDefaults `json:"defaults"`
}

// MailDefaults are the yaml mail settings a reset returns to.
type MailDefaults struct {
	Enabled    bool   `json:"enabled"`
	Sender     string `json:"sender,omitempty"`
	SenderName string `json:"senderName,omitempty"`
	ReplyTo    string `json:"replyTo,omitempty"`
	KeySet     bool   `json:"keySet"`
}

// MCPInfo is the MCP endpoint's switches and its registered OAuth clients.
type MCPInfo struct {
	Enabled bool `json:"enabled"`
	// Endpoint is the URL a connector is given; set only while enabled.
	Endpoint       string `json:"endpoint,omitempty"`
	WorkTasks      bool   `json:"workTasks"`
	WorkTasksWrite bool   `json:"workTasksWrite"`
	Materials      bool   `json:"materials"`
	MaterialsWrite bool   `json:"materialsWrite"`
	GraphWrite     bool   `json:"graphWrite"`
	// OAuthClients is nil when the count could not be read.
	OAuthClients *int `json:"oauthClients,omitempty"`
	// Custom: a group was switched in the portal; Defaults: the
	// configuration's groups, what a reset returns to.
	Custom   bool        `json:"custom"`
	Defaults MCPDefaults `json:"defaults"`
}

// MCPDefaults are the yaml tool groups.
type MCPDefaults struct {
	WorkTasks      bool `json:"workTasks"`
	WorkTasksWrite bool `json:"workTasksWrite"`
	Materials      bool `json:"materials"`
	MaterialsWrite bool `json:"materialsWrite"`
	GraphWrite     bool `json:"graphWrite"`
}

// System is the GET /admin/system answer.
type System struct {
	Telegram TelegramInfo `json:"telegram"`
	Mail     MailInfo     `json:"mail"`
	MCP      MCPInfo      `json:"mcp"`
}

func mailInfo(sending bool, in MailSettings, c *config.Config) MailInfo {
	f := in.InForce
	out := MailInfo{
		Enabled: sending, Switch: f.Enabled, Provider: c.Mailer.Provider,
		Sender: f.SenderEmail, SenderName: f.SenderName, ReplyTo: f.ReplyTo,
		Custom: in.Custom, KeySource: "none",
		Defaults: MailDefaults{
			Enabled: c.Mailer.Enabled, Sender: c.Mailer.SenderEmail, SenderName: c.Mailer.SenderName,
			ReplyTo: c.Mailer.ReplyTo, KeySet: strings.TrimSpace(c.Mailer.APIKey) != "",
		},
	}
	switch {
	case in.KeyFromPortal:
		out.KeySource, out.KeySetBy = "portal", in.KeySetBy
		out.KeySetAt = timePtr(in.KeySetAt)
	case strings.TrimSpace(f.APIKey) != "":
		out.KeySource = "config"
	}
	return out
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// TestMail is POST /admin/mail/test: one short message to the caller, through
// the configuration in force — the way to check a key or a sender.
func (h *Handler) TestMail(w http.ResponseWriter, r *http.Request) {
	c, ok := httpx.FromContext(r.Context())
	if !ok || c.Email == "" {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	if !h.mail.Enabled() {
		httpx.Error(w, http.StatusConflict, "mail_off", "mail does not go out: switched off or no key", nil)
		return
	}
	at := h.now().Format("02.01.2006 15:04")
	err := h.mail.Send(r.Context(), mailer.Message{
		To:      []mailer.Recipient{{Email: c.Email, Name: c.Name}},
		Subject: "OpsCore: тестовий лист",
		Text:    "Пошта OpsCore працює. Лист надіслано з адмінки " + at + ".",
		HTML:    "<p>Пошта OpsCore працює. Лист надіслано з адмінки " + at + ".</p>",
		Tags:    []string{"admin-test"},
	})
	if err != nil {
		httpx.Error(w, http.StatusBadGateway, "mail_failed", err.Error(), nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"sentTo": c.Email})
}

func mcpInfo(in MCPSettings, c *config.Config) MCPInfo {
	m := c.MCP
	return MCPInfo{
		Enabled:        m.Enabled,
		WorkTasks:      in.WorkTasks,
		WorkTasksWrite: in.WorkTasks && in.WorkTasksWrite,
		Materials:      in.Materials,
		MaterialsWrite: in.Materials && in.MaterialsWrite,
		GraphWrite:     in.GraphWrite,
		Custom:         in.Custom,
		Defaults: MCPDefaults{
			WorkTasks: m.WorkTasks, WorkTasksWrite: m.WorkTasks && m.WorkTasksWrite,
			Materials: m.Materials, MaterialsWrite: m.Materials && m.MaterialsWrite,
			GraphWrite: m.GraphWrite,
		},
	}
}

func telegramInfo(st tg.Status, in TelegramSettings, c *config.Config) TelegramInfo {
	return TelegramInfo{
		Status:      st,
		MentionPush: in.MentionPush,
		QuietFrom:   in.QuietFrom,
		QuietTo:     in.QuietTo,
		Custom:      in.Custom,
		Defaults: TelegramDefaults{
			MentionPush: c.Telegram.MentionPush,
			QuietFrom:   c.Telegram.QuietFrom,
			QuietTo:     c.Telegram.QuietTo,
		},
	}
}

// OAuthClients is GET /admin/oauth-clients: every registered MCP client.
func (h *Handler) OAuthClients(w http.ResponseWriter, r *http.Request) {
	list, err := h.clients.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "oauth clients read failed", nil)
		return
	}
	out := make([]oauthClient, 0, len(list))
	for _, c := range list {
		out = append(out, oauthClient{ID: c.ID, Name: c.Name, RedirectURIs: c.RedirectURIs, CreatedAt: c.CreatedAt})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"clients": out})
}

// oauthClient is a registered client as the console shows it.
type oauthClient struct {
	ID           string    `json:"id"`
	Name         string    `json:"name,omitempty"`
	RedirectURIs []string  `json:"redirectUris"`
	CreatedAt    time.Time `json:"createdAt"`
}

// System is GET /admin/system.
func (h *Handler) System(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.system(r.Context()))
}

func (h *Handler) system(ctx context.Context) System {
	c := h.cfg
	out := System{
		Telegram: telegramInfo(h.bot.Status(h.now()), h.tgSettings(), c),
		MCP:      mcpInfo(h.mcpSettings(), c),
	}
	out.Mail = mailInfo(h.mail.Enabled(), h.mailSettings(), c)
	if c.MCP.Enabled {
		out.MCP.Endpoint = strings.TrimRight(c.PublicURL, "/") + "/api/v1/mcp"
	}
	if list, err := h.clients.List(ctx); err == nil {
		n := len(list)
		out.MCP.OAuthClients = &n
	} else {
		slog.Warn("admin.system.oauth_count_failed", "err", err)
	}
	return out
}
