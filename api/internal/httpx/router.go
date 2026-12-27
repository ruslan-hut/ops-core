package httpx

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

// Router holds the chi router and exposes the top-level middleware chain.
func Router(corsOrigins []string) *chi.Mux {
	r := chi.NewRouter()
	r.Use(RequestID)
	r.Use(middleware.Recoverer)
	r.Use(AccessLog)
	r.Use(MetricsMiddleware)
	r.Use(timeoutExceptFiles(30 * time.Second))
	r.Use(cors.Handler(cors.Options{
		// OAuth discovery + endpoints must be reachable from any origin so
		// browser-resident MCP clients (the MCP Inspector, web MCP clients)
		// can run the flow; the app's own API stays restricted to the
		// configured frontend origins. AllowOriginFunc lets one policy do
		// both — when set, AllowedOrigins is ignored.
		AllowOriginFunc:  corsAllow(corsOrigins),
		AllowedMethods:   []string{"GET", "POST", "PATCH", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Authorization", "Content-Type", "X-Request-Id"},
		ExposedHeaders:   []string{"X-Request-Id", "X-Total-Count", "X-Limit", "X-Offset"},
		AllowCredentials: true,
		MaxAge:           300,
	}))
	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	// /metrics lives outside /api/* so Apache's reverse-proxy never exposes it
	// publicly. Defence in depth: MetricsHandler additionally checks loopback.
	r.Method("GET", "/metrics", MetricsHandler())
	return r
}

// Health answers GET /api/v1/health: 200 {"status":"ok"} while ping
// succeeds within two seconds, 503 {"status":"db_down"} otherwise. /health
// stays a bare liveness probe; this one is what the deploy and the monitor
// check, since a process that lost Mongo serves nothing useful.
func Health(ping func(ctx context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := ping(ctx); err != nil {
			JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "db_down"})
			return
		}
		JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

// corsAllow builds the origin policy: any origin for the public OAuth and
// discovery routes (which carry no cookie and are meant to be fetched
// cross-origin), the configured allow-list everywhere else. A "*" entry in
// the config keeps its wildcard meaning.
func corsAllow(origins []string) func(*http.Request, string) bool {
	allowed := make(map[string]bool, len(origins))
	wildcard := false
	for _, o := range origins {
		if o == "*" {
			wildcard = true
		}
		allowed[o] = true
	}
	return func(r *http.Request, origin string) bool {
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/v1/oauth/") || strings.HasPrefix(p, "/.well-known/") {
			return true
		}
		return wildcard || allowed[origin]
	}
}

// timeoutExceptFiles applies chi's per-request timeout to everything
// except the file attachment routes: a 200 MiB upload or download is
// expected to outrun any sane request deadline, and the files handlers
// manage their own connection deadlines via ResponseController instead.
// The bot-guide's web question is the other exception: one answer is a
// tool loop of several model calls bounded by the guide's own timeout
// (admin setting, up to 10 min), so its handler sets its own deadline too.
// So does reading a payment request's document, which waits on one model
// call over a PDF or photos. Everything else keeps the hard ceiling.
func timeoutExceptFiles(d time.Duration) func(http.Handler) http.Handler {
	timeout := middleware.Timeout(d)
	return func(next http.Handler) http.Handler {
		limited := timeout(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/v1/files") || r.URL.Path == "/api/v1/guide/ask" || isDraftParse(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			limited.ServeHTTP(w, r)
		})
	}
}

// isDraftParse matches POST /api/v1/payment-request-drafts/{id}/parse.
func isDraftParse(p string) bool {
	rest, ok := strings.CutPrefix(p, "/api/v1/payment-request-drafts/")
	if !ok {
		return false
	}
	id, ok := strings.CutSuffix(rest, "/parse")
	return ok && id != "" && !strings.Contains(id, "/")
}
