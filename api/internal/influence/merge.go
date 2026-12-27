package influence

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// mergeInto answers a rename confirmed with ?merge=1: stored (src as it is in
// the database) and edited (src with this save applied) fold into dst. The
// writes go in the order that loses nothing if one fails: src is archived
// first, so dst may take its promo code; dst is saved, and if that fails src
// comes back; only then do the ads and parcels move. Nothing about the
// delivery details reaches the log — only card ids.
func (h *Handler) mergeInto(w http.ResponseWriter, r *http.Request, stored, edited, dst Blogger) {
	merged, err := MergeBloggers(stored, edited, dst)
	if errors.Is(err, ErrPromoConflict) {
		httpx.Error(w, http.StatusConflict, "promo_conflict",
			"both cards hold a promo code and they differ — a blogger keeps one; clear one of them first",
			map[string]any{"promos": []string{stored.PromoCode, dst.PromoCode}, "bloggerId": dst.ID, "handle": dst.Handle})
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "merge_failed", "could not merge the cards", nil)
		return
	}
	// The sealed delivery block is bound to its card's id: the target keeps
	// its own and takes src's only when it has none — opened and sealed again
	// under the target's id, never written out in between.
	if dst.ShipEnc == "" && stored.ShipEnc != "" {
		if h.cipher == nil {
			httpx.Error(w, http.StatusServiceUnavailable, "no_personal_key",
				"the card being merged has delivery details and this server has no key to move them", nil)
			return
		}
		plain, err := h.cipher.Open(stored.ShipEnc, stored.ID)
		if err != nil {
			httpx.Error(w, http.StatusConflict, "unreadable", "delivery details cannot be decrypted with the configured key", nil)
			return
		}
		sealed, err := h.cipher.Seal(plain, dst.ID)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "seal_failed", "could not store the details", nil)
			return
		}
		merged.ShipEnc, merged.ShipAt = sealed, stored.ShipAt
	}
	h.stamp(r, &merged)
	now, by := *merged.UpdatedAt, merged.UpdatedBy

	ctx := r.Context()
	if err := h.repo.SetMerged(ctx, stored.ID, dst.ID, now, by); err != nil {
		h.failed(w, err, "merge failed")
		return
	}
	if err := h.repo.SaveBlogger(ctx, merged); err != nil {
		if uerr := h.repo.SetMerged(ctx, stored.ID, "", now, by); uerr != nil {
			slog.Error("influence.merge_undo_failed", "from", stored.ID, "into", dst.ID, "err", uerr)
		}
		h.saveError(w, err)
		return
	}
	ads, reqs, err := h.repo.MoveBloggerRefs(ctx, stored.ID, dst.ID, now, by)
	if err != nil {
		slog.Error("influence.merge_refs_failed", "from", stored.ID, "into", dst.ID, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "merge_incomplete",
			"the cards are merged but not every ad or parcel moved yet", map[string]any{"bloggerId": dst.ID})
		return
	}
	slog.Info("influence.blogger_merged", "from", stored.ID, "into", dst.ID, "ads", ads, "requests", reqs, "by", by)
	merged.HasShipping = merged.ShipEnc != ""
	merged.ShipEnc = ""
	httpx.JSON(w, http.StatusOK, merged)
}

// Renaming a card onto a handle another live card already has is the pult's
// «Обʼєднати» (openBlogger → save('merge')): the card being edited folds into
// the one that holds the handle. The pult's rule, per field: what was changed
// in this edit wins; otherwise the other card's value stays when it has one;
// otherwise this card's value fills the gap. Its ads move over and the card
// itself goes.
//
// Here the card that goes is archived with MergedInto, never deleted, and the
// parcels move with the ads. The promo code is the one place the pult's rule
// would drop data silently — two cards with two different codes, and a card
// holds one (C9) — so that case is refused with promo_conflict instead.

// ErrPromoConflict means the two cards hold different promo codes: a blogger
// keeps one permanent code, and keeping either would orphan the other's
// sales.
var ErrPromoConflict = errors.New("the cards hold different promo codes")

// mergeSkip are the fields the generic rule does not decide: identity, the
// sealed delivery block (it is bound to the card id and handled by the
// caller), and the bookkeeping the merge itself writes.
var mergeSkip = map[string]bool{
	"ID": true, "Handle": true, "OldHandles": true, "MergedFrom": true, "MergedInto": true,
	"ShipEnc": true, "ShipAt": true, "HasShipping": true,
	"Archived": true, "CreatedAt": true, "CreatedBy": true, "UpdatedAt": true, "UpdatedBy": true,
}

// mergePromos returns the code the merged card keeps, or ErrPromoConflict
// when more than one distinct code is in play: the source's stored one, the
// one this edit sets, and the target's.
func mergePromos(stored, edited, target string) (string, error) {
	keep := ""
	for _, c := range []string{stored, edited, target} {
		if c == "" {
			continue
		}
		if keep != "" && keep != c {
			return "", ErrPromoConflict
		}
		keep = c
	}
	return keep, nil
}

// MergeBloggers folds src into dst by the pult's rule. stored is src as it is
// in the database, edited is src with this save's request applied. The result
// is dst's card — its id, handle, creation and sealed details — with the
// fields merged, src's handles among its old ones and src recorded in
// MergedFrom.
func MergeBloggers(stored, edited, dst Blogger) (Blogger, error) {
	promo, err := mergePromos(stored.PromoCode, edited.PromoCode, dst.PromoCode)
	if err != nil {
		return Blogger{}, err
	}
	out := dst
	sv, ev, ov := reflect.ValueOf(stored), reflect.ValueOf(edited), reflect.ValueOf(&out).Elem()
	t := sv.Type()
	for i := 0; i < t.NumField(); i++ {
		if mergeSkip[t.Field(i).Name] {
			continue
		}
		s, e, o := sv.Field(i), ev.Field(i), ov.Field(i)
		switch {
		case !reflect.DeepEqual(s.Interface(), e.Interface()):
			o.Set(e) // changed in this edit — the change wins
		case !full(o):
			o.Set(e) // the other card has nothing here — this card fills it
		}
	}
	out.PromoCode = promo
	out.Archived = false
	for _, h := range append([]string{stored.Handle}, edited.OldHandles...) {
		if h != "" && h != out.Handle {
			out.OldHandles = appendUnique(out.OldHandles, h)
		}
	}
	out.MergedFrom = appendUnique(out.MergedFrom, stored.ID)
	return out, nil
}

// full is the pult's "has a value". The pult stores an unset field as null or
// "" and would keep a stored 0; here every field is omitempty, so zero is how
// "unset" is stored and counts as empty.
func full(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Slice, reflect.Map:
		return v.Len() > 0
	}
	return !v.IsZero()
}

// LiveBloggerByHandle returns the live card, other than selfID, that holds
// handle — the card a rename would collide with.
func (r *Repo) LiveBloggerByHandle(ctx context.Context, handle, selfID string) (Blogger, error) {
	var b Blogger
	err := r.bloggers.FindOne(ctx, bson.M{
		"handle": handle, "_id": bson.M{"$ne": selfID}, "archived": bson.M{"$ne": true},
	}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Blogger{}, ErrNotFound
	}
	if err != nil {
		return Blogger{}, err
	}
	return b, nil
}

// CountBloggerRefs returns how many ads and parcels point at a card.
func (r *Repo) CountBloggerRefs(ctx context.Context, id string) (ads, requests int64, err error) {
	if ads, err = r.ads.CountDocuments(ctx, bson.M{"blogger_id": id}); err != nil {
		return 0, 0, err
	}
	requests, err = r.requests.CountDocuments(ctx, bson.M{"blogger_id": id})
	return ads, requests, err
}

// MoveBloggerRefs points every ad and parcel of one card at another.
func (r *Repo) MoveBloggerRefs(ctx context.Context, from, to string, now time.Time, by string) (ads, requests int64, err error) {
	set := bson.M{"$set": bson.M{"blogger_id": to, "updated_at": now, "updated_by": by}}
	res, err := r.ads.UpdateMany(ctx, bson.M{"blogger_id": from}, set)
	if err != nil {
		return 0, 0, err
	}
	ads = res.ModifiedCount
	res, err = r.requests.UpdateMany(ctx, bson.M{"blogger_id": from}, set)
	if err != nil {
		return ads, 0, err
	}
	return ads, res.ModifiedCount, nil
}

// SetMerged archives a card as folded into another, or — with into empty —
// takes that back, for a merge whose second write failed.
func (r *Repo) SetMerged(ctx context.Context, id, into string, now time.Time, by string) error {
	upd := bson.M{"$set": bson.M{"archived": true, "merged_into": into, "updated_at": now, "updated_by": by}}
	if into == "" {
		upd = bson.M{"$set": bson.M{"archived": false}, "$unset": bson.M{"merged_into": ""}}
	}
	res, err := r.bloggers.UpdateOne(ctx, bson.M{"_id": id}, upd)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}
