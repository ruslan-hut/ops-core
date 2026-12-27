package onecsync

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/paymentreq"
)

// Someone 1C removed keeps no way into payment requests; an admin's account stays,
// and with it what an admin granted, but the 1C role goes either way.
func TestDropPaymentAccess(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db := client.Database("onecsync_test_" + uuid.NewString()[:8])
	t.Cleanup(func() { _ = db.Drop(ctx); _ = client.Disconnect(ctx) })
	users := auth.NewRepo(db)

	cases := []struct {
		name       string
		user       auth.User
		grants     bool
		wantGrant  bool
		wantChange int
	}{
		{"person with grants", auth.User{ID: "a", Email: "a@x", OneCRef: "e-a", PaymentRequestsGrant: true, PaymentRequestsViewAll: true}, true, false, 1},
		{"person with only the 1C role", auth.User{ID: "b", Email: "b@x", OneCRef: "e-b"}, true, false, 0},
		{"admin account that stays", auth.User{ID: "c", Email: "c@x", OneCRef: "e-c", SystemRole: auth.SysAdmin, PaymentRequestsGrant: true}, false, true, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := users.Insert(ctx, c.user); err != nil {
				t.Fatal(err)
			}
			store := &fakePaymentStore{}
			s := (&Syncer{users: users}).WithPaymentRequests(store)
			if err := s.dropPaymentAccess(ctx, c.user, c.grants); err != nil {
				t.Fatal(err)
			}
			if len(store.removed) != 1 || store.removed[0] != c.user.OneCRef {
				t.Errorf("1C role must go: %v", store.removed)
			}
			if len(store.changes) != c.wantChange {
				t.Errorf("journal rows: %+v", store.changes)
			}
			if c.wantChange == 1 && store.changes[0].Actor != paymentreq.ActorOneC {
				t.Errorf("actor: %q", store.changes[0].Actor)
			}
			after, err := users.FindByID(ctx, c.user.ID)
			if err != nil {
				t.Fatal(err)
			}
			if after.PaymentRequestsGrant != c.wantGrant {
				t.Errorf("grant: %v, want %v", after.PaymentRequestsGrant, c.wantGrant)
			}
			if !c.wantGrant && after.PaymentRequestsViewAll {
				t.Error("viewAll must go")
			}
		})
	}
}
