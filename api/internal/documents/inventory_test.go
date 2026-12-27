package documents

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

func TestBuildInventory(t *testing.T) {
	rows := []responsibility.Row{
		{
			ID: "RR1", Task: "Приймання товару", ProcessName: "Склад",
			Regulations: []string{"[Регламент](https://www.notion.so/x/Р-8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c)"},
		},
		{
			ID: "RR2", Task: "Видача товару", ProcessName: "Склад",
			// Same Notion page, different spelling — must group.
			Regulations:  []string{"https://www.notion.so/8a3f0b2c-1d2e-4f5a-8b3c-9d0e1f2a3b4c"},
			FlowchartURL: "https://miro.com/app/board/uXjV1=/",
		},
		{
			ID: "RR3", Task: "Інвентаризація", ProcessName: "Склад",
			Tools: []string{"1С", "[Табель](https://docs.google.com/spreadsheets/d/1Sheet/edit)"},
		},
	}
	docs := []Meta{
		{
			ID: "DC1", Title: "Регламент складу", Status: StatusImported,
			Source: &Source{
				NormKey:   "notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c",
				FetchedAt: time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC),
			},
		},
		{ID: "DC2", Title: "Unrelated", Status: StatusManual, Source: &Source{NormKey: "other:https://nowhere"}},
	}

	inv := BuildInventory(rows, docs, nil)
	if len(inv) != 3 {
		t.Fatalf("expected 3 unique links, got %d: %+v", len(inv), inv)
	}

	// Most-referenced first: the Notion page with 2 refs.
	first := inv[0]
	if first.NormKey != "notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c" || len(first.Refs) != 2 {
		t.Fatalf("expected notion link with 2 refs first, got %+v", first)
	}
	if first.Title != "Регламент" {
		t.Errorf("expected first-seen label as title, got %q", first.Title)
	}
	if !first.Fetchable {
		t.Error("notion link must be fetchable")
	}
	if first.Document == nil || first.Document.ID != "DC1" || first.Document.FetchedAt == "" {
		t.Errorf("expected joined document DC1 with fetchedAt, got %+v", first.Document)
	}
	if first.Refs[0].Field != "regulations" || first.Refs[0].RowID != "RR1" {
		t.Errorf("unexpected first ref: %+v", first.Refs[0])
	}

	// The other two: miro flowchart + gsheet tool, one ref each.
	seen := map[string]InventoryLink{}
	for _, l := range inv[1:] {
		seen[l.Provider] = l
	}
	miro := seen[ProviderMiro]
	if miro.NormKey != "miro:uXjV1=" || miro.Refs[0].Field != "flowchart" || miro.Document != nil {
		t.Errorf("unexpected miro entry: %+v", miro)
	}
	if miro.Title != "" {
		t.Errorf("bare-URL link should have empty title, got %q", miro.Title)
	}
	sheet := seen[ProviderGSheet]
	if sheet.Fetchable {
		t.Error("gsheet must not be fetchable")
	}
	if sheet.Title != "Табель" {
		t.Errorf("expected sheet title from label, got %q", sheet.Title)
	}
}

func TestBuildInventoryEmpty(t *testing.T) {
	if got := BuildInventory(nil, nil, nil); len(got) != 0 {
		t.Errorf("expected empty inventory, got %+v", got)
	}
}

// Link sections inside stored documents ("related pages" lists) must feed
// the inventory too: unregistered targets appear as importable rows, refs
// merge with matrix refs on the same key, a document's link back to its
// own source is skipped, and duplicate links within one document count
// once.
func TestBuildInventoryDocLinks(t *testing.T) {
	rows := []responsibility.Row{{
		ID: "RR1", Task: "Организація івенту",
		Regulations: []string{"[Регламент](https://www.notion.so/x/Р-8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c)"},
	}}
	docs := []Meta{{
		ID: "DC1", Title: "Регламент складу", Status: StatusImported,
		Source: &Source{URL: "https://www.notion.so/8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c", NormKey: "notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c"},
	}}
	docLinks := []DocLinks{{
		ID: "DC1", Title: "Регламент складу",
		SourceURL: "https://www.notion.so/8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c",
		Links: []Section{
			// Self-link — must be skipped.
			{Type: SecLink, URL: "https://www.notion.so/x/Р-8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c", Label: "self"},
			// The matrix page again via a doc? No — a new page, twice.
			{Type: SecLink, URL: "https://app.notion.com/p/44b00000a0cc80cc91aec83b6a3c1f8b", Label: "Маркетинговий Артикул"},
			{Type: SecLink, URL: "https://www.notion.so/44b00000a0cc80cc91aec83b6a3c1f8b", Label: "Маркетинговий Артикул (dup)"},
		},
	}, {
		ID: "DC2", Title: "Інший документ", SourceURL: "",
		Links: []Section{
			// Same new page from a second document + a matrix-known page.
			{Type: SecLink, URL: "https://www.notion.so/44b00000a0cc80cc91aec83b6a3c1f8b", Label: "Артикул"},
			{Type: SecLink, URL: "https://www.notion.so/8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c", Label: "Регламент складу"},
		},
	}}

	inv := BuildInventory(rows, docs, docLinks)
	if len(inv) != 2 {
		t.Fatalf("expected 2 unique links, got %d: %+v", len(inv), inv)
	}

	byKey := map[string]InventoryLink{}
	for _, l := range inv {
		byKey[l.NormKey] = l
	}

	known := byKey["notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c"]
	if len(known.Refs) != 2 {
		t.Fatalf("expected matrix ref + DC2 doc ref (DC1 self-link skipped), got %+v", known.Refs)
	}
	if known.Refs[0].Field != "regulations" || known.Refs[1].Field != FieldDocument ||
		known.Refs[1].DocID != "DC2" || known.Refs[1].DocTitle != "Інший документ" {
		t.Errorf("unexpected refs on known page: %+v", known.Refs)
	}
	if known.Document == nil || known.Document.ID != "DC1" {
		t.Errorf("registered document did not join: %+v", known.Document)
	}

	fresh := byKey["notion:44b00000a0cc80cc91aec83b6a3c1f8b"]
	if len(fresh.Refs) != 2 {
		t.Fatalf("expected one ref per referencing doc (dup collapsed), got %+v", fresh.Refs)
	}
	if fresh.Title != "Маркетинговий Артикул" {
		t.Errorf("expected first-seen label as title, got %q", fresh.Title)
	}
	if fresh.Document != nil {
		t.Errorf("unregistered page must have no document, got %+v", fresh.Document)
	}
	if !fresh.Fetchable || fresh.Provider != ProviderNotion {
		t.Errorf("notion target must be fetchable: %+v", fresh)
	}
}

// A document registered before a normalizer upgrade carries a stale stored
// norm key ("other:…"); the join must recompute from the URL and still
// attach it to its inventory row.
func TestBuildInventoryStaleNormKey(t *testing.T) {
	url := "https://app.notion.com/p/workspace/Sample-Event-34f00000a0cc80e5bbcbd1f8d00d431c"
	rows := []responsibility.Row{{
		ID: "RR1", Task: "Организація івенту",
		Regulations: []string{"[Dark Event - Регламент](" + url + ")"},
	}}
	docs := []Meta{{
		ID: "DC1", Title: "Dark Event - Регламент", Status: StatusLinkOnly,
		Source: &Source{URL: url, NormKey: "other:https://app.notion.com/p/workspace/sample-event-stale"},
	}}
	inv := BuildInventory(rows, docs, nil)
	if len(inv) != 1 {
		t.Fatalf("expected 1 link, got %d", len(inv))
	}
	if inv[0].Document == nil || inv[0].Document.ID != "DC1" {
		t.Errorf("stale-key document did not join: %+v", inv[0].Document)
	}
	if inv[0].NormKey != "notion:34f00000a0cc80e5bbcbd1f8d00d431c" || !inv[0].Fetchable {
		t.Errorf("row not recognised as fetchable notion: %+v", inv[0])
	}
}
