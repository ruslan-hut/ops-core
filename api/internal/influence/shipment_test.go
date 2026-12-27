package influence

import "testing"

// The write-off cost splits into the goods and the decorative box by the
// box line the request itself marked: the ad's cost is built from the two
// (Z9), and the transport box never reaches us at all.
func TestGoodsAndBox(t *testing.T) {
	doc := &ShipmentDoc{
		Lines: []ShipmentLine{
			{ProductRef: "P1", Qty: 3, Cost: 412.50},
			{ProductRef: "P2", Qty: 1, Cost: 100},
			{ProductRef: "BOX", Qty: 1, Cost: 38},
		},
		CostTotal: 550.50,
	}
	goods, box := doc.GoodsAndBox(map[string]bool{"BOX": true})

	if !near(goods, 512.50) || !near(box, 38) {
		t.Fatalf("goods = %v, box = %v", goods, box)
	}
}

// When the lines and the total disagree the total wins — it is what the
// accountants booked — and the difference lands on the goods, because a box
// is one known line.
func TestGoodsAndBoxTrustsTheTotal(t *testing.T) {
	doc := &ShipmentDoc{
		Lines:     []ShipmentLine{{ProductRef: "P1", Cost: 400}, {ProductRef: "BOX", Cost: 38}},
		CostTotal: 500,
	}
	goods, box := doc.GoodsAndBox(map[string]bool{"BOX": true})

	if !near(box, 38) || !near(goods, 462) {
		t.Fatalf("goods = %v, box = %v; the total should win", goods, box)
	}
}

func TestGoodsAndBoxWithoutABox(t *testing.T) {
	doc := &ShipmentDoc{Lines: []ShipmentLine{{ProductRef: "P1", Cost: 100}}, CostTotal: 100}

	goods, box := doc.GoodsAndBox(nil)
	if !near(goods, 100) || box != 0 {
		t.Fatalf("goods = %v, box = %v", goods, box)
	}
	if goods, box := (*ShipmentDoc)(nil).GoodsAndBox(nil); goods != 0 || box != 0 {
		t.Error("no document, no cost")
	}
}
