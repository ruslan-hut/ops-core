package paymentreq

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
)

// Limits 1C's own form applies to a request's files (ФормаДокумента: a file up
// to 10 MB). The total keeps one PUT to 1C within reason.
const (
	MaxDraftFileBytes  int64 = 10 << 20
	MaxDraftFilesBytes int64 = 25 << 20
	MaxDraftFiles            = 10
)

// sendLease is the shortest a claimed draft is ours; NewSender stretches it
// past twice the 1C client's timeout, so a slow answer is never taken for a
// dead sender.
const sendLease = 3 * time.Minute

// giveUpAfter ends the retries: a draft 1C has not taken for this long goes
// back to its author with the reason, rather than waiting forever.
const giveUpAfter = 24 * time.Hour

// Reasons a draft returns to its author without an answer from 1C.
const (
	ReasonGaveUp   = "gave_up"
	ReasonFiles    = "files"
	ReasonDisabled = "disabled"
)

// retryDelays is the pause before each retry while 1C is unreachable; the
// last value repeats. There is no cut-off: the author sees the draft waiting
// with the reason, and nothing is lost.
var retryDelays = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}

func retryDelay(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	if attempts > len(retryDelays) {
		return retryDelays[len(retryDelays)-1]
	}
	return retryDelays[attempts-1]
}

type senderStore interface {
	Claim(ctx context.Context, id string, lease time.Duration) (Draft, error)
	NoteAttempt(ctx context.Context, id string, attempt int, hash string) error
	MarkSent(ctx context.Context, id string, attempt int, q OneCRequest, editsUnconfirmed bool) (Draft, error)
	MarkRefused(ctx context.Context, id string, attempt int, errs []FieldError, answered bool) (Draft, error)
	MarkRetry(ctx context.Context, id string, attempt int, reason string, at time.Time) (Draft, error)
	MarkDisputed(ctx context.Context, id string, attempt int, d Dispute) (Draft, error)
}

type oneCCreator interface {
	Create(ctx context.Context, id string, payload any) (OneCRequest, error)
}

// provisionalMirror takes the request 1C has just created, so the mirror
// knows it before 1C's next push.
type provisionalMirror interface {
	InsertProvisional(ctx context.Context, q Request) (bool, error)
}

// DraftFile is one attachment as it goes to 1C.
type DraftFile struct {
	// ID is the files-store id; 1C does not get it.
	ID   string
	Name string
	Data []byte
	// Source is where 1C took a file from (its Файлы table or the basis
	// document), as 1C names it; empty for a draft's own files.
	Source string
	// Kind is the file's role in 1C (DocKind*); empty when 1C has none set.
	Kind string
	// Origin is OriginAuto for a file OpsCore laid out of an archive: 1C
	// lists it without its bytes (Data empty), SHA256 says which it is.
	Origin string
	SHA256 string
}

// Where a request's file came from (1C's ИсточникФайла): the author attached
// it, or OpsCore laid it out of a ZIP archive.
const (
	OriginManual = "manual"
	OriginAuto   = "auto"
)

// draftFileSource returns a draft's files. It checks the limits on metadata
// before reading any bytes and answers *FilesLimitError when they are broken.
type draftFileSource interface {
	DraftFiles(ctx context.Context, draftID string) ([]DraftFile, error)
}

// FilesLimitError means the draft's files break the limits: the author has
// to remove some, retrying would not help. Code is too_many, file_too_large,
// too_large or bad_type (a type a payment request does not take).
type FilesLimitError struct{ Code string }

func (e *FilesLimitError) Error() string { return "draft files: " + e.Code }

// Sender hands queued drafts to 1C, one at a time per draft.
type Sender struct {
	store  senderStore
	onec   oneCCreator
	files  draftFileSource
	mirror provisionalMirror
	// archives are the drafts' ZIP archives: their list goes with the
	// request, their files after it.
	archives draftArchives
	lease    time.Duration
	now      func() time.Time
}

// NewSender wires the sender. onecTimeout is the 1C client's per-call limit;
// the lease is kept well past it.
func NewSender(store senderStore, onec oneCCreator, files draftFileSource, onecTimeout time.Duration) *Sender {
	lease := sendLease
	if l := 2*onecTimeout + time.Minute; l > lease {
		lease = l
	}
	return &Sender{store: store, onec: onec, files: files, lease: lease, now: time.Now}
}

// WithMirror makes every accepted draft a provisional mirror row at once: the
// author's "open the request" link works before 1C's exchange brings it in.
func (s *Sender) WithMirror(m provisionalMirror) *Sender {
	s.mirror = m
	return s
}

// draftArchives is what the sender needs of a draft's archives.
type draftArchives interface {
	ItemsFor(ctx context.Context, draftID string) ([]Item, error)
	Sent(ctx context.Context, draftID, ref string, listTaken bool) error
}

// WithArchives sends a draft's archives with it.
func (s *Sender) WithArchives(a draftArchives) *Sender {
	s.archives = a
	return s
}

// Lease is how long one attempt holds a draft.
func (s *Sender) Lease() time.Duration { return s.lease }

// SendNow tries the given draft at once (the author's Send). ErrDraftNotFound
// means it is not due: another sender has it, or it is not queued.
func (s *Sender) SendNow(ctx context.Context, id string) (Draft, error) {
	d, err := s.store.Claim(ctx, id, s.lease)
	if err != nil {
		return Draft{}, err
	}
	return s.send(ctx, d)
}

// Run retries due drafts until ctx is cancelled.
func (s *Sender) Run(ctx context.Context, every time.Duration) {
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
			s.drain(ctx)
		}
	}
}

func (s *Sender) drain(ctx context.Context) {
	for ctx.Err() == nil {
		d, err := s.store.Claim(ctx, "", s.lease)
		if errors.Is(err, ErrDraftNotFound) {
			return
		}
		if err != nil {
			slog.Error("paymentreq.sender_claim_failed", "err", err)
			return
		}
		if _, err := s.send(ctx, d); err != nil {
			slog.Error("paymentreq.sender_failed", "draft", d.ID, "err", err)
		}
	}
}

// send makes one attempt and records its outcome. Only a store failure is
// returned as an error; 1C's answers end up on the draft.
func (s *Sender) send(ctx context.Context, d Draft) (Draft, error) {
	// The outcome is recorded even if the caller's context ends (shutdown):
	// otherwise the draft would sit claimed until the lease runs out.
	rec, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()

	payload, err := s.payload(ctx, d)
	var le *FilesLimitError
	switch {
	case errors.As(err, &le):
		return s.store.MarkRefused(rec, d.ID, d.Attempts, []FieldError{{Field: "files", Message: le.Code}}, false)
	case err != nil:
		slog.Error("paymentreq.draft_files_failed", "draft", d.ID, "err", err)
		return s.retry(rec, d, ReasonFiles)
	}
	hash, err := payloadHash(payload)
	if err != nil {
		return Draft{}, err
	}
	if err := s.store.NoteAttempt(rec, d.ID, d.Attempts, hash); err != nil {
		return Draft{}, err
	}
	q, err := s.onec.Create(ctx, d.ID, payload)
	var oe *OneCError
	var ue *UnavailableError
	switch {
	case err == nil:
		unconfirmed := !q.Created && !q.Updated && sentOtherBody(d.SentHashes, hash)
		slog.Info("paymentreq.draft_sent", "draft", d.ID, "ref", q.Ref, "number", q.Number, "created", q.Created, "updated", q.Updated, "posted", q.Posted)
		if unconfirmed {
			slog.Warn("paymentreq.draft_edits_unconfirmed", "draft", d.ID, "ref", q.Ref, "number", q.Number)
		}
		sent, err := s.store.MarkSent(rec, d.ID, d.Attempts, q, unconfirmed)
		if err != nil {
			return sent, err
		}
		s.archiveSent(rec, d.ID, q.Ref, !unconfirmed)
		if !unconfirmed {
			// The draft would describe a request 1C made from another body;
			// 1C's push brings the real row.
			s.mirrorSent(rec, d, q)
		}
		return sent, nil
	case errors.As(err, &oe) && oe.Code == CodeAlreadyCreated && oe.Ref != "":
		// 1C holds a request under this draft and can't take the edited body:
		// the draft is that request, with the edits left to make in 1C.
		slog.Warn("paymentreq.draft_edits_unconfirmed", "draft", d.ID, "ref", oe.Ref, "number", oe.Number, "status", oe.RequestStatus)
		sent, err := s.store.MarkSent(rec, d.ID, d.Attempts, OneCRequest{Ref: oe.Ref, Number: oe.Number, Status: oe.RequestStatus}, true)
		if err == nil {
			s.archiveSent(rec, d.ID, oe.Ref, false)
		}
		return sent, err
	case errors.As(err, &oe) && oe.Code == CodeDisputeOpen && oe.Answered():
		// Finance holds an appeal on this draft: it waits for the decision,
		// which the disputes service brings back.
		slog.Info("paymentreq.draft_dispute_open", "draft", d.ID)
		dis := Dispute{Status: DisputeOpen, OpenedAt: time.Now().UTC()}
		if d.Dispute != nil {
			dis = *d.Dispute
			dis.Status, dis.Comment, dis.ResolvedAt = DisputeOpen, "", nil
		}
		return s.store.MarkDisputed(rec, d.ID, d.Attempts, dis)
	case errors.As(err, &oe):
		errs := oe.Fields
		if len(errs) == 0 {
			errs = []FieldError{{Message: oe.Message}}
		}
		slog.Warn("paymentreq.draft_refused", "draft", d.ID, "status", oe.Status, "code", oe.Code)
		// Only the service's own refusal says 1C holds nothing under the
		// key; a gateway's says nothing about that.
		return s.store.MarkRefused(rec, d.ID, d.Attempts, errs, oe.Answered())
	case errors.Is(err, ErrOneCDisabled):
		return s.retry(rec, d, ReasonDisabled)
	case errors.As(err, &ue):
		slog.Warn("paymentreq.draft_unavailable", "draft", d.ID, "err", err)
		return s.retry(rec, d, ue.Reason)
	default:
		slog.Warn("paymentreq.draft_unavailable", "draft", d.ID, "err", err)
		return s.retry(rec, d, ReasonUnreachable)
	}
}

// payloadHash fingerprints the body as it goes to 1C, files included.
func payloadHash(p createPayload) (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// sentOtherBody reports whether an earlier attempt, whose answer never came,
// sent a body other than this one: the request 1C already holds under the
// draft's key may have been made from it.
func sentOtherBody(earlier []string, hash string) bool {
	for _, h := range earlier {
		if h != hash {
			return true
		}
	}
	return false
}

// archiveSent hands the draft's files over to the request 1C made: the ones
// laid out of an archive and the list go there next. A failure is logged; the
// request stands without them.
func (s *Sender) archiveSent(ctx context.Context, draftID, ref string, listTaken bool) {
	if s.archives == nil {
		return
	}
	if err := s.archives.Sent(ctx, draftID, ref, listTaken); err != nil {
		slog.Error("paymentreq.archive_sent_failed", "draft", draftID, "ref", ref, "err", err)
	}
}

// mirrorSent writes the provisional mirror row. A failure only costs the
// early link, so it is logged and the send stands.
func (s *Sender) mirrorSent(ctx context.Context, d Draft, q OneCRequest) {
	if s.mirror == nil {
		return
	}
	row, ok := provisionalRequest(d, q, s.now().UTC())
	if !ok {
		return
	}
	if _, err := s.mirror.InsertProvisional(ctx, row); err != nil {
		slog.Error("paymentreq.provisional_mirror_failed", "draft", d.ID, "ref", row.Ref, "err", err)
	}
}

// statusPreparing is the status 1C gives a request it has just created.
const statusPreparing = "Подготовка"

// recipientKindCostArticle is 1C's catalog of cost articles, the recipient of
// an expense.
const recipientKindCostArticle = "СтатьиЗатрат"

// provisionalRequest builds the mirror row from the draft and 1C's answer.
// What the draft cannot know (approver, currency, payment details) is left
// for 1C's push. False when 1C gave no usable ref or number.
func provisionalRequest(d Draft, q OneCRequest, now time.Time) (Request, bool) {
	ref, number := strings.TrimSpace(q.Ref), strings.TrimSpace(q.Number)
	if ref == "" || ref == orgstructure.ZeroGUID || number == "" {
		return Request{}, false
	}
	status := strings.TrimSpace(q.Status)
	if status == "" {
		status = statusPreparing
	}
	date := parseOneCDate(q.Date)
	if date.IsZero() {
		date = now
	}
	r := Request{
		Ref:          ref,
		Number:       number,
		Date:         date,
		Status:       status,
		Amount:       d.Amount,
		ApplicantRef: d.EmployeeRef,
		UnitRef:      d.UnitRef,
		Purpose:      d.Purpose,
		Active:       true,
		SyncedAt:     now,
		Provisional:  true,
	}
	if d.Firm != nil {
		r.Firm = d.Firm.Name
	}
	if d.NewSupplier != nil {
		r.Recipient = d.NewSupplier.Name
	}
	if d.Analytics != nil {
		r.Recipient = d.Analytics.Name
		if d.AnalyticsType == AnalyticsCostArticle {
			r.RecipientKind = recipientKindCostArticle
		}
	}
	return r, true
}

// parseOneCDate reads 1C's naive local timestamp ("2026-11-17T15:21:28") or
// RFC 3339; zero for anything else and for 1C's year-1 null date.
func parseOneCDate(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02T15:04:05", time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Year() <= 1 {
				return time.Time{}
			}
			return t.UTC()
		}
	}
	return time.Time{}
}

// retry puts the draft back in the queue, or — after giveUpAfter since the
// author pressed Send — returns it to them with the last reason.
func (s *Sender) retry(ctx context.Context, d Draft, reason string) (Draft, error) {
	now := s.now()
	if d.QueuedAt != nil && now.Sub(*d.QueuedAt) > giveUpAfter {
		slog.Warn("paymentreq.draft_gave_up", "draft", d.ID, "attempts", d.Attempts, "reason", reason)
		return s.store.MarkRefused(ctx, d.ID, d.Attempts, []FieldError{{Message: ReasonGaveUp}}, false)
	}
	at := now.Add(retryDelay(d.Attempts))
	slog.Warn("paymentreq.draft_retry", "draft", d.ID, "attempts", d.Attempts, "reason", reason, "at", at)
	return s.store.MarkRetry(ctx, d.ID, d.Attempts, reason, at)
}

type payloadAnalytics struct {
	Type string       `json:"type"`
	Ref  string       `json:"ref"`
	Fill *payloadFill `json:"fill,omitempty"`
}

// payloadFill is what the document says of a counterparty from 1C, as the
// author confirmed it; 1C writes it only into the card's empty fields
// (case 3, T709715ce).
type payloadFill struct {
	EDRPOU string `json:"edrpou,omitempty"`
}

type payloadSupplier struct {
	Type     string `json:"type"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	FullName string `json:"full_name,omitempty"`
	Code     string `json:"code,omitempty"`
	INN      string `json:"inn,omitempty"`
	Phone    string `json:"phone,omitempty"`
	IBAN     string `json:"iban,omitempty"`
}

// payloadFile is a file as 1C's service takes it. A manual file goes with
// name and data alone (1C reads a missing origin as manual), so the bodies
// of drafts made before archives hash as they did.
type payloadFile struct {
	Name        string `json:"name"`
	Data        string `json:"data"`
	Description string `json:"description,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Origin      string `json:"origin,omitempty"`
}

// createPayload is the body of PUT /requests/{id} in 1C's service.
type createPayload struct {
	Employee  string            `json:"employee"`
	Cash      string            `json:"cash,omitempty"`
	Firm      string            `json:"firm,omitempty"`
	Operation string            `json:"operation"`
	Analytics *payloadAnalytics `json:"analytics,omitempty"`
	Warehouse string            `json:"warehouse,omitempty"`
	PayMethod string            `json:"pay_method,omitempty"`
	Account   string            `json:"account,omitempty"`
	Card      string            `json:"card,omitempty"`
	// PaymentURL goes only with pay_method link; 1C keeps it for no other.
	PaymentURL string        `json:"payment_url,omitempty"`
	Purpose    string        `json:"purpose,omitempty"`
	Amount     string        `json:"amount"`
	Comment    string        `json:"comment,omitempty"`
	Files      []payloadFile `json:"files,omitempty"`
	// Items is the goods and services of a draft with a ZIP archive; the
	// laid-out files, and the list of a draft without one, follow through
	// POST /requests/{ref}/attachments.
	Items []Item `json:"items,omitempty"`

	NewCounterparty *payloadSupplier `json:"new_counterparty,omitempty"`
	NewAccount      string           `json:"new_account,omitempty"`
}

// payload builds the body; *FilesLimitError when the files break the limits.
func (s *Sender) payload(ctx context.Context, d Draft) (createPayload, error) {
	p := createPayload{
		Employee:   d.EmployeeRef,
		Cash:       d.Cash.ref(),
		Firm:       d.Firm.ref(),
		Operation:  d.Operation,
		Warehouse:  d.Warehouse.ref(),
		PayMethod:  d.PayMethod,
		Account:    d.Account.ref(),
		Card:       d.Card.ref(),
		PaymentURL: d.PaymentURL,
		Purpose:    d.Purpose,
		Amount:     d.Amount,
		Comment:    d.Comment,
	}
	if d.Analytics.ref() != "" {
		p.Analytics = &payloadAnalytics{Type: d.AnalyticsType, Ref: d.Analytics.ref(), Fill: d.fill()}
	}
	if n := d.NewSupplier; n != nil {
		p.NewCounterparty = &payloadSupplier{
			Type: n.Type.ref(), Kind: n.Kind.ref(), Name: n.Name, FullName: n.FullName,
			Code: n.Code, INN: n.INN, Phone: n.Phone, IBAN: n.IBAN,
		}
	}
	p.NewAccount = d.NewAccount
	if s.archives != nil {
		items, err := s.archives.ItemsFor(ctx, d.ID)
		if err != nil {
			return p, err
		}
		p.Items = items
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

// checkFileSizes applies the limits to the files' sizes.
func checkFileSizes(sizes []int64) error {
	if len(sizes) > MaxDraftFiles {
		return &FilesLimitError{Code: "too_many"}
	}
	var total int64
	for _, n := range sizes {
		if n > MaxDraftFileBytes {
			return &FilesLimitError{Code: "file_too_large"}
		}
		total += n
	}
	if total > MaxDraftFilesBytes {
		return &FilesLimitError{Code: "too_large"}
	}
	return nil
}

// FilesSource reads a draft's attachments from the files store.
type FilesSource struct {
	repo *files.Repo
}

// NewFilesSource wraps the files repo.
func NewFilesSource(repo *files.Repo) *FilesSource { return &FilesSource{repo: repo} }

// DraftFiles returns the draft's files with their bytes, in upload order. The
// limits are checked on the metadata first, so no blob is read for a draft
// that would be refused anyway.
func (s *FilesSource) DraftFiles(ctx context.Context, draftID string) ([]DraftFile, error) {
	meta, err := s.repo.ListByScope(ctx, files.ScopePaymentRequestDraft, draftID)
	if err != nil {
		return nil, err
	}
	sizes := make([]int64, len(meta))
	for i, m := range meta {
		sizes[i] = m.SizeBytes
	}
	if err := checkFileSizes(sizes); err != nil {
		return nil, err
	}
	out := make([]DraftFile, 0, len(meta))
	for _, m := range meta {
		buf := bytes.NewBuffer(make([]byte, 0, m.SizeBytes))
		if err := s.repo.StreamTo(ctx, m, buf); err != nil {
			return nil, fmt.Errorf("file %s: %w", m.ID, err)
		}
		// Uploads are checked already; this holds drafts filed before the
		// list was agreed with 1C. An archive goes as a manual file.
		if m.MimeType != files.MimeZip && !files.PaymentDocument(m.MimeType, bytes.NewReader(buf.Bytes()), int64(buf.Len())) {
			return nil, &FilesLimitError{Code: "bad_type"}
		}
		out = append(out, DraftFile{ID: m.ID, Name: m.Name, Data: buf.Bytes()})
	}
	return out, nil
}
