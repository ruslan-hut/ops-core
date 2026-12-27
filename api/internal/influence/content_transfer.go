package influence

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func contentColumns(e TransferEntity) string {
	common := "name types createdAt createdBy "
	if e == ContentNew {
		return common + "sample sampleAt nuances src file orderId movedAt"
	}
	return common + "pos key isNew newId date status sum paidAt tgShared tgSharedAt driveShared driveSharedAt comment"
}

func mergeContentCells(row contentRow, e TransferEntity, header, cells []string) (contentRow, []string, error) {
	fields := contentPatch{}
	keys := []string{}
	for i, k := range header {
		if i >= len(cells) || !slices.Contains(strings.Fields(contentColumns(e)), k) {
			continue
		}
		v := strings.TrimSpace(cells[i])
		if v == "" {
			continue
		}
		switch k {
		case "types":
			var types []string
			if err := json.Unmarshal([]byte(v), &types); err != nil {
				return row, nil, err
			}
			if len(types) == 0 {
				continue
			}
			fields[k] = json.RawMessage(v)
		case "sum":
			n, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64)
			if err != nil {
				return row, nil, err
			}
			raw, err := json.Marshal(n)
			if err != nil {
				return row, nil, err
			}
			fields[k] = raw
		case "tgShared", "driveShared", "isNew":
			b, err := strconv.ParseBool(v)
			if err != nil {
				return row, nil, err
			}
			fields[k] = json.RawMessage(strconv.FormatBool(b))
		default:
			fields[k], _ = json.Marshal(v)
		}
		keys = append(keys, k)
	}
	if row.Sum != nil {
		sum := *row.Sum
		row.Sum = &sum
	}
	row.Types = slices.Clone(row.Types)
	if err := patchContent(&row, fields, contentColumns(e)); err != nil {
		return row, nil, err
	}
	if !row.valid(e) {
		return row, nil, errContentInvalid
	}
	return row, keys, nil
}

func (h *Handler) planContent(ctx context.Context, e TransferEntity, data []byte, apply bool) (TransferPlan, error) {
	plan := TransferPlan{Rows: []TransferRow{}}
	grid, err := transferGrid(data)
	if err != nil {
		return plan, err
	}
	header := grid[0]
	keyCol := slices.Index(header, string(e)+" ID")
	if keyCol < 0 {
		for _, other := range []TransferEntity{ContentNew, ContentOrders, ContentTiktok} {
			if slices.Contains(header, string(other)+" ID") {
				return plan, &WrongEntityError{LooksLike: other}
			}
		}
		if err := checkEntity(header, e); err != nil {
			return plan, err
		}
		return plan, ErrTransferNoKeyColumn
	}
	h.contentMu.Lock()
	defer h.contentMu.Unlock()
	seen := map[string]contentRow{}
	coll := h.repo.contentList(e)
	for i, cells := range grid[1:] {
		line := TransferRow{Line: i + 2, Action: ActionSkip}
		if keyCol < len(cells) {
			line.Key = strings.TrimSpace(cells[keyCol])
		}
		if line.Key == "" {
			line.Reason = "missing ID"
			plan.add(line)
			continue
		}
		prev, found := seen[line.Key]
		if !found {
			err = coll.FindOne(ctx, bson.M{"_id": line.Key}).Decode(&prev)
			if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
				return plan, err
			}
			found = err == nil
			if !found {
				prev = contentDefaults(e, line.Key)
			}
		}
		next, fields, err := mergeContentCells(prev, e, header, cells)
		if err != nil {
			line.Reason = "invalid content row"
			plan.add(line)
			continue
		}
		line.Fields = fields
		switch {
		case !found:
			line.Action = ActionCreate
		case reflect.DeepEqual(prev, next):
			line.Action = ActionUnchanged
		default:
			line.Action = ActionUpdate
		}
		plan.add(line)
		seen[line.Key] = next
		if apply && line.Action != ActionUnchanged {
			if _, err = coll.ReplaceOne(ctx, bson.M{"_id": line.Key}, next, options.Replace().SetUpsert(true)); err != nil {
				return plan, err
			}
			plan.Applied++
		}
	}
	return plan, nil
}
