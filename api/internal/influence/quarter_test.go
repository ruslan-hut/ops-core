package influence

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

var q4 = []string{"2026-10", "2026-11", "2026-12"}

// The expected rows are the pult's saveQuarter worked by hand:
// per = round(total / n), cpv to three decimals, reach = round(per / cpv)
// with the unrounded cpv.
func TestQuarterMonthShare(t *testing.T) {
	tests := []struct {
		name string
		q    Quarter
		want PlanRow
	}{
		{"even split, price given", Quarter{Months: q4, Total: 32000, CPV: 0.14}, PlanRow{Budget: 10667, CPV: 0.14, Reach: 76193}},
		{"the remainder is not spread", Quarter{Months: q4, Total: 100}, PlanRow{Budget: 33}},
		{"half rounds up", Quarter{Months: q4[:2], Total: 25}, PlanRow{Budget: 13}},
		{"price from the period's views", Quarter{Months: q4, Total: 30000, Views: 210000}, PlanRow{Budget: 10000, CPV: 0.143, Reach: 70000}},
		{"a price wins over the views", Quarter{Months: q4, Total: 30000, CPV: 0.2, Views: 210000}, PlanRow{Budget: 10000, CPV: 0.2, Reach: 50000}},
		{"no target leaves price and views", Quarter{Months: q4, Total: 30000}, PlanRow{Budget: 10000}},
		{"one month", Quarter{Months: q4[:1], Total: 999.5}, PlanRow{Budget: 1000}},
		{"no months", Quarter{Total: 10}, PlanRow{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.q.MonthShare(); got != tt.want {
				t.Errorf("share = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMonthsBetween(t *testing.T) {
	tests := []struct {
		from, to string
		want     []string
	}{
		{"2026-10", "2026-12", q4},
		{"2026-12", "2027-01", []string{"2026-12", "2027-01"}},
		{"2026-10", "2026-10", q4[:1]},
		{"2026-12", "2026-10", nil},
		{"2026-13", "2027-01", nil},
		{"2026-10", "", nil},
	}
	for _, tt := range tests {
		if got := MonthsBetween(tt.from, tt.to); !slices.Equal(got, tt.want) {
			t.Errorf("%s…%s = %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}
	if got := MonthsBetween("2026-01", "2027-06"); len(got) != 12 || got[11] != "2026-12" {
		t.Errorf("a long period = %v, want its first twelve months", got)
	}
}

func TestQuarterRequest(t *testing.T) {
	ok := quarterReq{Country: "pl", From: "2026-10", To: "2026-12", Total: 32000, CPV: -1, Note: " meeting "}
	tests := []struct {
		name string
		edit func(*quarterReq)
		code string
	}{
		{"valid", func(*quarterReq) {}, ""},
		{"no country", func(r *quarterReq) { r.Country = "" }, "invalid_country"},
		{"no sum", func(r *quarterReq) { r.Total = 0 }, "invalid_total"},
		{"bad month", func(r *quarterReq) { r.To = "2026" }, "invalid_month"},
		{"backwards", func(r *quarterReq) { r.To = "2026-09" }, "invalid_period"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := ok
			tt.edit(&req)
			q, code, _ := req.quarter()
			if code != tt.code {
				t.Fatalf("code = %q, want %q", code, tt.code)
			}
			if code == "" && (q.ID != "2026-10-2026-12-PL" || q.Currency != "UAH" || q.CPV != 0 || q.Note != "meeting") {
				t.Errorf("quarter = %+v", q)
			}
		})
	}
}

// A refused request never reaches the store: the repo here is nil.
func TestGoalRoutesRefuse(t *testing.T) {
	srv := goalsRouter(NewHandler(nil, nil))
	tests := []struct{ method, path, body, code string }{
		{http.MethodPost, "/influence/quarters", `{"country":"PL","from":"2026-10","to":"2026-12"}`, "invalid_total"},
		{http.MethodGet, "/influence/country-notes?month=2026-Q5", "", "invalid_month"},
		{http.MethodPut, "/influence/country-notes/2026/PL", `{"text":"x"}`, "invalid_month"},
		{http.MethodPut, "/influence/country-notes/2026-10/POL", `{"text":"x"}`, "invalid_country"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body)))
			if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), tt.code) {
				t.Errorf("%d %s, want 422 %s", w.Code, w.Body, tt.code)
			}
		})
	}
}

func goalsRouter(h *Handler) http.Handler {
	r := chi.NewRouter()
	r.Get("/influence/quarters", h.Quarters)
	r.Post("/influence/quarters", h.SaveQuarter)
	r.Get("/influence/country-notes", h.CountryNotes)
	r.Put("/influence/country-notes/{month}/{country}", h.SaveCountryNote)
	r.Put("/influence/plans/{month}", h.SavePlan)
	return r
}

// The files as the pult's export writes them.
const (
	quartersCSV = "Місяці,Країна,Сума на період,Валюта,Ціль ціни перегляду,Перегляди на весь період,Нотатка,Змінено\r\n" +
		"2026-10 2026-11 2026-12,PL,32000,UAH,0.145,,\"зустріч, 25.10\",2026-10-25T09:10:11.123Z\r\n"
	countryNotesCSV = "Місяць,Країна,Коментар команди,Змінено\r\n" +
		"2026-10,PL,\"перший рядок\nдругий, з комою\",2026-10-25T09:10:11.123Z\r\n"
)

func TestParseAndMergeQuarters(t *testing.T) {
	rows, bad, err := ParseQuarters([]byte(quartersCSV))
	if err != nil || len(bad) != 0 || len(rows) != 1 {
		t.Fatalf("rows %d, bad %+v, err %v", len(rows), bad, err)
	}
	var q Quarter
	if !MergeQuarter(&q, rows[0]) {
		t.Error("the first merge changed nothing")
	}
	if q.Total != 32000 || q.CPV != 0.145 || q.Views != 0 || q.Note != "зустріч, 25.10" || q.UpdatedAt == nil {
		t.Errorf("merged = %+v", q)
	}
	if MergeQuarter(&q, rows[0]) {
		t.Error("the same row changed it twice")
	}

	blank := "Місяці,Країна,Сума на період,Ціль ціни перегляду,Нотатка\n2026-10 2026-11 2026-12,PL,,,\n"
	rows, _, err = ParseQuarters([]byte(blank))
	if err != nil || len(rows) != 1 {
		t.Fatalf("blank file: %d rows, %v", len(rows), err)
	}
	if MergeQuarter(&q, rows[0]) || q.Total != 32000 || q.Note == "" {
		t.Errorf("a blank cell cleared something: %+v", q)
	}
}

func TestParseQuartersSkipsBadRows(t *testing.T) {
	csv := "Місяці,Країна,Сума на період,Валюта\n" +
		"2026-10 2026-09,PL,10,\n" + // out of order
		"жовтень,PL,10,\n" +
		"2026-10,POL,10,\n" +
		"2026-10,PL,0,\n" +
		"2026-10,PL,10,RUB\n" +
		",,,\n" +
		"2026-10,PL,10,\n"
	rows, bad, err := ParseQuarters([]byte(csv))
	if err != nil || len(rows) != 1 || len(bad) != 5 {
		t.Fatalf("rows %d, bad %d, err %v", len(rows), len(bad), err)
	}
}

func TestParseAndMergeCountryNotes(t *testing.T) {
	rows, bad, err := ParseCountryNotes([]byte(countryNotesCSV + "2026-11,PL,,\r\n2026-11,POL,x,\r\n"))
	if err != nil || len(rows) != 1 || len(bad) != 1 {
		t.Fatalf("rows %d, bad %+v, err %v", len(rows), bad, err)
	}
	var n CountryNote
	if !MergeCountryNote(&n, rows[0]) || n.Text != "перший рядок\nдругий, з комою" || n.UpdatedAt == nil {
		t.Errorf("merged = %+v", n)
	}
	if MergeCountryNote(&n, rows[0]) {
		t.Error("the same row changed it twice")
	}
}

// Each file is known by its header, against the older four and each other.
func TestGoalFilesAreToldApart(t *testing.T) {
	var wrong *WrongEntityError
	for _, e := range []TransferEntity{TransferBloggers, TransferCountries, TransferPlans, TransferAds} {
		if _, err := parseAs(e, []byte(quartersCSV)); !errors.As(err, &wrong) || wrong.LooksLike != TransferQuarters {
			t.Errorf("quarters as %s: %v", e, err)
		}
		if _, err := parseAs(e, []byte(countryNotesCSV)); !errors.As(err, &wrong) || wrong.LooksLike != TransferCountryNotes {
			t.Errorf("comments as %s: %v", e, err)
		}
		if _, _, err := ParseQuarters([]byte(exportFiles[e])); !errors.As(err, &wrong) || wrong.LooksLike != e {
			t.Errorf("%s as quarters: %v", e, err)
		}
		if _, _, err := ParseCountryNotes([]byte(exportFiles[e])); !errors.As(err, &wrong) || wrong.LooksLike != e {
			t.Errorf("%s as comments: %v", e, err)
		}
	}
	if _, _, err := ParseQuarters([]byte(countryNotesCSV)); !errors.As(err, &wrong) {
		t.Errorf("comments as quarters: %v", err)
	}
	if _, _, err := ParseCountryNotes([]byte(quartersCSV)); !errors.As(err, &wrong) {
		t.Errorf("quarters as comments: %v", err)
	}
}
