// Package guide is the bot-guide «Мозок»: a transport-independent engine
// that answers an employee's question about processes, responsibility
// and materials by driving the knowledge-graph toolset (mcpserver.ToolSet)
// with a Claude model under the Мозок system instruction.
//
// The engine owns three things the surfaces (Telegram today, a web dialog
// later) must not re-implement: the pre-model rules (closed data per
// graph spec 6 §2 is refused with zero model calls), the tool loop over the same
// ToolSet the MCP endpoint serves, and the request registry
// (guide_requests) that graph spec 6 §5 allows for offline reporting only. The
// registry is never read while answering — the model sees the current
// session's turns and the tools' answers, nothing else.
package guide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mcpserver"
	"github.com/ruslan-hut/ops-core/api/internal/wikigraph"
)

// Settings is the runtime configuration the engine reads on every
// question — owned by the admin Integrations screen (app_settings), so a
// switch, key or model change applies to the next message without a
// restart or a deploy.
type Settings struct {
	Enabled bool
	APIKey  string
	// Prompt is the admin's override of the Мозок instruction; empty means
	// "use the shipped file".
	Prompt string
	Options
}

// SettingsFunc supplies the current settings (a cached atomic read).
type SettingsFunc func() Settings

// Meter is the AI module's accounting the guide answers to: one unit of
// the person's hourly allowance per question, and one usage-log row per
// question (all its model calls summed) in the admin statistics.
type Meter interface {
	Allow(actor string) bool
	RecordCall(ctx context.Context, feature, ref, actor, modelID string, inputTokens, outputTokens int64, dur time.Duration, errCode string)
}

// MeterFeature tags the guide's rows in the AI usage log.
const MeterFeature = "guide"

// Options tune the loop. Zero values fall back to the documented defaults
// so a half-filled settings document still runs.
type Options struct {
	// Model is the Claude model id. Default claude-opus-5-6.
	Model string
	// MaxTurns is how many user/assistant pairs of the session the model
	// sees. Default 12.
	MaxTurns int
	// MaxIterations caps the tool loop per question — each iteration is
	// one model call. Default 8.
	MaxIterations int
	// MaxTokens caps the model's output per call. Default 4096.
	MaxTokens int64
	// Timeout bounds one Ask end to end (model calls + tools). Default 90s.
	Timeout time.Duration
}

func (o Options) withDefaults() Options {
	if o.Model == "" {
		o.Model = "claude-opus-5-6"
	}
	if o.MaxTurns <= 0 {
		o.MaxTurns = 12
	}
	if o.MaxIterations <= 0 {
		o.MaxIterations = 8
	}
	if o.MaxTokens <= 0 {
		o.MaxTokens = 4096
	}
	if o.Timeout <= 0 {
		o.Timeout = 90 * time.Second
	}
	return o
}

// ClaimsFunc turns a stored user into the claims the tools authorise
// against — the same claims a login would mint, so whoami, work-task
// scope and graph writes behave exactly as over MCP.
type ClaimsFunc func(u auth.User) *httpx.Claims

// modelClient is the one SDK call the loop makes, behind an interface so
// the loop is testable with a scripted model.
type modelClient interface {
	New(ctx context.Context, params anthropic.MessageNewParams) (*anthropic.Message, error)
}

type sdkClient struct{ c anthropic.Client }

func (s sdkClient) New(ctx context.Context, p anthropic.MessageNewParams) (*anthropic.Message, error) {
	return s.c.Messages.New(ctx, p)
}

// Engine answers questions. Safe for concurrent use; one session at a time
// is serialised so two messages from the same chat cannot interleave.
type Engine struct {
	settings SettingsFunc
	tools    mcpserver.ToolSet
	claims   ClaimsFunc
	prompt   *promptFile
	repo     *Repo
	now      func() time.Time

	// newModel builds a client for a key; the last one is cached and
	// rebuilt only when the admin replaces the key.
	newModel  func(apiKey string) modelClient
	clientMu  sync.Mutex
	clientKey string
	client    modelClient

	meter Meter // nil: no limit, no usage rows (tests)

	// access decides who may use the guide at all (the knowledge-graph
	// section while it is in testing); nil lets everyone in.
	access func(c *httpx.Claims) bool

	locks sync.Map // session key → *sync.Mutex
}

// WithMeter wires the AI module's rate limit and usage log.
func (e *Engine) WithMeter(m Meter) *Engine {
	e.meter = m
	return e
}

// WithAccess restricts the guide to the callers the check admits. Set it
// before the engine serves.
func (e *Engine) WithAccess(f func(c *httpx.Claims) bool) *Engine {
	e.access = f
	return e
}

// Allowed reports whether the person may use the guide.
func (e *Engine) Allowed(u auth.User) bool {
	if e.access == nil {
		return true
	}
	return e.access(e.claims(u))
}

// New builds an engine. promptPath is the shipped Мозок instruction file
// (re-read when its mtime changes); an admin override in settings wins
// over it. Everything else (on/off, key, model, limits, prompt override)
// comes from settings on each question: disabled, keyless or without any
// instruction → the surfaces get a readable sentence.
func New(tools mcpserver.ToolSet, repo *Repo, claims ClaimsFunc, promptPath string, settings SettingsFunc) *Engine {
	return &Engine{
		settings: settings,
		tools:    tools,
		claims:   claims,
		prompt:   loadPrompt(promptPath),
		repo:     repo,
		now:      time.Now,
		newModel: func(key string) modelClient {
			return sdkClient{anthropic.NewClient(option.WithAPIKey(key), option.WithMaxRetries(2))}
		},
	}
}

// FilePrompt is the shipped instruction text ("" when the file is missing)
// — the admin screen shows it as the version an override replaces.
func (e *Engine) FilePrompt() string { return e.prompt.text() }

// Enabled reports the admin switch — the surfaces use it to answer /guide.
func (e *Engine) Enabled() bool { return e.settings().Enabled }

func (e *Engine) modelFor(key string) modelClient {
	e.clientMu.Lock()
	defer e.clientMu.Unlock()
	if e.client == nil || e.clientKey != key {
		e.client, e.clientKey = e.newModel(key), key
	}
	return e.client
}

// ErrNotConfigured — no API key; the engine exists so the surfaces can say
// "not available" instead of being wired to nil.
var ErrNotConfigured = errors.New("guide: anthropic api key not configured")

// ErrNoPrompt — neither an override nor the shipped file gives the Мозок
// instruction; running the model without it would answer with no rules.
var ErrNoPrompt = errors.New("guide: no instruction (prompt) available")

// Kinds of an answered request, for the registry and the stats.
const (
	KindDisabled    = "disabled"    // the admin switched the guide (or AI) off
	KindNoAccess    = "no_access"   // the person is not in the guide's access rule
	KindLimited     = "limited"     // the person's hourly AI allowance is spent
	KindAnswered    = "answered"    // the model answered from the tools
	KindClosed      = "closed"      // refused by the closed-data rule, no model call
	KindOutOfZone   = "out_of_zone" // refused by the out-of-zone rule, no model call
	KindUnavailable = "unavailable" // the index answered E-UNAVAILABLE
	KindRefused     = "refused"     // the model stopped with a refusal
	KindTruncated   = "truncated"   // the loop hit max iterations / max tokens
	KindError       = "error"       // transport or model error
)

// Answer is what a surface renders. Text is plain text with light
// Markdown (bold, links, lists) as the Мозок writes it.
type Answer struct {
	Text       string
	Kind       string
	ModelCalls int
	ToolCalls  int
	Duration   time.Duration
}

func (e *Engine) lock(key string) func() {
	v, _ := e.locks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// Active reports whether the session key has a running dialog.
func (e *Engine) Active(ctx context.Context, key string) bool {
	s, err := e.repo.Get(ctx, key)
	return err == nil && s.Active
}

// Start opens (or re-opens) the dialog for a session key. A re-open keeps
// the turns so the person continues where they stopped; Reset clears them.
func (e *Engine) Start(ctx context.Context, key string, u auth.User) error {
	return e.repo.Start(ctx, key, u, e.now())
}

// Stop closes the dialog; the next plain message goes back to the surface's
// own handling. Turns are kept for Start to resume.
func (e *Engine) Stop(ctx context.Context, key string) error {
	return e.repo.Stop(ctx, key, e.now())
}

// Reset drops the turns of a session and keeps it active.
func (e *Engine) Reset(ctx context.Context, key string) error {
	return e.repo.Reset(ctx, key, e.now())
}

// Ask answers one question inside a session. The returned text is always
// something a person can read — refusals and outages are sentences, not
// errors — so a surface renders it as-is; the error is only for a surface
// that wants to log the failure class.
func (e *Engine) Ask(ctx context.Context, u auth.User, key, text string) (Answer, error) {
	unlock := e.lock(key)
	defer unlock()

	set := e.settings()
	opt := set.Options.withDefaults()
	if !set.Enabled {
		// Not logged: nothing was asked of the guide, the switch is off.
		return Answer{Text: disabledReply, Kind: KindDisabled}, nil
	}
	if !e.Allowed(u) {
		// Not logged either: the person is outside the guide's audience.
		return Answer{Text: noAccessReply, Kind: KindNoAccess}, nil
	}

	ctx, cancel := context.WithTimeout(ctx, opt.Timeout)
	defer cancel()

	started := e.now()
	text = strings.TrimSpace(text)
	req := Request{SessionKey: key, UserID: u.ID, Email: u.Email, Question: text, At: started, Model: opt.Model}

	finish := func(a Answer, err error) (Answer, error) {
		a.Duration = e.now().Sub(started)
		req.Answer = a.Text
		req.Kind = a.Kind
		req.ModelCalls = a.ModelCalls
		req.ToolCalls = a.ToolCalls
		req.DurationMS = a.Duration.Milliseconds()
		if err != nil {
			req.Error = err.Error()
		}
		if e.repo != nil {
			if lerr := e.repo.LogRequest(context.WithoutCancel(ctx), req); lerr != nil {
				slog.Warn("guide.log", "err", lerr)
			}
		}
		slog.Info("guide.ask", "email", u.Email, "kind", a.Kind, "model_calls", a.ModelCalls,
			"tool_calls", a.ToolCalls, "ms", a.Duration.Milliseconds())
		return a, err
	}

	// Rules before the model: graph spec 6 §2 is a hard rule and a refusal that
	// needs no inference; the out-of-zone stems are the obvious HR topics
	// the Мозок §8.1 names. Everything else goes to the model.
	if cat := closedCategory(text); cat != "" {
		a := Answer{Text: closedRefusal(cat), Kind: KindClosed}
		e.appendTurns(ctx, key, text, a.Text, opt.MaxTurns)
		return finish(a, nil)
	}
	if outOfZone(text) {
		a := Answer{Text: outOfZoneReply, Kind: KindOutOfZone}
		e.appendTurns(ctx, key, text, a.Text, opt.MaxTurns)
		return finish(a, nil)
	}
	if set.APIKey == "" {
		return finish(Answer{Text: notConfiguredReply, Kind: KindError}, ErrNotConfigured)
	}
	prompt := set.Prompt
	if strings.TrimSpace(prompt) == "" {
		prompt = e.prompt.text()
	}
	if strings.TrimSpace(prompt) == "" {
		return finish(Answer{Text: noPromptReply, Kind: KindError}, ErrNoPrompt)
	}
	if e.meter != nil && !e.meter.Allow(u.Email) {
		return finish(Answer{Text: limitedReply, Kind: KindLimited}, nil)
	}
	model := e.modelFor(set.APIKey)

	var sess Session
	if e.repo != nil {
		s, err := e.repo.Get(ctx, key)
		if err != nil && !errors.Is(err, ErrNoSession) {
			return finish(Answer{Text: errorReply, Kind: KindError}, err)
		}
		sess = s
	}

	// The tools run as the asking user; a closed document's content read
	// through them is journaled as the guide's (G107).
	cctx := documents.WithReadVia(httpx.WithClaims(ctx, e.claims(u)), documents.ViaGuide)
	a, err := e.run(cctx, model, prompt, opt, u, sess, text, &req)
	if e.meter != nil {
		code := ""
		if a.Kind != KindAnswered {
			code = a.Kind
		}
		e.meter.RecordCall(ctx, MeterFeature, key, u.Email, opt.Model,
			req.InputTokens, req.OutputTokens, e.now().Sub(started), code)
	}
	if a.Text != "" && a.Kind != KindError {
		e.appendTurns(ctx, key, text, a.Text, opt.MaxTurns)
	}
	return finish(a, err)
}

func (e *Engine) appendTurns(ctx context.Context, key, q, a string, maxTurns int) {
	if e.repo == nil {
		return
	}
	if err := e.repo.AppendTurns(ctx, key, e.now(), q, a, maxTurns); err != nil {
		slog.Warn("guide.session.append", "err", err)
	}
}

// Canned replies. Ukrainian, as the Мозок answers (§4). They are the only
// sentences this package writes itself; everything else is the model's.
const (
	disabledReply      = "Бот-гід вимкнений адміністратором. /stop — вийти з режиму гіда."
	noAccessReply      = "Бот-гід зараз у тестуванні й відкритий не всім. Доступ дає адміністратор."
	limitedReply       = "Ліміт запитів до AI на цю годину вичерпано. Спробуйте трохи пізніше."
	outOfZoneReply     = "Це поза моєю зоною — я про процеси, відповідальність і матеріали. З кадрових питань — до HR."
	noPromptReply      = "Бот-гід не налаштований: не задано інструкцію. Адміністратор задає її в розділі «Інтеграції»."
	notConfiguredReply = "Бот-гід ще не підключений: немає ключа моделі. Адміністратор задає його в розділі «AI-асистент»."
	unavailableReply   = "Індекс графа зараз недоступний, тому відповісти не можу — відповідь з пам'яті була б вигадкою. Повідомте адміністратора."
	errorReply         = "Сервіс відповіді тимчасово недоступний. Спробуйте за хвилину."
	refusedReply       = "На це питання я не відповідаю."
	truncatedReply     = "Не вдалося зібрати повну відповідь за відведений час. Звузьте питання — наприклад, назвіть процес або документ."
)

// run is the model loop: system = Мозок + a runtime note, tools = the
// ToolSet, history = the session's turns. Tool results go back as one
// user turn; E-UNAVAILABLE stops the loop (the Мозок must report the
// outage, never answer from memory).
func (e *Engine) run(ctx context.Context, model modelClient, prompt string, opt Options, u auth.User, sess Session, text string, req *Request) (Answer, error) {
	msgs := make([]anthropic.MessageParam, 0, len(sess.Turns)+1)
	for _, t := range sess.Turns {
		if t.Role == RoleAssistant {
			msgs = append(msgs, anthropic.NewAssistantMessage(anthropic.NewTextBlock(t.Text)))
		} else {
			msgs = append(msgs, anthropic.NewUserMessage(anthropic.NewTextBlock(t.Text)))
		}
	}
	msgs = append(msgs, anthropic.NewUserMessage(anthropic.NewTextBlock(text)))

	// The Мозок text is the cache breakpoint: tools + the instruction are
	// identical across every question, the runtime note is not.
	system := []anthropic.TextBlockParam{
		{Text: prompt, CacheControl: anthropic.NewCacheControlEphemeralParam()},
		{Text: runtimeNote(e.now())},
	}
	tools := toolParams(e.tools.Definitions())

	var a Answer
	var parts []string
	for i := 0; i < opt.MaxIterations; i++ {
		resp, err := model.New(ctx, anthropic.MessageNewParams{
			Model:     opt.Model,
			MaxTokens: opt.MaxTokens,
			System:    system,
			Messages:  msgs,
			Tools:     tools,
		})
		a.ModelCalls++
		if err != nil {
			a.Text, a.Kind = errorReply, KindError
			return a, fmt.Errorf("model: %w", err)
		}
		req.InputTokens += resp.Usage.InputTokens + resp.Usage.CacheReadInputTokens + resp.Usage.CacheCreationInputTokens
		req.OutputTokens += resp.Usage.OutputTokens
		msgs = append(msgs, resp.ToParam())

		var results []anthropic.ContentBlockParamUnion
		for _, block := range resp.Content {
			switch v := block.AsAny().(type) {
			case anthropic.TextBlock:
				if s := strings.TrimSpace(v.Text); s != "" {
					parts = append(parts, s)
				}
			case anthropic.ToolUseBlock:
				a.ToolCalls++
				raw := v.JSON.Input.Raw()
				env := e.tools.Call(ctx, v.Name, json.RawMessage(raw))
				req.Tools = append(req.Tools, ToolCall{Name: v.Name, Args: shortArgs(raw), Code: env.Error})
				if env.Error == wikigraph.ErrUnavailable {
					a.Text, a.Kind = unavailableReply, KindUnavailable
					return a, nil
				}
				body, merr := json.Marshal(env)
				if merr != nil {
					body = []byte(`{"error":"E-BAD-INPUT","hint":"could not encode the tool result"}`)
				}
				results = append(results, anthropic.NewToolResultBlock(v.ID, string(body), false))
			}
		}

		switch resp.StopReason {
		case anthropic.StopReasonToolUse:
			if len(results) == 0 {
				a.Text, a.Kind = errorReply, KindError
				return a, errors.New("model: tool_use stop without tool_use blocks")
			}
			// The text the model wrote before calling tools is its own
			// narration, not the answer — only the final turn counts.
			parts = parts[:0]
			msgs = append(msgs, anthropic.NewUserMessage(results...))
			continue
		case anthropic.StopReasonRefusal:
			a.Text, a.Kind = refusedReply, KindRefused
			return a, nil
		case anthropic.StopReasonMaxTokens:
			a.Kind = KindTruncated
			a.Text = strings.TrimSpace(strings.Join(parts, "\n\n"))
			if a.Text == "" {
				a.Text = truncatedReply
			}
			return a, nil
		default:
			a.Kind = KindAnswered
			a.Text = strings.TrimSpace(strings.Join(parts, "\n\n"))
			if a.Text == "" {
				a.Text, a.Kind = truncatedReply, KindTruncated
			}
			return a, nil
		}
	}
	a.Text, a.Kind = truncatedReply, KindTruncated
	return a, nil
}

// runtimeNote is the second system block: what the Мозок cannot know from
// its instruction — today's date. It deliberately says nothing about who is
// asking: the account only authorises the tools (claims), and the guide
// never works out the person behind it (test T-41, Мозок §7.2) — no name,
// no email, no whoami. A position or a person's tasks are given when the
// question names them.
func runtimeNote(now time.Time) string {
	return fmt.Sprintf("Сьогодні %s. "+
		"Ти не знаєш, хто з тобою говорить, і не визначаєш цього сам: ні за обліковим записом, ні за попередніми питаннями, ні за словами на кшталт «я маркетолог». "+
		"На питання про «я / мій / мої / моя посада» без названої посади чи людини відповідай: «Я не знаю, хто ти. Назви посаду — і я дам зріз по ній.» — і не викликай інструментів. "+
		"Задачі посади чи людини давай лише тоді, коли посаду чи людину названо в розмові явно. "+
		"Інструменти — єдине джерело фактів; у відповіді не згадуй назви інструментів і не показуй сирі ключі (PC…, DC…), якщо людина їх не просила. "+
		"Посилання давай дослівно з відповіді інструмента.",
		now.Format("02.01.2006"))
}

// toolParams converts the ToolSet's jsonschema definitions into the API's
// tool shape: properties + required out of the generated schema.
func toolParams(defs []mcpserver.ToolDef) []anthropic.ToolUnionParam {
	out := make([]anthropic.ToolUnionParam, 0, len(defs))
	for _, d := range defs {
		props := map[string]any{}
		var required []string
		if d.InputSchema != nil {
			if raw, err := json.Marshal(d.InputSchema); err == nil {
				var m struct {
					Properties map[string]any `json:"properties"`
					Required   []string       `json:"required"`
				}
				if json.Unmarshal(raw, &m) == nil {
					if m.Properties != nil {
						props = m.Properties
					}
					required = m.Required
				}
			}
		}
		t := anthropic.ToolParam{
			Name:        d.Name,
			Description: anthropic.String(d.Description),
			InputSchema: anthropic.ToolInputSchemaParam{Properties: props, Required: required},
		}
		out = append(out, anthropic.ToolUnionParam{OfTool: &t})
	}
	return out
}

func shortArgs(raw string) string {
	const max = 200
	raw = strings.TrimSpace(raw)
	if len(raw) > max {
		return raw[:max] + "…"
	}
	return raw
}
