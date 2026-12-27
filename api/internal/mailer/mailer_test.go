package mailer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNilClientSendNoOps(t *testing.T) {
	var c *Client
	if err := c.Send(context.Background(), Message{To: []Recipient{{Email: "x@y"}}, Subject: "s", Text: "t"}); err != nil {
		t.Fatalf("nil send must be no-op, got %v", err)
	}
	if c.Enabled() {
		t.Fatalf("nil client must report disabled")
	}
}

func TestNewDisabledByFlag(t *testing.T) {
	c, err := New(Config{Enabled: false, APIKey: "anything", SenderEmail: "x@y"})
	if err != nil || c != nil {
		t.Fatalf("expected (nil, nil) when disabled, got %v %v", c, err)
	}
}

func TestNewDisabledByMissingKey(t *testing.T) {
	c, err := New(Config{Enabled: true, APIKey: "", SenderEmail: "x@y"})
	if err != nil || c != nil {
		t.Fatalf("expected (nil, nil) when key empty, got %v %v", c, err)
	}
}

func TestNewRequiresSender(t *testing.T) {
	if _, err := New(Config{Enabled: true, APIKey: "k", SenderEmail: ""}); err == nil {
		t.Fatalf("expected error when sender missing")
	}
}

// Configure switches mail on and off in place, and keeps the working
// configuration when the new one has no sender.
func TestConfigureSwitchesInPlace(t *testing.T) {
	c, err := NewSwitchable("")
	if err != nil {
		t.Fatal(err)
	}
	if c.Enabled() {
		t.Fatal("a fresh client must not send")
	}
	if err := c.Configure(Config{Enabled: true, APIKey: "k", SenderEmail: "ops@x"}); err != nil || !c.Enabled() {
		t.Fatalf("configure on: %v, enabled %v", err, c.Enabled())
	}
	if err := c.Configure(Config{Enabled: true, APIKey: "k"}); err != ErrNoSender || !c.Enabled() {
		t.Fatalf("no sender must be refused and the old state kept: %v, enabled %v", err, c.Enabled())
	}
	if err := c.Configure(Config{Enabled: false, APIKey: "k", SenderEmail: "ops@x"}); err != nil || c.Enabled() {
		t.Fatalf("configure off: %v, enabled %v", err, c.Enabled())
	}
	if err := c.Send(context.Background(), Message{To: []Recipient{{Email: "a@b"}}, Subject: "s", Text: "t"}); err != nil {
		t.Fatalf("a switched-off client must no-op: %v", err)
	}
}

func TestSendValidation(t *testing.T) {
	c := &Client{renderer: &Renderer{}}
	c.state.Store(&sendState{from: Sender{Email: "ops@example.com"}, transport: stubTransport{}})
	cases := []struct {
		name string
		m    Message
	}{
		{"no recipient", Message{Subject: "s", Text: "t"}},
		{"no subject", Message{To: []Recipient{{Email: "a@b"}}, Text: "t"}},
		{"no body", Message{To: []Recipient{{Email: "a@b"}}, Subject: "s"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := c.Send(context.Background(), tc.m); err == nil {
				t.Fatalf("expected validation error")
			}
		})
	}
}

func TestBrevoTransportPostsExpectedPayload(t *testing.T) {
	var got brevoPayload
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("api-key")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"messageId":"<abc@brevo>"}`))
	}))
	defer srv.Close()

	tr := &BrevoTransport{
		apiKey:   "test-key",
		endpoint: srv.URL,
		http:     &http.Client{Timeout: 2 * time.Second},
	}
	id, err := tr.Send(context.Background(),
		Sender{Email: "ops@example.com", Name: "OpsCore", ReplyTo: "noreply@example.com"},
		Message{
			To:      []Recipient{{Email: "u@example.com", Name: "User"}},
			Subject: "Hello",
			HTML:    "<p>hi</p>",
			Text:    "hi",
			Tags:    []string{"smoke"},
		})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if id != "<abc@brevo>" {
		t.Fatalf("messageId = %q", id)
	}
	if gotKey != "test-key" {
		t.Fatalf("api-key header = %q", gotKey)
	}
	if got.Sender.Email != "ops@example.com" || got.Sender.Name != "OpsCore" {
		t.Fatalf("sender mismatch: %+v", got.Sender)
	}
	if got.ReplyTo == nil || got.ReplyTo.Email != "noreply@example.com" {
		t.Fatalf("replyTo mismatch: %+v", got.ReplyTo)
	}
	if len(got.To) != 1 || got.To[0].Email != "u@example.com" {
		t.Fatalf("to mismatch: %+v", got.To)
	}
	if got.Subject != "Hello" || got.HTMLContent != "<p>hi</p>" || got.TextContent != "hi" {
		t.Fatalf("content mismatch: %+v", got)
	}
	if len(got.Tags) != 1 || got.Tags[0] != "smoke" {
		t.Fatalf("tags mismatch: %+v", got.Tags)
	}
}

func TestBrevoTransportSurfacesErrorBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"unauthorized","message":"Key not found"}`))
	}))
	defer srv.Close()
	tr := &BrevoTransport{
		apiKey:   "bad",
		endpoint: srv.URL,
		http:     &http.Client{Timeout: 2 * time.Second},
	}
	_, err := tr.Send(context.Background(), Sender{Email: "x@y"}, Message{
		To: []Recipient{{Email: "a@b"}}, Subject: "s", Text: "t",
	})
	if err == nil || !strings.Contains(err.Error(), "Key not found") {
		t.Fatalf("expected error with provider message, got %v", err)
	}
}

func TestRendererLoadsPing(t *testing.T) {
	r, err := NewRenderer("")
	if err != nil {
		t.Fatalf("renderer: %v", err)
	}
	got, err := r.Render("ping", map[string]any{"Name": "Ada", "SentAt": "now"})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if got.Subject == "" || !strings.Contains(got.HTML, "Ada") || !strings.Contains(got.Text, "Ada") {
		t.Fatalf("unexpected render: %+v", got)
	}
}

func TestRendererPrintsCompany(t *testing.T) {
	for company, want := range map[string]string{"": defaultTagline, "Acme & Co": "Acme &amp; Co"} {
		r, err := NewRenderer(company)
		if err != nil {
			t.Fatal(err)
		}
		got, err := r.Render("welcome", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got.HTML, ">"+want+"<") {
			t.Errorf("company %q: %q is not in the mail", company, want)
		}
	}
}

type stubTransport struct{}

func (stubTransport) Send(_ context.Context, _ Sender, _ Message) (string, error) {
	return "stub", nil
}
