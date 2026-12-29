package paymentreq

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type historyStore interface {
	Get(ctx context.Context, ref string) (Flow, error)
	History(ctx context.Context, ref string) ([]Event, error)
	RemarkRefs(ctx context.Context) ([]string, error)
	WithRemarks(ctx context.Context, refs []string) (map[string]bool, error)
	WithManual(ctx context.Context, refs []string) (map[string]bool, error)
}

// WithHistory serves a request's history and automatic processing.
func (h *Handler) WithHistory(s historyStore) *Handler {
	h.history = s
	return h
}

// historyAnswer is a request's history with where its automatic processing
// stands; Flow is absent until the request first reached ПринятоКОплате.
type historyAnswer struct {
	Events []Event `json:"events"`
	Flow   *Flow   `json:"flow,omitempty"`
}

// History returns what happened to a request, oldest first: its creation,
// 1C's statuses, the check against its invoice, returns, submissions, the
// payment. Account numbers in discrepancies are masked, as on the card.
func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	_, q, ok := h.visible(w, r)
	if !ok {
		return
	}
	if h.history == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "history not available", nil)
		return
	}
	events, err := h.history.History(r.Context(), q.Ref)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	out := historyAnswer{Events: make([]Event, 0, len(events)+1)}
	out.Events = append(out.Events, Event{At: h.oneCInstant(q.Date), Kind: EventCreated, Actor: ActorOneC, ActorRef: q.ApplicantRef})
	out.Events = append(out.Events, events...)
	if f, err := h.history.Get(r.Context(), q.Ref); err == nil {
		f.Remarks = maskRemarks(f.Remarks)
		f.Items = maskItems(f.Items)
		out.Flow = &f
	} else if !errors.Is(err, errNoFlow) {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	hideNoAccess(out.Events)
	h.nameActors(r.Context(), out.Events)
	nameOneCUsers(out.Events)
	for i := range out.Events {
		out.Events[i].Discrepancies = maskDiscrepancies(out.Events[i].Discrepancies)
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) nameActors(ctx context.Context, events []Event) {
	var refs []string
	for _, e := range events {
		if e.ActorRef != "" {
			refs = append(refs, e.ActorRef)
		}
	}
	if len(refs) == 0 {
		return
	}
	users, err := h.people.FindManyByOneCRef(ctx, refs)
	if err != nil {
		slog.Warn("paymentreq.names_failed", "err", err)
		return
	}
	names := map[string]string{}
	for _, u := range users {
		names[u.OneCRef] = u.Name
	}
	for i := range events {
		events[i].ActorName = names[events[i].ActorRef]
	}
}

// nameOneCUsers falls back on the name 1C sent where the employee is no one
// OpsCore knows.
func nameOneCUsers(events []Event) {
	for i := range events {
		if events[i].ActorName == "" {
			events[i].ActorName = events[i].OneCUser
		}
	}
}

// hideNoAccess drops the cash desk's no_access from checks made before
// T8fb5e3ed, when it counted as a remark; a check that found only that passed.
func hideNoAccess(events []Event) {
	for i := range events {
		e := &events[i]
		kept := make([]Remark, 0, len(e.Remarks))
		for _, m := range e.Remarks {
			if m.Field != FieldSender || m.Code != SenderNoAccess {
				kept = append(kept, m)
			}
		}
		if len(kept) == len(e.Remarks) {
			continue
		}
		e.Remarks = kept
		if e.Kind == EventCheck && e.Code == "" && len(kept) == 0 && len(e.Discrepancies) == 0 {
			e.Passed = true
		}
	}
}

// maskRemarks hides the payee's account numbers the way the card does. The
// sender's account is the company's own and stays readable.
func maskRemarks(rs []Remark) []Remark {
	if len(rs) == 0 {
		return rs
	}
	out := make([]Remark, len(rs))
	for i, m := range rs {
		if m.Field == FieldIBAN {
			m.Request, m.Document = maskNumber(m.Request), maskNumber(m.Document)
		}
		out[i] = m
	}
	return out
}

// maskItems hides the payee's account numbers the way the card does.
func maskItems(items []CheckItem) []CheckItem {
	if len(items) == 0 {
		return items
	}
	out := make([]CheckItem, len(items))
	for i, it := range items {
		if it.Field == FieldIBAN {
			it.Request, it.Document = maskNumber(it.Request), maskNumber(it.Document)
		}
		out[i] = it
	}
	return out
}

// maskDiscrepancies hides account numbers the way the card does.
func maskDiscrepancies(ds []Discrepancy) []Discrepancy {
	if len(ds) == 0 {
		return ds
	}
	out := make([]Discrepancy, len(ds))
	for i, d := range ds {
		if d.Field == FieldIBAN {
			d.Request, d.Document = maskNumber(d.Request), maskNumber(d.Document)
		}
		out[i] = d
	}
	return out
}
