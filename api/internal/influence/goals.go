package influence

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// goalRow is a country's line of the plan table: the plan as typed, in the
// plan's currency, «Наразі заплановано» as typed, and «Факт» — typed, or
// what the published ads add up to — with how much of the plan it meets.
type goalRow struct {
	adSummary
	// Bloggers is how many bloggers the period's ads are with — the hint of
	// «Наразі: блогерів»; OutBloggers how many of them have one out.
	Bloggers    int `json:"bloggers"`
	OutBloggers int `json:"outBloggers"`
	// PlanBudget and PlanCPV are in the plan's currency; a price of the
	// country's own, or the default one, stands in when the plan gives none.
	PlanBudget float64 `json:"planBudget,omitempty"`
	PlanCPV    money   `json:"planCpv,omitempty"`
	Count      float64 `json:"count,omitempty"`

	// «Наразі заплановано», in the plan's currency; SCPV = SBudget ÷ SReach.
	SCount  float64 `json:"sCount,omitempty"`
	SReach  float64 `json:"sReach,omitempty"`
	SFmt    string  `json:"sFmt,omitempty"`
	SBudget float64 `json:"sBudget,omitempty"`
	SCPV    float64 `json:"sCpv,omitempty"`

	// «Факт» as typed; FBudget in the plan's currency. Empty cells show the
	// ads' figures greyed: OutBloggers, OutViews, SpentBudget.
	FCount  float64 `json:"fCount,omitempty"`
	FReach  float64 `json:"fReach,omitempty"`
	FBudget float64 `json:"fBudget,omitempty"`
	// FactBloggers, FactReach and FactSpent (reporting currency) are what the
	// fact counts with: the typed figure, else the ads'. FactCPVRow is
	// FactSpent ÷ FactReach.
	FactBloggers float64 `json:"factBloggers"`
	FactReach    float64 `json:"factReach"`
	FactSpent    money   `json:"factSpent"`
	FactCPVRow   money   `json:"factCpvRow,omitempty"`
	// The «% виконання» columns: fact ÷ plan; absent where the plan sets
	// nothing. PctCPV is against the plan's budget ÷ views and is not given
	// on «Разом».
	PctBloggers *float64 `json:"pctBloggers,omitempty"`
	PctViews    *float64 `json:"pctViews,omitempty"`
	PctCPV      *float64 `json:"pctCpv,omitempty"`
}

// fillPlanFact puts a country's plan row beside its ads: typed is the row as
// stored (the plan's currency), base the same row in the reporting one.
func (g *goalRow) fillPlanFact(typed, base PlanRow) {
	g.Count = typed.Count
	g.SCount, g.SReach, g.SFmt, g.SBudget = typed.SCount, typed.SReach, typed.SFmt, typed.SBudget
	if typed.SReach > 0 && typed.SBudget > 0 {
		g.SCPV = typed.SBudget / typed.SReach
	}
	g.FCount, g.FReach, g.FBudget = typed.FCount, typed.FReach, typed.FBudget

	g.FactBloggers = typed.FCount
	if g.FactBloggers <= 0 {
		g.FactBloggers = float64(g.OutBloggers)
	}
	g.FactReach = typed.FReach
	if g.FactReach <= 0 {
		g.FactReach = g.OutViews
	}
	g.FactSpent = g.SpentBudget
	if typed.FBudget > 0 {
		g.FactSpent = money(base.FBudget)
	}
	if g.FactSpent > 0 && g.FactReach > 0 {
		g.FactCPVRow = money(float64(g.FactSpent) / g.FactReach)
	}
	g.PctBloggers = ratio(g.FactBloggers, typed.Count)
	g.PctViews = ratio(g.FactReach, typed.Reach)
	if base.Reach > 0 && base.Budget > 0 && g.FactCPVRow > 0 {
		g.PctCPV = ratio(float64(g.FactCPVRow), base.Budget/base.Reach)
	}
}

// ratio is f ÷ p, absent when there is no plan to measure against.
func ratio(f, p float64) *float64 {
	if !(p > 0) || math.IsNaN(f) {
		return nil
	}
	v := f / p
	return &v
}

// countBloggers returns how many bloggers the ads are with, and how many of
// them have one out.
func countBloggers(ads []Ad) (all, out int) {
	planned, published := map[string]struct{}{}, map[string]struct{}{}
	for _, a := range ads {
		if !a.Counted() {
			continue
		}
		planned[a.BloggerID] = struct{}{}
		if a.Out() {
			published[a.BloggerID] = struct{}{}
		}
	}
	return len(planned), len(published)
}

// totalGoals is the «Разом» row: the plan, «Наразі заплановано» and «Факт»
// added up over the countries, each price their sums over each other; the
// fact's % by bloggers and views only (plan spec §2.3).
func totalGoals(sum adSummary, rows []goalRow) goalRow {
	t := goalRow{adSummary: sum}
	for _, r := range rows {
		t.GoalViews += r.GoalViews
		t.GoalBudget += r.GoalBudget
		t.PlanBudget += r.PlanBudget
		t.Bloggers += r.Bloggers
		t.OutBloggers += r.OutBloggers
		t.Count += r.Count
		t.SCount += r.SCount
		t.SReach += r.SReach
		t.SBudget += r.SBudget
		t.FactBloggers += r.FactBloggers
		t.FactReach += r.FactReach
		t.FactSpent += r.FactSpent
	}
	if t.SReach > 0 && t.SBudget > 0 {
		t.SCPV = t.SBudget / t.SReach
	}
	if t.FactSpent > 0 && t.FactReach > 0 {
		t.FactCPVRow = money(float64(t.FactSpent) / t.FactReach)
	}
	t.PctBloggers = ratio(t.FactBloggers, t.Count)
	t.PctViews = ratio(t.FactReach, t.GoalViews)
	return t
}

// PatchPlanRow sets or clears fields of one country's row and leaves the
// rest of the month alone, so two people typing in it do not undo each other.
// Fields are by their JSON names (planFields, "sFmt"); a nil value clears
// one. A month with no plan gets one in the given currency.
func (r *Repo) PatchPlanRow(ctx context.Context, month, country string, fields map[string]any, currency, by string, now time.Time) error {
	set := bson.M{"updated_at": now, "updated_by": by}
	unset := bson.M{}
	for k, v := range fields {
		name, ok := planFields[k]
		if k == "sFmt" {
			name, ok = "s_fmt", true
		}
		if !ok {
			return fmt.Errorf("unknown plan field %q", k)
		}
		path := "rows." + country + "." + name
		if v == nil {
			unset[path] = ""
		} else {
			set[path] = v
		}
	}
	update := bson.M{"$set": set, "$setOnInsert": bson.M{"created_at": now, "currency": currency}}
	if len(unset) > 0 {
		update["$unset"] = unset
	}
	_, err := r.plans.UpdateOne(ctx, bson.M{"_id": month}, update, options.UpdateOne().SetUpsert(true))
	return err
}

// SetPlanOrder stores the order of a month's countries.
func (r *Repo) SetPlanOrder(ctx context.Context, month string, order []string, currency, by string, now time.Time) error {
	update := bson.M{
		"$set":         bson.M{"order": order, "updated_at": now, "updated_by": by},
		"$setOnInsert": bson.M{"created_at": now, "currency": currency},
	}
	_, err := r.plans.UpdateOne(ctx, bson.M{"_id": month}, update, options.UpdateOne().SetUpsert(true))
	return err
}

// DeletePlanRow takes a country out of a month's plan and out of its order.
func (r *Repo) DeletePlanRow(ctx context.Context, month, country, by string, now time.Time) error {
	_, err := r.plans.UpdateOne(ctx, bson.M{"_id": month}, bson.M{
		"$unset": bson.M{"rows." + country: ""},
		"$pull":  bson.M{"order": country},
		"$set":   bson.M{"updated_at": now, "updated_by": by},
	})
	return err
}

// planCell reads one cell of a plan patch: a non-negative number or null,
// and for sFmt one of PlanFormats, an empty string or null.
func planCell(k string, raw json.RawMessage) (any, bool) {
	if string(raw) == "null" {
		return nil, true
	}
	if k == "sFmt" {
		var v string
		if json.Unmarshal(raw, &v) != nil {
			return nil, false
		}
		if v == "" {
			return nil, true
		}
		return v, slices.Contains(PlanFormats, v)
	}
	if _, ok := planFields[k]; !ok {
		return nil, false
	}
	var v float64
	if json.Unmarshal(raw, &v) != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return nil, false
	}
	return v, true
}

// monthAndCountry reads the {month} and {country} of a plan route; it
// reports whether it answered.
func monthAndCountry(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	month := strings.TrimSpace(httpx.PathParam(r, "month"))
	if !ValidMonth(month) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM", nil)
		return "", "", false
	}
	country := NormCountry(httpx.PathParam(r, "country"))
	if !ValidCountry(country) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_country", "country must be an ISO-2 code", nil)
		return "", "", false
	}
	return month, country, true
}

func requestBy(r *http.Request) string {
	if claims, _ := httpx.FromContext(r.Context()); claims != nil {
		return claims.Email
	}
	return ""
}

// PatchGoal handles PATCH /influence/plans/{month}/rows/{country}: one or
// more cells of a country's row — the plan, «Наразі заплановано», «Факт».
func (h *Handler) PatchGoal(w http.ResponseWriter, r *http.Request) {
	month, country, ok := monthAndCountry(w, r)
	if !ok {
		return
	}
	var body map[string]json.RawMessage
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	fields := make(map[string]any, len(body))
	for k, raw := range body {
		v, ok := planCell(k, raw)
		if !ok {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_goal",
				"plan cells are non-negative numbers or null; sFmt is paid, barter, mixed or null", map[string]string{"field": k})
			return
		}
		fields[k] = v
	}
	if len(fields) == 0 {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_goal", "nothing to change", nil)
		return
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	now := time.Now().UTC()
	if err := h.repo.PatchPlanRow(r.Context(), month, country, fields, s.Base, requestBy(r), now); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"updatedAt": now})
}

// DeleteGoal handles DELETE /influence/plans/{month}/rows/{country}: the ×
// of the plan table.
func (h *Handler) DeleteGoal(w http.ResponseWriter, r *http.Request) {
	month, country, ok := monthAndCountry(w, r)
	if !ok {
		return
	}
	now := time.Now().UTC()
	if err := h.repo.DeletePlanRow(r.Context(), month, country, requestBy(r), now); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"updatedAt": now})
}

// SetGoalOrder handles PUT /influence/plans/{month}/order: the ▲ ▼ of the
// plan table, the whole order at once.
func (h *Handler) SetGoalOrder(w http.ResponseWriter, r *http.Request) {
	month := strings.TrimSpace(httpx.PathParam(r, "month"))
	if !ValidMonth(month) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM", nil)
		return
	}
	var req struct {
		Order []string `json:"order"`
	}
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	order := make([]string, 0, len(req.Order))
	for _, c := range req.Order {
		c = NormCountry(c)
		if !ValidCountry(c) || slices.Contains(order, c) {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_country", "the order is a list of distinct ISO-2 codes", map[string]string{"country": c})
			return
		}
		order = append(order, c)
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	now := time.Now().UTC()
	if err := h.repo.SetPlanOrder(r.Context(), month, order, s.Base, requestBy(r), now); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"updatedAt": now})
}
