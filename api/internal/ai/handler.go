package ai

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Handler serves /ai/status (any signed-in user) and the /admin/ai surface
// (RequireSystemAdmin, wired in main.go).
type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Status tells the client whether to offer AI actions and which models.
func (h *Handler) Status(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.Status())
}

// adminView never carries the key — only whether one is set and its last
// four characters, so an admin can tell which key is live.
type adminView struct {
	Enabled       bool       `json:"enabled"`
	KeyConfigured bool       `json:"keyConfigured"`
	KeyHint       string     `json:"keyHint,omitempty"`
	KeySetAt      *time.Time `json:"keySetAt,omitempty"`
	KeySetBy      string     `json:"keySetBy,omitempty"`
	DefaultModel  string     `json:"defaultModel"`
	Models        []Model    `json:"models"`
	HourlyLimit   int        `json:"hourlyLimit"`
	Stats         Stats      `json:"stats"`
}

func (h *Handler) view(r *http.Request) (adminView, error) {
	c := h.svc.cfg.AIConfig()
	v := adminView{
		Enabled:       c.Enabled,
		KeyConfigured: c.APIKey != "",
		KeySetBy:      c.KeySetBy,
		DefaultModel:  h.svc.defaultModel(),
		Models:        Models,
		HourlyLimit:   h.svc.HourlyLimit(),
	}
	if n := len(c.APIKey); n >= 8 {
		v.KeyHint = "…" + c.APIKey[n-4:]
	}
	if !c.KeySetAt.IsZero() {
		t := c.KeySetAt
		v.KeySetAt = &t
	}
	stats, err := h.svc.usage.Stats(r.Context(), time.Now().UTC())
	if err != nil {
		return v, err
	}
	v.Stats = stats
	return v, nil
}

func (h *Handler) writeView(w http.ResponseWriter, r *http.Request) {
	v, err := h.view(r)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "stats failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// AdminGet returns settings plus usage statistics.
func (h *Handler) AdminGet(w http.ResponseWriter, r *http.Request) {
	h.writeView(w, r)
}

type patchReq struct {
	Enabled      *bool   `json:"enabled"`
	DefaultModel *string `json:"defaultModel"`
	HourlyLimit  *int    `json:"hourlyLimit"`
}

// AdminPatch switches the module on/off and picks the default model.
func (h *Handler) AdminPatch(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	var req patchReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Enabled == nil && req.DefaultModel == nil && req.HourlyLimit == nil {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "no fields to update", nil)
		return
	}
	if req.DefaultModel != nil {
		if _, ok := FindModel(*req.DefaultModel); !ok {
			httpx.Error(w, http.StatusUnprocessableEntity, "unknown_model", "model is not on the allow-list", nil)
			return
		}
	}
	if req.HourlyLimit != nil && (*req.HourlyLimit < MinHourlyLimit || *req.HourlyLimit > MaxHourlyLimit) {
		httpx.Error(w, http.StatusUnprocessableEntity, "bad_hourly_limit", "hourly limit must be 1-1000",
			map[string]int{"min": MinHourlyLimit, "max": MaxHourlyLimit})
		return
	}
	// Switching on without a key would advertise a feature that can only
	// fail; refuse it so the screen shows why instead.
	if req.Enabled != nil && *req.Enabled && h.svc.cfg.AIConfig().APIKey == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "ai_key_missing", "set an api key before enabling", nil)
		return
	}
	if err := h.svc.cfg.SetAIOptions(r.Context(), Options{Enabled: req.Enabled, DefaultModel: req.DefaultModel, HourlyLimit: req.HourlyLimit}, c.Email); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.writeView(w, r)
}

type keyReq struct {
	APIKey string `json:"apiKey"`
}

// minKeyLen rejects obvious paste accidents; Anthropic keys are far longer.
const minKeyLen = 20

// AdminSetKey stores a new API key. An empty key removes it, which also
// switches the module off — there is nothing left to call with.
func (h *Handler) AdminSetKey(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	var req keyReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	key := strings.TrimSpace(req.APIKey)
	if key != "" && (len(key) < minKeyLen || strings.ContainsAny(key, " \t\r\n")) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_key", "that does not look like an api key", nil)
		return
	}
	if err := h.svc.cfg.SetAIKey(r.Context(), key, c.Email); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	if key == "" {
		off := false
		if err := h.svc.cfg.SetAIOptions(r.Context(), Options{Enabled: &off}, c.Email); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
	}
	h.writeView(w, r)
}

// AdminTest makes one tiny call with the stored key and the default model,
// switch or no switch, so the admin can verify a key before enabling.
func (h *Handler) AdminTest(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	started := time.Now()
	res, err := h.svc.generate(r.Context(), Request{
		Feature: "test",
		Actor:   c.Email,
		System:  "You are a connectivity check. Answer with ok set to true.",
		Prompt:  "Ping.",
		Schema: map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"ok": map[string]any{"type": "boolean"}},
			"required":             []string{"ok"},
			"additionalProperties": false,
		},
		MaxTokens: 4000,
	}, true)
	if err != nil {
		WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"model":     res.Model,
		"latencyMs": time.Since(started).Milliseconds(),
		"costUsd":   res.CostUSD,
	})
}

// WriteError maps a Service error onto the API's error envelope. Features
// call it so every AI endpoint speaks the same codes.
func WriteError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrDisabled):
		httpx.Error(w, http.StatusServiceUnavailable, "ai_disabled", "ai assistant is switched off", nil)
	case errors.Is(err, ErrUnknownModel):
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_model", "model is not on the allow-list", nil)
	case errors.Is(err, ErrRateLimited):
		httpx.Error(w, http.StatusTooManyRequests, "ai_rate_limited", "too many ai requests, try again later", nil)
	case errors.Is(err, ErrBadKey):
		httpx.Error(w, http.StatusBadGateway, "ai_bad_key", "anthropic rejected the api key", nil)
	case errors.Is(err, ErrRefused):
		httpx.Error(w, http.StatusUnprocessableEntity, "ai_refused", "the model declined this request", nil)
	case errors.Is(err, ErrTruncated):
		httpx.Error(w, http.StatusBadGateway, "ai_truncated", "the model's answer was cut off", nil)
	default:
		httpx.Error(w, http.StatusBadGateway, "ai_upstream", "anthropic request failed", nil)
	}
}
