package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var testSecret = []byte("at-least-sixteen-chars-long-secret")

func signClaims(t *testing.T, c Claims) string {
	t.Helper()
	c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(15 * time.Minute))
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(testSecret)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return tok
}

func callWith(mw func(http.Handler) http.Handler, bearer string) int {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/mcp", nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	mw(okHandler()).ServeHTTP(rec, req)
	return rec.Code
}

// A refresh token (jti=refresh) must never authenticate a request, even
// though it is signed and unexpired — it outlives the access token 30:1.
func TestJWTAuthRejectsRefreshToken(t *testing.T) {
	refresh := signClaims(t, Claims{RegisteredClaims: jwt.RegisteredClaims{
		Subject: "U1", ID: refreshJTI,
	}})
	if code := callWith(JWTAuth(testSecret), refresh); code != http.StatusUnauthorized {
		t.Errorf("JWTAuth accepted a refresh token: %d", code)
	}
	if code := callWith(JWTAuthScoped(testSecret, ScopeMCP), refresh); code != http.StatusUnauthorized {
		t.Errorf("JWTAuthScoped accepted a refresh token: %d", code)
	}
}

// An MCP-scoped token works on the MCP surface and nowhere else.
func TestScopedTokenConfinement(t *testing.T) {
	full := signClaims(t, Claims{UserID: "U1"})
	mcp := signClaims(t, Claims{UserID: "U1", TokenScope: ScopeMCP})

	// General API (JWTAuth): full token OK, mcp token forbidden.
	if code := callWith(JWTAuth(testSecret), full); code != http.StatusOK {
		t.Errorf("JWTAuth rejected a full token: %d", code)
	}
	if code := callWith(JWTAuth(testSecret), mcp); code != http.StatusForbidden {
		t.Errorf("JWTAuth accepted an MCP-scoped token elsewhere: %d", code)
	}

	// MCP surface (JWTAuthScoped): both accepted (the bot forwards a full
	// token; claude.ai an mcp token).
	if code := callWith(JWTAuthScoped(testSecret, ScopeMCP), full); code != http.StatusOK {
		t.Errorf("JWTAuthScoped rejected a full token: %d", code)
	}
	if code := callWith(JWTAuthScoped(testSecret, ScopeMCP), mcp); code != http.StatusOK {
		t.Errorf("JWTAuthScoped rejected its own MCP token: %d", code)
	}
}

// A token scoped to something else is refused even on the MCP surface.
func TestUnknownScopeRefusedEverywhere(t *testing.T) {
	other := signClaims(t, Claims{UserID: "U1", TokenScope: "something-else"})
	if code := callWith(JWTAuthScoped(testSecret, ScopeMCP), other); code != http.StatusForbidden {
		t.Errorf("foreign-scope token accepted on MCP surface: %d", code)
	}
}
