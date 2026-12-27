package audit

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// testRepo needs a disposable MongoDB: set OPSCORE_TEST_MONGO_URI to run. It
// works in a uniquely named database and drops it afterwards.
func testRepo(t *testing.T) *Repo {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" || testing.Short() {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("audit_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	return NewRepo(db)
}

// Pages go back in time from the oldest entry shown, and the actor narrows them.
func TestListPagesBackAndFiltersByActor(t *testing.T) {
	r := testRepo(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	for i, actor := range []string{"a@x", "b@x", "a@x", "a@x"} {
		e := Entry{At: base.Add(time.Duration(i) * time.Minute), Actor: actor, Method: "PATCH", Route: "/users/{id}", Status: 200,
			Body: map[string]any{"n": i}}
		if err := r.Record(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	first, err := r.List(ctx, bson.ObjectID{}, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || !first[0].At.Equal(base.Add(3*time.Minute)) {
		t.Fatalf("first page = %+v", first)
	}
	// The body comes back as an object, the way it was sent.
	if body, ok := first[0].Body.(bson.D); ok {
		t.Fatalf("body decoded as bson.D (JSON would be a list of pairs): %v", body)
	}
	if m, ok := first[0].Body.(bson.M); !ok || m["n"] == nil {
		if m2, ok2 := first[0].Body.(map[string]any); !ok2 || m2["n"] == nil {
			t.Fatalf("body = %#v, want an object with n", first[0].Body)
		}
	}
	next, err := r.List(ctx, first[1].ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(next) != 2 || !next[0].At.Equal(base.Add(time.Minute)) {
		t.Fatalf("second page = %+v", next)
	}
	mine, err := r.List(ctx, bson.ObjectID{}, "a@x", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 3 {
		t.Fatalf("a@x entries = %d, want 3", len(mine))
	}
}
