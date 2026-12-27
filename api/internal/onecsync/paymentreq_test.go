package onecsync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/paymentreq"
)

const (
	testAccount = "UA000000000000000000000000000"
	testCard    = "4111111111111111"
)

func goodPaymentRow() wirePaymentRequest {
	return wirePaymentRequest{
		RefKey:     " AAAA ",
		Number:     " 42 ",
		Date:       "2026-11-02T10:00:00",
		Status:     "Подготовка",
		Amount:     json.Number("1234.50"),
		Applicant:  "E1",
		Unit:       "U1",
		Account:    testAccount,
		CardNumber: testCard,
		CashRef:    "00000000-0000-0000-0000-000000000000",
		Cash:       " ФОП Петренко І. О. ",
		CashIBAN:   "UA 213223130000026007233566001",
	}
}

func TestToPaymentRequest(t *testing.T) {
	now := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)

	q, err := goodPaymentRow().toPaymentRequest(now)
	if err != nil {
		t.Fatal(err)
	}
	if q.Ref != normRef("AAAA") || q.Number != "42" || q.Amount != "1234.50" || !q.SyncedAt.Equal(now) {
		t.Errorf("got %+v", q)
	}
	if q.CashRef != "" || q.Cash != "ФОП Петренко І. О." || q.CashIBAN != "UA213223130000026007233566001" {
		t.Errorf("cash %q %q %q", q.CashRef, q.Cash, q.CashIBAN)
	}

	required := []struct {
		field string
		clear func(*wirePaymentRequest)
	}{
		{"Ref_Key", func(w *wirePaymentRequest) { w.RefKey = " " }},
		{"Номер", func(w *wirePaymentRequest) { w.Number = "" }},
		{"Дата", func(w *wirePaymentRequest) { w.Date = "0001-01-01T00:00:00" }},
		{"СтатусЗаявки", func(w *wirePaymentRequest) { w.Status = "" }},
		{"СотрудникЗаявитель_Key", func(w *wirePaymentRequest) { w.Applicant = "" }},
		{"ПодразделениеЗаявителя_Key", func(w *wirePaymentRequest) { w.Unit = "" }},
	}
	for _, tc := range required {
		t.Run("requires "+tc.field, func(t *testing.T) {
			row := goodPaymentRow()
			tc.clear(&row)
			_, err := row.toPaymentRequest(now)
			if err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("err = %v, want it to name %s", err, tc.field)
			}
		})
	}

	t.Run("a bad amount is refused without quoting the value", func(t *testing.T) {
		row := goodPaymentRow()
		row.Amount = json.Number("12x")
		_, err := row.toPaymentRequest(now)
		if err == nil || strings.Contains(err.Error(), "12x") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("absent amount stays empty, so a push can clear it", func(t *testing.T) {
		row := goodPaymentRow()
		row.Amount = ""
		q, err := row.toPaymentRequest(now)
		if err != nil || q.Amount != "" {
			t.Fatalf("q = %+v, err = %v", q, err)
		}
	})
}

func TestDecodePaymentRequestRow(t *testing.T) {
	rows, err := decodeRows[wirePaymentRequest](json.RawMessage(`[{"Ref_Key":"a","Сумма":1234.50,"НомерКарты":"1"},{"Ref_Key":"b","Сумма":null}]`))
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Amount.String() != "1234.50" {
		t.Errorf("amount lost its exact text: %q", rows[0].Amount)
	}
	if rows[1].Amount != "" {
		t.Errorf("null amount = %q", rows[1].Amount)
	}
}

func TestAccessListNormalise(t *testing.T) {
	got, err := wireAccessList{Employees: []string{"A", " A ", "B"}}.normalise()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{normRef("A"), normRef("B")}) {
		t.Errorf("got %v", got)
	}
	empty, err := wireAccessList{AllowEmpty: true}.normalise()
	if err != nil || len(empty) != 0 {
		t.Errorf("explicit empty list: %v, %v", empty, err)
	}
}

type fakePaymentStore struct {
	removed  []string
	changes  []paymentreq.AccessChange
	upserts  []paymentreq.Request
	outcomes map[string]paymentreq.Outcome
	failOn   string
	found    bool
	// retireChange is what Retire reports for a live request.
	retireChange *paymentreq.StatusChange
	access       []string
	accessed     bool
}

func (f *fakePaymentStore) Upsert(_ context.Context, q paymentreq.Request) (paymentreq.Outcome, error) {
	if q.Ref == f.failOn {
		return paymentreq.Outcome{}, errors.New("db down")
	}
	f.upserts = append(f.upserts, q)
	return f.outcomes[q.Ref], nil
}
func (f *fakePaymentStore) Retire(_ context.Context, ref string, _ time.Time) (bool, *paymentreq.StatusChange, error) {
	if !f.found {
		return false, nil, nil
	}
	return true, f.retireChange, nil
}
func (f *fakePaymentStore) ListForSync(context.Context) ([]paymentreq.SyncRow, error) {
	return nil, nil
}
func (f *fakePaymentStore) RemoveOneCAccess(_ context.Context, ref string, _ time.Time) error {
	f.removed = append(f.removed, ref)
	return nil
}
func (f *fakePaymentStore) RecordAccessChange(_ context.Context, c paymentreq.AccessChange) error {
	f.changes = append(f.changes, c)
	return nil
}
func (f *fakePaymentStore) SetOneCAccess(_ context.Context, refs []string, _ time.Time) error {
	f.access, f.accessed = refs, true
	return nil
}

func withRef(ref string) wirePaymentRequest {
	row := goodPaymentRow()
	row.RefKey = ref
	return row
}

func TestUpsertPaymentRequests(t *testing.T) {
	ctx := context.Background()

	t.Run("dry run writes nothing", func(t *testing.T) {
		store := &fakePaymentStore{}
		s := (&Syncer{}).WithPaymentRequests(store)
		res, err := s.UpsertPaymentRequests(ctx, []wirePaymentRequest{goodPaymentRow()}, true)
		if err != nil || len(store.upserts) != 0 || res.Updated != 1 || !res.DryRun {
			t.Fatalf("res %+v, err %v, writes %d", res, err, len(store.upserts))
		}
	})

	t.Run("a bad row is reported and the rest land, with no payment data in the report", func(t *testing.T) {
		store := &fakePaymentStore{}
		s := (&Syncer{}).WithPaymentRequests(store)
		bad := goodPaymentRow()
		bad.Unit = ""
		res, err := s.UpsertPaymentRequests(ctx, []wirePaymentRequest{bad, withRef("b")}, false)
		if err != nil || res.Skipped != 1 || len(store.upserts) != 1 {
			t.Fatalf("res %+v, err %v", res, err)
		}
		report := strings.Join(res.Reasons, " ")
		if strings.Contains(report, testAccount) || strings.Contains(report, testCard) {
			t.Errorf("sync log would hold payment data: %s", report)
		}
	})

	t.Run("status changes reach the hook, also when the batch fails later", func(t *testing.T) {
		a, b := normRef("a"), normRef("b")
		store := &fakePaymentStore{
			failOn:   b,
			outcomes: map[string]paymentreq.Outcome{a: {Change: &paymentreq.StatusChange{Ref: a, To: "Утверждено"}}},
		}
		var mu sync.Mutex
		var got []paymentreq.StatusChange
		done := make(chan struct{})
		s := (&Syncer{}).WithPaymentRequests(store).
			WithPaymentRequestStatusHook(func(_ context.Context, c []paymentreq.StatusChange) {
				mu.Lock()
				got = c
				mu.Unlock()
				close(done)
			})
		if _, err := s.UpsertPaymentRequests(ctx, []wirePaymentRequest{withRef("a"), withRef("b")}, false); err == nil {
			t.Fatal("want the store error")
		}
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("hook did not run")
		}
		mu.Lock()
		defer mu.Unlock()
		if len(got) != 1 || got[0].Ref != a {
			t.Errorf("got %+v", got)
		}
	})

	t.Run("a created record does not reach the hook", func(t *testing.T) {
		a := normRef("a")
		store := &fakePaymentStore{outcomes: map[string]paymentreq.Outcome{a: {Created: true}}}
		s := (&Syncer{}).WithPaymentRequests(store).
			WithPaymentRequestStatusHook(func(context.Context, []paymentreq.StatusChange) {
				t.Error("hook ran for a created record")
			})
		res, err := s.UpsertPaymentRequests(ctx, []wirePaymentRequest{withRef("a")}, false)
		if err != nil || res.Created != 1 {
			t.Fatalf("res %+v, err %v", res, err)
		}
		time.Sleep(20 * time.Millisecond)
	})
}

func TestRetirePaymentRequest(t *testing.T) {
	ctx := context.Background()
	s := (&Syncer{}).WithPaymentRequests(&fakePaymentStore{found: false})
	if _, err := s.RetirePaymentRequest(ctx, "x", false); !errors.Is(err, errPaymentRequestNotFound) {
		t.Errorf("unknown ref: err = %v", err)
	}
	res, err := s.RetirePaymentRequest(ctx, "x", true)
	if err != nil || res.Retired != 1 {
		t.Errorf("dry run: %+v, %v", res, err)
	}

	told := make(chan []paymentreq.StatusChange, 1)
	change := &paymentreq.StatusChange{Ref: "x", ApplicantRef: "a", Deleted: true}
	s = (&Syncer{}).WithPaymentRequests(&fakePaymentStore{found: true, retireChange: change}).
		WithPaymentRequestStatusHook(func(_ context.Context, c []paymentreq.StatusChange) { told <- c })
	if res, err := s.RetirePaymentRequest(ctx, "x", false); err != nil || res.Retired != 1 {
		t.Fatalf("live: %+v, %v", res, err)
	}
	select {
	case c := <-told:
		if len(c) != 1 || !c[0].Deleted || c[0].ApplicantRef != "a" {
			t.Errorf("told %+v", c)
		}
	case <-time.After(time.Second):
		t.Fatal("the author was not told about the deletion")
	}

	s = (&Syncer{}).WithPaymentRequests(&fakePaymentStore{found: true}).
		WithPaymentRequestStatusHook(func(_ context.Context, c []paymentreq.StatusChange) { told <- c })
	if _, err := s.RetirePaymentRequest(ctx, "x", false); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-told:
		t.Errorf("a repeated mark told again: %+v", c)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestSetPaymentRequestAccessDryRun(t *testing.T) {
	store := &fakePaymentStore{}
	s := (&Syncer{}).WithPaymentRequests(store)
	if _, err := s.SetPaymentRequestAccess(context.Background(), []string{"a"}, true); err != nil || store.accessed {
		t.Fatalf("err %v, written %v", err, store.accessed)
	}
	if _, err := s.SetPaymentRequestAccess(context.Background(), []string{"a"}, false); err != nil || !slices.Equal(store.access, []string{"a"}) {
		t.Fatalf("err %v, stored %v", err, store.access)
	}
}

func TestUpsertPaymentRequestsReportsDroppedCard(t *testing.T) {
	a := normRef("a")
	store := &fakePaymentStore{outcomes: map[string]paymentreq.Outcome{a: {Created: true, CardDropped: true}}}
	s := (&Syncer{}).WithPaymentRequests(store)
	res, err := s.UpsertPaymentRequests(context.Background(), []wirePaymentRequest{withRef("a")}, false)
	if err != nil {
		t.Fatal(err)
	}
	report := strings.Join(res.Reasons, " ")
	if !strings.Contains(report, "НомерКарты") || strings.Contains(report, testCard) {
		t.Errorf("report = %q", report)
	}
}

// The 1C driver finds the read-back list under the resource name; anything else
// makes it skip the reconcile with only a warning in its log.
func TestPaymentRequestsReadBackUsesTheResourceName(t *testing.T) {
	h := Handler{sync: (&Syncer{}).WithPaymentRequests(&fakePaymentStore{})}
	rec := httptest.NewRecorder()
	h.PaymentRequests(rec, httptest.NewRequest(http.MethodGet, "/payment-requests", nil))

	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["payment-requests"]; !ok {
		t.Errorf("body = %s, want the list under payment-requests", rec.Body)
	}
}

func TestPaymentRecipientKind(t *testing.T) {
	const account = "UA213223130000026007233566001"
	tests := []struct {
		name, kind, text string
		wantText         string
	}{
		{"counterparty", "Контрагенты", "  ТОВ Постачальник ", "ТОВ Постачальник"},
		{"cost item", "СтатьиЗатрат", "Оренда", "Оренда"},
		{"old driver sends no kind", "", "ТОВ Постачальник", "ТОВ Постачальник"},
		{"a bank account's text is not kept where lists show it", "РасчетныеСчета", account, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row := goodPaymentRow()
			row.RecipientKind, row.Recipient = tc.kind, tc.text
			got, err := row.toPaymentRequest(time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if got.Recipient != tc.wantText || got.RecipientKind != tc.kind {
				t.Errorf("recipient %q, kind %q", got.Recipient, got.RecipientKind)
			}
		})
	}
}

func TestPaymentRecipientRefAndCode(t *testing.T) {
	row := goodPaymentRow()
	row.RecipientRef, row.RecipientCode = " 9F1C0A2E-0000-0000-0000-000000000001 ", "1234 5678"
	got, err := row.toPaymentRequest(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got.RecipientRef != normRef(row.RecipientRef) || got.RecipientCode != "12345678" {
		t.Errorf("ref %q, code %q", got.RecipientRef, got.RecipientCode)
	}
	row = goodPaymentRow()
	if got, _ := row.toPaymentRequest(time.Now()); got.RecipientRef != "" || got.RecipientCode != "" {
		t.Errorf("absent fields filled: %q %q", got.RecipientRef, got.RecipientCode)
	}
}
