package influence

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
)

func TestConvertCurrency(t *testing.T) {
	s := RulesSettings{Base: "EUR", Rates: map[string]float64{"EUR": 50, "USD": 40}}
	ptr := func(x float64) *float64 { return &x }
	for _, tc := range []struct {
		name     string
		amount   *float64
		from, to string
		want     *float64
	}{
		{"missing", nil, "USD", "EUR", nil}, {"invalid", ptr(math.NaN()), "", "", nil}, {"zero", ptr(0), "USD", "EUR", ptr(0)}, {"default target", ptr(100), "USD", "", ptr(80)}, {"through hryvnia", ptr(-2.5), "EUR", "UAH", ptr(-125)}, {"UAH fallback", ptr(25), "UAH", "EUR", ptr(0.5)}, {"missing source", ptr(3), "", "EUR", ptr(3)}, {"same unknown", ptr(3), "AAA", "AAA", ptr(3)}, {"unknown rate", ptr(3), "AAA", "EUR", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ConvertCurrency(tc.amount, tc.from, tc.to, s)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("converted %v; want %v", got, tc.want)
			}
		})
	}
}

func TestSettingsTransferMerge(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cells map[string]string
		valid bool
	}{
		{"partial", map[string]string{"evalDays": "30", "rate.EUR": "51,10", "rate.USD": "", "base": ""}, true},
		{"empty", map[string]string{"evalDays": "", "ratesDate": ""}, true}, {"zero", map[string]string{"startDays": "0"}, true}, {"array", map[string]string{"snapDays": "[1,2,7]"}, true},
		{"out of range", map[string]string{"evalDays": "2"}, false}, {"unexpected", map[string]string{"focus": "[]"}, false}, {"base", map[string]string{"base": "XXX"}, false}, {"bad date", map[string]string{"ratesDate": "bad"}, false}, {"bad rate", map[string]string{"rate.UAH": "2"}, false}, {"bad day range", map[string]string{"reportDays": "[17,14]"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := DefaultRulesSettings()
			p, err := parseSettingsRow(tc.cells)
			if err != nil {
				t.Fatal(err)
			}
			next, err := applySettings(s, p)
			if (err == nil) != tc.valid {
				t.Fatalf("error %v", err)
			}
			if tc.valid {
				again, err := applySettings(next, p)
				if err != nil || !reflect.DeepEqual(again, next) {
					t.Fatal("not idempotent")
				}
			}
			if tc.name == "partial" && (next.EvalDays != 30 || next.Rates["EUR"] != 51.1 || next.Rates["USD"] != s.Rates["USD"] || next.Base != "UAH" || s.Rates["EUR"] != 50.5766) {
				t.Fatal(next)
			}
		})
	}
}
func TestExampleTransferMerge(t *testing.T) {
	old := styleExample{ID: "sx1", URL: "https://instagram.com/p/a", Note: "light", By: "author"}
	for _, tc := range []struct {
		link, note, want string
		valid            bool
	}{
		{"", "", "light", true}, {"", "new", "new", true}, {"javascript://alert", "bad", "", false}, {"tiktok.com/@a", "", "light", true},
	} {
		next, err := mergeExample(old, map[string]string{"ID прикладу": old.ID, "Посилання": tc.link, "Коментар": tc.note})
		if (err == nil) != tc.valid {
			t.Fatal(err)
		}
		if tc.valid && (next.Note != tc.want || next.By != old.By || (tc.link == "" && next.URL != old.URL)) {
			t.Fatal(next)
		}
	}
}

// Exercise the HTTP client without depending on an available localhost port.
type nbuTestTransport http.HandlerFunc

func (h nbuTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	h(w, req)
	return w.Result(), nil
}

func TestNBURates(t *testing.T) {
	day, _ := time.Parse(time.DateOnly, "2026-12-11")
	for _, scenario := range []string{"success", "previous effective date", "incomplete", "bad date", "zero rate", "malformed", "unavailable"} {
		t.Run(scenario, func(t *testing.T) {
			transport := nbuTestTransport(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("date") != "20261211" || !r.URL.Query().Has("json") {
					t.Error(r.URL)
				}
				if scenario == "unavailable" {
					w.WriteHeader(503)
					return
				}
				if scenario == "malformed" {
					_, _ = w.Write([]byte("{"))
					return
				}
				var rows []map[string]any
				for code, value := range DefaultRulesSettings().Rates {
					if code == "UAH" || (code == "USD" && scenario == "incomplete") {
						continue
					}
					date := "11.12.2026"
					if scenario == "previous effective date" {
						date = "10.12.2026"
					}
					if code == "EUR" && scenario == "bad date" {
						date = "10.12.2026"
					}
					if code == "EUR" && scenario == "zero rate" {
						value = 0
					}
					rows = append(rows, map[string]any{"cc": code, "rate": value, "exchangedate": date})
				}
				_ = json.NewEncoder(w).Encode(rows)
			})
			client := &http.Client{Transport: transport, Timeout: time.Second}
			patch, err := fetchNBURates(context.Background(), client, "https://nbu.test/exchange", day)
			if scenario != "success" && scenario != "previous effective date" {
				if err == nil || patch != nil {
					t.Fatal("failed response produced a patch")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			s, err := applySettings(DefaultRulesSettings(), patch)
			wantDate := "2026-12-11"
			if scenario == "previous effective date" {
				wantDate = "2026-12-10"
			}
			if err != nil || s.RatesDate != wantDate || s.Rates["EUR"] != 50.5766 {
				t.Fatal(s, err)
			}
		})
	}
}

func TestRulesRoutesNeedSection(t *testing.T) {
	svc := sections.NewService(nil, nil)
	router := chi.NewRouter()
	router.Use(sections.Require(svc, sections.Influence))
	NewHandler(nil, nil).RulesRoutes(router)
	for _, tc := range []struct{ method, path string }{{"GET", "/influence/rules"}, {"GET", "/influence/rules/history"}, {"PATCH", "/influence/rules/settings"}, {"POST", "/influence/rules/examples"}, {"DELETE", "/influence/rules/examples/sx"}} {
		for _, role := range []string{"admin", "employee"} {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req = req.WithContext(httpx.WithClaims(req.Context(), &httpx.Claims{UserID: "outside", SystemRole: role}))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != 403 {
				t.Fatalf("%s %s: %d", role, tc.path, w.Code)
			}
		}
	}
}
