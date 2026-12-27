package auth

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// OrgScope is the org-tree position baked into a token.
type OrgScope struct {
	// UnitID — the unit containing the user's position. Empty means no
	// department read-scope, which is the fail-closed default.
	UnitID string
	// Scope — every unit the user heads, plus everything beneath.
	Scope []string
	// Dept — every unit of the user's department (the top-level unit their
	// unit sits under), which they read the work of.
	Dept []string
	// Lead — every unit the user manages the work of as a team lead.
	Lead []string
}

// ScopeResolver answers "where does this person sit, and what do they run".
// Expand is given the admin-granted extra units so the resolver can flatten
// them to subtrees the same way it flattens headed units.
// An interface so `auth` doesn't import `orgstructure`: the org tree is data
// this package consults, not something it owns.
//
// A nil resolver is valid and yields an empty scope — the state before the
// first 1C sync.
type ScopeResolver interface {
	ScopeFor(onecRef string) OrgScope
	// ExpandUnits flattens explicitly granted units to their full subtrees.
	ExpandUnits(unitIDs []string) []string
}

// IssueAccess mints a short-lived, full-authority access token carrying the
// role claims (sys/org/proc) plus the caller's org-tree position
// (unit/scope). This is the token the browser app and the Мозок bot use.
//
// The tree position is resolved once, here, rather than per request, so every
// helper in perm.go stays a pure function of the claims.
func IssueAccess(secret []byte, u User, ttl time.Duration, res ScopeResolver) (string, error) {
	return issueAccess(secret, u, ttl, res, "")
}

// IssueScopedAccess mints an access token confined to one surface via the
// TokenScope claim (httpx.ScopeMCP for the OAuth/MCP flow). It carries the
// same identity and role claims — the confinement is enforced at the
// middleware, not by stripping authority — so the token is useless outside
// the surface that named the scope. Used by the OAuth token endpoint so a
// claude.ai connector cannot drive the rest of the API with it.
func IssueScopedAccess(secret []byte, u User, ttl time.Duration, res ScopeResolver, scope string) (string, error) {
	return issueAccess(secret, u, ttl, res, scope)
}

// ResolveScope answers "where does this person sit, and what do they run" for
// one user, merging the tree-derived position with any admin-granted units.
//
// Exported because the answer is needed in two places that must not disagree:
// the token claims, and the user object the client is handed alongside the
// token. The browser decides what to render from the latter, so a scope that
// existed only in the JWT left a real chief looking like an employee.
//
// A nil resolver yields an empty scope — the state before the first 1C sync.
func ResolveScope(u User, res ScopeResolver) OrgScope {
	var org OrgScope
	if res == nil {
		return org
	}
	if u.OneCRef != "" {
		org = res.ScopeFor(u.OneCRef)
	}
	// Admin-granted departments merge into the same scope as the
	// tree-derived ones. Nothing downstream distinguishes them: "I run
	// this" and "I was given this" grant identical authority by design —
	// the distinction lives on the user record, for audit.
	if len(u.ExtraUnits) > 0 {
		org.Scope = mergeUnits(org.Scope, res.ExpandUnits(u.ExtraUnits))
	}
	return org
}

// ClaimsFor is who u is and what they run, as the permission helpers read it —
// the body of an access token, for callers acting as a person without one (the
// Telegram bot, the bot-guide): identity, system role, tree position and the
// graph- and matrix-editor grants. Token issuer and in-process callers share it so they can
// never disagree about what a person may do.
func ClaimsFor(u User, res ScopeResolver) httpx.Claims {
	org := ResolveScope(u, res)
	return httpx.Claims{
		UserID:             u.ID,
		Email:              u.Email,
		Name:               u.Name,
		SystemRole:         u.SystemRole,
		UnitID:             org.UnitID,
		Scope:              org.Scope,
		Dept:               org.Dept,
		Lead:               org.Lead,
		MustChangePassword: u.MustChangePassword,
		GraphEditor:        u.GraphEditor,
		MatrixEditor:       u.MatrixEditor,
	}
}

func issueAccess(secret []byte, u User, ttl time.Duration, res ScopeResolver, scope string) (string, error) {
	now := time.Now()
	claims := ClaimsFor(u, res)
	claims.TokenScope = scope
	claims.RegisteredClaims = jwt.RegisteredClaims{
		Subject:   u.ID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		Issuer:    "opscore",
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
}

// mergeUnits unions two unit lists, deduped and sorted so the claim is stable
// across token issues (a churning `scope` would defeat response caching and
// make tokens needlessly diff-noisy).
func mergeUnits(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, u := range list {
			if u == "" || seen[u] {
				continue
			}
			seen[u] = true
			out = append(out, u)
		}
	}
	sort.Strings(out)
	return out
}

// IssueRefresh mints a long-lived refresh token for an app session. Carries only
// subject+expiry.
func IssueRefresh(secret []byte, u User, ttl time.Duration) (string, error) {
	return IssueScopedRefresh(secret, u, ttl, "")
}

// IssueScopedRefresh mints a refresh token confined like the access token it
// renews: an OAuth client's is exchanged at the OAuth endpoint only, never at
// /auth/refresh, which hands out full authority.
func IssueScopedRefresh(secret []byte, u User, ttl time.Duration, scope string) (string, error) {
	return IssueClientRefresh(secret, u, ttl, scope, "")
}

// IssueClientRefresh is IssueScopedRefresh for a token bound to one OAuth client.
func IssueClientRefresh(secret []byte, u User, ttl time.Duration, scope, clientID string) (string, error) {
	return issueRefresh(secret, u, ttl, scope, clientID, "")
}

// IssueRotatingRefresh is IssueClientRefresh for a client whose refresh token
// is spent on use (a service's): each one carries a random id, so a successor
// never equals the token it replaces.
func IssueRotatingRefresh(secret []byte, u User, ttl time.Duration, scope, clientID string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return issueRefresh(secret, u, ttl, scope, clientID, hex.EncodeToString(b))
}

func issueRefresh(secret []byte, u User, ttl time.Duration, scope, clientID, rotationID string) (string, error) {
	now := time.Now()
	claims := RefreshClaims{
		TokenScope:     scope,
		SessionVersion: u.SessionVersion,
		ClientID:       clientID,
		RotationID:     rotationID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.ID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			Issuer:    "opscore",
			ID:        refreshID,
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
}
