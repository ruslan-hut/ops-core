package onecaudit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const (
	uA = "8f1c2d3e-0000-4000-8000-00000000000a"
	uB = "8f1c2d3e-0000-4000-8000-00000000000b"
)

// fakeOneC is onec-mcp's /refs/resolve: a bearer key, 1–500 items in,
// each back with found and, when found, its label.
func fakeOneC(t *testing.T, key string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		var in struct {
			Items []resolveItem `json:"items"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		if len(in.Items) == 0 || len(in.Items) > 500 {
			http.Error(w, `{"error":"invalid_request"}`, http.StatusBadRequest)
			return
		}
		for i := range in.Items {
			switch in.Items[i].ID {
			case uA:
				in.Items[i].Label, in.Items[i].Found = "ТОВ Постачальник", true
			case uB:
				// A label without found is not a name: found decides.
				in.Items[i].Label = "stale"
			}
		}
		_ = json.NewEncoder(w).Encode(in)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestOneCResolver(t *testing.T) {
	ts := fakeOneC(t, "k1")
	r := NewOneCResolver(ts.URL, "k1", 5*time.Second)
	got, err := r.Resolve(context.Background(), []Ref{{"Catalog.Контрагенты", uA}, {"Catalog.Контрагенты", uB}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[Ref{"Catalog.Контрагенты", uA}] != "ТОВ Постачальник" {
		t.Errorf("got %v", got)
	}
	bad := NewOneCResolver(ts.URL, "wrong", 5*time.Second)
	if _, err := bad.Resolve(context.Background(), []Ref{{"User", uA}}); err == nil {
		t.Error("a refused key must be an error")
	}
	if NewOneCResolver("", "k", 0) != nil {
		t.Error("no endpoint, no resolver")
	}
}

type countingResolver struct {
	calls int
	names map[Ref]string
	err   error
}

func (c *countingResolver) Resolve(_ context.Context, refs []Ref) (map[Ref]string, error) {
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	out := map[Ref]string{}
	for _, r := range refs {
		if n, ok := c.names[r]; ok {
			out[r] = n
		}
	}
	return out, nil
}

func TestCachedResolver(t *testing.T) {
	a, b := Ref{"User", uA}, Ref{"User", uB}
	next := &countingResolver{names: map[Ref]string{a: "Іван"}}
	c := NewCachedResolver(next)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	ctx := context.Background()

	got, err := c.Resolve(ctx, []Ref{a, b})
	if err != nil || got[a] != "Іван" || len(got) != 1 || next.calls != 1 {
		t.Fatalf("first: %v %v calls=%d", got, err, next.calls)
	}
	// Hit and miss are both cached.
	if _, _ = c.Resolve(ctx, []Ref{a, b}); next.calls != 1 {
		t.Errorf("cached: calls=%d", next.calls)
	}
	// The miss expires after five minutes, the hit stays.
	now = now.Add(6 * time.Minute)
	next.names[b] = "Петро"
	got, _ = c.Resolve(ctx, []Ref{a, b})
	if next.calls != 2 || got[b] != "Петро" || got[a] != "Іван" {
		t.Errorf("after miss TTL: %v calls=%d", got, next.calls)
	}
	// An error is not cached and leaves the names out.
	now = now.Add(2 * time.Hour)
	next.err = errors.New("down")
	got, err = c.Resolve(ctx, []Ref{a})
	if err == nil || len(got) != 0 {
		t.Errorf("error: %v %v", got, err)
	}
	next.err = nil
	if got, _ = c.Resolve(ctx, []Ref{a}); got[a] != "Іван" || next.calls != 4 {
		t.Errorf("after error: %v calls=%d", got, next.calls)
	}

	// Nothing behind the cache: nothing resolves, no error.
	none := NewCachedResolver(nil)
	if got, err := none.Resolve(ctx, []Ref{a}); err != nil || len(got) != 0 || none.Configured() {
		t.Errorf("unconfigured: %v %v", got, err)
	}
}
