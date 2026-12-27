package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeGrants map[string][2]bool

func (f fakeGrants) CurrentGrants(id string) (bool, bool, bool) {
	g, ok := f[id]
	return g[0], g[1], ok
}

// A token signed while the grant was on stops working on the next request
// once the stored grant is off — and the other way round — without a new
// token.
func TestCurrentGrantsAppliesOnTheNextRequest(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	stored := fakeGrants{}
	graph := CurrentGrants(stored)(RequireGraphEditor(ok))
	matrix := CurrentGrants(stored)(RequireMatrixEditor(ok))
	call := func(h http.Handler, c *Claims) int {
		req := httptest.NewRequest(http.MethodPost, "/x", nil)
		req = req.WithContext(WithClaims(req.Context(), c))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	oldToken := &Claims{UserID: "u1", GraphEditor: true, MatrixEditor: true}
	stored["u1"] = [2]bool{false, false}
	if got := call(graph, oldToken); got != http.StatusForbidden {
		t.Fatalf("revoked graph grant: %d", got)
	}
	if got := call(matrix, oldToken); got != http.StatusForbidden {
		t.Fatalf("revoked matrix grant: %d", got)
	}
	if !oldToken.GraphEditor || !oldToken.MatrixEditor {
		t.Fatal("the parsed token must not be changed in place")
	}

	plainToken := &Claims{UserID: "u2"}
	stored["u2"] = [2]bool{true, true}
	if got := call(graph, plainToken); got != http.StatusNoContent {
		t.Fatalf("granted graph editor: %d", got)
	}
	if got := call(matrix, plainToken); got != http.StatusNoContent {
		t.Fatalf("granted matrix editor: %d", got)
	}

	// Unknown to the cache: the token decides.
	if got := call(graph, &Claims{UserID: "u3", GraphEditor: true}); got != http.StatusNoContent {
		t.Fatalf("unknown person with token grant: %d", got)
	}
	// Admins pass whatever the grant says.
	stored["root"] = [2]bool{false, false}
	if got := call(graph, &Claims{UserID: "root", SystemRole: "admin"}); got != http.StatusNoContent {
		t.Fatalf("admin: %d", got)
	}
}
