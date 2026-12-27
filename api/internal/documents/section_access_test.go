package documents

import (
	"context"
	"net/http/httptest"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
)

// itOnly opens the review section to the IT unit only.
type itOnly struct{}

func (itOnly) Allowed(c *httpx.Claims, key string) bool {
	return c != nil && key == sections.Review && c.UnitID == "IT"
}

func (a itOnly) Mine(c *httpx.Claims) []string {
	if a.Allowed(c, sections.Review) {
		return []string{sections.Review}
	}
	return []string{}
}

type sentEvent struct {
	typ   string
	allow func(*httpx.Claims) bool // nil: sent to everyone
}

type fakeBus struct{ sent []sentEvent }

func (b *fakeBus) Broadcast(typ string, _ any) { b.sent = append(b.sent, sentEvent{typ: typ}) }
func (b *fakeBus) BroadcastWhere(typ string, _ any, allow func(*httpx.Claims) bool) {
	b.sent = append(b.sent, sentEvent{typ: typ, allow: allow})
}

var (
	itDev   = &httpx.Claims{UserID: "dev", UnitID: "IT"}
	sales   = &httpx.Claims{UserID: "s1", UnitID: "Sales"}
	sysRoot = &httpx.Claims{UserID: "root", SystemRole: "admin", UnitID: "Board"}
)

func TestCanReadRestricted(t *testing.T) {
	v := readView{sections: itOnly{}}
	review := Document{Section: sections.Review}
	tests := []struct {
		name string
		c    *httpx.Claims
		d    Document
		want bool
	}{
		{"public document, anyone", sales, Document{}, true},
		{"review document, IT", itDev, review, true},
		{"review document, outside IT", sales, review, false},
		{"review document, system admin not named", sysRoot, review, false},
	}
	for _, tt := range tests {
		if got := v.canRead(tt.c, tt.d.gate()); got != tt.want {
			t.Errorf("%s: canRead = %v, want %v", tt.name, got, tt.want)
		}
	}
	if (readView{}).canRead(itDev, review.gate()) {
		t.Error("without section access no restricted document is readable")
	}
}

func TestSectionError(t *testing.T) {
	h := (&Handler{}).WithSections(itOnly{})
	tests := []struct {
		name    string
		c       *httpx.Claims
		section string
		status  int // 0: accepted
	}{
		{"no section", sales, "", 0},
		{"own section", itDev, sections.Review, 0},
		{"someone else's section", sales, sections.Review, 403},
		{"unknown section", itDev, "secret", 422},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		failed := h.sectionError(rec, tt.c, tt.section)
		if failed != (tt.status != 0) || (failed && rec.Code != tt.status) {
			t.Errorf("%s: failed=%v status=%d, want %d", tt.name, failed, rec.Code, tt.status)
		}
	}
}

func TestDefaultSection(t *testing.T) {
	if defaultSection(CategoryReview) != sections.Review {
		t.Error("a review report goes to the review section")
	}
	if defaultSection(CategorySpec) != "" || defaultSection("") != "" {
		t.Error("other materials stay open")
	}
}

func TestBroadcastDocReachesOnlyTheSection(t *testing.T) {
	bus := &fakeBus{}
	h := &Handler{bus: bus}
	h.WithSections(itOnly{})
	ctx := context.Background()
	h.broadcastDoc(ctx, EventDocumentUpdated, Document{}, nil)
	h.broadcastDoc(ctx, EventDocumentUpdated, Document{Section: sections.Review}, nil)
	if len(bus.sent) != 2 {
		t.Fatalf("sent = %d", len(bus.sent))
	}
	if bus.sent[0].allow != nil {
		t.Error("a public document's event goes to everyone")
	}
	allow := bus.sent[1].allow
	if allow == nil || !allow(itDev) || allow(sales) || allow(sysRoot) {
		t.Error("a review document's event must reach IT only")
	}
}

func TestListFilterSections(t *testing.T) {
	q := ListFilter{Sections: []string{sections.Review}}.query()
	or, _ := q["$or"].(bson.A)
	if len(or) != 2 {
		t.Fatalf("$or = %v", q["$or"])
	}
	clause, _ := or[1].(bson.M)
	in, _ := clause["section"].(bson.M)
	if got, _ := in["$in"].([]string); len(got) != 1 || got[0] != sections.Review {
		t.Errorf("caller's sections clause = %v", clause)
	}
}

func TestReadableReview(t *testing.T) {
	h := (&Handler{}).WithSections(itOnly{})
	report := Document{Category: CategoryReview, Section: sections.Review}
	tests := []struct {
		name string
		c    *httpx.Claims
		d    Document
		want bool
	}{
		{"review report, IT", itDev, report, true},
		{"review report, outside IT", sales, report, false},
		{"review report, system admin not named", sysRoot, report, false},
		{"review report taken out of the section, anyone", sales, Document{Category: CategoryReview}, true},
		{"not a review report, IT", itDev, Document{Category: CategorySpec}, false},
		{"another restricted document, IT", itDev, Document{Section: sections.Review}, false},
	}
	for _, tt := range tests {
		if got, err := h.readableReview(context.Background(), tt.c, tt.d); err != nil || got != tt.want {
			t.Errorf("%s: readableReview = %v, want %v", tt.name, got, tt.want)
		}
	}
}
