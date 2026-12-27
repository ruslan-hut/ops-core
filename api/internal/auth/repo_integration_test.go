package auth

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Revocation against a real Mongo: set OPSCORE_TEST_MONGO_URI to run. Works in a
// uniquely named database and drops it afterwards.
func TestRepoRevocation(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	db := client.Database(fmt.Sprintf("opscore_test_revoke_%d", time.Now().UnixNano()))
	defer func() { _ = db.Drop(context.Background()) }()

	repo := NewRepo(db)
	if err := repo.Insert(ctx, User{ID: "U1", Email: "a@x", PinHash: "old"}); err != nil {
		t.Fatal(err)
	}

	// Without fields, and with them; the version rises from absent.
	if err := repo.UpdateAndRevoke(ctx, "U1", nil); err != nil {
		t.Fatalf("revoke alone: %v", err)
	}
	if err := repo.UpdateAndRevoke(ctx, "U1", bson.M{"pin_hash": "new"}); err != nil {
		t.Fatalf("revoke with fields: %v", err)
	}
	u, err := repo.FindByID(ctx, "U1")
	if err != nil {
		t.Fatal(err)
	}
	if u.SessionVersion != 2 || u.PinHash != "new" {
		t.Errorf("after two revocations: version %d, hash %q", u.SessionVersion, u.PinHash)
	}

	if revoked, err := repo.RefreshRevoked(ctx, "tok"); err != nil || revoked {
		t.Errorf("unknown token: %v %v", revoked, err)
	}
	exp := time.Now().Add(time.Hour)
	for range 2 { // signing out twice is not an error
		if err := repo.RevokeRefresh(ctx, "tok", exp); err != nil {
			t.Fatalf("revoke token: %v", err)
		}
	}
	if revoked, err := repo.RefreshRevoked(ctx, "tok"); err != nil || !revoked {
		t.Errorf("revoked token: %v %v", revoked, err)
	}
	if revoked, _ := repo.RefreshRevoked(ctx, "other"); revoked {
		t.Error("another token reads as revoked")
	}
	raw := bson.M{}
	if err := db.Collection("revoked_refresh_tokens").FindOne(ctx, bson.M{}).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if raw["_id"] == "tok" {
		t.Error("the token itself is stored")
	}
}

// A blocked chat is paused once, stays paused by hand, and resumes when the
// person writes again. Set OPSCORE_TEST_MONGO_URI to run.
func TestRepoBlockedChat(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	db := client.Database(fmt.Sprintf("opscore_test_blocked_%d", time.Now().UnixNano()))
	defer func() { _ = db.Drop(context.Background()) }()

	repo := NewRepo(db)
	for _, u := range []User{
		{ID: "U1", Email: "a@x", TelegramChatID: "100"},
		{ID: "U2", Email: "b@x", TelegramChatID: "200", TelegramPaused: true},
	} {
		if err := repo.Insert(ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	at := time.Now().UTC().Truncate(time.Millisecond)
	if paused, err := repo.PauseBlockedChat(ctx, "100", at); err != nil || !paused {
		t.Fatalf("first block: %v %v", paused, err)
	}
	if paused, err := repo.PauseBlockedChat(ctx, "100", at.Add(time.Minute)); err != nil || paused {
		t.Errorf("second block changed it again: %v %v", paused, err)
	}
	u, _ := repo.FindByID(ctx, "U1")
	if !u.TelegramPaused || u.TelegramBlockedAt == nil || !u.TelegramBlockedAt.Equal(at) {
		t.Errorf("after block: paused %v at %v", u.TelegramPaused, u.TelegramBlockedAt)
	}

	for _, id := range []string{"100", "200"} {
		if err := repo.ResumeBlockedChat(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	u, _ = repo.FindByID(ctx, "U1")
	if u.TelegramPaused || u.TelegramBlockedAt != nil {
		t.Errorf("after resume: paused %v at %v", u.TelegramPaused, u.TelegramBlockedAt)
	}
	if u, _ := repo.FindByID(ctx, "U2"); !u.TelegramPaused {
		t.Error("a link paused by hand was resumed")
	}
}
