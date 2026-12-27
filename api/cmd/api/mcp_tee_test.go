package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

type countingHub struct{ all, where []string }

func (h *countingHub) Broadcast(typ string, _ any) { h.all = append(h.all, typ) }
func (h *countingHub) BroadcastWhere(typ string, _ any, _ func(*httpx.Claims) bool) {
	h.where = append(h.where, typ)
}

type staleFlag struct{ marked int }

func (f *staleFlag) MarkStale() { f.marked++ }

// Every event that changes what the graph indexes read marks them stale,
// whichever path it takes to the hub — a closed document's events take
// BroadcastWhere.
func TestMCPTeeMarksIndexes(t *testing.T) {
	cases := []struct {
		name  string
		typ   string
		where bool
		stale bool
	}{
		{"open document", documents.EventDocumentUpdated, false, true},
		{"closed document", documents.EventDocumentUpdated, true, true},
		{"readers lost a document", documents.EventDocumentDeleted, true, true},
		{"closed document created", documents.EventDocumentCreated, true, true},
		{"responsibility", responsibility.EventChanged, false, true},
		{"graph", graph.EventChanged, false, true},
		{"task", "task.updated", true, false},
		{"project", "project.updated", false, false},
	}
	for _, c := range cases {
		hub := &countingHub{}
		wiki, legacy := &staleFlag{}, &staleFlag{}
		tee := mcpTee{hub: hub, indexes: []staleMarker{wiki, legacy}}
		if c.where {
			tee.BroadcastWhere(c.typ, nil, func(*httpx.Claims) bool { return true })
		} else {
			tee.Broadcast(c.typ, nil)
		}
		if got := len(hub.all) + len(hub.where); got != 1 {
			t.Errorf("%s: hub got %d events, want 1", c.name, got)
		}
		if (wiki.marked > 0) != c.stale || (legacy.marked > 0) != c.stale {
			t.Errorf("%s: marked wiki=%d legacy=%d, want stale=%v", c.name, wiki.marked, legacy.marked, c.stale)
		}
	}
}

// Closing an open document through the real handler reaches the graph
// indexes at once. It used to wait for the five-minute rebuild: every event
// of a closed document goes through BroadcastWhere, which marked nothing.
// A disposable MongoDB, set OPSCORE_TEST_MONGO_URI to run.
func TestClosingADocumentMarksTheGraphIndexes(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("mcptee_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	ctx := context.Background()
	repo := documents.NewRepo(db)
	now := time.Now().UTC()
	if err := repo.Insert(ctx, documents.Document{
		ID: "DC1", Title: "Open", Kind: documents.KindDocument, Lang: "uk", Status: documents.StatusManual,
		CreatedBy: "root@x", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	hub := &countingHub{}
	wiki := &staleFlag{}
	h := documents.NewHandler(repo, files.NewRepo(db), nil, documents.NewFetcher("", ""),
		mcpTee{hub: hub, indexes: []staleMarker{wiki}})

	r := chi.NewRouter()
	r.Patch("/documents/{id}", h.Patch)
	admin := &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}
	req := httptest.NewRequest(http.MethodPatch, "/documents/DC1",
		strings.NewReader(`{"access":"department","ownerUnitId":"SALES"}`)).WithContext(httpx.WithClaims(ctx, admin))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch = %d %s", rec.Code, rec.Body.String())
	}
	if len(hub.all) != 0 || len(hub.where) == 0 {
		t.Fatalf("closing went out as all=%v where=%v — the test no longer covers the scoped path", hub.all, hub.where)
	}
	if wiki.marked == 0 {
		t.Error("closing a document left the graph index as it was")
	}
}
