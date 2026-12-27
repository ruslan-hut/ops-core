package paymentreq

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Viewer is what access to payment requests depends on.
//
// There are two independent sources of the right, and neither overwrites the
// other: Granted is set by an admin here, FromOneC follows the 1C role. People
// without a 1C login cannot hold that role, so a grant is the only way to give
// them access. A chief needs neither: the post itself gives reach over their
// departments. NamedApprover opens the section for someone 1C named on a request
// (deputies are resolved there), who may hold neither a right nor a post. ViewAll
// is a separate admin's grant to read every request, payment details included.
//
// The system role is deliberately absent. A system admin manages the right but
// sees requests only through their own post, like anyone else.
type Viewer struct {
	EmployeeRef string
	Scope       []string
	Granted     bool
	FromOneC    bool

	NamedApprover bool
	ViewAll       bool
}

// HasRight reports whether the person may enter requests.
func (v Viewer) HasRight() bool { return v.Granted || v.FromOneC }

// IsChief reports whether the post gives reach over at least one department.
func (v Viewer) IsChief() bool { return len(v.Scope) > 0 }

// CanOpenSection decides whether the section exists for this person at all.
func (v Viewer) CanOpenSection() bool {
	return v.HasRight() || v.IsChief() || v.NamedApprover || v.ViewAll
}

// CanView decides access to one request: the author while they hold the right,
// the approver named on it (1C resolves deputies), the chief of the applicant's
// department, and whoever was granted every request.
func (v Viewer) CanView(q Request) bool {
	if v.ViewAll {
		return true
	}
	if q.UnitRef != "" && slices.Contains(v.Scope, q.UnitRef) {
		return true
	}
	if v.EmployeeRef == "" {
		return false
	}
	if q.ApproverRef == v.EmployeeRef {
		return true
	}
	return q.ApplicantRef == v.EmployeeRef && v.HasRight()
}

type accessUsers interface {
	FindByID(ctx context.Context, id string) (auth.User, error)
	Update(ctx context.Context, id string, fields bson.M) error
}

type accessSource interface {
	HasOneCAccess(ctx context.Context, employeeRef string) (bool, error)
	IsNamedApprover(ctx context.Context, employeeRef string) (bool, error)
}

// ActorOneC stands for the integration in the journal when 1C removed someone.
const ActorOneC = "1c"

// accessLogLimit is how much of a person's journal the admin's view shows.
const accessLogLimit = 20

// AccessChange is one journal row. A nil switch was not touched by this change.
type AccessChange struct {
	At        time.Time `bson:"at"         json:"at"`
	Actor     string    `bson:"actor"      json:"actor"`
	UserID    string    `bson:"user_id"    json:"-"`
	UserEmail string    `bson:"user_email" json:"-"`
	Granted   *bool     `bson:"granted,omitempty"  json:"granted,omitempty"`
	ViewAll   *bool     `bson:"view_all,omitempty" json:"viewAll,omitempty"`
}

type accessJournal interface {
	RecordAccessChange(ctx context.Context, c AccessChange) error
	AccessChanges(ctx context.Context, userID string, limit int64) ([]AccessChange, error)
}

// AccessHandler serves the right: the admin's view and switch on a profile, and
// the caller's own answer for the menu.
type AccessHandler struct {
	users   accessUsers
	oneC    accessSource
	org     auth.OrgLookup
	journal accessJournal
}

// WithJournal keeps a permanent record of every change of the right.
func (h *AccessHandler) WithJournal(j accessJournal) *AccessHandler {
	h.journal = j
	return h
}

// NewAccessHandler wires the handler. The org lookup is what tells an admin that
// a person already has access through their post.
func NewAccessHandler(users accessUsers, oneC accessSource, org auth.OrgLookup) *AccessHandler {
	return &AccessHandler{users: users, oneC: oneC, org: org}
}

// ViewerFor builds the viewer from current data rather than from the token, so a
// withdrawn right stops working on the next request. Chief scope does come from
// the token, like every other scope check in OpsCore.
func (h *AccessHandler) ViewerFor(ctx context.Context, c *httpx.Claims) (Viewer, error) {
	u, err := h.users.FindByID(ctx, c.UserID)
	if err != nil {
		return Viewer{}, err
	}
	return h.viewerOf(ctx, u, c.Scope)
}

// viewerOf builds the viewer for a person whose chief scope is already known.
func (h *AccessHandler) viewerOf(ctx context.Context, u auth.User, scope []string) (Viewer, error) {
	fromOneC, err := h.oneC.HasOneCAccess(ctx, u.OneCRef)
	if err != nil {
		return Viewer{}, err
	}
	named, err := h.oneC.IsNamedApprover(ctx, u.OneCRef)
	if err != nil {
		return Viewer{}, err
	}
	return NewViewer(u, scope, fromOneC, named), nil
}

// NewViewer assembles a person's viewer from their record, their chief scope
// and the two sources 1C keeps — the one place the sources meet, for a request
// and for the admin console reading everyone at once.
func NewViewer(u auth.User, scope []string, fromOneC, namedApprover bool) Viewer {
	return Viewer{
		EmployeeRef:   u.OneCRef,
		Scope:         scope,
		Granted:       u.PaymentRequestsGrant,
		FromOneC:      fromOneC,
		NamedApprover: namedApprover,
		ViewAll:       u.PaymentRequestsViewAll,
	}
}

// accessStatus is one person's right with its sources, for the admin. ByPosition
// covers extra departments too: they widen chief scope exactly as a post does, so
// without this the admin would see access with no visible reason for it.
type accessStatus struct {
	Granted    bool       `json:"granted"`
	ViewAll    bool       `json:"viewAll"`
	FromOneC   bool       `json:"fromOneC"`
	ByPosition bool       `json:"byPosition"`
	GrantedBy  string     `json:"grantedBy,omitempty"`
	GrantedAt  *time.Time `json:"grantedAt,omitempty"`

	Log []AccessChange `json:"log,omitempty"`
}

// status reads the sources for a person. Reports false when they do not exist,
// having already answered the request.
func (h *AccessHandler) status(w http.ResponseWriter, r *http.Request, id string) (accessStatus, bool) {
	u, err := h.users.FindByID(r.Context(), id)
	if errors.Is(err, auth.ErrNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return accessStatus{}, false
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return accessStatus{}, false
	}
	fromOneC, err := h.oneC.HasOneCAccess(r.Context(), u.OneCRef)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return accessStatus{}, false
	}
	var log []AccessChange
	if h.journal != nil {
		if log, err = h.journal.AccessChanges(r.Context(), id, accessLogLimit); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return accessStatus{}, false
		}
	}
	return accessStatus{
		Log:        log,
		Granted:    u.PaymentRequestsGrant,
		ViewAll:    u.PaymentRequestsViewAll,
		FromOneC:   fromOneC,
		ByPosition: auth.UserIsChief(u, h.org) || len(u.ExtraUnits) > 0,
		GrantedBy:  u.PaymentRequestsGrantBy,
		GrantedAt:  u.PaymentRequestsGrantAt,
	}, true
}

// Get returns one person's right with its sources. System admin only.
func (h *AccessHandler) Get(w http.ResponseWriter, r *http.Request) {
	st, ok := h.status(w, r, httpx.PathParam(r, "id"))
	if ok {
		httpx.JSON(w, http.StatusOK, st)
	}
}

// Set switches the admin's grants. It never touches the 1C source: taking away a
// right that comes from the role has to happen in 1C. System admin only.
func (h *AccessHandler) Set(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req struct {
		Granted *bool `json:"granted"`
		ViewAll *bool `json:"viewAll"`
	}
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Granted == nil && req.ViewAll == nil {
		httpx.Error(w, http.StatusBadRequest, "granted_required", "granted or viewAll must be set", nil)
		return
	}
	c, ok := httpx.FromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	// Nobody switches their own access: a second admin does, so reading every
	// request is always someone else's decision, in the journal under their name.
	if id == c.UserID {
		httpx.Error(w, http.StatusForbidden, "self_grant", "another admin changes your access to payment requests", nil)
		return
	}
	target, err := h.users.FindByID(r.Context(), id)
	if errors.Is(err, auth.ErrNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}

	now := time.Now().UTC()
	fields := bson.M{
		"payment_requests_grant_by": c.Email,
		"payment_requests_grant_at": now,
	}
	if req.Granted != nil {
		fields["payment_requests_grant"] = *req.Granted
	}
	if req.ViewAll != nil {
		fields["payment_requests_view_all"] = *req.ViewAll
	}
	// Journal first: a change that can't be recorded doesn't happen.
	if h.journal != nil {
		if err := h.journal.RecordAccessChange(r.Context(), AccessChange{
			At: now, Actor: c.Email, UserID: id, UserEmail: target.Email, Granted: req.Granted, ViewAll: req.ViewAll,
		}); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "journal failed", nil)
			return
		}
	}
	if err := h.users.Update(r.Context(), id, fields); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	slog.Info("paymentreq.grant_changed", "actor", c.Email, "user", id, "granted", req.Granted, "viewAll", req.ViewAll)

	if st, ok := h.status(w, r, id); ok {
		httpx.JSON(w, http.StatusOK, st)
	}
}

// Mine answers whether the caller has the section. Any signed-in user.
func (h *AccessHandler) Mine(w http.ResponseWriter, r *http.Request) {
	c, ok := httpx.FromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	v, err := h.ViewerFor(r.Context(), c)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"canOpen": v.CanOpenSection()})
}
