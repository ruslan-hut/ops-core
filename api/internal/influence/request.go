package influence

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Picking what goes to a blogger. The MVP did this in Excel and the rules
// lived in the manager's head; here the rules are the server's and every one
// of them is a **warning with a reason**, never a block (Z5a, confirmed
// 2026-11-13): the manager may send a product the rules dislike, as long as
// they say why. The reason and who gave it travel with the request to the
// warehouse and to 1C, which is what makes an override reviewable instead of
// invisible.

// Request statuses. Everything past `ready` is 1C's to tell us about; the
// states it reports land with the shipment-document flow.
const (
	RequestDraft    = "draft"
	RequestReady    = "ready"
	RequestTaken    = "taken"
	RequestCanceled = "canceled"
)

// RequestItem is one line of the picking list.
type RequestItem struct {
	ProductRef string  `bson:"product_ref"     json:"productRef"`
	Qty        float64 `bson:"qty"             json:"qty"`
	// Box marks the decorative box, itself an ordinary 1C product. One per
	// request; the transport box is the warehouse's business and is neither
	// picked here nor costed (Z8).
	Box bool `bson:"box,omitempty" json:"box,omitempty"`
}

// Override is a rule the manager decided to send against, with the reason.
type Override struct {
	ProductRef string    `bson:"product_ref" json:"productRef"`
	Rule       string    `bson:"rule"        json:"rule"`
	Reason     string    `bson:"reason"      json:"reason"`
	By         string    `bson:"by"          json:"by"`
	At         time.Time `bson:"at"          json:"at"`
}

// Request is one parcel being put together for a blogger.
type Request struct {
	// ID is the number the warehouse and 1C quote: INF-000123.
	ID        string `bson:"_id"        json:"id"`
	BloggerID string `bson:"blogger_id" json:"bloggerId"`
	// WarehouseRef is where it ships from; the stock warnings are checked
	// against this warehouse, not against the company's stock as a whole.
	WarehouseRef string `bson:"warehouse_ref,omitempty" json:"warehouseRef,omitempty"`
	Warehouse    string `bson:"warehouse,omitempty"     json:"warehouse,omitempty"`

	Items        []RequestItem `bson:"items"                   json:"items"`
	AssemblyNote string        `bson:"assembly_note,omitempty" json:"assemblyNote,omitempty"`
	Overrides    []Override    `bson:"overrides,omitempty"     json:"overrides,omitempty"`

	Status  string     `bson:"status"             json:"status"`
	ReadyAt *time.Time `bson:"ready_at,omitempty" json:"readyAt,omitempty"`

	// What 1C answered. From the moment it accepts, the request is
	// read-only here: 1C owns the document and its edits win (C11).
	TakenAt      *time.Time `bson:"taken_at,omitempty"      json:"takenAt,omitempty"`
	DocumentKey  string     `bson:"document_key,omitempty"  json:"documentKey,omitempty"`
	DocumentNo   string     `bson:"document_no,omitempty"   json:"documentNo,omitempty"`
	DocumentDate *time.Time `bson:"document_date,omitempty" json:"documentDate,omitempty"`
	// MIKey is the ЗаявкаНаПроведениеМИ 1C booked the shipment through; the
	// document hangs off it, and one request is one of each (P8).
	MIKey string `bson:"mi_key,omitempty" json:"miKey,omitempty"`
	// RejectReason is why 1C sent it back; the manager fixes it and marks it
	// ready again, and it reappears in the next poll.
	RejectReason string     `bson:"reject_reason,omitempty" json:"rejectReason,omitempty"`
	RejectedAt   *time.Time `bson:"rejected_at,omitempty"   json:"rejectedAt,omitempty"`

	// Doc is the РасходнаяНакладная as 1C last described it.
	Doc *ShipmentDoc `bson:"doc,omitempty" json:"doc,omitempty"`

	CreatedAt time.Time  `bson:"created_at"           json:"createdAt"`
	CreatedBy string     `bson:"created_by,omitempty" json:"createdBy,omitempty"`
	UpdatedAt *time.Time `bson:"updated_at,omitempty" json:"updatedAt,omitempty"`
	UpdatedBy string     `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

// BoxCount returns how many lines are marked as the decorative box.
func (r Request) BoxCount() int {
	n := 0
	for _, it := range r.Items {
		if it.Box {
			n++
		}
	}
	return n
}

// ShipmentLine is one line of the 1C document, after whatever was edited
// there — these replace the request's own lines on the screen (C11).
type ShipmentLine struct {
	// Table is which of the document's tables the line sits in: Товары or
	// Материалы. 1C decides; OpsCore only reports it.
	Table      string  `bson:"table,omitempty"  json:"table,omitempty"`
	ProductRef string  `bson:"product_ref"      json:"productRef"`
	Name       string  `bson:"name,omitempty"   json:"name,omitempty"`
	Qty        float64 `bson:"qty"              json:"qty"`
	// Cost is the line's write-off cost in UAH, quantity included; empty
	// until the document is posted.
	Cost float64 `bson:"cost,omitempty" json:"cost,omitempty"`
}

// ShipmentDoc is the РасходнаяНакладная «Маркетинг» as 1C last sent it.
type ShipmentDoc struct {
	Key       string     `bson:"key"                  json:"key"`
	Number    string     `bson:"number,omitempty"     json:"number,omitempty"`
	Date      *time.Time `bson:"date,omitempty"       json:"date,omitempty"`
	StatusKey string     `bson:"status_key,omitempty" json:"statusKey,omitempty"`
	Status    string     `bson:"status,omitempty"     json:"status,omitempty"`
	// Stage is the OpsCore stage 1C mapped the status onto (picking /
	// picked / cancelled). Empty when no row of its settings matches, and
	// then the status name is all there is to show (P6).
	Stage string `bson:"stage,omitempty" json:"stage,omitempty"`
	// Posted says the document is проведён: the write-off cost is final
	// only then, and before that the module shows it as preliminary.
	Posted  bool `bson:"posted,omitempty"  json:"posted,omitempty"`
	Deleted bool `bson:"deleted,omitempty" json:"deleted,omitempty"`
	// TTN is the document's own requisite; comex stays the source of
	// delivery status and its cost (I1, I2, C6).
	TTN       string         `bson:"ttn,omitempty"   json:"ttn,omitempty"`
	Lines     []ShipmentLine `bson:"lines,omitempty" json:"lines,omitempty"`
	CostTotal float64        `bson:"cost_total,omitempty" json:"costTotal,omitempty"`
	// CostNote records a disagreement between the lines and the total: the
	// total is kept, because that is what the accountants booked.
	CostNote  string    `bson:"cost_note,omitempty" json:"costNote,omitempty"`
	ChangedAt time.Time `bson:"changed_at"          json:"changedAt"`
	SyncedAt  time.Time `bson:"synced_at"           json:"syncedAt"`
}

// GoodsAndBox splits the document's write-off cost into the goods and the
// decorative box, by the box line the request itself marked. The ad's cost
// is built from these two (Z9); the transport box never arrives here.
func (d *ShipmentDoc) GoodsAndBox(boxRefs map[string]bool) (goods, box float64) {
	if d == nil {
		return 0, 0
	}
	for _, l := range d.Lines {
		if boxRefs[l.ProductRef] {
			box += l.Cost
			continue
		}
		goods += l.Cost
	}
	// When the lines and the total disagree the total wins, so the goods
	// carry the difference rather than the box: a box is one known line.
	if d.CostTotal > 0 && goods+box != d.CostTotal {
		goods = d.CostTotal - box
	}
	return goods, box
}

// Warning rules, as the API, the screen and 1C all spell them.
const (
	RulePhasingOut       = "phasing_out"
	RuleExcluded         = "excluded"
	RuleMarketNotCovered = "market_not_covered"
	RuleEUCert           = "eu_cert"
	RuleNoForeign        = "no_foreign_shipping"
	RuleLowStock         = "low_stock"
	RuleUnknownStock     = "unknown_stock"
	RuleNotEnough        = "not_enough"
	RuleRepeat           = "repeat"
)

// Warning is one rule that fired on one product.
type Warning struct {
	Rule string `json:"rule"`
	// Detail carries the numbers or dates behind the rule, so the screen can
	// say "12 free against 20 for three weeks" rather than "low stock".
	Detail string `json:"detail,omitempty"`
}

// Sent is one earlier parcel a product went in, for the repeat check.
type Sent struct {
	RequestID string    `json:"requestId"`
	At        time.Time `json:"at"`
	// Planned is true while the request has not been handed to 1C: the
	// product is spoken for but not gone (Z7).
	Planned bool `json:"planned"`
}

// CheckInput is everything one product's check needs. It is passed in rather
// than read inside, so the rules stay a pure function and the tests that
// matter run without a database.
type CheckInput struct {
	Product Product
	// Stock of that product, on every warehouse OpsCore knows.
	Stock []Stock
	// WarehouseRef is the one being shipped from.
	WarehouseRef string
	// BloggerCountry is where the parcel goes (ISO-2).
	BloggerCountry string
	Qty            float64
	// Recent are this blogger's earlier parcels holding this product, inside
	// the repeat window.
	Recent []Sent
}

// EU member states, for deciding which market a blogger sits in. Great
// Britain is deliberately not here: it needs its own certification (Z5b).
var euCountries = map[string]bool{
	"AT": true, "BE": true, "BG": true, "HR": true, "CY": true, "CZ": true,
	"DK": true, "EE": true, "FI": true, "FR": true, "DE": true, "GR": true,
	"HU": true, "IE": true, "IT": true, "LV": true, "LT": true, "LU": true,
	"MT": true, "NL": true, "PL": true, "PT": true, "RO": true, "SK": true,
	"SI": true, "ES": true, "SE": true,
}

// MarketOf maps a blogger's country onto the market a product is certified
// for. A country we have no market for answers with the country itself, so
// the check says "not covered" rather than silently passing.
func MarketOf(country string) string {
	c := NormCountry(country)
	switch {
	case c == "":
		return ""
	case c == "UA":
		return MarketUA
	case c == "GB" || c == "UK":
		return MarketGB
	case euCountries[c]:
		return MarketEU
	}
	return c
}

// RepeatWindow is how far back the repeat check looks (Z7).
const RepeatWindow = 6 * 30 * 24 * time.Hour

// Check runs every rule over one product and returns what fired, worst
// first. An empty result means nothing stands in the way.
func Check(in CheckInput) []Warning {
	var out []Warning

	switch in.Product.Status {
	case StatusExcluded:
		out = append(out, Warning{Rule: RuleExcluded})
	case StatusPhasingOut:
		out = append(out, Warning{Rule: RulePhasingOut})
	}

	market := MarketOf(in.BloggerCountry)
	if market != "" && len(in.Product.Markets) > 0 && !hasMarket(in.Product.Markets, market) {
		out = append(out, Warning{Rule: RuleMarketNotCovered, Detail: market})
	}
	if market == MarketEU && in.Product.EUCert != "" &&
		in.Product.EUCert != CertCertified && in.Product.EUCert != CertNotRequired {
		out = append(out, Warning{Rule: RuleEUCert, Detail: in.Product.EUCert})
	}
	if in.Product.NoForeignShipping && market != "" && market != MarketUA {
		out = append(out, Warning{Rule: RuleNoForeign})
	}

	// Stock is read on the warehouse this parcel ships from: the company may
	// hold plenty elsewhere and none where the picker is standing.
	if in.WarehouseRef != "" {
		stock, found := stockOn(in.Stock, in.WarehouseRef)
		switch {
		case !found:
			out = append(out, Warning{Rule: RuleUnknownStock})
		case in.Qty > 0 && stock.Free < in.Qty:
			out = append(out, Warning{Rule: RuleNotEnough,
				Detail: fmt.Sprintf("%s / %s", trimNum(stock.Free), trimNum(in.Qty))})
		case stock.Low():
			out = append(out, Warning{Rule: RuleLowStock,
				Detail: fmt.Sprintf("%s / %s", trimNum(stock.Free), trimNum(stock.ThreeWeeks))})
		}
	}

	if len(in.Recent) > 0 {
		out = append(out, Warning{Rule: RuleRepeat, Detail: repeatDetail(in.Recent)})
	}
	return out
}

func hasMarket(markets []string, market string) bool {
	for _, m := range markets {
		if m == market {
			return true
		}
	}
	return false
}

func stockOn(rows []Stock, warehouse string) (Stock, bool) {
	for _, s := range rows {
		if s.WarehouseRef == warehouse {
			return s, true
		}
	}
	return Stock{}, false
}

// repeatDetail lists when the product went out before, newest first — the
// manager decides on the dates, not on the word "repeat".
func repeatDetail(recent []Sent) string {
	sorted := append([]Sent(nil), recent...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].At.After(sorted[j].At) })
	parts := make([]string, 0, len(sorted))
	for _, s := range sorted {
		at := s.At.Format(time.DateOnly)
		if s.Planned {
			at += " (planned)"
		}
		parts = append(parts, at)
	}
	return strings.Join(parts, ", ")
}

// TrimNumber prints a quantity the way a person writes it: 12, not 12.000000.
func TrimNumber(v float64) string { return trimNum(v) }

// trimNum prints a quantity the way a person writes it: 12, not 12.000000.
func trimNum(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".")
}

// Unexplained returns the warnings of one product that no override covers.
// A request may carry any warning; what it may not do is carry one silently.
func Unexplained(productRef string, warnings []Warning, overrides []Override) []Warning {
	var out []Warning
	for _, w := range warnings {
		covered := false
		for _, o := range overrides {
			if o.ProductRef == productRef && o.Rule == w.Rule && strings.TrimSpace(o.Reason) != "" {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, w)
		}
	}
	return out
}
