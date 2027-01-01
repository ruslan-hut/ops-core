package httpx

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type ctxKey string

const (
	ctxClaims ctxKey = "claims"
	ctxReqID  ctxKey = "reqID"
)

// Claims is the JWT payload carried in the context after JWTAuth middleware.
type Claims struct {
	UserID string `json:"uid"`
	Email  string `json:"email"`
	Name   string `json:"name"`

	// SystemRole: "admin" | "user" — platform authority, and the only
	// stored role left. Org position comes from the tree, below.
	SystemRole string `json:"sys,omitempty"`

	// UnitID is the org unit containing the caller's position, resolved
	// from the 1C tree at token-issue time. Empty when the caller has no
	// resolvable assignment — which grants no department scope at all,
	// rather than a wide one.
	UnitID string `json:"unit,omitempty"`

	// Scope is every unit the caller has chief authority over: the units
	// they head plus everything beneath, flattened.
	//
	// Carried in the token rather than resolved per request so every helper
	// in auth/perm.go stays a pure function of *Claims — which is what lets
	// perm_test.go run without a database. The cost is that a structure
	// change takes up to JWT.AccessTTL (15 min) to reach an already
	// signed-in user.
	//
	// Empty for a non-chief, which is what makes auth.IsChief a length check.
	Scope []string `json:"scope,omitempty"`

	// Dept is every unit of the caller's department — the top-level unit of
	// the staffing schedule their post sits under, flattened. Everyone in it
	// reads the department's work. Empty outside the tree: no department
	// read-scope, fail closed.
	Dept []string `json:"dept,omitempty"`

	// Lead is every unit whose work the caller manages as a team lead (1C's
	// `Тимлид`), flattened. Management of tasks only — no headship, so it is
	// deliberately not part of Scope and IsChief ignores it.
	Lead []string `json:"lead,omitempty"`

	// MustChangePassword is true when the user was issued a password by an admin
	// and has not yet changed it. While true, RequirePasswordChanged blocks
	// every endpoint except the small allow-list it carries.
	MustChangePassword bool `json:"mcp,omitempty"`

	// GraphEditor mirrors auth.User.GraphEditor: an explicit admin grant to
	// edit the knowledge graph. Baked into the token like Scope so the
	// permission helpers stay pure functions of the claims.
	GraphEditor bool `json:"ge,omitempty"`

	// MatrixEditor mirrors auth.User.MatrixEditor: an explicit admin grant
	// to edit the process catalog and the responsibility matrix.
	MatrixEditor bool `json:"me,omitempty"`

	// TokenScope confines a token to one surface. Empty is the ordinary
	// full-authority access token (login/refresh). "mcp" is issued by the
	// OAuth flow for MCP clients and is accepted ONLY on the MCP route
	// (JWTAuthScoped), so a token obtained through a claude.ai connector
	// cannot drive the rest of the API — matching the consent the OAuth
	// login page and RFC 8414 scopes_supported advertise.
	TokenScope string `json:"scp,omitempty"`
	jwt.RegisteredClaims
}

// ScopeMCP is the TokenScope value for OAuth-issued MCP-only tokens.
const ScopeMCP = "mcp"

// refreshJTI mirrors the jti auth.IssueRefresh stamps on refresh tokens.
// A refresh token must never be accepted as a bearer access token — it
// outlives the access token by design (30 days vs 15 minutes).
const refreshJTI = "refresh"

// FromContext returns claims attached by JWTAuth, or (nil, false) if absent.
func FromContext(ctx context.Context) (*Claims, bool) {
	c, ok := ctx.Value(ctxClaims).(*Claims)
	return c, ok
}

// WithClaims returns ctx carrying the claims — the same attachment JWTAuth
// performs for real requests, exported so in-process consumers (mcpserver
// tests) can inject an authenticated caller.
func WithClaims(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, ctxClaims, c)
}

// roleSysAdmin mirrors auth.SysAdmin so middleware (which sits below auth in
// the import graph) can answer the admin question without pulling in auth.
// Keep in sync with auth/model.go.
const roleSysAdmin = "admin"

// IsSystemAdmin is the canonical sys-admin check, mirrored on auth.IsSystemAdmin.
func (c *Claims) IsSystemAdmin() bool {
	return c != nil && c.SystemRole == roleSysAdmin
}

// IsChief reports whether the caller heads at least one org unit. Mirrored on
// auth.IsChief.
//
// This replaced a stored `org_role` flag. Deriving it from the tree means
// authority can't drift from the org chart the way a hand-set field could —
// but it also means someone who isn't in the tree has no management access at
// all, which is why the structure has to be synced before this ships.
func (c *Claims) IsChief() bool {
	return c != nil && len(c.Scope) > 0
}

// IsTeamLead reports whether the caller leads at least one unit as a team
// lead. Mirrored on auth.IsTeamLead.
func (c *Claims) IsTeamLead() bool {
	return c != nil && len(c.Lead) > 0
}

// RequestID attaches a uuid to every request (also exposed in response header).
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			id = uuid.NewString()
		}
		w.Header().Set("X-Request-Id", id)
		ctx := context.WithValue(r.Context(), ctxReqID, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// AccessLog logs each request with duration and status.
func AccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		// The admin Logs screen polls every couple of seconds while live;
		// at Info each poll would write itself into the log it is reading.
		level := slog.LevelInfo
		if r.URL.Path == "/api/v1/admin/logs" {
			level = slog.LevelDebug
		}
		slog.Log(r.Context(), level, "http",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.Status(),
			"dur_ms", time.Since(start).Milliseconds(),
			"req_id", r.Context().Value(ctxReqID),
		)
	})
}

// JWTAuth validates a Bearer access token and attaches claims. 401 if
// missing/invalid. Rejects refresh tokens presented as bearers and any
// scope-confined token — so the general authenticated API only ever runs
// on full-authority access tokens.
func JWTAuth(secret []byte) func(http.Handler) http.Handler {
	return jwtAuth(secret, "")
}

// JWTAuthScoped is JWTAuth for a surface that also accepts tokens confined
// to allowScope (in addition to full tokens). The MCP route uses
// JWTAuthScoped(secret, ScopeMCP) so OAuth-issued MCP tokens work there and
// nowhere else, while the Мозок bot's forwarded full tokens still work.
func JWTAuthScoped(secret []byte, allowScope string) func(http.Handler) http.Handler {
	return jwtAuth(secret, allowScope)
}

// Why ParseAccess refused a token.
var (
	ErrInvalidToken      = errors.New("invalid or expired token")
	ErrRefreshAsBearer   = errors.New("refresh token cannot be used as a bearer token")
	ErrInsufficientScope = errors.New("this token is not valid for this endpoint")
)

// ParseAccess validates an access token for a surface that accepts full tokens
// and those confined to allowScope. Every surface that authenticates a person
// goes through it, so a token kind can't be refused on one and pass on another.
func ParseAccess(secret []byte, raw, allowScope string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		return secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil {
		return nil, ErrInvalidToken
	}
	// A refresh token is not a bearer credential — reject it even
	// though it's signed and unexpired.
	if claims.ID == refreshJTI {
		return nil, ErrRefreshAsBearer
	}
	// A confined token is valid only on the surface that named its
	// scope; everywhere else it's as good as no token.
	if claims.TokenScope != "" && claims.TokenScope != allowScope {
		return nil, ErrInsufficientScope
	}
	return claims, nil
}

func jwtAuth(secret []byte, allowScope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := r.Header.Get("Authorization")
			if !strings.HasPrefix(h, "Bearer ") {
				Error(w, http.StatusUnauthorized, "missing_token", "authorization header required", nil)
				return
			}
			claims, err := ParseAccess(secret, strings.TrimPrefix(h, "Bearer "), allowScope)
			if errors.Is(err, ErrInsufficientScope) {
				Error(w, http.StatusForbidden, "insufficient_scope", err.Error(), nil)
				return
			}
			if err != nil {
				Error(w, http.StatusUnauthorized, "invalid_token", err.Error(), nil)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithClaims(r.Context(), claims)))
		})
	}
}

// RequirePasswordChanged blocks every authenticated request from a user who
// must change their password before continuing. The narrow allow-list lets the
// client load the change-password screen, identify the user, and sign out:
// /auth/me, /auth/logout, /auth/change-password.
func RequirePasswordChanged(next http.Handler) http.Handler {
	allowed := map[string]struct{}{
		"/api/v1/auth/me":              {},
		"/api/v1/auth/logout":          {},
		"/api/v1/auth/change-password": {},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := FromContext(r.Context())
		if !ok || !c.MustChangePassword {
			next.ServeHTTP(w, r)
			return
		}
		if _, pass := allowed[r.URL.Path]; pass {
			next.ServeHTTP(w, r)
			return
		}
		Error(w, http.StatusForbidden, "password_change_required",
			"password change required before any other action", nil)
	})
}

// RequireSystemAdmin gates an endpoint to platform admins — manage users,
// reset passwords, edit responsibility map, read management-health.
func RequireSystemAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := FromContext(r.Context())
		if !ok {
			Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
			return
		}
		if !c.IsSystemAdmin() {
			Error(w, http.StatusForbidden, "forbidden", "system admin required", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// CanEditGraph reports whether the caller may change the knowledge graph:
// system admins always, plus holders of the explicit graph_editor grant.
// Mirrored on auth.CanEditGraph; the middleware form lives here because
// httpx sits below auth in the import graph.
func (c *Claims) CanEditGraph() bool {
	return c != nil && (c.IsSystemAdmin() || c.GraphEditor)
}

// RequireGraphEditor gates knowledge-graph writes — edges, concepts,
// directions, defects, node fields, the graph.json import — to system admins
// and users carrying the graph_editor grant.
func RequireGraphEditor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := FromContext(r.Context())
		if !ok {
			Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
			return
		}
		if !c.CanEditGraph() {
			Error(w, http.StatusForbidden, "forbidden", "graph editor grant required", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// CanEditMatrix reports whether the caller may change the process catalog
// and the responsibility matrix: system admins always, plus holders of the
// explicit matrix_editor grant.
func (c *Claims) CanEditMatrix() bool {
	return c != nil && (c.IsSystemAdmin() || c.MatrixEditor)
}

// RequireMatrixEditor gates the process-catalog and responsibility-matrix
// writes and their Sheets import to system admins and users carrying the
// matrix_editor grant. The document portal's writes stay admin-only.
func RequireMatrixEditor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := FromContext(r.Context())
		if !ok {
			Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
			return
		}
		if !c.CanEditMatrix() {
			Error(w, http.StatusForbidden, "forbidden", "matrix editor grant required", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// GrantSource answers a person's admin-switched editor grants as stored now
// (auth.GrantCache). ok is false when it doesn't know the person.
type GrantSource interface {
	CurrentGrants(userID string) (graphEditor, matrixEditor, ok bool)
}

// CurrentGrants overlays the editor grants as stored now onto the token's
// claims, so a grant switched on or off by an admin applies to the person's
// next request rather than to their next token. Mount right after JWTAuth.
// The claims are copied, never changed in place: the parsed token stays what
// it was signed as.
func CurrentGrants(src GrantSource) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, ok := FromContext(r.Context())
			if !ok || src == nil {
				next.ServeHTTP(w, r)
				return
			}
			graph, matrix, known := src.CurrentGrants(c.UserID)
			if !known || (graph == c.GraphEditor && matrix == c.MatrixEditor) {
				next.ServeHTTP(w, r)
				return
			}
			cp := *c
			cp.GraphEditor, cp.MatrixEditor = graph, matrix
			next.ServeHTTP(w, r.WithContext(WithClaims(r.Context(), &cp)))
		})
	}
}

// IsSystemAdminOrChief reports whether the caller can read management endpoints.
func (c *Claims) IsSystemAdminOrChief() bool {
	return c != nil && (c.IsSystemAdmin() || c.IsChief() || c.IsTeamLead())
}

// RequireSystemAdminOrChief gates endpoints visible to the management tier —
// system admins, anyone who heads an org unit, and team leads, whose team is
// their whole department. Used for /users (read-only), /org/tree,
// /analytics/exec-dashboard, /reports. Each handler still narrows what it
// returns to the caller's own reach.
//
// Replaced RequireSystemAdminOrManager: "is a manager" is now a fact about the
// org chart rather than a stored flag. Note the consequence — with no org
// structure pushed, nobody is a chief and these endpoints are admin-only.
func RequireSystemAdminOrChief(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := FromContext(r.Context())
		if !ok {
			Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
			return
		}
		if !c.IsSystemAdminOrChief() {
			Error(w, http.StatusForbidden, "forbidden", "admin, unit head or team lead required", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}
