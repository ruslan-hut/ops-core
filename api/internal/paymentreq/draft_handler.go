package paymentreq

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type draftStore interface {
	Insert(ctx context.Context, d Draft) error
	Get(ctx context.Context, id string) (Draft, error)
	ListByAuthor(ctx context.Context, authorID string, openOnly bool, after draftCursor, limit int64) ([]Draft, error)
	SaveFields(ctx context.Context, id string, f DraftFields) (Draft, error)
	Delete(ctx context.Context, id string) error
	Queue(ctx context.Context, id, unitRef string) (Draft, error)
	Unqueue(ctx context.Context, id string) (Draft, error)
	SaveParse(ctx context.Context, id string, res ParseResult) error
	ClearParse(ctx context.Context, id string) error
}

type oneCForm interface {
	Enabled() bool
	Context(ctx context.Context, employeeRef string) (json.RawMessage, error)
	Choices(ctx context.Context, kind string, q url.Values) (json.RawMessage, error)
}

type draftSender interface {
	SendNow(ctx context.Context, id string) (Draft, error)
	Lease() time.Duration
}

// DraftHandler serves the form: 1C's lists for the author, and the drafts.
// Only the author ever sees a draft; who may write one is the payment-request
// right (Viewer.HasRight) with a 1C employee behind the account, because 1C
// fills the request for that employee.
type DraftHandler struct {
	store       draftStore
	viewers     viewerSource
	onec        oneCForm
	sender      draftSender
	deleteFiles func(ctx context.Context, draftID string) error
	similar     recipientRequests
	parser      *DocParser
	parseFiles  draftFileSource
	dupDrafts   draftsByDocument
	dupMirror   requestsByBasis
	archives    *ArchiveService
	disputes    *Disputes
}

// WithDisputes hands drafts finance must decide to finance (case 4) instead
// of refusing them.
func (h *DraftHandler) WithDisputes(d *Disputes) *DraftHandler {
	h.disputes = d
	return h
}

// disputeRefreshWait bounds the look at 1C an opened draft on finance makes.
const disputeRefreshWait = 5 * time.Second

// NewDraftHandler wires the handler. deleteFiles drops a deleted draft's
// attachments; nil leaves them.
func NewDraftHandler(store draftStore, viewers viewerSource, onec oneCForm, sender draftSender,
	deleteFiles func(ctx context.Context, draftID string) error) *DraftHandler {
	return &DraftHandler{store: store, viewers: viewers, onec: onec, sender: sender, deleteFiles: deleteFiles}
}

// sendWait bounds how long the author's Send waits for 1C: under the
// router's 30 s request timeout. A slower answer is still recorded by the
// attempt itself; the author sees the draft queued and then sent.
const sendWait = 25 * time.Second

const draftListLimit = 50

// writer answers itself when the caller may not write requests.
func (h *DraftHandler) writer(w http.ResponseWriter, r *http.Request) (*httpx.Claims, Viewer, bool) {
	c, ok := httpx.FromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return nil, Viewer{}, false
	}
	v, err := h.viewers.ViewerFor(r.Context(), c)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return nil, Viewer{}, false
	}
	if !v.HasRight() {
		httpx.Error(w, http.StatusForbidden, "forbidden", "no right to enter payment requests", nil)
		return nil, Viewer{}, false
	}
	if v.EmployeeRef == "" {
		httpx.Error(w, http.StatusForbidden, "no_employee", "the account is not linked to a 1C employee", nil)
		return nil, Viewer{}, false
	}
	return c, v, true
}

// own loads the caller's own draft; anyone else's answers like a missing one.
func (h *DraftHandler) own(w http.ResponseWriter, r *http.Request, c *httpx.Claims) (Draft, bool) {
	d, err := h.store.Get(r.Context(), httpx.PathParam(r, "id"))
	if errors.Is(err, ErrDraftNotFound) || (err == nil && d.AuthorID != c.UserID) {
		httpx.Error(w, http.StatusNotFound, "not_found", "draft not found", nil)
		return Draft{}, false
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return Draft{}, false
	}
	return d, true
}

// FormContext returns 1C's context for the caller as the applicant.
func (h *DraftHandler) FormContext(w http.ResponseWriter, r *http.Request) {
	_, v, ok := h.writer(w, r)
	if !ok {
		return
	}
	raw, err := h.onec.Context(r.Context(), v.EmployeeRef)
	h.relay(w, raw, err)
}

// FormChoices returns one of 1C's choice lists, filtered for the caller.
func (h *DraftHandler) FormChoices(w http.ResponseWriter, r *http.Request) {
	_, v, ok := h.writer(w, r)
	if !ok {
		return
	}
	kind := httpx.PathParam(r, "kind")
	in := r.URL.Query()
	q := url.Values{"employee": {v.EmployeeRef}}
	for from, to := range map[string]string{"q": "q", "owner": "owner", "ownerType": "owner_type", "limit": "limit"} {
		if s := strings.TrimSpace(in.Get(from)); s != "" {
			q.Set(to, s)
		}
	}
	raw, err := h.onec.Choices(r.Context(), kind, q)
	h.relay(w, raw, err)
}

func (h *DraftHandler) relay(w http.ResponseWriter, raw json.RawMessage, err error) {
	var oe *OneCError
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	case errors.Is(err, ErrOneCDisabled):
		httpx.Error(w, http.StatusServiceUnavailable, "onec_disabled", "1C is not connected", nil)
	case errors.As(err, &oe):
		status := oe.Status
		if status < 400 || status > 499 {
			status = http.StatusBadRequest
		}
		httpx.Error(w, status, "onec_"+strings.ToLower(oe.Code), oe.Message, oe.Fields)
	default:
		slog.Warn("paymentreq.onec_unavailable", "err", err)
		httpx.Error(w, http.StatusBadGateway, "onec_unavailable", "1C did not answer", nil)
	}
}

// ListDrafts returns the caller's drafts, including sent ones unless open=1.
func (h *DraftHandler) ListDrafts(w http.ResponseWriter, r *http.Request) {
	c, _, ok := h.writer(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	after := draftCursor{id: q.Get("afterId")}
	if after.id != "" || q.Get("afterAt") != "" {
		at, err := time.Parse(time.RFC3339Nano, q.Get("afterAt"))
		if err != nil || after.id == "" {
			httpx.Error(w, http.StatusBadRequest, "bad_cursor", "expected afterId and afterAt", nil)
			return
		}
		after.at = at
	}
	ds, err := h.store.ListByAuthor(r.Context(), c.UserID, q.Get("open") == "1", after, draftListLimit+1)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	more := len(ds) > draftListLimit
	if more {
		ds = ds[:draftListLimit]
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": ds, "hasMore": more})
}

// connected answers 503 when no 1C is configured: a draft could never leave.
func (h *DraftHandler) connected(w http.ResponseWriter) bool {
	if h.onec.Enabled() {
		return true
	}
	httpx.Error(w, http.StatusServiceUnavailable, "onec_disabled", "1C is not connected", nil)
	return false
}

// CreateDraft starts a draft with whatever the author filled so far.
func (h *DraftHandler) CreateDraft(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.writer(w, r)
	if !ok || !h.connected(w) {
		return
	}
	var f DraftFields
	if !httpx.ReadJSON(w, r, &f) {
		return
	}
	f.Normalize()
	now := time.Now().UTC()
	d := Draft{
		ID:          uuid.NewString(),
		AuthorID:    c.UserID,
		AuthorEmail: c.Email,
		EmployeeRef: v.EmployeeRef,
		DraftFields: f,
		DocKey:      docKeyOf(f),
		Status:      DraftEditing,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := h.store.Insert(r.Context(), d); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	httpx.JSON(w, http.StatusCreated, d)
}

// GetDraft returns one of the caller's drafts.
func (h *DraftHandler) GetDraft(w http.ResponseWriter, r *http.Request) {
	c, _, ok := h.writer(w, r)
	if !ok {
		return
	}
	d, ok := h.own(w, r, c)
	if !ok {
		return
	}
	if d.Status == DraftDispute && h.disputes != nil {
		// Opening the draft is when its author wants to know: ask 1C now
		// rather than wait for the next sweep. A failed look shows it as it was.
		ctx, cancel := context.WithTimeout(r.Context(), disputeRefreshWait)
		fresh, err := h.disputes.Refresh(ctx, d)
		cancel()
		if err != nil {
			slog.Warn("paymentreq.dispute_refresh_failed", "draft", d.ID, "err", err)
		} else {
			d = fresh
		}
	}
	httpx.JSON(w, http.StatusOK, d)
}

// SaveDraft replaces the fields of an editable draft.
func (h *DraftHandler) SaveDraft(w http.ResponseWriter, r *http.Request) {
	c, _, ok := h.writer(w, r)
	if !ok {
		return
	}
	d, ok := h.own(w, r, c)
	if !ok {
		return
	}
	var f DraftFields
	if !httpx.ReadJSON(w, r, &f) {
		return
	}
	f.Normalize()
	saved, err := h.store.SaveFields(r.Context(), d.ID, f)
	if h.writeFailed(w, err) {
		return
	}
	httpx.JSON(w, http.StatusOK, saved)
}

// DeleteDraft removes an editable draft and its files.
func (h *DraftHandler) DeleteDraft(w http.ResponseWriter, r *http.Request) {
	c, _, ok := h.writer(w, r)
	if !ok {
		return
	}
	d, ok := h.own(w, r, c)
	if !ok {
		return
	}
	if h.writeFailed(w, h.store.Delete(r.Context(), d.ID)) {
		return
	}
	if h.deleteFiles != nil {
		if err := h.deleteFiles(r.Context(), d.ID); err != nil {
			slog.Error("paymentreq.draft_files_delete_failed", "draft", d.ID, "err", err)
		}
	}
	if h.archives != nil {
		if err := h.archives.DeleteDraft(r.Context(), d.ID); err != nil {
			slog.Error("paymentreq.draft_archive_delete_failed", "draft", d.ID, "err", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// SendDraft checks the draft, queues it and tries 1C at once. The answer is the
// draft as the attempt left it: sent, back with 1C's reasons, or queued for a
// retry when 1C did not answer.
func (h *DraftHandler) SendDraft(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.writer(w, r)
	if !ok {
		return
	}
	d, ok := h.own(w, r, c)
	if !ok || !h.connected(w) {
		return
	}
	if !d.Editable() {
		httpx.Error(w, http.StatusConflict, "locked", "draft already sent", nil)
		return
	}
	errs := d.Check()
	if h.archives != nil {
		h.archives.SyncDraft(r.Context(), d.ID)
		a, err := h.archives.Draft(r.Context(), d.ID)
		switch {
		case errors.Is(err, ErrArchiveNotFound):
		case err != nil:
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		case a.HoldsSend():
			httpx.Error(w, http.StatusConflict, "archive_busy", "the archive is still being read", nil)
			return
		default:
			errs = append(errs, archiveErrors(d.DraftFields, a)...)
		}
	}
	if len(errs) > 0 {
		httpx.Error(w, http.StatusBadRequest, "invalid", "draft is incomplete", errs)
		return
	}
	// Finance decides a typed supplier or account that points at someone
	// else (case 4): such a draft does not reach 1C, however the form got here.
	why, err := dispute(r.Context(), h.onec, v.EmployeeRef, d.DraftFields)
	if err != nil {
		h.relay(w, nil, err)
		return
	}
	if why != "" {
		h.toFinance(w, r, d, why)
		return
	}
	queued, err := h.store.Queue(r.Context(), d.ID, c.UnitID)
	if h.writeFailed(w, err) {
		return
	}
	// The attempt outlives the author's request: once claimed it must record
	// its outcome, so it runs on its own deadline and we wait for it a while.
	type result struct {
		d   Draft
		err error
	}
	done := make(chan result, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), h.sender.Lease())
		defer cancel()
		sent, err := h.sender.SendNow(ctx, queued.ID)
		done <- result{sent, err}
	}()
	select {
	case res := <-done:
		switch {
		case errors.Is(res.err, ErrDraftNotFound):
			// Another sender took it first; it will record the outcome.
			httpx.JSON(w, http.StatusAccepted, queued)
		case res.err != nil:
			slog.Error("paymentreq.draft_send_failed", "draft", d.ID, "err", res.err)
			httpx.JSON(w, http.StatusAccepted, queued)
		default:
			httpx.JSON(w, http.StatusOK, res.d)
		}
	case <-time.After(sendWait):
		httpx.JSON(w, http.StatusAccepted, queued)
	}
}

// toFinance hands the draft to finance as an appeal and answers with it
// waiting there. An appeal finance has already decided (the same draft, sent
// again, still pointing at someone else) leaves the draft with its author:
// 422 finance_review with the decision.
func (h *DraftHandler) toFinance(w http.ResponseWriter, r *http.Request, d Draft, why string) {
	if h.disputes == nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "finance_review", "finance decides this recipient", map[string]string{"reason": why})
		return
	}
	out, open, err := h.disputes.Open(r.Context(), d, why)
	var le *FilesLimitError
	var oe *OneCError
	var ue *UnavailableError
	switch {
	case errors.As(err, &le):
		httpx.Error(w, http.StatusBadRequest, "invalid", "draft is incomplete", []FieldError{{Field: "files", Message: le.Code}})
		return
	case errors.As(err, &oe), errors.As(err, &ue), errors.Is(err, ErrOneCDisabled):
		h.relay(w, nil, err)
		return
	case h.writeFailed(w, err):
		return
	}
	if open {
		httpx.JSON(w, http.StatusOK, out)
		return
	}
	details := map[string]string{"reason": why}
	if out.Dispute != nil {
		details["comment"] = out.Dispute.Comment
	}
	httpx.Error(w, http.StatusUnprocessableEntity, "finance_review", "finance has decided this recipient", details)
}

// CancelDraft takes a queued draft back from the sender, so the author can
// edit or delete it. One being sent this moment answers 409: its outcome
// will be on the draft in a moment.
func (h *DraftHandler) CancelDraft(w http.ResponseWriter, r *http.Request) {
	c, _, ok := h.writer(w, r)
	if !ok {
		return
	}
	d, ok := h.own(w, r, c)
	if !ok {
		return
	}
	back, err := h.store.Unqueue(r.Context(), d.ID)
	if h.writeFailed(w, err) {
		return
	}
	httpx.JSON(w, http.StatusOK, back)
}

func (h *DraftHandler) writeFailed(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrDraftLocked):
		httpx.Error(w, http.StatusConflict, "locked", "draft already sent", nil)
	case errors.Is(err, ErrDraftNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "draft not found", nil)
	default:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
	}
	return true
}

// CanReadDraft lets the files store serve a draft's attachments to its author.
func (h *DraftHandler) CanReadDraft(ctx context.Context, c *httpx.Claims, id string) bool {
	d, err := h.store.Get(ctx, id)
	return err == nil && c != nil && d.AuthorID == c.UserID
}

// DraftFileRemoved drops the draft's reading of its document: it may have
// been read off the file taken away; and an archive takes the files laid out
// of it along. Called by the files store before it deletes a draft's file, so
// a failure leaves both in place.
func (h *DraftHandler) DraftFileRemoved(ctx context.Context, id, fileID string) error {
	if err := h.store.ClearParse(ctx, id); err != nil {
		return err
	}
	if h.archives == nil {
		return nil
	}
	return h.archives.DraftFileRemoved(ctx, id, fileID)
}

// CanAttachToDraft: the author, while the draft is editable and they hold the right.
func (h *DraftHandler) CanAttachToDraft(ctx context.Context, c *httpx.Claims, id string) bool {
	if c == nil {
		return false
	}
	d, err := h.store.Get(ctx, id)
	if err != nil || d.AuthorID != c.UserID || !d.Editable() {
		return false
	}
	v, err := h.viewers.ViewerFor(ctx, c)
	return err == nil && v.HasRight()
}
