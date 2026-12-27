package oauth

import "net/http"

// ResourceChallenge decorates 401 responses with the RFC 9728
// WWW-Authenticate challenge that tells an MCP client where the
// protected-resource metadata lives — the entry point of the whole OAuth
// discovery chain. Mount it OUTSIDE httpx.JWTAuth on the /mcp route so the
// middleware's own 401s pass through the wrapped writer.
func ResourceChallenge(metadataURL string) func(http.Handler) http.Handler {
	header := `Bearer realm="OpsCore", resource_metadata="` + metadataURL + `"`
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(&challengeWriter{ResponseWriter: w, header: header}, r)
		})
	}
}

type challengeWriter struct {
	http.ResponseWriter
	header string
}

func (w *challengeWriter) WriteHeader(code int) {
	if code == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", w.header)
	}
	w.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the underlying writer
// (flushing, deadlines) through the wrapper.
func (w *challengeWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *challengeWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
