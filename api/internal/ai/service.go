package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// Config is the runtime AI configuration, owned by the settings store so an
// admin can change it without a redeploy.
type Config struct {
	Enabled      bool
	APIKey       string
	DefaultModel string
	// HourlyLimit is the admin's cap on AI requests per person per rolling
	// hour; 0 means DefaultHourlyLimit.
	HourlyLimit int
	KeySetAt    time.Time
	KeySetBy    string
}

// ConfigStore reads and writes Config. main.go adapts settings.Store to it.
type ConfigStore interface {
	AIConfig() Config
	SetAIKey(ctx context.Context, key, actor string) error
	SetAIOptions(ctx context.Context, o Options, actor string) error
}

// Options is a partial update of the admin's AI settings; nil leaves a
// field as it is.
type Options struct {
	Enabled      *bool
	DefaultModel *string
	HourlyLimit  *int
}

// Errors a feature maps onto HTTP responses (see WriteError).
var (
	ErrDisabled     = errors.New("ai is disabled")
	ErrUnknownModel = errors.New("model is not on the allow-list")
	ErrRateLimited  = errors.New("too many ai requests")
	ErrBadKey       = errors.New("anthropic rejected the api key")
	ErrUpstream     = errors.New("anthropic request failed")
	ErrRefused      = errors.New("the model declined the request")
	ErrTruncated    = errors.New("the model's answer was cut off")
)

// Request is one structured-output call.
type Request struct {
	Feature string // usage-log tag, e.g. "unpack"
	Ref     string // the object it was for, e.g. a task id
	Actor   string // caller email
	Model   string // "" → the configured default
	System  string
	Prompt  string
	// Schema is the JSON schema the answer must match (output_config.format).
	Schema    map[string]any
	MaxTokens int64
	// Attachments go before the prompt in the one user turn, in order: a
	// document read as pictures or as a PDF. Their tokens are billed and
	// logged like the prompt's.
	Attachments []Attachment
	// PreAllowed: the feature spent the actor's hourly allowance itself
	// (Allow), once for a request of a person that takes many calls.
	PreAllowed bool
}

// Attachment is one image or PDF sent with a request.
type Attachment struct {
	// MediaType is image/jpeg, image/png, image/gif, image/webp or
	// application/pdf.
	MediaType string
	Data      []byte
}

// ErrBadAttachment means an attachment is of a type the API does not read.
var ErrBadAttachment = errors.New("attachment type is not supported")

// Attachment media types the API reads.
const (
	MediaPDF  = "application/pdf"
	MediaJPEG = "image/jpeg"
	MediaPNG  = "image/png"
	MediaGIF  = "image/gif"
	MediaWebP = "image/webp"
)

// userContent is the one user turn: attachments first, then the prompt —
// the order the API documentation recommends for documents.
func userContent(req Request) ([]anthropic.ContentBlockParamUnion, error) {
	out := make([]anthropic.ContentBlockParamUnion, 0, len(req.Attachments)+1)
	for _, a := range req.Attachments {
		data := base64.StdEncoding.EncodeToString(a.Data)
		switch a.MediaType {
		case MediaPDF:
			out = append(out, anthropic.NewDocumentBlock(anthropic.Base64PDFSourceParam{Data: data}))
		case MediaJPEG, MediaPNG, MediaGIF, MediaWebP:
			out = append(out, anthropic.NewImageBlockBase64(a.MediaType, data))
		default:
			return nil, ErrBadAttachment
		}
	}
	return append(out, anthropic.NewTextBlock(req.Prompt)), nil
}

// Result is the model's JSON answer plus what it cost.
type Result struct {
	JSON         string  `json:"-"`
	Model        string  `json:"model"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	CostUSD      float64 `json:"costUsd"`
}

// DefaultHourlyLimit caps AI requests per person per rolling hour until an
// admin sets another: generous for a human clicking "suggest", tight enough
// that a stuck client or a script can't run up the bill. A full bot-guide
// test-suite run (41 questions) needs more, so the admin raises it on the
// AI screen.
const DefaultHourlyLimit = 30

// Bounds of the admin's hourly limit.
const (
	MinHourlyLimit = 1
	MaxHourlyLimit = 1000
)

// HourlyLimit is the cap in force: the admin's, else the default.
func (s *Service) HourlyLimit() int {
	if n := s.cfg.AIConfig().HourlyLimit; n >= MinHourlyLimit && n <= MaxHourlyLimit {
		return n
	}
	return DefaultHourlyLimit
}

// callTimeout bounds one call. The higher-effort models can think for a
// while on a long task; past this the person is better served by an error.
const callTimeout = 90 * time.Second

// UsageStore is where calls are logged and summarised; *UsageRepo in
// production.
type UsageStore interface {
	Insert(ctx context.Context, e UsageEntry) error
	Stats(ctx context.Context, now time.Time) (Stats, error)
}

// Service is the gateway. Safe for concurrent use.
type Service struct {
	cfg   ConfigStore
	usage UsageStore
	// call is the Anthropic round trip, swappable in tests.
	call func(ctx context.Context, key string, p anthropic.MessageNewParams) (*anthropic.Message, error)

	mu     sync.Mutex
	recent map[string][]time.Time
	now    func() time.Time
}

func NewService(cfg ConfigStore, usage UsageStore) *Service {
	return &Service{
		cfg:    cfg,
		usage:  usage,
		call:   callAnthropic,
		recent: map[string][]time.Time{},
		now:    time.Now,
	}
}

func callAnthropic(ctx context.Context, key string, p anthropic.MessageNewParams) (*anthropic.Message, error) {
	// A client per call: the key can be replaced from the admin screen at
	// any moment, and building a client is cheap next to the request.
	client := anthropic.NewClient(
		option.WithAPIKey(key),
		option.WithRequestTimeout(callTimeout),
		option.WithMaxRetries(1),
	)
	return client.Messages.New(ctx, p)
}

// Status is what any signed-in client needs to decide whether to offer AI.
type Status struct {
	Enabled      bool    `json:"enabled"`
	DefaultModel string  `json:"defaultModel"`
	Models       []Model `json:"models"`
}

// Ready reports whether a call could go out right now.
func (s *Service) Ready() bool {
	c := s.cfg.AIConfig()
	return c.Enabled && c.APIKey != ""
}

func (s *Service) Status() Status {
	return Status{Enabled: s.Ready(), DefaultModel: s.defaultModel(), Models: Models}
}

func (s *Service) defaultModel() string {
	if m := CurrentModel(s.cfg.AIConfig().DefaultModel); m != "" {
		if _, ok := FindModel(m); ok {
			return m
		}
	}
	return DefaultModel
}

// Generate runs one structured-output call and logs it.
func (s *Service) Generate(ctx context.Context, req Request) (Result, error) {
	return s.generate(ctx, req, false)
}

// generate is Generate with the on/off switch optionally skipped — the admin
// key check must work before the module is switched on.
func (s *Service) generate(ctx context.Context, req Request, ignoreSwitch bool) (Result, error) {
	c := s.cfg.AIConfig()
	if c.APIKey == "" || (!c.Enabled && !ignoreSwitch) {
		return Result{}, ErrDisabled
	}
	modelID := req.Model
	if modelID == "" {
		modelID = s.defaultModel()
	}
	model, ok := FindModel(modelID)
	if !ok {
		return Result{}, ErrUnknownModel
	}
	content, err := userContent(req)
	if err != nil {
		return Result{}, err
	}
	if !req.PreAllowed && !s.allow(req.Actor) {
		return Result{}, ErrRateLimited
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 16000
	}

	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(model.ID),
		MaxTokens: maxTokens,
		System:    []anthropic.TextBlockParam{{Text: req.System}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(content...),
		},
		// Form-filling from a short brief: medium effort is enough, and it
		// is pinned explicitly because the default differs per model.
		OutputConfig: anthropic.OutputConfigParam{
			Effort: anthropic.OutputConfigEffortMedium,
			Format: anthropic.JSONOutputFormatParam{Schema: req.Schema},
		},
	}

	started := s.now()
	msg, err := s.call(ctx, c.APIKey, params)
	entry := UsageEntry{
		At:         started.UTC(),
		Actor:      req.Actor,
		Feature:    req.Feature,
		Ref:        req.Ref,
		Model:      model.ID,
		DurationMs: s.now().Sub(started).Milliseconds(),
	}
	res, err := s.interpret(msg, err, model, &entry)
	// Logged on a detached context: a client that hung up mid-call still
	// spent the tokens.
	logCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if lerr := s.usage.Insert(logCtx, entry); lerr != nil {
		slog.Error("ai.usage_log_failed", "err", lerr)
	}
	return res, err
}

// stopReasonSchemaFailed is how the 5.6 models end an answer that never
// matched the schema: HTTP 200 with JSON that must not be used. The SDK has
// no constant for it yet.
const stopReasonSchemaFailed anthropic.StopReason = "schema_enforcement_failed"

// interpret turns the raw SDK outcome into a Result or one of our errors,
// filling the usage entry along the way.
func (s *Service) interpret(msg *anthropic.Message, err error, model Model, entry *UsageEntry) (Result, error) {
	if err != nil {
		code, mapped := classify(err)
		entry.Error = code
		slog.Warn("ai.call_failed", "model", model.ID, "code", code, "err", err)
		return Result{}, mapped
	}
	entry.InputTokens = msg.Usage.InputTokens + msg.Usage.CacheCreationInputTokens + msg.Usage.CacheReadInputTokens
	entry.OutputTokens = msg.Usage.OutputTokens
	entry.CostUSD = model.Cost(entry.InputTokens, entry.OutputTokens)

	switch msg.StopReason {
	case anthropic.StopReasonRefusal:
		entry.Error = "refused"
		return Result{}, ErrRefused
	case anthropic.StopReasonMaxTokens:
		entry.Error = "truncated"
		return Result{}, ErrTruncated
	case stopReasonSchemaFailed:
		entry.Error = "schema_failed"
		return Result{}, ErrTruncated
	}
	var text strings.Builder
	for _, block := range msg.Content {
		if b, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(b.Text)
		}
	}
	return Result{
		JSON:         text.String(),
		Model:        model.ID,
		InputTokens:  entry.InputTokens,
		OutputTokens: entry.OutputTokens,
		CostUSD:      entry.CostUSD,
	}, nil
}

// classify maps an SDK error to a stable log code and one of our errors.
func classify(err error) (string, error) {
	var apierr *anthropic.Error
	if errors.As(err, &apierr) {
		switch apierr.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return "bad_key", ErrBadKey
		case http.StatusTooManyRequests:
			return "upstream_rate_limited", ErrUpstream
		case http.StatusPaymentRequired:
			return "billing", ErrUpstream
		default:
			return fmt.Sprintf("upstream_%d", apierr.StatusCode), ErrUpstream
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", ErrUpstream
	}
	return "network", ErrUpstream
}

// allow applies the hourly limit with a sliding window.
func (s *Service) allow(actor string) bool {
	limit := s.HourlyLimit()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	cutoff := now.Add(-time.Hour)
	kept := s.recent[actor][:0]
	for _, t := range s.recent[actor] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		s.recent[actor] = kept
		return false
	}
	s.recent[actor] = append(kept, now)
	return true
}

// Key is the live API key for a caller that runs its own model loop (the
// bot-guide): set only while the module is on and a key is stored, so
// switching AI off on the admin screen stops every feature at once.
func (s *Service) Key() (string, bool) {
	c := s.cfg.AIConfig()
	if !c.Enabled || c.APIKey == "" {
		return "", false
	}
	return c.APIKey, true
}

// DefaultModel is the admin's pick (or the built-in default) — what a
// feature uses when it names none.
func (s *Service) DefaultModel() string { return s.defaultModel() }

// Allow spends one unit of actor's hourly allowance (HourlyLimit).
// A multi-call feature asks once per user request, not per model call.
func (s *Service) Allow(actor string) bool { return s.allow(actor) }

// RecordCall adds one feature request to the usage log behind the admin
// statistics, with its cost estimated from the allow-list prices. errCode
// is empty on success.
func (s *Service) RecordCall(ctx context.Context, feature, ref, actor, modelID string, inputTokens, outputTokens int64, dur time.Duration, errCode string) {
	e := UsageEntry{
		At: s.now().UTC(), Actor: actor, Feature: feature, Ref: ref, Model: modelID,
		InputTokens: inputTokens, OutputTokens: outputTokens,
		DurationMs: dur.Milliseconds(), Error: errCode,
	}
	if m, ok := FindModel(modelID); ok {
		e.CostUSD = m.Cost(inputTokens, outputTokens)
	}
	logCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.usage.Insert(logCtx, e); err != nil {
		slog.Error("ai.usage_log_failed", "feature", feature, "err", err)
	}
}
