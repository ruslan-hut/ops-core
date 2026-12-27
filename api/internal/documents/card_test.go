package documents

import (
	"context"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestCardOpen(t *testing.T) {
	tests := []struct {
		name string
		d    Document
		want bool
	}{
		{"company", Document{}, true},
		{"chiefs", Document{Access: AccessChiefs}, true},
		{"department", Document{Access: AccessDepartment, OwnerUnitID: "MKT"}, true},
		{"people", Document{Access: AccessPeople, Readers: []string{"a@x"}}, true},
		// A project's material and a restricted section's document stay in
		// the graph, but their card is their readers' only.
		{"project", Document{Access: AccessProject, ProjectIDs: []string{"p"}}, false},
		{"section", Document{Section: "review"}, false},
		{"section over chiefs", Document{Section: "review", Access: AccessChiefs}, false},
	}
	for _, tt := range tests {
		if got := tt.d.CardOpen(); got != tt.want {
			t.Errorf("%s: Document.CardOpen = %v, want %v", tt.name, got, tt.want)
		}
		if got := MetaOf(tt.d).CardOpen(); got != tt.want {
			t.Errorf("%s: Meta.CardOpen = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestCardStripsContent(t *testing.T) {
	d := Document{
		ID: "DC1", Title: "Інструкції менеджера", Summary: "secret summary", Kind: KindDocument, Status: StatusImported,
		Source:   &Source{URL: "https://notion.so/x-abc", Provider: ProviderNotion, NormKey: "notion:abc", FetchedAt: time.Now()},
		Sections: []Section{{Type: SecP, Text: "login: x / password: y"}},
		History:  []History{{Action: "created"}},
		Access:   AccessPeople, Readers: []string{"a@x"},
		Graph: &GraphCard{DocType: "instr"}, OwnerUnitID: "MKT", CreatedBy: "author@x",
	}
	c := d.Card()
	if !c.ContentRestricted {
		t.Error("a card is marked contentRestricted")
	}
	if c.Summary != "" || c.Sections != nil || c.History != nil || c.Readers != nil {
		t.Errorf("card kept content: %+v", c)
	}
	if c.Source == nil || c.Source.URL != "" || c.Source.NormKey != "notion:abc" || c.Source.Provider != ProviderNotion {
		t.Errorf("card source = %+v, want the key without the link", c.Source)
	}
	if c.Title != d.Title || c.Graph == nil || c.Access != AccessPeople || c.OwnerUnitID != "MKT" {
		t.Errorf("card lost its card fields: %+v", c)
	}
	if d.Sections == nil || d.Source.URL == "" {
		t.Error("Card must not touch the document it was taken from")
	}
	m := MetaOf(d).Card()
	if m.Summary != "" || m.Readers != nil || m.Source.URL != "" || !m.ContentRestricted {
		t.Errorf("meta card kept content: %+v", m)
	}
}

// The portal's list carries the cards open to all besides what the caller
// reads; for an admin nothing changes.
func TestListFilterCards(t *testing.T) {
	f := ListFilter{Email: "a@x", Cards: true}
	q := f.query()
	or, _ := q["$or"].(bson.A)
	if len(or) != 2 {
		t.Fatalf("$or = %v, want the reach and the open cards", or)
	}
	if got := or[1]; !equalBSON(got, cardOpen) {
		t.Errorf("second arm = %v, want cardOpen", got)
	}
	f = ListFilter{All: true, Cards: true}
	if or, _ := f.query()["$or"].(bson.A); len(or) != 1 {
		t.Errorf("admin $or = %v, want the reach alone", or)
	}
}

func equalBSON(a, b any) bool {
	x, err1 := bson.Marshal(bson.M{"v": a})
	y, err2 := bson.Marshal(bson.M{"v": b})
	return err1 == nil && err2 == nil && string(x) == string(y)
}

func TestReadVia(t *testing.T) {
	ctx := context.Background()
	if got := readVia(ctx); got != ViaWeb {
		t.Errorf("unmarked = %q, want web", got)
	}
	guide := WithReadVia(ctx, ViaGuide)
	if got := readVia(DefaultReadVia(guide, ViaMCP)); got != ViaGuide {
		t.Errorf("a guide read stays the guide's, got %q", got)
	}
	if got := readVia(DefaultReadVia(ctx, ViaMCP)); got != ViaMCP {
		t.Errorf("default = %q, want mcp", got)
	}
}
