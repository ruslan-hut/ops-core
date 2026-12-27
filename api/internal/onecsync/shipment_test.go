package onecsync

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/influence"
)

func goodDocRow() wireShipmentDoc {
	return wireShipmentDoc{
		DocumentKey: " doc-1 ", RequestID: "INF-000123", Number: "РН-001234",
		Date: "2026-11-20T10:20:00", StatusKey: "st-1", Status: "Собрано (готовий)",
		Stage: "picked", Posted: true,
		Lines: []wireShipmentLine{
			{Table: "Товары", ProductID: "P1", Qty: json.Number("3"), Cost: json.Number("412.50")},
			{Table: "Материалы", ProductID: "BOX", Qty: json.Number("1"), Cost: json.Number("38")},
		},
		CostTotal: json.Number("450.50"), ChangedAt: "2026-11-20T14:02:11",
	}
}

func TestToDoc(t *testing.T) {
	now := time.Now().UTC()

	doc, err := goodDocRow().toDoc(now)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Key != "doc-1" || doc.Number != "РН-001234" || !doc.Posted || doc.Stage != "picked" {
		t.Errorf("got %+v", doc)
	}
	if len(doc.Lines) != 2 || doc.Lines[1].Table != "Материалы" || doc.Lines[1].Cost != 38 {
		t.Errorf("lines = %+v", doc.Lines)
	}
	if doc.CostTotal != 450.50 || doc.CostNote != "" {
		t.Errorf("total = %v, note = %q", doc.CostTotal, doc.CostNote)
	}

	required := []struct {
		field string
		clear func(*wireShipmentDoc)
	}{
		{"Документ_Key", func(w *wireShipmentDoc) { w.DocumentKey = "" }},
		{"Статус", func(w *wireShipmentDoc) { w.Status, w.StatusKey = "", "" }},
		{"ДатаИзменения", func(w *wireShipmentDoc) { w.ChangedAt = "" }},
		{"Товар_Key", func(w *wireShipmentDoc) { w.Lines[0].ProductID = "" }},
	}
	for _, tc := range required {
		t.Run("requires "+tc.field, func(t *testing.T) {
			row := goodDocRow()
			tc.clear(&row)
			if _, err := row.toDoc(now); err == nil {
				t.Fatalf("missing %s accepted", tc.field)
			}
		})
	}
}

// The document's own total is what the accountants booked, so it is kept —
// and the disagreement is recorded rather than quietly absorbed.
func TestToDocRecordsACostMismatch(t *testing.T) {
	row := goodDocRow()
	row.CostTotal = json.Number("500")

	doc, err := row.toDoc(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if doc.CostTotal != 500 {
		t.Errorf("total = %v, the document's own number should win", doc.CostTotal)
	}
	if doc.CostNote == "" {
		t.Error("a disagreement between the lines and the total should be recorded")
	}
}

// An unposted document has no final cost yet; a total of zero falls back to
// the lines so the screen has something to show.
func TestToDocFallsBackToTheLines(t *testing.T) {
	row := goodDocRow()
	row.CostTotal = ""

	doc, err := row.toDoc(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !near(doc.CostTotal, 450.50) {
		t.Errorf("total = %v, want the lines' sum", doc.CostTotal)
	}
}

func near(a, b float64) bool { return a-b < 0.0001 && b-a < 0.0001 }

// A line 1C added in its own document arrives with it: the document's lines
// replace the request's (C11).
func TestToDocCarriesEditedLines(t *testing.T) {
	row := goodDocRow()
	row.Lines = append(row.Lines, wireShipmentLine{
		Table: "Товары", ProductID: "P9", Name: "Додано на складі",
		Qty: json.Number("2"), Cost: json.Number("100"),
	})

	doc, err := row.toDoc(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Lines) != 3 || doc.Lines[2].Name != "Додано на складі" {
		t.Fatalf("lines = %+v", doc.Lines)
	}
}

var _ = influence.ShipmentDoc{}
