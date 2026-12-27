package paymentreq

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

// A draft whose recipient finance has to decide (case 4: the typed supplier's
// code and IBAN at different counterparties, a typed IBAN at another one) is
// not sent: it goes to finance as an appeal, POST /disputes/{draftId}, and
// waits in DraftDispute until finance unticks the flag in 1C. Then the draft
// is the author's again, with finance's decision on it, and Send runs the
// same checks once more: if finance fixed the cards, the request goes to 1C.

// Dispute states as 1C's GET /disputes answers them.
const (
	DisputeOpen     = "open"
	DisputeResolved = "resolved"
)

// CodeDisputeOpen is 1C's refusal of PUT /requests while an appeal on the
// draft is open.
const CodeDisputeOpen = "DISPUTE_OPEN"

// Dispute is the draft's appeal to finance.
type Dispute struct {
	Reason string `bson:"reason,omitempty" json:"reason,omitempty"`
	Status string `bson:"status"           json:"status"`
	// Ref and Number are 1C's document of the appeal; empty when only
	// PUT's DISPUTE_OPEN told of it.
	Ref     string `bson:"ref,omitempty"     json:"ref,omitempty"`
	Number  string `bson:"number,omitempty"  json:"number,omitempty"`
	Comment string `bson:"comment,omitempty" json:"comment,omitempty"`

	OpenedAt   time.Time  `bson:"opened_at"             json:"openedAt"`
	ResolvedAt *time.Time `bson:"resolved_at,omitempty" json:"resolvedAt,omitempty"`
}

// DisputeAnswer is 1C's description of an appeal (ОписаниеСпора).
type DisputeAnswer struct {
	Ref     string `json:"ref"`
	Number  string `json:"number"`
	Status  string `json:"status"`
	Comment string `json:"comment"`
	Created bool   `json:"created"`
}

// ErrDisputeNotFound means 1C holds no appeal under the draft.
var ErrDisputeNotFound = errors.New("dispute not found")

// OpenDispute hands the draft to finance. Repeating it returns the appeal
// already made, whatever its state.
func (c *OneCClient) OpenDispute(ctx context.Context, id string, body any) (DisputeAnswer, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return DisputeAnswer{}, err
	}
	out, err := c.do(ctx, http.MethodPost, "/disputes/"+url.PathEscape(id), nil, raw, answerMaxBytes)
	if err != nil {
		return DisputeAnswer{}, err
	}
	return readDispute(out)
}

// Dispute reads the appeal of a draft; ErrDisputeNotFound when 1C has none.
func (c *OneCClient) Dispute(ctx context.Context, id string) (DisputeAnswer, error) {
	out, err := c.get(ctx, "/disputes/"+url.PathEscape(id), nil)
	var oe *OneCError
	if errors.As(err, &oe) && oe.Status == http.StatusNotFound && oe.Answered() {
		return DisputeAnswer{}, ErrDisputeNotFound
	}
	if err != nil {
		return DisputeAnswer{}, err
	}
	return readDispute(out)
}

func readDispute(raw json.RawMessage) (DisputeAnswer, error) {
	var a DisputeAnswer
	if err := json.Unmarshal(raw, &a); err != nil || (a.Status != DisputeOpen && a.Status != DisputeResolved) {
		return DisputeAnswer{}, unavailable(ReasonUnreadable, errors.New("answer without a dispute status"))
	}
	return a, nil
}

// disputePayload is the body of POST /disputes/{id}: the recipient as the
// document gives it, and what the request would pay.
type disputePayload struct {
	Employee string        `json:"employee"`
	Reason   string        `json:"reason"`
	Code     string        `json:"code,omitempty"`
	IBAN     string        `json:"iban,omitempty"`
	Name     string        `json:"name,omitempty"`
	Amount   string        `json:"amount,omitempty"`
	Purpose  string        `json:"purpose,omitempty"`
	Cash     string        `json:"cash,omitempty"`
	Firm     string        `json:"firm,omitempty"`
	Files    []payloadFile `json:"files,omitempty"`
}

// disputeRecipient is the payee the appeal is about: the typed supplier, or
// the counterparty picked with the IBAN typed for it.
func disputeRecipient(f DraftFields) (code, iban, name string) {
	if s := f.NewSupplier; s != nil {
		return s.Code, s.IBAN, s.Name
	}
	if f.Document != nil {
		code = f.Document.RecipientCode
	}
	if f.Analytics != nil {
		if code == "" {
			code = f.Analytics.Code
		}
		name = f.Analytics.Name
	}
	return code, f.NewAccount, name
}

type oneCDisputes interface {
	OpenDispute(ctx context.Context, id string, body any) (DisputeAnswer, error)
	Dispute(ctx context.Context, id string) (DisputeAnswer, error)
}

type disputeStore interface {
	Get(ctx context.Context, id string) (Draft, error)
	OpenDispute(ctx context.Context, id string, d Dispute) (Draft, error)
	NoteDispute(ctx context.Context, id string, d Dispute) (Draft, error)
	ResolveDispute(ctx context.Context, id, comment string, at time.Time) (Draft, error)
	ListDisputed(ctx context.Context) ([]Draft, error)
}

// disputeSink tells the author finance has decided.
type disputeSink interface {
	WritePaymentDisputeResolved(ctx context.Context, draftID, number, comment, recipient string) error
}

// Disputes hands drafts to finance and brings finance's decisions back.
type Disputes struct {
	store disputeStore
	onec  oneCDisputes
	files draftFileSource
	sink  disputeSink
	now   func() time.Time
}

// NewDisputes wires the service; a nil sink tells nobody but the form.
func NewDisputes(store disputeStore, onec oneCDisputes, files draftFileSource, sink disputeSink) *Disputes {
	return &Disputes{store: store, onec: onec, files: files, sink: sink, now: time.Now}
}

// Open sends the draft to finance for reason. An open appeal locks the draft
// (DraftDispute). One finance has already resolved is the answer to an
// earlier appeal under the same draft: it is noted on the draft, which stays
// the author's, and ok is false — the cards still point at someone else.
func (s *Disputes) Open(ctx context.Context, d Draft, reason string) (out Draft, ok bool, err error) {
	body, err := s.payload(ctx, d, reason)
	if err != nil {
		return Draft{}, false, err
	}
	a, err := s.onec.OpenDispute(ctx, d.ID, body)
	if err != nil {
		return Draft{}, false, err
	}
	dis := Dispute{Reason: reason, Status: a.Status, Ref: a.Ref, Number: a.Number, Comment: a.Comment, OpenedAt: s.now().UTC()}
	slog.Info("paymentreq.dispute_opened", "draft", d.ID, "number", a.Number, "status", a.Status, "created", a.Created)
	if a.Status == DisputeOpen {
		out, err = s.store.OpenDispute(ctx, d.ID, dis)
		return out, err == nil, err
	}
	if prev := d.Dispute; prev != nil {
		dis.OpenedAt, dis.ResolvedAt = prev.OpenedAt, prev.ResolvedAt
	}
	if dis.ResolvedAt == nil {
		at := s.now().UTC()
		dis.ResolvedAt = &at
	}
	out, err = s.store.NoteDispute(ctx, d.ID, dis)
	return out, false, err
}

// payload builds the appeal; *FilesLimitError when the files break the limits.
func (s *Disputes) payload(ctx context.Context, d Draft, reason string) (disputePayload, error) {
	code, iban, name := disputeRecipient(d.DraftFields)
	p := disputePayload{
		Employee: d.EmployeeRef, Reason: reason, Code: code, IBAN: iban, Name: name,
		Amount: d.Amount, Purpose: d.Purpose, Cash: d.Cash.ref(), Firm: d.Firm.ref(),
	}
	if s.files == nil {
		return p, nil
	}
	fs, err := s.files.DraftFiles(ctx, d.ID)
	if err != nil {
		return p, err
	}
	sizes := make([]int64, len(fs))
	for i, f := range fs {
		sizes[i] = int64(len(f.Data))
	}
	if err := checkFileSizes(sizes); err != nil {
		return p, err
	}
	for _, f := range fs {
		p.Files = append(p.Files, payloadFile{Name: f.Name, Data: base64.StdEncoding.EncodeToString(f.Data)})
	}
	return p, nil
}

// Refresh asks 1C about a draft waiting on finance and, once finance has
// decided, gives the draft back to its author with the decision. A draft
// not waiting is returned as it is. An appeal 1C no longer has counts as
// decided, with nothing said.
func (s *Disputes) Refresh(ctx context.Context, d Draft) (Draft, error) {
	if d.Status != DraftDispute {
		return d, nil
	}
	a, err := s.onec.Dispute(ctx, d.ID)
	switch {
	case errors.Is(err, ErrDisputeNotFound):
		slog.Warn("paymentreq.dispute_gone", "draft", d.ID)
	case err != nil:
		return d, err
	case a.Status == DisputeOpen:
		return d, nil
	}
	out, err := s.store.ResolveDispute(ctx, d.ID, a.Comment, s.now().UTC())
	if errors.Is(err, ErrDraftLocked) {
		// Resolved meanwhile by another refresh.
		return s.store.Get(ctx, d.ID)
	}
	if err != nil {
		return d, err
	}
	slog.Info("paymentreq.dispute_resolved", "draft", d.ID, "number", out.Dispute.numberOr(a.Number))
	if s.sink != nil && out.AuthorEmail != "" {
		if err := s.sink.WritePaymentDisputeResolved(ctx, d.ID, out.Dispute.numberOr(a.Number), a.Comment, out.AuthorEmail); err != nil {
			slog.Warn("paymentreq.dispute_notice_failed", "draft", d.ID, "err", err)
		}
	}
	return out, nil
}

func (d *Dispute) numberOr(n string) string {
	if d != nil && d.Number != "" {
		return d.Number
	}
	return n
}

// Run asks about every waiting draft until ctx is cancelled.
func (s *Disputes) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 2 * time.Minute
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sweep(ctx)
		}
	}
}

func (s *Disputes) sweep(ctx context.Context) {
	ds, err := s.store.ListDisputed(ctx)
	if err != nil {
		slog.Error("paymentreq.dispute_list_failed", "err", err)
		return
	}
	for _, d := range ds {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.Refresh(ctx, d); err != nil {
			slog.Warn("paymentreq.dispute_refresh_failed", "draft", d.ID, "err", err)
		}
	}
}
