package influence

import (
	"context"
	"errors"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const TransferCountryPartners TransferEntity = "countryPartners"

var partnerHeaders = []string{"id партнера", "країна", "партнер", "магазин", "контакт", "повідомили", "дата повідомлення", "додано"}

var partnerFieldLabels = map[string]string{
	"країна": "country", "партнер": "partner", "магазин": "shopField", "контакт": "contact",
	"повідомили": "notified", "дата повідомлення": "notifiedAt", "додано": "createdAt",
}

// Only a nonempty cell owns a field. In particular an unknown historical
// timestamp stays unknown on import, even when the flag itself is true.
func mergePartnerRow(card countryPartner, get func(string) string) (countryPartner, []string, error) {
	var fields []string
	var patch partnerPatch
	for _, h := range partnerHeaders[1:] {
		v := get(h)
		if v == "" {
			continue
		}
		fields = append(fields, partnerFieldLabels[h])
		switch h {
		case "країна":
			card.Country = NormCountry(v)
		case "партнер":
			patch.Name = &v
		case "магазин":
			patch.Shop = &v
		case "контакт", "повідомили":
			var flag bool
			switch strings.ToLower(v) {
			case "так", "true", "1":
				flag = true
			case "ні", "false", "0":
			default:
				return card, nil, errors.New("invalidFlag")
			}
			if h == "контакт" {
				patch.Contact = &flag
			} else {
				patch.Notified = &flag
			}
		case "дата повідомлення", "додано":
			t, _, err := transferDate(v)
			if err != nil {
				return card, nil, errors.New("invalidDate")
			}
			if h == "додано" {
				card.CreatedAt = partnerTime(*t)
			} else {
				card.NotifiedAt = partnerTime(*t)
			}
		}
	}
	if !ValidCountry(card.Country) {
		return card, nil, errors.New("invalidCountry")
	}
	if get("дата повідомлення") != "" && patch.Notified != nil && !*patch.Notified {
		return card, nil, errors.New("conflict")
	}
	patch.merge(&card, card.NotifiedAt)
	if card.Name == "" && card.Shop == "" {
		return card, nil, errors.New("required")
	}
	return card, fields, nil
}

func (h *Handler) planCountryPartners(ctx context.Context, data []byte, apply bool) (TransferPlan, error) {
	return h.planCountryPartnersAfter(ctx, data, nil, apply)
}

// planCountryPartnersAfter plans the partners as if the countries file had
// already gone in.
func (h *Handler) planCountryPartnersAfter(ctx context.Context, data, countriesFile []byte, apply bool) (TransferPlan, error) {
	var plan TransferPlan
	grid, err := transferGrid(data)
	if err != nil {
		return plan, err
	}
	if err = checkEntity(grid[0], TransferCountryPartners); err != nil {
		return plan, err
	}
	cols := map[string]int{}
	for i, col := range grid[0] {
		cols[strings.ToLower(strings.TrimSpace(col))] = i
	}
	if _, ok := cols["id партнера"]; !ok {
		return plan, ErrTransferNoKeyColumn
	}
	countries, err := h.repo.ListCountries(ctx)
	if err != nil {
		return plan, err
	}
	known := map[string]bool{}
	for _, c := range countries {
		known[c.Code] = true
	}
	if len(countriesFile) > 0 {
		rows, _, err := ParseCountries(countriesFile)
		if err != nil {
			return plan, err
		}
		for _, row := range rows {
			known[row.Code] = true
		}
	}
	seen := map[string]countryPartner{}
	for i, row := range grid[1:] {
		get := func(key string) string {
			if j, ok := cols[key]; ok {
				return cell(row, j)
			}
			return ""
		}
		id := get("id партнера")
		result := TransferRow{Line: i + 2, Key: id, Action: ActionSkip}
		if id == "" {
			result.Reason = "missingId"
			plan.add(result)
			continue
		}
		old, found := seen[id]
		if !found {
			err = h.repo.partners.FindOne(ctx, bson.M{"_id": id}).Decode(&old)
			if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
				return plan, err
			}
			found = err == nil
			old.ID = id
		}
		next, fields, err := mergePartnerRow(old, get)
		switch {
		case err != nil:
			result.Reason = err.Error()
		case !known[next.Country]:
			result.Reason = "unknownCountry"
		case !found:
			result.Action = ActionCreate
		case next != old:
			result.Action = ActionUpdate
		default:
			result.Action = ActionUnchanged
		}
		if result.Action == ActionSkip || result.Action == ActionUnchanged {
			plan.add(result)
			continue
		}
		result.Fields = fields
		if apply {
			if found {
				res, err := h.repo.partners.ReplaceOne(ctx, old, next)
				if err != nil {
					return plan, err
				}
				if res.MatchedCount == 0 {
					return plan, errors.New("partner changed during import")
				}
			} else if _, err := h.repo.partners.InsertOne(ctx, next); err != nil {
				return plan, err
			}
			plan.Applied++
		}
		seen[id] = next
		plan.add(result)
	}
	return plan, nil
}
