// Package influence is the Marketing section: the blogger work the company
// runs — products and stock pushed in from 1C today, bloggers, ads and
// shipments as the module grows.
//
// 1C owns the data and starts every exchange; OpsCore only stores what
// arrived and answers the module's reads. Writes accept whatever 1C sends,
// as everywhere in the 1C contour: a stock row may land before its product,
// and that surfaces in the ingest health report rather than as a rejection.
//
// Who may open the section is decided by package sections (key
// sections.Influence), not here.
package influence

import (
	"strings"
	"time"
)

// Lifecycle codes (СтатусЖЦ) exactly as 1C exposes them. This is not the
// card's Статус («Основний асортимент»), which is a different axis.
const (
	StatusNew        = "new"
	StatusActive     = "active"
	StatusPhasingOut = "phasing_out"
	StatusExcluded   = "excluded"
)

// Markets a product may be sent to. 1C sends UA / EU / OTHER today; OTHER is
// being split into GB and the rest, so an unknown code is kept as it came
// rather than dropped — a market we don't know yet must not silently become
// "no market at all".
const (
	MarketUA = "UA"
	MarketEU = "EU"
	MarketGB = "GB"
)

// EU certification states.
const (
	CertCertified   = "certified"
	CertInProcess   = "in_process"
	CertNotRequired = "not_required"
)

// Product is a Catalog.Товары row in the shape the module needs.
type Product struct {
	Ref       string `bson:"_id"                  json:"ref"`
	Code      string `bson:"code,omitempty"       json:"code,omitempty"`
	Article   string `bson:"article,omitempty"    json:"article,omitempty"`
	Name      string `bson:"name"                 json:"name"`
	ParentRef string `bson:"parent_ref,omitempty" json:"parentRef,omitempty"`
	Group     string `bson:"group,omitempty"      json:"group,omitempty"`

	Status string `bson:"status" json:"status"`
	// StatusAt is a pointer so a card with no ДатаСтатусаЖЦ answers without
	// the field, rather than with 1C's null date.
	StatusAt *time.Time `bson:"status_at,omitempty" json:"statusAt,omitempty"`

	Markets []string `bson:"markets,omitempty" json:"markets,omitempty"`
	EUCert  string   `bson:"eu_cert,omitempty" json:"euCert,omitempty"`
	// NoForeignShipping is the card's ДоставкаЗаГраницуЗапрещена: a warning
	// for any blogger outside UA, never a block (Z5a).
	//
	// Deprecated: legacy. Where a product may go is decided by Markets, and
	// this flag says the same thing less precisely. It is still ingested and
	// still raises RuleNoForeign, but it is shown nowhere, and the field is
	// expected to be dropped once the market lists are trusted on their own.
	NoForeignShipping bool `bson:"no_foreign_shipping,omitempty" json:"noForeignShipping,omitempty"`

	// Marketing is УровеньГотовности in Marketing / Tester / Tip: the cost of
	// such an item is known when it is picked. A regular product may go to a
	// blogger too — its cost arrives with the posted shipment document.
	Marketing bool `bson:"marketing,omitempty" json:"marketing"`
	// Cost is the purchase price in UAH, stored only for a marketing item
	// (decision Р2: the cost of the regular range is not kept per product).
	Cost float64 `bson:"cost,omitempty" json:"cost,omitempty"`
	// HasSample is the product team's «є зразок» flag; it comes from their
	// sheet, not from 1C, so a push never clears it.
	HasSample bool `bson:"has_sample,omitempty" json:"hasSample,omitempty"`

	Retired   bool      `bson:"retired,omitempty" json:"retired,omitempty"`
	ChangedAt time.Time `bson:"changed_at"        json:"changedAt"`
	SyncedAt  time.Time `bson:"synced_at"         json:"syncedAt"`
}

// Stock is free and minimum stock of one product on one warehouse.
type Stock struct {
	ID           string `bson:"_id"                 json:"-"`
	ProductRef   string `bson:"product_ref"         json:"productRef"`
	WarehouseRef string `bson:"warehouse_ref"       json:"warehouseRef"`
	Warehouse    string `bson:"warehouse,omitempty" json:"warehouse,omitempty"`
	// Free is on hand minus reserves (СвободныйОстаток).
	Free float64 `bson:"free" json:"free"`
	// ThreeWeeks is the product's minimum stock on that warehouse, computed
	// by 1C (ЗапасТриНедели). Stock below it warns when shipping from there.
	ThreeWeeks   float64   `bson:"three_weeks"  json:"threeWeeks"`
	CalculatedAt time.Time `bson:"calculated_at" json:"calculatedAt"`
	SyncedAt     time.Time `bson:"synced_at"     json:"syncedAt"`
}

// Low reports whether free stock is under the three-week minimum.
func (s Stock) Low() bool { return s.Free < s.ThreeWeeks }

// StockID is the identity of a stock row: one per product and warehouse.
func StockID(productRef, warehouseRef string) string {
	return productRef + "|" + warehouseRef
}

// KnownStatus reports whether s is a lifecycle code OpsCore understands.
func KnownStatus(s string) bool {
	switch s {
	case StatusNew, StatusActive, StatusPhasingOut, StatusExcluded:
		return true
	}
	return false
}

// KnownCert reports whether s is a certification state OpsCore understands.
func KnownCert(s string) bool {
	switch s {
	case CertCertified, CertInProcess, CertNotRequired:
		return true
	}
	return false
}

// NormMarkets upper-cases and de-duplicates market codes, keeping their
// order and dropping blanks. Codes we don't know yet are kept as they came.
func NormMarkets(in []string) []string {
	out := make([]string, 0, len(in))
	for _, m := range in {
		m = strings.ToUpper(strings.TrimSpace(m))
		if m == "" {
			continue
		}
		dup := false
		for _, have := range out {
			if have == m {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, m)
		}
	}
	return out
}
