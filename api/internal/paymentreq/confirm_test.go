package paymentreq

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func fieldsOf(errs []FieldError) map[string]bool {
	out := map[string]bool{}
	for _, e := range errs {
		out[e.Field] = true
	}
	return out
}

func TestUnconfirmed(t *testing.T) {
	counterparty := func() DraftFields {
		return DraftFields{FromDocument: true, Operation: OperationSupplier, AnalyticsType: AnalyticsCounterparty,
			Analytics: &Pick{Ref: "a", Name: "Ромашка", Code: codeA}, PayMethod: PayAccount,
			Account: &Pick{Ref: "acc", Name: ibanA}, Amount: "1000.50"}
	}
	all := Confirmed{Amount: "1000.5", IBAN: ibanA, Code: codeA}
	tests := []struct {
		name string
		f    func() DraftFields
		c    *Confirmed
		want []string
	}{
		{"typed by hand needs nothing", func() DraftFields { f := counterparty(); f.FromDocument = false; return f }, nil, nil},
		{"nothing confirmed", counterparty, nil, []string{"confirm.amount", "confirm.iban", "confirm.code"}},
		{"all confirmed", counterparty, &all, nil},
		{"1000.50 is 1000.5", counterparty, &Confirmed{Amount: "1000.50", IBAN: "ua21 3223 1300 0002 6007 2335 6600 1", Code: "1436 0570"}, nil},
		{"amount changed after", func() DraftFields { f := counterparty(); f.Amount = "1000.60"; return f }, &all, []string{"confirm.amount"}},
		{"another account picked after", func() DraftFields { f := counterparty(); f.Account = &Pick{Ref: "b", Name: ibanB}; return f }, &all, []string{"confirm.iban"}},
		{"cash: no IBAN to confirm", func() DraftFields { f := counterparty(); f.PayMethod, f.Account = PayCash, nil; return f },
			&Confirmed{Amount: "1000.5", Code: codeA}, nil},
		{"cost article: the document's code", func() DraftFields {
			return DraftFields{FromDocument: true, Operation: OperationExpense, AnalyticsType: AnalyticsCostArticle,
				Analytics: &Pick{Ref: "art"}, PayMethod: PayCash, Amount: "5", Document: &DocumentRef{RecipientCode: "31316718"}}
		}, &Confirmed{Amount: "5"}, []string{"confirm.code"}},
		{"cost article without a code", func() DraftFields {
			return DraftFields{FromDocument: true, Operation: OperationExpense, AnalyticsType: AnalyticsCostArticle,
				Analytics: &Pick{Ref: "art"}, PayMethod: PayCash, Amount: "5"}
		}, &Confirmed{Amount: "5"}, nil},
		{"new supplier", func() DraftFields {
			return DraftFields{FromDocument: true, Operation: OperationSupplier, PayMethod: PayAccount, Amount: "7",
				NewSupplier: &NewSupplier{Name: "Лютик", Code: "43968079", IBAN: ibanB}}
		}, &Confirmed{Amount: "7", IBAN: ibanB}, []string{"confirm.code"}},
		{"typed account", func() DraftFields {
			f := counterparty()
			f.Account, f.NewAccount = nil, ibanB
			return f
		}, &all, []string{"confirm.iban"}},
		{"no amount yet", func() DraftFields { f := counterparty(); f.Amount = ""; return f }, &all, []string{"confirm.amount"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.f()
			f.Confirmed = tc.c
			f.Normalize()
			got := fieldsOf(f.unconfirmed())
			if len(got) != len(tc.want) {
				t.Fatalf("unconfirmed %v, want %v", got, tc.want)
			}
			for _, w := range tc.want {
				if !got[w] {
					t.Errorf("missing %s in %v", w, got)
				}
			}
		})
	}
	t.Run("Check carries it", func(t *testing.T) {
		f := counterparty()
		f.Cash = &Pick{Ref: "cash"}
		f.Normalize()
		if errs := fieldsOf(f.Check()); !errs["confirm.amount"] || len(errs) != 3 {
			t.Errorf("check %v", errs)
		}
	})
}

func TestDispute(t *testing.T) {
	base := func() *fake1C {
		return &fake1C{
			counterparties: []counterpartyRow{{Ref: "a", Name: "Ромашка", EDRPOU: codeA}, {Ref: "b", Name: "Плюс", EDRPOU: "31316718"}},
			accounts:       map[string][]string{ibanA: {"a"}},
		}
	}
	tests := []struct {
		name  string
		f     DraftFields
		want  string
		no1C  bool
		down  bool
		fails bool
	}{
		{"counterparty and its account: no 1C call", DraftFields{Analytics: &Pick{Ref: "a"}, Account: &Pick{Ref: "acc"}}, "", true, false, false},
		{"new supplier, code of one and IBAN of another", DraftFields{NewSupplier: &NewSupplier{Code: "31316718", IBAN: ibanA}}, DisputeSupplier, false, false, false},
		{"new supplier, nothing in 1C", DraftFields{NewSupplier: &NewSupplier{Code: "43968079", IBAN: ibanB, Name: "Лютик"}}, "", false, false, false},
		{"typed account of another", DraftFields{Analytics: &Pick{Ref: "b"}, NewAccount: ibanA}, DisputeIBAN, false, false, false},
		{"typed account of its own", DraftFields{Analytics: &Pick{Ref: "a"}, NewAccount: ibanA}, "", false, false, false},
		{"1C down: no answer, no send", DraftFields{NewSupplier: &NewSupplier{Code: codeA}}, "", false, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := base()
			if tc.down {
				f.err = unavailable(ReasonUnreachable, errors.New("x"))
			}
			got, err := dispute(context.Background(), f, "emp", tc.f)
			if (err != nil) != tc.fails || got != tc.want {
				t.Fatalf("dispute %q, %v", got, err)
			}
			if tc.no1C != (f.calls == 0) {
				t.Errorf("1C calls %d", f.calls)
			}
		})
	}
}

// sendStore holds one draft and fails the test if a refused draft is queued.
type sendStore struct {
	draftStore
	d      Draft
	queued bool
}

func (s *sendStore) Get(context.Context, string) (Draft, error) { return s.d, nil }
func (s *sendStore) Queue(context.Context, string, string) (Draft, error) {
	s.queued = true
	return s.d, errors.New("stop here")
}

type formOneC struct{ *fake1C }

func (formOneC) Enabled() bool { return true }
func (formOneC) Context(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

func TestSendRefusesADispute(t *testing.T) {
	ready := DraftFields{Cash: &Pick{Ref: "cash"}, Operation: OperationSupplier, PayMethod: PayAccount, Amount: "10",
		NewSupplier: &NewSupplier{Type: &Pick{Ref: "t"}, Kind: &Pick{Ref: "k"}, Name: "Х", Code: "31316718", IBAN: ibanA}}
	ready.Normalize()
	route := func(store *sendStore) http.Handler {
		f := &fake1C{
			counterparties: []counterpartyRow{{Ref: "a", EDRPOU: codeA}, {Ref: "b", EDRPOU: "31316718"}},
			accounts:       map[string][]string{ibanA: {"a"}},
		}
		h := NewDraftHandler(store, fixedViewer{v: Viewer{EmployeeRef: "me", Granted: true}}, formOneC{f}, nil, nil)
		r := chi.NewRouter()
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				next.ServeHTTP(w, req.WithContext(httpx.WithClaims(req.Context(), &httpx.Claims{UserID: "u"})))
			})
		})
		r.Post("/d/{id}/send", h.SendDraft)
		return r
	}
	store := &sendStore{d: Draft{ID: "d1", AuthorID: "u", Status: DraftEditing, DraftFields: ready, UpdatedAt: time.Now()}}
	rec, out := call(t, route(store), http.MethodPost, "/d/d1/send", "")
	if rec.Code != http.StatusUnprocessableEntity || out["code"] != "finance_review" || store.queued {
		t.Fatalf("%d %v queued=%v", rec.Code, out, store.queued)
	}

	unconfirmed := ready
	unconfirmed.FromDocument = true
	store = &sendStore{d: Draft{ID: "d1", AuthorID: "u", Status: DraftEditing, DraftFields: unconfirmed}}
	rec, out = call(t, route(store), http.MethodPost, "/d/d1/send", "")
	if rec.Code != http.StatusBadRequest || out["code"] != "invalid" || store.queued {
		t.Fatalf("unconfirmed: %d %v", rec.Code, out)
	}
}

func TestDraftRepoKeepsFromDocument(t *testing.T) {
	_, db := testRepo(t)
	r := NewDraftRepo(db)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := r.Insert(ctx, Draft{ID: "d1", AuthorID: "u1", Status: DraftEditing, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	// The client leaves the flag out; the parse sets it on the server.
	if err := r.SaveParse(ctx, "d1", ParseResult{Method: "qr", Methods: []string{"qr"}}); err != nil {
		t.Fatal(err)
	}
	got, err := r.SaveFields(ctx, "d1", DraftFields{Amount: "5", Confirmed: &Confirmed{Amount: "5"}})
	if err != nil || !got.FromDocument || got.Confirmed == nil || got.Confirmed.Amount != "5" {
		t.Fatalf("saved %+v, %v", got, err)
	}
	got, err = r.SaveFields(ctx, "d1", DraftFields{Amount: "6"})
	if err != nil || !got.FromDocument || got.Confirmed != nil {
		t.Fatalf("a later save must keep the mark and drop the confirmation: %+v, %v", got, err)
	}
}

func TestDraftRepoKeepsTheParseUntilAFileGoes(t *testing.T) {
	_, db := testRepo(t)
	r := NewDraftRepo(db)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := r.Insert(ctx, Draft{ID: "d1", AuthorID: "u1", Status: DraftEditing, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	res := ParseResult{Method: "model", Methods: []string{"text", "model"},
		Amount: &ParsedField{Value: "1700.00", Source: "model"}, IBAN: &ParsedField{Value: "UA21", Source: "text", Check: CheckFailed}}
	if err := r.SaveParse(ctx, "d1", res); err != nil {
		t.Fatal(err)
	}
	// A save carries the form's note and leaves the reading alone.
	if _, err := r.SaveFields(ctx, "d1", DraftFields{Amount: "1700.00", ParseNote: "newSupplier"}); err != nil {
		t.Fatal(err)
	}
	got, err := r.Get(ctx, "d1")
	if err != nil || got.Parse == nil || got.Parse.Amount == nil || got.Parse.Amount.Value != "1700.00" ||
		got.Parse.IBAN == nil || got.Parse.IBAN.Check != CheckFailed || got.ParseNote != "newSupplier" {
		t.Fatalf("reopened %+v, %v", got, err)
	}
	if err := r.ClearParse(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	got, err = r.Get(ctx, "d1")
	if err != nil || got.Parse != nil || got.ParseNote != "" || !got.FromDocument || got.Amount != "1700.00" {
		t.Fatalf("after a file went: %+v, %v", got, err)
	}
}
