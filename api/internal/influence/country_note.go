package influence

import (
	"context"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// CountryNote is the team's comment on one country's month — the pult's
// `countryNotes`, the last column of «Цілі». A cleared comment stays as an
// empty text: that it was cleared, and when, is part of the answer.
type CountryNote struct {
	// ID is <month>_<country>, the pult's own key.
	ID      string `bson:"_id"     json:"-"`
	Month   string `bson:"month"   json:"month"`
	Country string `bson:"country" json:"country"`
	Text    string `bson:"text"    json:"text"`

	UpdatedAt *time.Time `bson:"updated_at,omitempty" json:"updatedAt,omitempty"`
	UpdatedBy string     `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

// CountryNoteID is the key of a country's comment for a month.
func CountryNoteID(month, country string) string { return month + "_" + country }

// ListCountryNotes returns the comments of the given months, every month
// when none is given, by month and country.
func (r *Repo) ListCountryNotes(ctx context.Context, months []string) ([]CountryNote, error) {
	filter := bson.M{}
	if len(months) > 0 {
		filter["month"] = bson.M{"$in": months}
	}
	cur, err := r.countryNotes.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []CountryNote{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveCountryNote inserts or replaces a comment.
func (r *Repo) SaveCountryNote(ctx context.Context, n CountryNote) error {
	_, err := r.countryNotes.ReplaceOne(ctx, bson.M{"_id": n.ID}, n, options.Replace().SetUpsert(true))
	return err
}

// CountryNotes handles GET /influence/country-notes?month=: a month's
// comments, or a year's — its months one after another, read only there.
func (h *Handler) CountryNotes(w http.ResponseWriter, r *http.Request) {
	months, ok := PeriodMonths(strings.TrimSpace(r.URL.Query().Get("month")))
	if !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM, a quarter YYYY-Qn or a year, YYYY", nil)
		return
	}
	rows, err := h.repo.ListCountryNotes(r.Context(), months)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"notes": rows})
}

// SaveCountryNote handles PUT /influence/country-notes/{month}/{country}.
func (h *Handler) SaveCountryNote(w http.ResponseWriter, r *http.Request) {
	month := strings.TrimSpace(httpx.PathParam(r, "month"))
	if !ValidMonth(month) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM", nil)
		return
	}
	country := NormCountry(httpx.PathParam(r, "country"))
	if !ValidCountry(country) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_country", "country must be an ISO-2 code", nil)
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	now := time.Now().UTC()
	n := CountryNote{
		ID: CountryNoteID(month, country), Month: month, Country: country,
		Text: strings.TrimSpace(req.Text), UpdatedAt: &now,
	}
	if c, _ := httpx.FromContext(r.Context()); c != nil {
		n.UpdatedBy = c.Email
	}
	if err := h.repo.SaveCountryNote(r.Context(), n); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, n)
}
