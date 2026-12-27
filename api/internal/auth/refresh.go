package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/golang-jwt/jwt/v5"
)

// refreshID is the jti only refresh tokens carry. It is what keeps an access
// token, signed with the same secret, from passing as one.
const refreshID = "refresh"

// ErrNotRefreshToken: signed and unexpired, but not a refresh token, or one
// this surface doesn't exchange.
var ErrNotRefreshToken = errors.New("not a refresh token")

// RefreshClaims is the body of a refresh token. TokenScope confines what it can
// be exchanged for: empty is an app session, httpx.ScopeMCP was issued through
// OAuth and renews only an MCP token.
type RefreshClaims struct {
	TokenScope string `json:"scp,omitempty"`
	// SessionVersion is the user's at issue. Absent on tokens from before it
	// existed, which reads as 0: the version of anyone not yet revoked.
	SessionVersion int `json:"sv,omitempty"`
	// ClientID is the OAuth client the token was issued to. Absent on a session's
	// token and on OAuth's from before it was recorded.
	ClientID string `json:"cid,omitempty"`
	// RotationID makes a rotating token unique: two issued in the same second
	// for one person and client would otherwise be the same string, and
	// spending the first would spend its successor.
	RotationID string `json:"rid,omitempty"`
	jwt.RegisteredClaims
}

// SessionLive reports whether a refresh token survives the user's revocations.
func SessionLive(u User, c *RefreshClaims) bool {
	return c != nil && c.SessionVersion == u.SessionVersion
}

// refreshDigest is what a revoked token is stored as: the list must not itself
// hold usable credentials.
func refreshDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ParseRefresh validates a refresh token of any scope and returns its claims.
// Exported for the OAuth token endpoint (grant_type=refresh_token).
func ParseRefresh(secret []byte, token string) (*RefreshClaims, error) {
	claims := &RefreshClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) {
		return secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil {
		return nil, err
	}
	if claims.ID != refreshID {
		return nil, ErrNotRefreshToken
	}
	return claims, nil
}

// parseSessionRefresh is ParseRefresh for /auth/refresh, which mints a
// full-authority token: a scoped refresh token must not get one, or the scope
// on what OAuth issues would mean nothing.
func parseSessionRefresh(secret []byte, token string) (*RefreshClaims, error) {
	claims, err := ParseRefresh(secret, token)
	if err != nil {
		return nil, err
	}
	if claims.TokenScope != "" {
		return nil, ErrNotRefreshToken
	}
	return claims, nil
}
