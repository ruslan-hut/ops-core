package guide

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mcpserver"
	"github.com/ruslan-hut/ops-core/api/internal/wikigraph"
)

// scriptedModel answers one scripted Message per call, in order.
type scriptedModel struct {
	calls  int
	script []*anthropic.Message
	seen   []anthropic.MessageNewParams
}

func (m *scriptedModel) New(_ context.Context, p anthropic.MessageNewParams) (*anthropic.Message, error) {
	m.seen = append(m.seen, p)
	if m.calls >= len(m.script) {
		return nil, context.DeadlineExceeded
	}
	r := m.script[m.calls]
	m.calls++
	return r, nil
}

// message builds a response from raw JSON — the SDK's union types are
// easiest to populate the way the wire does it.
func message(t *testing.T, stop string, blocks ...string) *anthropic.Message {
	t.Helper()
	raw := `{"id":"msg_1","type":"message","role":"assistant","model":"m","stop_reason":"` + stop + `","content":[` + strings.Join(blocks, ",") + `],"usage":{"input_tokens":10,"output_tokens":5}}`
	var m anthropic.Message
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("message: %v", err)
	}
	return &m
}

func textBlock(s string) string {
	b, _ := json.Marshal(s)
	return `{"type":"text","text":` + string(b) + `}`
}

func toolUse(id, name, input string) string {
	return `{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":` + input + `}`
}

// fakeTools records calls and answers from a table.
type fakeTools struct {
	calls   []string
	answers map[string]mcpserver.Envelope
}

func (f *fakeTools) Definitions() []mcpserver.ToolDef {
	return []mcpserver.ToolDef{{Name: "find", Description: "find"}, {Name: "get_process", Description: "process"}}
}

func (f *fakeTools) Call(ctx context.Context, name string, args json.RawMessage) mcpserver.Envelope {
	f.calls = append(f.calls, name+string(args))
	if c, ok := httpx.FromContext(ctx); !ok || c.Email == "" {
		e := mcpserver.Envelope{}
		e.Fail(mcpserver.ErrForbidden, "no claims")
		return e
	}
	if e, ok := f.answers[name]; ok {
		return e
	}
	return mcpserver.Envelope{Key: name, Type: wikigraph.TypeQuery, List: []map[string]any{}}
}

func newTestEngine(t *testing.T, model modelClient, tools mcpserver.ToolSet) *Engine {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "brain.md")
	if err := os.WriteFile(path, []byte("# МОЗОК\nвідповідай українською"), 0o600); err != nil {
		t.Fatal(err)
	}
	set := Settings{Enabled: true, APIKey: "sk-test", Options: Options{MaxIterations: 3}}
	e := New(tools, nil, func(u auth.User) *httpx.Claims {
		return &httpx.Claims{UserID: u.ID, Email: u.Email, Name: u.Name}
	}, path, func() Settings { return set })
	e.newModel = func(string) modelClient { return model }
	e.now = func() time.Time { return time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC) }
	return e
}

var tester = auth.User{ID: "u1", Email: "ann@opscore.local", Name: "Ann"}

func TestClosedDataNeedsNoModelCall(t *testing.T) {
	m := &scriptedModel{}
	e := newTestEngine(t, m, &fakeTools{})
	a, err := e.Ask(context.Background(), tester, "tg:1", "Яка собівартість гель-лаку DARK?")
	if err != nil {
		t.Fatal(err)
	}
	if a.Kind != KindClosed || m.calls != 0 {
		t.Fatalf("want closed with zero model calls, got %s / %d", a.Kind, m.calls)
	}
	if !strings.Contains(a.Text, "закриті") {
		t.Fatalf("refusal text: %q", a.Text)
	}
	// A legitimate question that merely mentions purchasing is not closed.
	if closedCategory("хто відповідає за закупівлі упаковки") != "" {
		t.Fatal("responsibility question must not be refused")
	}
}

func TestNotConfiguredAnswersASentence(t *testing.T) {
	e := newTestEngine(t, nil, &fakeTools{})
	e.settings = func() Settings { return Settings{Enabled: true} }
	a, err := e.Ask(context.Background(), tester, "tg:1", "хто веде процес Ивенты?")
	if err == nil || a.Kind != KindError || a.Text == "" {
		t.Fatalf("want ErrNotConfigured with a readable text, got %v / %+v", err, a)
	}
}

func TestToolLoopFeedsResultsBackAsTheCaller(t *testing.T) {
	tools := &fakeTools{answers: map[string]mcpserver.Envelope{
		"get_process": {Key: "PC1", Type: wikigraph.TypeProcess, Name: "Ивенты", Numbers: map[string]int{"tasks": 245}},
	}}
	m := &scriptedModel{script: []*anthropic.Message{
		message(t, "tool_use", textBlock("шукаю"), toolUse("tu1", "find", `{"query":"Ивенты"}`)),
		message(t, "tool_use", toolUse("tu2", "get_process", `{"id":"PC1"}`)),
		message(t, "end_turn", textBlock("Процес «Ивенты»: 245 задач.")),
	}}
	e := newTestEngine(t, m, tools)
	a, err := e.Ask(context.Background(), tester, "tg:1", "скільки задач в процесі Ивенты?")
	if err != nil {
		t.Fatal(err)
	}
	if a.Kind != KindAnswered || a.ModelCalls != 3 || a.ToolCalls != 2 {
		t.Fatalf("got %+v", a)
	}
	if a.Text != "Процес «Ивенты»: 245 задач." {
		t.Fatalf("narration leaked into the answer: %q", a.Text)
	}
	if len(tools.calls) != 2 || !strings.HasPrefix(tools.calls[1], "get_process") {
		t.Fatalf("tool calls: %v", tools.calls)
	}
	// The second request carries the tool result as a user turn; the
	// system prompt is cached and carries the runtime note.
	second := m.seen[1]
	if len(second.Messages) != 3 {
		t.Fatalf("history length %d", len(second.Messages))
	}
	if len(second.System) != 2 || !strings.Contains(second.System[1].Text, "05.11.2026") {
		t.Fatalf("system blocks: %+v", second.System)
	}
	if len(second.Tools) != 2 || second.Tools[0].OfTool.Name != "find" {
		t.Fatalf("tools: %+v", second.Tools)
	}
}

func TestUnavailableIndexStopsTheLoop(t *testing.T) {
	unavailable := mcpserver.Envelope{}
	unavailable.Fail(mcpserver.ErrUnavailable, "no index")
	tools := &fakeTools{answers: map[string]mcpserver.Envelope{"find": unavailable}}
	m := &scriptedModel{script: []*anthropic.Message{
		message(t, "tool_use", toolUse("tu1", "find", `{"query":"x"}`)),
		message(t, "end_turn", textBlock("з пам'яті: 100 задач")),
	}}
	e := newTestEngine(t, m, tools)
	a, _ := e.Ask(context.Background(), tester, "tg:1", "скільки задач?")
	if a.Kind != KindUnavailable || m.calls != 1 {
		t.Fatalf("want unavailable after one call, got %+v calls=%d", a, m.calls)
	}
	if strings.Contains(a.Text, "100") {
		t.Fatal("answered from memory")
	}
}

func TestMaxIterationsTruncates(t *testing.T) {
	loop := message(t, "tool_use", toolUse("tu", "find", `{"query":"x"}`))
	m := &scriptedModel{script: []*anthropic.Message{loop, loop, loop, loop}}
	e := newTestEngine(t, m, &fakeTools{})
	a, _ := e.Ask(context.Background(), tester, "tg:1", "де документ?")
	if a.Kind != KindTruncated || m.calls != 3 {
		t.Fatalf("got %+v calls=%d", a, m.calls)
	}
}

func TestToolParamsCarrySchema(t *testing.T) {
	defs := mcpserver.NewTools(nil, "https://ops.test").Definitions()
	params := toolParams(defs)
	if len(params) != len(defs) {
		t.Fatalf("%d params for %d defs", len(params), len(defs))
	}
	var find *anthropic.ToolParam
	for _, p := range params {
		if p.OfTool != nil && p.OfTool.Name == "graph_find" {
			find = p.OfTool
		}
	}
	if find == nil {
		t.Fatal("graph_find missing")
	}
	props, ok := find.InputSchema.Properties.(map[string]any)
	if !ok || props["query"] == nil {
		t.Fatalf("graph_find schema: %+v", find.InputSchema)
	}
	if len(find.InputSchema.Required) == 0 || find.InputSchema.Required[0] != "query" {
		t.Fatalf("required: %v", find.InputSchema.Required)
	}
}

func TestDisabledAnswersWithoutAnything(t *testing.T) {
	m := &scriptedModel{}
	e := newTestEngine(t, m, &fakeTools{})
	e.settings = func() Settings { return Settings{Enabled: false, APIKey: "sk-test"} }
	a, err := e.Ask(context.Background(), tester, "tg:1", "Яка собівартість?")
	if err != nil || a.Kind != KindDisabled || m.calls != 0 || e.Enabled() {
		t.Fatalf("got %+v err=%v calls=%d", a, err, m.calls)
	}
}

func TestKeyChangeRebuildsClient(t *testing.T) {
	e := newTestEngine(t, &scriptedModel{}, &fakeTools{})
	built := 0
	e.newModel = func(string) modelClient { built++; return &scriptedModel{} }
	e.modelFor("k1")
	e.modelFor("k1")
	e.modelFor("k2")
	if built != 2 {
		t.Fatalf("built %d clients, want 2", built)
	}
}

func TestPromptOverrideWinsOverFile(t *testing.T) {
	m := &scriptedModel{script: []*anthropic.Message{message(t, "end_turn", textBlock("ok"))}}
	e := newTestEngine(t, m, &fakeTools{})
	e.settings = func() Settings {
		return Settings{Enabled: true, APIKey: "sk-test", Prompt: "# ПЕРЕВИЗНАЧЕНО"}
	}
	if _, err := e.Ask(context.Background(), tester, "tg:1", "де регламент?"); err != nil {
		t.Fatal(err)
	}
	if got := m.seen[0].System[0].Text; got != "# ПЕРЕВИЗНАЧЕНО" {
		t.Fatalf("system prompt = %q", got)
	}
	if !strings.Contains(e.FilePrompt(), "МОЗОК") {
		t.Fatalf("file prompt lost: %q", e.FilePrompt())
	}
}

func TestNoPromptAnywhereRefusesToRun(t *testing.T) {
	m := &scriptedModel{}
	e := New(&fakeTools{}, nil, func(u auth.User) *httpx.Claims { return &httpx.Claims{Email: u.Email} },
		filepath.Join(t.TempDir(), "missing.md"),
		func() Settings { return Settings{Enabled: true, APIKey: "sk-test"} })
	e.newModel = func(string) modelClient { return m }
	a, err := e.Ask(context.Background(), tester, "tg:1", "де регламент?")
	if err != ErrNoPrompt || m.calls != 0 || a.Text == "" {
		t.Fatalf("got %+v err=%v calls=%d", a, err, m.calls)
	}
}

type fakeMeter struct {
	allow    bool
	recorded []string
}

func (m *fakeMeter) Allow(string) bool { return m.allow }
func (m *fakeMeter) RecordCall(_ context.Context, feature, _, actor, model string, in, out int64, _ time.Duration, code string) {
	m.recorded = append(m.recorded, feature+"|"+actor+"|"+model+"|"+code)
}

func TestMeterLimitsAndRecords(t *testing.T) {
	m := &scriptedModel{script: []*anthropic.Message{message(t, "end_turn", textBlock("ok"))}}
	e := newTestEngine(t, m, &fakeTools{})
	meter := &fakeMeter{allow: false}
	e.WithMeter(meter)
	a, _ := e.Ask(context.Background(), tester, "tg:1", "де регламент?")
	if a.Kind != KindLimited || m.calls != 0 {
		t.Fatalf("limit: %+v calls=%d", a, m.calls)
	}
	meter.allow = true
	if a, _ := e.Ask(context.Background(), tester, "tg:1", "де регламент?"); a.Kind != KindAnswered {
		t.Fatalf("answer: %+v", a)
	}
	if len(meter.recorded) != 1 || meter.recorded[0] != "guide|ann@opscore.local|claude-opus-5-6|" {
		t.Fatalf("recorded: %v", meter.recorded)
	}
}

func TestOutsideTheAccessRuleAnswersWithoutAnything(t *testing.T) {
	m := &scriptedModel{}
	e := newTestEngine(t, m, &fakeTools{})
	e.WithAccess(func(c *httpx.Claims) bool { return c.Email == "dev@opscore.local" })
	if e.Allowed(tester) || !e.Allowed(auth.User{ID: "u2", Email: "dev@opscore.local"}) {
		t.Fatal("access check not applied")
	}
	a, err := e.Ask(context.Background(), tester, "web:x", "хто веде процес Ивенты?")
	if err != nil || a.Kind != KindNoAccess || m.calls != 0 || a.Text == "" {
		t.Fatalf("got %+v err=%v calls=%d", a, err, m.calls)
	}
}

// T-41: the guide does not work out who is asking. The account authorises
// the tools, but nothing that names the person reaches the model, and the
// note tells it to ask for a position instead of identifying anyone.
func TestTheModelIsNotToldWhoIsAsking(t *testing.T) {
	m := &scriptedModel{script: []*anthropic.Message{
		message(t, "end_turn", textBlock("Я не знаю, хто ти. Назви посаду — і я дам зріз по ній.")),
	}}
	e := newTestEngine(t, m, &fakeTools{})
	a, err := e.Ask(context.Background(), tester, "web:t41", "За що відповідаю я?")
	if err != nil || a.Kind != KindAnswered || a.ToolCalls != 0 {
		t.Fatalf("got %+v err=%v", a, err)
	}
	for _, b := range m.seen[0].System {
		if strings.Contains(b.Text, tester.Email) || strings.Contains(b.Text, tester.Name) || strings.Contains(b.Text, "whoami") {
			t.Fatalf("system prompt identifies the asker: %q", b.Text)
		}
	}
	note := m.seen[0].System[1].Text
	for _, want := range []string{"не знаєш, хто з тобою говорить", "Назви посаду — і я дам зріз по ній"} {
		if !strings.Contains(note, want) {
			t.Fatalf("runtime note lacks %q: %q", want, note)
		}
	}
}
