package mongox

import (
	"context"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Tasks in review get their hand-in time from history; those already late at
// rollout are marked escalated without an escalation; a second run changes
// nothing.
func TestMigrateReviewRequestedAt(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cli, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cli.Disconnect(ctx) }()
	db := cli.Database("opscore_review_requested_test")
	defer func() { _ = db.Drop(ctx) }()

	now := time.Now().UTC().Truncate(time.Millisecond)
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	handIn := func(at time.Time) bson.A {
		return bson.A{bson.M{"from": "in_progress", "to": "awaiting_review", "at": at}}
	}
	// Late: handed in a week ago, deadline six days ago.
	mustInsert(ctx, t, db, "tasks", bson.M{"_id": "late", "status": "awaiting_review", "deadline": ago(144), "history": handIn(ago(168))})
	// In review, deadline ahead.
	mustInsert(ctx, t, db, "tasks", bson.M{"_id": "fresh", "status": "awaiting_review", "deadline": now.Add(48 * time.Hour), "history": handIn(ago(1))})
	// No hand-in in its history, deadline long gone.
	mustInsert(ctx, t, db, "tasks", bson.M{"_id": "nohist", "status": "awaiting_review", "deadline": ago(200), "history": bson.A{}})
	// Not in review.
	mustInsert(ctx, t, db, "tasks", bson.M{"_id": "work", "status": "in_progress", "deadline": ago(200), "history": handIn(ago(300))})

	if n, err := MigrateReviewRequestedAt(ctx, db); err != nil || n != 3 {
		t.Fatalf("first run: n=%d err=%v, want 3", n, err)
	}
	get := func(id string) tasks.Task {
		var x tasks.Task
		if err := db.Collection("tasks").FindOne(ctx, bson.M{"_id": id}).Decode(&x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	if x := get("late"); x.ReviewRequestedAt == nil || !x.ReviewRequestedAt.Equal(ago(168)) || x.ReviewMissedAt == nil {
		t.Errorf("late: requested %v, missed %v", x.ReviewRequestedAt, x.ReviewMissedAt)
	}
	if x := get("fresh"); x.ReviewRequestedAt == nil || x.ReviewMissedAt != nil {
		t.Errorf("fresh: requested %v, missed %v", x.ReviewRequestedAt, x.ReviewMissedAt)
	}
	if x := get("nohist"); x.ReviewRequestedAt != nil || x.ReviewMissedAt == nil {
		t.Errorf("nohist: requested %v, missed %v", x.ReviewRequestedAt, x.ReviewMissedAt)
	}
	if x := get("work"); x.ReviewRequestedAt != nil || x.ReviewMissedAt != nil {
		t.Errorf("work touched: %+v", x)
	}
	if n, err := MigrateReviewRequestedAt(ctx, db); err != nil || n != 0 {
		t.Fatalf("second run: n=%d err=%v, want 0", n, err)
	}
}
