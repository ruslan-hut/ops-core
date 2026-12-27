package audit

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type memRecorder struct{ entries []Entry }

func (m *memRecorder) Record(_ context.Context, e Entry) error {
	m.entries = append(m.entries, e)
	return nil
}

func TestSanitize(t *testing.T) {
	long := strings.Repeat("я", maxString+10)
	in := map[string]any{
		"apiKey":   "sk-secret",
		"password": "hunter22",
		"token":    "",
		"name":     "Olena",
		"text":     long,
		"nested":   map[string]any{"refreshToken": "x", "unitIds": []any{"a", "b"}},
	}
	got := Sanitize(in).(map[string]any)
	if got["apiKey"] != masked || got["password"] != masked {
		t.Errorf("secrets not masked: %v", got)
	}
	if got["token"] != "" {
		t.Errorf("an empty secret should stay empty (it says the key was cleared): %v", got["token"])
	}
	if got["name"] != "Olena" {
		t.Errorf("plain field changed: %v", got["name"])
	}
	if s := got["text"].(string); len([]rune(s)) != maxString+1 || !strings.HasSuffix(s, "…") {
		t.Errorf("long text not cut: %d runes", len([]rune(s)))
	}
	nested := got["nested"].(map[string]any)
	if nested["refreshToken"] != masked || !reflect.DeepEqual(nested["unitIds"], []any{"a", "b"}) {
		t.Errorf("nested = %v", nested)
	}
	arr := make([]any, maxArray+5)
	if n := len(Sanitize(arr).([]any)); n != maxArray {
		t.Errorf("array kept %d items, want %d", n, maxArray)
	}
}

func newRouter(rec Recorder) http.Handler {
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r.WithContext(httpx.WithClaims(r.Context(), &httpx.Claims{Email: "admin@x"})))
			})
		})
		r.Use(Middleware(rec))
		r.Get("/users", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		r.Patch("/users/{id}", func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "graphEditor") {
				w.WriteHeader(http.StatusBadRequest) // the handler must still see the body
				return
			}
			w.WriteHeader(http.StatusOK)
		})
		r.Delete("/users/{id}", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		})
		r.Post("/files", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		r.Post("/documents/parse-preview", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	})
	return r
}

func TestSecretKey(t *testing.T) {
	for k, want := range map[string]bool{
		"apiKey": true, "api_key": true, "key": true, "refreshToken": true, "X-Auth-Token": true,
		"password": true, "newPassword": true, "pin": true, "authorization": true, "jwt": true, "cookie": true,
		"pinned": false, "mapping": false, "keyword": false, "monkey": false, "shipping": false, "opinion": false,
		"unitIds": false, "name": false, "senderEmail": false,
	} {
		if got := secretKey(k); got != want {
			t.Errorf("secretKey(%q) = %v, want %v", k, got, want)
		}
	}
}

func TestMiddleware(t *testing.T) {
	rec := &memRecorder{}
	h := newRouter(rec)
	do := func(method, path, ct, body string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}

	do(http.MethodGet, "/api/v1/users", "", "")
	if code := do(http.MethodPatch, "/api/v1/users/U1", "application/json", `{"graphEditor":true,"password":"x"}`); code != http.StatusOK {
		t.Fatalf("handler did not get the body back: %d", code)
	}
	do(http.MethodDelete, "/api/v1/users/U2", "", "")
	do(http.MethodPost, "/api/v1/files", "multipart/form-data; boundary=x", "--x--")
	do(http.MethodPost, "/api/v1/documents/parse-preview", "application/json", `{}`)

	if len(rec.entries) != 2 {
		t.Fatalf("journaled %d entries, want 2 (no GET, no refused change, no preview): %+v", len(rec.entries), rec.entries)
	}
	e := rec.entries[0]
	if e.Actor != "admin@x" || e.Method != http.MethodPatch || e.Route != "/users/{id}" || e.Params["id"] != "U1" || e.Status != http.StatusOK {
		t.Errorf("entry = %+v", e)
	}
	body := e.Body.(map[string]any)
	if body["graphEditor"] != true || body["password"] != masked {
		t.Errorf("body = %v", body)
	}
	if f := rec.entries[1]; f.Route != "/files" || f.Body != nil || f.Status != http.StatusNoContent {
		t.Errorf("upload entry = %+v", f)
	}
}
