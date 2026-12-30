package settings

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/ai"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mailer"
)

// Handler serves the admin settings surface. Every route sits behind
// RequireSystemAdmin.
type Handler struct {
	store      *Store
	filePrompt func() string
	// mailDefaults is the configured mailer; mailApply reconfigures the live
	// client with the settings in force after a change. Nil = mail settings
	// can't be changed here.
	mailDefaults mailer.Config
	mailApply    func(mailer.Config) error
	// runnerCheck refuses an account the 1C audit run wrapper can't write
	// as; nil = the account can't be set here.
	runnerCheck func(ctx context.Context, email string) error
}

// WithRunnerCheck lets PATCH set the 1C audit run wrapper's account, each
// value passing check first.
func (h *Handler) WithRunnerCheck(check func(ctx context.Context, email string) error) *Handler {
	h.runnerCheck = check
	return h
}

// WithMail lets the mail block be changed at runtime: defaults are the
// configured mailer, apply reconfigures the live client.
func (h *Handler) WithMail(defaults mailer.Config, apply func(mailer.Config) error) *Handler {
	h.mailDefaults, h.mailApply = defaults, apply
	return h
}

// MailInForce is the mailer configuration in force: the configured one with
// the runtime overrides laid over it.
func (h *Handler) MailInForce() mailer.Config {
	return h.store.MailSettings().Resolve(h.mailDefaults)
}

func NewHandler(store *Store) *Handler { return &Handler{store: store} }

// WithGuidePromptFile exposes the shipped instruction text to the prompt
// editor, so an admin sees what an override replaces and can start from it.
func (h *Handler) WithGuidePromptFile(f func() string) *Handler {
	h.filePrompt = f
	return h
}

// MaxGuidePromptBytes bounds the override. The shipped instruction is
// ~57 KB; four times that is room to grow, not room to paste a book into
// every model call.
const MaxGuidePromptBytes = 256 << 10

// Guide defaults the screen shows when a field is unset — the engine
// applies the same values (guide.Options.withDefaults). An unset model
// means the AI module's default model.
const (
	DefaultGuideMaxTurns      = 12
	DefaultGuideMaxIterations = 8
	DefaultGuideTimeoutSec    = 90
)

// guideView is the read shape of the guide block. The key is the AI
// module's; aiReady says whether it is switched on with a key, which the
// guide needs on top of its own switch.
type guideView struct {
	Enabled bool `json:"enabled"`
	AIReady bool `json:"aiReady"`
	// Model is the guide's own pick; "" = follow the AI module's default.
	Model         string     `json:"model"`
	Models        []ai.Model `json:"models"`
	MaxTurns      int        `json:"maxTurns"`
	MaxIterations int        `json:"maxIterations"`
	TimeoutSec    int        `json:"timeoutSec"`
	// PromptCustom: an admin override is active (the text itself is served
	// by GET /admin/settings/guide-prompt, not on every settings read).
	PromptCustom bool       `json:"promptCustom"`
	PromptSetAt  *time.Time `json:"promptSetAt,omitempty"`
	PromptSetBy  string     `json:"promptSetBy,omitempty"`
}

func toGuideView(s Settings) guideView {
	g := s.Guide
	v := guideView{
		Enabled:       g.Enabled,
		AIReady:       s.AIEnabled && s.AIAPIKey != "",
		Model:         ai.CurrentModel(g.Model),
		Models:        ai.Models,
		MaxTurns:      orInt(g.MaxTurns, DefaultGuideMaxTurns),
		MaxIterations: orInt(g.MaxIterations, DefaultGuideMaxIterations),
		TimeoutSec:    orInt(g.TimeoutSec, DefaultGuideTimeoutSec),
	}
	v.PromptCustom = strings.TrimSpace(g.Prompt) != ""
	v.PromptSetBy = g.PromptSetBy
	if !g.PromptSetAt.IsZero() {
		t := g.PromptSetAt
		v.PromptSetAt = &t
	}
	return v
}

func orInt(v, d int) int {
	if v <= 0 {
		return d
	}
	return v
}

// view is the read shape. It reports whether a 1C key exists and who
// rotated it last, but never the key itself — there is no endpoint that
// reads a stored key back, by design.
type view struct {
	OneCWelcomeMail   bool       `json:"onecWelcomeMail"`
	OneCKeyConfigured bool       `json:"onecKeyConfigured"`
	OneCKeyRotatedAt  *time.Time `json:"onecKeyRotatedAt,omitempty"`
	OneCKeyRotatedBy  string     `json:"onecKeyRotatedBy,omitempty"`
	// The workstation reports key, same contract: whether it is set and who
	// set it, never the key.
	WorkstationKeyConfigured bool       `json:"workstationKeyConfigured"`
	WorkstationKeyRotatedAt  *time.Time `json:"workstationKeyRotatedAt,omitempty"`
	WorkstationKeyRotatedBy  string     `json:"workstationKeyRotatedBy,omitempty"`
	// The 1C audit run wrapper: its key (set or not, never the key) and the
	// account it writes as.
	OneCAuditRunnerKeyConfigured bool       `json:"onecAuditRunnerKeyConfigured"`
	OneCAuditRunnerKeyRotatedAt  *time.Time `json:"onecAuditRunnerKeyRotatedAt,omitempty"`
	OneCAuditRunnerKeyRotatedBy  string     `json:"onecAuditRunnerKeyRotatedBy,omitempty"`
	OneCAuditRunnerEmail         string     `json:"onecAuditRunnerEmail"`
	Guide                        guideView  `json:"guide"`
	UpdatedAt                    *time.Time `json:"updatedAt,omitempty"`
	UpdatedBy                    string     `json:"updatedBy,omitempty"`
}

func toView(s Settings) view {
	v := view{
		OneCWelcomeMail:              s.OneCWelcomeMail,
		OneCKeyConfigured:            len(s.OneCAPIKey) >= httpx.MinAPIKeyLen,
		OneCKeyRotatedBy:             s.OneCKeyRotatedBy,
		WorkstationKeyConfigured:     len(s.WorkstationAPIKey) >= httpx.MinAPIKeyLen,
		WorkstationKeyRotatedBy:      s.WorkstationKeyRotatedBy,
		OneCAuditRunnerKeyConfigured: len(s.OneCAuditRunnerAPIKey) >= httpx.MinAPIKeyLen,
		OneCAuditRunnerKeyRotatedBy:  s.OneCAuditRunnerKeyRotatedBy,
		OneCAuditRunnerEmail:         s.OneCAuditRunnerEmail,
		Guide:                        toGuideView(s),
		UpdatedBy:                    s.UpdatedBy,
	}
	if !s.OneCKeyRotatedAt.IsZero() {
		t := s.OneCKeyRotatedAt
		v.OneCKeyRotatedAt = &t
	}
	if !s.WorkstationKeyRotatedAt.IsZero() {
		t := s.WorkstationKeyRotatedAt
		v.WorkstationKeyRotatedAt = &t
	}
	if !s.OneCAuditRunnerKeyRotatedAt.IsZero() {
		t := s.OneCAuditRunnerKeyRotatedAt
		v.OneCAuditRunnerKeyRotatedAt = &t
	}
	if !s.UpdatedAt.IsZero() {
		t := s.UpdatedAt
		v.UpdatedAt = &t
	}
	return v
}

// Get returns the current settings.
func (h *Handler) Get(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, toView(h.store.Current()))
}

type patchReq struct {
	OneCWelcomeMail *bool            `json:"onecWelcomeMail"`
	Guide           *guidePatchIn    `json:"guide"`
	Telegram        *telegramPatchIn `json:"telegram"`
	MCP             *mcpPatchIn      `json:"mcp"`
	Mail            *mailPatchIn     `json:"mail"`
	// OneCAuditRunnerEmail is the account the 1C audit run wrapper writes
	// as; "" unsets it, anything else must pass the runner check.
	OneCAuditRunnerEmail *string `json:"onecAuditRunnerEmail"`
}

// mailPatchIn sets outgoing mail's overrides field by field — an empty
// string returns that field to the configuration; Reset returns all of them,
// the key included, to the configuration first. The key itself is set apart
// (PUT /admin/mail/key).
type mailPatchIn struct {
	Enabled     *bool   `json:"enabled"`
	SenderEmail *string `json:"senderEmail"`
	SenderName  *string `json:"senderName"`
	ReplyTo     *string `json:"replyTo"`
	Reset       bool    `json:"reset"`
}

func (p *mailPatchIn) apply(cur Mail) Mail {
	if p.Reset {
		cur = Mail{}
	}
	if p.Enabled != nil {
		cur.Enabled = p.Enabled
	}
	// An empty value returns that field to the configuration.
	trim := func(dst **string, v *string) {
		if v == nil {
			return
		}
		if t := strings.TrimSpace(*v); t != "" {
			*dst = &t
		} else {
			*dst = nil
		}
	}
	trim(&cur.SenderEmail, p.SenderEmail)
	trim(&cur.SenderName, p.SenderName)
	trim(&cur.ReplyTo, p.ReplyTo)
	return cur
}

// mailInvalid names the field a mail configuration can't go out with, or "".
func mailInvalid(c mailer.Config) string {
	if c.SenderEmail != "" && !strings.Contains(c.SenderEmail, "@") {
		return "senderEmail"
	}
	if c.ReplyTo != "" && !strings.Contains(c.ReplyTo, "@") {
		return "replyTo"
	}
	if c.Enabled && strings.TrimSpace(c.APIKey) != "" && c.SenderEmail == "" {
		return "senderEmail"
	}
	return ""
}

// mcpPatchIn switches tool groups one by one; Reset returns all of them to
// the configuration first.
type mcpPatchIn struct {
	WorkTasks      *bool `json:"workTasks"`
	WorkTasksWrite *bool `json:"workTasksWrite"`
	Materials      *bool `json:"materials"`
	MaterialsWrite *bool `json:"materialsWrite"`
	GraphWrite     *bool `json:"graphWrite"`
	Reset          bool  `json:"reset"`
}

func (p *mcpPatchIn) apply(cur MCP) MCP {
	if p.Reset {
		cur = MCP{}
	}
	set := func(dst **bool, v *bool) {
		if v != nil {
			*dst = v
		}
	}
	set(&cur.WorkTasks, p.WorkTasks)
	set(&cur.WorkTasksWrite, p.WorkTasksWrite)
	set(&cur.Materials, p.Materials)
	set(&cur.MaterialsWrite, p.MaterialsWrite)
	set(&cur.GraphWrite, p.GraphWrite)
	return cur
}

// telegramPatchIn sets the bot's overrides field by field; Reset returns all
// of them to the configuration first.
type telegramPatchIn struct {
	MentionPush *bool `json:"mentionPush"`
	QuietFrom   *int  `json:"quietFrom"`
	QuietTo     *int  `json:"quietTo"`
	Reset       bool  `json:"reset"`
}

func (t *telegramPatchIn) validate() string {
	if t.QuietFrom != nil && (*t.QuietFrom < 0 || *t.QuietFrom > 23) {
		return "quietFrom"
	}
	if t.QuietTo != nil && (*t.QuietTo < 0 || *t.QuietTo > 23) {
		return "quietTo"
	}
	return ""
}

// apply lays the patch over the stored overrides.
func (t *telegramPatchIn) apply(cur Telegram) Telegram {
	if t.Reset {
		cur = Telegram{}
	}
	if t.MentionPush != nil {
		cur.MentionPush = t.MentionPush
	}
	if t.QuietFrom != nil {
		cur.QuietFrom = t.QuietFrom
	}
	if t.QuietTo != nil {
		cur.QuietTo = t.QuietTo
	}
	return cur
}

type guidePatchIn struct {
	Enabled       *bool   `json:"enabled"`
	Model         *string `json:"model"`
	MaxTurns      *int    `json:"maxTurns"`
	MaxIterations *int    `json:"maxIterations"`
	TimeoutSec    *int    `json:"timeoutSec"`
}

// validate returns the offending field or "". The model must be on the
// AI module's allow-list ("" = follow its default), so the guide can't be
// pointed at a model the AI screen doesn't offer or price.
func (g *guidePatchIn) validate() string {
	if g.Model != nil {
		m := strings.TrimSpace(*g.Model)
		if _, ok := ai.FindModel(m); m != "" && !ok {
			return "model"
		}
		*g.Model = m
	}
	if g.MaxTurns != nil && (*g.MaxTurns < 1 || *g.MaxTurns > 50) {
		return "maxTurns"
	}
	if g.MaxIterations != nil && (*g.MaxIterations < 1 || *g.MaxIterations > 20) {
		return "maxIterations"
	}
	if g.TimeoutSec != nil && (*g.TimeoutSec < 10 || *g.TimeoutSec > 600) {
		return "timeoutSec"
	}
	return ""
}

// Patch updates the toggles. Pointer fields so "absent" and "set to false"
// stay distinguishable.
func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	if c == nil {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	var req patchReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.OneCWelcomeMail == nil && req.Guide == nil && req.Telegram == nil && req.MCP == nil && req.Mail == nil && req.OneCAuditRunnerEmail == nil {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "no fields to update", nil)
		return
	}
	if req.Guide != nil {
		if f := req.Guide.validate(); f != "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_field", "value out of range", map[string]string{"field": f})
			return
		}
	}
	if req.Telegram != nil {
		if f := req.Telegram.validate(); f != "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_field", "value out of range", map[string]string{"field": f})
			return
		}
	}
	if e := req.OneCAuditRunnerEmail; e != nil {
		*e = strings.ToLower(strings.TrimSpace(*e))
		if *e != "" {
			if h.runnerCheck == nil {
				httpx.Error(w, http.StatusConflict, "runner_fixed", "the run wrapper's account can't be set here", nil)
				return
			}
			if err := h.runnerCheck(r.Context(), *e); err != nil {
				httpx.Error(w, http.StatusUnprocessableEntity, "invalid_field", err.Error(), map[string]string{"field": "onecAuditRunnerEmail"})
				return
			}
		}
	}
	// Every block is checked before any is written, so a refusal leaves the
	// settings as they were.
	var nextMail Mail
	if mp := req.Mail; mp != nil {
		if h.mailApply == nil {
			httpx.Error(w, http.StatusConflict, "mail_fixed", "mail is set in the server configuration only", nil)
			return
		}
		cur := h.store.MailSettings()
		nextMail = mp.apply(cur)
		nextMail.APIKey = cur.APIKey
		if mp.Reset {
			nextMail.APIKey = ""
		}
		if f := mailInvalid(nextMail.Resolve(h.mailDefaults)); f != "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_field", "mail cannot go out like this", map[string]string{"field": f})
			return
		}
	}
	if t := req.Telegram; t != nil {
		if err := h.store.SetTelegram(r.Context(), t.apply(h.store.TelegramSettings()), c.Email); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
	}
	if mp := req.Mail; mp != nil {
		if err := h.store.SetMail(r.Context(), nextMail, mp.Reset, c.Email); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
		h.applyMail()
	}
	if e := req.OneCAuditRunnerEmail; e != nil {
		if err := h.store.SetOneCAuditRunnerEmail(r.Context(), *e, c.Email); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
	}
	if m := req.MCP; m != nil {
		if err := h.store.SetMCP(r.Context(), m.apply(h.store.MCPSettings()), c.Email); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
	}
	if req.OneCWelcomeMail != nil {
		if err := h.store.SetWelcomeMail(r.Context(), *req.OneCWelcomeMail, c.Email); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
	}
	if g := req.Guide; g != nil {
		if err := h.store.SetGuide(r.Context(), GuidePatch{
			Enabled: g.Enabled, Model: g.Model, MaxTurns: g.MaxTurns,
			MaxIterations: g.MaxIterations, TimeoutSec: g.TimeoutSec,
		}, c.Email); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, toView(h.store.Current()))
}

// applyMail reconfigures the live mail client with the settings in force.
// The patch was validated, so a refusal here is logged, not answered.
func (h *Handler) applyMail() {
	if err := h.mailApply(h.MailInForce()); err != nil {
		slog.Error("settings.mail_apply_failed", "err", err)
	}
}

// minMailKeyLen is the shortest string taken for a Brevo key.
const minMailKeyLen = 16

// SetMailKey — PUT /admin/mail/key {key}: stores the Brevo key override,
// write-only; "" returns to the configured key. Applies to the next message.
func (h *Handler) SetMailKey(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	if c == nil {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	if h.mailApply == nil {
		httpx.Error(w, http.StatusConflict, "mail_fixed", "mail is set in the server configuration only", nil)
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	key := strings.TrimSpace(req.Key)
	if key != "" && (len(key) < minMailKeyLen || strings.ContainsAny(key, " \t\r\n")) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_key", "that does not look like an api key", nil)
		return
	}
	next := h.store.MailSettings()
	next.APIKey = key
	if f := mailInvalid(next.Resolve(h.mailDefaults)); f != "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_field", "mail cannot go out like this", map[string]string{"field": f})
		return
	}
	if err := h.store.SetMailKey(r.Context(), key, c.Email); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.applyMail()
	w.WriteHeader(http.StatusNoContent)
}

// RotateOneCKey issues a new 1C key and returns it once.
//
// 200 rather than 201: this replaces a value rather than creating a
// resource, and the body carries the only copy of the plaintext the caller
// will ever see.
func (h *Handler) RotateOneCKey(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	if c == nil {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	key, err := h.store.RotateOneCKey(r.Context(), c.Email)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "rotate failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"apiKey":   key,
		"settings": toView(h.store.Current()),
	})
}

// RotateWorkstationKey issues a new workstation reports key and returns it
// once, as RotateOneCKey does.
func (h *Handler) RotateWorkstationKey(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	if c == nil {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	key, err := h.store.RotateWorkstationKey(r.Context(), c.Email)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "rotate failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"apiKey":   key,
		"settings": toView(h.store.Current()),
	})
}

// RotateOneCAuditRunnerKey issues a new key for the 1C audit run wrapper and
// returns it once, as RotateOneCKey does.
func (h *Handler) RotateOneCAuditRunnerKey(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	if c == nil {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	key, err := h.store.RotateOneCAuditRunnerKey(r.Context(), c.Email)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "rotate failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"apiKey":   key,
		"settings": toView(h.store.Current()),
	})
}

// promptView is the editor's read: the effective text, where it comes
// from, and the shipped file's text for comparison / starting over.
type promptView struct {
	Source   string     `json:"source"` // custom | file | none
	Text     string     `json:"text"`
	FileText string     `json:"fileText"`
	SetAt    *time.Time `json:"setAt,omitempty"`
	SetBy    string     `json:"setBy,omitempty"`
	MaxBytes int        `json:"maxBytes"`
	Mounted  bool       `json:"mounted"`
}

func (h *Handler) promptView() promptView {
	g := h.store.GuideSettings()
	v := promptView{MaxBytes: MaxGuidePromptBytes, Mounted: h.filePrompt != nil, SetBy: g.PromptSetBy}
	if h.filePrompt != nil {
		v.FileText = h.filePrompt()
	}
	if !g.PromptSetAt.IsZero() {
		t := g.PromptSetAt
		v.SetAt = &t
	}
	switch {
	case strings.TrimSpace(g.Prompt) != "":
		v.Source, v.Text = "custom", g.Prompt
	case strings.TrimSpace(v.FileText) != "":
		v.Source, v.Text = "file", v.FileText
	default:
		v.Source = "none"
	}
	return v
}

// GuidePrompt — GET /admin/settings/guide-prompt.
func (h *Handler) GuidePrompt(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, h.promptView())
}

// SetGuidePrompt — PUT /admin/settings/guide-prompt {text}. Applies to the
// next question. To go back to the shipped file use DELETE.
func (h *Handler) SetGuidePrompt(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	if c == nil {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	var req struct {
		Text string `json:"text"`
		// Note is an optional one-line reason, kept in the history.
		Note string `json:"note"`
		// RestoredFrom marks a save that brings an older version back.
		RestoredFrom string `json:"restoredFrom"`
	}
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	req.Note = strings.TrimSpace(req.Note)
	if len(req.Note) > 500 {
		httpx.Error(w, http.StatusUnprocessableEntity, "note_too_long", "note is limited to 500 bytes", nil)
		return
	}
	if req.RestoredFrom != "" {
		if _, err := h.store.GetPromptVersion(r.Context(), req.RestoredFrom); err != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "unknown_version", "restoredFrom names no version", nil)
			return
		}
	}
	if strings.TrimSpace(req.Text) == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "empty_prompt", "instruction text is empty; use DELETE to revert to the shipped file", nil)
		return
	}
	if len(req.Text) > MaxGuidePromptBytes {
		httpx.Error(w, http.StatusUnprocessableEntity, "prompt_too_large", "instruction text is too large", map[string]int{"maxBytes": MaxGuidePromptBytes})
		return
	}
	if !h.promptWritten(w, h.store.SetGuidePrompt(r.Context(), req.Text, req.Note, req.RestoredFrom, c.Email)) {
		return
	}
	httpx.JSON(w, http.StatusOK, h.promptView())
}

// promptWritten maps a SetGuidePrompt error. A missing history entry is
// still a 500 — the admin must know the log has a gap — but the details
// say the instruction itself did change.
func (h *Handler) promptWritten(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, ErrHistoryNotRecorded):
		httpx.Error(w, http.StatusInternalServerError, "history_failed",
			"instruction applied, but its history entry was not recorded", map[string]bool{"applied": true})
	default:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
	}
	return false
}

// PromptVersions — GET /admin/settings/guide-prompt/versions?offset=&limit=
// (newest first, without texts).
func (h *Handler) PromptVersions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, total, err := h.store.ListPromptVersions(r.Context(), offset, limit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not list versions", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"versions": rows, "total": total, "offset": offset})
}

// PromptVersion — GET /admin/settings/guide-prompt/versions/{id} (with text).
func (h *Handler) PromptVersion(w http.ResponseWriter, r *http.Request) {
	v, err := h.store.GetPromptVersion(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, ErrNoVersion) {
		httpx.Error(w, http.StatusNotFound, "not_found", "version not found", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not read version", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// RevertGuidePrompt — DELETE /admin/settings/guide-prompt: drop the
// override, the shipped file applies again.
func (h *Handler) RevertGuidePrompt(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	if c == nil {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	if !h.promptWritten(w, h.store.SetGuidePrompt(r.Context(), "", "", "", c.Email)) {
		return
	}
	httpx.JSON(w, http.StatusOK, h.promptView())
}
