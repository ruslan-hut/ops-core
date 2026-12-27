package oauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/svcaccess"
)

const (
	svcID       = "warehouse-app"
	svcSecret   = "s3cret-of-the-test-service"
	svcRedirect = "https://warehouse-app.example.com/auth/callback"
	svcNonce    = "n-0S6_WzA2Mj"
)

// memServices is an in-memory ServiceDirectory.
type memServices struct {
	mu       sync.Mutex
	services map[string]svcaccess.Service
	grants   map[string]string // user|client → role
	events   []svcaccess.Event
}

func (m *memServices) Service(_ context.Context, id string) (svcaccess.Service, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.services[id]
	if !ok {
		return svcaccess.Service{}, svcaccess.ErrNotFound
	}
	return s, nil
}

func (m *memServices) Grant(_ context.Context, userID, clientID string) (svcaccess.Grant, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	role, ok := m.grants[userID+"|"+clientID]
	return svcaccess.Grant{UserID: userID, ClientID: clientID, Role: role}, ok, nil
}

func (m *memServices) Record(_ context.Context, e svcaccess.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, e)
	return nil
}

func (m *memServices) setGrant(userID, role string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if role == "" {
		delete(m.grants, userID+"|"+svcID)
		return
	}
	m.grants[userID+"|"+svcID] = role
}

func (m *memServices) lastLogin() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.events) - 1; i >= 0; i-- {
		if m.events[i].Kind == svcaccess.EventLogin {
			return m.events[i].Result
		}
	}
	return ""
}

// svcSecretHash is the stored hash of svcSecret: SHA-256 hex, as svcaccess
// stores it.
func svcSecretHash(t *testing.T) string {
	t.Helper()
	sum := sha256.Sum256([]byte(svcSecret))
	return hex.EncodeToString(sum[:])
}

// jwkPublic turns a published JWK back into a key, as a service's library does.
func jwkPublic(k jwk) (*ecdsa.PublicKey, error) {
	x, err := base64.RawURLEncoding.DecodeString(k.X)
	if err != nil {
		return nil, err
	}
	y, err := base64.RawURLEncoding.DecodeString(k.Y)
	if err != nil {
		return nil, err
	}
	return ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

type oidcFixture struct {
	h     *Handler
	users memUsers
	dir   *memServices
	keys  *KeySet
}

func newOIDCFixture(t *testing.T) *oidcFixture {
	t.Helper()
	h := fixtureHandler(t)
	users := h.users.(memUsers)
	users["off@example.com"] = auth.User{ID: "U3", Email: "off@example.com", PinHash: testHash, AccountState: auth.AccountInactive}
	users["nologin@example.com"] = auth.User{ID: "U4", Email: "nologin@example.com", PinHash: testHash, AccountState: auth.AccountNoLogin}
	users["nogrant@example.com"] = auth.User{ID: "U5", Email: "nogrant@example.com", PinHash: testHash}
	u1 := users["user@example.com"]
	u1.OneCRef = "8f2c1d7e-0000-1111-2222-333344445555"
	users["user@example.com"] = u1
	dir := &memServices{
		services: map[string]svcaccess.Service{svcID: {
			ID: svcID, Name: "Warehouse App", SecretHash: svcSecretHash(t), Active: true,
			RedirectURIs: []string{svcRedirect},
			Roles:        []svcaccess.Role{{Code: "manager"}, {Code: "admin"}},
		}},
		grants: map[string]string{"U1|" + svcID: "manager", "U3|" + svcID: "manager", "U4|" + svcID: "manager"},
	}
	keys := NewKeySet(newKey(t))
	h.cfg.OIDC.AccessTTL = h.cfg.JWT.AccessTTL
	h.cfg.OIDC.RefreshTTL = h.cfg.JWT.RefreshTTL
	h.WithServices(dir, keys)
	return &oidcFixture{h: h, users: users, dir: dir, keys: keys}
}

func svcAuthzQuery() url.Values {
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {svcID},
		"redirect_uri":          {svcRedirect},
		"scope":                 {"openid profile email"},
		"state":                 {"st-1"},
		"nonce":                 {svcNonce},
		"code_challenge":        {challengeOf(testVerifier)},
		"code_challenge_method": {"S256"},
	}
}

// svcLogin posts the sign-in form for email and returns the redirect it got.
func (f *oidcFixture) svcLogin(t *testing.T, q url.Values, email string) *url.URL {
	t.Helper()
	form := url.Values{}
	for k, v := range q {
		form[k] = v
	}
	form.Set("email", email)
	form.Set("password", testPassword)
	rec := postForm(f.h.AuthorizeSubmit, "/api/v1/oauth/authorize", form)
	if rec.Code != http.StatusFound {
		t.Fatalf("submit for %s: %d %s", email, rec.Code, rec.Body)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func (f *oidcFixture) svcCode(t *testing.T) string {
	t.Helper()
	loc := f.svcLogin(t, svcAuthzQuery(), "user@example.com")
	if loc.Query().Get("state") != "st-1" || loc.Query().Get("code") == "" {
		t.Fatalf("no code: %s", loc)
	}
	return loc.Query().Get("code")
}

func svcTokenReq(h *Handler, form url.Values, id, secret string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/v1/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if id != "" {
		req.SetBasicAuth(url.QueryEscape(id), url.QueryEscape(secret))
	}
	rec := httptest.NewRecorder()
	h.Token(rec, req)
	return rec
}

func codeForm(code string) url.Values {
	return url.Values{
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {svcRedirect},
		"code":          {code},
		"code_verifier": {testVerifier},
	}
}

func refreshForm(refresh string) url.Values {
	return url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}}
}

type svcTokens struct {
	AccessToken  string `json:"access_token"`
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Error        string `json:"error"`
}

func decodeTokens(t *testing.T, rec *httptest.ResponseRecorder) svcTokens {
	t.Helper()
	var tok svcTokens
	if err := json.Unmarshal(rec.Body.Bytes(), &tok); err != nil {
		t.Fatalf("token json: %v (%s)", err, rec.Body)
	}
	return tok
}

// fetchJWKS reads the published keys the way a service does and returns a
// keyfunc over them.
func fetchJWKS(t *testing.T, h *Handler) jwt.Keyfunc {
	t.Helper()
	rec := httptest.NewRecorder()
	h.JWKS(rec, httptest.NewRequest("GET", "/api/v1/oauth/jwks", nil))
	var doc struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	return func(tok *jwt.Token) (any, error) {
		kid, _ := tok.Header["kid"].(string)
		for _, k := range doc.Keys {
			if k.Kid != kid {
				continue
			}
			pub, err := jwkPublic(k)
			if err != nil {
				return nil, err
			}
			return pub, nil
		}
		return nil, jwt.ErrTokenUnverifiable
	}
}

func parseIDToken(t *testing.T, kf jwt.Keyfunc, raw string) (*IDTokenClaims, *jwt.Token) {
	t.Helper()
	c := &IDTokenClaims{}
	tok, err := jwt.ParseWithClaims(raw, c, kf, jwt.WithValidMethods([]string{"ES256"}),
		jwt.WithAudience(svcID), jwt.WithIssuer("https://ops.example.com/api/v1/oauth"))
	if err != nil {
		t.Fatalf("id_token does not verify against the JWKS: %v", err)
	}
	return c, tok
}

func TestServiceFullFlow(t *testing.T) {
	f := newOIDCFixture(t)

	// The login page is the OpsCore form, worded for a service.
	rec := httptest.NewRecorder()
	f.h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+svcAuthzQuery().Encode(), nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Warehouse App") || !strings.Contains(rec.Body.String(), `name="nonce"`) {
		t.Fatalf("login page: %d", rec.Code)
	}

	code := f.svcCode(t)
	if got := f.dir.lastLogin(); got != svcaccess.LoginOK {
		t.Errorf("journal = %q, want ok", got)
	}
	rec = svcTokenReq(f.h, codeForm(code), svcID, svcSecret)
	if rec.Code != http.StatusOK {
		t.Fatalf("token: %d %s", rec.Code, rec.Body)
	}
	tok := decodeTokens(t, rec)
	if tok.TokenType != "Bearer" || tok.ExpiresIn != 900 || tok.IDToken == "" || tok.RefreshToken == "" {
		t.Fatalf("tokens = %+v", tok)
	}

	kf := fetchJWKS(t, f.h)
	id, parsed := parseIDToken(t, kf, tok.IDToken)
	if parsed.Header["kid"] != f.keys.signerKID {
		t.Errorf("kid = %v", parsed.Header["kid"])
	}
	if id.Subject != "U1" || id.Nonce != svcNonce || id.Role != "manager" || id.Email != "user@example.com" ||
		id.OneCRef != "8f2c1d7e-0000-1111-2222-333344445555" || id.Name == "" {
		t.Errorf("id_token = %+v", id)
	}

	ac := &ServiceAccessClaims{}
	at, err := jwt.ParseWithClaims(tok.AccessToken, ac, kf, jwt.WithValidMethods([]string{"ES256"}), jwt.WithAudience(svcID))
	if err != nil {
		t.Fatalf("access token: %v", err)
	}
	if ac.Role != "manager" || ac.Subject != "U1" || ac.ID == "" || at.Header["typ"] != "at+jwt" {
		t.Errorf("access = %+v %v", ac, at.Header)
	}
	// Not an OpsCore credential: the HS256 secret does not verify it.
	if _, err := jwt.Parse(tok.AccessToken, func(*jwt.Token) (any, error) {
		return []byte(f.h.cfg.JWT.Secret), nil
	}, jwt.WithValidMethods([]string{"HS256"})); err == nil {
		t.Error("service access token verified with the OpsCore secret")
	}

	// Refresh: a new pair, the role as it is now.
	f.dir.setGrant("U1", "admin")
	rec = svcTokenReq(f.h, refreshForm(tok.RefreshToken), svcID, svcSecret)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body)
	}
	next := decodeTokens(t, rec)
	id, _ = parseIDToken(t, kf, next.IDToken)
	if id.Role != "admin" || id.Nonce != "" {
		t.Errorf("after role change: %+v", id)
	}
	// Rotation: the spent token is refused, its successor works.
	if rec := svcTokenReq(f.h, refreshForm(tok.RefreshToken), svcID, svcSecret); rec.Code != http.StatusBadRequest {
		t.Errorf("a spent refresh token renewed again: %d", rec.Code)
	}
	if next.RefreshToken == tok.RefreshToken {
		t.Fatal("the successor equals the spent token")
	}
	tok = next

	// Revoked access → invalid_grant at the next refresh.
	f.dir.setGrant("U1", "")
	rec = svcTokenReq(f.h, refreshForm(tok.RefreshToken), svcID, svcSecret)
	if rec.Code != http.StatusBadRequest || decodeTokens(t, rec).Error != "invalid_grant" {
		t.Errorf("refresh after revoke: %d %s", rec.Code, rec.Body)
	}
	f.dir.setGrant("U1", "manager")

	// Deactivation (what onecsync does) → invalid_grant.
	u := f.users["user@example.com"]
	u.AccountState = auth.AccountInactive
	u.SessionVersion++
	f.users["user@example.com"] = u
	rec = svcTokenReq(f.h, refreshForm(tok.RefreshToken), svcID, svcSecret)
	if rec.Code != http.StatusBadRequest || decodeTokens(t, rec).Error != "invalid_grant" {
		t.Errorf("refresh after deactivation: %d %s", rec.Code, rec.Body)
	}
	// Active again but the sessions were revoked (sv moved): still refused.
	u.AccountState = auth.AccountActive
	f.users["user@example.com"] = u
	rec = svcTokenReq(f.h, refreshForm(tok.RefreshToken), svcID, svcSecret)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("refresh across a session revocation: %d", rec.Code)
	}
}

func TestServiceRefusals(t *testing.T) {
	f := newOIDCFixture(t)

	t.Run("wrong secret", func(t *testing.T) {
		rec := svcTokenReq(f.h, codeForm(f.svcCode(t)), svcID, "wrong")
		if rec.Code != http.StatusUnauthorized || decodeTokens(t, rec).Error != "invalid_client" ||
			rec.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("no client authentication", func(t *testing.T) {
		form := codeForm(f.svcCode(t))
		form.Set("client_id", svcID)
		rec := svcTokenReq(f.h, form, "", "")
		if rec.Code != http.StatusUnauthorized || decodeTokens(t, rec).Error != "invalid_client" {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("foreign redirect URI", func(t *testing.T) {
		q := svcAuthzQuery()
		q.Set("redirect_uri", "https://evil.example.com/cb")
		rec := httptest.NewRecorder()
		f.h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+q.Encode(), nil))
		if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
			t.Errorf("%d %q", rec.Code, rec.Header().Get("Location"))
		}
	})
	t.Run("redirect URI differs at the token endpoint", func(t *testing.T) {
		form := codeForm(f.svcCode(t))
		form.Set("redirect_uri", "https://warehouse-app.example.com/other")
		if rec := svcTokenReq(f.h, form, svcID, svcSecret); rec.Code != http.StatusBadRequest {
			t.Errorf("%d", rec.Code)
		}
	})
	t.Run("no PKCE", func(t *testing.T) {
		q := svcAuthzQuery()
		q.Del("code_challenge")
		q.Del("code_challenge_method")
		rec := httptest.NewRecorder()
		f.h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+q.Encode(), nil))
		if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "error=invalid_request") {
			t.Errorf("%d %q", rec.Code, rec.Header().Get("Location"))
		}
	})
	t.Run("wrong verifier", func(t *testing.T) {
		form := codeForm(f.svcCode(t))
		form.Set("code_verifier", "wrong-verifier-wrong-verifier-wrong-verifier")
		if rec := svcTokenReq(f.h, form, svcID, svcSecret); rec.Code != http.StatusBadRequest {
			t.Errorf("%d", rec.Code)
		}
	})
	t.Run("no openid scope", func(t *testing.T) {
		q := svcAuthzQuery()
		q.Set("scope", "profile")
		rec := httptest.NewRecorder()
		f.h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+q.Encode(), nil))
		if !strings.Contains(rec.Header().Get("Location"), "error=invalid_scope") {
			t.Errorf("%d %q", rec.Code, rec.Header().Get("Location"))
		}
	})
	for _, c := range []struct{ email, result string }{
		{"nogrant@example.com", svcaccess.LoginNoAccess},
		{"off@example.com", svcaccess.LoginInactive},
		{"nologin@example.com", svcaccess.LoginInactive},
	} {
		t.Run("access_denied "+c.email, func(t *testing.T) {
			loc := f.svcLogin(t, svcAuthzQuery(), c.email)
			if loc.Query().Get("error") != "access_denied" || loc.Query().Get("code") != "" || loc.Query().Get("state") != "st-1" ||
				!strings.HasPrefix(loc.String(), svcRedirect) {
				t.Errorf("redirect = %s", loc)
			}
			if got := f.dir.lastLogin(); got != c.result {
				t.Errorf("journal = %q, want %q", got, c.result)
			}
		})
	}
	t.Run("inactive service", func(t *testing.T) {
		s := f.dir.services[svcID]
		s.Active = false
		f.dir.services[svcID] = s
		defer func() { s.Active = true; f.dir.services[svcID] = s }()
		rec := httptest.NewRecorder()
		f.h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+svcAuthzQuery().Encode(), nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%d", rec.Code)
		}
	})
	t.Run("a service's code is not exchanged as a public client", func(t *testing.T) {
		form := codeForm(f.svcCode(t))
		form.Set("client_id", "client-1")
		form.Set("redirect_uri", testRedirect)
		if rec := svcTokenReq(f.h, form, "", ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	})
}

// A service refresh token never passes where OpsCore or MCP tokens are minted,
// and an MCP one never renews a service's.
func TestServiceRefreshConfined(t *testing.T) {
	f := newOIDCFixture(t)
	tok := decodeTokens(t, svcTokenReq(f.h, codeForm(f.svcCode(t)), svcID, svcSecret))

	rec := postForm(f.h.Token, "/api/v1/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {tok.RefreshToken}, "client_id": {"client-1"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("service refresh on the MCP path: %d %s", rec.Code, rec.Body)
	}
	mcpRefresh, err := auth.IssueClientRefresh([]byte(f.h.cfg.JWT.Secret), f.users["user@example.com"], f.h.cfg.JWT.RefreshTTL, "mcp", "client-1")
	if err != nil {
		t.Fatal(err)
	}
	if rec := svcTokenReq(f.h, refreshForm(mcpRefresh), svcID, svcSecret); rec.Code != http.StatusBadRequest {
		t.Errorf("MCP refresh on the service path: %d", rec.Code)
	}
	session, _ := auth.IssueRefresh([]byte(f.h.cfg.JWT.Secret), f.users["user@example.com"], f.h.cfg.JWT.RefreshTTL)
	if rec := svcTokenReq(f.h, refreshForm(session), svcID, svcSecret); rec.Code != http.StatusBadRequest {
		t.Errorf("session refresh on the service path: %d", rec.Code)
	}
}

func TestServiceRevoke(t *testing.T) {
	f := newOIDCFixture(t)
	tok := decodeTokens(t, svcTokenReq(f.h, codeForm(f.svcCode(t)), svcID, svcSecret))

	revoke := func(id, secret, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/oauth/revoke", strings.NewReader(url.Values{"token": {token}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if id != "" {
			req.SetBasicAuth(id, secret)
		}
		rec := httptest.NewRecorder()
		f.h.Revoke(rec, req)
		return rec
	}
	if rec := revoke("", "", tok.RefreshToken); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated revoke: %d", rec.Code)
	}
	if rec := revoke(svcID, "wrong", tok.RefreshToken); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong secret: %d", rec.Code)
	}
	if rec := revoke(svcID, svcSecret, "garbage"); rec.Code != http.StatusOK {
		t.Errorf("unknown token: %d", rec.Code)
	}
	if rec := revoke(svcID, svcSecret, tok.RefreshToken); rec.Code != http.StatusOK {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}
	if rec := svcTokenReq(f.h, refreshForm(tok.RefreshToken), svcID, svcSecret); rec.Code != http.StatusBadRequest {
		t.Errorf("revoked refresh still renews: %d", rec.Code)
	}
}

// Rotation: a token signed by the previous key verifies while that key is in
// the JWKS, and not once it is dropped.
func TestKeyRotation(t *testing.T) {
	f := newOIDCFixture(t)
	old := f.keys
	tok := decodeTokens(t, svcTokenReq(f.h, codeForm(f.svcCode(t)), svcID, svcSecret))

	next := NewKeySet(newKey(t), &old.signer.PublicKey)
	f.h.keys = next
	kf := fetchJWKS(t, f.h)
	if _, parsed := parseIDToken(t, kf, tok.IDToken); parsed.Header["kid"] != old.signerKID {
		t.Errorf("old token kid = %v", parsed.Header["kid"])
	}
	fresh := decodeTokens(t, svcTokenReq(f.h, codeForm(f.svcCode(t)), svcID, svcSecret))
	if _, parsed := parseIDToken(t, kf, fresh.IDToken); parsed.Header["kid"] != next.signerKID {
		t.Errorf("new token kid = %v, want the new key", parsed.Header["kid"])
	}

	f.h.keys = NewKeySet(next.signer)
	kf = fetchJWKS(t, f.h)
	if _, err := jwt.ParseWithClaims(tok.IDToken, &IDTokenClaims{}, kf, jwt.WithValidMethods([]string{"ES256"})); err == nil {
		t.Error("a token of a dropped key still verifies")
	}
}

func TestLoadKeySet(t *testing.T) {
	dir := t.TempDir()
	k1, k2 := newKey(t), newKey(t)
	sec1, err := x509.MarshalECPrivateKey(k1)
	if err != nil {
		t.Fatal(err)
	}
	pub2, err := x509.MarshalPKIXPublicKey(&k2.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	signer := filepath.Join(dir, "a.pem")
	// openssl ecparam -genkey writes the parameters block first.
	_ = os.WriteFile(signer, append([]byte("-----BEGIN EC PARAMETERS-----\nBggqhkjOPQMBBw==\n-----END EC PARAMETERS-----\n"),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: sec1})...), 0o600)
	retired := filepath.Join(dir, "b.pub.pem")
	_ = os.WriteFile(retired, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub2}), 0o600)

	ks, err := LoadKeySet([]string{signer, " ", retired})
	if err != nil {
		t.Fatal(err)
	}
	if len(ks.public) != 2 || ks.signerKID != thumbprint(&k1.PublicKey) {
		t.Errorf("keys = %d, kid %s", len(ks.public), ks.signerKID)
	}
	if ks, err := LoadKeySet([]string{""}); ks != nil || err != nil {
		t.Errorf("empty list: %v %v", ks, err)
	}
	if _, err := LoadKeySet([]string{retired}); err == nil {
		t.Error("a public key accepted as the signer")
	}
	if _, err := LoadKeySet([]string{filepath.Join(dir, "missing.pem")}); err == nil {
		t.Error("a missing file accepted")
	}
}

// The MCP flow is unchanged with OIDC switched on: same metadata promises it
// relies on, same public-client exchange, same HS256 MCP-scoped token.
func TestMCPFlowWithOIDCOn(t *testing.T) {
	f := newOIDCFixture(t)
	code := obtainCode(t, f.h)
	rec := tokenExchange(f.h, code, testVerifier)
	if rec.Code != http.StatusOK {
		t.Fatalf("mcp token: %d %s", rec.Code, rec.Body)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tok)
	if tok.IDToken != "" {
		t.Error("an MCP client got an id_token")
	}
	if _, err := jwt.Parse(tok.AccessToken, func(*jwt.Token) (any, error) {
		return []byte(f.h.cfg.JWT.Secret), nil
	}, jwt.WithValidMethods([]string{"HS256"})); err != nil {
		t.Errorf("MCP access token is not the HS256 one: %v", err)
	}

	rec = httptest.NewRecorder()
	f.h.AuthServerMetadata(rec, httptest.NewRequest("GET", "/.well-known/openid-configuration", nil))
	var md map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &md)
	if md["jwks_uri"] != "https://ops.example.com/api/v1/oauth/jwks" || md["issuer"] != "https://ops.example.com/api/v1/oauth" {
		t.Errorf("metadata = %v", md)
	}
	for _, want := range []string{"mcp", "openid"} {
		if !strings.Contains(strings.Join(toStrings(md["scopes_supported"]), " "), want) {
			t.Errorf("scopes_supported lacks %s", want)
		}
	}
	if m := toStrings(md["token_endpoint_auth_methods_supported"]); len(m) != 2 || m[0] != "none" {
		t.Errorf("auth methods = %v", m)
	}

	// Off: the document is what it was.
	rec = httptest.NewRecorder()
	fixtureHandler(t).AuthServerMetadata(rec, httptest.NewRequest("GET", "/.well-known/openid-configuration", nil))
	md = map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &md)
	if _, ok := md["jwks_uri"]; ok {
		t.Error("jwks_uri advertised with no signing key")
	}
	if s := toStrings(md["scopes_supported"]); len(s) != 1 || s[0] != "mcp" {
		t.Errorf("scopes = %v", s)
	}
}

func toStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

// An MCP client that sends its id as Basic with an empty secret is still a
// public client: the header doesn't route it to the service path.
func TestMCPClientWithBasicHeader(t *testing.T) {
	for _, oidc := range []bool{false, true} {
		h := fixtureHandler(t)
		if oidc {
			h = newOIDCFixture(t).h
		}
		code := obtainCode(t, h)
		form := url.Values{
			"grant_type": {"authorization_code"}, "redirect_uri": {testRedirect}, "client_id": {"client-1"},
			"code": {code}, "code_verifier": {testVerifier},
		}
		if rec := svcTokenReq(h, form, "client-1", ""); rec.Code != http.StatusOK {
			t.Errorf("oidc=%v: %d %s", oidc, rec.Code, rec.Body)
		}
	}
}

// With MCP off the server is mounted for services only: an MCP client is
// refused and no registration endpoint is advertised.
func TestServicesOnlyWithMCPOff(t *testing.T) {
	f := newOIDCFixture(t)
	f.h.cfg.MCP.Enabled = false

	rec := httptest.NewRecorder()
	f.h.AuthorizePage(rec, httptest.NewRequest("GET", "/api/v1/oauth/authorize?"+authzQuery().Encode(), nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("MCP authorize with MCP off: %d", rec.Code)
	}
	if rec := tokenExchange(f.h, "x", testVerifier); rec.Code != http.StatusUnauthorized {
		t.Errorf("MCP token with MCP off: %d", rec.Code)
	}
	if rec := svcTokenReq(f.h, codeForm(f.svcCode(t)), svcID, svcSecret); rec.Code != http.StatusOK {
		t.Errorf("service with MCP off: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	f.h.AuthServerMetadata(rec, httptest.NewRequest("GET", "/.well-known/openid-configuration", nil))
	if strings.Contains(rec.Body.String(), "registration_endpoint") {
		t.Error("registration advertised with MCP off")
	}
}
