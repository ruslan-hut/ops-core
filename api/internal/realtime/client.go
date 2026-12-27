package realtime

import (
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

const (
	// How often we send a ping frame to keep the connection alive and detect
	// silently-dropped connections.
	pingInterval = 30 * time.Second
	// A client has this long to respond to a ping (pong frame) before we
	// consider it dead.
	pongWait = 60 * time.Second
	// Max time we'll wait for a message write before hanging up on the client.
	writeWait = 10 * time.Second
	// closeTokenExpired is the close code sent when the token a socket
	// opened with expires; the client refreshes and reconnects.
	closeTokenExpired = 4001
)

// Client is a single open WebSocket connection. One goroutine reads (to
// detect disconnect), a second writes from the `send` channel (fed by the Hub).
type Client struct {
	conn  *websocket.Conn
	send  chan []byte
	email string
	// claims are the identity the socket authenticated with — what
	// BroadcastWhere checks a payload against. Frozen at connect, like any
	// JWT: an org change reaches an open socket on its next reconnect.
	claims *httpx.Claims
	// expiry hangs up at token expiry; stopped when the socket goes first.
	expiry *time.Timer
	// behind hangs up once, on the first event the socket had no room for.
	behind sync.Once
	lagged bool
}

// fellBehind hangs up a socket that missed an event because its buffer was
// full. Left open it would carry on from the next event, holding a stale copy
// of whatever it missed for as long as the page stays open; closed, the
// browser reconnects and re-reads the list.
func (c *Client) fellBehind() {
	c.behind.Do(func() {
		c.lagged = true
		slog.Warn("ws client fell behind, closing", "email", c.email)
		if c.conn != nil {
			_ = c.conn.Close()
		}
	})
}

var upgrader = websocket.Upgrader{
	// We always run behind a reverse proxy with CORS already enforced at the
	// HTTP layer — the browser's Origin header is still sent, and CheckOrigin
	// is permissive by design. Tighten later if we expose the WS directly.
	CheckOrigin: func(r *http.Request) bool { return true },
	// Echoed back on the handshake; a browser drops the socket otherwise. The
	// token that follows it in the client's list is never echoed.
	Subprotocols: []string{tokenSubprotocol},
}

// tokenSubprotocol marks the token's place in Sec-WebSocket-Protocol: a browser
// can't set Authorization on a socket, and a URL ends up in access logs. The
// client offers [tokenSubprotocol, <jwt>].
const tokenSubprotocol = "opscore.jwt"

// socketToken finds the token in the handshake: only the subprotocol. A token
// in the query string (?token=, what clients sent before 2026-11-05) is not
// read — it lands in the access log; a cached client still sending it gets 401
// and picks up the current build on reload.
func socketToken(r *http.Request) string {
	if p := websocket.Subprotocols(r); len(p) == 2 && p[0] == tokenSubprotocol {
		return p[1]
	}
	return ""
}

// ServeWS upgrades an HTTP request to a WebSocket and registers the resulting
// client with the hub. Authenticates with a full access token, as the REST API
// does: a socket carries whatever is broadcast, so a refresh token, one confined
// to another surface or one that still has to change its password gets nothing.
// Closes the connection cleanly on shutdown.
func ServeWS(h *Hub, secret []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := socketToken(r)
		if tok == "" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		claims, err := httpx.ParseAccess(secret, tok, "")
		if errors.Is(err, httpx.ErrInsufficientScope) {
			http.Error(w, "insufficient scope", http.StatusForbidden)
			return
		}
		if err != nil {
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		if claims.MustChangePassword {
			http.Error(w, "password change required", http.StatusForbidden)
			return
		}

		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			// upgrader already wrote a 400 to w.
			slog.Error("ws upgrade failed", "err", err)
			return
		}
		c := &Client{
			conn:   conn,
			send:   make(chan []byte, 32),
			email:  claims.Email,
			claims: claims,
		}
		h.register(c)
		slog.Info("ws client connected", "email", c.email, "total", h.ClientCount())

		// The socket is only as good as its token: past expiry its claims
		// may no longer describe the user (deactivated, moved, demoted), so
		// hang up and make the client come back with a fresh one. Close and
		// WriteControl are safe to call concurrently with the write loop.
		if claims.ExpiresAt != nil {
			c.expiry = time.AfterFunc(time.Until(claims.ExpiresAt.Time), func() {
				_ = conn.WriteControl(websocket.CloseMessage,
					websocket.FormatCloseMessage(closeTokenExpired, "token expired"),
					time.Now().Add(writeWait))
				_ = conn.Close()
			})
		}

		go c.writeLoop()
		go c.readLoop(h) // blocks until disconnect, then unregisters
	}
}

// writeLoop drains the Hub's fan-out into the socket.
func (c *Client) writeLoop() {
	ticker := time.NewTicker(pingInterval)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				// Hub closed the channel → shut this client down.
				_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// readLoop exists only to detect disconnects. We don't expect clients to
// send messages; anything they do send is ignored.
func (c *Client) readLoop(h *Hub) {
	defer h.unregister(c)
	defer func() {
		if c.expiry != nil {
			c.expiry.Stop()
		}
	}()
	c.conn.SetReadLimit(4 << 10) // 4KB — plenty for a heartbeat
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		if _, _, err := c.conn.NextReader(); err != nil {
			slog.Info("ws client disconnected", "email", c.email)
			return
		}
	}
}
