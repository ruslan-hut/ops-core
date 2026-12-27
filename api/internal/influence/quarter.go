package influence

import (
	"context"
	"errors"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"math"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// A period budget — the pult's `quarters`, «Бюджет на період»: one country's
// sum for several months (usually a quarter), divided equally into the
// months' plans when it is saved.
//
// The plans are what everything reads; the period is kept only to say where
// a month's number came from (the «÷3» beside the budget). So a month
// corrected by hand keeps the correction — the period is not touched and is
// not divided again — until the same period is saved once more, which writes
// its months over. There is no delete, as there is none in the pult.

// maxPeriodMonths is the longest period a budget covers: the pult's
// monthsBetween stops there.
const maxPeriodMonths = 12

// maxPeriodBudgets caps the list. The pult reads 300.
const maxPeriodBudgets = 1000

// Quarter is one period budget.
type Quarter struct {
	// ID is <first month>-<last month>-<country>, so the same period saved
	// again replaces itself.
	ID      string   `bson:"_id"     json:"id"`
	Country string   `bson:"country" json:"country"`
	Months  []string `bson:"months"  json:"months"`
	// Total is the money for the whole period, in Currency.
	Total    float64 `bson:"total"    json:"total"`
	Currency string  `bson:"currency" json:"currency"`
	// CPV is the target price per view. Without it the target is Total over
	// Views, the views wanted over the whole period.
	CPV   float64 `bson:"cpv,omitempty"   json:"cpv,omitempty"`
	Views float64 `bson:"views,omitempty" json:"views,omitempty"`
	Note  string  `bson:"note,omitempty"  json:"note,omitempty"`

	UpdatedAt *time.Time `bson:"updated_at,omitempty" json:"updatedAt,omitempty"`
	UpdatedBy string     `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

// QuarterID names a period budget by its months and country.
func QuarterID(months []string, country string) string {
	if len(months) == 0 {
		return ""
	}
	return months[0] + "-" + months[len(months)-1] + "-" + country
}

// MonthsBetween is every month from a to b inclusive, at most
// maxPeriodMonths of them; nil when b is before a or either is no month.
func MonthsBetween(a, b string) []string {
	from, err := time.Parse("2006-01", a)
	if err != nil {
		return nil
	}
	to, err := time.Parse("2006-01", b)
	if err != nil {
		return nil
	}
	var out []string
	for m := from; !m.After(to) && len(out) < maxPeriodMonths; m = m.AddDate(0, 1, 0) {
		out = append(out, m.Format("2006-01"))
	}
	return out
}

// GoalCPV is the period's target price per view; 0 when neither a price nor
// the views were given.
func (q Quarter) GoalCPV() float64 {
	switch {
	case q.CPV > 0:
		return q.CPV
	case q.Views > 0:
		return q.Total / q.Views
	}
	return 0
}

// MonthShare is what one month's plan row gets of the period: the sum
// divided equally and rounded to a whole unit (the remainder is not spread),
// the views that budget buys at the target price, and the price to three
// decimals. Without a target price cpv and reach are 0 and the month keeps
// its own. The pult's saveQuarter, number for number.
func (q Quarter) MonthShare() PlanRow {
	if len(q.Months) == 0 {
		return PlanRow{}
	}
	row := PlanRow{Budget: math.Round(q.Total / float64(len(q.Months)))}
	if cpv := q.GoalCPV(); cpv > 0 {
		row.CPV = math.Round(cpv*1000) / 1000
		row.Reach = math.Round(row.Budget / cpv)
	}
	return row
}

// quarterView is a period budget with the figures the list shows, unrounded
// as in the pult.
type quarterView struct {
	Quarter
	PerMonth   float64 `json:"perMonth"`
	GoalCPV    float64 `json:"goalCpv,omitempty"`
	MonthViews float64 `json:"monthViews,omitempty"`
}

func viewOfQuarter(q Quarter) quarterView {
	v := quarterView{Quarter: q, GoalCPV: q.GoalCPV()}
	if len(q.Months) > 0 {
		v.PerMonth = q.Total / float64(len(q.Months))
	}
	if v.GoalCPV > 0 {
		v.MonthViews = v.PerMonth / v.GoalCPV
	}
	return v
}

// ---------- storage ----------

// ListQuarters returns every period budget, by id.
func (r *Repo) ListQuarters(ctx context.Context) ([]Quarter, error) {
	cur, err := r.quarters.Find(ctx, bson.M{},
		options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}).SetLimit(maxPeriodBudgets))
	if err != nil {
		return nil, err
	}
	out := []Quarter{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveQuarter inserts or replaces a period budget, leaving the plans alone.
func (r *Repo) SaveQuarter(ctx context.Context, q Quarter) error {
	_, err := r.quarters.ReplaceOne(ctx, bson.M{"_id": q.ID}, q, options.Replace().SetUpsert(true))
	return err
}

// SpreadQuarter writes the period's share into its months' plans. Only this
// country's budget, and the price and views when the period sets a target,
// are written — field by field, so another country's row saved at the same
// moment is not put back. A month with a currency keeps it.
func (r *Repo) SpreadQuarter(ctx context.Context, q Quarter, now time.Time, by string, s RulesSettings) error {
	share := q.MonthShare()
	row := "rows." + q.Country + "."
	for _, month := range q.Months {
		for {
			p, err := r.GetPlan(ctx, month)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
			insert := errors.Is(err, ErrNotFound)
			currency := p.Currency
			filter := bson.M{"_id": month, "currency": currency}
			if currency == "" {
				currency = s.Base
				if insert {
					currency = q.Currency
				}
				filter["currency"] = bson.M{"$in": bson.A{nil, ""}}
			}
			budget := ConvertCurrency(&share.Budget, q.Currency, currency, s)
			if budget == nil {
				return errors.New("unknown plan currency")
			}
			set := bson.M{row + "budget": *budget, "updated_at": now, "updated_by": by, "currency": currency}
			if q.GoalCPV() > 0 {
				cpv := ConvertCurrency(&share.CPV, q.Currency, currency, s)
				set[row+"cpv"], set[row+"reach"] = *cpv, share.Reach
			}
			result, err := r.plans.UpdateOne(ctx, filter, bson.M{"$set": set, "$setOnInsert": bson.M{"created_at": now}}, options.UpdateOne().SetUpsert(insert))
			if mongo.IsDuplicateKeyError(err) {
				continue
			}
			if err != nil {
				return err
			}
			if result.MatchedCount > 0 || result.UpsertedCount > 0 {
				break
			}
		}
	}

	return nil
}

// ---------- routes ----------

// Quarters handles GET /influence/quarters.
func (h *Handler) Quarters(w http.ResponseWriter, r *http.Request) {
	rows, err := h.repo.ListQuarters(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	out := make([]quarterView, 0, len(rows))
	for _, q := range rows {
		out = append(out, viewOfQuarter(q))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"quarters": out})
}

type quarterReq struct {
	Country string  `json:"country"`
	From    string  `json:"from"`
	To      string  `json:"to"`
	Total   float64 `json:"total"`
	CPV     float64 `json:"cpv"`
	Views   float64 `json:"views"`
	Note    string  `json:"note"`
}

// quarter builds the period budget a request asks for, or says what is wrong
// with it. The sum is in hryvnias: the form offers no other currency.
func (req quarterReq) quarter() (q Quarter, code, reason string) {
	country := NormCountry(req.Country)
	if !ValidCountry(country) {
		return Quarter{}, "invalid_country", "country must be an ISO-2 code"
	}
	if !(req.Total > 0) {
		return Quarter{}, "invalid_total", "total must be above zero"
	}
	from, to := strings.TrimSpace(req.From), strings.TrimSpace(req.To)
	if !ValidMonth(from) || !ValidMonth(to) {
		return Quarter{}, "invalid_month", "from and to must be YYYY-MM"
	}
	if to < from {
		return Quarter{}, "invalid_period", "the last month is before the first"
	}
	months := MonthsBetween(from, to)
	return Quarter{
		ID: QuarterID(months, country), Country: country, Months: months,
		Total: req.Total, Currency: "UAH",
		CPV: max(req.CPV, 0), Views: max(req.Views, 0), Note: strings.TrimSpace(req.Note),
	}, "", ""
}

// SaveQuarter handles POST /influence/quarters: stores the period budget and
// divides it into its months. The same country and period replaces itself, so
// a call that failed halfway is finished by sending it again.
func (h *Handler) SaveQuarter(w http.ResponseWriter, r *http.Request) {
	var req quarterReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	q, code, reason := req.quarter()
	if code != "" {
		httpx.Error(w, http.StatusUnprocessableEntity, code, reason, nil)
		return
	}
	now := time.Now().UTC()
	q.UpdatedAt = &now
	if c, _ := httpx.FromContext(r.Context()); c != nil {
		q.UpdatedBy = c.Email
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	if err := h.repo.SaveQuarter(r.Context(), q); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	if err := h.repo.SpreadQuarter(r.Context(), q, now, q.UpdatedBy, s); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "the months were not all updated", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, viewOfQuarter(q))
}
