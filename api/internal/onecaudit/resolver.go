package onecaudit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// NameResolver turns references into the names 1C shows for them. A
// reference it does not know is left out of the answer. It serves the web
// alone: nothing built for the agent goes through it.
type NameResolver interface {
	Resolve(ctx context.Context, refs []Ref) (map[Ref]string, error)
}

// MaxResolveBatch caps one call to the resolver: onec-mcp takes 1–500
// references a call and limits calls a minute, so batches go as large as it allows.
const MaxResolveBatch = 500

// Cache TTLs: a name an hour, a miss five minutes (the item may be created
// in 1C meanwhile). An error is not cached.
const (
	cacheHit  = time.Hour
	cacheMiss = 5 * time.Minute
	cacheCap  = 50_000
)

// CachedResolver remembers what the resolver behind it answered. With no
// resolver behind it every reference stays unresolved and the web shows the
// UUID.
type CachedResolver struct {
	next NameResolver
	now  func() time.Time

	mu    sync.Mutex
	items map[Ref]cacheEntry
}

type cacheEntry struct {
	name string
	exp  time.Time
}

// NewCachedResolver wraps next; nil next resolves nothing.
func NewCachedResolver(next NameResolver) *CachedResolver {
	return &CachedResolver{next: next, now: time.Now, items: map[Ref]cacheEntry{}}
}

// Configured reports whether a resolver stands behind the cache.
func (c *CachedResolver) Configured() bool { return c != nil && c.next != nil }

// Resolve answers from the cache and asks the resolver for the rest, in
// batches. A failing resolver leaves those references out, with the error.
func (c *CachedResolver) Resolve(ctx context.Context, refs []Ref) (map[Ref]string, error) {
	out := map[Ref]string{}
	if !c.Configured() {
		return out, nil
	}
	now := c.now()
	var ask []Ref
	seen := make(map[Ref]bool, len(refs))
	c.mu.Lock()
	for _, r := range refs {
		if seen[r] {
			continue
		}
		seen[r] = true
		e, ok := c.items[r]
		switch {
		case ok && now.Before(e.exp):
			if e.name != "" {
				out[r] = e.name
			}
		default:
			ask = append(ask, r)
		}
	}
	c.mu.Unlock()
	var firstErr error
	for start := 0; start < len(ask); start += MaxResolveBatch {
		batch := ask[start:min(start+MaxResolveBatch, len(ask))]
		got, err := c.next.Resolve(ctx, batch)
		if err != nil {
			firstErr = cmpErr(firstErr, err)
			continue
		}
		c.mu.Lock()
		if len(c.items)+len(batch) > cacheCap {
			c.prune(now)
		}
		for _, r := range batch {
			name, ok := got[r]
			exp := now.Add(cacheMiss)
			if ok && name != "" {
				exp = now.Add(cacheHit)
				out[r] = name
			}
			c.items[r] = cacheEntry{name: name, exp: exp}
		}
		c.mu.Unlock()
	}
	return out, firstErr
}

// prune drops expired entries, and everything when that is not enough.
// Called with mu held.
func (c *CachedResolver) prune(now time.Time) {
	for r, e := range c.items {
		if !now.Before(e.exp) {
			delete(c.items, r)
		}
	}
	if len(c.items) > cacheCap/2 {
		c.items = map[Ref]cacheEntry{}
	}
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// OneCResolver asks onec-mcp for names over REST (`<onec-mcp>/refs/resolve`)
// with OpsCore's MCP key (scope mcp:resolve:refs): POST {items:[{type,id}]}
// answers {items:[{type,id,label,found}]}, one per distinct reference; an item
// with found false stays a UUID. 429 / 502 / 503 are errors the cache does not
// keep, so the web asks again later.
type OneCResolver struct {
	endpoint string
	key      string
	client   *http.Client
}

// NewOneCResolver builds the client; an empty endpoint returns nil.
func NewOneCResolver(endpoint, key string, timeout time.Duration) *OneCResolver {
	if endpoint == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &OneCResolver{endpoint: endpoint, key: key, client: &http.Client{Timeout: timeout}}
}

type resolveItem struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	Found bool   `json:"found,omitempty"`
}

// maxResolveAnswer caps what is read of one answer.
const maxResolveAnswer = 4 << 20

// Resolve asks for one batch.
func (r *OneCResolver) Resolve(ctx context.Context, refs []Ref) (map[Ref]string, error) {
	items := make([]resolveItem, len(refs))
	for i, ref := range refs {
		items[i] = resolveItem{Type: ref.Type, ID: ref.ID}
	}
	body, err := json.Marshal(map[string]any{"items": items})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if r.key != "" {
		req.Header.Set("Authorization", "Bearer "+r.key)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("onec-mcp resolve: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("onec-mcp resolve: status %d", resp.StatusCode)
	}
	var res struct {
		Items []resolveItem `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResolveAnswer)).Decode(&res); err != nil {
		return nil, fmt.Errorf("onec-mcp resolve: decode: %w", err)
	}
	out := map[Ref]string{}
	for _, it := range res.Items {
		if ref, ok := ParseRef(it.Type + ":" + it.ID); ok && it.Found && it.Label != "" {
			out[ref] = it.Label
		}
	}
	return out, nil
}
