package tg

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func testLinkRepo(t *testing.T) *LinkCodeRepo {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" || testing.Short() {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("tg_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	return NewLinkCodeRepo(db)
}

// A re-issued code keeps the wrong guesses already made, and an account is
// sent at most LinkCodeIssuesPerDay codes however many chats ask.
func TestLinkCodeGuessesAndIssueCap(t *testing.T) {
	r := testLinkRepo(t)
	ctx := context.Background()

	if err := r.Prepare(ctx, 1, "U1", "a@x", "@stranger"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Deliver(ctx, 1, DeliveryPortal); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < LinkCodeMaxAttempts-1; i++ {
		if _, _, err := r.Verify(ctx, 1, "000000x"); !errors.Is(err, ErrLinkBadCode) {
			t.Fatalf("guess %d: %v", i, err)
		}
	}
	if _, _, err := r.Deliver(ctx, 1, DeliveryPortal); err != nil {
		t.Fatal(err)
	}
	var row LinkCode
	if err := r.coll.FindOne(ctx, bson.M{"_id": int64(1)}).Decode(&row); err != nil {
		t.Fatal(err)
	}
	if row.Attempts != LinkCodeMaxAttempts-1 {
		t.Fatalf("attempts after re-issue = %d, want %d", row.Attempts, LinkCodeMaxAttempts-1)
	}

	// Two codes are already counted; fresh chats take the rest of the day's.
	for chat := int64(2); chat < LinkCodeIssuesPerDay; chat++ {
		if err := r.Prepare(ctx, chat, "U1", "a@x", "@stranger"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := r.Deliver(ctx, chat, DeliveryPortal); err != nil {
			t.Fatalf("chat %d: %v", chat, err)
		}
	}
	if err := r.Prepare(ctx, 99, "U1", "a@x", "@stranger"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Deliver(ctx, 99, DeliveryPortal); !errors.Is(err, ErrLinkLocked) {
		t.Fatalf("code past the day's cap: %v", err)
	}
	// Another account is not affected.
	if err := r.Prepare(ctx, 100, "U2", "b@x", "@b"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Deliver(ctx, 100, DeliveryPortal); err != nil {
		t.Fatalf("other account: %v", err)
	}
}
