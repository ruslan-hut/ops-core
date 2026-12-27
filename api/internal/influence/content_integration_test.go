package influence

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestContentLifecycle(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	router := chi.NewRouter()
	h.ContentRoutes(router)
	call := func(method, path, body string, want int) contentRow {
		t.Helper()
		r := httptest.NewRequest(method, "/influence/content/"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		var row contentRow
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &row); err != nil {
				t.Fatal(err)
			}
		}
		return row
	}
	n := call("POST", "contentNew", `{"name":"Base","types":["Photo"],"nuances":"Two angles"}`, 200)
	pos := `{"pos":"new:` + n.ID + `"}`
	call("POST", "contentTiktok", pos, 422)
	call("PATCH", "contentNew/"+n.ID, `{"sample":"ready","sampleAt":"2026-03-15"}`, 200)
	tt := call("POST", "contentTiktok", pos, 200)
	ig := call("POST", "contentOrders?move=1", pos, 200)
	for _, o := range []contentRow{tt, ig} {
		if o.NewID != n.ID || o.Status != "todo" || o.Comment != n.Nuances || len(o.Types) != 1 {
			t.Fatalf("order %+v", o)
		}
	}
	call("POST", "contentOrders?move=1", pos, 409)
	call("PATCH", "contentNew/"+n.ID, `{"name":"Changed"}`, 409)
	call("DELETE", "contentOrders/"+ig.ID, "", 204)
	call("POST", "contentOrders?move=1", pos, 200)
}
func TestContentTransferRoundTrip(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	for _, e := range []TransferEntity{ContentNew, ContentOrders, ContentTiktok} {
		header := string(e) + " ID,name,types\n"
		file := []byte(header + "source,Base,\"[\"\"Custom, type\"\"]\"\nsource,,\n")
		for _, step := range []struct {
			apply                      bool
			create, unchanged, applied int
		}{{false, 1, 1, 0}, {true, 1, 1, 1}, {true, 0, 2, 0}} {
			plan, err := h.planContent(ctx, e, file, step.apply)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Skipped != 0 || plan.Create != step.create || plan.Unchanged != step.unchanged || plan.Applied != step.applied {
				t.Fatalf("%s: %+v", e, plan)
			}
		}
	}
}
