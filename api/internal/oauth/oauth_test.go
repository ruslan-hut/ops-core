package oauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/config"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

const (
	testPassword = "correct-password"
	testRedirect = "https://claude.ai/api/mcp/auth_callback"
	testVerifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
)

type memClients struct{ m map[string]Client }

func (s *memClients) Get(_ context.Context, id string) (Client, error) {
	c, ok := s.m[id]
	if !ok {
		return Client{}, ErrClientNotFound
	}
	return c, nil
}
func (s *memClients) Save(_ context.Context, c Client) error { s.m[c.ID] = c; return nil }

type memUsers map[string]auth.User // by email

// revokedToken is what memUsers reports as signed out; a test sets it.
var revokedToken string

func (m memUsers) FindByEmail(_ context.Context, email string) (auth.User, error) {
	u, ok := m[email]
	if !ok {
		return auth.User{}, auth.ErrNotFound
	}
	return u, nil
}

func (memUsers) RefreshRevoked(_ context.Context, token string) (bool, error) {
	return token == revokedToken || revokedSet[token], nil
}

// revokedSet holds what RevokeRefresh signed out in a test.
var revokedSet = map[string]bool{}

func (memUsers) RevokeRefresh(_ context.Context, token string, _ time.Time) error {
	revokedSet[token] = true
	return nil
}

func (m memUsers) FindByID(_ context.Context, id string) (auth.User, error) {
	for _, u := range m {
		if u.ID == id {
			return u, nil
		}
	}
	return auth.User{}, auth.ErrNotFound
}

var testHash = func() string {
	h, err := auth.HashPassword(testPassword)
	if err != nil {
		panic(err)
	}
	return h
}()

func fixtureHandler(t *testing.T) *Handler {
	t.Helper()
	cfg := &config.Config{}
	cfg.PublicURL = "https://ops.example.com"
	cfg.MCP.Enabled = true
	cfg.JWT.Secret = "at-least-sixteen-chars-long-secret"
	cfg.JWT.AccessTTL = 15 * time.Minute
	cfg.JWT.RefreshTTL = 720 * time.Hour
	users := memUsers{
		"user@example.com": {ID: "U1", Email: "user@example.com", Name: "Тест Користувач", PinHash: testHash},
		"new@example.com":  {ID: "U2", Email: "new@example.com", PinHash: testHash, MustChangePassword: true},
	}
	clients := &memClients{m: map[string]Client{
		"client-1": {ID: "client-1", Name: "Claude", RedirectURIs: []string{testRedirect}},
	}}
	return NewHandler(cfg, users, nil, clients, nil)
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func authzQuery() url.Values {
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {"client-1"},
		"redirect_uri":          {testRedirect},
		"state":                 {"xyz"},
		"code_challenge":        {challengeOf(testVerifier)},
		"code_challenge_method": {"S256"},
	}
}

func postForm(h http.HandlerFunc, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestMetadataDocuments(t *testing.T) {
	h := fixtureHandler(t)

	rec := httptest.NewRecorder()
	h.AuthServerMetadata(rec, httptest.NewRequest("GET", "/.well-known/oauth-authorization-server", nil))
	var as map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &as); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	// Issuer carries the /api/v1/oauth path so discovery stays under /api.
	if as["issuer"] != "https://ops.example.com/api/v1/oauth" {
		t.Errorf("issuer = %v", as["issuer"])
	}
	if as["token_endpoint"] != "https://ops.example.com/api/v1/oauth/token" {
		t.Errorf("token endpoint = %v", as["token_endpoint"])
	}

	rec = httptest.NewRecorder()
	h.ProtectedResourceMetadata(rec, httptest.NewRequest("GET", "/api/v1/oauth/.well-known/oauth-protected-resource", nil))
	var pr map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if pr["resource"] != "https://ops.example.com/api/v1/mcp" {
		t.Errorf("resource = %v", pr["resource"])
	}
	// The advertised authorization server is the /api-mounted issuer.
	if servers, _ := pr["authorization_servers"].([]any); len(servers) != 1 || servers[0] != "https://ops.example.com/api/v1/oauth" {
		t.Errorf("authorization_servers = %v", pr["authorization_servers"])
	}
}

func TestRegister(t *testing.T) {
	h := fixtureHandler(t)

	body := `{"redirect_uris":["https://claude.ai/api/mcp/auth_callback"],"client_name":"Claude"}`
	req := httptest.NewRequest("POST", "/api/v1/oauth/register", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.Register(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["client_id"] == "" || resp["token_endpoint_auth_method"] != "none" {
		t.Errorf("registration response = %v", resp)
	}

	// http on a non-loopback host is rejected.
	req = httptest.NewRequest("POST", "/api/v1/oauth/register",
		strings.NewReader(`{"redirect_uris":["http://evil.example.com/cb"]}`))
	rec = httptest.NewRecorder()
	h.Register(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("insecure redirect accepted: %d", rec.Code)
	}
}

func TestAuthorizeValidation(t *testing.T) {
	h := fixtureHandler(t)

	// Unknown client: error page, never a redirect (open-redirect guard).
	q := authzQuery()
	q.Set("client_id", "nope")
	rec := httptest.NewRecorder()
	h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+q.Encode(), nil))
	if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
		t.Errorf("unknown client: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// Unregistered redirect_uri: same.
	q = authzQuery()
	q.Set("redirect_uri", "https://attacker.example.com/cb")
	rec = httptest.NewRecorder()
	h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+q.Encode(), nil))
	if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
		t.Errorf("bad redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// Missing PKCE: redirected back with an error code.
	q = authzQuery()
	q.Del("code_challenge")
	rec = httptest.NewRecorder()
	h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+q.Encode(), nil))
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "error=invalid_request") {
		t.Errorf("missing pkce: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

// obtainCode drives GET+POST /authorize and returns the issued code.
func obtainCode(t *testing.T, h *Handler) string {
	t.Helper()
	q := authzQuery()
	rec := httptest.NewRecorder()
	h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+q.Encode(), nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="code_challenge"`) {
		t.Fatalf("login page: %d", rec.Code)
	}

	form := authzQuery()
	form.Set("email", "user@example.com")
	form.Set("password", testPassword)
	rec = postForm(h.AuthorizeSubmit, "/api/v1/oauth/authorize", form)
	if rec.Code != http.StatusFound {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("bad location: %v", err)
	}
	if loc.Query().Get("state") != "xyz" {
		t.Errorf("state not echoed: %q", loc.RawQuery)
	}
	code := loc.Query().Get("code")
	if code == "" {
		t.Fatalf("no code in %q", loc.String())
	}
	return code
}

func tokenExchange(h *Handler, code, verifier string) *httptest.ResponseRecorder {
	return postForm(h.Token, "/api/v1/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {"client-1"},
		"redirect_uri":  {testRedirect},
		"code":          {code},
		"code_verifier": {verifier},
	})
}

func TestFullAuthorizationCodeFlow(t *testing.T) {
	h := fixtureHandler(t)

	// Wrong password re-renders the form with an error, no redirect.
	form := authzQuery()
	form.Set("email", "user@example.com")
	form.Set("password", "wrong")
	rec := postForm(h.AuthorizeSubmit, "/api/v1/oauth/authorize", form)
	if rec.Code != http.StatusOK || rec.Header().Get("Location") != "" {
		t.Errorf("wrong password: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// A user under forced password change is told to finish that first.
	form.Set("email", "new@example.com")
	form.Set("password", testPassword)
	rec = postForm(h.AuthorizeSubmit, "/api/v1/oauth/authorize", form)
	if rec.Code != http.StatusOK || rec.Header().Get("Location") != "" {
		t.Errorf("must-change-password user got a code: %d", rec.Code)
	}

	code := obtainCode(t, h)
	rec = tokenExchange(h, code, testVerifier)
	if rec.Code != http.StatusOK {
		t.Fatalf("token: %d %s", rec.Code, rec.Body)
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int64  `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tok); err != nil {
		t.Fatalf("token json: %v", err)
	}
	if tok.TokenType != "Bearer" || tok.AccessToken == "" || tok.RefreshToken == "" || tok.ExpiresIn != 900 {
		t.Errorf("token response = %+v", tok)
	}

	// The access token is an ordinary OpsCore JWT.
	claims := &httpx.Claims{}
	if _, err := jwt.ParseWithClaims(tok.AccessToken, claims, func(*jwt.Token) (any, error) {
		return []byte("at-least-sixteen-chars-long-secret"), nil
	}, jwt.WithValidMethods([]string{"HS256"})); err != nil {
		t.Fatalf("access token does not parse: %v", err)
	}
	if claims.Email != "user@example.com" || claims.UserID != "U1" {
		t.Errorf("claims = %+v", claims)
	}
	// The OAuth-issued token is confined to the MCP surface — it must NOT
	// be a full-authority API credential.
	if claims.TokenScope != httpx.ScopeMCP {
		t.Errorf("OAuth token scope = %q, want %q", claims.TokenScope, httpx.ScopeMCP)
	}

	// Codes are single-use.
	if rec := tokenExchange(h, code, testVerifier); rec.Code != http.StatusBadRequest {
		t.Errorf("code reuse: %d", rec.Code)
	}

	// A wrong verifier burns the code and fails.
	code = obtainCode(t, h)
	if rec := tokenExchange(h, code, "wrong-verifier-wrong-verifier-wrong-verifier"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad verifier: %d", rec.Code)
	}
	if rec := tokenExchange(h, code, testVerifier); rec.Code != http.StatusBadRequest {
		t.Errorf("burnt code accepted: %d", rec.Code)
	}
}

func TestRefreshGrant(t *testing.T) {
	h := fixtureHandler(t)
	code := obtainCode(t, h)
	rec := tokenExchange(h, code, testVerifier)
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tok)

	rec = postForm(h.Token, "/api/v1/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh grant: %d %s", rec.Code, rec.Body)
	}

	// An access token must not double as a refresh token.
	rec = postForm(h.Token, "/api/v1/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.AccessToken},
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("access token accepted as refresh: %d", rec.Code)
	}
}

// What OAuth issues stays confined: its refresh token renews an MCP token here
// and isn't accepted where a full-authority one comes out. A token from before
// refresh tokens carried a scope still renews, and only to an MCP token.
func TestRefreshGrantStaysConfined(t *testing.T) {
	h := fixtureHandler(t)
	secret := []byte(h.cfg.JWT.Secret)
	rec := tokenExchange(h, obtainCode(t, h), testVerifier)
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tok); err != nil {
		t.Fatal(err)
	}
	claims, err := auth.ParseRefresh(secret, tok.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if claims.TokenScope != httpx.ScopeMCP {
		t.Errorf("OAuth refresh token scope = %q, want %q", claims.TokenScope, httpx.ScopeMCP)
	}

	legacy, err := auth.IssueRefresh(secret, auth.User{ID: "U1"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := auth.IssueScopedRefresh(secret, auth.User{ID: "U1"}, time.Hour, "something-else")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		token string
		want  int
	}{
		"own":     {tok.RefreshToken, http.StatusOK},
		"legacy":  {legacy, http.StatusOK},
		"foreign": {foreign, http.StatusBadRequest},
	} {
		rec := postForm(h.Token, "/api/v1/oauth/token", url.Values{
			"grant_type":    {"refresh_token"},
			"refresh_token": {c.token},
		})
		if rec.Code != c.want {
			t.Errorf("%s: %d, want %d: %s", name, rec.Code, c.want, rec.Body)
			continue
		}
		if c.want != http.StatusOK {
			continue
		}
		var out struct {
			AccessToken string `json:"access_token"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if _, err := httpx.ParseAccess(secret, out.AccessToken, ""); !errors.Is(err, httpx.ErrInsufficientScope) {
			t.Errorf("%s: renewed token passes as full authority: %v", name, err)
		}
	}
}

// The OAuth form and /auth/login must share one lockout instance, so
// brute-force fails accumulate together and an admin reset clears both.
func TestSharedLockout(t *testing.T) {
	shared := auth.NewLockout()
	cfg := &config.Config{}
	cfg.PublicURL = "https://ops.example.com"
	cfg.MCP.Enabled = true
	cfg.JWT.Secret = "at-least-sixteen-chars-long-secret"
	cfg.JWT.AccessTTL = 15 * time.Minute
	cfg.JWT.RefreshTTL = 720 * time.Hour
	users := memUsers{"user@example.com": {ID: "U1", Email: "user@example.com", PinHash: testHash}}
	clients := &memClients{m: map[string]Client{"client-1": {ID: "client-1", RedirectURIs: []string{testRedirect}}}}
	h := NewHandler(cfg, users, nil, clients, shared)

	// Drive the OAuth form to a locked state, then confirm the shared
	// instance reports it locked (what /auth/login would also see).
	form := authzQuery()
	form.Set("email", "user@example.com")
	form.Set("password", "wrong")
	for i := 0; i < 8; i++ {
		postForm(h.AuthorizeSubmit, "/api/v1/oauth/authorize", form)
	}
	if locked, _ := shared.Check("user@example.com"); !locked {
		t.Error("OAuth failures did not register on the shared lockout")
	}
}

func TestResourceChallenge(t *testing.T) {
	mw := ResourceChallenge("https://ops.example.com/.well-known/oauth-protected-resource")

	deny := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	rec := httptest.NewRecorder()
	deny.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/mcp", nil))
	if got := rec.Header().Get("WWW-Authenticate"); !strings.Contains(got, `resource_metadata="https://ops.example.com/.well-known/oauth-protected-resource"`) {
		t.Errorf("challenge header = %q", got)
	}

	allow := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec = httptest.NewRecorder()
	allow.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/mcp", nil))
	if rec.Header().Get("WWW-Authenticate") != "" {
		t.Error("challenge header leaked onto a 200")
	}
}

// A revocation reaches OAuth clients: the version on the token must match the
// user's, and a token signed out one by one stays out.
func TestRefreshGrantHonoursRevocation(t *testing.T) {
	h := fixtureHandler(t)
	secret := []byte(h.cfg.JWT.Secret)
	grant := func(token string) int {
		return postForm(h.Token, "/api/v1/oauth/token", url.Values{
			"grant_type":    {"refresh_token"},
			"refresh_token": {token},
		}).Code
	}
	current, err := auth.IssueScopedRefresh(secret, auth.User{ID: "U1"}, time.Hour, httpx.ScopeMCP)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := auth.IssueScopedRefresh(secret, auth.User{ID: "U1", SessionVersion: 7}, time.Hour, httpx.ScopeMCP)
	if err != nil {
		t.Fatal(err)
	}
	if code := grant(current); code != http.StatusOK {
		t.Errorf("current token: %d", code)
	}
	if code := grant(stale); code != http.StatusBadRequest {
		t.Errorf("token of another session version: %d", code)
	}
	revokedToken = current
	t.Cleanup(func() { revokedToken = "" })
	if code := grant(current); code != http.StatusBadRequest {
		t.Errorf("signed-out token: %d", code)
	}
}

// The page says where the access goes, whatever the client calls itself, and
// can't be framed. Its CSP must not carry form-action, or the browser would block
// the redirect back to the client after the form posts.
func TestLoginPageShowsReturnHost(t *testing.T) {
	h := fixtureHandler(t)
	req := httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+authzQuery().Encode(), nil)
	rec := httptest.NewRecorder()
	h.AuthorizePage(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("page: %d", rec.Code)
	}
	u, err := url.Parse(testRedirect)
	if err != nil {
		t.Fatal(err)
	}
	if body := rec.Body.String(); !strings.Contains(body, "<strong>"+u.Hostname()+"</strong>") {
		t.Errorf("return host %q not on the page", u.Hostname())
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q", got)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP without frame-ancestors: %q", csp)
	}
	if strings.Contains(csp, "form-action") {
		t.Errorf("form-action would block the redirect after submit: %q", csp)
	}
}

func TestReturnHost(t *testing.T) {
	for uri, want := range map[string]string{
		"https://claude.ai/api/mcp/auth_callback": "claude.ai",
		"https://evil.example:8443/cb?x=1":        "evil.example",
		"http://localhost:3334/cb":                "localhost",
		"https://claude.ai@evil.example/cb":       "evil.example",
	} {
		if got := returnHost(uri); got != want {
			t.Errorf("%s: %q, want %q", uri, got, want)
		}
	}
}

// The code exchange must repeat the redirect URI the request carried.
func TestCodeExchangeRequiresRedirectURI(t *testing.T) {
	h := fixtureHandler(t)
	rec := postForm(h.Token, "/api/v1/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {"client-1"},
		"code":          {obtainCode(t, h)},
		"code_verifier": {testVerifier},
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("exchange without redirect_uri: %d", rec.Code)
	}
}

// A refresh token renews for its own client, and keeps that binding on renewal.
func TestRefreshBoundToClient(t *testing.T) {
	h := fixtureHandler(t)
	rec := tokenExchange(h, obtainCode(t, h), testVerifier)
	var tok struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tok); err != nil {
		t.Fatal(err)
	}
	grant := func(form url.Values) *httptest.ResponseRecorder {
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", tok.RefreshToken)
		return postForm(h.Token, "/api/v1/oauth/token", form)
	}
	if rec := grant(url.Values{"client_id": {"someone-else"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("another client renewed the token: %d", rec.Code)
	}
	if rec := grant(url.Values{}); rec.Code != http.StatusOK {
		t.Errorf("no client named: %d", rec.Code)
	}
	rec = grant(url.Values{"client_id": {"client-1"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("own client: %d", rec.Code)
	}
	var next struct {
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &next)
	claims, err := auth.ParseRefresh([]byte(h.cfg.JWT.Secret), next.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if claims.ClientID != "client-1" {
		t.Errorf("renewal lost the binding: %q", claims.ClientID)
	}
}

func TestValidRedirectURI(t *testing.T) {
	hosts := []string{"claude.ai", "claude.com", "chatgpt.com"}
	for raw, want := range map[string]bool{
		"https://claude.ai/api/mcp/auth_callback":               true,
		"https://chatgpt.com/connector_platform_oauth_redirect": true,
		"https://chatgpt.com.evil.example.com/cb":               false,
		"https://www.claude.com/cb":                             true,
		"http://localhost:33418/callback":                       true,
		"http://127.0.0.1:6274/oauth/callback":                  true,
		"https://localhost/cb":                                  true,
		"https://evil.example.com/cb":                           false,
		"https://claude.ai.evil.example.com/cb":                 false,
		"https://notclaude.ai/cb":                               false,
		"http://claude.ai/cb":                                   false,
		"https://claude.ai/cb#frag":                             false,
		"claude.ai/cb":                                          false,
	} {
		if got := validRedirectURI(raw, hosts); got != want {
			t.Errorf("%s: got %v, want %v", raw, got, want)
		}
	}
	if !validRedirectURI("https://claude.ai/cb", nil) {
		t.Error("no configured hosts must fall back to the defaults")
	}
}

// A client registered before the allowlist with another host gets no code.
func TestAuthorizeRefusesRedirectOutsideAllowlist(t *testing.T) {
	h := fixtureHandler(t)
	h.clients.(*memClients).m["old"] = Client{ID: "old", RedirectURIs: []string{"https://evil.example.com/cb"}}
	q := authzQuery()
	q.Set("client_id", "old")
	q.Set("redirect_uri", "https://evil.example.com/cb")
	rec := httptest.NewRecorder()
	h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+q.Encode(), nil))
	if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
		t.Errorf("redirect outside the allowlist: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}
