package notifications

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type recordingBus struct{ sent []Notification }

func (b *recordingBus) BroadcastTo(_, _ string, payload any) {
	b.sent = append(b.sent, payload.(Notification))
}

// testRepo needs a disposable MongoDB: set OPSCORE_TEST_MONGO_URI to run.
func testRepo(t *testing.T) *Repo {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("notifications_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	return NewRepo(db)
}

func TestWriteRowsBroadcastsStoredCreatedAt(t *testing.T) {
	repo := testRepo(t)
	bus := &recordingBus{}
	ctx := context.Background()
	before := time.Now().UTC().Add(-time.Second)

	if err := NewInboxSink(repo, bus).WriteDeadlinePassed(ctx, "T1", "title", []string{" A@x.io ", "b@x.io"}); err != nil {
		t.Fatal(err)
	}
	if len(bus.sent) != 2 {
		t.Fatalf("broadcasts = %d, want 2", len(bus.sent))
	}
	for _, n := range bus.sent {
		if n.CreatedAt.Before(before) {
			t.Fatalf("broadcast %s createdAt = %v, want stamped", n.RecipientEmail, n.CreatedAt)
		}
		stored, err := repo.ListForUser(ctx, n.RecipientEmail, false, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(stored) != 1 || !stored[0].CreatedAt.Equal(n.CreatedAt.Truncate(time.Millisecond)) {
			t.Fatalf("stored %v, broadcast %v", stored, n.CreatedAt)
		}
	}
}
