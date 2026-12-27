package oauth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Token is POST /oauth/token — the exchange endpoint for both grants.
// Success responses are ordinary OpsCore token pairs in OAuth clothing.
func (h *Handler) Token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "body must be application/x-www-form-urlencoded")
		return
	}
	svc, ok := h.clientAuth(w, r)
	if !ok {
		return
	}
	if svc != nil {
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			h.serviceAuthorizationCode(w, r, svc)
		case "refresh_token":
			h.serviceRefresh(w, r, svc)
		default:
			oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "supported: authorization_code, refresh_token")
		}
		return
	}
	if !h.cfg.MCP.Enabled {
		invalidClient(w, "unknown client")
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		h.tokenAuthorizationCode(w, r)
	case "refresh_token":
		h.tokenRefresh(w, r)
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "supported: authorization_code, refresh_token")
	}
}

func (h *Handler) tokenAuthorizationCode(w http.ResponseWriter, r *http.Request) {
	clientID := r.PostForm.Get("client_id")
	code := r.PostForm.Get("code")
	verifier := r.PostForm.Get("code_verifier")
	redirectURI := r.PostForm.Get("redirect_uri")
	if clientID == "" || code == "" || verifier == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "client_id, code and code_verifier are required")
		return
	}
	if _, err := h.clients.Get(r.Context(), clientID); err != nil {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "unknown client_id")
		return
	}

	ac, ok := h.codes.consume(code)
	if !ok {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "authorization code is invalid, expired or already used")
		return
	}
	// The code is consumed above regardless of what follows — a failed
	// binding check must burn it, or a stolen code could be retried.
	// The redirect URI is required here because the request carried it (RFC 6749
	// 4.1.3): validateAuthz refuses a request without a registered one.
	if ac.service || ac.clientID != clientID || ac.redirectURI != redirectURI {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "code was issued to a different client or redirect_uri")
		return
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(computed), []byte(ac.challenge)) != 1 {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "PKCE verification failed")
		return
	}

	u, err := h.users.FindByID(r.Context(), ac.userID)
	if err != nil || !u.CanLogin() {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "user no longer exists or is deactivated")
		return
	}
	h.writeTokenPair(w, u, clientID)
}

func (h *Handler) tokenRefresh(w http.ResponseWriter, r *http.Request) {
	refresh := r.PostForm.Get("refresh_token")
	if refresh == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "refresh_token is required")
		return
	}
	claims, err := auth.ParseRefresh(h.jwtSecret(), refresh)
	// An unscoped token is either a browser session's or one OAuth issued before
	// its refresh tokens carried a scope. Renewing it is safe either way: what
	// comes out is MCP-only. Remove the empty case after the last of them expires.
	if err != nil || (claims.TokenScope != "" && claims.TokenScope != httpx.ScopeMCP) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "refresh token is invalid or expired")
		return
	}
	// A token renews for the client it was issued to. A client that names none is
	// let through: the id is public, so insisting wouldn't stop a thief, and a
	// connector that omits it would lose its connection at every renewal.
	clientID := r.PostForm.Get("client_id")
	if claims.ClientID != "" && clientID != "" && clientID != claims.ClientID {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "refresh token was issued to a different client")
		return
	}
	if claims.ClientID != "" {
		clientID = claims.ClientID
	}
	u, err := h.users.FindByID(r.Context(), claims.Subject)
	if err != nil || !u.CanLogin() {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "user no longer exists or is deactivated")
		return
	}
	revoked, err := h.users.RefreshRevoked(r.Context(), refresh)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "lookup failed")
		return
	}
	if revoked || !auth.SessionLive(u, claims) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "refresh token is invalid or expired")
		return
	}
	h.writeTokenPair(w, u, clientID)
}

// writeTokenPair issues the access + refresh tokens and wraps them in the
// RFC 6749 §5.1 response shape. The access token is MCP-scoped
// (httpx.ScopeMCP): it authenticates the caller on /api/v1/mcp only, which
// is exactly the access the consent page and the "mcp" scope advertise —
// it must not become a full-authority API credential.
func (h *Handler) writeTokenPair(w http.ResponseWriter, u auth.User, clientID string) {
	access, err := auth.IssueScopedAccess(h.jwtSecret(), u, h.cfg.JWT.AccessTTL, h.scope, httpx.ScopeMCP)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "failed to issue token")
		return
	}
	refresh, err := auth.IssueClientRefresh(h.jwtSecret(), u, h.cfg.JWT.RefreshTTL, httpx.ScopeMCP, clientID)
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
		"expires_in":    int64(h.cfg.JWT.AccessTTL / time.Second),
		"refresh_token": refresh,
	})
}
