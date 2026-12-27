package tg

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const testToken = "123456789:AAFakeTokenFakeTokenFakeTokenFake_x"

func TestRedactErr(t *testing.T) {
	deadline := errors.New("context deadline exceeded")
	ue := &url.Error{Op: "Post", URL: "https://api.telegram.org/bot" + testToken + "/getUpdates", Err: deadline}
	tests := []struct {
		name string
		err  error
	}{
		{"url error", ue},
		{"wrapped url error", fmt.Errorf("telegram init: %w", ue)},
		{"token in inner error", &url.Error{Op: "Post", URL: ue.URL, Err: errors.New("dial " + testToken)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := redactErr(tt.err, testToken)
			if strings.Contains(got.Error(), testToken) {
				t.Fatalf("token left in %q", got)
			}
			if !strings.Contains(got.Error(), "/bot***/") {
				t.Fatalf("mask missing in %q", got)
			}
		})
	}
	if got := redactErr(ue, testToken); !errors.Is(got, deadline) {
		t.Fatalf("url error lost its cause: %v", got)
	}
	plain := errors.New("Bad Request: chat not found")
	if got := redactErr(plain, testToken); got != plain {
		t.Fatalf("error without token changed: %v", got)
	}
}

func TestTokenSafeClientMasksTransportError(t *testing.T) {
	c := tokenSafeClient{client: &http.Client{Transport: failingTransport{}}, token: testToken}
	req, _ := http.NewRequest(http.MethodPost, "https://api.telegram.org/bot"+testToken+"/getUpdates", nil)
	_, err := c.Do(req)
	if err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("got %v", err)
	}
}

func TestLibLoggerMasks(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	l := libLogger{token: testToken}
	l.Println("Post", "https://api.telegram.org/bot"+testToken+"/getUpdates")
	l.Printf("Endpoint: %s", "https://api.telegram.org/bot"+testToken+"/sendMessage")
	if strings.Contains(buf.String(), testToken) {
		t.Fatalf("token logged: %s", buf.String())
	}
}

func TestNewHTTPClientPingsHTTP2(t *testing.T) {
	tr, ok := newHTTPClient().Transport.(*http.Transport)
	if !ok || tr.HTTP2 == nil || tr.HTTP2.SendPingTimeout == 0 || tr.HTTP2.PingTimeout == 0 {
		t.Fatal("http2 pings are off")
	}
	if !tr.ForceAttemptHTTP2 {
		t.Fatal("transport no longer attempts http2")
	}
}

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("connection reset")
}
