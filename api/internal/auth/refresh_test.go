package auth

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Which token /auth/refresh exchanges for a full-authority one, and which the
// OAuth endpoint renews. Only a session refresh token may reach full authority.
func TestRefreshTokenKinds(t *testing.T) {
	secret := []byte("at-least-sixteen-chars-long-secret")
	u := User{ID: "U1", Email: "a@x"}

	mint := func(t *testing.T, tok string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatalf("mint: %v", err)
		}
		return tok
	}
	access, err := IssueAccess(secret, u, time.Minute, nil)
	access = mint(t, access, err)
	mcp, err := IssueScopedAccess(secret, u, time.Minute, nil, httpx.ScopeMCP)
	mcp = mint(t, mcp, err)
	session, err := IssueRefresh(secret, u, time.Hour)
	session = mint(t, session, err)
	oauth, err := IssueScopedRefresh(secret, u, time.Hour, httpx.ScopeMCP)
	oauth = mint(t, oauth, err)
	expired, err := IssueRefresh(secret, u, -time.Minute)
	expired = mint(t, expired, err)
	foreign, err := IssueRefresh([]byte("another-sixteen-chars-long-secret"), u, time.Hour)
	foreign = mint(t, foreign, err)

	cases := []struct {
		name         string
		token        string
		session, any bool
	}{
		{"access token", access, false, false},
		{"MCP access token", mcp, false, false},
		{"session refresh", session, true, true},
		{"OAuth refresh", oauth, false, true},
		{"expired refresh", expired, false, false},
		{"refresh signed elsewhere", foreign, false, false},
		{"garbage", "not-a-jwt", false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := parseSessionRefresh(secret, c.token); (err == nil) != c.session {
				t.Errorf("parseSessionRefresh: err=%v, want accepted=%v", err, c.session)
			}
			if _, err := ParseRefresh(secret, c.token); (err == nil) != c.any {
				t.Errorf("ParseRefresh: err=%v, want accepted=%v", err, c.any)
			}
		})
	}

	claims, err := ParseRefresh(secret, oauth)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subject != "U1" || claims.TokenScope != httpx.ScopeMCP {
		t.Errorf("OAuth refresh claims: %+v", claims)
	}
}

// A refresh token dies with the version it was issued under, and the versionless
// tokens already out count as version 0.
func TestSessionLive(t *testing.T) {
	secret := []byte("at-least-sixteen-chars-long-secret")
	parse := func(u User) *RefreshClaims {
		t.Helper()
		tok, err := IssueRefresh(secret, u, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		c, err := ParseRefresh(secret, tok)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	fresh := User{ID: "U1"}
	old := parse(fresh)
	if !SessionLive(fresh, old) {
		t.Error("a user who never revoked lost a token issued without a version")
	}
	revoked := User{ID: "U1", SessionVersion: 1}
	if SessionLive(revoked, old) {
		t.Error("a token from before the revocation survived it")
	}
	if !SessionLive(revoked, parse(revoked)) {
		t.Error("a token issued after the revocation doesn't work")
	}
	if SessionLive(fresh, nil) {
		t.Error("nil claims are live")
	}
}

func TestRefreshDigestHidesToken(t *testing.T) {
	if d := refreshDigest("a.b.c"); d == "a.b.c" || len(d) != 64 || d != refreshDigest("a.b.c") {
		t.Errorf("digest %q", d)
	}
}
