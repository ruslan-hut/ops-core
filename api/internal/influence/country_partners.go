package influence

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type countryPartner struct {
	ID         string `bson:"_id" json:"id"`
	Country    string `bson:"country" json:"country"`
	Name       string `bson:"name" json:"name"`
	Shop       string `bson:"shop" json:"shop"`
	Contact    bool   `bson:"contact" json:"contact"`
	Notified   bool   `bson:"notified" json:"notified"`
	NotifiedAt string `bson:"notified_at" json:"notifiedAt,omitempty"`
	CreatedAt  string `bson:"created_at" json:"createdAt,omitempty"`
}

type partnerPatch struct {
	Name     *string `json:"name"`
	Shop     *string `json:"shop"`
	Contact  *bool   `json:"contact"`
	Notified *bool   `json:"notified"`
}

func partnerTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func (p partnerPatch) merge(card *countryPartner, stamp string) {
	if p.Name != nil {
		card.Name = strings.TrimSpace(*p.Name)
	}
	if p.Shop != nil {
		card.Shop = strings.TrimSpace(*p.Shop)
	}
	if p.Contact != nil {
		card.Contact = *p.Contact
	}
	if p.Notified != nil {
		if !*p.Notified {
			card.NotifiedAt = ""
		} else if !card.Notified {
			card.NotifiedAt = stamp
		}
		card.Notified = *p.Notified
	}
}

func (h *Handler) CountryPartners(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	code := NormCountry(httpx.PathParam(r, "code"))
	if !ValidCountry(code) {
		httpx.Error(w, 422, "invalid_country", "expected ISO-2", nil)
		return
	}
	collection := h.repo.partners
	filter := bson.M{"country": code}
	id := httpx.PathParam(r, "id")
	if id != "" {
		filter["_id"] = id
	}
	switch r.Method {
	case http.MethodGet:
		cur, err := collection.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}))
		rows := []countryPartner{}
		if err == nil {
			err = cur.All(ctx, &rows)
		}
		if partnerError(w, err) {
			return
		}
		httpx.JSON(w, 200, rows)
	case http.MethodDelete:
		result, err := collection.DeleteOne(ctx, filter)
		if partnerError(w, err) {
			return
		}
		if result.DeletedCount == 0 {
			partnerError(w, mongo.ErrNoDocuments)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case http.MethodPost, http.MethodPatch:
		var patch partnerPatch
		if !httpx.ReadJSON(w, r, &patch) {
			return
		}
		stamp := partnerTime(time.Now())
		var card countryPartner
		if r.Method == http.MethodPost {
			if _, err := h.repo.GetCountry(ctx, code); partnerError(w, err) {
				return
			}
			card = countryPartner{ID: "cp" + uuid.NewString(), Country: code, CreatedAt: stamp}
		} else if err := collection.FindOne(ctx, filter).Decode(&card); partnerError(w, err) {
			return
		}
		previous := card
		patch.merge(&card, stamp)
		if card.Name == "" && card.Shop == "" {
			httpx.Error(w, 422, "empty_partner", "a name or shop is required", nil)
			return
		}
		if r.Method == http.MethodPost {
			_, err := collection.InsertOne(ctx, card)
			if partnerError(w, err) {
				return
			}
			httpx.JSON(w, 201, card)
		} else {
			result, err := collection.ReplaceOne(ctx, previous, card)
			if partnerError(w, err) {
				return
			}
			if result.MatchedCount == 0 {
				httpx.Error(w, 409, "partner_changed", "partner changed during edit", nil)
				return
			}
			httpx.JSON(w, 200, card)
		}
	}
}

func partnerError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, mongo.ErrNoDocuments) || errors.Is(err, ErrNotFound) {
		httpx.Error(w, 404, "not_found", "country or partner not found", nil)
	} else {
		httpx.Error(w, 500, "db_error", "partner operation failed", nil)
	}
	return true
}
