package paymentreq

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// A duplicate is a request for a document some earlier request already
// carried (owner's decision 2026-11-17). A document is known by the payee's
// code (ЄДРПОУ/РНОКПП, else the counterparty in 1C), its own number without
// spaces or case, and its date. The form only warns: the author decides.

// DocumentRef is the supplier's document a request pays, as read off it and
// confirmed by the author. Date is YYYY-MM-DD.
type DocumentRef struct {
	Number        string `bson:"number,omitempty"         json:"number,omitempty"`
	Date          string `bson:"date,omitempty"           json:"date,omitempty"`
	RecipientCode string `bson:"recipient_code,omitempty" json:"recipientCode,omitempty"`
}

func (d *DocumentRef) normalize() {
	d.Number = strings.TrimSpace(d.Number)
	d.Date = strings.TrimSpace(d.Date)
	d.RecipientCode = strings.Join(strings.Fields(d.RecipientCode), "")
	if _, err := time.Parse(time.DateOnly, d.Date); err != nil {
		d.Date = ""
	}
}

func (d *DocumentRef) empty() bool {
	return d == nil || (d.Number == "" && d.Date == "" && d.RecipientCode == "")
}

// DocKey is what a document is compared by. Code, Counterparty and Name are
// three ways of naming the payee, tried in that order (samePayee).
type DocKey struct {
	Number       string `bson:"number"`
	Date         string `bson:"date"`
	Code         string `bson:"code,omitempty"`
	Counterparty string `bson:"counterparty,omitempty"`
	Name         string `bson:"name,omitempty"`
}

// docNumberKey is a document number as compared: no whitespace, no case, no
// leading «№» (the parser and people both put it in front sometimes).
func docNumberKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	return strings.TrimLeft(b.String(), "№#")
}

// valid reports whether the key names a document at all: a number, a date
// and some way to name the payee.
func (k DocKey) valid() bool {
	return k.Number != "" && k.Date != "" && (k.Code != "" || k.Counterparty != "" || k.Name != "")
}

// samePayee compares the payee by the strongest name both sides have: the
// code, else the 1C counterparty, else the counterparty's name. Two codes that
// differ are two payees, whatever the names say.
func samePayee(a, b DocKey) bool {
	switch {
	case a.Code != "" && b.Code != "":
		return a.Code == b.Code
	case a.Counterparty != "" && b.Counterparty != "":
		return strings.EqualFold(a.Counterparty, b.Counterparty)
	case a.Name != "" && b.Name != "":
		return strings.EqualFold(strings.TrimSpace(a.Name), strings.TrimSpace(b.Name))
	}
	return false
}

// sameDocument reports whether two keys name one document.
func sameDocument(a, b DocKey) bool {
	return a.valid() && b.valid() && a.Number == b.Number && a.Date == b.Date && samePayee(a, b)
}

// DocumentKey is the draft's document key; ok is false when the draft names no
// document. The payee's code is the document's own, else the typed supplier's,
// else the code 1C has for the picked counterparty.
func (f DraftFields) DocumentKey() (DocKey, bool) {
	if f.Document.empty() {
		return DocKey{}, false
	}
	k := DocKey{
		Number: docNumberKey(f.Document.Number),
		Date:   f.Document.Date,
		Code:   f.Document.RecipientCode,
	}
	switch {
	case f.NewSupplier != nil:
		if k.Code == "" {
			k.Code = f.NewSupplier.Code
		}
		k.Name = f.NewSupplier.Name
	case f.Analytics != nil && f.AnalyticsType == AnalyticsCounterparty:
		if k.Code == "" {
			k.Code = f.Analytics.Code
		}
		k.Counterparty = f.Analytics.Ref
		k.Name = f.Analytics.Name
	}
	return k, k.valid()
}

// mirrorDocKey is the key of the document a mirrored request stands on.
func mirrorDocKey(q Request) DocKey {
	if q.Basis == nil || q.Basis.Date == nil {
		return DocKey{}
	}
	return DocKey{
		Number:       docNumberKey(q.Basis.Number),
		Date:         q.Basis.Date.UTC().Format(time.DateOnly),
		Code:         q.RecipientCode,
		Counterparty: q.RecipientRef,
		Name:         q.Recipient,
	}
}

// docDupScan bounds how many candidates of one number and date are read.
const docDupScan = 100

type draftsByDocument interface {
	ByDocument(ctx context.Context, number, date string, limit int64) ([]Draft, error)
}

type requestsByBasis interface {
	ByBasisDate(ctx context.Context, date time.Time, limit int64) ([]Request, error)
	Get(ctx context.Context, ref string) (Request, error)
}

// WithDuplicates lets the form warn about a document an earlier request
// already carried.
func (h *DraftHandler) WithDuplicates(drafts draftsByDocument, mirror requestsByBasis) *DraftHandler {
	h.dupDrafts, h.dupMirror = drafts, mirror
	return h
}

// Kinds of a duplicate the caller may open.
const (
	duplicateDraft   = "draft"
	duplicateRequest = "request"
)

// duplicateRow is a match the caller may open: their own draft (ID is the
// draft's, Status a draft status) or a request in the mirror they can see
// (ID is its ref, Status 1C's).
type duplicateRow struct {
	Kind   string     `json:"kind"`
	ID     string     `json:"id"`
	Number string     `json:"number,omitempty"`
	Date   *time.Time `json:"date,omitempty"`
	Status string     `json:"status"`
}

func requestRow(q Request) duplicateRow {
	date := q.Date
	return duplicateRow{Kind: duplicateRequest, ID: q.Ref, Number: q.Number, Date: &date, Status: q.Status}
}

// FormDuplicates answers whether an earlier draft or mirrored request carried
// the same document. A match the caller may not open comes only as a count,
// like the same-amount warning: the fact without whose request it is. draft
// is the draft being edited; it and the request it became are left out.
func (h *DraftHandler) FormDuplicates(w http.ResponseWriter, r *http.Request) {
	c, v, ok := h.writer(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	doc := DocumentRef{Number: q.Get("number"), Date: q.Get("date"), RecipientCode: q.Get("code")}
	doc.normalize()
	key := DocKey{
		Number: docNumberKey(doc.Number), Date: doc.Date, Code: doc.RecipientCode,
		Counterparty: strings.TrimSpace(q.Get("counterparty")), Name: strings.TrimSpace(q.Get("name")),
	}
	out := map[string]any{"matches": []duplicateRow{}, "hidden": 0}
	if h.dupDrafts == nil || h.dupMirror == nil || !key.valid() {
		httpx.JSON(w, http.StatusOK, out)
		return
	}
	matches, hidden, err := h.duplicates(r.Context(), c, v, key, q.Get("draft"))
	if err != nil {
		slog.Warn("paymentreq.duplicates_failed", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	out["matches"], out["hidden"] = matches, hidden
	httpx.JSON(w, http.StatusOK, out)
}

func (h *DraftHandler) duplicates(ctx context.Context, c *httpx.Claims, v Viewer, key DocKey, self string) ([]duplicateRow, int, error) {
	day, _ := time.Parse(time.DateOnly, key.Date)
	drafts, err := h.dupDrafts.ByDocument(ctx, key.Number, key.Date, docDupScan)
	if err != nil {
		return nil, 0, err
	}
	requests, err := h.dupMirror.ByBasisDate(ctx, day, docDupScan)
	if err != nil {
		return nil, 0, err
	}
	// A full page may hide a match: rare enough (a number and a date, a day's
	// bases) to say so in the log rather than page through.
	if len(drafts) >= docDupScan || len(requests) >= docDupScan {
		slog.Warn("paymentreq.duplicates_truncated", "drafts", len(drafts), "requests", len(requests), "date", key.Date)
	}

	// The request the edited draft became is that draft, not a duplicate of it.
	skipRef := map[string]bool{}
	for _, d := range drafts {
		if d.ID == self && d.AuthorID == c.UserID && d.OneCRef != "" {
			skipRef[strings.ToLower(d.OneCRef)] = true
		}
	}
	matches, hidden := []duplicateRow{}, 0
	seenRef := map[string]bool{}
	for _, q := range requests {
		ref := strings.ToLower(q.Ref)
		if skipRef[ref] || !sameDocument(key, mirrorDocKey(q)) {
			continue
		}
		// A draft that became this request is this request, deleted or not.
		seenRef[ref] = true
		if !q.Active {
			continue
		}
		if !v.CanView(q) {
			hidden++
			continue
		}
		matches = append(matches, requestRow(q))
	}
	for _, d := range drafts {
		if d.ID == self && d.AuthorID == c.UserID {
			continue
		}
		dk, ok := d.DocumentKey()
		if !ok || !sameDocument(key, dk) || (d.OneCRef != "" && seenRef[strings.ToLower(d.OneCRef)]) {
			continue
		}
		row, hide, err := h.draftDuplicate(ctx, c, v, d)
		switch {
		case err != nil:
			return nil, 0, err
		case row != nil:
			matches = append(matches, *row)
		case hide:
			hidden++
		}
	}
	return matches, hidden, nil
}

// draftDuplicate is how a matching draft shows. A sent one is the mirrored
// request it became: shown if the caller may see it, counted if not, left out
// once 1C deleted it. An unsent one is the caller's own draft or, anyone
// else's, a count — drafts are their author's alone.
func (h *DraftHandler) draftDuplicate(ctx context.Context, c *httpx.Claims, v Viewer, d Draft) (*duplicateRow, bool, error) {
	own := d.AuthorID == c.UserID
	ownRow := &duplicateRow{Kind: duplicateDraft, ID: d.ID, Number: d.OneCNumber, Status: d.Status}
	if d.OneCRef == "" {
		if own {
			return ownRow, false, nil
		}
		return nil, true, nil
	}
	q, err := h.dupMirror.Get(ctx, d.OneCRef)
	switch {
	case errors.Is(err, ErrNotFound):
		if own {
			return ownRow, false, nil
		}
		return nil, true, nil
	case err != nil:
		return nil, false, err
	case !q.Active:
		return nil, false, nil
	case v.CanView(q):
		row := requestRow(q)
		return &row, false, nil
	case own:
		return ownRow, false, nil
	}
	return nil, true, nil
}
