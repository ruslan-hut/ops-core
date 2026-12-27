package onecsync

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/notices"
)

// maxNoticeBatch bounds one notifications push: every event is a Mongo
// round-trip plus an inbox write per recipient.
const maxNoticeBatch = 200

// WithNotices wires the notifications ingest; without it the route answers
// 503 module_unavailable.
func (h *Handler) WithNotices(s *notices.Service) *Handler {
	h.notices = s
	return h
}

// PostNotices answers POST /integrations/onec/notifications: 1C raises
// notifications for the people set per type in the admin console. The batch
// is checked whole before anything is delivered; a repeat of a dedup key
// within notices.DedupWindow reaches nobody.
func (h *Handler) PostNotices(w http.ResponseWriter, r *http.Request) {
	if h.notices == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "module_unavailable",
			"notifications are not configured on this server", nil)
		return
	}
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	rows, err := decodeRows[notices.Event](raw)
	if err != nil {
		h.decodeError(w, err)
		return
	}
	if !h.checkBatch(w, len(rows), maxNoticeBatch) {
		return
	}
	for i := range rows {
		if rows[i], err = rows[i].Normalize(); err != nil {
			var inv *notices.Invalid
			if !errors.As(err, &inv) {
				inv = &notices.Invalid{Field: "", Code: "invalid", Reason: err.Error()}
			}
			httpx.Error(w, http.StatusUnprocessableEntity, inv.Code, inv.Reason,
				map[string]any{"index": i, "field": inv.Field, "dedupKey": rows[i].DedupKey})
			return
		}
	}

	dry := boolParam(r, "dryRun")
	started := time.Now()
	out, err := h.notices.Deliver(r.Context(), rows, dry)

	res := noticeResult{Results: out, DryRun: dry}
	for _, o := range out {
		switch o.Status {
		case notices.StatusDelivered:
			res.Delivered++
		case notices.StatusDuplicate:
			res.Duplicates++
		case notices.StatusNoRecipients:
			res.NoRecipients++
		}
	}
	run := Run{
		Entity: "notifications", Op: "deliver", Rows: len(rows), DryRun: dry,
		SourceIP: httpx.ClientIP(r), DurMS: time.Since(started).Milliseconds(),
		Created: res.Delivered, Skipped: res.Duplicates + res.NoRecipients,
	}
	if res.NoRecipients > 0 {
		run.Reasons = append(run.Reasons, "no recipients set for a type")
	}
	if err != nil {
		run.Error = err.Error()
	}
	if logErr := h.log.Record(r.Context(), run); logErr != nil {
		slog.Warn("onecsync.audit_write_failed", "entity", "notifications", "err", logErr)
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error",
			"delivery failed part way — resend the batch, delivered events come back as duplicates",
			map[string]any{"results": out})
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

type noticeResult struct {
	Delivered    int               `json:"delivered"`
	Duplicates   int               `json:"duplicates"`
	NoRecipients int               `json:"noRecipients"`
	DryRun       bool              `json:"dryRun,omitempty"`
	Results      []notices.Outcome `json:"results"`
}
