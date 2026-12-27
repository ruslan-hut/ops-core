package oauth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/svcaccess"
)

// ScopeService confines a refresh token issued to a service client: it renews
// only that service's tokens, here, and never passes at /auth/refresh or the
// MCP refresh.
const ScopeService = "svc"

// serviceScope is the scope a service's tokens are granted.
const serviceScope = "openid profile email"

var dynamicClientID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// serviceClient returns the service with client_id id, nil when id names no
// service (an MCP client, or OIDC is off).
func (h *Handler) serviceClient(r *http.Request, id string) (*svcaccess.Service, error) {
	// A dynamically registered MCP client's id (32 hex) is never a service's:
	// no lookup, so the MCP flow doesn't depend on the services collection.
	if h.services == nil || id == "" || dynamicClientID.MatchString(id) {
		return nil, nil
	}
	s, err := h.services.Service(r.Context(), id)
	if errors.Is(err, svcaccess.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// recordLogin journals a sign-in attempt to a service. A journal that can't be
// written doesn't stop the sign-in; it is logged.
func (h *Handler) recordLogin(r *http.Request, clientID string, u auth.User, result string) {
	err := h.services.Record(r.Context(), svcaccess.Event{
		Kind: svcaccess.EventLogin, ClientID: clientID, UserID: u.ID, UserName: u.Name, Result: result,
	})
	if err != nil {
		slog.Warn("oidc.journal", "client", clientID, "user", u.ID, "err", err)
	}
}

// serviceLogin finishes the sign-in form for a service once the password is
// right: an account that can't sign in, or has no access to this service, is
// sent back with access_denied — the redirect URI is already checked.
func (h *Handler) serviceLogin(w http.ResponseWriter, r *http.Request, p authzParams, svc *svcaccess.Service, u auth.User) {
	if !u.CanLogin() {
		h.recordLogin(r, svc.ID, u, svcaccess.LoginInactive)
		h.redirectError(w, r, p, "access_denied", "the account is deactivated")
		return
	}
	if u.MustChangePassword {
		h.renderForm(w, Client{Name: svc.Name}, true, p, u.Email, "Спершу змініть тимчасовий пароль в OpsCore, потім поверніться сюди.")
		return
	}
	_, ok, err := h.services.Grant(r.Context(), u.ID, svc.ID)
	if err != nil {
		h.renderFatal(w, "Сервіс тимчасово недоступний. Спробуйте пізніше.")
		return
	}
	if !ok {
		h.recordLogin(r, svc.ID, u, svcaccess.LoginNoAccess)
		h.redirectError(w, r, p, "access_denied", "no access to this service")
		return
	}
	code := h.codes.issue(authCode{
		clientID:    svc.ID,
		redirectURI: p.RedirectURI,
		challenge:   p.Challenge,
		userID:      u.ID,
		service:     true,
		nonce:       p.Nonce,
	})
	if code == "" {
		h.renderFatal(w, "Сервіс тимчасово недоступний. Спробуйте пізніше.")
		return
	}
	h.recordLogin(r, svc.ID, u, svcaccess.LoginOK)
	h.redirectBack(w, r, p, url.Values{"code": {code}})
}

// clientAuth authenticates a service client on the token and revocation
// endpoints (client_secret_basic). It answers nil, true for a request that
// names no service — an MCP client's, left to the public-client path as
// before, Basic header or not — and writes the error itself when it answers
// false.
func (h *Handler) clientAuth(w http.ResponseWriter, r *http.Request) (*svcaccess.Service, bool) {
	id, secret, basic := r.BasicAuth()
	if !basic {
		// A service must authenticate: naming one without its secret is refused
		// here, not read as a public client.
		svc, err := h.serviceClient(r, r.PostForm.Get("client_id"))
		if err != nil {
			oauthError(w, http.StatusInternalServerError, "server_error", "lookup failed")
			return nil, false
		}
		if svc != nil {
			invalidClient(w, "client authentication required (client_secret_basic)")
			return nil, false
		}
		return nil, true
	}
	// RFC 6749 §2.3.1: both halves are form-urlencoded before Basic encoding.
	if v, err := url.QueryUnescape(id); err == nil {
		id = v
	}
	if v, err := url.QueryUnescape(secret); err == nil {
		secret = v
	}
	if form := r.PostForm.Get("client_id"); form != "" && form != id {
		oauthError(w, http.StatusBadRequest, "invalid_request", "client_id differs from the authenticated client")
		return nil, false
	}
	svc, err := h.serviceClient(r, id)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "lookup failed")
		return nil, false
	}
	if svc == nil {
		return nil, true
	}
	if !svc.Active || !svc.CheckSecret(secret) {
		invalidClient(w, "client authentication failed")
		return nil, false
	}
	return svc, true
}

func invalidClient(w http.ResponseWriter, desc string) {
	w.Header().Set("WWW-Authenticate", `Basic realm="OpsCore"`)
	oauthError(w, http.StatusUnauthorized, "invalid_client", desc)
}

func (h *Handler) serviceAuthorizationCode(w http.ResponseWriter, r *http.Request, svc *svcaccess.Service) {
	code := r.PostForm.Get("code")
	verifier := r.PostForm.Get("code_verifier")
	if code == "" || verifier == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "code and code_verifier are required")
		return
	}
	ac, ok := h.codes.consume(code)
	if !ok {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "authorization code is invalid, expired or already used")
		return
	}
	if !ac.service || ac.clientID != svc.ID || ac.redirectURI != r.PostForm.Get("redirect_uri") {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "code was issued to a different client or redirect_uri")
		return
	}
	sum := sha256.Sum256([]byte(verifier))
	if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(ac.challenge)) != 1 {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "PKCE verification failed")
		return
	}
	u, role, ok := h.serviceUser(w, r, svc, ac.userID)
	if !ok {
		return
	}
	h.writeServiceTokens(w, u, svc, role, ac.nonce)
}

func (h *Handler) serviceRefresh(w http.ResponseWriter, r *http.Request, svc *svcaccess.Service) {
	refresh := r.PostForm.Get("refresh_token")
	if refresh == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "refresh_token is required")
		return
	}
	claims, err := auth.ParseRefresh(h.jwtSecret(), refresh)
	if err != nil || claims.TokenScope != ScopeService || claims.ClientID != svc.ID {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "refresh token is invalid or expired")
		return
	}
	revoked, err := h.users.RefreshRevoked(r.Context(), refresh)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "lookup failed")
		return
	}
	if revoked {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "refresh token is invalid or expired")
		return
	}
	u, role, ok := h.serviceUser(w, r, svc, claims.Subject)
	if !ok {
		return
	}
	if !auth.SessionLive(u, claims) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "refresh token is invalid or expired")
		return
	}
	// Rotation: the presented token is spent. A copy taken earlier then fails
	// here instead of living on for the token's whole life, and a sign-out
	// through /revoke with the latest token ends the session.
	if claims.ExpiresAt != nil {
		if err := h.users.RevokeRefresh(r.Context(), refresh, claims.ExpiresAt.Time); err != nil {
			oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "revocation store failed")
			return
		}
	}
	h.writeServiceTokens(w, u, svc, role, "")
}

// serviceUser is the person a service token is for, as they stand now: their
// account active and their access to the service still granted, with the role
// it gives today. Any "no" is invalid_grant — that is what ends a deactivated
// or revoked person's session in the service at its next refresh.
func (h *Handler) serviceUser(w http.ResponseWriter, r *http.Request, svc *svcaccess.Service, userID string) (auth.User, string, bool) {
	u, err := h.users.FindByID(r.Context(), userID)
	if err != nil || !u.CanLogin() {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "user no longer exists or is deactivated")
		return auth.User{}, "", false
	}
	g, ok, err := h.services.Grant(r.Context(), u.ID, svc.ID)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "lookup failed")
		return auth.User{}, "", false
	}
	if !ok {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "no access to this service")
		return auth.User{}, "", false
	}
	return u, g.Role, true
}

// ServiceAccessClaims is the body of a service's access token.
type ServiceAccessClaims struct {
	ClientID string `json:"client_id"`
	Role     string `json:"role"`
	jwt.RegisteredClaims
}

// IDTokenClaims is the body of a service's id_token.
type IDTokenClaims struct {
	Nonce   string `json:"nonce,omitempty"`
	Email   string `json:"email,omitempty"`
	Name    string `json:"name,omitempty"`
	OneCRef string `json:"onec_ref,omitempty"`
	Role    string `json:"role"`
	jwt.RegisteredClaims
}

func (h *Handler) writeServiceTokens(w http.ResponseWriter, u auth.User, svc *svcaccess.Service, role, nonce string) {
	now := time.Now()
	ttl := h.cfg.OIDC.AccessTTL
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	reg := jwt.RegisteredClaims{
		Issuer:    h.authBase(),
		Subject:   u.ID,
		Audience:  jwt.ClaimStrings{svc.ID},
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
	}
	accessReg := reg
	accessReg.ID = randomToken(16)
	if accessReg.ID == "" {
		oauthError(w, http.StatusInternalServerError, "server_error", "failed to issue token")
		return
	}
	access, err := h.keys.sign(ServiceAccessClaims{ClientID: svc.ID, Role: role, RegisteredClaims: accessReg}, "at+jwt")
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "failed to issue token")
		return
	}
	idToken, err := h.keys.sign(IDTokenClaims{
		Nonce: nonce, Email: u.Email, Name: u.Name, OneCRef: u.OneCRef, Role: role, RegisteredClaims: reg,
	}, "JWT")
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "failed to issue token")
		return
	}
	refreshTTL := h.cfg.OIDC.RefreshTTL
	if refreshTTL <= 0 {
		refreshTTL = h.cfg.JWT.RefreshTTL
	}
	refresh, err := auth.IssueRotatingRefresh(h.jwtSecret(), u, refreshTTL, ScopeService, svc.ID)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "failed to issue refresh token")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int64(ttl / time.Second),
		"refresh_token": refresh,
		"id_token":      idToken,
		"scope":         serviceScope,
	})
}

// Revoke is POST /oauth/revoke (RFC 7009), a service signing a person out: its
// refresh token joins the revoked list until it would have expired. Only a
// service's own refresh tokens are revoked here; anything else is answered 200
// and left alone, as the RFC asks, so the answer tells nothing about a token.
// Access tokens are short and not revocable.
func (h *Handler) Revoke(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "body must be application/x-www-form-urlencoded")
		return
	}
	svc, ok := h.clientAuth(w, r)
	if !ok {
		return
	}
	if svc == nil {
		invalidClient(w, "client authentication required (client_secret_basic)")
		return
	}
	token := r.PostForm.Get("token")
	if token == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "token is required")
		return
	}
	claims, err := auth.ParseRefresh(h.jwtSecret(), token)
	if err == nil && claims.TokenScope == ScopeService && claims.ClientID == svc.ID && claims.ExpiresAt != nil {
		if err := h.users.RevokeRefresh(r.Context(), token, claims.ExpiresAt.Time); err != nil {
			oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "revocation store failed")
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}
