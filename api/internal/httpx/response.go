package httpx

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
)

type errorBody struct {
	Error   string `json:"error"`
	Code    string `json:"code,omitempty"`
	Details any    `json:"details,omitempty"`
}

// JSON writes v as JSON with the given status code. A 204 response carries no
// body and no Content-Type header (RFC 7230 §3.3.2); callers may also use
// w.WriteHeader(http.StatusNoContent) directly.
func JSON(w http.ResponseWriter, status int, v any) {
	if status == http.StatusNoContent || v == nil {
		if status != http.StatusNoContent {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
		}
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("JSON encode failed", "err", err)
	}
}

// Error writes an error response.
func Error(w http.ResponseWriter, status int, code, msg string, details any) {
	JSON(w, status, errorBody{Error: msg, Code: code, Details: details})
}

// DecodeJSON parses JSON body into v. Returns a 400 user-facing error on failure.
var ErrInvalidJSON = errors.New("invalid JSON body")

// MaxJSONBodyBytes caps the size of any JSON request body the server will read.
// 1 MiB is generous for our payloads (largest realistic body is a Patch with a
// long resources block) and protects every JSON-decoding handler from a slow
// or malicious client streaming a multi-gigabyte body.
const MaxJSONBodyBytes = 1 << 20

// DecodeJSON requires the ResponseWriter so http.MaxBytesReader can write a
// 413 when the body limit is breached — passing nil there panics inside the
// standard library at limit-exceeded time.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBodyBytes)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return ErrInvalidJSON
	}
	return nil
}

// ReadJSON decodes the request body into dst. On failure, it writes a 400
// invalid_json response and returns false. The caller's pattern is:
//
//	if !httpx.ReadJSON(w, r, &req) { return }
func ReadJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := DecodeJSON(w, r, dst); err != nil {
		Error(w, http.StatusBadRequest, "invalid_json", "invalid body", nil)
		return false
	}
	return true
}

// PathParam returns the chi URL parameter for key. A trivial wrapper that lets
// handler files avoid importing chi just to pull an id.
func PathParam(r *http.Request, key string) string {
	return chi.URLParam(r, key)
}

// ReloadError writes a 500 db_error response if err != nil. Use after a
// successful Update + re-fetch for the broadcast/return payload — a reload
// failure must surface, not be silently broadcast as a zero-value record.
//
//	updated, err := repo.Get(ctx, id)
//	if httpx.ReloadError(w, err) { return }
func ReloadError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	Error(w, http.StatusInternalServerError, "db_error", "reload failed", nil)
	return true
}

// LookupError translates a repo Get-style error into a 404 (when errors.Is
// matches notFound) or a 500 db_error response. Returns true if a response was
// written. The caller's pattern is:
//
//	x, err := repo.Get(ctx, id)
//	if httpx.LookupError(w, err, ErrNotFound, "thing") { return }
//
// label is the singular noun used in the 404 message ("playbook" → "playbook
// not found"). When err is nil, returns false without writing.
func LookupError(w http.ResponseWriter, err error, notFound error, label string) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, notFound) {
		Error(w, http.StatusNotFound, "not_found", label+" not found", nil)
		return true
	}
	Error(w, http.StatusInternalServerError, "db_error", "get failed", nil)
	return true
}
