package httpx

import (
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"strings"
)

// MinAPIKeyLen is the shortest shared secret RequireAPIKey will accept as
// configured. A short key on a public endpoint is barely better than none,
// so anything below this is treated as "not configured" and the endpoint
// stays closed rather than weakly guarded.
const MinAPIKeyLen = 24

// RequireAPIKey gates an endpoint on a shared secret sent as X-API-Key.
// This is the only non-JWT authentication in the system; it exists so an
// external ERP can push without holding a user account.
//
// `current` is a getter rather than a plain string because the key is
// stored in Mongo and rotatable from the admin UI — closing over a
// boot-time value would mean a rotation didn't take effect until restart.
//
// Comparison is constant-time so a wrong key can't be recovered by timing
// the response. An unset or too-short key returns 503, not 401: an
// unconfigured integration must be closed, never open.
func RequireAPIKey(current func() string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			want := ""
			if current != nil {
				want = current()
			}
			if len(want) < MinAPIKeyLen {
				Error(w, http.StatusServiceUnavailable, "onec_disabled",
					"integration is not configured", nil)
				return
			}
			got := r.Header.Get("X-API-Key")
			if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
				slog.Warn("machineauth.bad_key", "ip", clientIP(r), "path", r.URL.Path)
				Error(w, http.StatusUnauthorized, "invalid_api_key", "invalid API key", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ClientIP exposes the request's source address for callers outside this package
// (audit records, integration logs), resolved as for the rate limiter.
func ClientIP(r *http.Request) string { return clientIP(r) }

// RequireCIDR restricts an endpoint to a set of source networks, so a
// leaked API key alone isn't enough — the call also has to come from the
// right machine.
//
// An empty list allows any source. That default is deliberate: the pushing
// system may not have a fixed egress IP, and a half-configured allowlist
// that silently blocks the integration is worse than none. Unparseable
// entries are logged and skipped at construction rather than failing boot,
// for the same reason.
//
// The address comes from clientIP, so a forwarded header counts only when the
// connection is from the local proxy, and then only the entry the proxy added.
func RequireCIDR(cidrs []string) func(http.Handler) http.Handler {
	nets := make([]*net.IPNet, 0, len(cidrs))
	for _, raw := range cidrs {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		// Accept a bare address as a single host, since that's what an
		// operator will usually paste.
		if !strings.Contains(entry, "/") {
			if ip := net.ParseIP(entry); ip != nil {
				bits := 32
				if ip.To4() == nil {
					bits = 128
				}
				nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
				continue
			}
		}
		_, n, err := net.ParseCIDR(entry)
		if err != nil {
			slog.Error("machineauth.bad_cidr", "entry", entry, "err", err)
			continue
		}
		nets = append(nets, n)
	}

	return func(next http.Handler) http.Handler {
		if len(nets) == 0 {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := clientIP(r)
			ip := net.ParseIP(raw)
			if ip != nil {
				for _, n := range nets {
					if n.Contains(ip) {
						next.ServeHTTP(w, r)
						return
					}
				}
			}
			slog.Warn("machineauth.blocked_source", "ip", raw, "path", r.URL.Path)
			Error(w, http.StatusForbidden, "forbidden_source", "source address not allowed", nil)
		})
	}
}
