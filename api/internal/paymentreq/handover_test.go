package paymentreq

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

// observedRig is a request checked in observation mode with the given set-up.
func observedRig(t *testing.T, set func(*rig)) *rig {
	t.Helper()
	r := newRig()
	r.p.Observing(true)
	if set != nil {
		set(r)
	}
	r.accept("Утверждено")
	r.run(t, 1)
	return r
}

// press is 1C's button with the request as the mirror has it.
func press(q Request) HandoverRequest {
	return HandoverRequest{
		User: "Іваненко І.", EmployeeRef: "emp-1",
		Amount: Amount(q.Amount), Currency: q.Currency, Account: q.Account,
		RecipientCode: q.RecipientCode, Purpose: q.Purpose, CashIBAN: q.CashIBAN,
	}
}

func reasonOf(r Readiness) string {
	if r.Reason == nil {
		return ""
	}
	return r.Reason.Code
}

func TestHandoverPassedGoesToBankFromTheCashDesk(t *testing.T) {
	r := observedRig(t, nil)
	ctx := context.Background()

	ready, err := r.p.Readiness(ctx, "r1")
	if err != nil || !ready.Ready || ready.Reason != nil || ready.CheckedAt == nil || ready.Version != 1 {
		t.Fatalf("readiness %+v %v", ready, err)
	}
	if len(r.bank.prepared) != 0 {
		t.Fatal("observation sent a payment by itself")
	}

	ans, end, err := r.p.Handover(ctx, "r1", press(r.mirror.q))
	if err != nil || end != HandoverDone {
		t.Fatalf("handover %v %v", end, err)
	}
	if len(r.bank.prepared) != 1 {
		t.Fatalf("bank calls %d", len(r.bank.prepared))
	}
	b := r.bank.prepared[0]
	if b.SenderIBAN != senderIBAN || b.Version != 1 || b.RequestID != "r1" || b.Amount != 123450 {
		t.Fatalf("payment %+v", b)
	}
	if ans.Ready || reasonOf(ans) != ReadySent || ans.Payment == nil || ans.Payment.HandedBy != "Іваненко І." ||
		ans.Payment.HandedByRef != "emp-1" || ans.Payment.HandedAt == nil {
		t.Fatalf("answer %+v payment %+v", ans, ans.Payment)
	}
	f := r.flow(t)
	if f.Stage != StagePoll || f.Outcome != OutcomePrepared || f.Handover == nil || f.Handover.Version != 1 {
		t.Fatalf("flow %+v", f)
	}
	ev := r.flows.last(EventBankHanded)
	if ev.Actor != ActorOneC || ev.ActorRef != "emp-1" || ev.OneCUser != "Іваненко І." || ev.Version != 1 {
		t.Fatalf("event %+v", ev)
	}

	t.Run("a repeat answers the payment made", func(t *testing.T) {
		again, end, err := r.p.Handover(ctx, "r1", press(r.mirror.q))
		if err != nil || end != HandoverDone || reasonOf(again) != ReadySent || len(r.bank.prepared) != 1 {
			t.Fatalf("repeat %+v %v %v, bank calls %d", again, end, err, len(r.bank.prepared))
		}
	})

	t.Run("observation keeps polling it", func(t *testing.T) {
		r.bank.state = BankPayment{Version: 1, Stage: "prepared", BankState: "IN_STATEMENT", BankStatus: "DONE"}
		r.now = r.now.Add(21 * time.Minute)
		r.p.Drain(ctx)
		if f := r.flow(t); f.Stage != StageIdle || f.Outcome != OutcomePaid {
			t.Fatalf("flow %+v", f)
		}
		ready, _ := r.p.Readiness(ctx, "r1")
		if reasonOf(ready) != ReadyPaid {
			t.Fatalf("after payment %+v", ready)
		}
	})
}

func TestHandoverRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		set    func(*rig)
		reason string
		end    HandoverStatus
	}{
		"remarks":       {set: func(r *rig) { r.parser.res.Amount = field("200.00") }, reason: ReadyRemarks, end: HandoverRefused},
		"no access":     {set: func(r *rig) { r.bank.accounts = []string{"UA213052990000026001000000001"} }, reason: ReadyNoAccess, end: HandoverRefused},
		"no cash IBAN":  {set: func(r *rig) { r.mirror.q.CashIBAN = "" }, reason: ReadyNoCashIBAN, end: HandoverRefused},
		"accounts down": {set: func(r *rig) { r.bank.accountsErr = &BankError{Code: BankUnavailable} }, reason: ReadyBankUnavailable, end: HandoverUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			r := observedRig(t, tc.set)
			ready, err := r.p.Readiness(context.Background(), "r1")
			if err != nil || ready.Ready || reasonOf(ready) != tc.reason || ready.Reason.Text == "" {
				t.Fatalf("readiness %+v %v", ready, err)
			}
			ans, end, err := r.p.Handover(context.Background(), "r1", press(r.mirror.q))
			if err != nil || end != tc.end || reasonOf(ans) != tc.reason || len(r.bank.prepared) != 0 {
				t.Fatalf("handover %+v %v %v, bank calls %d", ans, end, err, len(r.bank.prepared))
			}
		})
	}
}

// TestHandoverManualControl: manual control is no remark, so finance hands
// the request over with the button; a supplier's file that is no invoice is.
func TestHandoverManualControl(t *testing.T) {
	missing := func(r *rig) { r.onec.files = nil }
	notInvoice := func(r *rig) { r.parser.res = ParseResult{NotInvoice: true} }
	for _, tc := range []struct {
		name, op string
		set      func(*rig)
		reason   string
	}{
		{"no file, supplier", opSupplier, missing, ""},
		{"no file, transfer", opTransfer, missing, ""},
		{"not an invoice, supplier", opSupplier, notInvoice, ReadyRemarks},
		{"not an invoice, transfer", opTransfer, notInvoice, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := observedRig(t, func(r *rig) { r.mirror.q.OperationKind = tc.op; tc.set(r) })
			ready, err := r.p.Readiness(context.Background(), "r1")
			if err != nil || reasonOf(ready) != tc.reason || ready.Ready != (tc.reason == "") || (len(ready.Remarks) == 0) != ready.Ready {
				t.Fatalf("readiness %+v %v", ready, err)
			}
			_, end, err := r.p.Handover(context.Background(), "r1", press(r.mirror.q))
			if err != nil || (end == HandoverDone) != ready.Ready || (len(r.bank.prepared) == 1) != ready.Ready {
				t.Fatalf("handover %v %v, bank calls %d", end, err, len(r.bank.prepared))
			}
		})
	}
}

// TestHandoverManualThenSupplier: a request that needed no invoice becomes a
// supplier's in 1C without a status change; it is checked again, not paid.
func TestHandoverManualThenSupplier(t *testing.T) {
	r := observedRig(t, func(r *rig) {
		r.mirror.q.OperationKind = opTransfer
		r.parser.res = ParseResult{NotInvoice: true}
	})
	r.mirror.q.OperationKind = opSupplier
	ans, end, err := r.p.Handover(context.Background(), "r1", press(r.mirror.q))
	if err != nil || end != HandoverRefused || reasonOf(ans) != ReadyChanged || len(r.bank.prepared) != 0 {
		t.Fatalf("handover %+v %v %v", ans, end, err)
	}
	r.run(t, 1)
	if ready, _ := r.p.Readiness(context.Background(), "r1"); reasonOf(ready) != ReadyRemarks {
		t.Fatalf("readiness %+v", ready)
	}
}

func TestHandoverRemarksAreShownToOneC(t *testing.T) {
	r := observedRig(t, func(r *rig) { r.parser.res.Amount = field("200.00") })
	ready, _ := r.p.Readiness(context.Background(), "r1")
	if len(ready.Remarks) != 1 {
		t.Fatalf("remarks %+v", ready.Remarks)
	}
	m := ready.Remarks[0]
	if m.Field != FieldAmount || m.Title != "Сума" || m.Request != "1234.50" || m.Document == "" {
		t.Fatalf("remark %+v", m)
	}
}

func TestHandoverChangedAfterCheck(t *testing.T) {
	t.Run("1C sends other fields than were checked", func(t *testing.T) {
		r := observedRig(t, nil)
		in := press(r.mirror.q)
		in.Amount = "1300.00"
		ans, end, err := r.p.Handover(context.Background(), "r1", in)
		if err != nil || end != HandoverRefused || reasonOf(ans) != ReadyChanged || !slices.Equal(ans.Differs, []string{"Сумма"}) {
			t.Fatalf("answer %+v %v %v", ans, end, err)
		}
		if len(r.bank.prepared) != 0 {
			t.Fatal("sent")
		}
	})

	t.Run("the mirror changed since the check", func(t *testing.T) {
		r := observedRig(t, nil)
		r.mirror.q.Recipient = "ТОВ Ромашка"
		ready, _ := r.p.Readiness(context.Background(), "r1")
		if reasonOf(ready) != ReadyChanged {
			t.Fatalf("readiness %+v", ready)
		}
		if f := r.flow(t); f.Stage != StageCheck {
			t.Fatalf("not queued for a check: %+v", f)
		}
		ready, _ = r.p.Readiness(context.Background(), "r1")
		if reasonOf(ready) != ReadyChecking {
			t.Fatalf("while checking %+v", ready)
		}
		_, end, _ := r.p.Handover(context.Background(), "r1", press(r.mirror.q))
		if end != HandoverRefused || len(r.bank.prepared) != 0 {
			t.Fatalf("handed over while checking: %v", end)
		}
		r.run(t, 1)
		if _, end, _ := r.p.Handover(context.Background(), "r1", press(r.mirror.q)); end != HandoverDone || len(r.bank.prepared) != 1 {
			t.Fatalf("after the new check: %v, bank calls %d", end, len(r.bank.prepared))
		}
	})

	t.Run("1C's formatting is not a change", func(t *testing.T) {
		r := observedRig(t, nil)
		in := press(r.mirror.q)
		in.Amount, in.Currency = "1234.5", "UAH"
		in.Account = strings.ToLower(in.Account[:2]) + " " + in.Account[2:]
		in.Purpose = "  " + strings.ReplaceAll(in.Purpose, " ", "  ")
		if _, end, err := r.p.Handover(context.Background(), "r1", in); err != nil || end != HandoverDone {
			t.Fatalf("end %v %v", end, err)
		}
	})
}

func TestHandoverBankAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		end    HandoverStatus
		reason string
		event  string
	}{
		"unavailable": {err: &BankError{Code: BankUnavailable, Status: 502}, end: HandoverUnavailable, reason: ReadyBankUnavailable},
		"currency":    {err: &BankError{Code: BankCurrencyNotSupported, Status: 422}, end: HandoverRefused, reason: ReadyCurrency},
		"refused":     {err: &BankError{Code: BankRejected, Status: 422, Message: "receiver blocked"}, end: HandoverBankRefused, reason: ReadyBankError, event: EventBankError},
	} {
		t.Run(name, func(t *testing.T) {
			r := observedRig(t, nil)
			r.bank.prepareErr = tc.err
			ans, end, err := r.p.Handover(context.Background(), "r1", press(r.mirror.q))
			if err != nil || end != tc.end || reasonOf(ans) != tc.reason {
				t.Fatalf("answer %+v %v %v", ans, end, err)
			}
			if f := r.flow(t); f.Payment != nil || f.Handover != nil {
				t.Fatalf("flow %+v", f)
			}
			if tc.event != "" {
				ev := r.flows.last(tc.event)
				if ev.ActorRef != "emp-1" || !strings.Contains(ans.Reason.Text, "receiver blocked") {
					t.Fatalf("event %+v text %q", ev, ans.Reason.Text)
				}
			}
			r.bank.prepareErr = nil
			if _, end, _ := r.p.Handover(context.Background(), "r1", press(r.mirror.q)); end != HandoverDone {
				t.Fatalf("pressing again: %v", end)
			}
		})
	}
}

func TestReadinessOrder(t *testing.T) {
	checked := func(q Request) *Flow {
		now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
		return &Flow{Ref: q.Ref, Version: 2, Stage: StageIdle, Outcome: OutcomeObserved, Checked: checkedFingerprint(q), CheckedAt: &now}
	}
	acc := accountsCheck{accounts: []string{senderIBAN}}
	for name, tc := range map[string]struct {
		q    func(*Request)
		f    func(Request) *Flow
		acc  accountsCheck
		want string
	}{
		"ready":      {f: checked, acc: acc},
		"deleted":    {q: func(q *Request) { q.Active = false }, f: checked, acc: acc, want: ReadyDeleted},
		"paid in 1C": {q: func(q *Request) { q.Paid = true }, f: checked, acc: acc, want: ReadyPaid},
		"status":     {q: func(q *Request) { q.Status = "Утверждено" }, f: checked, acc: acc, want: ReadyStatus},
		"no flow":    {acc: acc, want: ReadyNotChecked},
		"never checked": {f: func(q Request) *Flow { return &Flow{Ref: q.Ref, Version: 1, Stage: StageIdle} },
			acc: acc, want: ReadyNotChecked},
		"checking": {f: func(q Request) *Flow { f := checked(q); f.Stage = StageCheck; return f }, acc: acc, want: ReadyChecking},
		"sender remark is read live": {f: func(q Request) *Flow {
			f := checked(q)
			f.Remarks = []Remark{{Field: FieldSender, Code: SenderNoAccess}}
			return f
		}, acc: acc},
		"currency":          {q: func(q *Request) { q.Currency = "EUR" }, f: checked, acc: acc, want: ReadyCurrency},
		"recipient IBAN":    {q: func(q *Request) { q.Account = "26001000000001" }, f: checked, acc: acc, want: ReadyRecipientIBAN},
		"purpose too short": {q: func(q *Request) { q.Purpose = "Оплата"[:4] }, f: checked, acc: acc, want: ReadyPurpose},
		"earlier live": {f: func(q Request) *Flow {
			f := checked(q)
			f.Payment = &BankPayment{Version: 1, BankState: "DRAFT"}
			return f
		}, acc: acc, want: ReadyEarlierLive},
		"earlier paid": {f: func(q Request) *Flow {
			f := checked(q)
			f.Payment = &BankPayment{Version: 1, BankStatus: "DONE"}
			return f
		}, acc: acc, want: ReadyPaidBefore},
		"earlier declined": {f: func(q Request) *Flow {
			f := checked(q)
			f.Payment = &BankPayment{Version: 1, BankStatus: "DECLINED"}
			return f
		}, acc: acc},
		"this one declined": {f: func(q Request) *Flow {
			f := checked(q)
			f.Payment = &BankPayment{Version: 2, BankStatus: "DECLINED"}
			return f
		}, acc: acc, want: ReadyDeclined},
		"sent beats a later status": {q: func(q *Request) { q.Status = "Оплачено" }, f: func(q Request) *Flow {
			f := checked(q)
			f.Payment = &BankPayment{Version: 2, BankState: "DRAFT"}
			return f
		}, acc: acc, want: ReadySent},
	} {
		t.Run(name, func(t *testing.T) {
			q := matchingRequest()
			var f *Flow
			if tc.f != nil {
				f = tc.f(q)
			}
			if tc.q != nil {
				tc.q(&q)
				if f != nil && f.Checked != "" {
					f.Checked = checkedFingerprint(q)
				}
			}
			got := readiness(q, f, tc.acc)
			if reasonOf(got) != tc.want || got.Ready != (tc.want == "") {
				t.Fatalf("got %+v, want %q", got.Reason, tc.want)
			}
			if got.Reason != nil && got.Reason.Text == "" {
				t.Fatalf("no text for %q", got.Reason.Code)
			}
		})
	}
}

func TestHandoverHandler(t *testing.T) {
	serve := func(h *HandoverHandler, method, ref, body string) *httptest.ResponseRecorder {
		rt := chi.NewRouter()
		rt.Get("/payment-requests/{ref}/bank", h.Ready)
		rt.Post("/payment-requests/{ref}/bank", h.Hand)
		req := httptest.NewRequest(method, "/payment-requests/"+ref+"/bank", strings.NewReader(body))
		w := httptest.NewRecorder()
		rt.ServeHTTP(w, req)
		return w
	}
	body := func(in HandoverRequest) string {
		b, _ := json.Marshal(in)
		return string(b)
	}

	if w := serve(NewHandoverHandler(nil), http.MethodGet, "r1", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("off: %d", w.Code)
	}
	r := observedRig(t, nil)
	h := NewHandoverHandler(r.p)
	if w := serve(h, http.MethodGet, "nope", ""); w.Code != http.StatusNotFound {
		t.Fatalf("unknown ref: %d", w.Code)
	}
	w := serve(h, http.MethodGet, "r1", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"МожноПередать":true`) {
		t.Fatalf("ready: %d %s", w.Code, w.Body)
	}
	in := press(r.mirror.q)
	in.User = ""
	if w := serve(h, http.MethodPost, "r1", body(in)); w.Code != http.StatusBadRequest {
		t.Fatalf("no user: %d", w.Code)
	}
	in = press(r.mirror.q)
	in.CashIBAN = "UA213052990000026001000000001"
	if w := serve(h, http.MethodPost, "r1", body(in)); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"Отличия":["КассаIBAN"]`) {
		t.Fatalf("changed: %d %s", w.Code, w.Body)
	}
	r.run(t, 1)
	w = serve(h, http.MethodPost, "r1", body(press(r.mirror.q)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"Код":"sent"`) {
		t.Fatalf("handed: %d %s", w.Code, w.Body)
	}
	if w := serve(h, http.MethodPost, "r1", `{"Пользователь":"x","Сотрудник_Key":"y","Лишнее":1}`); w.Code != http.StatusOK {
		t.Fatalf("an extra field is ignored: %d %s", w.Code, w.Body)
	}
	if w := serve(h, http.MethodPost, "r1", `{"Пользователь":`); w.Code != http.StatusBadRequest {
		t.Fatalf("broken body: %d", w.Code)
	}
}

func TestHandoverAmountAsOneCSendsIt(t *testing.T) {
	for _, raw := range []string{`1234.5`, `"1234.50"`, `"1 234,50"`} {
		var in HandoverRequest
		if err := json.Unmarshal([]byte(`{"Сумма":`+raw+`}`), &in); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		q := matchingRequest()
		if slices.Contains(in.differs(q), "Сумма") {
			t.Fatalf("%s read as %q", raw, in.Amount)
		}
	}
}

func TestHandoverEarlierPaymentStillPrepared(t *testing.T) {
	r := observedRig(t, nil)
	r.bank.prepareErr = &BankError{Code: BankAlreadyPrepared, Status: 409}
	ans, end, err := r.p.Handover(context.Background(), "r1", press(r.mirror.q))
	if err != nil || end != HandoverRefused || reasonOf(ans) != ReadyEarlierLive {
		t.Fatalf("answer %+v %v %v", ans, end, err)
	}
}

func TestHandoverUncheckedFlowIsChecked(t *testing.T) {
	r := observedRig(t, nil)
	f := r.flow(t)
	f.Checked, f.CheckedAt = "", nil
	_ = r.flows.Save(context.Background(), f)
	ready, _ := r.p.Readiness(context.Background(), "r1")
	if reasonOf(ready) != ReadyNotChecked {
		t.Fatalf("readiness %+v", ready)
	}
	if f := r.flow(t); f.Stage != StageCheck {
		t.Fatalf("not queued: %+v", f)
	}
	r.run(t, 1)
	if ready, _ := r.p.Readiness(context.Background(), "r1"); !ready.Ready {
		t.Fatalf("after the check %+v", ready.Reason)
	}

	t.Run("a request with no flow at all", func(t *testing.T) {
		r := newRig()
		r.p.Observing(true)
		if ready, _ := r.p.Readiness(context.Background(), "r1"); reasonOf(ready) != ReadyNotChecked {
			t.Fatalf("readiness %+v", ready)
		}
		r.run(t, 1)
		if ready, _ := r.p.Readiness(context.Background(), "r1"); !ready.Ready {
			t.Fatalf("after the check %+v", ready.Reason)
		}
	})
}

func TestHandoverStateReasonBeatsDiffers(t *testing.T) {
	for name, set := range map[string]func(*Request){
		"deleted":    func(q *Request) { q.Active = false },
		"paid in 1C": func(q *Request) { q.Paid = true },
		"status":     func(q *Request) { q.Status = "Оплачено" },
	} {
		t.Run(name, func(t *testing.T) {
			r := observedRig(t, nil)
			in := press(r.mirror.q)
			in.Amount = "1"
			set(&r.mirror.q)
			ans, end, _ := r.p.Handover(context.Background(), "r1", in)
			if end != HandoverRefused || reasonOf(ans) == ReadyChanged || len(r.bank.prepared) != 0 {
				t.Fatalf("answer %+v %v", ans.Reason, end)
			}
		})
	}
}

func TestHandoverMirrorBehindOneCIsNotRechecked(t *testing.T) {
	r := observedRig(t, nil)
	in := press(r.mirror.q)
	in.Purpose = "Оплата за рахунком № 17 від 01.12.2026, уточнено"
	if _, end, _ := r.p.Handover(context.Background(), "r1", in); end != HandoverRefused {
		t.Fatalf("end %v", end)
	}
	if f := r.flow(t); f.Stage != StageIdle {
		t.Fatalf("rechecked the same mirror: %+v", f)
	}
}

// While the worker holds the request, 1C is answered "checking" rather than
// kept waiting past its own timeout, and nothing goes to the bank.
func TestHandoverWhileTheWorkerHoldsTheRequest(t *testing.T) {
	r := observedRig(t, nil)
	unlock := r.p.lock("r1")
	defer unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	ready, err := r.p.Readiness(ctx, "r1")
	if err != nil || ready.Ready || reasonOf(ready) != ReadyChecking {
		t.Fatalf("readiness while busy %+v %v", ready, err)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel2()
	ans, end, err := r.p.Handover(ctx2, "r1", press(r.mirror.q))
	if err != nil || end != HandoverRefused || reasonOf(ans) != ReadyChecking || len(r.bank.prepared) != 0 {
		t.Fatalf("handover while busy %+v %v %v", ans, end, err)
	}
}
