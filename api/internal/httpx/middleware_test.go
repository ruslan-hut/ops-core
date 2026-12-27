package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireGraphEditor(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := RequireGraphEditor(ok)
	call := func(c *Claims) int {
		req := httptest.NewRequest(http.MethodPost, "/graph/edges", nil)
		if c != nil {
			req = req.WithContext(WithClaims(req.Context(), c))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := call(nil); got != http.StatusUnauthorized {
		t.Errorf("no claims: %d", got)
	}
	if got := call(&Claims{Email: "e@x", SystemRole: "user", Scope: []string{"unit"}}); got != http.StatusForbidden {
		t.Errorf("chief without grant: %d", got)
	}
	if got := call(&Claims{Email: "e@x", SystemRole: "user", GraphEditor: true}); got != http.StatusNoContent {
		t.Errorf("grant: %d", got)
	}
	if got := call(&Claims{Email: "a@x", SystemRole: "admin"}); got != http.StatusNoContent {
		t.Errorf("admin: %d", got)
	}
}

func TestRequireMatrixEditor(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := RequireMatrixEditor(ok)
	call := func(c *Claims) int {
		req := httptest.NewRequest(http.MethodPost, "/responsibility/matrix/import/commit", nil)
		if c != nil {
			req = req.WithContext(WithClaims(req.Context(), c))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := call(nil); got != http.StatusUnauthorized {
		t.Errorf("no claims: %d", got)
	}
	if got := call(&Claims{Email: "e@x", SystemRole: "user", Scope: []string{"unit"}}); got != http.StatusForbidden {
		t.Errorf("chief without grant: %d", got)
	}
	if got := call(&Claims{Email: "e@x", SystemRole: "user", GraphEditor: true}); got != http.StatusForbidden {
		t.Errorf("graph editor grant alone: %d", got)
	}
	if got := call(&Claims{Email: "e@x", SystemRole: "user", MatrixEditor: true}); got != http.StatusNoContent {
		t.Errorf("grant: %d", got)
	}
	if got := call(&Claims{Email: "a@x", SystemRole: "admin"}); got != http.StatusNoContent {
		t.Errorf("admin: %d", got)
	}
}
