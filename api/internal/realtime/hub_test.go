package realtime

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func TestBroadcastWhereReachesOnlyAllowed(t *testing.T) {
	h := NewHub()
	alice := &Client{send: make(chan []byte, 1), email: "alice@x", claims: &httpx.Claims{Email: "alice@x"}}
	bob := &Client{send: make(chan []byte, 1), email: "bob@x", claims: &httpx.Claims{Email: "bob@x"}}
	anon := &Client{send: make(chan []byte, 1)} // no claims: never a recipient
	for _, c := range []*Client{alice, bob, anon} {
		h.register(c)
	}

	h.BroadcastWhere("task.updated", map[string]string{"id": "T1"},
		func(c *httpx.Claims) bool { return c.Email == "alice@x" })

	if len(alice.send) != 1 {
		t.Error("allowed client must receive the event")
	}
	if len(bob.send) != 0 || len(anon.send) != 0 {
		t.Error("event leaked to a client that may not read it")
	}

	// An expired token gets nothing, even if its claims would allow it.
	<-alice.send
	alice.claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Second))
	h.BroadcastWhere("task.updated", nil, func(*httpx.Claims) bool { return true })
	if len(alice.send) != 0 {
		t.Error("expired socket must not receive events")
	}
}

func TestFullBufferHangsUp(t *testing.T) {
	h := NewHub()
	c := &Client{send: make(chan []byte, 1), email: "alice@x", claims: &httpx.Claims{Email: "alice@x"}}
	h.register(c)
	all := func(*httpx.Claims) bool { return true }

	h.BroadcastWhere("task.updated", nil, all)
	if c.lagged {
		t.Fatal("a socket with room must stay open")
	}
	h.BroadcastWhere("task.updated", nil, all)
	if !c.lagged {
		t.Error("a socket that missed an event must be hung up")
	}
}
