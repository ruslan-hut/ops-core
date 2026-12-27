package influence

import (
	"slices"
	"testing"
	"time"
)

func TestShipPeriodMonths(t *testing.T) {
	cases := []struct {
		in   string
		want []string
		ok   bool
	}{
		{"2026-Q1", []string{"2026-01", "2026-02", "2026-03"}, true},
		{"2026-Q4", []string{"2026-10", "2026-11", "2026-12"}, true},
		{"2026-11", []string{"2026-11"}, true},
		{"2026", nil, true},
		{"2026-Q5", nil, false},
		{"2026-q1", nil, false},
		{"", nil, false},
	}
	for _, c := range cases {
		got, ok := ShipPeriodMonths(c.in)
		if ok != c.ok {
			t.Errorf("%q: ok %v, want %v", c.in, ok, c.ok)
			continue
		}
		if c.in == "2026" {
			if len(got) != 12 {
				t.Errorf("year: %d months", len(got))
			}
			continue
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.in, got, c.want)
		}
	}
}

func TestShipments(t *testing.T) {
	d := func(s string) *time.Time { v, _ := time.Parse("2006-01-02", s); return &v }
	bloggers := map[string]Blogger{
		"BL1": {ID: "BL1", Handle: "ania", Name: "Аня"},
		"BL2": {ID: "BL2", Handle: "kasia"},
	}
	reqs := map[string]Request{
		"INF-1": {ID: "INF-1", Warehouse: "Київ", Items: []RequestItem{{ProductRef: "p1"}, {ProductRef: "p2"}, {ProductRef: "p1"}},
			Doc: &ShipmentDoc{TTN: "2040"}},
	}
	products := map[string]Product{"p1": {Ref: "p1", Name: "Гель"}, "p2": {Ref: "p2", Name: "Пилка"}}

	t.Run("a blogger's ads of a month are one shipment", func(t *testing.T) {
		ads := []Ad{
			{ID: "AD2", BloggerID: "BL1", Month: "2026-11", Country: "PL", Stage: StagePublished, PlannedDate: d("2026-11-20"),
				Fee: 1000, ShipmentID: "INF-1", GoodsCost: 600, BoxCost: 40, DeliveryCost: 200, BlockSize: 2},
			{ID: "AD1", BloggerID: "BL1", Month: "2026-11", Country: "PL", Stage: StageShipped, PlannedDate: d("2026-11-05"), Deal: "barter",
				BarterValue: 300, ShipmentID: "INF-1", GoodsCost: 600, BoxCost: 40, DeliveryCost: 200, BlockSize: 2},
			{ID: "AD3", BloggerID: "BL1", Month: "2026-11", Country: "PL", Stage: StageCanceled, Fee: 9999},
		}
		rows, tot := Shipments(ads, reqs, products, bloggers)
		if len(rows) != 1 {
			t.Fatalf("rows: %d", len(rows))
		}
		r := rows[0]
		if r.Lead != "AD1" || r.Ads != 2 || r.Deal != "barter" || r.Stage != StagePublished || r.Name != "Аня" {
			t.Errorf("row: %+v", r)
		}
		if !r.Date.Equal(*d("2026-11-05")) {
			t.Errorf("date: %v", r.Date)
		}
		if r.AdCost != 1300 || r.Goods != 640 || r.Delivery != 200 || r.Total != 2140 {
			t.Errorf("money: ad %v goods %v deliv %v total %v", r.AdCost, r.Goods, r.Delivery, r.Total)
		}
		if !slices.Equal(r.Materials, []string{"Гель", "Пилка"}) || r.Warehouse != "Київ" || !slices.Equal(r.TTNs, []string{"2040"}) {
			t.Errorf("parcel: %v %q %v", r.Materials, r.Warehouse, r.TTNs)
		}
		if tot.Count != 1 || tot.Total != 2140 {
			t.Errorf("total: %+v", tot)
		}
	})

	t.Run("a quarter is the sum of its months", func(t *testing.T) {
		ads := []Ad{
			{ID: "a", BloggerID: "BL1", Month: "2026-10", Country: "PL", Fee: 100},
			{ID: "b", BloggerID: "BL1", Month: "2026-11", Country: "PL", Fee: 200},
			{ID: "c", BloggerID: "BL2", Month: "2026-11", Country: "CZ", Fee: 50, DeliveryCost: 25},
			{ID: "e", BloggerID: "BL2", Month: "2026-12", Country: "CZ", Fee: 10},
		}
		rows, tot := Shipments(ads, nil, nil, bloggers)
		var sum ShipTotals
		for _, m := range []string{"2026-10", "2026-11", "2026-12"} {
			var month []Ad
			for _, a := range ads {
				if a.Month == m {
					month = append(month, a)
				}
			}
			_, mt := Shipments(month, nil, nil, bloggers)
			sum.Count += mt.Count
			sum.Total += mt.Total
			sum.AdCost += mt.AdCost
			sum.Delivery += mt.Delivery
		}
		if tot != sum {
			t.Errorf("quarter %+v, months %+v", tot, sum)
		}
		got := make([]string, len(rows))
		for i, r := range rows {
			got[i] = r.Month + " " + r.Country
		}
		want := []string{"2026-12 CZ", "2026-11 CZ", "2026-11 PL", "2026-10 PL"}
		if !slices.Equal(got, want) {
			t.Errorf("order %v, want %v", got, want)
		}
	})

	t.Run("paid sum replaces the fee", func(t *testing.T) {
		ads := []Ad{{ID: "a", BloggerID: "BL1", Month: "2026-11", Fee: 1000, Payment: &AdPayment{Paid: true, PaidUAH: 1200}}}
		rows, _ := Shipments(ads, nil, nil, bloggers)
		if rows[0].AdCost != 1200 {
			t.Errorf("ad cost %v", rows[0].AdCost)
		}
	})
}
