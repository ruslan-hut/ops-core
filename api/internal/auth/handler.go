package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/config"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mailer"
)

type Handler struct {
	cfg       *config.Config
	repo      *Repo
	resetRepo *ResetRepo
	mail      *mailer.Client
	lockout   *Lockout
	// scope resolves the caller's position in the org tree at token-issue
	// time. Nil before the first 1C sync, which yields an empty scope —
	// no department reads, no chief authority. Fails closed.
	scope ScopeResolver
}

func NewHandler(cfg *config.Config, repo *Repo, resetRepo *ResetRepo, mail *mailer.Client) *Handler {
	return &Handler{
		cfg:       cfg,
		repo:      repo,
		resetRepo: resetRepo,
		mail:      mail,
		lockout:   NewLockout(),
	}
}

// WithScopeResolver attaches the org-tree resolver. Separate from the
// constructor so the existing call sites stay valid and the dependency is
// visibly optional.
func (h *Handler) WithScopeResolver(res ScopeResolver) *Handler {
	h.scope = res
	return h
}

// Lockout exposes the handler's brute-force lockout so a second login
// surface (the OAuth authorize form) can share the same per-email state.
// Without sharing, an attacker gets the lockout schedule once per surface
// and an admin password reset clears only one of them.
func (h *Handler) Lockout() *Lockout { return h.lockout }

func (h *Handler) jwtSecret() []byte { return []byte(h.cfg.JWT.Secret) }

type loginReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// sessionUser is the stored user record plus the two tree-derived fields the
// client needs: where this person sits, and what they run.
//
// Neither is stored on the user — they are derived from the org tree at
// token-issue time (see the package docs on why nothing derived is persisted).
// They were reaching the browser only inside the signed JWT, which the client
// does not decode, so `isChief` — a length check on `scope` — was false for
// every real chief and the whole management tier of the sidebar stayed hidden.
// Mirroring them here keeps the token the authority and this the presentation
// copy; the server never trusts what comes back.
type sessionUser struct {
	User
	UnitID string   `json:"unitId,omitempty"`
	Scope  []string `json:"scope,omitempty"`
	Dept   []string `json:"dept,omitempty"`
	Lead   []string `json:"lead,omitempty"`
	// SeesEverything — they head every root unit (SeesEverything), so they
	// read every open task, one under no unit too (tasks.CanView). The client
	// mirrors reading rights with it; the server decides from the tree per
	// request.
	SeesEverything bool `json:"seesEverything,omitempty"`
}

// rootsLookup is the part of the org resolver that names the root units.
type rootsLookup interface {
	Roots() []string
	Populated() bool
}

// withScope resolves u's position in the org tree for the response body. Every
// handler that hands the client a user record goes through this, so login,
// refresh, change-password and /auth/me cannot drift into different answers.
func (h *Handler) withScope(u User) sessionUser {
	org := ResolveScope(u, h.scope)
	out := sessionUser{User: u, UnitID: org.UnitID, Scope: org.Scope, Dept: org.Dept, Lead: org.Lead}
	if t, ok := h.scope.(rootsLookup); ok && t.Populated() {
		out.SeesEverything = SeesEverything(&httpx.Claims{Scope: org.Scope}, t.Roots())
	}
	return out
}

type loginResp struct {
	Token        string      `json:"token"`
	RefreshToken string      `json:"refreshToken"`
	ExpiresIn    int64       `json:"expiresIn"`
	User         sessionUser `json:"user"`
}

// Login verifies email + password via bcrypt and issues access/refresh tokens.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Email == "" || req.Password == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_fields", "email and password required", nil)
		return
	}

	if locked, retryAfter := h.lockout.Check(req.Email); locked {
		secs := int(retryAfter.Seconds())
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		httpx.Error(w, http.StatusTooManyRequests, "account_locked",
			"Забагато невдалих спроб. Спробуйте пізніше.",
			map[string]any{"retryAfter": secs})
		return
	}

	u, err := h.repo.FindByEmail(r.Context(), req.Email)
	if err != nil {
		h.lockout.RecordFail(req.Email)
		// same message for not-found + bad-password to avoid user enumeration
		httpx.Error(w, http.StatusUnauthorized, "bad_credentials", "Невірний email або пароль", nil)
		return
	}
	if err := VerifyPassword(u.PinHash, req.Password); err != nil {
		h.lockout.RecordFail(req.Email)
		httpx.Error(w, http.StatusUnauthorized, "bad_credentials", "Невірний email або пароль", nil)
		return
	}
	h.lockout.Reset(req.Email)

	// Checked only after the password verifies: an unauthenticated caller
	// must not be able to probe which addresses exist or what state they
	// are in. Once credentials are proven, saying "disabled" is both safe
	// and the only useful answer.
	if !u.CanLogin() {
		httpx.Error(w, http.StatusForbidden, "account_disabled",
			"Обліковий запис деактивований. Зверніться до адміністратора.", nil)
		return
	}

	access, err := IssueAccess(h.jwtSecret(), u, h.cfg.JWT.AccessTTL, h.scope)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "token_error", "failed to issue token", nil)
		return
	}
	refresh, err := IssueRefresh(h.jwtSecret(), u, h.cfg.JWT.RefreshTTL)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "token_error", "failed to issue refresh", nil)
		return
	}

	h.touchSeen(r.Context(), u.ID)
	httpx.JSON(w, http.StatusOK, loginResp{
		Token:        access,
		RefreshToken: refresh,
		ExpiresIn:    int64(h.cfg.JWT.AccessTTL / time.Second),
		User:         h.withScope(u),
	})
}

// touchSeen stamps the person's last activity. Best effort: a sign-in must
// not fail because the stamp did.
func (h *Handler) touchSeen(ctx context.Context, id string) {
	if err := h.repo.TouchSeen(ctx, id, time.Now().UTC()); err != nil {
		slog.Warn("auth.touch_seen_failed", "user", id, "err", err)
	}
}

type refreshReq struct {
	RefreshToken string `json:"refreshToken"`
}

// Refresh exchanges a valid refresh token for a new access token.
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshReq
	if err := httpx.DecodeJSON(w, r, &req); err != nil || req.RefreshToken == "" {
		httpx.Error(w, http.StatusBadRequest, "invalid_json", "refreshToken required", nil)
		return
	}
	claims, err := parseSessionRefresh(h.jwtSecret(), req.RefreshToken)
	if err != nil {
		httpx.Error(w, http.StatusUnauthorized, "invalid_refresh", "invalid or expired refresh token", nil)
		return
	}
	u, err := h.repo.FindByID(r.Context(), claims.Subject)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.Error(w, http.StatusUnauthorized, "user_gone", "user no longer exists", nil)
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	// Refresh tokens live 30 days, so without this check a person
	// deactivated in 1C would keep minting fresh access tokens for a month
	// after they left.
	if !u.CanLogin() {
		httpx.Error(w, http.StatusForbidden, "account_disabled", "account is deactivated", nil)
		return
	}
	revoked, err := h.repo.RefreshRevoked(r.Context(), req.RefreshToken)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	if revoked || !SessionLive(u, claims) {
		httpx.Error(w, http.StatusUnauthorized, "invalid_refresh", "invalid or expired refresh token", nil)
		return
	}
	access, err := IssueAccess(h.jwtSecret(), u, h.cfg.JWT.AccessTTL, h.scope)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "token_error", "failed to issue token", nil)
		return
	}
	h.touchSeen(r.Context(), u.ID)
	httpx.JSON(w, http.StatusOK, map[string]any{
		"token":     access,
		"expiresIn": int64(h.cfg.JWT.AccessTTL / time.Second),
		"user":      h.withScope(u),
	})
}

type logoutReq struct {
	RefreshToken string `json:"refreshToken"`
}

// Logout ends this session and no other: the caller's other devices and OAuth
// connections go on. The access token runs to its expiry. Answers 204 whatever
// it is sent, because the client signs out either way; a token that isn't the
// caller's is ignored.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	defer w.WriteHeader(http.StatusNoContent)
	var req logoutReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil || req.RefreshToken == "" {
		return
	}
	c, ok := httpx.FromContext(r.Context())
	if !ok {
		return
	}
	claims, err := ParseRefresh(h.jwtSecret(), req.RefreshToken)
	if err != nil || claims.Subject != c.UserID || claims.ExpiresAt == nil {
		return
	}
	if err := h.repo.RevokeRefresh(r.Context(), req.RefreshToken, claims.ExpiresAt.Time); err != nil {
		slog.Error("logout.revoke", "user", c.UserID, "err", err)
	}
}

type changePasswordReq struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

type changePasswordResp struct {
	Token        string      `json:"token"`
	RefreshToken string      `json:"refreshToken"`
	ExpiresIn    int64       `json:"expiresIn"`
	User         sessionUser `json:"user"`
}

// ChangePassword lets the authenticated user replace their password. Verifies
// the current password, enforces min length on the new one, and clears the
// must_change_password flag. Returns a fresh token pair so the new claims
// (notably the cleared MustChangePassword) take effect immediately.
func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	c, ok := httpx.FromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	var req changePasswordReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.CurrentPassword == "" || req.NewPassword == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_fields", "current and new password required", nil)
		return
	}
	if len(req.NewPassword) < MinPasswordLen {
		httpx.Error(w, http.StatusBadRequest, "weak_password", "new password must be at least 8 characters", nil)
		return
	}
	if req.NewPassword == req.CurrentPassword {
		httpx.Error(w, http.StatusBadRequest, "same_password", "new password must differ from current", nil)
		return
	}

	u, err := h.repo.FindByID(r.Context(), c.UserID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return
	}
	if err := VerifyPassword(u.PinHash, req.CurrentPassword); err != nil {
		httpx.Error(w, http.StatusUnauthorized, "bad_credentials", "current password is wrong", nil)
		return
	}
	hash, err := HashPassword(req.NewPassword)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "hash_error", "failed to hash password", nil)
		return
	}
	// Every other session ends here: whoever else holds a token loses it with
	// the password. The caller gets a new pair below.
	if err := h.repo.UpdateAndRevoke(r.Context(), u.ID, bson.M{
		"pin_hash":             hash,
		"must_change_password": false,
	}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	u.PinHash = hash
	u.MustChangePassword = false
	u.SessionVersion++

	access, err := IssueAccess(h.jwtSecret(), u, h.cfg.JWT.AccessTTL, h.scope)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "token_error", "failed to issue token", nil)
		return
	}
	refresh, err := IssueRefresh(h.jwtSecret(), u, h.cfg.JWT.RefreshTTL)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "token_error", "failed to issue refresh", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, changePasswordResp{
		Token:        access,
		RefreshToken: refresh,
		ExpiresIn:    int64(h.cfg.JWT.AccessTTL / time.Second),
		User:         h.withScope(u),
	})
}

type forgotPasswordReq struct {
	Email string `json:"email"`
}

// ForgotPassword starts the self-service reset flow. Always returns 204 — the
// shape of the response must not differ between "user exists" and
// "user does not exist", or attackers can enumerate accounts. If the email
// resolves to a real user we issue a SHA-256-hashed token (raw secret only
// in the email) and ship a templated link.
func (h *Handler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req forgotPasswordReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	// Respond identically regardless of outcome below.
	defer w.WriteHeader(http.StatusNoContent)

	if email == "" || h.resetRepo == nil {
		return
	}
	u, err := h.repo.FindByEmail(r.Context(), email)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			slog.Error("forgot.lookup", "err", err)
		}
		return
	}
	if !u.CanLogin() {
		return
	}
	secret, err := h.resetRepo.Issue(r.Context(), u.ID, u.Email)
	if err != nil {
		slog.Error("forgot.issue", "err", err)
		return
	}
	link, err := buildResetLink(h.cfg.PublicURL, secret)
	if err != nil {
		slog.Error("forgot.link", "err", err)
		return
	}
	if err := h.mail.SendTemplate(r.Context(), "password-reset",
		[]mailer.Recipient{{Email: u.Email, Name: u.Name}},
		map[string]any{
			"Name":             u.Name,
			"ResetURL":         link,
			"ExpiresInMinutes": int(PasswordResetTTL / time.Minute),
		},
		"password-reset",
	); err != nil {
		slog.Error("forgot.send", "email", u.Email, "err", err)
	}
}

type resetPasswordReq struct {
	Token       string `json:"token"`
	NewPassword string `json:"newPassword"`
}

// ResetPassword consumes a one-time token and replaces the password.
// Permission flag must_change_password is cleared (this counts as a fresh
// user-chosen password). The token is single-use; a successful or failed
// match marks it consumed.
func (h *Handler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var req resetPasswordReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Token == "" || req.NewPassword == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_fields", "token and newPassword required", nil)
		return
	}
	if len(req.NewPassword) < MinPasswordLen {
		httpx.Error(w, http.StatusBadRequest, "weak_password", "new password must be at least 8 characters", nil)
		return
	}
	if h.resetRepo == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "reset_unavailable", "password reset is not configured", nil)
		return
	}
	userID, err := h.resetRepo.Consume(r.Context(), req.Token)
	if err != nil {
		// Same code for not-found / expired / used so attackers can't
		// distinguish "wrong token" from "expired token".
		httpx.Error(w, http.StatusUnauthorized, "invalid_token", "reset link is invalid or has expired", nil)
		return
	}
	hash, err := HashPassword(req.NewPassword)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "hash_error", "failed to hash password", nil)
		return
	}
	if err := h.repo.UpdateAndRevoke(r.Context(), userID, bson.M{
		"pin_hash":             hash,
		"must_change_password": false,
	}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	// Best-effort: clear any lockout backoff so the user can log in immediately.
	if u, err := h.repo.FindByID(r.Context(), userID); err == nil {
		h.lockout.Reset(u.Email)
	}
	w.WriteHeader(http.StatusNoContent)
}

func buildResetLink(publicURL, token string) (string, error) {
	base, err := url.Parse(strings.TrimRight(publicURL, "/") + "/reset-password")
	if err != nil {
		return "", err
	}
	q := base.Query()
	q.Set("token", token)
	base.RawQuery = q.Encode()
	return base.String(), nil
}

// Me returns the currently authenticated user.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	c, ok := httpx.FromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	u, err := h.repo.FindByID(r.Context(), c.UserID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, h.withScope(u))
}
