package paymentreq

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

const (
	defaultPageSize = 50
	maxPageSize     = 200

	maskEdge   = 4
	maskFill   = "***"
	maskMinLen = 12
)

// Whether the bank gateway may pay from a request's cash desk, on its card.
const (
	BankConnected    = "connected"
	BankNotConnected = "not_connected"
)

// bankAccessTimeout bounds how long a card waits for the bank gateway's accounts.
const bankAccessTimeout = 2 * time.Second

type requestStore interface {
	ListVisible(ctx context.Context, v Viewer, f ListFilter, limit, offset int64) ([]Request, int64, error)
	VisibleApplicants(ctx context.Context, v Viewer) ([]string, error)
	VisibleStatuses(ctx context.Context, v Viewer) ([]string, error)
	VisibleCashDesks(ctx context.Context, v Viewer) ([]CashDesk, error)
	Get(ctx context.Context, ref string) (Request, error)
	CardNumber(ctx context.Context, ref string) (string, error)
}

type viewerSource interface {
	ViewerFor(ctx context.Context, c *httpx.Claims) (Viewer, error)
}

type peopleLookup interface {
	FindManyByOneCRef(ctx context.Context, refs []string) ([]auth.User, error)
}

type unitLookup interface {
	UnitName(id string) string
}

type accountsSource interface {
	PaymentAccounts(ctx context.Context) ([]string, error)
}

// Handler serves the read-only section. Status, approval and payment stay in 1C.
type Handler struct {
	store    requestStore
	viewers  viewerSource
	people   peopleLookup
	units    unitLookup
	history  historyStore
	docs     *DocCache
	archives *ArchiveService
	bank     accountsSource
	onecZone *time.Location
}

// NewHandler wires the handler.
func NewHandler(store requestStore, viewers viewerSource, people peopleLookup, units unitLookup) *Handler {
	return &Handler{store: store, viewers: viewers, people: people, units: units}
}

// WithBank lets the card say whether its cash desk's account is connected.
func (h *Handler) WithBank(b accountsSource) *Handler {
	h.bank = b
	return h
}

// WithOneCZone names the time zone 1C's clock runs in. Without it 1C's times
// are answered as stored.
func (h *Handler) WithOneCZone(loc *time.Location) *Handler {
	h.onecZone = loc
	return h
}

// oneCInstant is the moment a stored 1C time stands for. 1C sends its local
// time without a zone and it is stored as if it were UTC; the period filter,
// the order of pushes and the file stamps compare it that way, so only what is
// shown as a moment goes through here.
func (h *Handler) oneCInstant(t time.Time) time.Time {
	if t.IsZero() || h.onecZone == nil {
		return t
	}
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), h.onecZone).UTC()
}

// row is a request with the names its refs stand for. Payment details stay out:
// Request excludes them from JSON.
type row struct {
	Request
	ApplicantName string `json:"applicantName,omitempty"`
	UnitName      string `json:"unitName,omitempty"`
	ApproverName  string `json:"approverName,omitempty"`
	// Remarks: the last automatic check of the request found something.
	Remarks bool `json:"remarks,omitempty"`
	// ManualControl: the last check had no invoice to compare and left the
	// request to finance.
	ManualControl bool `json:"manualControl,omitempty"`
}

// card is one request as its page shows it. PaymentMask is enough for a quick
// check against a document; the full numbers need their own logged request.
type card struct {
	row
	PaymentMask *paymentDetails `json:"paymentMask,omitempty"`
	PaymentURL  string          `json:"paymentUrl,omitempty"`
	// BankAccess is BankConnected or BankNotConnected; absent for a cash desk
	// with no account and while the bank gateway cannot say.
	BankAccess string `json:"bankAccess,omitempty"`
}

// paymentDetails is a request's payment details, in full or masked.
type paymentDetails struct {
	Account    string `json:"account,omitempty"`
	BankName   string `json:"bankName,omitempty"`
	CardNumber string `json:"cardNumber,omitempty"`
	// CardUnreadable means a number is stored but cannot be decrypted, so that
	// the screen does not read as "no card".
	CardUnreadable bool `json:"cardUnreadable,omitempty"`
}

// viewer answers the request itself when the viewer cannot be built.
func (h *Handler) viewer(w http.ResponseWriter, r *http.Request) (*httpx.Claims, Viewer, bool) {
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
	return c, v, true
}

// visible loads a request the caller may see. A request they may not see answers
// the same as one that does not exist, so a ref reveals nothing.
func (h *Handler) visible(w http.ResponseWriter, r *http.Request) (*httpx.Claims, Request, bool) {
	c, v, ok := h.viewer(w, r)
	if !ok {
		return nil, Request{}, false
	}
	q, err := h.store.Get(r.Context(), httpx.PathParam(r, "ref"))
	if errors.Is(err, ErrNotFound) || (err == nil && !v.CanView(q)) {
		httpx.Error(w, http.StatusNotFound, "not_found", "payment request not found", nil)
		return nil, Request{}, false
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return nil, Request{}, false
	}
	return c, q, true
}

// List returns one page of the requests the caller may see.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	_, v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if !v.CanOpenSection() {
		httpx.Error(w, http.StatusForbidden, "forbidden", "no access to payment requests", nil)
		return
	}
	f, err := listFilter(r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_filter", err.Error(), nil)
		return
	}
	if r.URL.Query().Get("mine") == "1" {
		if v.EmployeeRef == "" {
			httpx.JSON(w, http.StatusOK, map[string]any{"rows": []row{}, "total": 0})
			return
		}
		f.ApplicantRef = v.EmployeeRef
	}
	if r.URL.Query().Get("remarks") == "1" {
		if h.history == nil {
			httpx.JSON(w, http.StatusOK, map[string]any{"rows": []row{}, "total": 0})
			return
		}
		refs, err := h.history.RemarkRefs(r.Context())
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		}
		f.Refs = refs
	}
	limit, offset := pageParams(r)
	rows, total, err := h.store.ListVisible(r.Context(), v, f, limit, offset)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	out := h.named(r.Context(), rows)
	h.markRemarks(r.Context(), out)
	httpx.JSON(w, http.StatusOK, map[string]any{"rows": out, "total": total})
}

// markRemarks flags the rows whose last check left remarks, or left the
// request to finance for want of an invoice. A failed read
// costs the flags, not the list.
func (h *Handler) markRemarks(ctx context.Context, rows []row) {
	if h.history == nil || len(rows) == 0 {
		return
	}
	refs := make([]string, len(rows))
	for i, q := range rows {
		refs[i] = q.Ref
	}
	with, err := h.history.WithRemarks(ctx, refs)
	if err != nil {
		slog.Warn("paymentreq.remarks_failed", "err", err)
		return
	}
	manual, err := h.history.WithManual(ctx, refs)
	if err != nil {
		slog.Warn("paymentreq.manual_failed", "err", err)
	}
	for i := range rows {
		rows[i].Remarks = with[rows[i].Ref]
		rows[i].ManualControl = manual[rows[i].Ref]
	}
}

// applicant is one choice of the list's applicant filter. Self marks the
// caller, so the screen knows whether a "mine" switch would narrow anything.
type applicant struct {
	Ref  string `json:"ref"`
	Name string `json:"name,omitempty"`
	Self bool   `json:"self,omitempty"`
}

// Applicants lists who wrote the requests the caller may see, by name.
func (h *Handler) Applicants(w http.ResponseWriter, r *http.Request) {
	_, v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if !v.CanOpenSection() {
		httpx.Error(w, http.StatusForbidden, "forbidden", "no access to payment requests", nil)
		return
	}
	refs, err := h.store.VisibleApplicants(r.Context(), v)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	names := map[string]string{}
	users, err := h.people.FindManyByOneCRef(r.Context(), refs)
	if err != nil {
		slog.Warn("paymentreq.names_failed", "err", err)
	}
	for _, u := range users {
		names[u.OneCRef] = u.Name
	}
	out := make([]applicant, 0, len(refs))
	for _, ref := range refs {
		if ref != "" {
			out = append(out, applicant{Ref: ref, Name: names[ref], Self: ref == v.EmployeeRef})
		}
	}
	// Unnamed people go last, so the list reads as a list of names.
	slices.SortFunc(out, func(a, b applicant) int { return compareNamed(a.Name, a.Ref, b.Name, b.Ref) })
	httpx.JSON(w, http.StatusOK, map[string]any{"rows": out})
}

// compareNamed orders by name, then by ref, with the unnamed last.
func compareNamed(aName, aRef, bName, bRef string) int {
	if (aName == "") != (bName == "") {
		return cmp.Compare(bName, aName)
	}
	return cmp.Or(cmp.Compare(aName, bName), cmp.Compare(aRef, bRef))
}

// FilterOptions lists the cash desks and the statuses of the requests the
// caller may see. Statuses go as 1C sends them: a new one shows up by itself.
func (h *Handler) FilterOptions(w http.ResponseWriter, r *http.Request) {
	_, v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if !v.CanOpenSection() {
		httpx.Error(w, http.StatusForbidden, "forbidden", "no access to payment requests", nil)
		return
	}
	cash, err := h.store.VisibleCashDesks(r.Context(), v)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	statuses, err := h.store.VisibleStatuses(r.Context(), v)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	slices.SortFunc(cash, func(a, b CashDesk) int { return compareNamed(a.Name, a.Ref, b.Name, b.Ref) })
	statuses = slices.DeleteFunc(statuses, func(s string) bool { return s == "" })
	httpx.JSON(w, http.StatusOK, map[string]any{"cash": cash, "statuses": statuses})
}

// Get returns one request with its payment details masked.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	_, q, ok := h.visible(w, r)
	if !ok {
		return
	}
	out := card{row: h.named(r.Context(), []Request{q})[0], PaymentURL: q.PaymentURL}
	out.ChangedAt = h.oneCInstant(q.ChangedAt)
	if q.Account != "" || q.BankName != "" || q.CardEnc != "" {
		details, err := h.details(r.Context(), q)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		}
		out.PaymentMask = &paymentDetails{
			Account:        maskNumber(details.Account),
			BankName:       details.BankName,
			CardNumber:     maskNumber(details.CardNumber),
			CardUnreadable: details.CardUnreadable,
		}
	}
	out.BankAccess = h.bankAccess(r.Context(), q)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, out)
}

// bankAccess reads live, not off the last check, so a request never checked
// has it too. A failed read costs the badge, not the card.
func (h *Handler) bankAccess(ctx context.Context, q Request) string {
	iban := normalIBAN(q.CashIBAN)
	if h.bank == nil || iban == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, bankAccessTimeout)
	defer cancel()
	accounts, err := h.bank.PaymentAccounts(ctx)
	if err != nil {
		if bankReason(err) != BankDisabled {
			slog.Warn("paymentreq.card_accounts_unavailable", "ref", q.Ref, "err", err)
		}
		return ""
	}
	if slices.Contains(accounts, iban) {
		return BankConnected
	}
	return BankNotConnected
}

// details reads a request's payment details in full. A card that cannot be
// decrypted is reported in the result, so the account still reaches the screen.
func (h *Handler) details(ctx context.Context, q Request) (paymentDetails, error) {
	out := paymentDetails{Account: q.Account, BankName: q.BankName}
	if q.CardEnc == "" {
		return out, nil
	}
	number, err := h.store.CardNumber(ctx, q.Ref)
	if errors.Is(err, ErrCardUnreadable) {
		slog.Warn("paymentreq.card_unreadable", "ref", q.Ref)
		out.CardUnreadable = true
		return out, nil
	}
	if err != nil {
		return paymentDetails{}, err
	}
	out.CardNumber = number
	return out, nil
}

// maskNumber keeps the first and last four characters. A value too short to hide
// anything by that rule is hidden whole.
func maskNumber(v string) string {
	if v == "" {
		return ""
	}
	chars := []rune(strings.Join(strings.Fields(v), ""))
	if len(chars) < maskMinLen {
		return maskFill
	}
	return string(chars[:maskEdge]) + maskFill + string(chars[len(chars)-maskEdge:])
}

// PaymentDetails returns the account and card of one request. Every answer is
// logged with who asked and for which request, never with the values.
func (h *Handler) PaymentDetails(w http.ResponseWriter, r *http.Request) {
	c, q, ok := h.visible(w, r)
	if !ok {
		return
	}
	out, err := h.details(r.Context(), q)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	slog.Info("paymentreq.details_viewed", "actor", c.Email, "ref", q.Ref)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, out)
}

// named adds people and department names. Without them the request is still
// correct, so a failed lookup costs the names rather than the answer.
func (h *Handler) named(ctx context.Context, rows []Request) []row {
	refs := make([]string, 0, len(rows)*2)
	for _, q := range rows {
		refs = append(refs, q.ApplicantRef)
		if q.ApproverRef != "" {
			refs = append(refs, q.ApproverRef)
		}
	}
	names := map[string]string{}
	users, err := h.people.FindManyByOneCRef(ctx, refs)
	if err != nil {
		slog.Warn("paymentreq.names_failed", "err", err)
	}
	for _, u := range users {
		names[u.OneCRef] = u.Name
	}
	out := make([]row, 0, len(rows))
	for _, q := range rows {
		if !q.Active && q.DeletedAt == nil && !q.SyncedAt.IsZero() {
			// Retired before the mark had its own date: synced_at holds it.
			at := q.SyncedAt
			q.DeletedAt = &at
		}
		out = append(out, row{
			Request:       q,
			ApplicantName: names[q.ApplicantRef],
			UnitName:      h.units.UnitName(q.UnitRef),
			ApproverName:  names[q.ApproverRef],
		})
	}
	return out
}

// dateLayout is how the list's period comes: a calendar day, read in 1C's own
// wall time, as the dates are stored.
const dateLayout = "2006-01-02"

// listFilter reads the list's filter. The period is inclusive of both days.
func listFilter(r *http.Request) (ListFilter, error) {
	q := r.URL.Query()
	f := ListFilter{
		ApplicantRef: strings.TrimSpace(q.Get("applicant")),
		CashRef:      strings.TrimSpace(q.Get("cash")),
		Status:       strings.TrimSpace(q.Get("status")),
		Recipient:    strings.TrimSpace(q.Get("recipient")),
		Query:        strings.TrimSpace(q.Get("q")),
		WithDeleted:  q.Get("deleted") == "1",
	}
	if s := q.Get("from"); s != "" {
		t, err := time.Parse(dateLayout, s)
		if err != nil {
			return ListFilter{}, errors.New("from must be YYYY-MM-DD")
		}
		f.From = t
	}
	if s := q.Get("to"); s != "" {
		t, err := time.Parse(dateLayout, s)
		if err != nil {
			return ListFilter{}, errors.New("to must be YYYY-MM-DD")
		}
		f.To = t.AddDate(0, 0, 1)
	}
	if !f.From.IsZero() && !f.To.IsZero() && !f.From.Before(f.To) {
		return ListFilter{}, errors.New("from is after to")
	}
	return f, nil
}

func pageParams(r *http.Request) (limit, offset int64) {
	limit = defaultPageSize
	if n, err := strconv.ParseInt(r.URL.Query().Get("limit"), 10, 64); err == nil && n > 0 && n <= maxPageSize {
		limit = n
	}
	if n, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64); err == nil && n > 0 {
		offset = n
	}
	return limit, offset
}
