package paymentreq

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Pipeline is the automatic processing of accepted requests (T22fd2e41):
// when 1C moves a request to ПринятоКОплате, its invoice is read and compared
// with it; a mismatch returns it to the author in 1C (Доработка), a match
// sends it to the bank gateway as a monobank payment prepared for signing, whose
// state is then polled until the bank has decided. Every step lands in the
// request's history.
//
// Nothing reaches the bank unless the request is still ПринятоКОплате in the
// mirror, its invoice was read and matched, and its cash desk is an account
// the bank gateway may pay from.
//
// In observation mode (T6e22eacf) the check runs and its remarks are kept on
// the request, but nothing goes back to 1C and nothing reaches the bank.
type Pipeline struct {
	flows  flowStore
	mirror mirrorReader
	onec   onecReviewer
	parser docReader
	bank   bankGateway
	poll   time.Duration
	lease  time.Duration
	now    func() time.Time
	locks  sync.Map
	// observe: check only, act on nothing.
	observeOnly bool
	// docs keeps the invoice files a check reads, for the request's page.
	docs docKeeper
}

type docKeeper interface {
	Put(ctx context.Context, q Request, got []DraftFile) error
}

// WithDocs keeps the files each check reads from 1C, so the request's page
// shows them without asking 1C again.
func (p *Pipeline) WithDocs(d docKeeper) *Pipeline {
	p.docs = d
	return p
}

type flowStore interface {
	Get(ctx context.Context, ref string) (Flow, error)
	Save(ctx context.Context, f Flow) error
	Claim(ctx context.Context, now time.Time, lease time.Duration) (Flow, error)
	Record(ctx context.Context, e Event) error
}

type mirrorReader interface {
	Get(ctx context.Context, ref string) (Request, error)
}

type onecReviewer interface {
	Document(ctx context.Context, ref string) ([]DraftFile, error)
	Rework(ctx context.Context, ref string, body ReworkBody) (ReworkResult, error)
}

type docReader interface {
	ReadInvoice(ctx context.Context, files []DraftFile, actor, ref string) (ParseResult, error)
	JudgePurpose(ctx context.Context, purpose string, doc ParseResult, actor, ref string) PurposeSense
}

type bankGateway interface {
	Prepare(ctx context.Context, body BankPaymentRequest) (BankPayment, error)
	Payment(ctx context.Context, requestID string, version int) (BankPayment, error)
	PaymentAccounts(ctx context.Context) ([]string, error)
}

// Defaults of the pipeline's timing.
const (
	DefaultBankPoll = 20 * time.Minute
	// pollFor is how long a prepared payment is polled before the flow
	// stops asking: monobank keeps an unsigned draft, nobody else would.
	pollFor = 30 * 24 * time.Hour
	// returnedWindow is how long a Доработка arriving from 1C is taken as
	// the echo of OpsCore's own return.
	returnedWindow = time.Hour
	reworkActor    = "OpsCore"
	parseActor     = "opscore-check"
)

// Reasons a stage waits, recorded once per stage in the history.
const (
	WaitDocument = "document_unavailable"
	WaitParser   = "parser_busy"
	WaitAI       = "ai_unavailable"
	WaitRework   = "rework_unavailable"
	WaitBank     = "bank_unavailable"
	// WaitChanged: 1C changed the request after the check; it is checked again.
	WaitChanged = "changed_after_check"
	// WaitEarlierLive: the payment of an earlier submission is still live.
	WaitEarlierLive = "earlier_payment_live"
)

// NewPipeline wires the pipeline. poll is the interval between bank state
// reads; lease must exceed the slowest step (a 1C call plus a parse).
func NewPipeline(flows flowStore, mirror mirrorReader, onec onecReviewer, parser docReader, bank bankGateway, poll, lease time.Duration) *Pipeline {
	if poll <= 0 {
		poll = DefaultBankPoll
	}
	if lease < 5*time.Minute {
		lease = 5 * time.Minute
	}
	return &Pipeline{flows: flows, mirror: mirror, onec: onec, parser: parser, bank: bank,
		poll: poll, lease: lease, now: func() time.Time { return time.Now().UTC() }}
}

// Observing switches observation mode on or off.
func (p *Pipeline) Observing(on bool) *Pipeline {
	p.observeOnly = on
	return p
}

// lock serialises everything done to one request's flow: a push and the
// worker. The API runs as one process (CLAUDE.md, handler conventions).
func (p *Pipeline) lock(ref string) func() {
	mu := p.mutex(ref)
	mu.Lock()
	return mu.Unlock
}

// handoverWait is how long 1C's hand-over calls wait for the request's lock
// before answering "checking": the worker may hold it through a document
// check or a bank call, longer than 1C waits for an answer.
const handoverWait = 5 * time.Second

// lockWithin is lock that gives up after d or when ctx ends.
func (p *Pipeline) lockWithin(ctx context.Context, ref string, d time.Duration) (func(), bool) {
	mu := p.mutex(ref)
	if mu.TryLock() {
		return mu.Unlock, true
	}
	deadline := time.NewTimer(d)
	defer deadline.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, false
		case <-deadline.C:
			return nil, false
		case <-tick.C:
			if mu.TryLock() {
				return mu.Unlock, true
			}
		}
	}
}

func (p *Pipeline) mutex(ref string) *sync.Mutex {
	m, _ := p.locks.LoadOrStore(ref, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// Observe takes status changes from 1C: it records them in the history and
// starts, restarts or stops the automatic processing. Errors are logged.
func (p *Pipeline) Observe(ctx context.Context, changes []StatusChange) {
	for _, c := range changes {
		if err := p.ObserveOne(ctx, c); err != nil {
			slog.Error("paymentreq.flow_observe_failed", "ref", c.Ref, "err", err)
		}
	}
}

// ObserveOne is Observe for one change. A change with an outbox id that the
// flow has already applied is skipped, so a repeated delivery is harmless.
func (p *Pipeline) ObserveOne(ctx context.Context, c StatusChange) error {
	defer p.lock(c.Ref)()
	now := p.now()
	f, err := p.flows.Get(ctx, c.Ref)
	exists := err == nil
	if err != nil && !errors.Is(err, errNoFlow) {
		return err
	}
	if exists && c.ID != "" && f.LastChange == c.ID {
		return nil
	}

	ev := statusEvent(c, now)
	if c.To == StatusRework && exists && f.ReturnedAt != nil && now.Sub(*f.ReturnedAt) < returnedWindow {
		ev.Actor = ActorOpsCore
	}
	if err := recordOnce(ctx, p.flows, ev); err != nil {
		return err
	}

	switch {
	case c.Deleted:
		if !exists || !f.due() || f.Stage == StagePoll {
			return nil
		}
		p.idle(&f, OutcomeCancelled, now)
	case c.To == StatusAccepted:
		if !exists {
			f = Flow{Ref: c.Ref, Version: 1}
		} else if f.Reworked || c.From == StatusRework {
			// From Доработка is a resubmission even when the Доработка push
			// itself was handled after this one: the hook runs per push.
			f.Version++
			if err := p.flows.Record(ctx, Event{Ref: c.Ref, At: now, Kind: EventResubmitted, Actor: ActorOneC, Version: f.Version}); err != nil {
				return err
			}
		}
		f.Reworked, f.Verdict, f.DocName, f.Outcome, f.Checked = false, nil, "", "", ""
		p.enter(&f, StageCheck, now)
	case !exists:
		return nil
	case c.To == StatusRework:
		f.Reworked = true
		if f.due() && f.Stage != StagePoll {
			p.idle(&f, OutcomeCancelled, now)
		}
	default:
		// The request left ПринятоКОплате: no check, return or payment is
		// made for it any more. A payment already prepared is still polled.
		if f.due() && f.Stage != StagePoll {
			p.idle(&f, OutcomeCancelled, now)
		}
	}
	f.UpdatedAt = now
	if c.ID != "" {
		f.LastChange = c.ID
	}
	return p.flows.Save(ctx, f)
}

// statusEvent is the history entry of one status change from 1C. A change
// from the outbox gives the event its id and the push's time, so delivering
// it again writes the same event.
func statusEvent(c StatusChange, now time.Time) Event {
	if !c.At.IsZero() {
		now = c.At
	}
	ev := Event{Ref: c.Ref, At: now, Kind: EventStatus, Actor: ActorOneC, From: c.From, To: c.To, Comment: c.Comment}
	if id, err := bson.ObjectIDFromHex(c.ID); err == nil {
		ev.ID = id
	}
	switch {
	case c.Deleted:
		ev.Kind, ev.From, ev.To = EventDeleted, "", ""
	case c.To == statusApproved || c.To == statusRefused:
		// 1C does not say who moved a status; the decision is the named
		// approver's, so the history names them.
		ev.ActorRef = c.ApproverRef
	}
	return ev
}

// The approver's decisions among 1C's statuses.
const (
	statusApproved = "Утверждено"
	statusRefused  = "Отказано"
)

// Record keeps the history of the changes without acting on them: the check
// is switched off, the statuses are still worth a record.
func (p *Pipeline) Record(ctx context.Context, changes []StatusChange) {
	for _, c := range changes {
		if err := p.RecordOne(ctx, c); err != nil {
			slog.Error("paymentreq.history_record_failed", "ref", c.Ref, "err", err)
		}
	}
}

// RecordOne is Record for one change; a repeat of a recorded change is not
// an error.
func (p *Pipeline) RecordOne(ctx context.Context, c StatusChange) error {
	return recordOnce(ctx, p.flows, statusEvent(c, p.now()))
}

func (p *Pipeline) enter(f *Flow, stage string, now time.Time) {
	f.Stage, f.StageAt, f.NextAt, f.Attempts, f.Wait = stage, now, now, 0, ""
}

func (p *Pipeline) idle(f *Flow, outcome string, now time.Time) {
	f.Stage, f.Outcome, f.StageAt, f.NextAt, f.Attempts, f.Wait = StageIdle, outcome, now, time.Time{}, 0, ""
}

// Run works off due flows until ctx is cancelled.
func (p *Pipeline) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.Drain(ctx)
		}
	}
}

// Drain carries out every flow due now.
func (p *Pipeline) Drain(ctx context.Context) {
	for ctx.Err() == nil {
		f, err := p.flows.Claim(ctx, p.now(), p.lease)
		if errors.Is(err, errNoFlow) {
			return
		}
		if err != nil {
			slog.Error("paymentreq.flow_claim_failed", "err", err)
			return
		}
		if err := p.Step(ctx, f.Ref); err != nil {
			slog.Error("paymentreq.flow_step_failed", "ref", f.Ref, "stage", f.Stage, "err", err)
		}
	}
}

// Step carries out the flow's current stage once. Only a store failure is an
// error; 1C's, the parser's and the bank's answers end up in the history.
func (p *Pipeline) Step(ctx context.Context, ref string) error {
	defer p.lock(ref)()
	f, err := p.flows.Get(ctx, ref)
	if err != nil {
		return err
	}
	if !f.due() {
		return nil
	}
	f.Attempts++
	var events []Event
	if p.observeOnly && (f.Stage == StageRework || f.Stage == StageBank) {
		// Left from a run in act mode: observation returns nothing and pays
		// nothing, so the round ends here with its remarks as they are.
		slog.Info("paymentreq.flow_observe_stopped", "ref", ref, "stage", f.Stage)
		f.Stage = StageIdle
	}
	switch f.Stage {
	case StageCheck:
		events = p.check(ctx, &f)
	case StageRework:
		events = p.rework(ctx, &f)
	case StageBank:
		events = p.toBank(ctx, &f)
	case StagePoll:
		events = p.pollBank(ctx, &f)
	}
	// The outcome is written even when the caller's context ends, or the
	// flow would sit leased with its result lost.
	rec, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	// The state first: a lost history line is better than a call to 1C or
	// the bank repeated because the step looked undone.
	f.UpdatedAt = p.now()
	if err := p.flows.Save(rec, f); err != nil {
		return err
	}
	for _, e := range events {
		e.Ref = ref
		if e.At.IsZero() {
			e.At = p.now()
		}
		if e.Actor == "" {
			e.Actor = ActorOpsCore
		}
		if err := p.flows.Record(rec, e); err != nil {
			return err
		}
	}
	return nil
}

// wait schedules a retry; the history hears of the reason once per stage.
func (p *Pipeline) wait(f *Flow, reason, detail string, after time.Duration) []Event {
	if after <= 0 {
		after = retryDelay(f.Attempts)
	}
	f.NextAt = p.now().Add(after)
	if f.Wait == reason {
		return nil
	}
	f.Wait = reason
	return []Event{{Kind: EventWait, Version: f.Version, Code: reason, Detail: detail}}
}

// stillAccepted is whether the mirror still has the request live in
// ПринятоКОплате; anything else ends the round.
func (p *Pipeline) stillAccepted(ctx context.Context, f *Flow) (Request, bool, error) {
	q, err := p.mirror.Get(ctx, f.Ref)
	if errors.Is(err, ErrNotFound) {
		return Request{}, false, nil
	}
	if err != nil {
		return Request{}, false, err
	}
	return q, q.Active && q.Status == StatusAccepted, nil
}

func (p *Pipeline) check(ctx context.Context, f *Flow) []Event {
	q, ok, err := p.stillAccepted(ctx, f)
	if err != nil {
		return p.wait(f, WaitDocument, "mirror", 0)
	}
	if !ok {
		p.idle(f, OutcomeCancelled, p.now())
		return nil
	}
	in := p.inspect(ctx, q, p.observeOnly)
	switch {
	case in.notFound:
		p.idle(f, OutcomeFailed, p.now())
		return []Event{{Kind: EventCheck, Version: f.Version, Code: "not_found_in_1c"}}
	case in.wait != "":
		return p.wait(f, in.wait, in.detail, in.after)
	}
	if in.docName != "" {
		f.DocName = in.docName
	}
	ev := in.record(f, p.observeOnly)
	now := p.now()
	f.Checked, f.CheckedAt = checkedFingerprint(q), &now
	switch {
	case p.observeOnly:
		p.idle(f, OutcomeObserved, now)
	case in.v.Manual != "":
		// No invoice, and none demanded: neither the author's to fix nor
		// the bank's to receive by itself.
		p.idle(f, OutcomeManual, now)
	case !in.v.Passed():
		v := in.v
		f.Verdict = &v
		p.enter(f, StageRework, now)
	case in.noAccess || q.CashIBAN == "":
		// The invoice matches, the account the money would leave from does
		// not do for the bank: not the author's to fix, so no return.
		p.idle(f, OutcomeManual, now)
		return []Event{ev, {Kind: EventBankManual, Version: f.Version, Code: ManualSender}}
	default:
		p.enter(f, StageBank, now)
	}
	return []Event{ev}
}

// inspection is what checking a request against its invoice and its cash desk
// found, or why it could not finish.
type inspection struct {
	v       Verdict
	methods []string
	docName string
	// noAccess: the bank gateway may not pay from the cash desk's account. Nothing is
	// wrong with the request, so it is no remark; people pay it by hand.
	noAccess bool
	// notFound: 1C has no such request.
	notFound bool
	// wait is why it could not finish now; detail and after go with it.
	wait, detail string
	after        time.Duration
}

// inspect reads the request's invoice from 1C, compares it with the request
// and checks the cash desk. It changes nothing. With observe, accounts that
// cannot be read are a note rather than a reason to wait.
func (p *Pipeline) inspect(ctx context.Context, q Request, observe bool) inspection {
	var in inspection
	files, err := p.onec.Document(ctx, q.Ref)
	var oe *OneCError
	// tooLarge: asking again gets the same answer, so it is a result, not a wait.
	tooLarge := errors.Is(err, ErrOneCTooLarge)
	switch {
	case errors.As(err, &oe) && oe.Code == "NOT_FOUND":
		in.notFound = true
		return in
	case tooLarge:
		slog.Warn("paymentreq.flow_document_too_large", "ref", q.Ref, "err", err)
	case err != nil:
		slog.Warn("paymentreq.flow_document_unavailable", "ref", q.Ref, "err", err)
		in.wait, in.detail = WaitDocument, onecReason(err)
		return in
	}
	if p.docs != nil && !tooLarge {
		if err := p.docs.Put(ctx, q, files); err != nil {
			slog.Warn("paymentreq.flow_doc_keep_failed", "ref", q.Ref, "err", err)
		}
	}
	// A payment instruction attached after the money left carries the same
	// sum, payee and IBAN: it is never read as the invoice.
	files = invoiceFiles(files)
	switch {
	case tooLarge:
		in.v = NoInvoice(DocTooLarge, q.OperationKind)
	case len(files) == 0:
		in.v = NoInvoice(DocMissing, q.OperationKind)
	default:
		res, err := p.parser.ReadInvoice(ctx, files, parseActor, q.Ref)
		switch {
		case errors.Is(err, ErrNoDocument):
			in.v = NoInvoice(DocUnreadable, q.OperationKind)
		case errors.Is(err, ErrBusy):
			in.wait = WaitParser
			return in
		case err != nil:
			slog.Error("paymentreq.flow_parse_failed", "ref", q.Ref, "err", err)
			in.wait = WaitParser
			return in
		case res.needsModel() && modelTransient(res.ModelSkipped):
			// The model was needed and is out for now: a field left unread
			// only because of that would pass a request unchecked.
			in.wait, in.detail, in.after = WaitAI, res.ModelSkipped, 30*time.Minute
			return in
		default:
			sense := p.parser.JudgePurpose(ctx, q.Purpose, res, parseActor, q.Ref)
			if !observe && (modelTransient(res.ModelSkipped) || modelTransient(sense.Skipped)) {
				// What the purpose pays for is unchecked only because the
				// model is out: a request on its way to the bank waits.
				in.wait, in.detail, in.after = WaitAI, res.ModelSkipped+sense.Skipped, 30*time.Minute
				return in
			}
			in.v = Compare(q, res, sense)
			in.methods = res.Methods
			if res.RecipientName != nil {
				in.docName = res.RecipientName.Value
			}
		}
	}
	noAccess, notes, err := p.senderCheck(ctx, q)
	switch {
	case err == nil:
	case observe || !in.v.Passed():
		// A mismatching invoice goes back to its author whatever the
		// accounts say; only a request on its way to the bank waits for them.
		notes = []Note{{Kind: NoteNotChecked, Field: FieldSender}}
	default:
		slog.Warn("paymentreq.flow_accounts_unavailable", "ref", q.Ref, "err", err)
		in.wait, in.detail = WaitBank, bankReason(err)
		return in
	}
	in.v.Notes = append(in.v.Notes, notes...)
	if !noAccess {
		in.v.Items = append(in.v.Items, senderItem(q, notes))
	}
	in.noAccess = noAccess
	return in
}

// senderItem is the cash desk's account as the page lists it.
func senderItem(q Request, notes []Note) CheckItem {
	it := CheckItem{Field: FieldSender, State: ItemOK, Request: normalIBAN(q.CashIBAN)}
	switch {
	case q.cashOnly():
		it.Request, it.Code = q.Cash, SenderCash
	case len(notes) > 0:
		it.State, it.Note = ItemNotChecked, notes[0].Kind
	}
	return it
}

// record puts the inspection's remarks on the flow and returns its history line.
func (in inspection) record(f *Flow, observed bool) Event {
	f.Remarks = verdictRemarks(in.v)
	f.HasRemarks = len(f.Remarks) > 0
	f.Items = in.v.Items
	f.Manual = in.v.Manual
	return Event{Kind: EventCheck, Version: f.Version, Passed: !f.HasRemarks && f.Manual == "", Manual: f.Manual, Observed: observed,
		Discrepancies: in.v.Discrepancies, Notes: in.v.Notes, Methods: in.methods}
}

// RecheckWaitError means a re-check could not finish now; Reason says why.
type RecheckWaitError struct{ Reason string }

func (e *RecheckWaitError) Error() string { return "recheck waits: " + e.Reason }

// Recheck runs the check of one request again on demand, in observation mode
// whatever the pipeline's: its remarks replace the flow's and the history gets
// the check line, while the stage, the outcome and the payment stay as they
// are — nothing goes to 1C or to the bank. A request that never reached
// ПринятоКОплате gets a flow that waits for it. actor is who asked.
func (p *Pipeline) Recheck(ctx context.Context, ref, actor string) (Flow, error) {
	defer p.lock(ref)()
	q, err := p.mirror.Get(ctx, ref)
	if err != nil {
		return Flow{}, err
	}
	f, err := p.flows.Get(ctx, ref)
	switch {
	case errors.Is(err, errNoFlow):
		f = Flow{Ref: ref, Version: 1, Stage: StageIdle}
	case err != nil:
		return Flow{}, err
	}
	in := p.inspect(ctx, q, true)
	switch {
	case in.notFound:
		return Flow{}, ErrNotFound
	case in.wait != "":
		return Flow{}, &RecheckWaitError{Reason: in.wait}
	}
	ev := in.record(&f, true)
	now := p.now()
	if !f.due() {
		// What the hand-over goes by; a flow at work keeps its own check's.
		f.Checked, f.CheckedAt = checkedFingerprint(q), &now
	}
	ev.Ref, ev.At, ev.Actor, ev.ActorRef = ref, now, ActorOpsCore, ""
	ev.Code = ""
	ev.Rechecked = actor
	f.UpdatedAt = p.now()
	if err := p.flows.Save(ctx, f); err != nil {
		return Flow{}, err
	}
	return f, p.flows.Record(ctx, ev)
}

// The account the money leaves from, as a remark's field, and why it does not do.
const (
	FieldSender = "sender_account"
	// SenderCash: the cash desk is cash in hand — nothing for the bank, and
	// nothing wrong with the request either.
	SenderCash = "cash"
	// SenderNoAccess: the bank gateway has no payment access to the cash desk's
	// account. Only on checks before T8fb5e3ed: the page's badge says it now
	// (card.BankAccess).
	SenderNoAccess = "no_access"
)

// NoteNotChecked: the field could not be checked this time.
const NoteNotChecked = "not_checked"

// senderCheck compares the request's cash desk with the accounts the bank gateway
// may pay from; true means it may not pay from this one. A request 1C sent
// without a cash desk is a note, not a remark: 1C does not send one yet. Only
// reading the accounts is an error.
func (p *Pipeline) senderCheck(ctx context.Context, q Request) (noAccess bool, notes []Note, err error) {
	if q.CashRef == "" && q.Cash == "" && q.CashIBAN == "" {
		return false, []Note{{Kind: NoteNotInRequest, Field: FieldSender}}, nil
	}
	if q.CashIBAN == "" {
		// Cash in hand: not a remark. The bank is still not reached — the
		// flow leaves such a request to people (OutcomeManual).
		return false, nil, nil
	}
	accounts, err := p.bank.PaymentAccounts(ctx)
	if err != nil {
		return false, nil, err
	}
	return !slices.Contains(accounts, normalIBAN(q.CashIBAN)), nil, nil
}

// verdictRemarks are the invoice check's discrepancies as remarks.
func verdictRemarks(v Verdict) []Remark {
	out := make([]Remark, 0, len(v.Discrepancies))
	for _, d := range v.Discrepancies {
		if d.Field == FieldDocument {
			out = append(out, Remark{Field: FieldDocument, Code: d.Document})
			continue
		}
		out = append(out, Remark{Field: d.Field, Request: d.Request, Document: d.Document})
	}
	return out
}

func bankReason(err error) string {
	var be *BankError
	if errors.As(err, &be) {
		return be.Code
	}
	return BankUnavailable
}

// modelTransient are the parser's reasons for not asking the model that may
// clear by themselves or by an admin's hand.
func modelTransient(code string) bool {
	switch code {
	case "ai_disabled", "ai_rate_limited", "ai_bad_key", "ai_upstream", "ai_truncated", "ai_unreadable":
		return true
	}
	return false
}

func onecReason(err error) string {
	var ue *UnavailableError
	var oe *OneCError
	switch {
	case errors.As(err, &ue):
		return ue.Reason
	case errors.As(err, &oe):
		return oe.Code
	case errors.Is(err, ErrOneCDisabled):
		return ReasonDisabled
	}
	return ReasonUnreachable
}

func (p *Pipeline) rework(ctx context.Context, f *Flow) []Event {
	if f.Verdict == nil {
		p.idle(f, OutcomeFailed, p.now())
		return nil
	}
	comment := ReworkComment(*f.Verdict)
	res, err := p.onec.Rework(ctx, f.Ref, ReworkBody{Comment: comment, Discrepancies: f.Verdict.Discrepancies, Actor: reworkActor})
	var oe *OneCError
	switch {
	case err == nil:
		now := p.now()
		f.ReturnedAt, f.Reworked = &now, true
		p.idle(f, OutcomeReturned, now)
		slog.Info("paymentreq.flow_returned", "ref", f.Ref, "version", f.Version, "status", res.Status)
		return []Event{{Kind: EventReturned, Version: f.Version, Comment: comment, Discrepancies: f.Verdict.Discrepancies}}
	case errors.As(err, &oe) && (oe.Code == "STATUS_CHANGED" || oe.Code == "PAID"):
		p.idle(f, OutcomeStale, p.now())
		return []Event{{Kind: EventReturnStale, Version: f.Version, Code: oe.Code}}
	case errors.As(err, &oe) && oe.Code != "NOT_FOUND" && (oe.Status == http.StatusNotFound || oe.Status == http.StatusMethodNotAllowed || oe.Code == "GATEWAY"):
		// Until 1C is updated the method is not there: the return waits and
		// is retried, and the request goes nowhere near the bank.
		return p.wait(f, WaitRework, oe.Code, 0)
	case errors.As(err, &oe):
		slog.Warn("paymentreq.flow_rework_refused", "ref", f.Ref, "status", oe.Status, "code", oe.Code)
		p.idle(f, OutcomeFailed, p.now())
		return []Event{{Kind: EventReturnError, Version: f.Version, Code: oe.Code, Detail: oe.Message}}
	default:
		slog.Warn("paymentreq.flow_rework_unavailable", "ref", f.Ref, "err", err)
		return p.wait(f, WaitRework, onecReason(err), 0)
	}
}

// Reasons a checked request is left to be paid by hand.
const (
	ManualCurrency = "currency"
	ManualNoIBAN   = "no_iban"
	ManualAmount   = "amount"
	ManualPurpose  = "purpose"
	// ManualPaidBefore: an earlier submission of the request was paid.
	ManualPaidBefore = "paid_before"
	// ManualSender: the cash desk is not an account the bank gateway may pay from.
	ManualSender = "sender_account"
)

// checkedFingerprint is what of the request the check compared and the bank
// receives; a change of any of it sends the request back to the check.
func checkedFingerprint(q Request) string {
	date := ""
	number := ""
	if q.Basis != nil {
		number = q.Basis.Number
		if q.Basis.Date != nil {
			date = q.Basis.Date.Format(time.DateOnly)
		}
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{
		q.Amount, q.Currency, normalIBAN(q.Account), q.RecipientCode, q.Recipient, q.RecipientKind, q.Purpose, number, date,
		normalIBAN(q.CashIBAN),
	}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// changedSinceCheck is whether the request is no longer the one checked. The
// kind of operation is not in the fingerprint, as it matters only where it
// excused the lack of an invoice.
func changedSinceCheck(q Request, f Flow) bool {
	return f.Checked != checkedFingerprint(q) || (f.Manual != "" && !manualDocument(f.Manual, q.OperationKind))
}

// bankPayment builds the payment, or names why it has to be paid by hand.
func bankPayment(q Request, f Flow) (BankPaymentRequest, string) {
	if CurrencyCode(currencyOrBase(q.Currency)) != "UAH" {
		return BankPaymentRequest{}, ManualCurrency
	}
	if CheckIBAN(q.Account) != CheckPassed {
		return BankPaymentRequest{}, ManualNoIBAN
	}
	if q.CashIBAN == "" {
		return BankPaymentRequest{}, ManualSender
	}
	amount, err := Kopecks(q.Amount)
	if err != nil {
		return BankPaymentRequest{}, ManualAmount
	}
	purpose := strings.TrimSpace(q.Purpose)
	if n := len([]rune(purpose)); n < 6 || n > 420 {
		return BankPaymentRequest{}, ManualPurpose
	}
	name := strings.TrimSpace(f.DocName)
	if name == "" {
		name = q.Recipient
	}
	return BankPaymentRequest{
		RequestID: q.Ref, Version: f.Version, Currency: "UAH", Amount: amount,
		Receiver:    Receiver{IBAN: normalIBAN(q.Account), EDRPOU: onlyDigits(q.RecipientCode), Name: name},
		Destination: purpose,
		SenderIBAN:  normalIBAN(q.CashIBAN),
	}, ""
}

func (p *Pipeline) toBank(ctx context.Context, f *Flow) []Event {
	q, ok, err := p.stillAccepted(ctx, f)
	if err != nil {
		return p.wait(f, WaitBank, "mirror", 0)
	}
	if !ok {
		p.idle(f, OutcomeCancelled, p.now())
		return nil
	}
	if changedSinceCheck(q, *f) {
		// 1C changed the request since its invoice was compared, without a
		// status change: what goes to the bank must be what was checked.
		p.enter(f, StageCheck, p.now())
		return []Event{{Kind: EventWait, Version: f.Version, Code: WaitChanged}}
	}
	if ev, stop := p.earlierPayment(ctx, f); stop {
		return ev
	}
	body, manual := bankPayment(q, *f)
	if manual != "" {
		p.idle(f, OutcomeManual, p.now())
		return []Event{{Kind: EventBankManual, Version: f.Version, Code: manual}}
	}
	pay, err := p.bank.Prepare(ctx, body)
	var be *BankError
	switch {
	case err == nil:
		f.Payment = &pay
		ev := Event{Kind: EventBankSent, Version: f.Version, BankState: pay.BankState, BankStatus: pay.BankStatus}
		if pay.Final() {
			p.idle(f, bankOutcome(pay), p.now())
		} else {
			p.enter(f, StagePoll, p.now())
			f.Outcome = OutcomePrepared
			f.NextAt = p.now().Add(p.poll)
		}
		slog.Info("paymentreq.flow_bank_prepared", "ref", f.Ref, "version", f.Version, "state", pay.BankState)
		return []Event{ev}
	case errors.As(err, &be) && be.Code == BankCurrencyNotSupported:
		p.idle(f, OutcomeManual, p.now())
		return []Event{{Kind: EventBankManual, Version: f.Version, Code: ManualCurrency}}
	case errors.As(err, &be) && be.Retryable():
		slog.Warn("paymentreq.flow_bank_unavailable", "ref", f.Ref, "code", be.Code, "status", be.Status)
		return p.wait(f, WaitBank, be.Code, 0)
	case errors.As(err, &be):
		slog.Warn("paymentreq.flow_bank_refused", "ref", f.Ref, "code", be.Code, "status", be.Status)
		p.idle(f, OutcomeFailed, p.now())
		return []Event{{Kind: EventBankError, Version: f.Version, Code: be.Code, Detail: be.Message}}
	default:
		return p.wait(f, WaitBank, BankUnavailable, 0)
	}
}

// earlierPayment keeps a resubmission from paying an invoice twice: while
// the payment of an earlier submission is live in the bank the new one waits,
// and once it was paid the new one is left to a person.
func (p *Pipeline) earlierPayment(ctx context.Context, f *Flow) ([]Event, bool) {
	if f.Payment == nil || f.Payment.Version >= f.Version {
		return nil, false
	}
	prev, err := p.bank.Payment(ctx, f.Ref, f.Payment.Version)
	var be *BankError
	switch {
	case errors.As(err, &be) && be.Code == BankNotFound:
		return nil, false
	case err != nil:
		return p.wait(f, WaitBank, BankUnavailable, 0), true
	}
	f.Payment = &prev
	switch {
	case prev.BankStatus == "DONE":
		p.idle(f, OutcomeManual, p.now())
		return []Event{{Kind: EventBankManual, Version: f.Version, Code: ManualPaidBefore}}, true
	case !prev.Final():
		return p.wait(f, WaitEarlierLive, "", 30*time.Minute), true
	}
	return nil, false
}

func bankOutcome(p BankPayment) string {
	if p.BankStatus == "DONE" {
		return OutcomePaid
	}
	if p.Final() {
		return OutcomeDeclined
	}
	return OutcomePrepared
}

func (p *Pipeline) pollBank(ctx context.Context, f *Flow) []Event {
	if f.Payment == nil {
		p.idle(f, OutcomeFailed, p.now())
		return nil
	}
	if p.now().Sub(f.StageAt) > pollFor {
		p.idle(f, OutcomePrepared, p.now())
		return nil
	}
	pay, err := p.bank.Payment(ctx, f.Ref, f.Payment.Version)
	var be *BankError
	switch {
	case err == nil:
	case errors.As(err, &be) && be.Code == BankNotFound:
		p.idle(f, OutcomeFailed, p.now())
		return []Event{{Kind: EventBankError, Version: f.Payment.Version, Code: be.Code}}
	default:
		return p.wait(f, WaitBank, BankUnavailable, p.poll)
	}
	f.Wait = ""
	var out []Event
	if pay.BankState != f.Payment.BankState || pay.BankStatus != f.Payment.BankStatus {
		at := p.now()
		if pay.CompletedAt != nil {
			at = *pay.CompletedAt
		}
		out = append(out, Event{Kind: EventBankState, At: at, Version: pay.Version, BankState: pay.BankState, BankStatus: pay.BankStatus})
	}
	f.Payment = &pay
	if pay.Final() {
		p.idle(f, bankOutcome(pay), p.now())
	} else {
		f.NextAt = p.now().Add(p.poll)
	}
	return out
}
