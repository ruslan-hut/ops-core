package oauth

import (
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// AuthBasePath is the URL path under which the authorization server lives.
// The issuer carries this path (rather than the bare origin) so the entire
// discovery chain resolves under /api/* — which Apache already proxies —
// letting MCP clients discover the server with no domain-root well-known
// routes and thus no Apache change. Modern MCP clients (claude.ai,
// mcp-remote) probe a path-carrying issuer's metadata at
// {issuer}/.well-known/… which lands here.
const AuthBasePath = "/api/v1/oauth"

// authBase is the issuer: origin + the API-mounted base path.
func (h *Handler) authBase() string { return h.origin() + AuthBasePath }

// ProtectedResourceMetadata is RFC 9728: tells an MCP client which
// authorization server protects /api/v1/mcp. The MCP route's 401 points
// its WWW-Authenticate resource_metadata parameter at the /api-mounted
// copy of this document, so no domain-root route is required.
func (h *Handler) ProtectedResourceMetadata(w http.ResponseWriter, _ *http.Request) {
	o := h.origin()
	w.Header().Set("Cache-Control", "public, max-age=3600")
	httpx.JSON(w, http.StatusOK, map[string]any{
		"resource":                 o + "/api/v1/mcp",
		"authorization_servers":    []string{h.authBase()},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "OpsCore MCP",
	})
}

// AuthServerMetadata is RFC 8414, and with OIDC on the OpenID Provider
// Metadata as well. Also served at
// /.well-known/openid-configuration because several MCP clients probe the
// OIDC location first; the document is the same. issuer carries the
// /api/v1/oauth path so it matches the metadata's own /api-mounted URL.
func (h *Handler) AuthServerMetadata(w http.ResponseWriter, _ *http.Request) {
	o := h.origin()
	doc := map[string]any{
		"issuer":                                h.authBase(),
		"authorization_endpoint":                o + "/api/v1/oauth/authorize",
		"token_endpoint":                        o + "/api/v1/oauth/token",
		"response_types_supported":              []string{"code"},
		"response_modes_supported":              []string{"query"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"code_challenge_methods_supported":      []string{"S256"},
		"scopes_supported":                      []string{"mcp"},
		"service_documentation":                 o + "/api/v1/mcp",
	}
	if h.cfg.MCP.Enabled {
		doc["registration_endpoint"] = o + "/api/v1/oauth/register"
	}
	// OpenID Connect for the company's services, only while a signing key is
	// configured: without one there is no id_token to promise.
	if h.keys != nil {
		doc["jwks_uri"] = o + "/api/v1/oauth/jwks"
		doc["revocation_endpoint"] = o + "/api/v1/oauth/revoke"
		doc["revocation_endpoint_auth_methods_supported"] = []string{"client_secret_basic"}
		doc["id_token_signing_alg_values_supported"] = []string{"ES256"}
		doc["subject_types_supported"] = []string{"public"}
		doc["scopes_supported"] = []string{"mcp", "openid", "profile", "email"}
		doc["token_endpoint_auth_methods_supported"] = []string{"none", "client_secret_basic"}
		doc["claims_supported"] = []string{"iss", "sub", "aud", "exp", "iat", "nonce", "email", "name", "onec_ref", "role"}
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	httpx.JSON(w, http.StatusOK, doc)
}
