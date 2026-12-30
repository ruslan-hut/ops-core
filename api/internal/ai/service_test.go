package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

type fakeConfig struct{ c Config }

func (f *fakeConfig) AIConfig() Config { return f.c }
func (f *fakeConfig) SetAIKey(_ context.Context, key, _ string) error {
	f.c.APIKey = key
	return nil
}
func (f *fakeConfig) SetAIOptions(_ context.Context, o Options, _ string) error {
	if o.Enabled != nil {
		f.c.Enabled = *o.Enabled
	}
	if o.DefaultModel != nil {
		f.c.DefaultModel = *o.DefaultModel
	}
	if o.HourlyLimit != nil {
		f.c.HourlyLimit = *o.HourlyLimit
	}
	return nil
}

type fakeUsage struct{ rows []UsageEntry }

func (f *fakeUsage) Insert(_ context.Context, e UsageEntry) error {
	f.rows = append(f.rows, e)
	return nil
}
func (f *fakeUsage) Stats(context.Context, time.Time) (Stats, error) { return Stats{}, nil }

func newTestService(c Config, call func(context.Context, string, anthropic.MessageNewParams) (*anthropic.Message, error)) (*Service, *fakeUsage) {
	u := &fakeUsage{}
	s := NewService(&fakeConfig{c: c}, u)
	s.call = call
	return s, u
}

func okMessage(text string) *anthropic.Message {
	var m anthropic.Message
	_ = m.UnmarshalJSON([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-6",
		"stop_reason":"end_turn","content":[{"type":"text","text":` + jsonString(text) + `}],
		"usage":{"input_tokens":1000,"output_tokens":500,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}`))
	return &m
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

var live = Config{Enabled: true, APIKey: "sk-ant-test-0000000000000000"}

func TestGenerateGates(t *testing.T) {
	never := func(context.Context, string, anthropic.MessageNewParams) (*anthropic.Message, error) {
		t.Fatal("no call expected")
		return nil, nil
	}
	cases := []struct {
		name string
		cfg  Config
		req  Request
		want error
	}{
		{"switched off", Config{APIKey: "k"}, Request{}, ErrDisabled},
		{"no key", Config{Enabled: true}, Request{}, ErrDisabled},
		{"model off the allow-list", live, Request{Model: "claude-made-up"}, ErrUnknownModel},
	}
	for _, c := range cases {
		s, u := newTestService(c.cfg, never)
		if _, err := s.Generate(context.Background(), c.req); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
		if len(u.rows) != 0 {
			t.Errorf("%s: a refused-before-call request must not be logged", c.name)
		}
	}
}

func TestGenerateSuccessLogsUsage(t *testing.T) {
	var sent anthropic.MessageNewParams
	s, u := newTestService(live, func(_ context.Context, key string, p anthropic.MessageNewParams) (*anthropic.Message, error) {
		if key != live.APIKey {
			t.Errorf("key %q not passed through", key)
		}
		sent = p
		return okMessage(`{"ok":true}`), nil
	})
	res, err := s.Generate(context.Background(), Request{Feature: "unpack", Ref: "T1", Actor: "a@x", Model: "claude-sonnet-5-6"})
	if err != nil {
		t.Fatal(err)
	}
	if res.JSON != `{"ok":true}` || res.Model != "claude-sonnet-5-6" {
		t.Errorf("unexpected result %+v", res)
	}
	if string(sent.Model) != "claude-sonnet-5-6" {
		t.Errorf("requested model not sent: %q", sent.Model)
	}
	// 1000 in × $2/M + 500 out × $10/M
	if want := 0.007; res.CostUSD < want-1e-9 || res.CostUSD > want+1e-9 {
		t.Errorf("cost %v, want %v", res.CostUSD, want)
	}
	if len(u.rows) != 1 || u.rows[0].Feature != "unpack" || u.rows[0].Error != "" || u.rows[0].InputTokens != 1000 {
		t.Errorf("usage row %+v", u.rows)
	}
}

func TestGenerateDefaultModel(t *testing.T) {
	cfg := live
	cfg.DefaultModel = "claude-haiku-5-5"
	s, _ := newTestService(cfg, func(_ context.Context, _ string, p anthropic.MessageNewParams) (*anthropic.Message, error) {
		if string(p.Model) != "claude-haiku-5-5" {
			t.Errorf("default model not applied: %q", p.Model)
		}
		return okMessage(`{}`), nil
	})
	if _, err := s.Generate(context.Background(), Request{}); err != nil {
		t.Fatal(err)
	}
}

func TestSupersededModels(t *testing.T) {
	for _, old := range superseded {
		offered := false
		for _, m := range Models {
			if m.ID == old.ID {
				t.Errorf("%s is both offered and superseded", old.ID)
			}
			offered = offered || m.ID == old.successor
		}
		if !offered {
			t.Errorf("%s: successor %s is not offered", old.ID, old.successor)
		}
		cfg := live
		cfg.DefaultModel = old.ID
		s, _ := newTestService(cfg, nil)
		if got := s.DefaultModel(); got != old.successor {
			t.Errorf("stored default %s reads as %s, want %s", old.ID, got, old.successor)
		}
		if _, ok := FindModel(old.ID); !ok {
			t.Errorf("%s: a feature pinned to it must still run", old.ID)
		}
	}
}

func TestGenerateMapsFailures(t *testing.T) {
	refused := okMessage("")
	refused.StopReason = anthropic.StopReasonRefusal
	truncated := okMessage(`{"ok":`)
	truncated.StopReason = anthropic.StopReasonMaxTokens

	schema := okMessage(`{"ok":`)
	schema.StopReason = stopReasonSchemaFailed

	cases := []struct {
		name    string
		msg     *anthropic.Message
		err     error
		want    error
		logCode string
	}{
		{"bad key", nil, &anthropic.Error{StatusCode: http.StatusUnauthorized}, ErrBadKey, "bad_key"},
		{"overloaded", nil, &anthropic.Error{StatusCode: 529}, ErrUpstream, "upstream_529"},
		{"timeout", nil, context.DeadlineExceeded, ErrUpstream, "timeout"},
		{"refusal", refused, nil, ErrRefused, "refused"},
		{"cut off", truncated, nil, ErrTruncated, "truncated"},
		{"schema not met", schema, nil, ErrTruncated, "schema_failed"},
	}
	for _, c := range cases {
		s, u := newTestService(live, func(context.Context, string, anthropic.MessageNewParams) (*anthropic.Message, error) {
			return c.msg, c.err
		})
		if _, err := s.Generate(context.Background(), Request{Actor: "a@x"}); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
		if len(u.rows) != 1 || u.rows[0].Error != c.logCode {
			t.Errorf("%s: usage row %+v, want error %q", c.name, u.rows, c.logCode)
		}
	}
}

func TestRateLimitSlidingHour(t *testing.T) {
	s, _ := newTestService(live, func(context.Context, string, anthropic.MessageNewParams) (*anthropic.Message, error) {
		return okMessage(`{}`), nil
	})
	now := time.Date(2026, 10, 22, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	for i := 0; i < DefaultHourlyLimit; i++ {
		if _, err := s.Generate(context.Background(), Request{Actor: "a@x"}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if _, err := s.Generate(context.Background(), Request{Actor: "a@x"}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("over the limit: got %v", err)
	}
	if _, err := s.Generate(context.Background(), Request{Actor: "b@x"}); err != nil {
		t.Fatalf("limit must be per person: %v", err)
	}
	now = now.Add(time.Hour + time.Second)
	if _, err := s.Generate(context.Background(), Request{Actor: "a@x"}); err != nil {
		t.Fatalf("window should have slid: %v", err)
	}
}

func TestHourlyLimitFromSettings(t *testing.T) {
	c := live
	c.HourlyLimit = 2
	s, _ := newTestService(c, func(context.Context, string, anthropic.MessageNewParams) (*anthropic.Message, error) {
		return okMessage(`{}`), nil
	})
	if s.HourlyLimit() != 2 {
		t.Fatalf("limit = %d, want the admin's 2", s.HourlyLimit())
	}
	if !s.Allow("a@x") || !s.Allow("a@x") || s.Allow("a@x") {
		t.Fatal("the third request in the hour must be refused")
	}
	// Raised on the admin screen: takes effect on the next request.
	n := 3
	_ = s.cfg.SetAIOptions(context.Background(), Options{HourlyLimit: &n}, "admin")
	if !s.Allow("a@x") {
		t.Fatal("a raised limit must let the next request through")
	}
	// Out of range falls back to the default.
	n = 0
	_ = s.cfg.SetAIOptions(context.Background(), Options{HourlyLimit: &n}, "admin")
	if s.HourlyLimit() != DefaultHourlyLimit {
		t.Fatalf("limit = %d, want the default", s.HourlyLimit())
	}
}

func TestGenerateAttachments(t *testing.T) {
	var sent anthropic.MessageNewParams
	s, u := newTestService(live, func(_ context.Context, _ string, p anthropic.MessageNewParams) (*anthropic.Message, error) {
		sent = p
		return okMessage(`{}`), nil
	})
	_, err := s.Generate(context.Background(), Request{
		Feature: "payment_parse", Actor: "a@x", Prompt: "read it",
		Attachments: []Attachment{{MediaType: MediaPDF, Data: []byte("%PDF")}, {MediaType: MediaJPEG, Data: []byte{0xff, 0xd8}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	blocks := sent.Messages[0].OfUser.Content
	if len(blocks) != 3 || blocks[0].OfDocument == nil || blocks[1].OfImage == nil || blocks[2].OfText == nil {
		t.Fatalf("want document, image, text; got %+v", blocks)
	}
	if got := blocks[0].OfDocument.Source.OfBase64.Data; got != "JVBERg==" {
		t.Fatalf("pdf data %q", got)
	}
	if len(u.rows) != 1 || u.rows[0].Feature != "payment_parse" || u.rows[0].CostUSD == 0 {
		t.Fatalf("usage %+v", u.rows)
	}

	_, err = s.Generate(context.Background(), Request{Actor: "a@x", Attachments: []Attachment{{MediaType: "image/heic"}}})
	if !errors.Is(err, ErrBadAttachment) {
		t.Fatalf("heic: %v", err)
	}
	if len(u.rows) != 1 {
		t.Fatal("a refused attachment must not reach the usage log")
	}
}
