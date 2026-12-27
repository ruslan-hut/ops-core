package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

const goodKey = "0123456789abcdefghijklmnopqrstuv" // 32 chars

func TestRequireAPIKey(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		sent     string
		wantCode int
	}{
		{"correct key passes", goodKey, goodKey, http.StatusOK},
		{"wrong key is rejected", goodKey, "wrong-but-long-enough-to-not-matter", http.StatusUnauthorized},
		{"missing header is rejected", goodKey, "", http.StatusUnauthorized},
		{"case must match exactly", goodKey, strings.ToUpper(goodKey), http.StatusUnauthorized},
		{"prefix of the key is rejected", goodKey, goodKey[:20], http.StatusUnauthorized},
		// The important one: no key configured must be closed, not open.
		{"unconfigured key closes the endpoint", "", goodKey, http.StatusServiceUnavailable},
		{"short key is treated as unconfigured", "tooshort", "tooshort", http.StatusServiceUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			key := tc.key
			h := RequireAPIKey(func() string { return key })(okHandler())

			req := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/onec/units", nil)
			if tc.sent != "" {
				req.Header.Set("X-API-Key", tc.sent)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}

	t.Run("nil getter closes the endpoint", func(t *testing.T) {
		h := RequireAPIKey(nil)(okHandler())
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/x", nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
	})

	t.Run("rotation takes effect without rebuilding the middleware", func(t *testing.T) {
		key := goodKey
		h := RequireAPIKey(func() string { return key })(okHandler())

		send := func(k string) int {
			req := httptest.NewRequest(http.MethodPost, "/x", nil)
			req.Header.Set("X-API-Key", k)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec.Code
		}

		if got := send(goodKey); got != http.StatusOK {
			t.Fatalf("pre-rotation status = %d, want 200", got)
		}
		rotated := "vutsrqponmlkjihgfedcba9876543210"
		key = rotated
		if got := send(goodKey); got != http.StatusUnauthorized {
			t.Fatalf("old key still works after rotation (status %d) — the getter must be read per request", got)
		}
		if got := send(rotated); got != http.StatusOK {
			t.Fatalf("rotated key status = %d, want 200", got)
		}
	})
}

func TestRequireCIDR(t *testing.T) {
	tests := []struct {
		name     string
		cidrs    []string
		remote   string
		forwards string
		wantCode int
	}{
		{"empty list allows anything", nil, "198.51.100.9:1234", "", http.StatusOK},
		{"blank entries are ignored and allow anything", []string{"", "  "}, "198.51.100.9:1234", "", http.StatusOK},
		{"address inside the range passes", []string{"203.0.113.0/24"}, "203.0.113.7:5000", "", http.StatusOK},
		{"address outside the range is blocked", []string{"203.0.113.0/24"}, "198.51.100.9:5000", "", http.StatusForbidden},
		{"bare host address is accepted as /32", []string{"203.0.113.7"}, "203.0.113.7:5000", "", http.StatusOK},
		{"bare host address blocks its neighbour", []string{"203.0.113.7"}, "203.0.113.8:5000", "", http.StatusForbidden},
		{"unparseable entries are skipped, remaining ones still enforced", []string{"not-a-cidr", "203.0.113.0/24"}, "198.51.100.9:1", "", http.StatusForbidden},
		{"forwarded header is honoured behind the proxy", []string{"203.0.113.0/24"}, "127.0.0.1:1", "203.0.113.7", http.StatusOK},
		{"the proxy's own entry decides, a forged first hop doesn't", []string{"203.0.113.0/24"}, "127.0.0.1:1", "203.0.113.7, 10.0.0.1", http.StatusForbidden},
		{"a forged first hop doesn't block a real client", []string{"203.0.113.0/24"}, "127.0.0.1:1", "10.0.0.1, 203.0.113.7", http.StatusOK},
		{"forwarded header from outside the proxy is ignored", []string{"203.0.113.0/24"}, "198.51.100.9:1", "203.0.113.7", http.StatusForbidden},
		{"ipv6 range", []string{"2001:db8::/32"}, "[2001:db8::1]:1", "", http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := RequireCIDR(tc.cidrs)(okHandler())
			req := httptest.NewRequest(http.MethodPost, "/x", nil)
			req.RemoteAddr = tc.remote
			if tc.forwards != "" {
				req.Header.Set("X-Forwarded-For", tc.forwards)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantCode)
			}
		})
	}

	t.Run("all entries unparseable degrades to allow-any", func(t *testing.T) {
		// Deliberate: a fully broken allowlist must not silently sever the
		// integration. The bad entries are logged at construction.
		h := RequireCIDR([]string{"nonsense", "also/nonsense"})(okHandler())
		req := httptest.NewRequest(http.MethodPost, "/x", nil)
		req.RemoteAddr = "198.51.100.9:1"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})
}
