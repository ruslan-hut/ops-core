package influence

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// The transfer of what stands beside the goals: the period budgets and the
// team's comments on a country's month. A period budget comes in as a record
// only — its months arrive with the plans file, hand corrections and all, so
// dividing the sum again here would undo them.

const (
	// TransferQuarters is the period budgets file.
	TransferQuarters TransferEntity = "quarters"
	// TransferCountryNotes is the country comments file.
	TransferCountryNotes TransferEntity = "countryNotes"
)

var quarterSpecs = []headerSpec{
	{"months", []string{"місяці", "месяцы", "months"}},
	{"country", []string{"країна", "страна", "country", "код"}},
	{"total", []string{"сума", "сумма", "total"}},
	{"currency", []string{"валюта", "currency"}},
	{"cpv", []string{"ціни перегляду", "ціна перегляду", "цена просмотра", "cpv"}},
	{"views", []string{"перегляди", "просмотры", "views"}},
	{"note", []string{"нотатк", "заметк", "note"}},
	{"updatedAt", []string{"змінено", "изменен", "updated"}},
}

// QuarterTransfer is one parsed period budget.
type QuarterTransfer struct {
	Line   int
	Value  Quarter
	Fields []string
}

// ParseQuarters reads the period budgets file: a row per country and period.
func ParseQuarters(data []byte) ([]QuarterTransfer, []TransferRow, error) {
	grid, err := transferGrid(data)
	if err != nil {
		return nil, nil, err
	}
	if err := checkEntity(grid[0], TransferQuarters); err != nil {
		return nil, nil, err
	}
	cols := columns(grid[0], quarterSpecs)
	if cols["months"] < 0 || cols["country"] < 0 {
		return nil, nil, ErrTransferNoKeyColumn
	}

	var out []QuarterTransfer
	var bad []TransferRow
	for i, row := range grid[1:] {
		line := i + 2
		get := func(f string) string { return strings.TrimSpace(cell(row, cols[f])) }
		if get("months") == "" && get("country") == "" {
			continue
		}
		country := NormCountry(get("country"))
		key := get("months") + " " + country
		skip := func(reason string) {
			bad = append(bad, TransferRow{Line: line, Key: key, Action: ActionSkip, Reason: reason})
		}
		months, ok := monthList(get("months"))
		if !ok {
			skip("the months are not a list of YYYY-MM in order")
			continue
		}
		if !ValidCountry(country) {
			skip("not an ISO-2 country code")
			continue
		}
		t := QuarterTransfer{Line: line, Value: Quarter{
			ID: QuarterID(months, country), Country: country, Months: months,
		}}
		add := func(f string) { t.Fields = append(t.Fields, f) }
		if v, ok := number(get("total")); ok {
			if v <= 0 {
				skip("the sum is not above zero")
				continue
			}
			t.Value.Total = v
			add("total")
		}
		if v := strings.ToUpper(get("currency")); v != "" {
			if !KnownCurrency(v) {
				skip("unknown currency " + strconv.Quote(v))
				continue
			}
			t.Value.Currency = v
			add("currency")
		}
		if v, ok := number(get("cpv")); ok && v > 0 {
			t.Value.CPV = v
			add("cpv")
		}
		if v, ok := number(get("views")); ok && v > 0 {
			t.Value.Views = v
			add("views")
		}
		if v := get("note"); v != "" {
			t.Value.Note = v
			add("note")
		}
		at, given, err := transferDate(get("updatedAt"))
		if err != nil {
			skip("changed date: " + err.Error())
			continue
		}
		if given {
			t.Value.UpdatedAt = at
			add("updatedAt")
		}
		out = append(out, t)
	}
	return out, bad, nil
}

// monthList reads «2026-10 2026-11 2026-12»: ascending months, as many as a
// period may hold.
func monthList(raw string) ([]string, bool) {
	months := strings.FieldsFunc(raw, func(r rune) bool { return r == ' ' || r == ',' || r == ';' || r == ' ' })
	if len(months) == 0 || len(months) > maxPeriodMonths {
		return nil, false
	}
	for i, m := range months {
		if !ValidMonth(m) || (i > 0 && m <= months[i-1]) {
			return nil, false
		}
	}
	return months, true
}

// MergeQuarter applies a row onto a period budget, blanks skipped, and
// reports whether anything changed.
func MergeQuarter(dst *Quarter, src QuarterTransfer) bool {
	changed := false
	num := func(to *float64, v float64) {
		if *to != v {
			*to, changed = v, true
		}
	}
	text := func(to *string, v string) {
		if *to != v {
			*to, changed = v, true
		}
	}
	for _, f := range src.Fields {
		switch f {
		case "total":
			num(&dst.Total, src.Value.Total)
		case "cpv":
			num(&dst.CPV, src.Value.CPV)
		case "views":
			num(&dst.Views, src.Value.Views)
		case "currency":
			text(&dst.Currency, src.Value.Currency)
		case "note":
			text(&dst.Note, src.Value.Note)
		case "updatedAt":
			changed = setTime(&dst.UpdatedAt, src.Value.UpdatedAt) || changed
		}
	}
	return changed
}

var countryNoteSpecs = []headerSpec{
	{"month", []string{"місяць", "месяц", "month"}},
	{"country", []string{"країна", "страна", "country", "код"}},
	{"text", []string{"коментар", "комментар", "comment"}},
	{"updatedAt", []string{"змінено", "изменен", "updated"}},
}

// CountryNoteTransfer is one parsed comment.
type CountryNoteTransfer struct {
	Line   int
	Value  CountryNote
	Fields []string
}

// ParseCountryNotes reads the comments file. A row with no text says
// nothing and is passed over.
func ParseCountryNotes(data []byte) ([]CountryNoteTransfer, []TransferRow, error) {
	grid, err := transferGrid(data)
	if err != nil {
		return nil, nil, err
	}
	if err := checkEntity(grid[0], TransferCountryNotes); err != nil {
		return nil, nil, err
	}
	cols := columns(grid[0], countryNoteSpecs)
	if cols["month"] < 0 || cols["country"] < 0 {
		return nil, nil, ErrTransferNoKeyColumn
	}

	var out []CountryNoteTransfer
	var bad []TransferRow
	for i, row := range grid[1:] {
		line := i + 2
		get := func(f string) string { return strings.TrimSpace(cell(row, cols[f])) }
		text := get("text")
		if text == "" {
			continue
		}
		month, country := normMonth(get("month")), NormCountry(get("country"))
		skip := func(reason string) {
			bad = append(bad, TransferRow{Line: line, Key: month + " " + country, Action: ActionSkip, Reason: reason})
		}
		if !ValidMonth(month) {
			skip("the month is not YYYY-MM")
			continue
		}
		if !ValidCountry(country) {
			skip("not an ISO-2 country code")
			continue
		}
		at, given, err := transferDate(get("updatedAt"))
		if err != nil {
			skip("changed date: " + err.Error())
			continue
		}
		t := CountryNoteTransfer{Line: line, Fields: []string{"text"}, Value: CountryNote{
			ID: CountryNoteID(month, country), Month: month, Country: country, Text: text,
		}}
		if given {
			t.Value.UpdatedAt, t.Fields = at, append(t.Fields, "updatedAt")
		}
		out = append(out, t)
	}
	return out, bad, nil
}

// MergeCountryNote applies a row onto a comment and reports whether anything
// changed.
func MergeCountryNote(dst *CountryNote, src CountryNoteTransfer) bool {
	changed := dst.Text != src.Value.Text
	dst.Text = src.Value.Text
	if src.Value.UpdatedAt != nil {
		changed = setTime(&dst.UpdatedAt, src.Value.UpdatedAt) || changed
	}
	return changed
}

// setTime writes a moment and reports whether it is another one; Mongo keeps
// milliseconds, so anything finer is dropped before comparing.
func setTime(to **time.Time, v *time.Time) bool {
	at := v.Truncate(time.Millisecond)
	if *to != nil && (*to).Equal(at) {
		return false
	}
	*to = &at
	return true
}

// ---------- applying ----------

func (h *Handler) planQuarters(ctx context.Context, data []byte, apply bool) (TransferPlan, error) {
	rows, bad, err := ParseQuarters(data)
	if err != nil {
		return TransferPlan{}, err
	}
	existing, err := h.repo.ListQuarters(ctx)
	if err != nil {
		return TransferPlan{}, err
	}
	byID := map[string]Quarter{}
	for _, q := range existing {
		byID[q.ID] = q
	}

	var plan TransferPlan
	for _, r := range bad {
		plan.add(r)
	}
	now := time.Now().UTC()
	for _, row := range rows {
		q, found := byID[row.Value.ID]
		if !found {
			if row.Value.Total <= 0 {
				plan.add(TransferRow{Line: row.Line, Key: row.Value.ID, Action: ActionSkip, Reason: "a new period budget needs its sum"})
				continue
			}
			q = Quarter{ID: row.Value.ID, Country: row.Value.Country, Months: row.Value.Months, Currency: "UAH"}
		}
		changed := MergeQuarter(&q, row)
		plan.add(transferDecision(row.Line, q.ID, row.Fields, found, changed))
		byID[q.ID] = q
		if !apply || (found && !changed) {
			continue
		}
		if row.Value.UpdatedAt == nil {
			q.UpdatedAt = &now
		}
		q.UpdatedBy = "mvp-transfer"
		if err := h.repo.SaveQuarter(ctx, q); err != nil {
			return plan, err
		}
		plan.Applied++
	}
	return plan, nil
}

func (h *Handler) planCountryNotes(ctx context.Context, data []byte, apply bool) (TransferPlan, error) {
	rows, bad, err := ParseCountryNotes(data)
	if err != nil {
		return TransferPlan{}, err
	}
	existing, err := h.repo.ListCountryNotes(ctx, nil)
	if err != nil {
		return TransferPlan{}, err
	}
	byID := map[string]CountryNote{}
	for _, n := range existing {
		byID[n.ID] = n
	}

	var plan TransferPlan
	for _, r := range bad {
		plan.add(r)
	}
	now := time.Now().UTC()
	for _, row := range rows {
		n, found := byID[row.Value.ID]
		if !found {
			n = CountryNote{ID: row.Value.ID, Month: row.Value.Month, Country: row.Value.Country}
		}
		changed := MergeCountryNote(&n, row)
		plan.add(transferDecision(row.Line, n.Month+" "+n.Country, row.Fields, found, changed))
		byID[n.ID] = n
		if !apply || (found && !changed) {
			continue
		}
		if row.Value.UpdatedAt == nil {
			n.UpdatedAt = &now
		}
		n.UpdatedBy = "mvp-transfer"
		if err := h.repo.SaveCountryNote(ctx, n); err != nil {
			return plan, err
		}
		plan.Applied++
	}
	return plan, nil
}

// transferDecision is a row's line in the preview.
func transferDecision(line int, key string, fields []string, found, changed bool) TransferRow {
	switch {
	case !found:
		return TransferRow{Line: line, Key: key, Action: ActionCreate, Fields: fields}
	case changed:
		return TransferRow{Line: line, Key: key, Action: ActionUpdate, Fields: fields}
	}
	return TransferRow{Line: line, Key: key, Action: ActionUnchanged}
}
