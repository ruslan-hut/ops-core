package influence

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Countries and monthly plans, from the MVP's registry (KR-17…KR-27 and the
// DB rows under `countries` / `plans`). A country card is the market: when
// work started there, whether local partners were told, who represents the
// brand, notes. A plan is one month's goal per country — views and budget —
// and is what «План / факт» compares the facts against.
//
// The partners table (countryPartners) is not here: it is a list of other
// companies with their own contacts, which the country card only counts, and
// it arrives with the screens that use it.

// isoRe is a two-letter country code.
var isoRe = regexp.MustCompile(`^[A-Z]{2}$`)

// monthRe is a plan's month, YYYY-MM.
var monthRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// Country is one market the company works in.
type Country struct {
	// Code is ISO-2, upper-case, and the document id.
	Code string `bson:"_id" json:"code"`
	// StartAt is when work in the country started — required, and the field
	// the MVP marks «❗ старт не вказано» without (KR-04).
	StartAt *time.Time `bson:"start_at,omitempty" json:"startAt,omitempty"`
	// PartnersNotifiedAt is when local partners were told about the launch.
	PartnersNotifiedAt *time.Time `bson:"partners_notified_at,omitempty" json:"partnersNotifiedAt,omitempty"`
	// PartnerURL is the official representative local managers send buyers to.
	PartnerURL string `bson:"partner_url,omitempty" json:"partnerUrl,omitempty"`
	Notes      string `bson:"notes,omitempty"       json:"notes,omitempty"`
	// Focus marks a country as being worked on now: the MVP kept that list in
	// its settings document, which made "is this country in work" a property
	// of the settings rather than of the country.
	Focus bool `bson:"focus,omitempty" json:"focus,omitempty"`

	CreatedAt time.Time  `bson:"created_at"           json:"createdAt"`
	CreatedBy string     `bson:"created_by,omitempty" json:"createdBy,omitempty"`
	UpdatedAt *time.Time `bson:"updated_at,omitempty" json:"updatedAt,omitempty"`
	UpdatedBy string     `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

// PlanRow is one country's goal inside a month's plan.
type PlanRow struct {
	// Reach is the target number of views.
	Reach float64 `bson:"reach,omitempty" json:"reach,omitempty"`
	// Budget is the money for that month, in the plan's currency.
	Budget float64 `bson:"budget,omitempty" json:"budget,omitempty"`
	// CPV is the target price per view, used when a month has no reach goal.
	CPV float64 `bson:"cpv,omitempty" json:"cpv,omitempty"`
	// Count is how many bloggers the plan wants.
	Count float64 `bson:"count,omitempty" json:"count,omitempty"`

	// «Наразі заплановано», typed by hand: bloggers, views, the format of the
	// work and the money, in the plan's currency.
	SCount  float64 `bson:"s_count,omitempty"  json:"sCount,omitempty"`
	SReach  float64 `bson:"s_reach,omitempty"  json:"sReach,omitempty"`
	SFmt    string  `bson:"s_fmt,omitempty"    json:"sFmt,omitempty"`
	SBudget float64 `bson:"s_budget,omitempty" json:"sBudget,omitempty"`

	// «Факт», typed by hand; an empty one stands for what the published ads
	// add up to. FBudget is in the plan's currency.
	FCount  float64 `bson:"f_count,omitempty"  json:"fCount,omitempty"`
	FReach  float64 `bson:"f_reach,omitempty"  json:"fReach,omitempty"`
	FBudget float64 `bson:"f_budget,omitempty" json:"fBudget,omitempty"`
}

// PlanFormats are the values of PlanRow.SFmt, the pult's: paid, barter, both.
var PlanFormats = []string{"paid", "barter", "mixed"}

// planFields maps a plan row's numeric fields, by their JSON names, onto the
// stored ones — what a patch of one cell may name.
var planFields = map[string]string{
	"reach": "reach", "budget": "budget", "count": "count",
	"sCount": "s_count", "sReach": "s_reach", "sBudget": "s_budget",
	"fCount": "f_count", "fReach": "f_reach", "fBudget": "f_budget",
}

// Plan is one month of goals, a row per country.
type Plan struct {
	// Month is YYYY-MM and the document id.
	Month string `bson:"_id" json:"month"`
	// Currency is the unit of all budgets and price targets in this plan.
	Currency string             `bson:"currency,omitempty" json:"currency,omitempty"`
	Rows     map[string]PlanRow `bson:"rows,omitempty"     json:"rows,omitempty"`
	Goals    string             `bson:"goals,omitempty"    json:"goals,omitempty"`
	// Order is the countries' order in the plan table (▲ ▼); a country not
	// in it comes after, by name.
	Order []string `bson:"order,omitempty" json:"order,omitempty"`
	// MixedCurrency is set only on a year's sum (SumPlans) whose months were
	// planned in different currencies; never stored.
	MixedCurrency bool `bson:"-" json:"mixedCurrency,omitempty"`

	// CreatedAt is a pointer because an unplanned month is answered as an
	// empty plan rather than a 404, and that answer has no creation time.
	CreatedAt *time.Time `bson:"created_at,omitempty" json:"createdAt,omitempty"`
	UpdatedAt *time.Time `bson:"updated_at,omitempty" json:"updatedAt,omitempty"`
	UpdatedBy string     `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

// NormCountry upper-cases and trims a country code.
func NormCountry(in string) string { return strings.ToUpper(strings.TrimSpace(in)) }

// ValidCountry reports whether s is an ISO-2 code.
func ValidCountry(s string) bool { return isoRe.MatchString(s) }

// ValidMonth reports whether s is a plan month (YYYY-MM).
func ValidMonth(s string) bool { return monthRe.MatchString(s) }

// A period is what the screen shows: one month (YYYY-MM), a quarter
// (YYYY-Qn) or a whole year (YYYY) — the last two the sum of their months,
// read only, as in the pult.
var (
	yearRe    = regexp.MustCompile(`^(19|20)\d\d$`)
	quarterRe = regexp.MustCompile(`^((19|20)\d\d)-Q([1-4])$`)
)

// IsYear reports whether a period is a whole year.
func IsYear(period string) bool { return yearRe.MatchString(period) }

// IsSum reports whether a period adds months up — a year or a quarter — and
// is therefore read only.
func IsSum(period string) bool { return IsYear(period) || quarterRe.MatchString(period) }

// PeriodMonths is the months a period covers, and false for anything that
// is neither a month, a quarter nor a year.
func PeriodMonths(period string) ([]string, bool) {
	switch {
	case ValidMonth(period):
		return []string{period}, true
	case IsYear(period):
		out := make([]string, 12)
		for i := range out {
			out[i] = fmt.Sprintf("%s-%02d", period, i+1)
		}
		return out, true
	}
	if m := quarterRe.FindStringSubmatch(period); m != nil {
		q := int(m[3][0] - '0')
		out := make([]string, 3)
		for i := range out {
			out[i] = fmt.Sprintf("%s-%02d", m[1], (q-1)*3+i+1)
		}
		return out, true
	}
	return nil, false
}

// PeriodAnchor is the month a period is read at, where a reference needs one
// month (the country's engagement window, the dynamics): the month itself;
// for a year or a quarter, the current month while it runs, else its last —
// the pult's anchorM.
func PeriodAnchor(period string, now time.Time) string {
	months, ok := PeriodMonths(period)
	if !ok || len(months) == 1 {
		return period
	}
	if cur := now.Format("2006-01"); slices.Contains(months, cur) {
		return cur
	}
	return months[len(months)-1]
}

// SumPlans is a year's or a quarter's plan: the months' rows added up per
// country, so the goal price is the period's budget over its views — weighted,
// not the average of the monthly prices. A month's own price goal (CPV) and
// the format of the work do not add up and are left out, as in the pult.
// Each budget is converted before addition (plan spec §5).
func SumPlans(period string, plans []Plan, s RulesSettings) Plan {
	months, _ := PeriodMonths(period)
	out := Plan{Month: period, Rows: map[string]PlanRow{}}
	for _, p := range plans {
		if !slices.Contains(months, p.Month) {
			continue
		}
		if p.Currency == "" {
			p.Currency = s.Base
		}
		switch {
		case p.Currency == out.Currency:
		case out.Currency == "":
			out.Currency = p.Currency
		default:
			out.MixedCurrency = true
		}
		for c, r := range s.planInBase(p).Rows {
			sum := out.Rows[c]
			sum.Reach += r.Reach
			sum.Budget += r.Budget
			sum.Count += r.Count
			sum.SCount += r.SCount
			sum.SReach += r.SReach
			sum.SBudget += r.SBudget
			sum.FCount += r.FCount
			sum.FReach += r.FReach
			sum.FBudget += r.FBudget
			out.Rows[c] = sum
		}
	}
	out.Currency = s.Base
	return out
}
