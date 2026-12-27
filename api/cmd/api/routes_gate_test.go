package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// passThrough stands in for the audit middleware.
func passThrough(next http.Handler) http.Handler { return next }

// gateRouter mounts the given groups the way main does. The handlers are zero
// values: a request that clears the gate reaches one and may fail there (400,
// or a panic the recoverer turns into 500) — what matters here is only
// whether the gate let it through.
func gateRouter(mount func(chi.Router)) chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	mount(r)
	return r
}

type route struct{ method, path string }

func routesOf(t *testing.T, r chi.Router) []route {
	t.Helper()
	var out []route
	if err := chi.Walk(r, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		out = append(out, route{method, strings.ReplaceAll(path, "{id}", "X1")})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func callAs(r http.Handler, rt route, c *httpx.Claims) int {
	req := httptest.NewRequest(rt.method, rt.path, strings.NewReader("{}"))
	if c != nil {
		req = req.WithContext(httpx.WithClaims(req.Context(), c))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec.Code
}

func passedGate(code int) bool {
	return code != http.StatusUnauthorized && code != http.StatusForbidden
}

var (
	gateAdmin   = &httpx.Claims{Email: "a@x", SystemRole: "admin"}
	gateGranted = &httpx.Claims{Email: "m@x", SystemRole: "user", MatrixEditor: true}
	gateGraph   = &httpx.Claims{Email: "g@x", SystemRole: "user", GraphEditor: true}
	gateChief   = &httpx.Claims{Email: "c@x", SystemRole: "user", Scope: []string{"unit"}}
)

// Every catalog / matrix write and both Sheets imports open to an admin and
// to the matrix_editor grant, and to nobody else — a chief and a graph editor
// included.
func TestResponsibilityWritesTakeMatrixEditor(t *testing.T) {
	r := gateRouter(func(r chi.Router) {
		mountResponsibilityWrites(r, passThrough,
			&responsibility.CatalogHandler{}, &responsibility.MatrixHandler{}, &responsibility.ImportHandler{})
	})
	routes := routesOf(t, r)
	if len(routes) != 12 {
		t.Fatalf("routes = %v, want the 12 catalog/matrix writes", routes)
	}
	for _, want := range []string{"/responsibility/catalog/import/commit", "/responsibility/matrix/import/commit"} {
		found := false
		for _, rt := range routes {
			found = found || rt.path == want
		}
		if !found {
			t.Fatalf("%s not mounted behind the gate", want)
		}
	}
	for _, rt := range routes {
		if got := callAs(r, rt, nil); got != http.StatusUnauthorized {
			t.Errorf("%s %s without claims: %d", rt.method, rt.path, got)
		}
		for name, c := range map[string]*httpx.Claims{"chief": gateChief, "graph editor": gateGraph} {
			if got := callAs(r, rt, c); got != http.StatusForbidden {
				t.Errorf("%s %s as %s: %d, want 403", rt.method, rt.path, name, got)
			}
		}
		for name, c := range map[string]*httpx.Claims{"admin": gateAdmin, "matrix editor": gateGranted} {
			if got := callAs(r, rt, c); !passedGate(got) {
				t.Errorf("%s %s as %s: %d, want past the gate", rt.method, rt.path, name, got)
			}
		}
	}
}

// The document portal's writes stay with admins: the grant opens only the
// responsibility routes.
func TestDocumentAdminWritesIgnoreMatrixEditor(t *testing.T) {
	r := gateRouter(func(r chi.Router) {
		mountDocumentAdminWrites(r, passThrough, &documents.Handler{})
	})
	routes := routesOf(t, r)
	if len(routes) == 0 {
		t.Fatal("no document routes mounted")
	}
	for _, rt := range routes {
		if got := callAs(r, rt, gateGranted); got != http.StatusForbidden {
			t.Errorf("%s %s as matrix editor: %d, want 403", rt.method, rt.path, got)
		}
		if got := callAs(r, rt, gateAdmin); !passedGate(got) {
			t.Errorf("%s %s as admin: %d, want past the gate", rt.method, rt.path, got)
		}
	}
}
