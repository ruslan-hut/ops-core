package documents

import (
	"context"
	"net/http"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// ReviewSummary is one row of the review list: the report's metadata and its
// findings counted by severity.
type ReviewSummary struct {
	Meta
	Counts FindingCounts `json:"counts"`
}

// ReviewView is a review report as the review screen reads it: the document
// and the table of contents derived from it.
type ReviewView struct {
	Document Document      `json:"document"`
	Outline  ReviewOutline `json:"outline"`
}

// readableReview reports whether the caller may open d on the review screen:
// it is a review report and they read it (its section, its department or its
// projects — readView.canRead).
func (h *Handler) readableReview(ctx context.Context, c *httpx.Claims, d Document) (bool, error) {
	if d.Category != CategoryReview {
		return false, nil
	}
	return h.readable(ctx, c, d)
}

// Reviews handles GET /reviews — the review reports the caller may read,
// newest first, each with its findings counted. Optional filters: projectId,
// search (title substring). The route sits behind the review section's gate.
func (h *Handler) Reviews(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	q := r.URL.Query()
	f, err := h.listFilter(r.Context(), claims)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
		return
	}
	f.Category = CategoryReview
	f.ProjectID = strings.TrimSpace(q.Get("projectId"))
	f.Search = q.Get("search")
	docs, err := h.repo.ListForOutline(r.Context(), f)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	out := make([]ReviewSummary, 0, len(docs))
	for _, d := range docs {
		if ok, err := h.readableReview(r.Context(), claims, d); err != nil || !ok {
			continue
		}
		m := MetaOf(d)
		m.UpdatedBy = d.UpdatedBy
		out = append(out, ReviewSummary{Meta: m, Counts: BuildReviewOutline(d.Sections).Counts})
	}
	httpx.JSON(w, http.StatusOK, out)
}

// Review handles GET /reviews/{id} — the report with its table of contents.
// Anything that isn't a review report the caller may read is 404.
func (h *Handler) Review(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	d, err := h.repo.Get(r.Context(), httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrNotFound, "document") {
		return
	}
	ok, err := h.readableReview(r.Context(), claims, d)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
		return
	}
	if !ok {
		httpx.Error(w, http.StatusNotFound, "not_found", "review not found", nil)
		return
	}
	d.History = nil
	httpx.JSON(w, http.StatusOK, ReviewView{Document: d, Outline: BuildReviewOutline(d.Sections)})
}
