package guide

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestResultRevision(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if testing.Short() || uri == "" {
		t.Skip("requires OPSCORE_TEST_MONGO_URI")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database(fmt.Sprintf("opscore_test_guide_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	ctx := t.Context()
	r := NewRepo(db)
	test := SuiteTest{ID: "T1", Question: "Q"}
	if err := r.UpsertTests(ctx, []SuiteTest{test}, SuiteMeta{}); err != nil {
		t.Fatal(err)
	}
	first := time.Now().UTC().Truncate(time.Millisecond)
	next := first.Add(time.Millisecond)
	row := TestResult{TestID: test.ID, Question: test.Question, At: first}
	if err := r.SaveResult(ctx, row, &time.Time{}); err != nil {
		t.Fatal(err)
	}
	row.At = next
	if err := r.SaveResult(ctx, row, &first); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		base     time.Time
		question string
		retired  bool
	}{
		{"duplicate", time.Time{}, "Q", false},
		{"outdated", first, "Q", false},
		{"changed", next, "Q2", false},
		{"retired", next, "Q", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			test.Question, test.Retired = tc.question, tc.retired
			if err := r.UpsertTests(ctx, []SuiteTest{test}, SuiteMeta{}); err != nil {
				t.Fatal(err)
			}
			if err := r.SaveResult(ctx, row, &tc.base); !errors.Is(err, errResultChanged) {
				t.Fatalf("expected conflict, got %v", err)
			}
		})
	}
}
