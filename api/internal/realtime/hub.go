// Package realtime is a pragmatic pub/sub broadcaster driving the WebSocket
// backbone. Mutations on tasks/BPs/recurring/templates call hub.Broadcast
// and every connected client receives the event on its next socket read.
//
// Design choices:
//   - Single-process in-memory hub. We run one API binary; no Redis/pub-sub
//     needed at this scale. If we ever horizontal-scale, swap the Hub for
//     a Redis pubsub adapter.
//   - Per-client outbound buffer (32 events). A slow consumer that falls
//     behind is hung up rather than allowed to block the broadcast —
//     Angular reconnects and re-reads the list.
package realtime

import (
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Event is what gets serialized and sent to every client.
// `Type` is a dot-namespaced tag ("task.updated", "bp.deleted", …) so
// the client can route to the right store in one switch.
type Event struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// Known event types. Keep in sync with web/src/app/core/realtime.service.ts.
const (
	EventTaskCreated   = "task.created"
	EventTaskUpdated   = "task.updated"
	EventTaskEscalated = "task.escalated"
	// After bulk mutations we don't ship N individual events; clients just
	// re-fetch on receiving this sentinel.
	EventTasksReload = "tasks.reload"
	// Admin hard delete. Payload {ids}: clients re-fetch tasks and drop
	// the inbox rows about those ids, which the server has already erased.
	EventTasksPurged = "tasks.purged"
	EventBpCreated   = "bp.created"
	EventBpUpdated   = "bp.updated"
	EventBpDeleted   = "bp.deleted"
	// Fired when a 30-day liveness review answers "not alive" and the BP
	// drops back into in_progress. bp.updated is also fired so generic
	// listeners can refresh; bp.reverted lets specific listeners (toast,
	// dashboard widget) react with a more specific UX.
	EventBpReverted       = "bp.reverted"
	EventRecurringCreated = "recurring.created"
	EventRecurringUpdated = "recurring.updated"
	EventRecurringDeleted = "recurring.deleted"
	EventTemplateCreated  = "template.created"
	EventTemplateUpdated  = "template.updated"
	EventTemplateDeleted  = "template.deleted"
	EventPlaybookCreated  = "playbook.created"
	EventPlaybookUpdated  = "playbook.updated"
	EventPlaybookArchived = "playbook.archived"
	EventPlaybookDeleted  = "playbook.deleted"
	EventRunCreated       = "run.created"
	EventRunRescheduled   = "run.rescheduled"
	EventRunCancelled     = "run.cancelled"
	EventRunCompleted     = "run.completed"
	EventRunDeleted       = "run.deleted"
)

// Hub tracks all connected WebSocket clients and fans out events.
// Safe for concurrent use.
type Hub struct {
	mu      sync.RWMutex
	clients map[*Client]struct{}
}

func NewHub() *Hub {
	return &Hub{clients: map[*Client]struct{}{}}
}

func (h *Hub) register(c *Client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *Hub) unregister(c *Client) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
	}
	h.mu.Unlock()
}

// Broadcast ships an event to every connected client. A client whose buffer
// is full is hung up (fellBehind): its reconnect re-fetches the canonical
// state.
func (h *Hub) Broadcast(typ string, payload any) {
	// Marshal once so every client writer ships identical bytes.
	raw, err := json.Marshal(Event{Type: typ, Payload: payload})
	if err != nil {
		slog.Error("realtime marshal failed", "type", typ, "err", err)
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		select {
		case c.send <- raw:
		default:
			c.fellBehind()
		}
	}
}

// ClientCount returns the number of currently-connected clients. Used only
// for diagnostics / metrics.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// BroadcastWhere ships an event only to clients whose identity passes allow.
// Anything a recipient must be entitled to read — a task above all — goes
// through here, never Broadcast: every open socket belongs to some
// authenticated user, but not every user may see every task.
func (h *Hub) BroadcastWhere(typ string, payload any, allow func(*httpx.Claims) bool) {
	raw, err := json.Marshal(Event{Type: typ, Payload: payload})
	if err != nil {
		slog.Error("realtime marshal failed", "type", typ, "err", err)
		return
	}
	now := time.Now()
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		if c.claims == nil || expired(c.claims, now) || !allow(c.claims) {
			continue
		}
		select {
		case c.send <- raw:
		default:
			c.fellBehind()
		}
	}
}

// expired reports whether a socket's token is past its expiry — such a
// socket is about to be closed and must not receive anything meanwhile.
func expired(c *httpx.Claims, now time.Time) bool {
	return c.ExpiresAt != nil && !now.Before(c.ExpiresAt.Time)
}

// BroadcastTo ships an event only to clients whose authenticated email
// matches `email` (case-insensitive). Used for per-recipient pushes
// like the in-app inbox: the row only matters to the person it was
// written for, no need to leak it across the hub. Multiple tabs of the
// same user all receive the event. Silently no-op when nobody matches.
func (h *Hub) BroadcastTo(email, typ string, payload any) {
	if email == "" {
		return
	}
	target := strings.ToLower(strings.TrimSpace(email))
	raw, err := json.Marshal(Event{Type: typ, Payload: payload})
	if err != nil {
		slog.Error("realtime marshal failed", "type", typ, "err", err)
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		if strings.ToLower(c.email) != target {
			continue
		}
		select {
		case c.send <- raw:
		default:
			c.fellBehind()
		}
	}
}
