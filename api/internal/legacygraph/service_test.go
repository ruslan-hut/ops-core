package legacygraph

import (
	"context"
	"errors"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// flakyCatalog fails while fail is set, then serves the fixture nodes.
type flakyCatalog struct{ fail *bool }

func (f flakyCatalog) List(context.Context) ([]responsibility.Node, error) {
	if *f.fail {
		return nil, errors.New("transient db error")
	}
	return fixtureInput().Nodes, nil
}

// A failed Refresh must re-arm the stale flag: the pending rebuild was not
// delivered, so the short poll retries in seconds instead of leaving stale
// data unflagged until the safety ticker.
func TestRefreshFailureKeepsStaleFlag(t *testing.T) {
	in := fixtureInput()
	fail := true
	svc := NewService(
		flakyCatalog{fail: &fail},
		fakeMatrix(in.Rows),
		fakeDocs{metas: in.Docs, links: in.DocLinks},
		in.Org,
		nil,
		in.BaseURL,
	)
	ctx := context.Background()

	svc.MarkStale()
	if err := svc.Refresh(ctx); err == nil {
		t.Fatal("expected the flaky refresh to fail")
	}
	if !svc.stale.Load() {
		t.Fatal("stale flag lost after a failed refresh — the poll would stop retrying")
	}
	if svc.lastErr.Load() == nil {
		t.Error("failed refresh did not record lastErr")
	}

	fail = false
	if err := svc.Refresh(ctx); err != nil {
		t.Fatalf("recovered refresh failed: %v", err)
	}
	if svc.stale.Load() {
		t.Error("stale flag still set after a successful refresh")
	}
	if svc.lastErr.Load() != nil {
		t.Error("lastErr not cleared after a successful refresh")
	}
	if svc.Index() == nil {
		t.Error("no snapshot published after a successful refresh")
	}
}
