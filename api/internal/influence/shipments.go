package influence

import (
	"slices"
	"strings"
	"time"
)

// ShipPeriodMonths is the months a period on «Відправки» covers: a month,
// a quarter or a year; false for anything else.
func ShipPeriodMonths(period string) ([]string, bool) { return PeriodMonths(period) }

// ShipRow is one line of «Відправки»: a blogger's live ads of one month, the
// pult's shipment — one blogger with several ads in a month is one parcel.
type ShipRow struct {
	Month     string     `json:"month"`
	BloggerID string     `json:"bloggerId"`
	Handle    string     `json:"handle,omitempty"`
	Name      string     `json:"name,omitempty"`
	Country   string     `json:"country,omitempty"`
	Date      *time.Time `json:"date,omitempty"`
	// Ads counts the adverts of the group; Lead is the ad the row opens.
	Ads       int      `json:"ads"`
	Lead      string   `json:"lead"`
	Deal      string   `json:"deal,omitempty"`
	Stage     string   `json:"stage,omitempty"`
	Requests  []string `json:"requests,omitempty"`
	Warehouse string   `json:"warehouse,omitempty"`
	Materials []string `json:"materials,omitempty"`
	TTNs      []string `json:"ttns,omitempty"`
	AdCost    money    `json:"adCost"`
	Goods     float64  `json:"goods"`
	Delivery  float64  `json:"delivery"`
	Total     money    `json:"total"`
}

// ShipTotals is the table's «Разом».
type ShipTotals struct {
	Count    int     `json:"count"`
	AdCost   money   `json:"adCost"`
	Goods    float64 `json:"goods"`
	Delivery float64 `json:"delivery"`
	Total    money   `json:"total"`
}

var stageOrder = map[string]int{
	StagePlanned: 0, StageAgreed: 1, StageBrief: 2, StageShipped: 3, StagePublished: 4, StageEvaluated: 5,
}

// Shipments is the pult's renderMaterials over the ads given: the live ones
// grouped by month and blogger. An ad's parcel share is its goods and box
// («Товар і пакування») and its delivery; the ad's own price is what is left
// of its cost. What the parcel holds, its warehouse and TTN come from the
// parcels the ads name. Rows come newest month first, then by country,
// date and handle.
func Shipments(ads []Ad, reqs map[string]Request, products map[string]Product, bloggers map[string]Blogger) ([]ShipRow, ShipTotals) {
	groups := map[string][]Ad{}
	var keys []string
	for _, a := range ads {
		if !a.Live() {
			continue
		}
		k := a.Month + "|" + a.BloggerID
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], a)
	}
	rows := make([]ShipRow, 0, len(keys))
	var tot ShipTotals
	for _, k := range keys {
		g := groups[k]
		slices.SortStableFunc(g, func(x, y Ad) int { return strings.Compare(planKey(x), planKey(y)) })
		r := ShipRow{Month: g[0].Month, BloggerID: g[0].BloggerID, Country: g[0].Country, Date: g[0].PlannedDate, Lead: g[0].ID}
		if b, ok := bloggers[r.BloggerID]; ok {
			r.Handle, r.Name = b.Handle, b.Name
		}
		best := -1
		for _, a := range g {
			if a.IsAd() {
				r.Ads++
			}
			if r.Deal == "" {
				r.Deal = a.Deal
			}
			if o, ok := stageOrder[a.Stage]; ok && o > best {
				best, r.Stage = o, a.Stage
			}
			n := float64(max(a.BlockSize, 1))
			r.AdCost += money(a.adCost())
			r.Goods += (a.GoodsCost + a.BoxCost) / n
			r.Delivery += a.DeliveryCost / n
			if a.ShipmentID != "" && !slices.Contains(r.Requests, a.ShipmentID) {
				r.Requests = append(r.Requests, a.ShipmentID)
			}
		}
		for _, id := range r.Requests {
			q, ok := reqs[id]
			if !ok {
				continue
			}
			if r.Warehouse == "" {
				r.Warehouse = q.Warehouse
			}
			for _, it := range q.Items {
				name := it.ProductRef
				if p, ok := products[it.ProductRef]; ok && p.Name != "" {
					name = p.Name
				}
				if name = strings.TrimSpace(name); name != "" && !slices.Contains(r.Materials, name) {
					r.Materials = append(r.Materials, name)
				}
			}
			if q.Doc != nil && strings.TrimSpace(q.Doc.TTN) != "" && !slices.Contains(r.TTNs, q.Doc.TTN) {
				r.TTNs = append(r.TTNs, strings.TrimSpace(q.Doc.TTN))
			}
		}
		r.AdCost, r.Goods, r.Delivery = money(round2(float64(r.AdCost))), round2(r.Goods), round2(r.Delivery)
		r.Total = money(round2(float64(r.AdCost) + r.Goods + r.Delivery))
		tot.Count++
		tot.AdCost += r.AdCost
		tot.Goods += r.Goods
		tot.Delivery += r.Delivery
		tot.Total += r.Total
		rows = append(rows, r)
	}
	tot.AdCost, tot.Goods, tot.Delivery, tot.Total = money(round2(float64(tot.AdCost))), round2(tot.Goods), round2(tot.Delivery), money(round2(float64(tot.Total)))
	slices.SortStableFunc(rows, func(x, y ShipRow) int {
		if c := strings.Compare(y.Month, x.Month); c != 0 {
			return c
		}
		if c := strings.Compare(x.Country, y.Country); c != 0 {
			return c
		}
		if c := strings.Compare(dateKey(x.Date), dateKey(y.Date)); c != 0 {
			return c
		}
		return strings.Compare(x.Handle, y.Handle)
	})
	return rows, tot
}

// planKey orders a blogger's ads in a month the way the pult does: by the
// planned date, an ad without one by its month.
func planKey(a Ad) string {
	if a.PlannedDate != nil {
		return a.PlannedDate.Format("2006-01-02")
	}
	return a.Month
}

func dateKey(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01-02")
}
