// Package vacations encodes the company's vacation accrual rules per
// the company policy on accruals and payouts.
//
// Phase H2.1 — pure balance computation (no request flow yet). The
// public API is ComputeBalance which is fed a hire date and a list of
// already-used vacation days; everything is deterministic so the same
// inputs always produce the same output. Time-zone-naïve: callers pass
// a `today` they already truncated to local-day precision.
//
// Phase H2.2+ will add request/approval persistence and a cron that
// performs the anniversary write-off + compensation, but the balance
// math stays here unchanged.
package vacations

import "time"

// Policy constants — match the company doc.
const (
	// AnnualDays is the standard annual paid-vacation entitlement
	// granted to every employee (24 calendar days).
	AnnualDays = 24

	// AccrualPerMonth is the per-month accrual rate. 24 / 12 = 2.
	AccrualPerMonth = 2

	// MinTenureBeforeUseMonths — vacation accrues from day one but
	// cannot be USED until this many months have elapsed.
	MinTenureBeforeUseMonths = 6

	// SelfPaidDaysPerYear — separate quota for unpaid leave (10
	// working days / year).
	SelfPaidDaysPerYear = 10

	// SickDaysPerYear — annual cap on company-paid sick leave
	// (20 working days; not more than 5 per quarter).
	SickDaysPerYear      = 20
	SickDaysPerQuarter   = 5
	SickShortDayMaxNoDoc = 5 // up to this many days don't need a hospital paper

	// NoticeDays is the minimum days between submit-time and start-date per
	// the company doc: a request goes to the direct manager at least 14
	// days before the planned date. System admins can override this — they're handling exceptions.
	NoticeDays = 14
)

// LegacyAnniversaryCutoff — employees whose hire date is on or before
// this cutoff have their balance written off on January 1 of the next
// year instead of on the anniversary date. The doc
// says so for whoever joined "earlier than July 2025", read here as
// before 2025-07-01.
var LegacyAnniversaryCutoff = time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)

// Balance is the per-user vacation snapshot rendered on /me.
type Balance struct {
	// Accrued — total paid-vacation days earned so far in the current
	// "vacation year" (between the last anniversary/cutoff and the
	// next one). Capped at AnnualDays.
	Accrued int `json:"accrued"`

	// Used — days already consumed inside the current vacation year
	// via approved requests. Phase H2.1 always passes 0; Phase H2.2
	// fills it from the requests collection.
	Used int `json:"used"`

	// Available — Accrued - Used, but only when the user has cleared
	// the 6-month gate. Returns 0 before that, even if Accrued > 0
	// (the days exist in the bank but can't be drawn yet).
	Available int `json:"available"`

	// CanUseFrom — date after which Available unlocks. Equals
	// HireDate + 6 months. Already-eligible users still see this so
	// they know when their gate cleared.
	CanUseFrom time.Time `json:"canUseFrom"`

	// Eligible — convenience flag, equivalent to today >= CanUseFrom.
	Eligible bool `json:"eligible"`

	// AnniversaryDate — the next time the balance gets written off
	// (and unused days compensated at 50%). Either the anniversary of
	// the hire date or January 1 of next year for legacy hires.
	AnniversaryDate time.Time `json:"anniversaryDate"`

	// DaysUntilAnniversary — convenience for the UI's "до списання
	// залишилось N днів" line. Floored to whole days.
	DaysUntilAnniversary int `json:"daysUntilAnniversary"`

	// AnnualLimit — echoes AnnualDays so the UI can render "8 / 24"
	// progress without hard-coding a constant on the frontend.
	AnnualLimit int `json:"annualLimit"`
}

// ComputeBalance returns the rendered balance for an employee.
//
//   - hireDate: time.Time pointer; nil → returns a zeroed Balance with
//     AnnualLimit set, so the UI can render "set your hire date" gracefully.
//   - today: caller-provided "now" (UTC date, time component ignored)
//   - usedThisYear: days already used in the current vacation year (Phase
//     H2.2 will compute this from requests; pass 0 in H2.1)
func ComputeBalance(hireDate *time.Time, today time.Time, usedThisYear int) Balance {
	b := Balance{AnnualLimit: AnnualDays}
	if hireDate == nil {
		return b
	}

	hire := truncDay(*hireDate)
	day := truncDay(today)

	// Anniversary boundary — establishes the start of the current
	// vacation year. Two windows:
	//   - Legacy hires (before 2025-07-01): year boundary is January 1.
	//   - Modern hires: year boundary is the anniversary of the hire
	//     date.
	yearStart, anniversary := vacationYearBounds(hire, day)
	b.AnniversaryDate = anniversary
	if !day.After(anniversary) {
		b.DaysUntilAnniversary = int(anniversary.Sub(day) / (24 * time.Hour))
	}

	// Accrual — 2 days per completed month within the current vacation
	// year, capped at AnnualDays.
	months := monthsBetween(yearStart, day)
	if months < 0 {
		months = 0
	}
	b.Accrued = months * AccrualPerMonth
	if b.Accrued > AnnualDays {
		b.Accrued = AnnualDays
	}

	// Used — clamped: usedThisYear can never exceed the accrued cap so
	// negative balance is not possible in our display.
	b.Used = usedThisYear
	if b.Used > b.Accrued {
		b.Used = b.Accrued
	}

	b.CanUseFrom = addMonths(hire, MinTenureBeforeUseMonths)
	b.Eligible = !day.Before(b.CanUseFrom)
	if b.Eligible {
		b.Available = b.Accrued - b.Used
		if b.Available < 0 {
			b.Available = 0
		}
	}
	return b
}

// VacationYearBounds is the exported variant used by the requests package
// (handler + me dashboard) so they ask the same yearStart/anniversary the
// balance computation uses. Callers should pre-truncate hire and day to
// midnight UTC.
func VacationYearBounds(hire, day time.Time) (yearStart, anniversary time.Time) {
	return vacationYearBounds(hire, day)
}

// vacationYearBounds returns the [yearStart, anniversary] interval that
// covers `day`. yearStart is the most recent anniversary (or Jan 1 for
// legacy hires); anniversary is the next one — when balance gets
// compensated and reset.
func vacationYearBounds(hire, day time.Time) (yearStart, anniversary time.Time) {
	if hire.Before(LegacyAnniversaryCutoff) {
		// Calendar-year window: Jan 1 of `day`'s year through Jan 1 of next year.
		yearStart = time.Date(day.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		anniversary = time.Date(day.Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)
		// A legacy hire's first vacation year still starts on hireDate
		// (you don't get the partial back-fill of January through your
		// hire date); honour that by lifting yearStart if hire is later.
		if hire.After(yearStart) {
			yearStart = hire
		}
		return
	}
	// Modern hires: anniversary cycle. Find the most recent anniversary ≤ day.
	candidate := time.Date(day.Year(), hire.Month(), hire.Day(), 0, 0, 0, 0, time.UTC)
	if candidate.After(day) {
		candidate = candidate.AddDate(-1, 0, 0)
	}
	if candidate.Before(hire) {
		candidate = hire
	}
	yearStart = candidate
	anniversary = addOneYear(yearStart)
	// On hire-day itself, anniversary should be exactly one year later
	// (not stuck on hire). The above handles it correctly because
	// candidate == hire and addOneYear shifts forward by exactly 365/366d.
	return
}

// monthsBetween counts whole months between `from` (inclusive) and
// `to` (date). Uses calendar months — June 15 → August 14 is 1 month,
// June 15 → August 15 is 2.
func monthsBetween(from, to time.Time) int {
	if !to.After(from) {
		return 0
	}
	years := to.Year() - from.Year()
	months := int(to.Month()) - int(from.Month())
	total := years*12 + months
	if to.Day() < from.Day() {
		total--
	}
	if total < 0 {
		return 0
	}
	return total
}

// addMonths returns t + n calendar months, snapping the day to the last
// valid day of the resulting month if needed (Aug 31 + 1mo → Sep 30).
func addMonths(t time.Time, n int) time.Time {
	year := t.Year()
	month := int(t.Month()) + n
	for month > 12 {
		year++
		month -= 12
	}
	for month < 1 {
		year--
		month += 12
	}
	day := t.Day()
	// Clamp to last day of target month.
	maxDay := lastDayOfMonth(year, time.Month(month))
	if day > maxDay {
		day = maxDay
	}
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, t.Location())
}

func addOneYear(t time.Time) time.Time { return addMonths(t, 12) }

func lastDayOfMonth(year int, month time.Month) int {
	// Day 0 of the next month rolls back to the last day of the current.
	first := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC)
	return first.Day()
}

func truncDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
