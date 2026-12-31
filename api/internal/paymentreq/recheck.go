package paymentreq

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// RecheckHandler lets an admin run the invoice check again on requests that
// already went through it, or never did (T6e22eacf): always in observation
// mode, so it only refreshes remarks. One request at a time synchronously,
// or every recent one in the background, one bulk run at a time.
type RecheckHandler struct {
	p       *Pipeline
	flows   *FlowRepo
	mirror  *Repo
	base    context.Context
	running atomic.Bool
}

// NewRecheckHandler wires the handler. base bounds the background runs: the
// server's own context, so a run ends with the process.
func NewRecheckHandler(base context.Context, p *Pipeline, flows *FlowRepo, mirror *Repo) *RecheckHandler {
	return &RecheckHandler{p: p, flows: flows, mirror: mirror, base: base}
}

// One re-checks one request and answers its flow.
func (h *RecheckHandler) One(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	f, err := h.p.Recheck(r.Context(), httpx.PathParam(r, "ref"), actorOf(c))
	var we *RecheckWaitError
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "payment request not found", nil)
	case errors.As(err, &we):
		httpx.Error(w, http.StatusServiceUnavailable, "check_unavailable", "the check cannot run now", map[string]any{"reason": we.Reason})
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "recheck failed", nil)
	default:
		f.Remarks = maskRemarks(f.Remarks)
		f.Items = maskItems(f.Items)
		httpx.JSON(w, http.StatusOK, f)
	}
}

// recheckTimeout bounds one request of a bulk run: a 1C read and a parse.
const recheckTimeout = 5 * time.Minute

// recheckWindow caps how far back a bulk run reaches.
const recheckWindow = 90 * 24 * time.Hour

// Status reports whether the background recheck is still running.
func (h *RecheckHandler) Status(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]bool{"running": h.running.Load()})
}

// Bulk re-checks, in the background, every request dated from `since` that
// the check has seen or that is in ПринятоКОплате now. 202 with the count.
func (h *RecheckHandler) Bulk(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Since   string `json:"since"`
		Through string `json:"through"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_json", "invalid body", nil)
		return
	}
	since, err := time.Parse(dateLayout, body.Since)
	if err != nil || time.Since(since) > recheckWindow {
		httpx.Error(w, http.StatusBadRequest, "bad_since", "since must be YYYY-MM-DD within 90 days", nil)
		return
	}
	var until time.Time
	if body.Through != "" {
		last, err := time.Parse(dateLayout, body.Through)
		if err != nil || last.Before(since) {
			httpx.Error(w, http.StatusBadRequest, "bad_through", "through must be YYYY-MM-DD on or after since", nil)
			return
		}
		until = last.AddDate(0, 0, 1)
	}
	refs, err := h.refs(r.Context(), since, until)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	if !h.running.CompareAndSwap(false, true) {
		httpx.Error(w, http.StatusConflict, "recheck_running", "a recheck is already running", nil)
		return
	}
	c, _ := httpx.FromContext(r.Context())
	actor := actorOf(c)
	go func() {
		defer h.running.Store(false)
		defer func() {
			if x := recover(); x != nil {
				slog.Error("paymentreq.recheck_panic", "panic", x)
			}
		}()
		done := 0
		for _, ref := range refs {
			if h.base.Err() != nil {
				return
			}
			ctx, cancel := context.WithTimeout(h.base, recheckTimeout)
			_, err := h.p.Recheck(ctx, ref, actor)
			cancel()
			if err != nil {
				slog.Warn("paymentreq.recheck_failed", "ref", ref, "err", err)
				continue
			}
			done++
		}
		slog.Info("paymentreq.recheck_done", "actor", actor, "requests", len(refs), "checked", done)
	}()
	httpx.JSON(w, http.StatusAccepted, map[string]any{"requests": len(refs)})
}

// refs are the live requests dated from since that have a flow or sit in
// ПринятоКОплате.
func (h *RecheckHandler) refs(ctx context.Context, since, until time.Time) ([]string, error) {
	flowRefs, err := h.flows.refsWhere(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	dates := bson.M{"$gte": since}
	if !until.IsZero() {
		dates["$lt"] = until
	}
	cur, err := h.mirror.requests.Find(ctx, bson.M{
		"active": true,
		"date":   dates,
		"$or":    bson.A{bson.M{"_id": bson.M{"$in": flowRefs}}, bson.M{"status": StatusAccepted}},
	}, options.Find().SetProjection(bson.M{"_id": 1}).SetSort(bson.D{{Key: "date", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Ref string `bson:"_id"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.Ref
	}
	return out, nil
}

func actorOf(c *httpx.Claims) string {
	if c == nil {
		return ""
	}
	return c.Email
}
