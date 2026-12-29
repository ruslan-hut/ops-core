package paymentreq

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Values that must appear in the details response and nowhere else.
const (
	testIBAN = "UA000000000000000000000000000"
	testBank = "Bank-of-test"
	testCard = "4000000000000002"
)

type fakeStore struct {
	rows    map[string]Request
	cardErr error
	filter  ListFilter
}

func (f *fakeStore) VisibleApplicants(_ context.Context, v Viewer) ([]string, error) {
	out := []string{}
	for _, q := range f.rows {
		if v.CanView(q) && !slices.Contains(out, q.ApplicantRef) {
			out = append(out, q.ApplicantRef)
		}
	}
	return out, nil
}

func (f *fakeStore) VisibleStatuses(_ context.Context, v Viewer) ([]string, error) {
	out := []string{}
	for _, q := range f.rows {
		if v.CanView(q) && !slices.Contains(out, q.Status) {
			out = append(out, q.Status)
		}
	}
	return out, nil
}

func (f *fakeStore) VisibleCashDesks(_ context.Context, v Viewer) ([]CashDesk, error) {
	out := []CashDesk{}
	for _, q := range f.rows {
		if c := (CashDesk{Ref: q.CashRef, Name: q.Cash}); v.CanView(q) && q.CashRef != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeStore) ListVisible(_ context.Context, v Viewer, filter ListFilter, _, _ int64) ([]Request, int64, error) {
	f.filter = filter
	out := []Request{}
	for _, q := range f.rows {
		if filter.Refs != nil && !slices.Contains(filter.Refs, q.Ref) {
			continue
		}
		if v.CanView(q) {
			// The repo's projection drops the details from list rows.
			q.Account, q.BankName, q.CardEnc = "", "", ""
			out = append(out, q)
		}
	}
	return out, int64(len(out)), nil
}

func (f *fakeStore) Get(_ context.Context, ref string) (Request, error) {
	q, ok := f.rows[ref]
	if !ok {
		return Request{}, ErrNotFound
	}
	return q, nil
}

func (f *fakeStore) CardNumber(context.Context, string) (string, error) {
	return testCard, f.cardErr
}

type fixedViewer struct {
	v   Viewer
	err error
}

func (f fixedViewer) ViewerFor(context.Context, *httpx.Claims) (Viewer, error) { return f.v, f.err }

type fakePeople struct{ err error }

func (f fakePeople) FindManyByOneCRef(_ context.Context, refs []string) ([]auth.User, error) {
	out := make([]auth.User, 0, len(refs))
	for _, ref := range refs {
		out = append(out, auth.User{OneCRef: ref, Name: "name of " + ref})
	}
	return out, f.err
}

type fakeUnits struct{}

func (fakeUnits) UnitName(id string) string { return "unit " + id }

func sectionRouter(v Viewer, store *fakeStore, people peopleLookup) http.Handler {
	h := NewHandler(store, fixedViewer{v: v}, people, fakeUnits{})
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			c := &httpx.Claims{UserID: "u", Email: "viewer@x"}
			next.ServeHTTP(w, req.WithContext(httpx.WithClaims(req.Context(), c)))
		})
	})
	r.Get("/payment-requests", h.List)
	r.Get("/payment-requests/applicants", h.Applicants)
	r.Get("/payment-requests/filter-options", h.FilterOptions)
	r.Get("/payment-requests/{ref}", h.Get)
	r.Get("/payment-requests/{ref}/payment-details", h.PaymentDetails)
	return r
}

func sectionStore() *fakeStore {
	return &fakeStore{rows: map[string]Request{
		"r1": {
			Ref: "r1", Number: "N-1", Status: "Подготовка", Active: true,
			ApplicantRef: "author", ApproverRef: "deputy", UnitRef: "u1",
			Account: testIBAN, BankName: testBank, CardEnc: "v1:sealed",
		},
		"r2": {Ref: "r2", Number: "N-2", Active: true, ApplicantRef: "other", UnitRef: "u2"},
	}}
}

func assertNoDetails(t *testing.T, body string) {
	t.Helper()
	for _, leak := range []string{testIBAN, testBank, testCard, "v1:sealed"} {
		if strings.Contains(body, leak) {
			t.Errorf("response exposes %q: %s", leak, body)
		}
	}
}

func TestListNeedsTheSection(t *testing.T) {
	rec, _ := call(t, sectionRouter(Viewer{EmployeeRef: "stranger"}, sectionStore(), fakePeople{}), http.MethodGet, "/payment-requests", "")
	if rec.Code != http.StatusForbidden {
		t.Errorf("status %d", rec.Code)
	}
}

func TestListShowsOnlyWhatTheViewerMaySee(t *testing.T) {
	router := sectionRouter(Viewer{EmployeeRef: "author", Granted: true}, sectionStore(), fakePeople{})
	rec, out := call(t, router, http.MethodGet, "/payment-requests", "")
	if rec.Code != http.StatusOK || out["total"] != float64(1) {
		t.Fatalf("%d %v", rec.Code, out)
	}
	first := out["rows"].([]any)[0].(map[string]any)
	if first["ref"] != "r1" || first["applicantName"] != "name of author" ||
		first["unitName"] != "unit u1" || first["approverName"] != "name of deputy" {
		t.Errorf("row: %v", first)
	}
	assertNoDetails(t, rec.Body.String())
}

func TestListReadsTheFilter(t *testing.T) {
	day := func(s string) time.Time {
		d, _ := time.Parse(dateLayout, s)
		return d
	}
	cases := []struct {
		name  string
		query string
		code  int
		want  ListFilter
	}{
		{"none", "", http.StatusOK, ListFilter{}},
		{"period includes the last day", "?from=2026-11-01&to=2026-11-10", http.StatusOK,
			ListFilter{From: day("2026-11-01"), To: day("2026-11-11")}},
		{"one day", "?from=2026-11-10&to=2026-11-10", http.StatusOK,
			ListFilter{From: day("2026-11-10"), To: day("2026-11-11")}},
		{"open start", "?to=2026-11-10", http.StatusOK, ListFilter{To: day("2026-11-11")}},
		{"applicant and recipient trimmed", "?applicant=+author+&recipient=%20%D0%A2%D0%9E%D0%92%20", http.StatusOK,
			ListFilter{ApplicantRef: "author", Recipient: "ТОВ"}},
		{"cash desk and status trimmed", "?cash=+c1+&status=%20s%20", http.StatusOK, ListFilter{CashRef: "c1", Status: "s"}},
		{"deleted shown on request", "?deleted=1", http.StatusOK, ListFilter{WithDeleted: true}},
		{"bad date", "?from=10.11.2026", http.StatusBadRequest, ListFilter{}},
		{"reversed period", "?from=2026-11-10&to=2026-11-01", http.StatusBadRequest, ListFilter{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := sectionStore()
			router := sectionRouter(Viewer{EmployeeRef: "author", Granted: true}, store, fakePeople{})
			rec, _ := call(t, router, http.MethodGet, "/payment-requests"+tc.query, "")
			if rec.Code != tc.code {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			if tc.code == http.StatusOK && !reflect.DeepEqual(store.filter, tc.want) {
				t.Errorf("filter %+v, want %+v", store.filter, tc.want)
			}
		})
	}
}

type fakeRemarks struct {
	refs   []string
	manual []string
	flow   Flow
	events []Event
}

func (f fakeRemarks) Get(context.Context, string) (Flow, error)        { return f.flow, nil }
func (f fakeRemarks) History(context.Context, string) ([]Event, error) { return f.events, nil }
func (f fakeRemarks) RemarkRefs(context.Context) ([]string, error)     { return f.refs, nil }
func (f fakeRemarks) WithRemarks(_ context.Context, refs []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, r := range refs {
		out[r] = slices.Contains(f.refs, r)
	}
	return out, nil
}

func (f fakeRemarks) WithManual(_ context.Context, refs []string) (map[string]bool, error) {
	return fakeRemarks{refs: f.manual}.WithRemarks(context.Background(), refs)
}

func TestListMarksAndFiltersRemarks(t *testing.T) {
	store := sectionStore()
	h := NewHandler(store, fixedViewer{v: Viewer{ViewAll: true}}, fakePeople{}, fakeUnits{}).
		WithHistory(fakeRemarks{refs: []string{"r1"}, manual: []string{"r2"}, flow: Flow{Remarks: []Remark{
			{Field: FieldIBAN, Request: testIBAN, Document: "UA213052990000026001000000001"},
			{Field: FieldSender, Request: "UA053220010000026001700000177", Code: "no_iban"},
		}}, events: []Event{
			{Kind: EventCheck, Remarks: []Remark{{Field: FieldSender, Code: SenderNoAccess}}},
			{Kind: EventCheck, Remarks: []Remark{{Field: FieldSender, Code: SenderNoAccess}},
				Discrepancies: []Discrepancy{{Field: FieldAmount, Request: "1", Document: "2"}}},
			{Kind: EventCheck, Remarks: []Remark{{Field: FieldSender, Code: "no_iban"}}},
		}})
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(httpx.WithClaims(req.Context(), &httpx.Claims{UserID: "u"})))
		})
	})
	r.Get("/payment-requests", h.List)
	r.Get("/payment-requests/{ref}/history", h.History)

	rec, out := call(t, r, http.MethodGet, "/payment-requests", "")
	if rec.Code != http.StatusOK || out["total"] != float64(2) {
		t.Fatalf("%d %v", rec.Code, out)
	}
	for _, row := range out["rows"].([]any) {
		m := row.(map[string]any)
		if (m["remarks"] == true) != (m["ref"] == "r1") || (m["manualControl"] == true) != (m["ref"] == "r2") {
			t.Errorf("row %v", m)
		}
	}

	rec, out = call(t, r, http.MethodGet, "/payment-requests?remarks=1", "")
	if rec.Code != http.StatusOK || out["total"] != float64(1) || !reflect.DeepEqual(store.filter.Refs, []string{"r1"}) {
		t.Fatalf("%d %v %+v", rec.Code, out, store.filter)
	}

	rec, out = call(t, r, http.MethodGet, "/payment-requests/r1/history", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(body, testIBAN) || !strings.Contains(body, "UA053220010000026001700000177") {
		t.Fatalf("history %d %s", rec.Code, body)
	}
	// An old check's no_access is not shown; one that found nothing else passed.
	if strings.Contains(body, SenderNoAccess) {
		t.Errorf("history shows no_access: %s", body)
	}
	for i, want := range []struct{ passed, remarks bool }{{passed: true}, {}, {remarks: true}} {
		e := out["events"].([]any)[i+1].(map[string]any) // after "created"
		if (e["passed"] == true) != want.passed || (e["remarks"] != nil) != want.remarks {
			t.Errorf("event %d: %v", i, e)
		}
	}
}

type slowBank struct{}

func (slowBank) PaymentAccounts(ctx context.Context) ([]string, error) {
	<-ctx.Done()
	return nil, &BankError{Code: BankUnavailable, Message: ctx.Err().Error()}
}

func TestCardSaysWhetherTheCashDeskIsConnected(t *testing.T) {
	for name, tc := range map[string]struct {
		iban string
		bank accountsSource
		want any
	}{
		"connected":            {iban: "ua05 3220 0100 0002 6001 7000 0017 7", bank: &fakeBank{accounts: []string{senderIBAN}}, want: BankConnected},
		"not connected":        {iban: senderIBAN, bank: &fakeBank{accounts: []string{}}, want: BankNotConnected},
		"cash in hand":         {bank: &fakeBank{accounts: []string{senderIBAN}}},
		"bank unavailable":     {iban: senderIBAN, bank: &fakeBank{accountsErr: &BankError{Code: BankUnavailable}}},
		"bank does not answer": {iban: senderIBAN, bank: slowBank{}},
		"bank off":             {iban: senderIBAN, bank: NewBankClient("", "", 0)},
		"not wired":            {iban: senderIBAN},
	} {
		t.Run(name, func(t *testing.T) {
			store := sectionStore()
			q := store.rows["r1"]
			q.CashIBAN = tc.iban
			store.rows["r1"] = q
			h := NewHandler(store, fixedViewer{v: Viewer{ViewAll: true}}, fakePeople{}, fakeUnits{})
			if tc.bank != nil {
				h.WithBank(tc.bank)
			}
			r := chi.NewRouter()
			r.Get("/payment-requests/{ref}", func(w http.ResponseWriter, req *http.Request) {
				h.Get(w, req.WithContext(httpx.WithClaims(req.Context(), &httpx.Claims{UserID: "u"})))
			})
			rec, out := call(t, r, http.MethodGet, "/payment-requests/r1", "")
			if rec.Code != http.StatusOK || out["number"] != "N-1" || out["bankAccess"] != tc.want {
				t.Fatalf("%d bankAccess %v, want %v", rec.Code, out["bankAccess"], tc.want)
			}
		})
	}
}

func TestOneCTimesAreAnsweredAsMoments(t *testing.T) {
	kyiv, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}
	at := func(s string) time.Time {
		v, err := time.Parse("2006-01-02T15:04:05", s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tc := range []struct {
		name                         string
		zone                         *time.Location
		date, changed                time.Time
		created, changedAt, listDate string
	}{
		{"winter", kyiv, at("2026-12-29T14:58:34"), at("2026-12-29T15:04:14"),
			"2026-12-29T12:58:34Z", "2026-12-29T13:04:14Z", "2026-12-29T14:58:34Z"},
		{"summer", kyiv, at("2026-07-01T00:30:00"), at("2026-07-01T09:00:00"),
			"2026-06-30T21:30:00Z", "2026-07-01T06:00:00Z", "2026-07-01T00:30:00Z"},
		{"1C did not say when it changed", kyiv, at("2026-12-29T14:58:34"), time.Time{},
			"2026-12-29T12:58:34Z", "0001-01-01T00:00:00Z", "2026-12-29T14:58:34Z"},
		{"no zone", nil, at("2026-12-29T14:58:34"), at("2026-12-29T15:04:14"),
			"2026-12-29T14:58:34Z", "2026-12-29T15:04:14Z", "2026-12-29T14:58:34Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := sectionStore()
			q := store.rows["r1"]
			q.Date, q.ChangedAt = tc.date, tc.changed
			store.rows["r1"] = q
			status := Event{Kind: EventStatus, At: at("2026-12-29T13:13:00")}
			h := NewHandler(store, fixedViewer{v: Viewer{ViewAll: true}}, fakePeople{}, fakeUnits{}).
				WithHistory(fakeRemarks{events: []Event{status}}).WithOneCZone(tc.zone)
			r := chi.NewRouter()
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					next.ServeHTTP(w, req.WithContext(httpx.WithClaims(req.Context(), &httpx.Claims{UserID: "u"})))
				})
			})
			r.Get("/payment-requests/{ref}", h.Get)
			r.Get("/payment-requests/{ref}/history", h.History)

			_, out := call(t, r, http.MethodGet, "/payment-requests/r1", "")
			if out["changedAt"] != tc.changedAt || out["date"] != tc.listDate {
				t.Errorf("card: changedAt %v, date %v", out["changedAt"], out["date"])
			}
			_, out = call(t, r, http.MethodGet, "/payment-requests/r1/history", "")
			events := out["events"].([]any)
			if got := events[0].(map[string]any)["at"]; got != tc.created {
				t.Errorf("created at %v, want %s", got, tc.created)
			}
			if got := events[1].(map[string]any)["at"]; got != "2026-12-29T13:13:00Z" {
				t.Errorf("OpsCore's own time moved: %v", got)
			}
		})
	}
}

func TestApplicantsAreTheVisibleOnes(t *testing.T) {
	rec, out := call(t, sectionRouter(Viewer{Scope: []string{"u1", "u2"}}, sectionStore(), fakePeople{}),
		http.MethodGet, "/payment-requests/applicants", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	rows := out["rows"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["name"] != "name of author" ||
		rows[1].(map[string]any)["ref"] != "other" {
		t.Errorf("rows %v", rows)
	}

	rec, _ = call(t, sectionRouter(Viewer{EmployeeRef: "stranger"}, sectionStore(), fakePeople{}),
		http.MethodGet, "/payment-requests/applicants", "")
	if rec.Code != http.StatusForbidden {
		t.Errorf("no section: status %d", rec.Code)
	}
}

func TestListSurvivesFailedNameLookup(t *testing.T) {
	router := sectionRouter(Viewer{EmployeeRef: "author", Granted: true}, sectionStore(), fakePeople{err: errors.New("down")})
	if rec, out := call(t, router, http.MethodGet, "/payment-requests", ""); rec.Code != http.StatusOK || out["total"] != float64(1) {
		t.Errorf("%d %v", rec.Code, out)
	}
}

func TestCardShowsDetailsMasked(t *testing.T) {
	logged := captureLog(t)
	router := sectionRouter(Viewer{EmployeeRef: "deputy"}, sectionStore(), fakePeople{})
	rec, out := call(t, router, http.MethodGet, "/payment-requests/r1", "")
	if rec.Code != http.StatusOK || out["number"] != "N-1" {
		t.Fatalf("%d %v", rec.Code, out)
	}
	mask := out["paymentMask"].(map[string]any)
	if mask["account"] != "UA00***0000" || mask["cardNumber"] != "4000***0002" || mask["bankName"] != testBank {
		t.Errorf("mask: %v", mask)
	}
	body := rec.Body.String()
	for _, leak := range []string{testIBAN, testCard, "v1:sealed"} {
		if strings.Contains(body, leak) {
			t.Errorf("the card carries %q in full: %s", leak, body)
		}
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}
	if strings.Contains(logged.String(), "details_viewed") {
		t.Error("a masked view counts as seeing the details in full")
	}

	_, out = call(t, sectionRouter(Viewer{Scope: []string{"u2"}}, sectionStore(), fakePeople{}), http.MethodGet, "/payment-requests/r2", "")
	if _, has := out["paymentMask"]; has {
		t.Errorf("a request with no details: %v", out)
	}
}

func TestCardSurvivesUnreadableCard(t *testing.T) {
	store := sectionStore()
	store.cardErr = ErrCardUnreadable
	rec, out := call(t, sectionRouter(Viewer{EmployeeRef: "deputy"}, store, fakePeople{}), http.MethodGet, "/payment-requests/r1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	mask := out["paymentMask"].(map[string]any)
	if mask["cardUnreadable"] != true || mask["account"] != "UA00***0000" {
		t.Errorf("mask: %v", mask)
	}
}

func TestMaskNumber(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"UA213223130000026007233566001", "UA21***6001"},
		{"4000 0000 0000 0002", "4000***0002"},
		{"123456789012", "1234***9012"},
		{"12345678901", "***"},
		{"123", "***"},
	}
	for _, tc := range tests {
		if got := maskNumber(tc.in); got != tc.want {
			t.Errorf("maskNumber(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestForeignRequestLooksMissing(t *testing.T) {
	router := sectionRouter(Viewer{EmployeeRef: "author", Granted: true}, sectionStore(), fakePeople{})
	for _, path := range []string{"/payment-requests/r2", "/payment-requests/r2/payment-details", "/payment-requests/none", "/payment-requests/none/payment-details"} {
		rec, _ := call(t, router, http.MethodGet, path, "")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", path, rec.Code)
		}
		assertNoDetails(t, rec.Body.String())
	}
}

// captureLog routes slog into a buffer for one test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestDetailsAreGivenAndLoggedWithoutValues(t *testing.T) {
	logged := captureLog(t)
	router := sectionRouter(Viewer{EmployeeRef: "author", Granted: true}, sectionStore(), fakePeople{})
	rec, out := call(t, router, http.MethodGet, "/payment-requests/r1/payment-details", "")
	if rec.Code != http.StatusOK || out["account"] != testIBAN || out["bankName"] != testBank || out["cardNumber"] != testCard {
		t.Fatalf("%d %v", rec.Code, out)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}
	line := logged.String()
	if !strings.Contains(line, "paymentreq.details_viewed") || !strings.Contains(line, "viewer@x") || !strings.Contains(line, "r1") {
		t.Errorf("the view is not in the log: %s", line)
	}
	assertNoDetails(t, line)
}

func TestUnreadableCardIsSaidOutLoud(t *testing.T) {
	store := sectionStore()
	store.cardErr = ErrCardUnreadable
	rec, out := call(t, sectionRouter(Viewer{EmployeeRef: "author", Granted: true}, store, fakePeople{}), http.MethodGet, "/payment-requests/r1/payment-details", "")
	if rec.Code != http.StatusOK || out["cardUnreadable"] != true || out["account"] != testIBAN {
		t.Errorf("%d %v", rec.Code, out)
	}
}

type sentNotice struct{ ref, number, status, comment, recipient string }

type fakeSink struct{ sent []sentNotice }

func (f *fakeSink) WritePaymentRequestDeleted(_ context.Context, ref, number, recipient string) error {
	f.sent = append(f.sent, sentNotice{ref, number, "deleted", "", recipient})
	return nil
}

func (f *fakeSink) WritePaymentRequestStatus(_ context.Context, ref, number, status, comment, recipient string) error {
	f.sent = append(f.sent, sentNotice{ref, number, status, comment, recipient})
	return nil
}

type fakeAuthors map[string]auth.User

func (f fakeAuthors) FindByOneCRef(_ context.Context, ref string) (auth.User, error) {
	u, ok := f[ref]
	if !ok {
		return auth.User{}, auth.ErrNotFound
	}
	return u, nil
}

type fakeScopes map[string][]string

func (f fakeScopes) ScopeFor(ref string) auth.OrgScope   { return auth.OrgScope{Scope: f[ref]} }
func (f fakeScopes) ExpandUnits(units []string) []string { return units }

func TestStatusNotice(t *testing.T) {
	authors := fakeAuthors{
		"granted":  {Email: "granted@x", OneCRef: "granted", PaymentRequestsGrant: true},
		"role":     {Email: "role@x", OneCRef: "role"},
		"withdrew": {Email: "withdrew@x", OneCRef: "withdrew"},
		"chief":    {Email: "chief@x", OneCRef: "chief"},
		"noemail":  {OneCRef: "noemail", PaymentRequestsGrant: true},
	}
	access := NewAccessHandler(&fakeAccessUsers{}, fakeOneCAccess{"role": true}, fakeOrg{})
	scopes := fakeScopes{"chief": {"u1"}}

	tests := []struct {
		name    string
		author  string
		wantFor string
	}{
		{"author with an admin's grant", "granted", "granted@x"},
		{"author with the 1C role", "role", "role@x"},
		{"author who lost the right is not told", "withdrew", ""},
		{"author who heads the department needs no right", "chief", "chief@x"},
		{"no account for the author", "nobody", ""},
		{"account without an email", "noemail", ""},
		{"no author on the request", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sink := &fakeSink{}
			n := NewStatusNotifier(authors, access, scopes, sink)
			n.Notify(context.Background(), []StatusChange{{
				Ref: "r1", Number: "N-1", ApplicantRef: tc.author, UnitRef: "u1", To: "Утверждено", Comment: "ok",
			}})
			if tc.wantFor == "" {
				if len(sink.sent) != 0 {
					t.Errorf("sent %v", sink.sent)
				}
				return
			}
			want := sentNotice{"r1", "N-1", "Утверждено", "ok", tc.wantFor}
			if len(sink.sent) != 1 || sink.sent[0] != want {
				t.Errorf("sent %v, want %v", sink.sent, want)
			}

			sink.sent = nil
			n.Notify(context.Background(), []StatusChange{{
				Ref: "r1", Number: "N-1", ApplicantRef: tc.author, UnitRef: "u1", Deleted: true,
			}})
			want = sentNotice{"r1", "N-1", "deleted", "", tc.wantFor}
			if len(sink.sent) != 1 || sink.sent[0] != want {
				t.Errorf("deletion: sent %v, want %v", sink.sent, want)
			}
		})
	}
}

func TestDeletedRequestOpensForTheSamePeople(t *testing.T) {
	marked := time.Date(2026, 11, 17, 15, 24, 0, 0, time.UTC)
	store := sectionStore()
	q := store.rows["r1"]
	q.Active, q.SyncedAt = false, marked
	store.rows["r1"] = q

	viewers := []struct {
		name string
		v    Viewer
		code int
	}{
		{"author", Viewer{EmployeeRef: "author", Granted: true}, http.StatusOK},
		{"named approver", Viewer{EmployeeRef: "deputy"}, http.StatusOK},
		{"chief", Viewer{EmployeeRef: "boss", Scope: []string{"u1"}}, http.StatusOK},
		{"stranger", Viewer{EmployeeRef: "stranger", Granted: true}, http.StatusNotFound},
	}
	for _, vt := range viewers {
		t.Run(vt.name, func(t *testing.T) {
			router := sectionRouter(vt.v, store, fakePeople{})
			rec, out := call(t, router, http.MethodGet, "/payment-requests/r1", "")
			if rec.Code != vt.code {
				t.Fatalf("card: %d %s", rec.Code, rec.Body)
			}
			if vt.code != http.StatusOK {
				return
			}
			if out["active"] != false || out["deletedAt"] != marked.Format(time.RFC3339) || out["paymentMask"] == nil {
				t.Errorf("card: %v", out)
			}
			rec, out = call(t, router, http.MethodGet, "/payment-requests/r1/payment-details", "")
			if rec.Code != http.StatusOK || out["account"] != testIBAN {
				t.Errorf("details: %d %v", rec.Code, out)
			}
		})
	}
}

func TestListMine(t *testing.T) {
	store := sectionStore()
	router := sectionRouter(Viewer{EmployeeRef: "author", Granted: true, Scope: []string{"u1", "u2"}}, store, fakePeople{})
	rec, _ := call(t, router, http.MethodGet, "/payment-requests?mine=1&applicant=other", "")
	if rec.Code != http.StatusOK || store.filter.ApplicantRef != "author" {
		t.Errorf("mine wins over the applicant filter: %d %+v", rec.Code, store.filter)
	}

	store = sectionStore()
	router = sectionRouter(Viewer{Scope: []string{"u1"}, Granted: true}, store, fakePeople{})
	rec, out := call(t, router, http.MethodGet, "/payment-requests?mine=1", "")
	if rec.Code != http.StatusOK || out["total"] != float64(0) || store.filter.ApplicantRef != "" {
		t.Errorf("no employee, nothing is theirs: %d %v %+v", rec.Code, out, store.filter)
	}
}

func TestApplicantsMarkTheCaller(t *testing.T) {
	rec, out := call(t, sectionRouter(Viewer{EmployeeRef: "author", Granted: true, Scope: []string{"u1", "u2"}}, sectionStore(), fakePeople{}),
		http.MethodGet, "/payment-requests/applicants", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	self := map[string]any{}
	for _, row := range out["rows"].([]any) {
		m := row.(map[string]any)
		self[m["ref"].(string)] = m["self"]
	}
	if len(self) != 2 || self["author"] != true || self["other"] != nil {
		t.Errorf("rows %v", out["rows"])
	}
}

func TestFilterOptions(t *testing.T) {
	store := &fakeStore{rows: map[string]Request{
		"a": {Ref: "a", ApplicantRef: "author", Status: "s1", CashRef: "c3"},
		"b": {Ref: "b", ApplicantRef: "author", Status: "", CashRef: "c1", Cash: "Б"},
		"c": {Ref: "c", ApplicantRef: "author", Status: "s1", CashRef: "c2", Cash: "А"},
		"d": {Ref: "d", ApplicantRef: "author", Status: "s1"},
		"x": {Ref: "x", ApplicantRef: "other", Status: "hidden", CashRef: "hidden", Cash: "hidden"},
	}}
	rec, out := call(t, sectionRouter(Viewer{EmployeeRef: "author", Granted: true}, store, fakePeople{}),
		http.MethodGet, "/payment-requests/filter-options", "")
	want := map[string]any{
		"cash": []any{
			map[string]any{"ref": "c2", "name": "А"},
			map[string]any{"ref": "c1", "name": "Б"},
			map[string]any{"ref": "c3"},
		},
		"statuses": []any{"s1"},
	}
	if rec.Code != http.StatusOK || !reflect.DeepEqual(out, want) {
		t.Errorf("%d %v, want %v", rec.Code, out, want)
	}

	rec, _ = call(t, sectionRouter(Viewer{}, store, fakePeople{}),
		http.MethodGet, "/payment-requests/filter-options", "")
	if rec.Code != http.StatusForbidden {
		t.Errorf("no section: %d", rec.Code)
	}
}
