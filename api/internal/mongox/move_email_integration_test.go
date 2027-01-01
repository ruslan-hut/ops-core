package mongox

import (
	"context"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// TestMoveEmail checks the move against a real MongoDB: array filters and the
// case-insensitive match are server behaviour, not something a fake can show.
func TestMoveEmail(t *testing.T) {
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
	db := cli.Database("opscore_move_email_test")
	defer func() { _ = db.Drop(ctx) }()

	const old, moved, other = "Old.Mailbox@example.net", "new.mailbox@example.com", "someone@x"
	mustInsert(ctx, t, db, "tasks", bson.M{
		"_id":         "T1",
		"owner_email": "old.mailbox@example.net",
		"created_by":  other,
		"responsible": bson.A{bson.M{"email": old, "name": "Катерина"}, bson.M{"email": other, "name": "Хтось"}},
		"reviewer":    bson.M{"email": old, "name": "Катерина"},
		"history":     bson.A{bson.M{"by": other}, bson.M{"by": old, "by_name": "Катерина"}},
		"steps":       bson.A{bson.M{"id": "s1", "done_by": old}, bson.M{"id": "s2", "done_by": other}},
	})
	mustInsert(ctx, t, db, "projects", bson.M{
		"_id":          "P1",
		"created_by":   old,
		"participants": bson.A{bson.M{"email": other}, bson.M{"email": old}},
	})
	mustInsert(ctx, t, db, "project_decisions", bson.M{
		"_id": "D1", "created_by": other, "reviewed_by": old,
		"readers": bson.A{bson.M{"email": other}, bson.M{"email": old}},
	})
	mustInsert(ctx, t, db, "notifications", bson.M{"_id": "N1", "recipient_email": old, "actor_email": other})
	// A user row is the source of truth for who this is: left alone.
	mustInsert(ctx, t, db, "users", bson.M{"_id": "U1", "email": moved, "manager_email": old})

	n, err := MoveEmail(ctx, db, old, moved)
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("nothing moved")
	}

	task := mustFind(ctx, t, db, "tasks", "T1")
	check(t, task, moved, "owner_email")
	check(t, task, other, "created_by")
	check(t, task, moved, "responsible", "0", "email")
	// Someone else in the same array stays put, and the name beside the
	// moved address is MigratePersonNames's to set, not ours.
	check(t, task, other, "responsible", "1", "email")
	check(t, task, "Катерина", "responsible", "0", "name")
	check(t, task, moved, "reviewer", "email")
	check(t, task, moved, "history", "1", "by")
	check(t, task, other, "history", "0", "by")
	check(t, task, moved, "steps", "0", "done_by")

	decision := mustFind(ctx, t, db, "project_decisions", "D1")
	check(t, decision, other, "created_by")
	check(t, decision, moved, "reviewed_by")
	check(t, decision, other, "readers", "0", "email")
	check(t, decision, moved, "readers", "1", "email")

	project := mustFind(ctx, t, db, "projects", "P1")
	check(t, project, moved, "created_by")
	check(t, project, moved, "participants", "1", "email")
	check(t, project, other, "participants", "0", "email")

	check(t, mustFind(ctx, t, db, "notifications", "N1"), moved, "recipient_email")
	user := mustFind(ctx, t, db, "users", "U1")
	check(t, user, moved, "email")
	check(t, user, moved, "manager_email")

	// Idempotent: a second run has nothing left to move.
	again, err := MoveEmail(ctx, db, old, moved)
	if err != nil {
		t.Fatal(err)
	}
	if again != 0 {
		t.Errorf("second run moved %d documents", again)
	}
	// Nothing to do when the address did not change.
	if same, err := MoveEmail(ctx, db, moved, moved); err != nil || same != 0 {
		t.Errorf("same address: %d, %v", same, err)
	}
}

// check asserts the string at a path, so a failure names the path rather
// than a type assertion deep in a decoded document.
func check(t *testing.T, doc bson.Raw, want string, path ...string) {
	t.Helper()
	v, err := doc.LookupErr(path...)
	if err != nil {
		t.Errorf("%v: %v", path, err)
		return
	}
	if got, ok := v.StringValueOK(); !ok || got != want {
		t.Errorf("%v = %q, want %q", path, got, want)
	}
}

func mustInsert(ctx context.Context, t *testing.T, db *mongo.Database, coll string, doc bson.M) {
	t.Helper()
	if _, err := db.Collection(coll).InsertOne(ctx, doc); err != nil {
		t.Fatal(err)
	}
}

func mustFind(ctx context.Context, t *testing.T, db *mongo.Database, coll, id string) bson.Raw {
	t.Helper()
	out, err := db.Collection(coll).FindOne(ctx, bson.M{"_id": id}).Raw()
	if err != nil {
		t.Fatal(err)
	}
	return out
}
