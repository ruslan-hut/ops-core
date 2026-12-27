// Package mailer sends transactional email via Brevo (developers.brevo.com).
//
// Like the tg.Bot, the client is entirely optional: if no API key is configured
// New returns (nil, nil) and every Send call becomes a logged no-op so the API
// keeps booting in environments without SMTP credentials.
//
// Templates live in this repo under internal/mailer/templates and are loaded
// at construction time via embed; ops adjust copy by editing those files and
// redeploying (the deliberate trade-off vs. Brevo-hosted templates).
package mailer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"
)

// Recipient is a single To/Cc/Bcc address.
type Recipient struct {
	Email string
	Name  string
}

// Message is the provider-agnostic shape callers build. Either HTML or Text
// must be non-empty (both is fine and recommended).
type Message struct {
	To      []Recipient
	Subject string
	HTML    string
	Text    string
	// Tags are passed through to the provider for tracking
	// (e.g. "password-reset", "digest"). Optional.
	Tags []string
}

// Sender is the From identity the client stamps on every outgoing message.
// Comes from config; not per-call to keep DKIM/SPF alignment trivially correct.
type Sender struct {
	Email   string
	Name    string
	ReplyTo string
}

// Transport is the provider-specific send strategy. Swappable for tests and
// for replacing Brevo without touching call sites.
type Transport interface {
	Send(ctx context.Context, from Sender, m Message) (id string, err error)
}

// Client is the public mailer handle. A nil receiver is valid and means
// "mailer disabled" — every method becomes a no-op with an info log.
type Client struct {
	renderer *Renderer
	// state is how mail goes out right now; nil = it doesn't. Swapped by
	// Configure, so an admin's change applies to the next message.
	state atomic.Pointer[sendState]
}

// sendState is one configuration of outgoing mail.
type sendState struct {
	from      Sender
	transport Transport
}

// Config is the subset of app config the mailer needs.
type Config struct {
	APIKey      string
	SenderEmail string
	SenderName  string
	ReplyTo     string
	Enabled     bool
}

// New builds a Client from one fixed configuration. Returns (nil, nil) when
// disabled or unconfigured so callers can use a nil-safe handle. Returns a
// non-nil error only on genuinely broken config (e.g. enabled but missing
// sender).
func New(cfg Config) (*Client, error) {
	if !cfg.Enabled {
		slog.Info("mailer disabled (config.mailer.enabled=false)")
		return nil, nil
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		slog.Info("mailer disabled (no api key)")
		return nil, nil
	}
	c, err := NewSwitchable("")
	if err != nil {
		return nil, err
	}
	if err := c.Configure(cfg); err != nil {
		return nil, err
	}
	return c, nil
}

// NewSwitchable builds a Client that sends nothing until Configure is called,
// and whose configuration can change while it is in use — the one the API
// wires, since an admin sets mail up at runtime.
func NewSwitchable(company string) (*Client, error) {
	r, err := NewRenderer(company)
	if err != nil {
		return nil, fmt.Errorf("mailer: load templates: %w", err)
	}
	return &Client{renderer: r}, nil
}

// ErrNoSender is Configure's answer to mail switched on with no sender.
var ErrNoSender = errors.New("mailer: sender_email is required when enabled")

// Configure switches outgoing mail to cfg: off when it is disabled or has no
// key, on with that key and sender otherwise. A switched-on configuration
// without a sender is refused and the current one kept.
func (c *Client) Configure(cfg Config) error {
	if !cfg.Enabled || strings.TrimSpace(cfg.APIKey) == "" {
		c.state.Store(nil)
		slog.Info("mailer disabled", "enabled", cfg.Enabled, "key", strings.TrimSpace(cfg.APIKey) != "")
		return nil
	}
	if strings.TrimSpace(cfg.SenderEmail) == "" {
		return ErrNoSender
	}
	c.state.Store(&sendState{
		from:      Sender{Email: cfg.SenderEmail, Name: cfg.SenderName, ReplyTo: cfg.ReplyTo},
		transport: NewBrevoTransport(cfg.APIKey, 10*time.Second),
	})
	slog.Info("mailer enabled", "provider", "brevo", "sender", cfg.SenderEmail)
	return nil
}

// Enabled reports whether the client will actually send. Safe on nil.
func (c *Client) Enabled() bool { return c.current() != nil }

// current is the configuration in force; nil when mail does not go out.
func (c *Client) current() *sendState {
	if c == nil {
		return nil
	}
	return c.state.Load()
}

// Send delivers m via the configured provider. Returns nil on a successful
// hand-off (provider-side delivery is async). On a nil receiver it logs and
// returns nil so callers don't need to branch.
func (c *Client) Send(ctx context.Context, m Message) error {
	st := c.current()
	if st == nil {
		slog.Info("mailer: send skipped (disabled)",
			"to", recipientEmails(m.To), "subject", m.Subject)
		return nil
	}
	if len(m.To) == 0 {
		return errors.New("mailer: at least one recipient required")
	}
	if m.Subject == "" {
		return errors.New("mailer: subject required")
	}
	if m.HTML == "" && m.Text == "" {
		return errors.New("mailer: html or text content required")
	}
	id, err := st.transport.Send(ctx, st.from, m)
	if err != nil {
		slog.Error("mailer.send",
			"to", recipientEmails(m.To), "subject", m.Subject, "err", err)
		return err
	}
	slog.Info("mailer.send.ok",
		"to", recipientEmails(m.To), "subject", m.Subject, "message_id", id)
	return nil
}

// SendTemplate renders name with data, then Sends to recipients.
// Convenience wrapper used by feature handlers (password reset, etc.).
func (c *Client) SendTemplate(ctx context.Context, name string, to []Recipient, data any, tags ...string) error {
	if !c.Enabled() {
		// Still log what would have gone out so dev can verify call sites.
		slog.Info("mailer: send-template skipped (disabled)",
			"template", name, "to", recipientEmails(to))
		return nil
	}
	rendered, err := c.renderer.Render(name, data)
	if err != nil {
		return fmt.Errorf("mailer: render %q: %w", name, err)
	}
	return c.Send(ctx, Message{
		To:      to,
		Subject: rendered.Subject,
		HTML:    rendered.HTML,
		Text:    rendered.Text,
		Tags:    tags,
	})
}

// Health returns a small map for /health/mailer.
func (c *Client) Health() map[string]any {
	st := c.current()
	if st == nil {
		return map[string]any{"enabled": false}
	}
	return map[string]any{
		"enabled":   true,
		"provider":  "brevo",
		"sender":    st.from.Email,
		"templates": c.renderer.Names(),
	}
}

func recipientEmails(rs []Recipient) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Email)
	}
	return out
}
