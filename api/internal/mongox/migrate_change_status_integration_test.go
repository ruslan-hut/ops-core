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

// Old deadline and people log rows get the status the task had then; rows that
// already carry one, and a second run, change nothing.
func TestMigrateChangeStatus(t *testing.T) {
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
	db := cli.Database("opscore_change_status_test")
	defer func() { _ = db.Drop(ctx) }()

	day := func(d int) time.Time { return time.Date(2026, 11, d, 9, 0, 0, 0, time.UTC) }
	mustInsert(ctx, t, db, "tasks", bson.M{
		"_id": "T1", "status": "closed",
		"history": bson.A{
			bson.M{"from": "draft", "to": "awaiting_start", "at": day(2)},
			bson.M{"from": "awaiting_start", "to": "in_progress", "at": day(4)},
			bson.M{"from": "in_progress", "to": "closed", "at": day(8)},
		},
		"deadline_changes": bson.A{
			bson.M{"to": day(10), "by": "a@x", "at": day(1), "via": "edit"},
			bson.M{"to": day(12), "by": "a@x", "at": day(5), "via": "edit"},
			bson.M{"to": day(14), "by": "a@x", "at": day(6), "via": "edit", "status": "blocked", "role": "chief"},
		},
		"people_changes": bson.A{bson.M{"field": "responsible", "by": "a@x", "at": day(3)}},
	})
	mustInsert(ctx, t, db, "tasks", bson.M{"_id": "T2", "status": "draft"})

	n, err := MigrateChangeStatus(ctx, db)
	if err != nil || n != 1 {
		t.Fatalf("first run: %d, %v", n, err)
	}
	var got tasks.Task
	if err := db.Collection("tasks").FindOne(ctx, bson.M{"_id": "T1"}).Decode(&got); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"draft", "in_progress", "blocked"} {
		if got.DeadlineChanges[i].Status != want {
			t.Errorf("deadline row %d: %q, want %q", i, got.DeadlineChanges[i].Status, want)
		}
	}
	if got.DeadlineChanges[2].Role != "chief" || got.DeadlineChanges[0].Role != "" {
		t.Error("roles are left as they were")
	}
	if got.PeopleChanges[0].Status != "awaiting_start" {
		t.Errorf("people row: %q", got.PeopleChanges[0].Status)
	}
	if n, err := MigrateChangeStatus(ctx, db); err != nil || n != 0 {
		t.Fatalf("second run: %d, %v", n, err)
	}
}
