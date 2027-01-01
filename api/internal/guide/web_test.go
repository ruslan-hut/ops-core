package guide

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type fakeAsker struct {
	started []string
	reset   []string
	asked   []string
	answer  Answer
}

func (f *fakeAsker) Start(_ context.Context, key string, _ auth.User) error {
	f.started = append(f.started, key)
	return nil
}
func (f *fakeAsker) Reset(_ context.Context, key string) error {
	f.reset = append(f.reset, key)
	return nil
}
func (f *fakeAsker) Ask(_ context.Context, u auth.User, key, text string) (Answer, error) {
	f.asked = append(f.asked, key+"|"+u.Email+"|"+text)
	return f.answer, nil
}

type fakeUsers map[string]auth.User

func (f fakeUsers) FindByID(_ context.Context, id string) (auth.User, error) {
	if u, ok := f[id]; ok {
		return u, nil
	}
	return auth.User{}, auth.ErrNotFound
}

type memResults struct{ rows map[string]TestResult }

func (m *memResults) ListResults(context.Context) ([]TestResult, error) {
	out := []TestResult{}
	for _, r := range m.rows {
		out = append(out, r)
	}
	return out, nil
}
func (m *memResults) SaveResult(_ context.Context, r TestResult, _ *time.Time) error {
	m.rows[r.TestID] = r
	return nil
}

// webRouter mounts the handler the way main.go does: auth + admin gate.
func webRouter(h *WebHandler) http.Handler {
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(httpx.RequireSystemAdmin)
		r.Post("/guide/ask", h.Ask)
		r.Post("/guide/reset", h.Reset)
		r.Get("/guide/test-results", h.Results)
		r.Put("/guide/test-results/{test}", h.SaveResult)
	})
	return r
}

func do(t *testing.T, h http.Handler, c *httpx.Claims, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if c != nil {
		req = req.WithContext(httpx.WithClaims(req.Context(), c))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

var (
	adminClaims = &httpx.Claims{UserID: "u1", Email: "Admin@x.io", SystemRole: auth.SysAdmin}
	userClaims  = &httpx.Claims{UserID: "u2", Email: "user@x.io", SystemRole: auth.SysUser}
	webUsers    = fakeUsers{"u1": {ID: "u1", Email: "Admin@x.io"}, "u2": {ID: "u2", Email: "user@x.io"}}
)

func TestWebAskOpensAndContinuesSession(t *testing.T) {
	f := &fakeAsker{answer: Answer{Text: "245", Kind: KindAnswered, ModelCalls: 2, ToolCalls: 1, Duration: 3 * time.Second}}
	h := webRouter(NewWebHandler(f, webUsers, nil))

	rec := do(t, h, adminClaims, "POST", "/guide/ask", `{"text":"  скільки?  "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d: %s", rec.Code, rec.Body)
	}
	var out AskOut
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.SessionID == "" || out.Text != "245" || out.Kind != KindAnswered || out.ModelCalls != 2 || out.DurationMS != 3000 {
		t.Fatalf("answer %+v", out)
	}
	key := "web:admin@x.io:" + out.SessionID
	if len(f.started) != 1 || f.started[0] != key {
		t.Fatalf("started %v, want %s", f.started, key)
	}
	if f.asked[0] != key+"|Admin@x.io|скільки?" {
		t.Fatalf("asked %q", f.asked[0])
	}

	rec = do(t, h, adminClaims, "POST", "/guide/ask", `{"sessionId":"`+out.SessionID+`","text":"далі"}`)
	if rec.Code != http.StatusOK || !strings.HasPrefix(f.asked[1], key+"|") {
		t.Fatalf("continue: %d %v", rec.Code, f.asked)
	}
}

func TestWebAskRejects(t *testing.T) {
	f := &fakeAsker{}
	h := webRouter(NewWebHandler(f, webUsers, nil))
	cases := []struct {
		name   string
		claims *httpx.Claims
		body   string
		code   int
	}{
		{"no token", nil, `{"text":"x"}`, http.StatusUnauthorized},
		{"not admin", userClaims, `{"text":"x"}`, http.StatusForbidden},
		{"empty", adminClaims, `{"text":"   "}`, http.StatusBadRequest},
		{"too long", adminClaims, `{"text":"` + strings.Repeat("я", MaxQuestionRunes+1) + `"}`, http.StatusBadRequest},
		{"bad session", adminClaims, `{"sessionId":"../x","text":"x"}`, http.StatusBadRequest},
		{"unknown field", adminClaims, `{"text":"x","email":"other@x.io"}`, http.StatusBadRequest},
		{"gone user", &httpx.Claims{UserID: "u9", Email: "g@x.io", SystemRole: auth.SysAdmin}, `{"text":"x"}`, http.StatusUnauthorized},
	}
	for _, c := range cases {
		if rec := do(t, h, c.claims, "POST", "/guide/ask", c.body); rec.Code != c.code {
			t.Errorf("%s: code %d, want %d (%s)", c.name, rec.Code, c.code, rec.Body)
		}
	}
	if len(f.asked) != 0 {
		t.Fatalf("engine asked on a rejected request: %v", f.asked)
	}
}

func TestWebUnmounted(t *testing.T) {
	h := webRouter(NewWebHandler(nil, webUsers, nil))
	if rec := do(t, h, adminClaims, "POST", "/guide/ask", `{"text":"x"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code %d", rec.Code)
	}
}

func TestWebReset(t *testing.T) {
	f := &fakeAsker{}
	h := webRouter(NewWebHandler(f, webUsers, nil))
	if rec := do(t, h, adminClaims, "POST", "/guide/reset", `{"sessionId":"abc"}`); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("code %d body %q", rec.Code, rec.Body)
	}
	if len(f.reset) != 1 || f.reset[0] != "web:admin@x.io:abc" {
		t.Fatalf("reset %v", f.reset)
	}
	if rec := do(t, h, adminClaims, "POST", "/guide/reset", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing session: %d", rec.Code)
	}
}

func TestWebTestResults(t *testing.T) {
	store := &memResults{rows: map[string]TestResult{}}
	h := webRouter(NewWebHandler(&fakeAsker{}, webUsers, store))

	rec := do(t, h, adminClaims, "PUT", "/guide/test-results/T-36", `{"question":"q","answer":"a","kind":"answered","verdict":"pass","comment":" ok "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	got := store.rows["T-36"]
	if got.Verdict != VerdictPass || got.Comment != "ok" || got.By != "Admin@x.io" || got.At.IsZero() {
		t.Fatalf("stored %+v", got)
	}
	if rec := do(t, h, adminClaims, "PUT", "/guide/test-results/T-36", `{"verdict":"maybe"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad verdict: %d", rec.Code)
	}
	if rec := do(t, h, adminClaims, "PUT", "/guide/test-results/a%20b", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", rec.Code)
	}
	rec = do(t, h, adminClaims, "GET", "/guide/test-results", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"testId":"T-36"`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
}
