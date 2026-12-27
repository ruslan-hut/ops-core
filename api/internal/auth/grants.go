package auth

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Grants is the admin-switched editor grants of one person, as the gates read
// them on every request.
type Grants struct {
	GraphEditor  bool
	MatrixEditor bool
}

// GrantCache holds every person's editor grants in memory so a switch on the
// admin screen reaches the next request instead of the next token (up to
// JWT.AccessTTL later). The token still carries the grants — the bot, the guide
// and old clients read them there — but behind httpx.CurrentGrants the cache
// wins. Writes in this process go through Put; anything written behind the
// API's back (cmd/migrate, a manual fix) arrives with the periodic Load.
type GrantCache struct {
	list func(ctx context.Context) ([]User, error)

	mu     sync.RWMutex
	grants map[string]Grants
	loaded bool
}

// NewGrantCache wires the cache to the users list. Call Load before serving.
func NewGrantCache(list func(ctx context.Context) ([]User, error)) *GrantCache {
	return &GrantCache{list: list, grants: map[string]Grants{}}
}

// Load replaces the cache with what the users collection holds now.
func (g *GrantCache) Load(ctx context.Context) error {
	users, err := g.list(ctx)
	if err != nil {
		return err
	}
	m := make(map[string]Grants, len(users))
	for _, u := range users {
		m[u.ID] = GrantsOf(u)
	}
	g.mu.Lock()
	g.grants = m
	g.loaded = true
	g.mu.Unlock()
	return nil
}

// Run re-reads the collection every interval until ctx ends. A failed read
// keeps the previous answer: a database blip must not strip everyone's grants.
func (g *GrantCache) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := g.Load(ctx); err != nil {
				slog.Warn("auth.grants_reload_failed", "err", err)
			}
		}
	}
}

// Put records one person's grants as just stored.
func (g *GrantCache) Put(u User) {
	g.mu.Lock()
	g.grants[u.ID] = GrantsOf(u)
	g.mu.Unlock()
}

// CurrentGrants answers the person's grants and whether the cache knows them.
// An unknown person (created after the last load, or before the first one)
// keeps what the token says.
func (g *GrantCache) CurrentGrants(userID string) (graphEditor, matrixEditor, ok bool) {
	if g == nil {
		return false, false, false
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	if !g.loaded {
		return false, false, false
	}
	gr, ok := g.grants[userID]
	return gr.GraphEditor, gr.MatrixEditor, ok
}

// GrantsOf reads the grants off a user record.
func GrantsOf(u User) Grants {
	return Grants{GraphEditor: u.GraphEditor, MatrixEditor: u.MatrixEditor}
}
