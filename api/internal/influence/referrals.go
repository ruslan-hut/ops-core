package influence

import (
	"net/http"
	"sort"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// referralAds picks the live integrations on referral terms, the nearest
// deadline first and those without one last; equal deadlines keep the order
// of the dates (the pult's refBand).
func referralAds(ads []Ad, s RulesSettings) []Ad {
	out := []Ad{}
	for _, a := range ads {
		if a.Live() && IsReferral(a) {
			out = append(out, a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, _ := ReferralOf(out[i], s)
		rj, _ := ReferralOf(out[j], s)
		switch {
		case ri.Due == nil || rj.Due == nil:
			if (ri.Due == nil) != (rj.Due == nil) {
				return ri.Due != nil
			}
		case !dayOf(*ri.Due).Equal(dayOf(*rj.Due)):
			return ri.Due.Before(*rj.Due)
		}
		if di, dj := adDate(out[i]), adDate(out[j]); !di.Equal(dj) {
			return di.Before(dj)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// AdReferrals handles GET /influence/ads/referrals?country=: what is owed on
// referral terms, over every month — a deadline falls in a later month than
// the ad it is for.
func (h *Handler) AdReferrals(w http.ResponseWriter, r *http.Request) {
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	country := NormCountry(r.URL.Query().Get("country"))
	ads, err := h.repo.ListAds(r.Context(), AdQuery{Country: country, Limit: periodAdsLimit})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	views := []adView{}
	if refs := referralAds(ads, s); len(refs) > 0 {
		if views, _, err = h.gradeAds(r.Context(), refs, "", country, s); err == nil {
			err = h.withPackages(r.Context(), views, s)
		}
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"refPct": s.RefPct, "refPayDays": s.RefPayDays, "ads": views})
}
