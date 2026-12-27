package influence

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	TransferSettings TransferEntity = "settings"
	TransferExamples TransferEntity = "styleExamples"
)

// The settings export has one data row. A separate column for each rate
// allows an empty cell to preserve exactly that currency.
func parseSettingsRow(fields map[string]string) (settingsPatch, error) {
	patch := settingsPatch{}
	rates := map[string]float64{}
	for key, value := range fields {
		if value == "" {
			continue
		}
		if code, ok := strings.CutPrefix(key, "rate."); ok {
			n, valid := number(value)
			if !valid || n <= 0 {
				return nil, errRulesValue
			}
			rates[code] = n
			continue
		}
		if key == "base" || key == "ratesDate" {
			patch[key], _ = json.Marshal(value)
		} else {
			patch[key] = json.RawMessage(value)
		}
	}
	if len(rates) > 0 {
		raw, err := json.Marshal(rates)
		if err != nil {
			return nil, errRulesValue
		}
		patch["rates"] = raw
	}
	return patch, nil
}

func mergeExample(old styleExample, f map[string]string) (styleExample, error) {
	next := old
	next.ID = f["ID прикладу"]
	if f["Посилання"] != "" {
		link, err := exampleURL(f["Посилання"])
		if err != nil {
			return old, err
		}
		next.URL = link
	}
	if next.ID == "" || next.URL == "" {
		return old, errRulesValue
	}
	if note := f["Коментар"]; note != "" {
		next.Note = note
	}
	if by := f["Автор"]; by != "" {
		next.By = by
	}
	if at := f["Додано"]; at != "" {
		t, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return old, errRulesValue
		}
		next.At = t.UTC().Truncate(time.Millisecond)
	}
	return next, nil
}

func (h *Handler) planRules(ctx context.Context, entity TransferEntity, data []byte, by string, apply bool) (TransferPlan, error) {
	var plan TransferPlan
	grid, err := transferGrid(data)
	if err != nil {
		return plan, err
	}
	header := grid[0]
	if err = checkEntity(header, entity); err != nil {
		return plan, err
	}
	key := "ID прикладу"
	if entity == TransferSettings {
		key = "Налаштування"
	}
	foundKey := false
	for i, s := range header {
		header[i] = strings.TrimSpace(s)
		foundKey = foundKey || header[i] == key
	}
	if !foundKey {
		return plan, ErrTransferNoKeyColumn
	}
	examples := map[string]styleExample{}
	if entity == TransferExamples {
		items, err := h.repo.listExamples(ctx)
		if err != nil {
			return plan, err
		}
		for _, x := range items {
			examples[x.ID] = x
		}
	}
	for i, cells := range grid[1:] {
		f := map[string]string{}
		for j, cell := range cells {
			if j < len(header) {
				f[header[j]] = strings.TrimSpace(cell)
			}
		}
		row := TransferRow{Line: i + 2, Key: f[key], Action: ActionUnchanged}
		if entity == TransferSettings {
			err = h.planSettingsRow(ctx, &row, f, by, apply)
		} else {
			err = h.planExampleRow(ctx, &row, f, examples, apply)
		}
		if err != nil {
			return plan, err
		}
		if apply && (row.Action == ActionCreate || row.Action == ActionUpdate) {
			plan.Applied++
		}
		plan.add(row)
	}
	return plan, nil
}

func (h *Handler) planSettingsRow(ctx context.Context, row *TransferRow, fields map[string]string, by string, apply bool) error {
	if row.Key != "main" || row.Line != 2 {
		row.Action, row.Reason = ActionSkip, "main_row"
		return nil
	}
	delete(fields, "Налаштування")
	patch, err := parseSettingsRow(fields)
	var changed bool
	if err == nil {
		_, changed, err = h.repo.changeSettings(ctx, patch, by, "", apply)
	}
	if errors.Is(err, errRulesValue) {
		row.Action, row.Reason = ActionSkip, "invalid_value"
		return nil
	}
	if changed {
		for k := range fields {
			if fields[k] != "" {
				row.Fields = append(row.Fields, k)
			}
		}
		slices.Sort(row.Fields)
		row.Action = ActionUpdate
	}
	return err
}

func (h *Handler) planExampleRow(ctx context.Context, row *TransferRow, fields map[string]string, examples map[string]styleExample, apply bool) error {
	old, found := examples[row.Key]
	next, err := mergeExample(old, fields)
	if err != nil {
		row.Action, row.Reason = ActionSkip, "invalid_value"
		return nil
	}
	if reflect.DeepEqual(old, next) {
		return nil
	}
	examples[next.ID] = next
	row.Action = ActionUpdate
	if !found {
		row.Action = ActionCreate
	}
	for _, field := range []string{"Посилання", "Коментар", "Додано", "Автор"} {
		if fields[field] != "" {
			row.Fields = append(row.Fields, field)
		}
	}
	if !apply {
		return nil
	}
	// Write only supplied columns. A partial import must not replace another
	// writer's edit to a field that was empty in this file.
	set := bson.M{}
	if fields["Посилання"] != "" {
		set["url"] = next.URL
	}
	if fields["Коментар"] != "" {
		set["note"] = next.Note
	}
	if fields["Додано"] != "" {
		set["at"] = next.At
	}
	if fields["Автор"] != "" {
		set["by"] = next.By
	}
	res, err := h.repo.examples().UpdateOne(ctx, bson.M{"_id": next.ID}, bson.M{"$set": set}, options.UpdateOne().SetUpsert(!found))
	if err == nil && found && res.MatchedCount == 0 {
		row.Action, row.Reason = ActionSkip, "example_removed"
	}
	return err
}
