package influence

import (
	"math"
	"regexp"
	"strings"
	"time"
)

// A package is the pult's «пакет реклам, одна оплата»: N ads agreed with one
// blogger for one price, added to the plan in one go (marketing lead, 03.11.2026). The
// blogger may post more than agreed; each ad beyond the plan waits for the
// manager to confirm or reject it, and only a decision moves the price — a
// cancelled ad leaves the others' prices as they were, as in the pult.

// Extra ad states.
const (
	ExtraPending  = "pending"
	ExtraOK       = "ok"
	ExtraRejected = "rejected"
)

// MaxPackage is the most ads one package is agreed for (the pult's 1–10).
const MaxPackage = 10

// WatchDays is how long past the plan's end the blogger's page is watched
// for more ads of a package (the pult's watchUntil, «+ 15 днів»).
const WatchDays = 15

// Resolved is «✓ Вирішено» on a flag: Sig is the flag as it read when it was
// marked, so a flag that changes since shows again.
type Resolved struct {
	Sig string    `bson:"sig"          json:"sig"`
	At  time.Time `bson:"at"           json:"at"`
	By  string    `bson:"by,omitempty" json:"by,omitempty"`
}

// SplitPackage is the package price divided equally between its live ads —
// extras still waiting for a decision included — rounded to kopiykas, and
// how many there are: the pult's pkgDecide over keep. n is zero when none is
// live.
func SplitPackage(total float64, ads []Ad) (share float64, n int) {
	for _, a := range ads {
		if a.Counted() {
			n++
		}
	}
	if n == 0 {
		return 0, 0
	}
	return round2(total / float64(n)), n
}

// PackageInfo is the pult's pkgInfo: what the package was agreed for and what
// came of it. The counts are over its live ads.
type PackageInfo struct {
	ID string `json:"id"`
	// Planned is how many ads were agreed; Ads how many are live, Extra how
	// many of those are beyond the plan, Pending how many wait for a decision
	// and Counted how many a decision divides the price over — every live
	// ad, as the pult's keep.
	Planned  int    `json:"planned"`
	Ads      int    `json:"ads"`
	Extra    int    `json:"extra"`
	Pending  int    `json:"pending"`
	Counted  int    `json:"counted"`
	Currency string `json:"currency,omitempty"`
	// Total is in Currency and is absent when no price was agreed.
	Total *float64 `json:"total,omitempty"`
}

// PackageOf reads a package off its ads (every ad carrying its id, any
// month). The planned count is the one written on the package, else its ads
// that are not extras, else one.
func PackageOf(id string, ads []Ad) PackageInfo {
	p := PackageInfo{ID: id}
	nonExtra := 0
	for _, a := range ads {
		if a.PackageID != id {
			continue
		}
		if p.Planned == 0 && a.PackagePlanned > 0 {
			p.Planned = a.PackagePlanned
		}
		if p.Total == nil && a.PackageTotal != nil {
			t := *a.PackageTotal
			p.Total = &t
			p.Currency = a.PackageCurrency
			if p.Currency == "" {
				p.Currency = "UAH"
			}
		}
		if !a.Counted() {
			continue
		}
		p.Ads++
		if !a.Extra {
			nonExtra++
		}
		if a.Extra && a.ExtraState == ExtraPending {
			p.Pending++
		}
	}
	p.Counted = p.Ads
	if p.Planned == 0 {
		p.Planned = max(1, nonExtra)
	}
	p.Extra = p.Ads - p.Planned
	return p
}

// NewPackage turns one ad as the plan form fills it into the package's n
// ads (the pult's addPlanLine). Every ad gets the package's fields; with a
// price, each gets its equal share as its fee. ids gives each ad its id, the
// first one being the package's.
func NewPackage(base Ad, n int, total *float64, minOne bool, ids func() string) []Ad {
	n = max(1, min(MaxPackage, n))
	_, to := PlanWindow(base)
	var watch *time.Time
	if to != nil {
		w := to.AddDate(0, 0, WatchDays)
		watch = &w
	}
	out := make([]Ad, 0, n)
	for i := range n {
		a := base
		a.ID = ids()
		if i == 0 {
			base.PackageID = a.ID
		}
		a.PackageID = base.PackageID
		a.PackagePlanned, a.MinOne, a.WatchUntil = n, minOne, watch
		if total != nil {
			t := *total
			a.PackageTotal = &t
			a.PackageCurrency = base.Currency
			a.Price = round2(t / float64(n))
			a.Fee = 0
			if a.Currency == "" || a.Currency == "UAH" {
				a.Fee = a.Price
			}
		}
		out = append(out, a)
	}
	return out
}

// NewExtra is one more ad in a package, beyond its plan: the same blogger,
// month, window, page and terms as the ad it is added to, no fee of its own
// and waiting for a decision. In the pult the tracker found these; here the
// manager adds them.
func NewExtra(of Ad, id string, now time.Time, by string) Ad {
	return Ad{
		ID: id, BloggerID: of.BloggerID, Country: of.Country, Month: of.Month,
		Stage: StagePlanned, Kind: of.Kind, Deal: of.Deal,
		PlanFrom: of.PlanFrom, PlannedDate: of.PlannedDate, BrandPage: of.BrandPage,
		ExpectedViews: of.ExpectedViews,
		PackageID:     of.PackageID, PackagePlanned: of.PackagePlanned, PackageTotal: of.PackageTotal, PackageCurrency: of.PackageCurrency,
		MinOne: of.MinOne, WatchUntil: of.WatchUntil,
		Extra: true, ExtraState: ExtraPending, ExtraAt: &now, ExtraBy: by,
		CreatedAt: now, CreatedBy: by,
	}
}

// Decide confirms or rejects an extra ad; a rejected one is cancelled, as
// in the pult.
func Decide(a *Ad, ok bool, now time.Time, by string) {
	a.ExtraAt, a.ExtraBy = &now, by
	if ok {
		a.ExtraState = ExtraOK
		return
	}
	a.ExtraState, a.Stage = ExtraRejected, StageCanceled
}

// ApplySplit writes the package price's share onto every live ad of the
// package, an extra still waiting for a decision included (the pult's
// pkgDecide). It returns the ads it changed. Without a package price nothing
// moves: there is nothing to split.
func ApplySplit(ads []Ad) []Ad {
	var total *float64
	var currency string
	for _, a := range ads {
		if a.PackageTotal != nil {
			total, currency = a.PackageTotal, a.PackageCurrency
			break
		}
	}
	if total == nil {
		return nil
	}
	share, _ := SplitPackage(*total, ads)
	var changed []Ad
	for _, a := range ads {
		if !a.Counted() {
			continue
		}
		cur := currency
		fee := share
		if cur != "" && cur != "UAH" {
			fee = 0
		}
		if a.Fee == fee && a.Price == share && a.Currency == cur {
			continue
		}
		a.Fee, a.Price, a.Currency = fee, share, cur
		changed = append(changed, a)
	}
	return changed
}

// MonthAfterEdit is the month an edited ad belongs to (the pult's moveTo on
// the card's save): the month it came out in; else, when the plan's end was
// moved into another month, that month; else where it was. An extra ad stays
// in the month the package was agreed in.
func MonthAfterEdit(prev Ad, published, planned *time.Time) string {
	switch {
	case prev.Extra || prev.Month == "":
		return prev.Month
	case published != nil:
		return published.Format("2006-01")
	case planned != nil && !sameDay(planned, prev.PlannedDate) && planned.Format("2006-01") != prev.Month:
		return planned.Format("2006-01")
	}
	return prev.Month
}

// MovedMark is the pult's rule for the move mark when an ad's month changes
// from prevMonth to month: the original month is kept through further moves,
// and moving back to it clears the mark.
func MovedMark(prevMonth, prevFrom, month string, now time.Time) (string, *time.Time) {
	orig := prevFrom
	if orig == "" {
		orig = prevMonth
	}
	if orig == "" || orig == month {
		return "", nil
	}
	return orig, &now
}

// PageIssue is «не та сторінка»: the blogger tagged a brand page other than
// the one the ad expects (the pult's pageIssue).
type PageIssue struct {
	Expected string   `json:"expected"`
	Tagged   []string `json:"tagged"`
	// ByDefault says the expected page is the country's default, not one
	// picked on the ad; the text says which rule it broke.
	ByDefault bool `json:"byDefault,omitempty"`
	// Sig is what «Вирішено» is recorded against.
	Sig string `json:"sig"`
}

var tagSplit = regexp.MustCompile(`[,\s]+`)

// TaggedPages reads the pages the blogger tagged, «@» and blanks dropped.
func TaggedPages(s string) []string {
	var out []string
	for _, p := range tagSplit.Split(s, -1) {
		if p = strings.TrimSpace(strings.TrimPrefix(p, "@")); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// PageIssueOf is the ad's page flag, nil when there is none or it was marked
// resolved as it reads now.
func PageIssueOf(a Ad) *PageIssue {
	exp := ExpectedPage(a)
	tagged := TaggedPages(a.TagPage)
	if exp == "" || len(tagged) == 0 {
		return nil
	}
	for _, t := range tagged {
		if t == exp {
			return nil
		}
	}
	p := &PageIssue{Expected: exp, Tagged: tagged, ByDefault: a.BrandPage == "",
		Sig: exp + "|" + strings.Join(tagged, ",")}
	if a.PageOK != nil && a.PageOK.Sig == p.Sig {
		return nil
	}
	return p
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
