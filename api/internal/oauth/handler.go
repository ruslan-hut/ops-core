// Package oauth makes opscore-api an OAuth 2.0 authorization server. Its first
// audience is MCP clients connecting to /api/v1/mcp (claude.ai
// custom connectors, MCP inspectors, and eventually the Мозок router).
//
// It implements the slice of the MCP authorization spec such clients
// require — RFC 9728 protected-resource metadata, RFC 8414 authorization
// -server metadata, RFC 7591 dynamic client registration, and the
// authorization-code grant with mandatory PKCE (S256) for public clients —
// as a thin wrapper over the existing auth package: the /authorize page
// verifies the user's ordinary OpsCore credentials (same bcrypt check,
// same lockout), and the tokens issued ARE ordinary OpsCore JWTs from
// auth.IssueAccess / auth.IssueRefresh. No new token kind exists; the
// OAuth layer only adds a standards-shaped way to obtain one.
//
// The second audience is the company's own services (oidc.go): confidential
// clients an admin registers in svcaccess, signing people in with OpenID
// Connect. Their tokens are not OpsCore's: ES256 under keys.go, carrying the
// person's role in that service and nothing of OpsCore's authority.
package oauth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/config"
	"github.com/ruslan-hut/ops-core/api/internal/svcaccess"
)

// UserSource is the slice of auth.Repo the flow needs. An interface so the
// tests run database-free.
type UserSource interface {
	FindByEmail(ctx context.Context, email string) (auth.User, error)
	FindByID(ctx context.Context, id string) (auth.User, error)
	RefreshRevoked(ctx context.Context, token string) (bool, error)
	RevokeRefresh(ctx context.Context, token string, expires time.Time) error
}

// ServiceDirectory is the company's own services that sign people in through
// OpsCore (OpenID Connect) and who may enter them. Satisfied by
// *svcaccess.Repo.
type ServiceDirectory interface {
	Service(ctx context.Context, id string) (svcaccess.Service, error)
	Grant(ctx context.Context, userID, clientID string) (svcaccess.Grant, bool, error)
	Record(ctx context.Context, e svcaccess.Event) error
}

// Handler serves the metadata, registration, authorization and token
// endpoints.
type Handler struct {
	cfg     *config.Config
	users   UserSource
	scope   auth.ScopeResolver
	clients ClientStore
	codes   *codeStore
	lockout *auth.Lockout
	// services and keys switch OpenID Connect for services on; without both
	// every client is a dynamically registered MCP one, as before.
	services ServiceDirectory
	keys     *KeySet
}

// WithServices turns on sign-in to the company's services: confidential
// clients from dir, their tokens signed by keys. A nil keys leaves it off.
func (h *Handler) WithServices(dir ServiceDirectory, keys *KeySet) *Handler {
	if dir != nil && keys != nil {
		h.services, h.keys = dir, keys
	}
	return h
}

// OIDC reports whether sign-in to services is on.
func (h *Handler) OIDC() bool { return h.keys != nil }

// NewHandler builds the OAuth handler. lockout MUST be the same instance
// the auth.Handler uses (auth.Handler.Lockout()), so brute-force state and
// admin resets are shared across both login surfaces; a nil lockout falls
// back to a private one (tests).
func NewHandler(cfg *config.Config, users UserSource, scope auth.ScopeResolver, clients ClientStore, lockout *auth.Lockout) *Handler {
	if lockout == nil {
		lockout = auth.NewLockout()
	}
	return &Handler{
		cfg:     cfg,
		users:   users,
		scope:   scope,
		clients: clients,
		codes:   newCodeStore(),
		lockout: lockout,
	}
}

// Origin is the canonical external origin every issued URL is built from —
// config's public_url without a trailing slash. In production that is
// https://ops.example.com; RFC 8414 requires the issuer to match the
// origin the client fetched the metadata from, so the well-known routes
// must be reachable on this host (see the Apache vhost).
func Origin(publicURL string) string {
	return strings.TrimRight(publicURL, "/")
}

func (h *Handler) origin() string { return Origin(h.cfg.PublicURL) }

func (h *Handler) jwtSecret() []byte { return []byte(h.cfg.JWT.Secret) }

// randomToken returns n random bytes hex-encoded — client ids and
// authorization codes.
func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failing means the process is beyond saving; the
		// callers treat an empty value as a server error.
		return ""
	}
	return hex.EncodeToString(b)
}
