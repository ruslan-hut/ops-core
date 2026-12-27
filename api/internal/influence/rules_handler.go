package influence

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (h *Handler) RulesRoutes(r chi.Router) {
	r.Get("/influence/rules", h.rules)
	r.Get("/influence/rules/history", h.rulesHistory)
	r.Patch("/influence/rules/settings", h.saveRules)
	r.Post("/influence/rules/examples", h.addExample)
	r.Delete("/influence/rules/examples/{id}", h.removeExample)
}

func rulesActor(r *http.Request) string {
	c, _ := httpx.FromContext(r.Context())
	if c != nil {
		return c.Email
	}
	return ""
}

type styleExample struct {
	ID   string    `bson:"_id" json:"id"`
	URL  string    `bson:"url" json:"url"`
	Note string    `bson:"note" json:"note"`
	By   string    `bson:"by" json:"by"`
	At   time.Time `bson:"at" json:"at"`
}

func (r *Repo) examples() *mongo.Collection {
	return r.meta.Database().Collection("influence_style_examples")
}

func (r *Repo) listExamples(ctx context.Context) ([]styleExample, error) {
	cur, err := r.examples().Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "at", Value: -1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	items := []styleExample{}
	err = cur.All(ctx, &items)
	return items, err
}

func rulesError(w http.ResponseWriter, err error) {
	if errors.Is(err, errRulesValue) {
		httpx.Error(w, 422, "invalid_rules_value", err.Error(), nil)
		return
	}
	httpx.Error(w, 500, "db_error", "rules storage failed", nil)
}

type displaySettings struct {
	RulesSettings
	EUR100 *float64 `json:"eur100"`
}

func settingsView(s RulesSettings) displaySettings {
	amount := 100.0
	return displaySettings{s, ConvertCurrency(&amount, "EUR", "UAH", s)}
}

func (h *Handler) rules(w http.ResponseWriter, r *http.Request) {
	cur, err := h.repo.currentSettings(r.Context())
	if err != nil {
		rulesError(w, err)
		return
	}
	items, err := h.repo.listExamples(r.Context())
	if err != nil {
		rulesError(w, err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"settings": settingsView(cur.Settings), "examples": items})
}

func (h *Handler) saveRules(w http.ResponseWriter, r *http.Request) {
	var patch settingsPatch
	if !httpx.ReadJSON(w, r, &patch) {
		return
	}
	if _, ok := patch["rates"]; ok {
		patch["ratesDate"], _ = json.Marshal(time.Now().In(kyivTime).Format(time.DateOnly))
	}
	settings, _, err := h.repo.changeSettings(r.Context(), patch, rulesActor(r), "", true)
	if err != nil {
		rulesError(w, err)
		return
	}
	httpx.JSON(w, 200, settingsView(settings))
}

func exampleURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + strings.TrimLeft(s, "/")
	}
	u, err := url.ParseRequestURI(s)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errRulesValue
	}
	return s, nil
}

func (h *Handler) addExample(w http.ResponseWriter, r *http.Request) {
	var in struct{ URL, Note string }
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	link, err := exampleURL(in.URL)
	if err != nil {
		rulesError(w, err)
		return
	}
	item := styleExample{ID: uuid.NewString(), URL: link, Note: strings.TrimSpace(in.Note), At: time.Now().UTC(), By: rulesActor(r)}
	if _, err = h.repo.examples().InsertOne(r.Context(), item); err != nil {
		rulesError(w, err)
		return
	}
	httpx.JSON(w, 201, item)
}

func (h *Handler) removeExample(w http.ResponseWriter, r *http.Request) {
	_, err := h.repo.examples().DeleteOne(r.Context(), bson.M{"_id": chi.URLParam(r, "id")})
	if err != nil {
		rulesError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// The next page starts before the last version returned on this page.
func (h *Handler) rulesHistory(w http.ResponseWriter, r *http.Request) {
	filter := bson.M{}
	if before := r.URL.Query().Get("before"); before != "" {
		version, err := strconv.ParseInt(before, 10, 64)
		if err != nil || version < 1 {
			httpx.Error(w, 400, "invalid_version", "expected a positive revision number", nil)
			return
		}
		filter["_id"] = bson.M{"$lt": version}
	}
	cur, err := h.repo.revisions().Find(r.Context(), filter, options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(50))
	if err != nil {
		rulesError(w, err)
		return
	}
	revisions := []settingsRevision{}
	if err = cur.All(r.Context(), &revisions); err != nil {
		rulesError(w, err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"revisions": revisions})
}

func (h *Handler) readRules(w http.ResponseWriter, r *http.Request) (RulesSettings, bool) {
	rev, err := h.repo.currentSettings(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read settings failed", nil)
	}
	return rev.Settings, err == nil
}
