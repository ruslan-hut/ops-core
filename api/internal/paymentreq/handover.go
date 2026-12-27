package paymentreq

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// Hand-over to the bank from 1C (T1bb59f66): in observation mode a checked
// request reaches the bank gateway only when finance presses «Передати в банк» in
// 1C. Readiness says whether the button may be pressed and why not; Handover
// checks it all again against the request as 1C sees it and sends the payment.

// Reasons a request may not be handed over. Stable: 1C branches on them.
const (
	ReadyDeleted         = "deleted"
	ReadySent            = "sent"
	ReadyPaid            = "paid"
	ReadyDeclined        = "declined"
	ReadyStatus          = "status"
	ReadyChecking        = "checking"
	ReadyNotChecked      = "not_checked"
	ReadyChanged         = "changed_after_check"
	ReadyRemarks         = "remarks"
	ReadyCurrency        = "currency"
	ReadyNoCashIBAN      = "no_cash_iban"
	ReadyBankUnavailable = "bank_unavailable"
	ReadyNoAccess        = "no_access"
	ReadyRecipientIBAN   = "recipient_iban"
	ReadyAmount          = "amount"
	ReadyPurpose         = "purpose"
	ReadyEarlierLive     = "earlier_live"
	ReadyPaidBefore      = "paid_before"
	ReadyBankError       = "bank_error"
)

// readyText is each reason as the accountant reads it in 1C.
var readyText = map[string]string{
	ReadyDeleted:         "Заявку позначено на видалення",
	ReadySent:            "Вже передано в банк",
	ReadyPaid:            "Вже оплачено",
	ReadyDeclined:        "Банк відхилив платіж цієї подачі",
	ReadyStatus:          "Заявка не в статусі «Перевірено (до оплати)»",
	ReadyChecking:        "Перевірка триває",
	ReadyNotChecked:      "Заявку ще не перевірено",
	ReadyChanged:         "Заявка змінилась після перевірки — OPS перевіряє її ще раз",
	ReadyRemarks:         "Перевірка знайшла зауваження",
	ReadyCurrency:        "Валюта заявки не гривня",
	ReadyNoCashIBAN:      "У каси заявки немає рахунку",
	ReadyBankUnavailable: "Банк недоступний, спробуйте пізніше",
	ReadyNoAccess:        "Немає доступу до платежів з рахунку каси",
	ReadyRecipientIBAN:   "Рахунок отримувача не є IBAN",
	ReadyAmount:          "Суму заявки не прочитано",
	ReadyPurpose:         "Призначення платежу має бути від 6 до 420 символів",
	ReadyEarlierLive:     "Платіж попередньої подачі ще в банку",
	ReadyPaidBefore:      "Попередню подачу вже оплачено",
	ReadyBankError:       "Банк відхилив платіж",
}

// fieldTitle names a remark's field for the accountant.
var fieldTitle = map[string]string{
	FieldRecipientName:  "Отримувач",
	FieldRecipientCode:  "Код отримувача",
	FieldIBAN:           "Рахунок отримувача",
	FieldBank:           "Банк отримувача",
	FieldAmount:         "Сума",
	FieldCurrency:       "Валюта",
	FieldPurpose:        "Призначення платежу",
	FieldPurposeRef:     "Призначення: номер і дата рахунку",
	FieldPurposeSubject: "Призначення: суть платежу",
	FieldInvoiceNumber:  "На підставі: номер",
	FieldInvoiceDate:    "На підставі: дата",
	FieldDocument:       "Рахунок",
	FieldSender:         "Рахунок каси",
}

// Handover is who handed a submission over to the bank from 1C, and when.
type Handover struct {
	Version int       `bson:"version" json:"version"`
	At      time.Time `bson:"at"      json:"at"`
	// By is the 1C user's name as 1C sent it; ByRef their employee.
	By    string `bson:"by"               json:"by"`
	ByRef string `bson:"by_ref,omitempty" json:"-"`
}

// ReadyReason is why a request may not go to the bank.
type ReadyReason struct {
	Code string `json:"Код"`
	Text string `json:"Текст"`
}

// ReadyRemark is one remark of the check, as 1C shows it.
type ReadyRemark struct {
	Field    string `json:"Поле"`
	Title    string `json:"Название"`
	Request  string `json:"ВЗаявке,omitempty"`
	Document string `json:"ВСчете,omitempty"`
	Code     string `json:"Код,omitempty"`
}

// ReadyPayment is the latest payment of a request, as 1C shows it.
type ReadyPayment struct {
	Version     int        `json:"Подача"`
	BankState   string     `json:"Состояние"`
	BankStatus  string     `json:"Статус"`
	PreparedAt  *time.Time `json:"Подготовлен"`
	CompletedAt *time.Time `json:"Завершен"`
	HandedAt    *time.Time `json:"Передан,omitempty"`
	HandedBy    string     `json:"Передал,omitempty"`
	HandedByRef string     `json:"ПередалСотрудник_Key,omitempty"`
}

// Readiness is the answer of both hand-over methods.
type Readiness struct {
	Ref       string        `json:"Ref_Key"`
	Ready     bool          `json:"МожноПередать"`
	Reason    *ReadyReason  `json:"Причина"`
	Remarks   []ReadyRemark `json:"Замечания"`
	CheckedAt *time.Time    `json:"Проверено,omitempty"`
	Version   int           `json:"Подача"`
	Payment   *ReadyPayment `json:"Платеж"`
	// Differs are the fields 1C sent that differ from what OpsCore checked.
	Differs []string `json:"Отличия,omitempty"`
}

// Amount is a sum as 1C sends it: a JSON number or a string, in any of the
// forms Kopecks reads ("1200.00", "1 200,00").
type Amount string

// UnmarshalJSON takes a number or a string.
func (a *Amount) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*a = Amount(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*a = Amount(n.String())
	return nil
}

// HandoverRequest is 1C's press of the button: who pressed it and the
// request as 1C has it at that moment.
type HandoverRequest struct {
	User          string `json:"Пользователь"`
	EmployeeRef   string `json:"Сотрудник_Key"`
	Amount        Amount `json:"Сумма"`
	Currency      string `json:"Валюта"`
	Account       string `json:"РасчетныйСчет"`
	RecipientCode string `json:"ПолучательКод"`
	Purpose       string `json:"НазначениеПлатежа"`
	CashIBAN      string `json:"КассаIBAN"`
}

// differs names the fields of the press that differ from the request q.
func (h HandoverRequest) differs(q Request) []string {
	var out []string
	a, errA := Kopecks(string(h.Amount))
	b, errB := Kopecks(q.Amount)
	if errA != nil || errB != nil || a != b {
		out = append(out, "Сумма")
	}
	if CurrencyCode(currencyOrBase(h.Currency)) != CurrencyCode(currencyOrBase(q.Currency)) {
		out = append(out, "Валюта")
	}
	if normalIBAN(h.Account) != normalIBAN(q.Account) {
		out = append(out, "РасчетныйСчет")
	}
	if onlyDigits(h.RecipientCode) != onlyDigits(q.RecipientCode) {
		out = append(out, "ПолучательКод")
	}
	if strings.Join(strings.Fields(h.Purpose), " ") != strings.Join(strings.Fields(q.Purpose), " ") {
		out = append(out, "НазначениеПлатежа")
	}
	if normalIBAN(h.CashIBAN) != normalIBAN(q.CashIBAN) {
		out = append(out, "КассаIBAN")
	}
	return out
}

// HandoverStatus is how an answer of Handover ends: the HTTP status 1C gets.
type HandoverStatus int

// Ends of a hand-over.
const (
	HandoverDone HandoverStatus = iota
	// HandoverRefused: not ready, or changed since the check.
	HandoverRefused
	// HandoverUnavailable: the bank could not be reached; pressing again is safe.
	HandoverUnavailable
	// HandoverBankRefused: the bank refused the payment.
	HandoverBankRefused
)

// accountsCheck is the cash desk's access, read live: the accounts or why
// they could not be read.
type accountsCheck struct {
	accounts []string
	err      error
}

// readiness decides whether a request may go to the bank now. f is nil before
// the request first reached ПринятоКОплате. Pure, so the order of the
// reasons is tested without a store.
func readiness(q Request, f *Flow, acc accountsCheck) Readiness {
	out := Readiness{Ref: q.Ref, Remarks: []ReadyRemark{}}
	if f != nil {
		out.Version = f.Version
		out.CheckedAt = f.CheckedAt
		out.Payment = readyPayment(*f)
		for _, m := range f.Remarks {
			out.Remarks = append(out.Remarks, ReadyRemark{Field: m.Field, Title: fieldTitle[m.Field],
				Request: m.Request, Document: m.Document, Code: m.Code})
		}
	}
	out.Reason = &ReadyReason{Code: readyCode(q, f, acc)}
	if out.Reason.Code == "" {
		out.Ready, out.Reason = true, nil
		return out
	}
	out.Reason.Text = readyText[out.Reason.Code]
	return out
}

func readyCode(q Request, f *Flow, acc accountsCheck) string {
	current := f != nil && f.Payment != nil && f.Payment.Version == f.Version
	switch {
	case !q.Active:
		return ReadyDeleted
	case current && f.Payment.BankStatus == "DONE":
		return ReadyPaid
	case current && f.Payment.Final():
		return ReadyDeclined
	case current:
		return ReadySent
	case q.Paid:
		return ReadyPaid
	case q.Status != StatusAccepted:
		return ReadyStatus
	case f == nil:
		return ReadyNotChecked
	case f.Stage == StageCheck:
		return ReadyChecking
	case f.Checked == "":
		return ReadyNotChecked
	case f.Checked != checkedFingerprint(q):
		return ReadyChanged
	case slices.ContainsFunc(f.Remarks, func(m Remark) bool { return m.Field != FieldSender }):
		return ReadyRemarks
	case CurrencyCode(currencyOrBase(q.Currency)) != "UAH":
		return ReadyCurrency
	case q.CashIBAN == "":
		return ReadyNoCashIBAN
	case acc.err != nil:
		return ReadyBankUnavailable
	case !slices.Contains(acc.accounts, normalIBAN(q.CashIBAN)):
		return ReadyNoAccess
	}
	switch _, manual := bankPayment(q, *f); manual {
	case "":
	case ManualNoIBAN:
		return ReadyRecipientIBAN
	case ManualAmount:
		return ReadyAmount
	case ManualPurpose:
		return ReadyPurpose
	case ManualCurrency:
		return ReadyCurrency
	default:
		return ReadyNoCashIBAN
	}
	if f.Payment != nil && f.Payment.Version < f.Version {
		switch {
		case f.Payment.BankStatus == "DONE":
			return ReadyPaidBefore
		case !f.Payment.Final():
			return ReadyEarlierLive
		}
	}
	return ""
}

func readyPayment(f Flow) *ReadyPayment {
	if f.Payment == nil {
		return nil
	}
	p := &ReadyPayment{Version: f.Payment.Version, BankState: f.Payment.BankState, BankStatus: f.Payment.BankStatus,
		PreparedAt: f.Payment.PreparedAt, CompletedAt: f.Payment.CompletedAt}
	if h := f.Handover; h != nil && h.Version == f.Payment.Version {
		at := h.At
		p.HandedAt, p.HandedBy, p.HandedByRef = &at, h.By, h.ByRef
	}
	return p
}

// Readiness answers whether the request may be handed over now. A request
// changed since its check is queued for a new one.
func (p *Pipeline) Readiness(ctx context.Context, ref string) (Readiness, error) {
	unlock, ok := p.lockWithin(ctx, ref, handoverWait)
	if !ok {
		return p.busy(ctx, ref)
	}
	defer unlock()
	q, f, err := p.handoverState(ctx, ref)
	if err != nil {
		return Readiness{}, err
	}
	r := readiness(q, f, p.accounts(ctx, q))
	if r.Reason != nil && (r.Reason.Code == ReadyChanged || r.Reason.Code == ReadyNotChecked) {
		// A request checked before the check kept its fingerprint, or never
		// checked at all, is checked now rather than left stuck.
		if err := p.requeue(ctx, q, f); err != nil {
			return Readiness{}, err
		}
	}
	return r, nil
}

// Handover hands the request over to the bank on 1C's press: the same
// conditions as Readiness, read again, with the fields 1C sent compared with
// what was checked. A repeat of a press that went through answers the
// payment already made.
func (p *Pipeline) Handover(ctx context.Context, ref string, in HandoverRequest) (Readiness, HandoverStatus, error) {
	unlock, ok := p.lockWithin(ctx, ref, handoverWait)
	if !ok {
		r, err := p.busy(ctx, ref)
		return r, HandoverRefused, err
	}
	defer unlock()
	q, f, err := p.handoverState(ctx, ref)
	if err != nil {
		return Readiness{}, 0, err
	}
	if f != nil && f.Payment != nil && f.Payment.Version == f.Version {
		return readiness(q, f, accountsCheck{}), HandoverDone, nil
	}
	// The request's own state first, so the reason is the one GET gives.
	switch code := readyCode(q, f, accountsCheck{}); code {
	case ReadyDeleted, ReadyPaid, ReadyStatus:
		return p.refuse(q, f, code), HandoverRefused, nil
	}
	mirrorChanged := f != nil && f.Checked != "" && f.Checked != checkedFingerprint(q)
	if differs := in.differs(q); len(differs) > 0 || mirrorChanged {
		r := p.refuse(q, f, ReadyChanged)
		r.Differs = differs
		slog.Info("paymentreq.handover_changed", "ref", ref, "differs", differs, "mirror_changed", mirrorChanged)
		// Only a mirror that moved since the check is worth checking again;
		// a mirror behind 1C clears with 1C's next push.
		if mirrorChanged {
			if err := p.requeue(ctx, q, f); err != nil {
				return Readiness{}, 0, err
			}
		}
		return r, HandoverRefused, nil
	}
	if f != nil && f.Payment != nil && f.Payment.Version < f.Version {
		// The earlier submission's payment as the bank has it now.
		prev, err := p.bank.Payment(ctx, ref, f.Payment.Version)
		var be *BankError
		switch {
		case err == nil:
			f.Payment = &prev
		case errors.As(err, &be) && be.Code == BankNotFound:
		default:
			return p.refuse(q, f, ReadyBankUnavailable), HandoverUnavailable, nil
		}
	}
	r := readiness(q, f, p.accounts(ctx, q))
	switch {
	case r.Ready:
	case r.Reason.Code == ReadyBankUnavailable:
		return r, HandoverUnavailable, nil
	default:
		return r, HandoverRefused, nil
	}

	body, _ := bankPayment(q, *f)
	// Not cut short by 1C hanging up: a payment made at the bank must be
	// recorded here, or nothing would poll it.
	bankCtx, cancelBank := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancelBank()
	pay, err := p.bank.Prepare(bankCtx, body)
	now := p.now()
	var be *BankError
	switch {
	case err == nil:
	case errors.As(err, &be) && be.Code == BankCurrencyNotSupported:
		return p.refuse(q, f, ReadyCurrency), HandoverRefused, nil
	case errors.As(err, &be) && be.Code == BankAlreadyPrepared:
		// An earlier payment of the request is still live at the bank.
		return p.refuse(q, f, ReadyEarlierLive), HandoverRefused, nil
	case errors.As(err, &be) && be.Retryable():
		slog.Warn("paymentreq.handover_bank_unavailable", "ref", ref, "code", be.Code, "status", be.Status)
		return p.refuse(q, f, ReadyBankUnavailable), HandoverUnavailable, nil
	case errors.As(err, &be):
		slog.Warn("paymentreq.handover_bank_refused", "ref", ref, "code", be.Code, "status", be.Status)
		ev := Event{Ref: ref, At: now, Kind: EventBankError, Actor: ActorOneC, ActorRef: in.EmployeeRef,
			OneCUser: in.User, Version: f.Version, Code: be.Code, Detail: be.Message}
		if err := p.flows.Record(ctx, ev); err != nil {
			return Readiness{}, 0, err
		}
		r := p.refuse(q, f, ReadyBankError)
		if msg := strings.TrimSpace(be.Message); msg != "" {
			r.Reason.Text += ": " + msg
		}
		return r, HandoverBankRefused, nil
	default:
		return p.refuse(q, f, ReadyBankUnavailable), HandoverUnavailable, nil
	}

	f.Payment = &pay
	f.Handover = &Handover{Version: f.Version, At: now, By: in.User, ByRef: in.EmployeeRef}
	if pay.Final() {
		p.idle(f, bankOutcome(pay), now)
	} else {
		p.enter(f, StagePoll, now)
		f.Outcome = OutcomePrepared
		f.NextAt = now.Add(p.poll)
	}
	f.UpdatedAt = now
	// Written even when 1C hangs up: the payment exists at the bank.
	rec, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := p.flows.Save(rec, *f); err != nil {
		return Readiness{}, 0, err
	}
	ev := Event{Ref: ref, At: now, Kind: EventBankHanded, Actor: ActorOneC, ActorRef: in.EmployeeRef, OneCUser: in.User,
		Version: f.Version, BankState: pay.BankState, BankStatus: pay.BankStatus}
	if err := p.flows.Record(rec, ev); err != nil {
		return Readiness{}, 0, err
	}
	slog.Info("paymentreq.handover_prepared", "ref", ref, "version", f.Version, "state", pay.BankState)
	return readiness(q, f, accountsCheck{}), HandoverDone, nil
}

// refuse is the answer with code as its reason.
func (p *Pipeline) refuse(q Request, f *Flow, code string) Readiness {
	r := readiness(q, f, accountsCheck{})
	r.Ready, r.Reason = false, &ReadyReason{Code: code, Text: readyText[code]}
	return r
}

// busy answers a hand-over call that found the worker still on the request:
// not ready, "checking", nothing handed over. Pressing again later is safe.
func (p *Pipeline) busy(ctx context.Context, ref string) (Readiness, error) {
	q, f, err := p.handoverState(ctx, ref)
	if err != nil {
		return Readiness{}, err
	}
	return p.refuse(q, f, ReadyChecking), nil
}

// handoverState reads the request and its flow; the flow is nil when there
// is none yet.
func (p *Pipeline) handoverState(ctx context.Context, ref string) (Request, *Flow, error) {
	q, err := p.mirror.Get(ctx, ref)
	if err != nil {
		return Request{}, nil, err
	}
	f, err := p.flows.Get(ctx, ref)
	switch {
	case errors.Is(err, errNoFlow):
		return q, nil, nil
	case err != nil:
		return Request{}, nil, err
	}
	return q, &f, nil
}

// accounts reads the bank gateway's payment accounts when the request has a cash
// desk to look up.
func (p *Pipeline) accounts(ctx context.Context, q Request) accountsCheck {
	if q.CashIBAN == "" {
		return accountsCheck{}
	}
	a, err := p.bank.PaymentAccounts(ctx)
	if err != nil {
		slog.Warn("paymentreq.handover_accounts_unavailable", "ref", q.Ref, "err", err)
	}
	return accountsCheck{accounts: a, err: err}
}

// requeue sends a request back to the check: changed since it, or never
// checked. A flow already at work is left to it, and a request out of
// ПринятоКОплате has nothing to check.
func (p *Pipeline) requeue(ctx context.Context, q Request, f *Flow) error {
	if !q.Active || q.Status != StatusAccepted || q.Paid || (f != nil && f.due()) {
		return nil
	}
	if f == nil {
		f = &Flow{Ref: q.Ref, Version: 1}
	}
	now := p.now()
	p.enter(f, StageCheck, now)
	f.UpdatedAt = now
	if err := p.flows.Save(ctx, *f); err != nil {
		return err
	}
	return p.flows.Record(ctx, Event{Ref: f.Ref, At: now, Kind: EventWait, Actor: ActorOpsCore, Version: f.Version, Code: WaitChanged})
}
