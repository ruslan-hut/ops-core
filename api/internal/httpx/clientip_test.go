package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A client can send whatever headers it likes. Only the local proxy's own entry
// and the TCP peer may decide the address.
func TestClientIP(t *testing.T) {
	cases := []struct {
		name   string
		peer   string
		header http.Header
		want   string
	}{
		{"direct, no headers", "203.0.113.9:1000", nil, "203.0.113.9"},
		{"direct, forged forward", "203.0.113.9:1000", http.Header{"X-Forwarded-For": {"1.1.1.1"}}, "203.0.113.9"},
		{"direct, forged real ip", "203.0.113.9:1000", http.Header{"X-Real-Ip": {"1.1.1.1"}}, "203.0.113.9"},
		{"proxy adds the client", "127.0.0.1:1000", http.Header{"X-Forwarded-For": {"203.0.113.9"}}, "203.0.113.9"},
		{"client forged, proxy appended", "127.0.0.1:1000", http.Header{"X-Forwarded-For": {"1.1.1.1, 2.2.2.2, 203.0.113.9"}}, "203.0.113.9"},
		{"forged as a separate header", "127.0.0.1:1000", http.Header{"X-Forwarded-For": {"1.1.1.1", "203.0.113.9"}}, "203.0.113.9"},
		{"forged real ip behind the proxy", "127.0.0.1:1000", http.Header{"X-Real-Ip": {"1.1.1.1"}, "X-Forwarded-For": {"203.0.113.9"}}, "203.0.113.9"},
		{"ipv6 loopback proxy", "[::1]:1000", http.Header{"X-Forwarded-For": {"203.0.113.9"}}, "203.0.113.9"},
		{"local call without a proxy", "127.0.0.1:1000", nil, "127.0.0.1"},
		{"empty entry", "127.0.0.1:1000", http.Header{"X-Forwarded-For": {"1.1.1.1, "}}, "127.0.0.1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = c.peer
			for k, v := range c.header {
				r.Header[k] = v
			}
			if got := clientIP(r); got != c.want {
				t.Errorf("clientIP = %q, want %q", got, c.want)
			}
		})
	}
}

// Rotating the forged address no longer buys a fresh bucket.
func TestRateLimitIgnoresForgedAddress(t *testing.T) {
	mw := IPRateLimit(0.001, 2)(okHandler())
	code := 0
	for i, forged := range []string{"1.1.1.1", "2.2.2.2", "3.3.3.3"} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = "127.0.0.1:1000"
		r.Header.Set("X-Forwarded-For", forged+", 203.0.113.9")
		w := httptest.NewRecorder()
		mw.ServeHTTP(w, r)
		code = w.Code
		if i < 2 && code != http.StatusOK {
			t.Fatalf("request %d: %d", i, code)
		}
	}
	if code != http.StatusTooManyRequests {
		t.Errorf("third request from one client: %d, want 429", code)
	}
}
