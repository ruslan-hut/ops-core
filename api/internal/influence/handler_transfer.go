package influence

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// The transfer screen: upload the sheet, see what it would do, then do it.
// Preview and commit read the same file and run the same planner, so what
// the operator approved is what runs — the file is re-sent rather than kept
// in a server-side basket that could go stale between the two.

// maxTransferBytes caps one upload. The MVP holds a few hundred bloggers; a
// megabyte of CSV is already far more than the whole of it.
const maxTransferBytes = 4 << 20

// previewRowCap bounds the rows a response carries. The counts are the
// answer; the rows are there to look at.
const previewRowCap = 200

// TransferPreview handles POST /influence/transfer/preview.
func (h *Handler) TransferPreview(w http.ResponseWriter, r *http.Request) {
	h.transfer(w, r, false)
}

// TransferCommit handles POST /influence/transfer/commit.
func (h *Handler) TransferCommit(w http.ResponseWriter, r *http.Request) {
	h.transfer(w, r, true)
}

func (h *Handler) transfer(w http.ResponseWriter, r *http.Request, apply bool) {
	entity, data, ok := readTransferUpload(w, r)
	if !ok {
		return
	}
	// One export carries every entity. A preview of its ads or partners comes
	// with the bloggers or countries that would go in before them. A commit
	// reads what is stored.
	var before []byte
	if part, needs := transferBefore[entity]; needs && !apply {
		if before, ok = readTransferPart(w, r, part, false); !ok {
			return
		}
	}
	var (
		plan TransferPlan
		err  error
	)
	switch entity {
	case TransferCountryPartners:
		plan, err = h.planCountryPartnersAfter(r.Context(), data, before, apply)
	case ContentNew, ContentOrders, ContentTiktok:
		plan, err = h.planContent(r.Context(), entity, data, apply)
	case TransferSettings, TransferExamples:
		plan, err = h.planRules(r.Context(), entity, data, rulesActor(r), apply)
	case TransferBloggers:
		plan, err = h.planBloggers(r.Context(), data, apply)
	case TransferCountries:
		plan, err = h.planCountries(r.Context(), data, apply)
	case TransferPlans:
		plan, err = h.planPlans(r.Context(), data, apply)
	case TransferAds:
		plan, err = h.planAdsAfter(r.Context(), data, before, apply)
	case TransferQuarters:
		plan, err = h.planQuarters(r.Context(), data, apply)
	case TransferCountryNotes:
		plan, err = h.planCountryNotes(r.Context(), data, apply)
	}
	switch {
	case errors.Is(err, ErrTransferEmpty):
		httpx.Error(w, http.StatusUnprocessableEntity, "empty_file", "the file has no rows under its header", nil)
	case errors.Is(err, ErrTransferUnreadable):
		httpx.Error(w, http.StatusUnprocessableEntity, "unreadable_file", "the file is not readable as CSV or TSV", nil)
	case errors.Is(err, ErrTransferWrongEntity):
		var wrong *WrongEntityError
		errors.As(err, &wrong)
		httpx.Error(w, http.StatusUnprocessableEntity, "wrong_entity",
			"the file's columns are another entity's", map[string]string{"entity": string(entity), "looksLike": string(wrong.LooksLike)})
	case errors.Is(err, ErrTransferNoKeyColumn):
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_key_column",
			"the file has no column to identify a row by", map[string]string{"entity": string(entity)})
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "the transfer failed", nil)
	default:
		plan.Entity = entity
		plan.trim(previewRowCap)
		httpx.JSON(w, http.StatusOK, plan)
	}
}

// transferBefore names the form part with the rows an entity depends on.
var transferBefore = map[TransferEntity]string{
	TransferAds:             string(TransferBloggers),
	TransferCountryPartners: string(TransferCountries),
}

// readTransferUpload pulls the entity and the file out of a multipart body.
func readTransferUpload(w http.ResponseWriter, r *http.Request) (TransferEntity, []byte, bool) {
	// Two files at most, plus the form around them.
	r.Body = http.MaxBytesReader(w, r.Body, 2*maxTransferBytes+64<<10)
	if err := r.ParseMultipartForm(maxTransferBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large", "the file exceeds 4 MiB", nil)
			return "", nil, false
		}
		httpx.Error(w, http.StatusBadRequest, "invalid_form", "a multipart form with `file` and `entity` is expected", nil)
		return "", nil, false
	}
	entity := TransferEntity(strings.TrimSpace(r.FormValue("entity")))
	if !KnownTransferEntity(entity) {
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_entity",
			"unknown transfer entity", nil)
		return "", nil, false
	}
	data, ok := readTransferPart(w, r, "file", true)
	return entity, data, ok
}

// readTransferPart reads one uploaded file of an already parsed form. It
// answers the request itself when the file is too large or a required one is
// missing.
func readTransferPart(w http.ResponseWriter, r *http.Request, name string, required bool) ([]byte, bool) {
	file, _, err := r.FormFile(name)
	if errors.Is(err, http.ErrMissingFile) && !required {
		return nil, true
	}
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "missing_file", "form field `"+name+"` is required", nil)
		return nil, false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxTransferBytes+1))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_form", "the file could not be read", nil)
		return nil, false
	}
	if len(data) > maxTransferBytes {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large", "the file exceeds 4 MiB", nil)
		return nil, false
	}
	return data, true
}

// ---------- bloggers ----------

func (h *Handler) planBloggers(ctx context.Context, data []byte, apply bool) (TransferPlan, error) {
	rows, bad, err := ParseBloggers(data)
	if err != nil {
		return TransferPlan{}, err
	}
	existing, err := h.repo.ListBloggers(ctx, BloggerQuery{IncludeArchived: true, Limit: 100000})
	if err != nil {
		return TransferPlan{}, err
	}
	// The list answers "which card is this row about"; it deliberately drops
	// the sealed delivery block, so the card itself is read in full before
	// anything is merged or written — saving a stripped copy would wipe the
	// address the list refused to show.
	byHandle := map[string]string{}
	byPromo := map[string]promoHolder{}
	for _, b := range existing {
		byHandle[b.Handle] = b.ID
		if b.PromoCode != "" {
			byPromo[b.PromoCode] = promoHolder{ID: b.ID, Handle: b.Handle}
		}
	}

	inFile := map[string]bool{}
	for _, row := range rows {
		inFile[row.Handle] = true
	}

	plan := TransferPlan{bloggers: map[string]Blogger{}}
	for _, r := range bad {
		plan.add(r)
	}
	// The cards as this run leaves them, so a preview reads a file the way
	// the commit will.
	staged := map[string]Blogger{}
	keep := func(card Blogger) {
		staged[card.ID] = card
		plan.bloggers[card.Handle] = card
		byHandle[card.Handle] = card.ID
		if card.PromoCode != "" {
			byPromo[card.PromoCode] = promoHolder{ID: card.ID, Handle: card.Handle}
		}
	}
	now := time.Now().UTC()
	for _, row := range rows {
		// A card is found by handle, and failing that by the promo code — a
		// renamed account in the MVP is still the same blogger here. When the
		// file has the code's holder too, these are two people sharing a code.
		id, found := byHandle[row.Handle]
		if !found && row.Blogger.PromoCode != "" {
			if holder, ok := byPromo[row.Blogger.PromoCode]; ok && !inFile[holder.Handle] {
				id, found = holder.ID, true
			}
		}
		var card Blogger
		if earlier, ok := staged[id]; found && ok {
			card = earlier
		} else if found {
			card, err = h.repo.GetBlogger(ctx, id)
			if err != nil {
				return TransferPlan{}, err
			}
		} else {
			card = Blogger{ID: "BL" + uuid.NewString(), Handle: row.Handle, CreatedAt: now, Source: []string{"mvp"}}
		}
		if other, taken := byPromo[row.Blogger.PromoCode]; row.Blogger.PromoCode != "" && taken && other.ID != card.ID {
			plan.add(TransferRow{Line: row.Line, Key: row.Handle, Action: ActionSkip,
				Reason: "promo code " + row.Blogger.PromoCode + " already belongs to @" + other.Handle})
			continue
		}

		changed := MergeBlogger(&card, row)
		// The delivery block is sealed, so "has it changed" is answered by
		// opening what is stored and comparing. Without that a re-run would
		// re-seal the same address every time and report it as an update,
		// which would make "run it again" look like it did something.
		hasShipping := contains(row.Fields, "shipping") && h.shippingDiffers(card, row.Shipping)
		// The same block with the pult's date: an earlier transfer stamped its
		// own time on it, and only the date is corrected.
		if !hasShipping && row.ShipAt != nil && card.ShipEnc != "" && !sameDay(card.ShipAt, row.ShipAt) {
			card.ShipAt, changed = row.ShipAt, true
		}
		switch {
		case !found:
			plan.add(TransferRow{Line: row.Line, Key: row.Handle, Action: ActionCreate, Fields: row.Fields})
		case changed || hasShipping:
			plan.add(TransferRow{Line: row.Line, Key: row.Handle, Action: ActionUpdate, Fields: row.Fields})
		default:
			plan.add(TransferRow{Line: row.Line, Key: row.Handle, Action: ActionUnchanged})
		}
		if !apply || (found && !changed && !hasShipping) {
			keep(card)
			continue
		}

		card.UpdatedAt, card.UpdatedBy = &now, "mvp-transfer"
		if hasShipping {
			if h.cipher == nil {
				plan.Rows[len(plan.Rows)-1].Reason = "delivery details not stored: this server has no key"
			} else if sealed, sealErr := h.sealShipping(card.ID, row.Shipping); sealErr == nil {
				card.ShipEnc, card.ShipAt = sealed, &now
				if row.ShipAt != nil {
					card.ShipAt = row.ShipAt
				}
			}
		}
		if err := h.repo.SaveBlogger(ctx, card); err != nil {
			plan.Rows[len(plan.Rows)-1].Action = ActionSkip
			plan.Rows[len(plan.Rows)-1].Reason = saveReason(err)
			continue
		}
		keep(card)
		plan.Applied++
	}
	return plan, nil
}

// shippingDiffers reports whether the sheet's delivery block says anything
// other than what is stored. An unreadable stored value counts as different:
// better to write a block we can read than to keep one we cannot.
func (h *Handler) shippingDiffers(card Blogger, next Shipping) bool {
	if card.ShipEnc == "" || h.cipher == nil {
		return true
	}
	plain, err := h.cipher.Open(card.ShipEnc, card.ID)
	if err != nil {
		return true
	}
	var stored Shipping
	if err := decodeShipping(plain, &stored); err != nil {
		return true
	}
	return stored != next
}

func (h *Handler) sealShipping(id string, s Shipping) (string, error) {
	plain, err := encodeShipping(s)
	if err != nil {
		return "", err
	}
	return h.cipher.Seal(plain, id)
}

func saveReason(err error) string {
	switch {
	case errors.Is(err, ErrHandleTaken):
		return "another card already has that handle"
	case errors.Is(err, ErrPromoTaken):
		return "another card already has that promo code"
	default:
		return "could not be saved"
	}
}

// ---------- countries ----------

func (h *Handler) planCountries(ctx context.Context, data []byte, apply bool) (TransferPlan, error) {
	rows, bad, err := ParseCountries(data)
	if err != nil {
		return TransferPlan{}, err
	}
	existing, err := h.repo.ListCountries(ctx)
	if err != nil {
		return TransferPlan{}, err
	}
	byCode := map[string]Country{}
	for _, c := range existing {
		byCode[c.Code] = c
	}

	var plan TransferPlan
	for _, r := range bad {
		plan.add(r)
	}
	now := time.Now().UTC()
	for _, row := range rows {
		card, found := byCode[row.Code]
		if !found {
			card = Country{Code: row.Code, CreatedAt: now, Focus: true}
		}
		changed := MergeCountry(&card, row)
		switch {
		case !found:
			plan.add(TransferRow{Line: row.Line, Key: row.Code, Action: ActionCreate, Fields: row.Fields})
		case changed:
			plan.add(TransferRow{Line: row.Line, Key: row.Code, Action: ActionUpdate, Fields: row.Fields})
		default:
			plan.add(TransferRow{Line: row.Line, Key: row.Code, Action: ActionUnchanged})
		}
		if !apply || (found && !changed) {
			continue
		}
		card.UpdatedAt, card.UpdatedBy = &now, "mvp-transfer"
		if err := h.repo.SaveCountry(ctx, card); err != nil {
			return plan, err
		}
		byCode[card.Code] = card
		plan.Applied++
	}
	return plan, nil
}

// ---------- plans ----------

func (h *Handler) planPlans(ctx context.Context, data []byte, apply bool) (TransferPlan, error) {
	rows, bad, named, err := ParsePlans(data)
	if err != nil {
		return TransferPlan{}, err
	}
	var plan TransferPlan
	for _, r := range bad {
		plan.add(r)
	}

	// Rows are grouped by month: a month is one document, and writing it once
	// per row would make a file of twelve countries twelve writes deep. A
	// month the file names only in rows that say nothing still loses the
	// countries it leaves out.
	months := map[string][]PlanTransfer{}
	var order []string
	for _, row := range rows {
		if _, seen := months[row.Month]; !seen {
			order = append(order, row.Month)
		}
		months[row.Month] = append(months[row.Month], row)
	}
	var rest []string
	for month := range named {
		if _, seen := months[month]; !seen {
			rest = append(rest, month)
		}
	}
	slices.Sort(rest)
	order = append(order, rest...)

	now := time.Now().UTC()
	for _, month := range order {
		stored, err := h.repo.GetPlan(ctx, month)
		found := true
		if errors.Is(err, ErrNotFound) {
			stored, found = Plan{Month: month, CreatedAt: &now, Rows: map[string]PlanRow{}}, false
		} else if err != nil {
			return plan, err
		}
		if stored.Rows == nil {
			stored.Rows = map[string]PlanRow{}
		}

		changedMonth := false
		for _, row := range months[month] {
			cur := stored.Rows[row.Country]
			changed := MergePlanRow(&cur, row)
			if row.Currency != "" && stored.Currency != row.Currency {
				stored.Currency, changed = row.Currency, true
			}
			stored.Rows[row.Country] = cur
			switch {
			case !found:
				plan.add(TransferRow{Line: row.Line, Key: month + " " + row.Country, Action: ActionCreate, Fields: row.Fields})
			case changed:
				plan.add(TransferRow{Line: row.Line, Key: month + " " + row.Country, Action: ActionUpdate, Fields: row.Fields})
			default:
				plan.add(TransferRow{Line: row.Line, Key: month + " " + row.Country, Action: ActionUnchanged})
			}
			changedMonth = changedMonth || changed || !found
		}
		// The file is the month's whole table: a country it leaves out was
		// removed in the pult (×), and goes here too — a fact typed into it
		// included, as there. Ads, period budgets and the team's notes stay.
		var drops []string
		if found {
			drops = PlanDrops(stored.Rows, named[month])
		}
		for _, c := range drops {
			if stored.Rows[c].HasFact() {
				plan.DeletedFacts++
			}
			delete(stored.Rows, c)
			plan.add(TransferRow{Key: month + " " + c, Action: ActionDelete})
			changedMonth = true
		}
		ranked := MergePlanOrder(stored.Order, months[month])
		if len(drops) > 0 {
			ranked = slices.DeleteFunc(slices.Clone(ranked), func(c string) bool { return slices.Contains(drops, c) })
		}
		if !slices.Equal(ranked, stored.Order) {
			stored.Order, changedMonth = ranked, true
		}
		if !apply || !changedMonth {
			continue
		}
		stored.UpdatedAt, stored.UpdatedBy = &now, "mvp-transfer"
		if err := h.repo.SavePlan(ctx, stored); err != nil {
			return plan, err
		}
		plan.Applied++
	}
	return plan, nil
}

// promoHolder is who a promo code belongs to, for the clash message.
type promoHolder struct {
	ID     string
	Handle string
}

// ---------- ads ----------

func (h *Handler) planAds(ctx context.Context, data []byte, apply bool) (TransferPlan, error) {
	return h.planAdsAfter(ctx, data, nil, apply)
}

// planAdsAfter plans the ads as if the bloggers file had already gone in.
func (h *Handler) planAdsAfter(ctx context.Context, data, bloggersFile []byte, apply bool) (TransferPlan, error) {
	rows, bad, err := ParseAds(data)
	if err != nil {
		return TransferPlan{}, err
	}
	bloggers, err := h.repo.ListBloggers(ctx, BloggerQuery{IncludeArchived: true, Limit: 100000})
	if err != nil {
		return TransferPlan{}, err
	}
	byHandle := map[string]Blogger{}
	handleOf := map[string]string{}
	for _, b := range bloggers {
		byHandle[b.Handle] = b
		handleOf[b.ID] = b.Handle
	}
	if len(bloggersFile) > 0 {
		before, err := h.planBloggers(ctx, bloggersFile, false)
		if err != nil {
			return TransferPlan{}, err
		}
		for handle, b := range before.bloggers {
			byHandle[handle] = b
			handleOf[b.ID] = handle
		}
	}
	existing, err := h.repo.ListAds(ctx, AdQuery{Limit: 100000})
	if err != nil {
		return TransferPlan{}, err
	}
	// The stored ad holds a blogger id, so the index turns it back into a
	// handle to compare with the file.
	index := newAdIndex(existing, handleOf)

	var plan TransferPlan
	for _, r := range bad {
		plan.add(r)
	}
	now := time.Now().UTC()
	for _, row := range rows {
		blogger, known := byHandle[row.Handle]
		if !known {
			// An ad with nobody to attach it to would be a number with no
			// owner; the bloggers file goes in first.
			plan.add(TransferRow{Line: row.Line, Key: row.Handle, Action: ActionSkip,
				Reason: "noBlogger"})
			continue
		}
		ad, found := index.find(row)
		if !found {
			ad = Ad{ID: "AD" + uuid.NewString(), BloggerID: blogger.ID,
				Country: blogger.Country, CreatedAt: now, CreatedBy: "mvp-transfer"}
		}
		changed := MergeAd(&ad, row)
		// Remembered before the write, so a preview counts a repeated row the
		// way the commit will.
		index.remember(row, ad)
		label := row.Handle + " " + row.Ad.Month
		switch {
		case !found:
			plan.add(TransferRow{Line: row.Line, Key: label, Action: ActionCreate, Fields: row.Fields})
		case changed:
			plan.add(TransferRow{Line: row.Line, Key: label, Action: ActionUpdate, Fields: row.Fields})
		default:
			plan.add(TransferRow{Line: row.Line, Key: label, Action: ActionUnchanged})
		}
		if !apply || (found && !changed) {
			continue
		}
		ad.UpdatedAt, ad.UpdatedBy = &now, "mvp-transfer"
		if err := h.repo.SaveAd(ctx, ad); err != nil {
			return plan, err
		}
		plan.Applied++
	}
	return plan, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
