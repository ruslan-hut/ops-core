package users

import (
	"net/http"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type mergeReq struct {
	// FromUserID is the row to absorb — normally the account 1C created
	// because the email it holds differs from the one already in OpsCore.
	FromUserID string `json:"fromUserId"`
}

// Merge folds a 1C-created account into an existing one.
//
// The case it exists for: someone was set up by hand before the integration
// (often the admin), 1C then pushes the same human under a different address,
// and the sync — matching on onec_ref then email — finds neither and creates a
// second row. Now there are two accounts for one person, one of which has the
// history and the admin rights and the other of which has the 1C link.
//
// Merge moves the link, not the person: `onec_ref` and the fields 1C owns
// transfer onto the target, and the absorbed row is deactivated rather than
// deleted, because it may already have authored tasks or comments. It also
// gives up its address: 1C still holds that address for the person and sends
// it on the next push, which moves it onto the target — while the leftover
// kept it, that write hit the unique index and the push failed.
//
// Deliberately preserved on the target: system_role, credentials, Telegram
// binding, extra_units. The point of merging into the existing account is that
// it keeps being the account it was — an admin stays an admin.
func (h *Handler) Merge(w http.ResponseWriter, r *http.Request) {
	targetID := httpx.PathParam(r, "id")
	var req mergeReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	fromID := strings.TrimSpace(req.FromUserID)
	if fromID == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_source",
			"fromUserId required", nil)
		return
	}
	if fromID == targetID {
		httpx.Error(w, http.StatusUnprocessableEntity, "same_user",
			"cannot merge a user into itself", nil)
		return
	}

	ctx := r.Context()
	target, err := h.repo.FindByID(ctx, targetID)
	if httpx.LookupError(w, err, auth.ErrNotFound, "user") {
		return
	}
	source, err := h.repo.FindByID(ctx, fromID)
	if httpx.LookupError(w, err, auth.ErrNotFound, "source user") {
		return
	}

	if source.OneCRef == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "source_not_linked",
			"the source account has no 1C link, so there is nothing to merge", nil)
		return
	}
	if target.OneCRef != "" && target.OneCRef != source.OneCRef {
		httpx.Error(w, http.StatusConflict, "target_already_linked",
			"the target is already linked to a different 1C employee", nil)
		return
	}

	// Clear the source link *before* setting it on the target: onec_ref carries
	// a unique partial index, so writing it twice would collide.
	if err := h.repo.Update(ctx, source.ID, bson.M{
		"onec_ref":      "",
		"account_state": auth.AccountInactive,
		"email":         "",
	}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "detach source failed", nil)
		return
	}

	// Carry over what 1C owns, and only where the target has nothing —
	// a value an admin typed in shouldn't be overwritten by a merge.
	upd := bson.M{"onec_ref": source.OneCRef}
	if target.AccountState == "" || target.AccountState == auth.AccountInactive {
		upd["account_state"] = auth.AccountActive
	}
	if target.Position == "" && source.Position != "" {
		upd["position"] = source.Position
	}
	if target.Phone == "" && source.Phone != "" {
		upd["phone"] = source.Phone
	}
	if target.Address == "" && source.Address != "" {
		upd["address"] = source.Address
	}
	if target.BirthDate == nil && source.BirthDate != nil {
		upd["birth_date"] = source.BirthDate
	}

	if err := h.repo.Update(ctx, target.ID, upd); err != nil {
		// The source is already detached. Report it plainly rather than
		// pretending the merge succeeded — re-running is safe.
		httpx.Error(w, http.StatusInternalServerError, "db_error",
			"source detached but target update failed — re-run the merge", nil)
		return
	}

	merged, err := h.repo.FindByID(ctx, target.ID)
	if httpx.ReloadError(w, err) {
		return
	}
	httpx.JSON(w, http.StatusOK, merged)
}
