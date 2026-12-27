package onecsync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/mongox"
	"github.com/ruslan-hut/ops-core/api/internal/notices"
)

type noticeUsers map[string]auth.User

func (u noticeUsers) FindByID(_ context.Context, id string) (auth.User, error) {
	if v, ok := u[id]; ok {
		return v, nil
	}
	return auth.User{}, auth.ErrNotFound
}

type countingInbox struct {
	mu sync.Mutex
	n  int
}

func (c *countingInbox) WriteNotice(context.Context, string, string, string, string, string, string, []string) error {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	return nil
}

func TestPostNotices(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" || testing.Short() {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	ctx := context.Background()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("onecsync_notices_" + uuid.NewString()[:8])
	t.Cleanup(func() { _ = db.Drop(ctx); _ = client.Disconnect(ctx) })
	if err := mongox.EnsureIndexes(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := notices.NewRepo(db)
	if err := repo.SetRecipients(ctx, notices.TypeStockBackInStock, []string{"u1"}, ""); err != nil {
		t.Fatal(err)
	}
	inbox := &countingInbox{}
	svc := notices.NewService(repo, noticeUsers{"u1": {ID: "u1", Email: "inna@x"}}, inbox, nil)
	h := NewHandler(nil, nil, nil, nil, NewLogRepo(db)).WithNotices(svc)

	post := func(body, query string) (*httptest.ResponseRecorder, map[string]any) {
		w := httptest.NewRecorder()
		h.PostNotices(w, httptest.NewRequest(http.MethodPost, "/notifications"+query, strings.NewReader(body)))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w, out
	}

	stock := `"stock":{"sku":"SKU-1","name":"Гель X","warehouse":"Склад UA","available":120,"threshold":99.5,"day":"2026-12-04"}`
	one := `{"type":"stock_back_in_stock","subject":"ignored","url":"https://b2b.example.com/p/SKU-1","dedupKey":"SKU-1|UA|stock_back_in_stock",` + stock + `}`
	ev := func(typ, key string) string {
		return `{"type":"` + typ + `","dedupKey":"` + key + `",` + stock + `}`
	}

	tests := []struct {
		name, body, query string
		code              int
		check             func(t *testing.T, out map[string]any)
	}{
		{"single object", one, "", 200, func(t *testing.T, out map[string]any) {
			if out["delivered"] != float64(1) {
				t.Errorf("%v", out)
			}
		}},
		{"repeat in an array", "[" + one + "]", "", 200, func(t *testing.T, out map[string]any) {
			res := out["results"].([]any)[0].(map[string]any)
			if out["duplicates"] != float64(1) || res["status"] != "duplicate" {
				t.Errorf("%v", out)
			}
		}},
		{"type nobody receives", "[" + ev("stock_low", "k") + "]", "", 200, func(t *testing.T, out map[string]any) {
			if out["noRecipients"] != float64(1) {
				t.Errorf("%v", out)
			}
		}},
		{"dry run", "[" + ev("stock_back_in_stock", "dry") + "]", "?dryRun=1", 200, func(t *testing.T, out map[string]any) {
			if out["dryRun"] != true || out["delivered"] != float64(0) {
				t.Errorf("%v", out)
			}
		}},
		{"one bad row refuses the batch", "[" + ev("stock_back_in_stock", "ok-2") + `,{"type":"stock_gone","dedupKey":"x"}]`, "", 422, func(t *testing.T, out map[string]any) {
			d, _ := out["details"].(map[string]any)
			if out["code"] != "unknown_type" || d["index"] != float64(1) {
				t.Errorf("%v", out)
			}
		}},
		{"stock type without stock", `[{"type":"stock_low","subject":"Мало","text":"3 шт.","dedupKey":"old"}]`, "", 422, func(t *testing.T, out map[string]any) {
			d, _ := out["details"].(map[string]any)
			if out["code"] != "required" || d["field"] != "stock" {
				t.Errorf("%v", out)
			}
		}},
		{"threshold as text", `[{"type":"stock_low","dedupKey":"s","stock":{"name":"n","warehouse":"w","available":1,"threshold":"10","day":"2026-12-04"}}]`, "", 400, nil},
		{"bad day", `[{"type":"stock_low","dedupKey":"s","stock":{"name":"n","warehouse":"w","available":1,"threshold":10,"day":"4.12.2026"}}]`, "", 422, func(t *testing.T, out map[string]any) {
			d, _ := out["details"].(map[string]any)
			if out["code"] != "invalid_date" || d["field"] != "stock.day" {
				t.Errorf("%v", out)
			}
		}},
		{"empty", `[]`, "", 422, nil},
		{"not json", `{`, "", 400, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, out := post(tc.body, tc.query)
			if w.Code != tc.code {
				t.Fatalf("code = %d, body %s", w.Code, w.Body)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
	if inbox.n != 1 {
		t.Errorf("inbox writes = %d, want 1: the refused batch must deliver nothing", inbox.n)
	}

	runs, err := NewLogRepo(db).Recent(ctx, 10)
	if err != nil || len(runs) != 4 || runs[0].Entity != "notifications" {
		t.Errorf("runs = %+v, %v", runs, err)
	}
}
