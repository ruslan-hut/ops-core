package paymentreq

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// similarWindow is how far back a request to the same recipient for the same
// amount is looked for (owner's decision 2026-11-17). Such a match is a weak
// sign, not a duplicate: the form only warns.
const similarWindow = 60 * 24 * time.Hour

// similarScan bounds how many of the recipient's requests are read to find
// the ones with the same amount.
const similarScan = 200

type recipientRequests interface {
	ToRecipient(ctx context.Context, recipient string, since time.Time, limit int64) ([]Request, error)
}

// similarRow is a match the author may open.
type similarRow struct {
	Ref    string    `json:"ref"`
	Number string    `json:"number"`
	Date   time.Time `json:"date"`
	Status string    `json:"status"`
}

// WithSimilar lets the form warn about requests to the same recipient for the
// same amount.
func (h *DraftHandler) WithSimilar(s recipientRequests) *DraftHandler {
	h.similar = s
	return h
}

// FormSimilar answers whether live requests to this recipient for this amount
// exist in the last 60 days. The matches the caller may see come with their
// number; the rest only as a count, so the warning reveals no one else's
// request. exclude leaves out the request the draft itself became.
func (h *DraftHandler) FormSimilar(w http.ResponseWriter, r *http.Request) {
	_, v, ok := h.writer(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	amount := amountKey(q.Get("amount"))
	out := map[string]any{"matches": []similarRow{}, "hidden": 0, "days": int(similarWindow.Hours() / 24)}
	if h.similar == nil || amount == "" {
		httpx.JSON(w, http.StatusOK, out)
		return
	}
	rows, err := h.similar.ToRecipient(r.Context(), q.Get("recipient"), time.Now().Add(-similarWindow), similarScan)
	if err != nil {
		slog.Warn("paymentreq.similar_failed", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	exclude := q.Get("exclude")
	matches, hidden := []similarRow{}, 0
	for _, row := range rows {
		if amountKey(row.Amount) != amount || (exclude != "" && strings.EqualFold(row.Ref, exclude)) {
			continue
		}
		if !v.CanView(row) {
			hidden++
			continue
		}
		matches = append(matches, similarRow{Ref: row.Ref, Number: row.Number, Date: row.Date, Status: row.Status})
	}
	out["matches"], out["hidden"] = matches, hidden
	httpx.JSON(w, http.StatusOK, out)
}

// amountKey is a decimal text without trailing zeros, so 1C's "1000" and the
// form's "1000.00" compare equal. Text that is not a plain decimal gives "".
func amountKey(s string) string {
	s = strings.TrimSpace(s)
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" || !allDigits(whole) || (frac != "" && !allDigits(frac)) {
		return ""
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	frac = strings.TrimRight(frac, "0")
	if frac == "" {
		return whole
	}
	return whole + "." + frac
}
