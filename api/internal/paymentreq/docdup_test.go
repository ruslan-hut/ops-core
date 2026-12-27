package paymentreq

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func TestDocNumberKey(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"СФ-0012", "сф-0012"},
		{" сф - 0012 ", "сф-0012"},
		{"№ 145", "145"},
		{"№145/11", "145/11"},
		{"#77", "77"},
		{"INV  2026\t15", "inv202615"},
		{"", ""},
		{"   ", ""},
		{"0012", "0012"},
	} {
		if got := docNumberKey(tc.in); got != tc.want {
			t.Errorf("docNumberKey(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSameDocument(t *testing.T) {
	base := DocKey{Number: "145", Date: "2026-11-20", Code: "12345678", Counterparty: "cp-1", Name: "ТОВ Ромашка"}
	for _, tc := range []struct {
		name string
		b    DocKey
		want bool
	}{
		{"same code", DocKey{Number: "145", Date: "2026-11-20", Code: "12345678"}, true},
		{"other code wins over same counterparty", DocKey{Number: "145", Date: "2026-11-20", Code: "87654321", Counterparty: "cp-1"}, false},
		{"no code, same counterparty", DocKey{Number: "145", Date: "2026-11-20", Counterparty: "CP-1"}, true},
		{"no code, other counterparty, same name", DocKey{Number: "145", Date: "2026-11-20", Counterparty: "cp-2", Name: "ТОВ Ромашка"}, false},
		{"name only", DocKey{Number: "145", Date: "2026-11-20", Name: " тов ромашка "}, true},
		{"other number", DocKey{Number: "146", Date: "2026-11-20", Code: "12345678"}, false},
		{"other date", DocKey{Number: "145", Date: "2026-11-21", Code: "12345678"}, false},
		{"no payee", DocKey{Number: "145", Date: "2026-11-20"}, false},
		{"no number", DocKey{Date: "2026-11-20", Code: "12345678"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameDocument(base, tc.b); got != tc.want {
				t.Errorf("sameDocument = %v, want %v", got, tc.want)
			}
			if got := sameDocument(tc.b, base); got != tc.want {
				t.Errorf("not symmetric")
			}
		})
	}
}

func TestDraftDocumentKey(t *testing.T) {
	doc := &DocumentRef{Number: "№ СФ-12", Date: "2026-11-20"}
	for _, tc := range []struct {
		name string
		f    DraftFields
		want DocKey
		ok   bool
	}{
		{"document's own code", DraftFields{Document: &DocumentRef{Number: "СФ-12", Date: "2026-11-20", RecipientCode: "111"},
			AnalyticsType: AnalyticsCounterparty, Analytics: &Pick{Ref: "cp", Name: "A", Code: "222"}},
			DocKey{Number: "сф-12", Date: "2026-11-20", Code: "111", Counterparty: "cp", Name: "A"}, true},
		{"counterparty's code from 1C", DraftFields{Document: doc, AnalyticsType: AnalyticsCounterparty, Analytics: &Pick{Ref: "cp", Name: "A", Code: "222"}},
			DocKey{Number: "сф-12", Date: "2026-11-20", Code: "222", Counterparty: "cp", Name: "A"}, true},
		{"new supplier", DraftFields{Document: doc, NewSupplier: &NewSupplier{Name: "B", Code: "333"}},
			DocKey{Number: "сф-12", Date: "2026-11-20", Code: "333", Name: "B"}, true},
		{"cost article is no payee", DraftFields{Document: doc, AnalyticsType: AnalyticsCostArticle, Analytics: &Pick{Ref: "art"}}, DocKey{}, false},
		{"no document", DraftFields{AnalyticsType: AnalyticsCounterparty, Analytics: &Pick{Ref: "cp"}}, DocKey{}, false},
		{"no date", DraftFields{Document: &DocumentRef{Number: "1"}, AnalyticsType: AnalyticsCounterparty, Analytics: &Pick{Ref: "cp"}}, DocKey{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.f.DocumentKey()
			if ok != tc.ok || (ok && got != tc.want) {
				t.Errorf("got %+v %v, want %+v %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestNormalizeDocument(t *testing.T) {
	f := DraftFields{Document: &DocumentRef{Number: "  ", Date: "20.11.2026", RecipientCode: " "}}
	f.Normalize()
	if f.Document != nil {
		t.Errorf("an empty document stays: %+v", f.Document)
	}
	f = DraftFields{Document: &DocumentRef{Number: " 12 ", Date: "2026-11-20", RecipientCode: "1234 5678"}}
	f.Normalize()
	if d := f.Document; d.Number != "12" || d.Date != "2026-11-20" || d.RecipientCode != "12345678" {
		t.Errorf("normalized %+v", d)
	}
}

type fakeDocDrafts struct {
	rows         []Draft
	err          error
	number, date string
}

func (f *fakeDocDrafts) ByDocument(_ context.Context, number, date string, _ int64) ([]Draft, error) {
	f.number, f.date = number, date
	return f.rows, f.err
}

type fakeBasis struct {
	rows []Request
	byID map[string]Request
	err  error
	day  time.Time
}

func (f *fakeBasis) ByBasisDate(_ context.Context, day time.Time, _ int64) ([]Request, error) {
	f.day = day
	return f.rows, f.err
}

func (f *fakeBasis) Get(_ context.Context, ref string) (Request, error) {
	if q, ok := f.byID[ref]; ok {
		return q, nil
	}
	return Request{}, ErrNotFound
}

func dupRouter(v Viewer, drafts draftsByDocument, mirror requestsByBasis) http.Handler {
	h := (&DraftHandler{viewers: fixedViewer{v: v}}).WithDuplicates(drafts, mirror)
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(httpx.WithClaims(req.Context(), &httpx.Claims{UserID: "me-id"})))
		})
	})
	r.Get("/duplicates", h.FormDuplicates)
	return r
}

func TestFormDuplicates(t *testing.T) {
	me := Viewer{EmployeeRef: "me", Granted: true}
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	basis := func(number string) *Basis { return &Basis{Number: number, Date: &day} }
	doc := func(number, code string) DraftFields {
		return DraftFields{Document: &DocumentRef{Number: number, Date: "2026-11-20", RecipientCode: code},
			AnalyticsType: AnalyticsCounterparty, Analytics: &Pick{Ref: "cp-1", Name: "ТОВ Ромашка"}}
	}
	mirror := &fakeBasis{
		rows: []Request{
			{Ref: "R-mine", Number: "З-1", Active: true, ApplicantRef: "me", Basis: basis("СФ -145"), RecipientCode: "12345678", Status: "Утверждено"},
			{Ref: "R-theirs", Number: "З-2", Active: true, ApplicantRef: "other", UnitRef: "u9", Basis: basis("сф-145"), RecipientCode: "12345678"},
			{Ref: "R-other-payee", Number: "З-3", Active: true, ApplicantRef: "me", Basis: basis("сф-145"), RecipientCode: "87654321"},
			{Ref: "R-deleted", Number: "З-4", Active: false, ApplicantRef: "me", Basis: basis("сф-145"), RecipientCode: "12345678"},
			{Ref: "R-self", Number: "З-5", Active: true, ApplicantRef: "me", Basis: basis("сф-145"), RecipientCode: "12345678"},
			{Ref: "R-by-name", Number: "З-6", Active: true, ApplicantRef: "me", Basis: basis("сф-145"), Recipient: "тов ромашка"},
		},
		byID: map[string]Request{
			"R-sent-theirs":  {Ref: "R-sent-theirs", Number: "З-7", Active: true, ApplicantRef: "other", UnitRef: "u9"},
			"R-sent-visible": {Ref: "R-sent-visible", Number: "З-8", Active: true, ApplicantRef: "other", ApproverRef: "me"},
			"R-sent-gone":    {Ref: "R-sent-gone", Number: "З-9", Active: false, ApplicantRef: "other", ApproverRef: "me"},
		},
	}
	drafts := &fakeDocDrafts{rows: []Draft{
		{ID: "self", AuthorID: "me-id", OneCRef: "R-self", DraftFields: doc("СФ-145", "12345678")},
		{ID: "mine-open", AuthorID: "me-id", Status: DraftEditing, DraftFields: doc("сф - 145", "12345678")},
		{ID: "theirs-open", AuthorID: "x", Status: DraftEditing, DraftFields: doc("сф - 145", "12345678")},
		{ID: "theirs-sent", AuthorID: "x", Status: DraftSent, OneCRef: "R-sent-theirs", DraftFields: doc("сф - 145", "12345678")},
		{ID: "visible-sent", AuthorID: "x", Status: DraftSent, OneCRef: "R-sent-visible", DraftFields: doc("сф - 145", "12345678")},
		{ID: "gone-sent", AuthorID: "x", Status: DraftSent, OneCRef: "R-sent-gone", DraftFields: doc("сф - 145", "12345678")},
		{ID: "dup-of-mirror", AuthorID: "x", Status: DraftSent, OneCRef: "R-THEIRS", DraftFields: doc("сф - 145", "12345678")},
		{ID: "other-payee", AuthorID: "me-id", Status: DraftEditing, DraftFields: doc("сф - 145", "87654321")},
	}}
	path := "/duplicates?" + url.Values{
		"number": {"№ СФ-145"}, "date": {"2026-11-20"}, "code": {"1234 5678"},
		"counterparty": {"cp-1"}, "name": {"ТОВ Ромашка"}, "draft": {"self"},
	}.Encode()
	rec, out := call(t, dupRouter(me, drafts, mirror), http.MethodGet, path, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if drafts.number != "сф-145" || drafts.date != "2026-11-20" || !mirror.day.Equal(day) {
		t.Errorf("looked up %q %q %v", drafts.number, drafts.date, mirror.day)
	}
	got := map[string]string{}
	for _, m := range out["matches"].([]any) {
		row := m.(map[string]any)
		got[row["id"].(string)] = row["kind"].(string)
	}
	// R-by-name has neither code nor counterparty from 1C: the name decides.
	want := map[string]string{"R-mine": "request", "R-by-name": "request", "mine-open": "draft", "R-sent-visible": "request"}
	if len(got) != len(want) {
		t.Errorf("matches %v, want %v", got, want)
	}
	for id, kind := range want {
		if got[id] != kind {
			t.Errorf("match %s: %q, want %q (all %v)", id, got[id], kind, got)
		}
	}
	// R-theirs (dup-of-mirror counted once), theirs-open, theirs-sent.
	if out["hidden"] != float64(3) {
		t.Errorf("hidden %v", out["hidden"])
	}
	for _, leak := range []string{"З-2", "R-theirs", "theirs-open", "R-sent-theirs", "З-7"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("hidden match leaked %q: %s", leak, rec.Body)
		}
	}

	t.Run("name alone", func(t *testing.T) {
		path := "/duplicates?" + url.Values{"number": {"СФ-145"}, "date": {"2026-11-20"}, "name": {"ТОВ Ромашка"}}.Encode()
		_, out := call(t, dupRouter(me, &fakeDocDrafts{}, mirror), http.MethodGet, path, "")
		ids := []string{}
		for _, m := range out["matches"].([]any) {
			ids = append(ids, m.(map[string]any)["id"].(string))
		}
		if len(ids) != 1 || ids[0] != "R-by-name" {
			t.Errorf("matches %v", ids)
		}
	})
	t.Run("incomplete key, no lookup", func(t *testing.T) {
		for _, q := range []url.Values{
			{"number": {"1"}, "code": {"12345678"}},
			{"date": {"2026-11-20"}, "code": {"12345678"}},
			{"number": {"1"}, "date": {"2026-11-20"}},
			{"number": {"1"}, "date": {"20.11.2026"}, "code": {"12345678"}},
		} {
			drafts := &fakeDocDrafts{}
			rec, out := call(t, dupRouter(me, drafts, mirror), http.MethodGet, "/duplicates?"+q.Encode(), "")
			if rec.Code != http.StatusOK || len(out["matches"].([]any)) != 0 || drafts.number != "" {
				t.Errorf("%v: %d %v", q, rec.Code, out)
			}
		}
	})
	t.Run("only a writer asks", func(t *testing.T) {
		rec, _ := call(t, dupRouter(Viewer{EmployeeRef: "me"}, drafts, mirror), http.MethodGet, path, "")
		if rec.Code != http.StatusForbidden {
			t.Errorf("status %d", rec.Code)
		}
	})
	t.Run("store down", func(t *testing.T) {
		rec, _ := call(t, dupRouter(me, &fakeDocDrafts{err: errors.New("down")}, mirror), http.MethodGet, path, "")
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("status %d", rec.Code)
		}
	})
}

func TestRepoDocumentLookups(t *testing.T) {
	r, db := testRepo(t)
	drafts := NewDraftRepo(db)
	ctx := context.Background()
	if err := drafts.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	at := func(d time.Time) *time.Time { return &d }
	for _, q := range []Request{
		{Ref: "midnight", Date: now, Basis: &Basis{Number: "1", Date: at(day)}, Account: "UA00", SyncedAt: now},
		{Ref: "afternoon", Date: now.Add(-time.Hour), Basis: &Basis{Number: "2", Date: at(day.Add(15 * time.Hour))}, RecipientRef: "cp", RecipientCode: "123", SyncedAt: now},
		{Ref: "next-day", Date: now, Basis: &Basis{Number: "1", Date: at(day.AddDate(0, 0, 1))}, SyncedAt: now},
		{Ref: "no-basis", Date: now, SyncedAt: now},
	} {
		if _, err := r.Upsert(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.ByBasisDate(ctx, day.Add(10*time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Ref != "midnight" || got[1].Ref != "afternoon" || got[0].Account != "" {
		t.Fatalf("by basis date %+v", got)
	}
	if got[1].RecipientRef != "cp" || got[1].RecipientCode != "123" {
		t.Errorf("recipient ref and code not kept: %+v", got[1])
	}

	f := DraftFields{Document: &DocumentRef{Number: "№ СФ 7", Date: "2026-11-20"},
		AnalyticsType: AnalyticsCounterparty, Analytics: &Pick{Ref: "cp", Code: "123"}}
	f.Normalize()
	for _, d := range []Draft{
		{ID: "a", AuthorID: "x", DraftFields: f, DocKey: docKeyOf(f), Status: DraftEditing, UpdatedAt: now},
		{ID: "b", AuthorID: "y", Status: DraftEditing, UpdatedAt: now},
	} {
		if err := drafts.Insert(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	other := DraftFields{Document: &DocumentRef{Number: "сф7", Date: "2026-11-20"},
		AnalyticsType: AnalyticsCounterparty, Analytics: &Pick{Ref: "cp2"}}
	if _, err := drafts.SaveFields(ctx, "b", other); err != nil {
		t.Fatal(err)
	}
	found, err := drafts.ByDocument(ctx, "сф7", "2026-11-20", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 2 {
		t.Fatalf("by document %+v", found)
	}
	for _, d := range found {
		if d.DocKey == nil || d.DocKey.Number != "сф7" {
			t.Errorf("draft %s key %+v", d.ID, d.DocKey)
		}
	}
	if _, err := drafts.SaveFields(ctx, "b", DraftFields{}); err != nil {
		t.Fatal(err)
	}
	if found, _ := drafts.ByDocument(ctx, "сф7", "2026-11-20", 10); len(found) != 1 || found[0].ID != "a" {
		t.Errorf("a cleared document still found: %+v", found)
	}
}
