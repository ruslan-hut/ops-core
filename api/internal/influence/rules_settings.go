package influence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// RulesSettings mirrors settings/main. Active markets belong to the country directory.
type RulesSettings struct {
	Base        string             `json:"base"`
	Rates       map[string]float64 `json:"rates"`
	RatesDate   string             `json:"ratesDate"`
	EvalDays    int                `json:"evalDays"`
	SnapDays    []int              `json:"snapDays"`
	StartDays   int                `json:"startDays"`
	GraceDays   int                `json:"graceDays"`
	WarnPct     int                `json:"warnPct"`
	DefaultCPV  float64            `json:"defaultCpv"`
	CommentsPer int                `json:"commentsPer"`
	RefPct      float64            `json:"refPct"`
	RefPayDays  int                `json:"refPayDays"`
	ReportDays  []int              `json:"reportDays"`
}

func DefaultRulesSettings() RulesSettings {
	return RulesSettings{
		Base: "UAH", RatesDate: "2026-10-26",
		EvalDays: 14, SnapDays: []int{1, 3, 7, 14}, StartDays: 3, GraceDays: 2,
		WarnPct: 25, DefaultCPV: 0.16, CommentsPer: 8000, RefPct: 10,
		RefPayDays: 35, ReportDays: []int{14, 17},
		Rates: map[string]float64{
			"UAH": 1, "EUR": 50.5766, "USD": 45.2021, "PLN": 11.5124, "GBP": 60.4307,
			"CZK": 2.0794, "RON": 9.4549, "HUF": 0.137959, "KZT": 0.099322, "MDL": 2.5126, "GEL": 17.4122,
		},
	}
}

// ConvertCurrency follows conv: missing amount or unknown rate is distinct from zero.
func ConvertCurrency(amount *float64, from, to string, settings RulesSettings) *float64 {
	if amount == nil || math.IsNaN(*amount) {
		return nil
	}
	if to == "" {
		to = settings.Base
	}
	if from == "" || from == to {
		n := *amount
		return &n
	}
	rate := func(code string) float64 {
		v := settings.Rates[code]
		if v == 0 && code == "UAH" {
			return 1
		}
		return v
	}
	a, b := rate(from), rate(to)
	if a == 0 || b == 0 {
		return nil
	}
	n := *amount * a / b
	return &n
}

var errRulesValue = errors.New("invalid rules setting")

type settingsPatch map[string]json.RawMessage

func applySettings(s RulesSettings, patch settingsPatch) (RulesSettings, error) {
	// Decode onto a fresh copy. A rates patch merges individual currencies.
	raw, _ := json.Marshal(s)
	var next RulesSettings
	if err := json.Unmarshal(raw, &next); err != nil {
		return s, err
	}
	var known settingsPatch
	if err := json.Unmarshal(raw, &known); err != nil {
		return s, err
	}
	for key, val := range patch {
		if known[key] == nil || string(val) == "null" {
			return s, fmt.Errorf("%w: %s", errRulesValue, key)
		}
	}
	body, err := json.Marshal(patch)
	if err != nil || json.Unmarshal(body, &next) != nil {
		return s, errRulesValue
	}
	defaults := DefaultRulesSettings()
	if next.Rates[next.Base] <= 0 || next.Rates["UAH"] != 1 || len(next.Rates) != len(defaults.Rates) {
		return s, errRulesValue
	}
	for code := range defaults.Rates {
		if !(next.Rates[code] > 0) {
			return s, errRulesValue
		}
	}
	if _, err := time.Parse(time.DateOnly, next.RatesDate); err != nil {
		return s, errRulesValue
	}
	if next.EvalDays < 3 || next.EvalDays > 60 ||
		next.StartDays < 0 || next.StartDays > 14 || next.GraceDays < 0 || next.GraceDays > 14 ||
		next.WarnPct < 0 || next.WarnPct > 200 || next.DefaultCPV < 0 ||
		next.CommentsPer < 500 || next.CommentsPer > 100000 ||
		next.RefPct < 0 || next.RefPct > 100 || next.RefPayDays < 0 {
		return s, errRulesValue
	}
	if len(next.ReportDays) != 2 || next.ReportDays[0] < 1 || next.ReportDays[1] > 31 || !slices.IsSorted(next.ReportDays) || len(next.SnapDays) == 0 {
		return s, errRulesValue
	}
	for _, d := range next.SnapDays {
		if d <= 0 {
			return s, errRulesValue
		}
	}
	return next, nil
}

// Each revision is immutable. A unique sequence number serializes concurrent
// writers and makes the audit and the new settings visible in one insert.
type settingsRevision struct {
	Version  int64         `bson:"_id" json:"version"`
	Before   RulesSettings `bson:"before" json:"before"`
	Settings RulesSettings `bson:"settings" json:"settings"`
	By       string        `bson:"by" json:"by"`
	At       time.Time     `bson:"at" json:"at"`
	SyncDay  string        `bson:"syncDay,omitempty" json:"-"`
}

func (r *Repo) revisions() *mongo.Collection {
	return r.meta.Database().Collection("influence_settings_history")
}
func (r *Repo) currentSettings(ctx context.Context) (settingsRevision, error) {
	var v settingsRevision
	err := r.revisions().FindOne(ctx, bson.M{}, options.FindOne().SetSort(bson.D{{Key: "_id", Value: -1}})).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return settingsRevision{Settings: DefaultRulesSettings()}, nil
	}
	return v, err
}
func (r *Repo) changeSettings(ctx context.Context, patch settingsPatch, by, syncDay string, apply bool) (RulesSettings, bool, error) {
	for {
		cur, err := r.currentSettings(ctx)
		if err != nil {
			return RulesSettings{}, false, err
		}
		if syncDay != "" && syncDay <= cur.SyncDay {
			return cur.Settings, false, nil
		}
		next, err := applySettings(cur.Settings, patch)
		if err != nil {
			return cur.Settings, false, err
		}
		changed := !reflect.DeepEqual(next, cur.Settings)
		if !apply || (!changed && syncDay == "") {
			return next, changed, nil
		}
		cur.At = time.Now().UTC()
		if syncDay != "" {
			cur.SyncDay = syncDay
		} else if _, manualRates := patch["rates"]; manualRates {
			// A restart after a missed morning run must preserve a later
			// manual correction until tomorrow's scheduled refresh.
			local := cur.At.In(kyivTime)
			if local.Hour() >= 9 {
				cur.SyncDay = max(cur.SyncDay, local.Format(time.DateOnly))
			}
		}
		cur.Before, cur.Settings = cur.Settings, next
		cur.Version++
		cur.By = by
		_, err = r.revisions().InsertOne(ctx, cur)
		if mongo.IsDuplicateKeyError(err) {
			continue
		}
		return next, changed, err
	}
}
