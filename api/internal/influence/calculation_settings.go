package influence

import (
	"encoding/json"
	"math"
	"slices"
)

// money propagates a missing rate through sums and reports it as JSON null.
type money float64

func (m money) MarshalJSON() ([]byte, error) {
	if math.IsNaN(float64(m)) {
		return []byte("null"), nil
	}
	return json.Marshal(float64(m))
}

func (s RulesSettings) amount(value float64, currency string) float64 {
	v := ConvertCurrency(&value, currency, s.Base, s)
	if v == nil {
		return math.NaN()
	}
	return *v
}

func (s RulesSettings) snapshotDays() []int {
	days := append(slices.Clone(s.SnapDays), s.EvalDays)
	slices.Sort(days)
	return slices.Compact(days)
}

// adsInBase returns calculation-only copies. The stored fee, settlement and parcel
// are in hryvnias. A quoted price retains the currency of the agreement.
func (s RulesSettings) adsInBase(raw []Ad) []Ad {
	out := slices.Clone(raw)
	for i := range out {
		a := &out[i]
		cur := a.Currency
		if cur == "" {
			cur = "UAH"
		}
		if a.Price != 0 && (cur != "UAH" || a.Fee == 0) {
			a.Fee = s.amount(a.Price, cur)
		} else {
			a.Fee = s.amount(a.Fee, "UAH")
		}
		a.GoodsCost = s.amount(a.GoodsCost, "UAH")
		a.BoxCost = s.amount(a.BoxCost, "UAH")
		a.DeliveryCost = s.amount(a.DeliveryCost, "UAH")
		if a.BarterValue != 0 {
			a.BarterValue = s.amount(a.BarterValue, cur)
		}
		a.PromoProfit = s.amount(a.PromoProfit, "UAH")
		if a.Payment != nil {
			p := *a.Payment
			p.PaidUAH = s.amount(p.PaidUAH, "UAH")
			a.Payment = &p
		}
		if a.Fact.Views == 0 {
			for _, snap := range a.Snaps {
				if snap.Day == s.EvalDays && snap.HasViews {
					a.Fact.Views = snap.Views
					if !a.Fact.Measured() {
						a.Fact.Likes, a.Fact.Comments, a.Fact.Reactions = snap.Likes, snap.Comments, snap.Reactions
					}
					break
				}
			}
		}
	}
	return out
}

func (s RulesSettings) planInBase(p Plan) Plan {
	rows := make(map[string]PlanRow, len(p.Rows))
	for c, r := range p.Rows {
		if r.Budget != 0 {
			r.Budget = s.amount(r.Budget, p.Currency)
		}
		if r.CPV != 0 {
			r.CPV = s.amount(r.CPV, p.Currency)
		}
		if r.SBudget != 0 {
			r.SBudget = s.amount(r.SBudget, p.Currency)
		}
		if r.FBudget != 0 {
			r.FBudget = s.amount(r.FBudget, p.Currency)
		}
		rows[c] = r
	}
	p.Currency, p.Rows = s.Base, rows
	return p
}
