// Package svcaccess holds the company's own services that sign people in
// through OpsCore (OpenID Connect): the service clients an admin registers,
// who may enter each of them with which of its roles, and the journal of
// grants and sign-ins. The protocol itself is the oauth package's; this one
// only answers "is this service known, is its secret right, what role does
// this person have in it".
package svcaccess

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Role is one of a service's roles, as the service names it.
type Role struct {
	Code   string `bson:"code"    json:"code"`
	NameEN string `bson:"name_en" json:"nameEn"`
	NameUK string `bson:"name_uk" json:"nameUk"`
}

// Service is a confidential OIDC client registered by an admin. Its id is the
// client_id the service is configured with.
type Service struct {
	ID              string    `bson:"_id"               json:"id"`
	Name            string    `bson:"name"              json:"name"`
	SecretHash      string    `bson:"secret_hash"       json:"-"`
	RedirectURIs    []string  `bson:"redirect_uris"     json:"redirectUris"`
	Roles           []Role    `bson:"roles"             json:"roles"`
	Active          bool      `bson:"active"            json:"active"`
	CreatedAt       time.Time `bson:"created_at"        json:"createdAt"`
	CreatedBy       string    `bson:"created_by"        json:"createdBy"`
	SecretRotatedAt time.Time `bson:"secret_rotated_at" json:"secretRotatedAt"`
}

// HasRole reports whether code is one of the service's roles.
func (s Service) HasRole(code string) bool {
	for _, r := range s.Roles {
		if r.Code == code {
			return true
		}
	}
	return false
}

// CheckSecret compares a presented client secret with the stored hash in
// constant time. The secret is 32 random bytes, so a plain SHA-256 is enough:
// there is nothing to brute-force the way there is with a password.
func (s Service) CheckSecret(secret string) bool {
	if s.SecretHash == "" || secret == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashSecret(secret)), []byte(s.SecretHash)) == 1
}

// HasRedirect reports whether uri is registered for the service, exactly.
func (s Service) HasRedirect(uri string) bool {
	return slices.Contains(s.RedirectURIs, uri)
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// newSecret returns a fresh client secret and its hash.
func newSecret() (secret, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	secret = hex.EncodeToString(b)
	return secret, hashSecret(secret), nil
}

// Grant is one person's access to one service, with the role they have there.
type Grant struct {
	ID            string    `bson:"_id"             json:"-"`
	UserID        string    `bson:"user_id"         json:"userId"`
	ClientID      string    `bson:"client_id"       json:"clientId"`
	Role          string    `bson:"role"            json:"role"`
	GrantedBy     string    `bson:"granted_by"      json:"grantedBy"`
	GrantedByName string    `bson:"granted_by_name" json:"grantedByName"`
	GrantedAt     time.Time `bson:"granted_at"      json:"grantedAt"`
	UpdatedAt     time.Time `bson:"updated_at"      json:"updatedAt"`
}

func grantID(userID, clientID string) string { return userID + "|" + clientID }

// Journal event kinds.
const (
	EventGrant      = "grant"
	EventRoleChange = "role_change"
	EventRevoke     = "revoke"
	EventLogin      = "login"
)

// Sign-in results recorded with EventLogin.
const (
	LoginOK          = "ok"
	LoginNoAccess    = "no_access"
	LoginInactive    = "inactive"
	LoginBadPassword = "bad_password"
)

// Event is one row of the service-access journal. It never holds a token or a
// secret.
type Event struct {
	ID        string    `bson:"_id"                  json:"id"`
	At        time.Time `bson:"at"                   json:"at"`
	Kind      string    `bson:"kind"                 json:"kind"`
	ClientID  string    `bson:"client_id"            json:"clientId"`
	UserID    string    `bson:"user_id"              json:"userId"`
	UserName  string    `bson:"user_name,omitempty"  json:"userName,omitempty"`
	ActorID   string    `bson:"actor_id,omitempty"   json:"actorId,omitempty"`
	ActorName string    `bson:"actor_name,omitempty" json:"actorName,omitempty"`
	Role      string    `bson:"role,omitempty"       json:"role,omitempty"`
	PrevRole  string    `bson:"prev_role,omitempty"  json:"prevRole,omitempty"`
	Result    string    `bson:"result,omitempty"     json:"result,omitempty"`
}

var (
	// ErrNotFound: no such service.
	ErrNotFound = errors.New("service not found")
	// ErrExists: the client_id is taken.
	ErrExists = errors.New("service already exists")
)

var (
	clientIDRe = regexp.MustCompile(`^[a-z][a-z0-9-]{2,39}$`)
	// A dynamically registered MCP client's id is 16 random bytes in hex; a
	// service may not take that shape, so the two can never be confused.
	dynamicIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)
	roleCodeRe  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

const (
	maxRedirects = 10
	maxRoles     = 20
)

// validClientID reports whether id may name a service.
func validClientID(id string) bool {
	return clientIDRe.MatchString(id) && !dynamicIDRe.MatchString(id)
}

// validRedirect admits https anywhere — an admin registers the service — and
// plain http only on the loopback, for a developer's machine. No fragment, as
// RFC 6749 §3.1.2 requires.
func validRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.Host == "" || u.User != nil {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := strings.ToLower(u.Hostname())
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	}
	return false
}

// fieldError is a validation failure an admin can act on: the code is the
// API's, the field names what to fix.
type fieldError struct {
	code, field, msg string
}

func (e *fieldError) Error() string { return e.msg }

// normalize trims and checks what an admin sent for a service.
func normalize(name string, redirects []string, roles []Role) (string, []string, []Role, *fieldError) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return "", nil, nil, &fieldError{"invalid_name", "name", "name is required, at most 80 characters"}
	}
	if len(redirects) == 0 || len(redirects) > maxRedirects {
		return "", nil, nil, &fieldError{"invalid_redirect_uri", "redirectUris", "one to ten redirect URIs"}
	}
	seenURI := map[string]bool{}
	outURIs := make([]string, 0, len(redirects))
	for _, u := range redirects {
		u = strings.TrimSpace(u)
		if !validRedirect(u) {
			return "", nil, nil, &fieldError{"invalid_redirect_uri", "redirectUris", "redirect URIs are https, or http on localhost: " + u}
		}
		if !seenURI[u] {
			seenURI[u] = true
			outURIs = append(outURIs, u)
		}
	}
	if len(roles) == 0 || len(roles) > maxRoles {
		return "", nil, nil, &fieldError{"invalid_roles", "roles", "one to twenty roles"}
	}
	seenRole := map[string]bool{}
	outRoles := make([]Role, 0, len(roles))
	for _, r := range roles {
		r.Code = strings.TrimSpace(r.Code)
		r.NameEN = strings.TrimSpace(r.NameEN)
		r.NameUK = strings.TrimSpace(r.NameUK)
		if !roleCodeRe.MatchString(r.Code) {
			return "", nil, nil, &fieldError{"invalid_roles", "roles", "a role code is lower-case latin, digits and _: " + r.Code}
		}
		if r.NameEN == "" || r.NameUK == "" {
			return "", nil, nil, &fieldError{"invalid_roles", "roles", "a role needs its name in both languages: " + r.Code}
		}
		if seenRole[r.Code] {
			return "", nil, nil, &fieldError{"invalid_roles", "roles", "role code repeated: " + r.Code}
		}
		seenRole[r.Code] = true
		outRoles = append(outRoles, r)
	}
	return name, outURIs, outRoles, nil
}
