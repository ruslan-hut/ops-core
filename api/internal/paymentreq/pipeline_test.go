package paymentreq

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type memFlows struct {
	mu     sync.Mutex
	flows  map[string]Flow
	events []Event
}

func newMemFlows() *memFlows { return &memFlows{flows: map[string]Flow{}} }

func (m *memFlows) Get(_ context.Context, ref string) (Flow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.flows[ref]
	if !ok {
		return Flow{}, errNoFlow
	}
	return f, nil
}

func (m *memFlows) Save(_ context.Context, f Flow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f.LeaseUntil = time.Time{}
	m.flows[f.Ref] = f
	return nil
}

func (m *memFlows) Claim(_ context.Context, now time.Time, lease time.Duration) (Flow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for ref, f := range m.flows {
		if f.due() && !f.NextAt.After(now) && !f.LeaseUntil.After(now) {
			f.LeaseUntil = now.Add(lease)
			m.flows[ref] = f
			return f, nil
		}
	}
	return Flow{}, errNoFlow
}

func (m *memFlows) Record(_ context.Context, e Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, e)
	return nil
}

func (m *memFlows) kinds() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, e := range m.events {
		out = append(out, e.Kind)
	}
	return out
}

func (m *memFlows) last(kind string) Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.events) - 1; i >= 0; i-- {
		if m.events[i].Kind == kind {
			return m.events[i]
		}
	}
	return Event{}
}

type memMirror struct{ q Request }

func (m *memMirror) Get(_ context.Context, ref string) (Request, error) {
	if ref != m.q.Ref {
		return Request{}, ErrNotFound
	}
	return m.q, nil
}

type fakeOneC struct {
	files     []DraftFile
	docErr    error
	reworkErr error
	reworks   []ReworkBody
}

func (f *fakeOneC) Document(context.Context, string) ([]DraftFile, error) { return f.files, f.docErr }
func (f *fakeOneC) Rework(_ context.Context, _ string, b ReworkBody) (ReworkResult, error) {
	if f.reworkErr != nil {
		return ReworkResult{}, f.reworkErr
	}
	f.reworks = append(f.reworks, b)
	return ReworkResult{Status: StatusRework}, nil
}

type fakeParser struct {
	res   ParseResult
	err   error
	sense PurposeSense
	// judged counts the model's purpose checks.
	judged int
	// read is the names of the files the last ReadInvoice got.
	read []string
}

func (f *fakeParser) ReadInvoice(_ context.Context, files []DraftFile, _, _ string) (ParseResult, error) {
	f.read = f.read[:0]
	for _, d := range files {
		f.read = append(f.read, d.Name)
	}
	return f.res, f.err
}

func (f *fakeParser) JudgePurpose(context.Context, string, ParseResult, string, string) PurposeSense {
	f.judged++
	return f.sense
}

type fakeBank struct {
	accounts    []string
	accountsErr error
	prepared    []BankPaymentRequest
	prepareErr  error
	state       BankPayment
	stateErr    error
}

func (f *fakeBank) Prepare(_ context.Context, b BankPaymentRequest) (BankPayment, error) {
	if f.prepareErr != nil {
		return BankPayment{}, f.prepareErr
	}
	f.prepared = append(f.prepared, b)
	return BankPayment{Version: b.Version, Stage: "prepared", BankState: "DRAFT"}, nil
}

func (f *fakeBank) Payment(context.Context, string, int) (BankPayment, error) {
	return f.state, f.stateErr
}

func (f *fakeBank) PaymentAccounts(context.Context) ([]string, error) {
	return f.accounts, f.accountsErr
}

type rig struct {
	p      *Pipeline
	flows  *memFlows
	mirror *memMirror
	onec   *fakeOneC
	parser *fakeParser
	bank   *fakeBank
	now    time.Time
}

func newRig() *rig {
	r := &rig{
		flows:  newMemFlows(),
		mirror: &memMirror{q: matchingRequest()},
		onec:   &fakeOneC{files: []DraftFile{{Name: "invoice.pdf", Data: []byte("%PDF")}}},
		parser: &fakeParser{res: matchingDoc()},
		bank:   &fakeBank{accounts: []string{senderIBAN}},
		now:    time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
	}
	r.p = NewPipeline(r.flows, r.mirror, r.onec, r.parser, r.bank, 20*time.Minute, 0)
	r.p.now = func() time.Time { return r.now }
	return r
}

// accept is 1C's push moving the request to ПринятоКОплате.
func (r *rig) accept(from string) {
	r.mirror.q.Status = StatusAccepted
	r.p.Observe(context.Background(), []StatusChange{{Ref: "r1", From: from, To: StatusAccepted}})
}

// run carries out every due step, moving the clock past each wait.
func (r *rig) run(t *testing.T, steps int) {
	t.Helper()
	for range steps {
		r.p.Drain(context.Background())
		r.now = r.now.Add(31 * time.Minute)
	}
}

func (r *rig) flow(t *testing.T) Flow {
	t.Helper()
	f, err := r.flows.Get(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestPipelineMatchGoesToBank(t *testing.T) {
	r := newRig()
	r.accept("Утверждено")
	r.run(t, 1)
	if len(r.bank.prepared) != 1 {
		t.Fatalf("bank calls %d", len(r.bank.prepared))
	}
	b := r.bank.prepared[0]
	if b.RequestID != "r1" || b.Version != 1 || b.Amount != 123450 || b.Currency != "UAH" ||
		b.Receiver.IBAN != reviewIBAN || b.Receiver.EDRPOU != reviewCode || b.Destination == "" {
		t.Fatalf("payment %+v", b)
	}
	if len(r.onec.reworks) != 0 {
		t.Fatal("returned a matching request")
	}
	f := r.flow(t)
	if f.Stage != StagePoll || f.Outcome != OutcomePrepared {
		t.Fatalf("flow %+v", f)
	}
	if !r.flows.last(EventCheck).Passed {
		t.Fatal("check not recorded as passed")
	}

	// The bank's state moves; the poll records it and stops at the end.
	r.bank.state = BankPayment{Version: 1, Stage: "prepared", BankState: "DECLINED"}
	r.run(t, 1)
	if f := r.flow(t); f.Stage != StageIdle || f.Outcome != OutcomeDeclined {
		t.Fatalf("after decline %+v", f)
	}
	if e := r.flows.last(EventBankState); e.BankState != "DECLINED" {
		t.Fatalf("state event %+v", e)
	}
}

func TestPipelineMismatchReturnsAndResubmits(t *testing.T) {
	r := newRig()
	r.parser.res.Amount = field("9999.00")
	r.accept("Утверждено")
	r.run(t, 1)
	if len(r.bank.prepared) != 0 {
		t.Fatal("a mismatching request reached the bank")
	}
	if len(r.onec.reworks) != 1 {
		t.Fatalf("reworks %d", len(r.onec.reworks))
	}
	rw := r.onec.reworks[0]
	if fields(rw.Discrepancies) != FieldAmount || rw.Actor == "" || rw.Comment == "" {
		t.Fatalf("rework %+v", rw)
	}
	if f := r.flow(t); f.Outcome != OutcomeReturned || f.Version != 1 {
		t.Fatalf("flow %+v", f)
	}

	// 1C's push of Доработка is the echo of OpsCore's own return.
	r.mirror.q.Status = StatusRework
	r.p.Observe(context.Background(), []StatusChange{{Ref: "r1", From: StatusAccepted, To: StatusRework}})
	if e := r.flows.last(EventStatus); e.Actor != ActorOpsCore {
		t.Fatalf("return echo actor %q", e.Actor)
	}

	// The author fixes it, finance accepts it again: a new submission.
	r.parser.res = matchingDoc()
	r.accept(StatusRework)
	r.run(t, 1)
	if e := r.flows.last(EventResubmitted); e.Version != 2 {
		t.Fatalf("resubmitted %+v", e)
	}
	if len(r.bank.prepared) != 1 || r.bank.prepared[0].Version != 2 {
		t.Fatalf("bank %+v", r.bank.prepared)
	}
}

func TestPipelineNoInvoice(t *testing.T) {
	for name, set := range map[string]func(*rig){
		"not readable":     func(r *rig) { r.parser.err = ErrNoDocument },
		"nothing parsed":   func(r *rig) { r.parser.res = ParseResult{Methods: []string{}} },
		"answer too large": func(r *rig) { r.onec.docErr = fmt.Errorf("%w: more", ErrOneCTooLarge) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig()
			set(r)
			r.accept("Утверждено")
			r.run(t, 2)
			if len(r.bank.prepared) != 0 || len(r.onec.reworks) != 1 {
				t.Fatalf("bank %d reworks %d", len(r.bank.prepared), len(r.onec.reworks))
			}
			if d := r.onec.reworks[0].Discrepancies; len(d) != 1 || d[0].Field != FieldDocument {
				t.Fatalf("discrepancies %+v", d)
			}
		})
	}
}

// TestPipelineManualControl: a request left without an invoice where none is
// demanded goes neither back to its author nor to the bank, and leaves no
// remark; the same document of a supplier's request is returned.
func TestPipelineManualControl(t *testing.T) {
	missing := func(r *rig) { r.onec.files = nil }
	notInvoice := func(r *rig) { r.parser.res = ParseResult{NotInvoice: true} }
	unreadable := func(r *rig) { r.parser.err = ErrNoDocument }
	for _, tc := range []struct {
		name, op string
		set      func(*rig)
		manual   string
	}{
		{"no file, supplier", opSupplier, missing, DocMissing},
		{"no file, transfer", opTransfer, missing, DocMissing},
		{"not an invoice, supplier", opSupplier, notInvoice, ""},
		{"not an invoice, transfer", opTransfer, notInvoice, DocNotInvoice},
		{"unreadable, supplier", opSupplier, unreadable, ""},
		{"unreadable, transfer", opTransfer, unreadable, DocUnreadable},
	} {
		for _, observe := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, observe %v", tc.name, observe), func(t *testing.T) {
				r := newRig()
				r.p.Observing(observe)
				r.mirror.q.OperationKind = tc.op
				tc.set(r)
				r.accept("Утверждено")
				r.run(t, 3)
				if len(r.bank.prepared) != 0 {
					t.Fatalf("bank calls %d", len(r.bank.prepared))
				}
				returned := tc.manual == "" && !observe
				if (len(r.onec.reworks) == 1) != returned {
					t.Fatalf("reworks %d", len(r.onec.reworks))
				}
				want := OutcomeManual
				switch {
				case observe:
					want = OutcomeObserved
				case returned:
					want = OutcomeReturned
				}
				f := r.flow(t)
				if f.Stage != StageIdle || f.Outcome != want || f.Manual != tc.manual || f.HasRemarks != (tc.manual == "") {
					t.Fatalf("flow %+v", f)
				}
				if ev := r.flows.last(EventCheck); ev.Passed || ev.Manual != tc.manual || (len(ev.Discrepancies) == 0) != (tc.manual != "") {
					t.Fatalf("check event %+v", ev)
				}
			})
		}
	}
}

// TestPipelineManualClears: the next check that finds an invoice drops the
// manual control.
func TestPipelineManualClears(t *testing.T) {
	r := newRig()
	r.p.Observing(true)
	files := r.onec.files
	r.onec.files = nil
	r.accept("Утверждено")
	r.run(t, 1)
	r.onec.files = files
	f, err := r.p.Recheck(context.Background(), "r1", "admin@example.com")
	if err != nil || f.Manual != "" || f.HasRemarks {
		t.Fatalf("flow %+v %v", f, err)
	}
}

func TestPipelineReadsOnlyTheInvoice(t *testing.T) {
	r := newRig()
	r.onec.files = []DraftFile{
		{Name: "old.pdf", Data: []byte("%PDF")},
		{Name: "invoice.pdf", Data: []byte("%PDF"), Kind: DocKindInvoice},
		{Name: "paid.pdf", Data: []byte("%PDF"), Kind: DocKindPayment},
		{Name: "act.pdf", Data: []byte("%PDF"), Kind: DocKindOther},
	}
	r.accept("Утверждено")
	r.run(t, 1)
	if got := strings.Join(r.parser.read, ","); got != "old.pdf,invoice.pdf" {
		t.Fatalf("read %q", got)
	}
}

func TestPipelineNoInvoiceAmongTheFiles(t *testing.T) {
	r := newRig()
	r.onec.files = []DraftFile{
		{Name: "paid.pdf", Data: []byte("%PDF"), Kind: DocKindPayment},
		{Name: "act.pdf", Data: []byte("%PDF"), Kind: DocKindOther},
	}
	r.accept("Утверждено")
	r.run(t, 2)
	if r.parser.read != nil {
		t.Fatalf("parser read %v", r.parser.read)
	}
	if f := r.flow(t); f.Manual != DocMissing || len(r.onec.reworks) != 0 {
		t.Fatalf("flow %+v reworks %d", f, len(r.onec.reworks))
	}
}

func TestPipelineOneCErrors(t *testing.T) {
	t.Run("rework method missing waits and retries", func(t *testing.T) {
		r := newRig()
		r.parser.res.IBAN = field(reviewIBANOther)
		r.onec.reworkErr = &OneCError{Status: http.StatusNotFound, Code: "GATEWAY"}
		r.accept("Утверждено")
		r.run(t, 4)
		f := r.flow(t)
		if f.Stage != StageRework || f.Wait != WaitRework || len(r.bank.prepared) != 0 {
			t.Fatalf("flow %+v bank %d", f, len(r.bank.prepared))
		}
		if n := slices.Index(r.flows.kinds(), EventWait); n < 0 || slices.Contains(r.flows.kinds()[n+1:], EventWait) {
			t.Fatalf("wait recorded %v", r.flows.kinds())
		}
		r.onec.reworkErr = nil
		r.run(t, 1)
		if f := r.flow(t); f.Outcome != OutcomeReturned {
			t.Fatalf("after 1C update %+v", f)
		}
	})
	t.Run("status changed in 1C", func(t *testing.T) {
		r := newRig()
		r.parser.res.Amount = field("1")
		r.onec.reworkErr = &OneCError{Status: http.StatusConflict, Code: "STATUS_CHANGED"}
		r.accept("Утверждено")
		r.run(t, 2)
		if f := r.flow(t); f.Stage != StageIdle || f.Outcome != OutcomeStale {
			t.Fatalf("flow %+v", f)
		}
		if len(r.bank.prepared) != 0 {
			t.Fatal("went to the bank")
		}
	})
	t.Run("document unavailable waits", func(t *testing.T) {
		r := newRig()
		r.onec.docErr = &UnavailableError{Reason: ReasonTimeout, Err: errors.New("x")}
		r.accept("Утверждено")
		r.run(t, 2)
		if f := r.flow(t); f.Stage != StageCheck || f.Wait != WaitDocument {
			t.Fatalf("flow %+v", f)
		}
	})
}

func TestPipelineBankErrors(t *testing.T) {
	cases := []struct {
		name    string
		err     *BankError
		stage   string
		outcome string
		event   string
	}{
		{"bank rejected", &BankError{Status: 422, Code: BankRejected}, StageIdle, OutcomeFailed, EventBankError},
		{"payment conflict", &BankError{Status: 409, Code: BankConflict}, StageIdle, OutcomeFailed, EventBankError},
		{"older payment still live", &BankError{Status: 409, Code: BankAlreadyPrepared}, StageBank, "", EventWait},
		{"bank gateway down", &BankError{Code: BankUnavailable}, StageBank, "", EventWait},
		{"currency", &BankError{Status: 422, Code: BankCurrencyNotSupported}, StageIdle, OutcomeManual, EventBankManual},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig()
			r.bank.prepareErr = tc.err
			r.accept("Утверждено")
			r.run(t, 2)
			f := r.flow(t)
			if f.Stage != tc.stage || f.Outcome != tc.outcome {
				t.Fatalf("flow %+v", f)
			}
			if e := r.flows.last(tc.event); e.Kind == "" {
				t.Fatalf("no %s in %v", tc.event, r.flows.kinds())
			}
		})
	}
}

func TestPipelineForeignCurrencyIsManual(t *testing.T) {
	r := newRig()
	r.mirror.q.Currency = "USD"
	r.parser.res.Currency = field("USD")
	r.accept("Утверждено")
	r.run(t, 2)
	if len(r.bank.prepared) != 0 {
		t.Fatal("a USD request reached the bank")
	}
	if e := r.flows.last(EventBankManual); e.Code != ManualCurrency {
		t.Fatalf("manual %+v", e)
	}
}

func TestPipelineStopsWhenRequestLeaves(t *testing.T) {
	r := newRig()
	r.accept("Утверждено")
	r.mirror.q.Status = "Отказано"
	r.p.Observe(context.Background(), []StatusChange{{Ref: "r1", From: StatusAccepted, To: "Отказано", ApproverRef: "e9"}})
	r.run(t, 2)
	if len(r.bank.prepared) != 0 || len(r.onec.reworks) != 0 {
		t.Fatal("acted on a request no longer accepted")
	}
	if f := r.flow(t); f.Outcome != OutcomeCancelled {
		t.Fatalf("flow %+v", f)
	}
	if e := r.flows.last(EventStatus); e.ActorRef != "e9" {
		t.Fatalf("decision actor %+v", e)
	}
}

func TestPipelineWaitsForTheModel(t *testing.T) {
	r := newRig()
	r.parser.res.Amount, r.parser.res.ModelSkipped = nil, "ai_rate_limited"
	r.accept("Утверждено")
	r.run(t, 1)
	if f := r.flow(t); f.Stage != StageCheck || f.Wait != WaitAI || len(r.bank.prepared) != 0 {
		t.Fatalf("flow %+v", f)
	}
}

func TestPipelineRechecksWhenRequestChanged(t *testing.T) {
	r := newRig()
	r.bank.prepareErr = &BankError{Code: BankUnavailable}
	r.accept("Утверждено")
	r.run(t, 1)
	// 1C edits the amount without a status change while the bank is down.
	r.mirror.q.Amount = "9999.00"
	r.bank.prepareErr = nil
	r.run(t, 2)
	if len(r.bank.prepared) != 0 {
		t.Fatalf("unchecked data reached the bank: %+v", r.bank.prepared)
	}
	if len(r.onec.reworks) != 1 || fields(r.onec.reworks[0].Discrepancies) != FieldAmount {
		t.Fatalf("reworks %+v", r.onec.reworks)
	}
}

func TestPipelineEarlierSubmission(t *testing.T) {
	cases := []struct {
		name  string
		state BankPayment
		stage string
		code  string
	}{
		{"paid before", BankPayment{Version: 1, BankState: "IN_STATEMENT", BankStatus: "DONE"}, StageIdle, ManualPaidBefore},
		{"still on signing", BankPayment{Version: 1, BankState: "DRAFT"}, StageBank, ""},
		{"declined", BankPayment{Version: 1, BankState: "DECLINED"}, StagePoll, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig()
			r.accept("Утверждено")
			r.run(t, 1)
			// Finance returns it in 1C, the author resubmits.
			r.p.Observe(context.Background(), []StatusChange{{Ref: "r1", From: StatusAccepted, To: StatusRework}})
			r.bank.state = tc.state
			r.accept(StatusRework)
			r.run(t, 1)
			f := r.flow(t)
			if f.Version != 2 || f.Stage != tc.stage {
				t.Fatalf("flow %+v", f)
			}
			if tc.code != "" && r.flows.last(EventBankManual).Code != tc.code {
				t.Fatalf("events %v", r.flows.kinds())
			}
			wantPrepared := 1
			if tc.stage == StagePoll {
				wantPrepared = 2
			}
			if len(r.bank.prepared) != wantPrepared {
				t.Fatalf("prepared %d", len(r.bank.prepared))
			}
		})
	}
}

func TestPipelineResubmissionOutOfOrder(t *testing.T) {
	r := newRig()
	r.parser.res.Amount = field("1")
	r.accept("Утверждено")
	r.run(t, 1)
	// The Доработка push is lost behind the next Accepted: From still says it.
	r.parser.res = matchingDoc()
	r.accept(StatusRework)
	r.run(t, 1)
	if e := r.flows.last(EventResubmitted); e.Version != 2 {
		t.Fatalf("events %v", r.flows.kinds())
	}
}

func TestPipelineReworkNotFoundIsFinal(t *testing.T) {
	r := newRig()
	r.parser.res.Amount = field("1")
	r.onec.reworkErr = &OneCError{Status: http.StatusNotFound, Code: "NOT_FOUND"}
	r.accept("Утверждено")
	r.run(t, 1)
	if f := r.flow(t); f.Stage != StageIdle || f.Outcome != OutcomeFailed {
		t.Fatalf("flow %+v", f)
	}
}

func TestPipelineObserveActsOnNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		set     func(*rig)
		remarks string
	}{
		"match":            {set: func(*rig) {}},
		"amount differs":   {set: func(r *rig) { r.parser.res.Amount = field("200.00") }, remarks: FieldAmount},
		"no invoice":       {set: func(r *rig) { r.parser.err = ErrNoDocument }, remarks: FieldDocument},
		"sender no access": {set: func(r *rig) { r.bank.accounts = []string{"UA213052990000026001000000001"} }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig()
			r.p.Observing(true)
			tc.set(r)
			r.accept("Утверждено")
			r.run(t, 2)
			if len(r.onec.reworks) != 0 || len(r.bank.prepared) != 0 {
				t.Fatalf("observation acted: reworks %d bank %d", len(r.onec.reworks), len(r.bank.prepared))
			}
			f := r.flow(t)
			if f.Stage != StageIdle || f.Outcome != OutcomeObserved {
				t.Fatalf("flow %+v", f)
			}
			var got []string
			for _, m := range f.Remarks {
				got = append(got, m.Field)
			}
			if strings.Join(got, ",") != tc.remarks || f.HasRemarks != (tc.remarks != "") {
				t.Fatalf("remarks %+v has %v", f.Remarks, f.HasRemarks)
			}
			ev := r.flows.last(EventCheck)
			if !ev.Observed || ev.Passed != (tc.remarks == "") {
				t.Fatalf("check event %+v", ev)
			}
		})
	}
}

func TestPipelineObserveKeepsInvoiceValues(t *testing.T) {
	r := newRig()
	r.p.Observing(true)
	r.parser.res.Amount = field("200.00")
	r.accept("Утверждено")
	r.run(t, 1)
	f := r.flow(t)
	want := Remark{Field: FieldAmount, Request: "1234.50", Document: "200.00"}
	if len(f.Remarks) != 1 || f.Remarks[0] != want {
		t.Fatalf("remarks %+v", f.Remarks)
	}
	// A new submission is checked afresh and clears what no longer holds.
	r.parser.res = matchingDoc()
	r.mirror.q.Status = StatusRework
	r.p.Observe(context.Background(), []StatusChange{{Ref: "r1", From: StatusAccepted, To: StatusRework}})
	r.accept(StatusRework)
	r.run(t, 1)
	if f := r.flow(t); f.HasRemarks || len(f.Remarks) != 0 {
		t.Fatalf("after recheck %+v", f)
	}
}

func TestPipelineSenderCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		set      func(*rig)
		noAccess bool
		note     bool
		cash     bool
		await    bool
	}{
		"cash in hand":         {set: func(r *rig) { r.mirror.q.CashIBAN = "" }, cash: true},
		"no access":            {set: func(r *rig) { r.bank.accounts = nil }, noAccess: true},
		"1C sent no cash desk": {set: func(r *rig) { r.mirror.q.CashRef, r.mirror.q.Cash, r.mirror.q.CashIBAN = "", "", "" }, note: true},
		"accounts unreadable":  {set: func(r *rig) { r.bank.accountsErr = &BankError{Code: BankUnavailable} }, await: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig()
			tc.set(r)
			r.accept("Утверждено")
			r.run(t, 1)
			if len(r.bank.prepared) != 0 || len(r.onec.reworks) != 0 {
				t.Fatalf("acted: bank %d reworks %d", len(r.bank.prepared), len(r.onec.reworks))
			}
			f := r.flow(t)
			if tc.await {
				if f.Stage != StageCheck || f.Wait != WaitBank {
					t.Fatalf("flow %+v", f)
				}
				return
			}
			if f.Outcome != OutcomeManual || r.flows.last(EventBankManual).Code != ManualSender {
				t.Fatalf("flow %+v", f)
			}
			if tc.cash {
				it := f.Items[len(f.Items)-1]
				if f.HasRemarks || it.Field != FieldSender || it.State != ItemOK || it.Code != SenderCash || it.Request != "МОНОБАНК UAH" {
					t.Fatalf("cash in hand: remarks %+v item %+v", f.Remarks, it)
				}
				for _, it := range f.Items {
					if it.Field == FieldIBAN || it.Field == FieldBank {
						t.Fatalf("bank details checked for cash: %+v", f.Items)
					}
				}
				return
			}
			if tc.note {
				if f.HasRemarks || !slices.Contains(r.flows.last(EventCheck).Notes, Note{Kind: NoteNotInRequest, Field: FieldSender}) {
					t.Fatalf("no cash desk: remarks %+v event %+v", f.Remarks, r.flows.last(EventCheck))
				}
				return
			}
			ev := r.flows.last(EventCheck)
			if !tc.noAccess || f.HasRemarks || len(f.Remarks) != 0 || len(ev.Remarks) != 0 || !ev.Passed {
				t.Fatalf("no access: remarks %+v event %+v", f.Remarks, ev)
			}
			if len(f.Items) == 0 || slices.ContainsFunc(f.Items, func(it CheckItem) bool { return it.Field == FieldSender }) {
				t.Fatalf("no access: items %+v", f.Items)
			}
		})
	}
}

func TestPipelineSendsSenderIBAN(t *testing.T) {
	r := newRig()
	r.mirror.q.CashIBAN = "ua05 3220 0100 0002 6001 7000 0017 7"
	r.accept("Утверждено")
	r.run(t, 1)
	if len(r.bank.prepared) != 1 || r.bank.prepared[0].SenderIBAN != senderIBAN {
		t.Fatalf("bank %+v", r.bank.prepared)
	}
}

func TestPipelineRecheckActsOnNothing(t *testing.T) {
	r := newRig()
	r.accept("Утверждено")
	r.run(t, 1)
	before := r.flow(t)
	if before.Stage != StagePoll {
		t.Fatalf("setup %+v", before)
	}

	// The same request, read again on demand with a different invoice: remarks
	// change, the flow's own state and the bank do not.
	r.parser.res.Amount = field("200.00")
	f, err := r.p.Recheck(context.Background(), "r1", "admin@x")
	if err != nil {
		t.Fatal(err)
	}
	if f.Stage != before.Stage || f.Outcome != before.Outcome || f.Payment == nil || !f.HasRemarks {
		t.Fatalf("after recheck %+v", f)
	}
	if len(r.bank.prepared) != 1 || len(r.onec.reworks) != 0 {
		t.Fatalf("acted: bank %d reworks %d", len(r.bank.prepared), len(r.onec.reworks))
	}
	if e := r.flows.last(EventCheck); !e.Observed || e.Passed || e.Rechecked != "admin@x" {
		t.Fatalf("event %+v", e)
	}

	// A request the check never saw gets a flow that waits for 1C.
	r.mirror.q.Ref = "r2"
	if f, err := r.p.Recheck(context.Background(), "r2", "admin@x"); err != nil || f.Stage != StageIdle || f.due() {
		t.Fatalf("new %+v %v", f, err)
	}
	r.onec.docErr = &UnavailableError{Reason: ReasonUnreachable}
	var we *RecheckWaitError
	if _, err := r.p.Recheck(context.Background(), "r2", "admin@x"); !errors.As(err, &we) || we.Reason != WaitDocument {
		t.Fatalf("1C down %v", err)
	}
	if _, err := r.p.Recheck(context.Background(), "nope", "admin@x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown %v", err)
	}
}

func TestPipelineObserveStopsFlowsLeftByAct(t *testing.T) {
	for _, stage := range []string{StageRework, StageBank} {
		t.Run(stage, func(t *testing.T) {
			r := newRig()
			v := NoInvoice(DocUnreadable, opSupplier)
			_ = r.flows.Save(context.Background(), Flow{Ref: "r1", Version: 1, Stage: stage, NextAt: r.now, Verdict: &v,
				Checked: checkedFingerprint(r.mirror.q)})
			r.p.Observing(true)
			r.run(t, 2)
			if len(r.onec.reworks) != 0 || len(r.bank.prepared) != 0 {
				t.Fatalf("acted: reworks %d bank %d", len(r.onec.reworks), len(r.bank.prepared))
			}
			if f := r.flow(t); f.Stage != StageIdle {
				t.Fatalf("flow %+v", f)
			}
		})
	}
}

func TestPipelineMismatchReturnsWhenAccountsUnreadable(t *testing.T) {
	r := newRig()
	r.bank.accountsErr = &BankError{Code: BankUnavailable}
	r.parser.res.Amount = field("200.00")
	r.accept("Утверждено")
	r.run(t, 1)
	if len(r.onec.reworks) != 1 {
		t.Fatalf("reworks %d, flow %+v", len(r.onec.reworks), r.flow(t))
	}
}

// TestPipelinePurposeWaitsForModel: in act mode a purpose left unjudged only
// because the model is out waits for it instead of reaching the bank;
// observation records it as not checked.
func TestPipelinePurposeWaitsForModel(t *testing.T) {
	r := newRig()
	r.parser.sense = PurposeSense{Skipped: "ai_rate_limited"}
	r.accept("Утверждено")
	r.p.Drain(context.Background())
	if len(r.bank.prepared) != 0 {
		t.Fatal("an unjudged purpose reached the bank")
	}
	if f := r.flow(t); f.Stage != StageCheck || f.Wait != WaitAI {
		t.Fatalf("flow %+v", f)
	}
	r.parser.sense = agreed
	r.now = r.now.Add(31 * time.Minute)
	r.run(t, 1)
	if len(r.bank.prepared) != 1 {
		t.Fatalf("bank %d after the model came back", len(r.bank.prepared))
	}

	o := newRig()
	o.p.Observing(true)
	o.parser.sense = PurposeSense{Skipped: "ai_rate_limited"}
	o.accept("Утверждено")
	o.run(t, 1)
	f := o.flow(t)
	if f.Outcome != OutcomeObserved || f.HasRemarks {
		t.Fatalf("observed flow %+v", f)
	}
	for _, it := range f.Items {
		if it.Field == FieldPurposeSubject && (it.State != ItemNotChecked || it.Note != NoteNotChecked) {
			t.Fatalf("subject item %+v", it)
		}
	}
}
