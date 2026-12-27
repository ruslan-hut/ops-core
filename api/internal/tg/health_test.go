package tg

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"
)

func botReq(method string) *http.Request {
	return &http.Request{URL: &url.URL{Path: "/bot***/" + method}}
}

func TestAPIHealthRecord(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name         string
		method       string
		resp         *http.Response
		err          error
		wantPoll     bool
		wantOK       bool
		wantFailures int
		wantErrOp    string
	}{
		{"poll answered", "getUpdates", &http.Response{StatusCode: 200, Status: "200 OK"}, nil, true, true, 0, ""},
		{"send answered", "sendMessage", &http.Response{StatusCode: 200, Status: "200 OK"}, nil, false, true, 0, ""},
		{"blocked by the user is not the bot's failure", "sendMessage", &http.Response{StatusCode: 403, Status: "403 Forbidden"}, nil, false, false, 0, ""},
		{"rate limited", "sendMessage", &http.Response{StatusCode: 429, Status: "429 Too Many Requests"}, nil, false, false, 1, "sendMessage"},
		{"network down", "getUpdates", nil, errors.New("dial tcp: timeout"), false, false, 1, "getUpdates"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &apiHealth{}
			h.record(botReq(tt.method), tt.resp, tt.err, now)
			if got := !h.lastPoll.IsZero(); got != tt.wantPoll {
				t.Errorf("poll recorded = %v, want %v", got, tt.wantPoll)
			}
			if got := !h.lastOK.IsZero(); got != tt.wantOK {
				t.Errorf("ok recorded = %v, want %v", got, tt.wantOK)
			}
			if len(h.failures) != tt.wantFailures {
				t.Errorf("failures = %d, want %d", len(h.failures), tt.wantFailures)
			}
			if h.lastErrOp != tt.wantErrOp {
				t.Errorf("error method = %q, want %q", h.lastErrOp, tt.wantErrOp)
			}
		})
	}
}

func TestAPIHealthWindow(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	h := &apiHealth{}
	h.record(botReq("sendMessage"), nil, errors.New("old"), now.Add(-25*time.Hour))
	h.record(botReq("sendMessage"), nil, errors.New("recent"), now.Add(-time.Hour))
	b := &Bot{health: h, ownerName: "ops_bot", started: now.Add(-48 * time.Hour)}
	st := b.Status(now)
	if st.Failures24h != 1 {
		t.Fatalf("failures in window = %d, want 1", st.Failures24h)
	}
	if st.LastError != "recent" || !st.Enabled || st.Username != "ops_bot" {
		t.Fatalf("status = %+v", st)
	}
	if st.LastPollAt != nil {
		t.Fatalf("no poll yet, got %v", st.LastPollAt)
	}
}

func TestAPIHealthCap(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	h := &apiHealth{}
	for i := 0; i < maxFailures+50; i++ {
		h.record(botReq("sendMessage"), nil, errors.New("x"), now)
	}
	if len(h.failures) != maxFailures {
		t.Fatalf("kept %d failures, want the cap %d", len(h.failures), maxFailures)
	}
}

func TestStatusDisabledBot(t *testing.T) {
	var b *Bot
	if st := b.Status(time.Now()); st.Enabled {
		t.Fatalf("nil bot reported enabled: %+v", st)
	}
}

func TestTokenSafeClientRecords(t *testing.T) {
	h := &apiHealth{}
	c := tokenSafeClient{client: &http.Client{Transport: failingTransport{}}, token: testToken, health: h}
	req, _ := http.NewRequest(http.MethodPost, "https://api.telegram.org/bot"+testToken+"/getUpdates", nil)
	if _, err := c.Do(req); err == nil {
		t.Fatal("expected the transport error")
	}
	if len(h.failures) != 1 || h.lastErrOp != "getUpdates" {
		t.Fatalf("failure not recorded: %+v", h)
	}
}
