package paymentreq

import (
	"context"
	"slices"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestRecheckWindow(t *testing.T) {
	repo, db := testRepo(t)
	ctx := context.Background()
	h := NewRecheckHandler(ctx, nil, NewFlowRepo(db), repo)
	start := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 14)
	for id, date := range map[string]time.Time{
		"before": start.Add(-time.Millisecond), "first": start, "last": end.Add(-time.Millisecond), "after": end,
	} {
		if _, err := repo.requests.InsertOne(ctx, bson.M{"_id": id, "date": date, "active": true, "status": StatusAccepted}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := h.refs(ctx, start, end)
	if err != nil || !slices.Equal(got, []string{"first", "last"}) {
		t.Fatalf("recheck range: %v, %v", got, err)
	}
}
