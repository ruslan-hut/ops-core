package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/config"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mailer"
	"github.com/ruslan-hut/ops-core/api/internal/oauth"
	"github.com/ruslan-hut/ops-core/api/internal/tg"
)

type fakeBot struct{ st tg.Status }

func (f fakeBot) Status(time.Time) tg.Status { return f.st }

type fakeMail bool

func (f fakeMail) Enabled() bool { return bool(f) }

func (f fakeMail) Send(context.Context, mailer.Message) error { return nil }

// sentMail records what TestMail sent and can fail.
type sentMail struct {
	on   bool
	err  error
	sent []mailer.Message
}

func (m *sentMail) Enabled() bool { return m.on }
func (m *sentMail) Send(_ context.Context, msg mailer.Message) error {
	m.sent = append(m.sent, msg)
	return m.err
}

type fakeClients struct {
	n   int
	err error
}

func (f fakeClients) List(context.Context) ([]oauth.Client, error) {
	return make([]oauth.Client, f.n), f.err
}

func TestSystem(t *testing.T) {
	cfg := &config.Config{}
	cfg.Mailer.Provider = "brevo"
	cfg.Mailer.SenderEmail = "ops@example.com"
	cfg.MCP.Enabled = true
	cfg.PublicURL = "https://ops.example.com/"
	cfg.MCP.WorkTasksWrite = true // ignored without WorkTasks
	cfg.MCP.Materials = true
	cfg.MCP.MaterialsWrite = true
	cfg.Telegram.QuietFrom, cfg.Telegram.QuietTo = 21, 8

	tests := []struct {
		name        string
		mail        bool
		clients     fakeClients
		wantSender  string
		wantClients *int
	}{
		{"mail on, clients read", true, fakeClients{n: 3}, "ops@example.com", ptr(3)},
		{"mail off still names the configured sender", false, fakeClients{n: 0}, "ops@example.com", ptr(0)},
		{"count failure leaves the count out", true, fakeClients{err: errors.New("down")}, "ops@example.com", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(cfg, fakeBot{tg.Status{Enabled: true, Username: "ops_bot"}}, fakeMail(tt.mail), tt.clients)
			got := h.system(context.Background())
			if got.Mail.Enabled != tt.mail || got.Mail.Sender != tt.wantSender {
				t.Errorf("mail = %+v", got.Mail)
			}
			if (got.MCP.OAuthClients == nil) != (tt.wantClients == nil) ||
				(tt.wantClients != nil && *got.MCP.OAuthClients != *tt.wantClients) {
				t.Errorf("oauth clients = %v, want %v", got.MCP.OAuthClients, tt.wantClients)
			}
			if got.MCP.Endpoint != "https://ops.example.com/api/v1/mcp" {
				t.Errorf("endpoint = %q", got.MCP.Endpoint)
			}
			if got.MCP.WorkTasksWrite {
				t.Error("work-task writes reported on without work tasks")
			}
			if !got.MCP.MaterialsWrite {
				t.Error("material writes not reported")
			}
			if !got.Telegram.Enabled || got.Telegram.Username != "ops_bot" || got.Telegram.QuietFrom != 21 {
				t.Errorf("telegram = %+v", got.Telegram)
			}
		})
	}
}

func TestSystemTelegramSettingsInForce(t *testing.T) {
	cfg := &config.Config{}
	cfg.Telegram.MentionPush = true
	cfg.Telegram.QuietFrom, cfg.Telegram.QuietTo = 21, 8
	h := NewHandler(cfg, fakeBot{tg.Status{Enabled: true}}, fakeMail(false), fakeClients{})
	if got := h.system(context.Background()).Telegram; got.Custom || got.QuietFrom != 21 || !got.MentionPush {
		t.Fatalf("configuration alone = %+v", got)
	}
	h.WithTelegramSettings(func() TelegramSettings { return TelegramSettings{QuietFrom: 22, QuietTo: 7, Custom: true} })
	got := h.system(context.Background()).Telegram
	if !got.Custom || got.MentionPush || got.QuietFrom != 22 || got.QuietTo != 7 {
		t.Fatalf("override = %+v", got)
	}
	if got.Defaults != (TelegramDefaults{MentionPush: true, QuietFrom: 21, QuietTo: 8}) {
		t.Fatalf("defaults = %+v", got.Defaults)
	}
}

func TestSystemDisabledBot(t *testing.T) {
	var bot *tg.Bot
	h := NewHandler(&config.Config{}, bot, fakeMail(false), fakeClients{})
	if got := h.system(context.Background()); got.Telegram.Enabled {
		t.Fatalf("a bot with no token reported enabled: %+v", got.Telegram)
	}
}

func ptr[T any](v T) *T { return &v }

func TestSystemMailSources(t *testing.T) {
	cfg := &config.Config{}
	cfg.Mailer.Enabled, cfg.Mailer.APIKey, cfg.Mailer.SenderEmail = true, "yaml-key", "yaml@x"
	h := NewHandler(cfg, fakeBot{}, fakeMail(true), fakeClients{})
	if got := h.system(context.Background()).Mail; got.KeySource != "config" || got.Custom || got.Sender != "yaml@x" || !got.Defaults.KeySet {
		t.Fatalf("configuration alone = %+v", got)
	}
	h.WithMailSettings(func() MailSettings {
		return MailSettings{InForce: mailer.Config{Enabled: true, APIKey: "portal-key", SenderEmail: "ops@x"}, Custom: true, KeyFromPortal: true, KeySetBy: "admin@x"}
	})
	got := h.system(context.Background()).Mail
	if got.KeySource != "portal" || got.KeySetBy != "admin@x" || got.Sender != "ops@x" || !got.Custom || got.Defaults.Sender != "yaml@x" {
		t.Fatalf("override = %+v", got)
	}
}

func TestTestMail(t *testing.T) {
	call := func(m *sentMail) *httptest.ResponseRecorder {
		h := NewHandler(&config.Config{}, fakeBot{}, m, fakeClients{})
		req := httptest.NewRequest(http.MethodPost, "/admin/mail/test", nil)
		req = req.WithContext(httpx.WithClaims(req.Context(), &httpx.Claims{Email: "admin@x", Name: "Admin"}))
		w := httptest.NewRecorder()
		h.TestMail(w, req)
		return w
	}
	ok := &sentMail{on: true}
	if w := call(ok); w.Code != http.StatusOK || len(ok.sent) != 1 || ok.sent[0].To[0].Email != "admin@x" {
		t.Fatalf("test mail: %d, sent %+v", w.Code, ok.sent)
	}
	if w := call(&sentMail{on: false}); w.Code != http.StatusConflict {
		t.Fatalf("mail off answered %d", w.Code)
	}
	if w := call(&sentMail{on: true, err: errors.New("401 unauthorized")}); w.Code != http.StatusBadGateway {
		t.Fatalf("provider refusal answered %d", w.Code)
	}
}
