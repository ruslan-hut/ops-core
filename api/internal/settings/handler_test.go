package settings

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/mailer"
)

func TestGuideViewUsesTheAIKeyWithoutShowingIt(t *testing.T) {
	key := "sk-ant-api03-SECRETSECRETSECRET-wxyz"
	v := toView(Settings{AIEnabled: true, AIAPIKey: key, Guide: Guide{Enabled: true}})
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "SECRET") {
		t.Fatalf("key leaked: %s", b)
	}
	if !v.Guide.AIReady || len(v.Guide.Models) == 0 {
		t.Fatalf("view: %+v", v.Guide)
	}
	// Unset limits read as the engine defaults; an unset model follows AI.
	if v.Guide.Model != "" || v.Guide.MaxTurns != DefaultGuideMaxTurns ||
		v.Guide.MaxIterations != DefaultGuideMaxIterations || v.Guide.TimeoutSec != DefaultGuideTimeoutSec {
		t.Fatalf("defaults: %+v", v.Guide)
	}
	if m := toView(Settings{Guide: Guide{Model: "claude-opus-5-5"}}).Guide.Model; m != "claude-opus-5-6" {
		t.Fatalf("a superseded pick must read as its successor, got %q", m)
	}
	if toView(Settings{AIAPIKey: key}).Guide.AIReady {
		t.Fatal("AI switched off must read as not ready")
	}
}

func TestGuidePatchValidation(t *testing.T) {
	ptr := func(i int) *int { return &i }
	str := func(s string) *string { return &s }
	cases := []struct {
		in   guidePatchIn
		want string
	}{
		{guidePatchIn{Model: str(" claude-opus-5-6 ")}, ""},
		{guidePatchIn{Model: str("")}, ""},
		{guidePatchIn{Model: str("claude-unknown-9")}, "model"},
		{guidePatchIn{MaxTurns: ptr(0)}, "maxTurns"},
		{guidePatchIn{MaxIterations: ptr(21)}, "maxIterations"},
		{guidePatchIn{TimeoutSec: ptr(5)}, "timeoutSec"},
		{guidePatchIn{MaxTurns: ptr(12), MaxIterations: ptr(8), TimeoutSec: ptr(90)}, ""},
	}
	for i, c := range cases {
		if got := c.in.validate(); got != c.want {
			t.Errorf("case %d: got %q want %q", i, got, c.want)
		}
	}
	m := guidePatchIn{Model: str(" claude-sonnet-5-6 ")}
	m.validate()
	if *m.Model != "claude-sonnet-5-6" {
		t.Fatalf("model not trimmed: %q", *m.Model)
	}
}

func TestTelegramOverrides(t *testing.T) {
	on, off := true, false
	nine, seven := 9, 7
	tests := []struct {
		name             string
		stored           Telegram
		patch            telegramPatchIn
		wantPush         bool
		wantFrom, wantTo int
		wantCustom       bool
	}{
		{"nothing stored follows the configuration", Telegram{}, telegramPatchIn{}, true, 21, 8, false},
		{"one field overrides, the rest follow", Telegram{}, telegramPatchIn{QuietFrom: &nine}, true, 9, 8, true},
		{"a patch keeps earlier overrides", Telegram{MentionPush: &off}, telegramPatchIn{QuietTo: &seven}, false, 21, 7, true},
		{"reset returns to the configuration, then applies the rest", Telegram{MentionPush: &off, QuietFrom: &nine}, telegramPatchIn{Reset: true, MentionPush: &on}, true, 21, 8, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.patch.apply(tt.stored)
			push, from, to := got.Resolve(true, 21, 8)
			if push != tt.wantPush || from != tt.wantFrom || to != tt.wantTo || got.Custom() != tt.wantCustom {
				t.Errorf("got (%v, %d, %d, custom %v), want (%v, %d, %d, custom %v)",
					push, from, to, got.Custom(), tt.wantPush, tt.wantFrom, tt.wantTo, tt.wantCustom)
			}
		})
	}
	bad := 24
	if f := (&telegramPatchIn{QuietTo: &bad}).validate(); f != "quietTo" {
		t.Errorf("hour 24 accepted: %q", f)
	}
}

func TestMCPOverrides(t *testing.T) {
	on, off := true, false
	defaults := MCPGroups{WorkTasks: true, Materials: false}
	stored := (&mcpPatchIn{Materials: &on, WorkTasks: &off}).apply(MCP{})
	got := stored.Resolve(defaults)
	if got.WorkTasks || !got.Materials || got.GraphWrite || !stored.Custom() {
		t.Fatalf("override = %+v (custom %v)", got, stored.Custom())
	}
	kept := (&mcpPatchIn{GraphWrite: &on}).apply(stored).Resolve(defaults)
	if !kept.GraphWrite || !kept.Materials {
		t.Fatalf("a patch lost earlier overrides: %+v", kept)
	}
	reset := (&mcpPatchIn{Reset: true}).apply(stored)
	if reset.Custom() || reset.Resolve(defaults) != defaults {
		t.Fatalf("reset = %+v", reset)
	}
}

func TestMailOverrides(t *testing.T) {
	on := true
	sender := "  ops@x  "
	defaults := mailer.Config{Enabled: false, APIKey: "yaml-key", SenderEmail: "yaml@x"}
	m := (&mailPatchIn{Enabled: &on, SenderEmail: &sender}).apply(Mail{})
	eff := m.Resolve(defaults)
	if !eff.Enabled || eff.SenderEmail != "ops@x" || eff.APIKey != "yaml-key" || !m.Custom() {
		t.Fatalf("override = %+v", eff)
	}
	m.APIKey = "portal-key"
	if got := m.Resolve(defaults).APIKey; got != "portal-key" {
		t.Fatalf("portal key not used: %q", got)
	}
	if reset := (&mailPatchIn{Reset: true}).apply(m); reset.Custom() {
		t.Fatalf("reset kept overrides: %+v", reset)
	}

	tests := []struct {
		name string
		cfg  mailer.Config
		want string
	}{
		{"on with key and sender", mailer.Config{Enabled: true, APIKey: "k", SenderEmail: "a@b"}, ""},
		{"on with key, no sender", mailer.Config{Enabled: true, APIKey: "k"}, "senderEmail"},
		{"off: a missing sender is fine", mailer.Config{APIKey: "k"}, ""},
		{"not an address", mailer.Config{SenderEmail: "ops"}, "senderEmail"},
		{"bad reply-to", mailer.Config{ReplyTo: "nobody"}, "replyTo"},
	}
	for _, tt := range tests {
		if got := mailInvalid(tt.cfg); got != tt.want {
			t.Errorf("%s: mailInvalid = %q, want %q", tt.name, got, tt.want)
		}
	}
}
