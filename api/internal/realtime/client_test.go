package realtime

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

var wsSecret = []byte("at-least-sixteen-chars-long-secret")

func wsToken(t *testing.T, c httpx.Claims) string {
	t.Helper()
	c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(time.Minute))
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(wsSecret)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return tok
}

// A socket carries whatever is broadcast, so it takes what the REST API takes,
// through either way of presenting the token.
func TestServeWSTokenKinds(t *testing.T) {
	srv := httptest.NewServer(ServeWS(NewHub(), wsSecret))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")

	person := httpx.Claims{Email: "a@x"}
	refresh := httpx.Claims{}
	refresh.ID = "refresh"
	cases := []struct {
		name  string
		token string
		want  int
	}{
		{"access token", wsToken(t, person), http.StatusSwitchingProtocols},
		{"refresh token", wsToken(t, refresh), http.StatusUnauthorized},
		{"MCP token", wsToken(t, httpx.Claims{Email: "a@x", TokenScope: httpx.ScopeMCP}), http.StatusForbidden},
		{"must change password", wsToken(t, httpx.Claims{Email: "a@x", MustChangePassword: true}), http.StatusForbidden},
		{"garbage", "not-a-jwt", http.StatusUnauthorized},
	}
	check := func(t *testing.T, conn *websocket.Conn, resp *http.Response, want int) {
		t.Helper()
		if conn != nil {
			defer conn.Close()
		}
		if resp == nil {
			t.Fatal("no handshake response")
		}
		if resp.StatusCode != want {
			t.Errorf("handshake: %d, want %d", resp.StatusCode, want)
		}
	}
	for _, c := range cases {
		t.Run(c.name+" in subprotocol", func(t *testing.T) {
			d := websocket.Dialer{Subprotocols: []string{tokenSubprotocol, c.token}}
			conn, resp, _ := d.Dial(wsURL, nil)
			check(t, conn, resp, c.want)
			if c.want == http.StatusSwitchingProtocols && conn.Subprotocol() != tokenSubprotocol {
				t.Errorf("echoed subprotocol %q: a browser would drop the socket", conn.Subprotocol())
			}
		})
		// The query string is not read at all: a token there would sit in
		// the access log, so even a valid one is refused.
		t.Run(c.name+" in query", func(t *testing.T) {
			conn, resp, _ := websocket.DefaultDialer.Dial(wsURL+"?token="+url.QueryEscape(c.token), nil)
			check(t, conn, resp, http.StatusUnauthorized)
		})
	}

	t.Run("no token", func(t *testing.T) {
		conn, resp, _ := websocket.DefaultDialer.Dial(wsURL, nil)
		check(t, conn, resp, http.StatusUnauthorized)
	})
}
