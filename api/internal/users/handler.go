package users

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
)

// generatedPasswordLen is the length of admin-generated passwords. 12 chars
// from the unambiguous alphabet (~57^12) is plenty for an internal tool — long
// enough to resist brute-force, short enough to copy/paste once.
const generatedPasswordLen = 12

type Handler struct {
	repo *auth.Repo
	org  Resolver
	// onRename runs after a name edit, to rewrite the copies of the name
	// stored across tasks, comments and history. Nil-safe.
	onRename func(context.Context)
	// grants learns every stored change of a person's editor grants, so the
	// gates read it on the next request. Nil-safe.
	grants *auth.GrantCache
}

// WithGrantCache sets the cache the editor grants are published to after a
// PATCH, so a switch applies to the person's next request.
func (h *Handler) WithGrantCache(g *auth.GrantCache) *Handler {
	h.grants = g
	return h
}

// WithRenameHook sets what runs after an admin changes someone's name. Called
// in the background, so the edit answers without waiting for the rewrite.
func (h *Handler) WithRenameHook(fn func(context.Context)) *Handler {
	h.onRename = fn
	return h
}

// Resolver is the subset of orgstructure.Resolver this package needs: the
// current tree snapshot, used to derive each user's 1C position and department
// at read time.
type Resolver interface {
	Tree() *orgstructure.Tree
}

// NewHandler builds the users handler.
//
// It used to take a ProcessRoleValidator, checking assigned role codes against
// the responsibility map. Both are gone: org position is no longer stored on
// the user at all — it comes from the 1C tree, which is also the only thing
// that can change it.
func NewHandler(repo *auth.Repo) *Handler {
	return &Handler{repo: repo}
}

// WithOrgTree supplies the resolver used to decorate responses with each
// user's 1C position and department. Optional: without it those fields are
// simply absent, which is what the admin UI renders as "not in the tree".
func (h *Handler) WithOrgTree(r Resolver) *Handler {
	h.org = r
	return h
}

// userRow is a user plus the position and department derived from the 1C tree.
//
// Neither is stored on the user document, deliberately. Both are functions of
// org_units + onec_assignments, so persisting them would go stale the moment 1C
// re-parents a unit or moves someone — the same reasoning that keeps `path`,
// `depth` and `unit_id` out of Mongo (see the orgstructure package doc). A tree
// read is one atomic pointer load, so deriving per request costs nothing.
type userRow struct {
	auth.User
	// PositionID / PositionName — the post this person holds.
	PositionID   string `json:"positionId,omitempty"`
	PositionName string `json:"positionName,omitempty"`
	// DepartmentID / DepartmentName — the unit containing that post. This is
	// the axis permissions derive from; distinct from User.Department, which is
	// a free-text label an admin may set by hand.
	DepartmentID   string `json:"departmentId,omitempty"`
	DepartmentName string `json:"departmentName,omitempty"`
	// Posts is every position this person occupies, primary first. Someone with
	// a Совместитель row in 1C holds more than one; those come back flagged
	// `secondary`. The flat fields above are the primary post, kept because
	// that is what scope derives from and what the list sorts on.
	Posts []postRow `json:"posts,omitempty"`
	// ChiefName is who the tree holds accountable for this person — the head of
	// their department, or the nearest one above. Replaces the hand-set
	// manager_email as the answer to "who approves their leave".
	ChiefName string `json:"chiefName,omitempty"`
}

// postRow is one occupied position, resolved to display names.
type postRow struct {
	PositionID     string `json:"positionId"`
	PositionName   string `json:"positionName,omitempty"`
	DepartmentID   string `json:"departmentId,omitempty"`
	DepartmentName string `json:"departmentName,omitempty"`
	// Secondary mirrors 1C's Совместитель — held alongside the primary post.
	Secondary bool `json:"secondary,omitempty"`
}

// rowOne decorates a single user, paying one extra lookup for the chief's name.
// The single-object endpoints use this; List uses the map-based variant so a
// full directory doesn't issue a query per row.
func (h *Handler) rowOne(ctx context.Context, u auth.User) userRow {
	out := h.row(u)
	if h.org == nil || u.OneCRef == "" {
		return out
	}
	ref := h.org.Tree().ChiefOf(u.OneCRef)
	if ref == "" {
		return out
	}
	if chief, err := h.repo.FindByOneCRef(ctx, ref); err == nil {
		out.ChiefName = chief.Name
	}
	return out
}

// rowWithChiefs resolves the chief's name from a prebuilt ref→name index, so a
// full-directory response costs no extra queries.
func (h *Handler) rowWithChiefs(u auth.User, nameByRef map[string]string) userRow {
	out := h.row(u)
	if h.org == nil || u.OneCRef == "" {
		return out
	}
	if ref := h.org.Tree().ChiefOf(u.OneCRef); ref != "" {
		out.ChiefName = nameByRef[ref]
	}
	return out
}

// row decorates one user with position and department. Falls through to bare
// fields when there is no resolver, no 1C link, or no assignment — an employee
// outside the tree is a reported condition, not an error (orgstructure's
// unassigned_employee). The chief is left to the two wrappers above, which
// differ only in how they resolve a ref to a name.
func (h *Handler) row(u auth.User) userRow {
	out := userRow{User: u}
	if h.org == nil || u.OneCRef == "" {
		return out
	}
	tree := h.org.Tree()
	if tree == nil {
		return out
	}
	out.PositionID = tree.PositionOf(u.OneCRef)
	out.DepartmentID = tree.UnitOf(u.OneCRef)
	if p, ok := tree.Lookup(out.PositionID); ok {
		out.PositionName = p.Name
	}
	if d, ok := tree.Lookup(out.DepartmentID); ok {
		out.DepartmentName = d.Name
	}
	// Only worth sending when there is more than one — a single post is already
	// fully described by the flat fields, and the client renders the list only
	// to show secondary roles.
	if posts := tree.PostsOf(u.OneCRef); len(posts) > 1 {
		out.Posts = make([]postRow, 0, len(posts))
		for _, p := range posts {
			pr := postRow{
				PositionID:   p.PositionID,
				DepartmentID: p.DepartmentID,
				Secondary:    p.Secondary,
			}
			if unit, ok := tree.Lookup(p.PositionID); ok {
				pr.PositionName = unit.Name
			}
			if dept, ok := tree.Lookup(p.DepartmentID); ok {
				pr.DepartmentName = dept.Name
			}
			out.Posts = append(out.Posts, pr)
		}
	}
	return out
}

// cleanUnitIDs trims, drops blanks and dedupes a granted-unit list, preserving
// first-seen order. Deliberately does *not* validate that each id exists in the
// tree: a grant may legitimately be entered before 1C has pushed that
// department, and rejecting it would make the order of two independent systems
// matter. An unknown id simply grants nothing until the unit arrives.
func cleanUnitIDs(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	us, err := h.repo.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "failed to list users", nil)
		return
	}
	// One ref→name index for the whole response: resolving each chief with its
	// own query would issue a lookup per row for no new information.
	nameByRef := make(map[string]string, len(us))
	for _, u := range us {
		if u.OneCRef != "" {
			nameByRef[u.OneCRef] = u.Name
		}
	}
	claims, _ := httpx.FromContext(r.Context())
	out := make([]userRow, 0, len(us))
	for _, u := range us {
		out = append(out, h.rowWithChiefs(u, nameByRef).maskedFor(claims))
	}
	httpx.JSON(w, http.StatusOK, out)
}

// maskedFor clears what /users holds beyond a staff directory, unless the caller
// is an admin, the person, or runs a unit the person works in. The list is open to
// any chief, so without this one unit's head reads everyone's home address.
func (r userRow) maskedFor(c *httpx.Claims) userRow {
	// When someone last used the portal is the admin console's business.
	if !auth.IsSystemAdmin(c) {
		r.LastSeenAt = nil
	}
	if auth.IsSystemAdmin(c) || (c != nil && strings.EqualFold(c.Email, r.Email)) || auth.InScope(c, r.DepartmentID) {
		return r
	}
	for _, p := range r.Posts {
		if auth.InScope(c, p.DepartmentID) {
			return r
		}
	}
	r.Phone, r.Address, r.ContractType = "", "", ""
	r.EmergencyName, r.EmergencyPhone, r.EmergencyRelation = "", "", ""
	r.BirthDate, r.HireDate = nil, nil
	r.TelegramChatID, r.TelegramUsername, r.TelegramPaused, r.TelegramBlockedAt = "", "", false, nil
	r.ExtraUnits = nil
	return r
}

// MyTeam returns the people the caller is accountable for: everyone whose
// primary position sits in a unit the caller heads or leads, subtree included
// (auth.ManagesUnit).
//
// A team lead gets the підрозділ they lead, not their whole department. Their
// *read* reach is department-wide (auth.InTeam) and stays that way — but the
// people they answer for are the unit's, and a list that put every colleague
// and the department's own head under "my team" was claiming otherwise.
//
// Derived from the caller's `scope` claim, so it tracks the 1C tree with no
// stored reporting line to maintain — and it picks up units granted through
// extra_units, which is how someone oversees a department they don't sit in.
//
// Notably this is *not* gated on being an admin. An admin who heads nothing
// gets an empty list, because the question is "who reports to me", not "who am
// I allowed to administer". Self is excluded, as are merged-away duplicates —
// a tombstone from POST /users/{id}/merge is not a person.
func (h *Handler) MyTeam(w http.ResponseWriter, r *http.Request) {
	claims, ok := httpx.FromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	if !auth.LeadsPeople(claims) {
		httpx.JSON(w, http.StatusOK, []userRow{})
		return
	}

	us, err := h.repo.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "failed to list users", nil)
		return
	}
	nameByRef := make(map[string]string, len(us))
	for _, u := range us {
		if u.OneCRef != "" {
			nameByRef[u.OneCRef] = u.Name
		}
	}

	out := make([]userRow, 0)
	for _, u := range teamOf(claims, us, h.tree()) {
		out = append(out, h.rowWithChiefs(u, nameByRef).maskedFor(claims))
	}
	httpx.JSON(w, http.StatusOK, out)
}

// TeamMembers is the people the caller answers for — the rows of MyTeam as
// records, for the reports built on the same line (the time report).
func (h *Handler) TeamMembers(ctx context.Context, claims *httpx.Claims) ([]auth.User, error) {
	if !auth.LeadsPeople(claims) {
		return nil, nil
	}
	us, err := h.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	return teamOf(claims, us, h.tree()), nil
}

// Manages reports whether the person behind an address is one the caller
// answers for, by the same rule as MyTeam. Returns their record when so; an
// unknown address is simply not managed.
func (h *Handler) Manages(ctx context.Context, claims *httpx.Claims, email string) (auth.User, bool, error) {
	if !auth.LeadsPeople(claims) {
		return auth.User{}, false, nil
	}
	u, err := h.repo.FindByEmail(ctx, email)
	if errors.Is(err, auth.ErrNotFound) {
		return auth.User{}, false, nil
	}
	if err != nil {
		return auth.User{}, false, err
	}
	return u, isTeamMember(claims, u, h.tree()), nil
}

func (h *Handler) tree() *orgstructure.Tree {
	if h.org == nil {
		return nil
	}
	return h.org.Tree()
}

func teamOf(claims *httpx.Claims, us []auth.User, tree *orgstructure.Tree) []auth.User {
	var out []auth.User
	for _, u := range us {
		if isTeamMember(claims, u, tree) {
			out = append(out, u)
		}
	}
	return out
}

// TeamEmails is the addresses of the people in the caller's own units,
// lower-cased — the Work screens' "My team" lens (auth.InMyUnit).
//
// Wider than MyTeam by the caller's own unit: an employee heads nobody, yet
// their підрозділ is still their team, and the lens is offered to them.
func (h *Handler) TeamEmails(ctx context.Context, claims *httpx.Claims) ([]string, error) {
	if claims == nil || h.org == nil {
		return nil, nil
	}
	us, err := h.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	tree := h.org.Tree()
	var out []string
	for _, u := range us {
		if inMyUnit(claims, u, tree) && u.Email != "" {
			out = append(out, strings.ToLower(u.Email))
		}
	}
	return out, nil
}

// isTeamMember — a person the caller answers for: current, in the tree, not
// the caller, under a unit they head or lead.
func isTeamMember(claims *httpx.Claims, u auth.User, tree *orgstructure.Tree) bool {
	return chartable(claims, u, tree) && auth.ManagesUnit(claims, tree.UnitOf(u.OneCRef))
}

// inMyUnit — the same person test for the wider "My team" lens, which counts
// the caller's own unit as well (auth.InMyUnit).
func inMyUnit(claims *httpx.Claims, u auth.User, tree *orgstructure.Tree) bool {
	return chartable(claims, u, tree) && auth.InMyUnit(claims, tree.UnitOf(u.OneCRef))
}

func chartable(claims *httpx.Claims, u auth.User, tree *orgstructure.Tree) bool {
	if tree == nil || u.OneCRef == "" || claims == nil || u.ID == claims.UserID {
		return false
	}
	return u.AccountState != auth.AccountInactive
}

// createReq carries only the platform role. Org position — which department
// someone sits in and what they run — is owned by 1C and cannot be set here.
type createReq struct {
	Email      string `json:"email"`
	Name       string `json:"name"`
	SystemRole string `json:"systemRole"`
	Password   string `json:"password"`
	// Optional at create time; the form usually fills this in alongside
	// position, but a fresh user can land without one. Trimmed before
	// persist; no allow-list — see User.Department doc.
	Department string `json:"department"`
}

type createResp struct {
	auth.User
	// GeneratedPassword is set only when the admin omitted a password and the
	// server generated one. Returned exactly once — admin must save/share it.
	GeneratedPassword string `json:"generatedPassword,omitempty"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req createReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Email == "" || req.Name == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_fields", "email and name required", nil)
		return
	}
	if !auth.ValidSystemRole(req.SystemRole) {
		httpx.Error(w, http.StatusBadRequest, "invalid_system_role", "systemRole must be admin|user|agent", nil)
		return
	}
	password := req.Password
	generated := ""
	if password == "" {
		gen, err := auth.GeneratePassword(generatedPasswordLen)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "gen_error", "failed to generate password", nil)
			return
		}
		password = gen
		generated = gen
	} else if len(password) < auth.MinPasswordLen {
		httpx.Error(w, http.StatusBadRequest, "weak_password", "password must be at least 8 characters", nil)
		return
	}

	if _, err := h.repo.FindByEmail(r.Context(), req.Email); err == nil {
		httpx.Error(w, http.StatusConflict, "email_exists", "user with this email already exists", nil)
		return
	} else if !errors.Is(err, auth.ErrNotFound) {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "hash_error", "failed to hash password", nil)
		return
	}
	u := auth.User{
		ID:                 uuid.NewString(),
		Email:              req.Email,
		Name:               req.Name,
		SystemRole:         req.SystemRole,
		Department:         strings.TrimSpace(req.Department),
		PinHash:            hash,
		MustChangePassword: true,
		CreatedAt:          time.Now().UTC(),
	}
	if err := h.repo.Insert(r.Context(), u); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "failed to insert", nil)
		return
	}
	httpx.JSON(w, http.StatusCreated, createResp{User: u, GeneratedPassword: generated})
}

// patchReq accepts whichever subset of the editable fields the caller sends.
// Pointers distinguish "field omitted" (leave alone) from "field set to empty"
// (apply). Setting orgRole=employee while processRoles is non-empty causes the
// roles to be cleared — that mirrors the UI rule that employees can't hold
// process roles.
type patchReq struct {
	Name       *string   `json:"name"`
	SystemRole *string   `json:"systemRole"`
	ExtraUnits *[]string `json:"extraUnits"`
	// GraphEditor — the knowledge-graph write grant. Pointer so an omitted
	// field is a no-op; false revokes.
	GraphEditor *bool `json:"graphEditor"`
	// MatrixEditor — the process-catalog / responsibility-matrix write
	// grant. Same omit-vs-set semantics as GraphEditor.
	MatrixEditor *bool `json:"matrixEditor"`

	// HR fields (Phase H1) — optional, all writable by system admin.
	// Pointer-of-pointer for date fields so {} = no-op, {birthDate: null}
	// = clear, {birthDate: "2000-01-01"} = set. Empty string on string
	// fields is the "clear" signal; an omitted field is a no-op.
	BirthDate    *string `json:"birthDate"`
	HireDate     *string `json:"hireDate"`
	Position     *string `json:"position"`
	ManagerEmail *string `json:"managerEmail"`
	Phone        *string `json:"phone"`
	// Department — free-text org-unit label. Same omit-vs-set semantics
	// as the other strings: pointer-nil = no-op, empty string = clear.
	Department *string `json:"department"`

	// HR fields (Phase H2) — full HR card. Same omit-vs-set semantics
	// as Phase H1 strings. Banking and salary deliberately live
	// elsewhere (out of OpsCore scope).
	ContractType      *string `json:"contractType"`
	Address           *string `json:"address"`
	EmergencyName     *string `json:"emergencyName"`
	EmergencyPhone    *string `json:"emergencyPhone"`
	EmergencyRelation *string `json:"emergencyRelation"`
}

func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req patchReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}

	// Existence check — a PATCH against an unknown id must 404 rather than
	// silently matching zero documents.
	if _, err := h.repo.FindByID(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return
	}

	upd := bson.M{}
	if req.Name != nil {
		upd["name"] = *req.Name
	}

	// SystemRole is the only role an admin can set. Org position is 1C's to
	// decide, and arrives through the integration rather than this form.
	if req.SystemRole != nil {
		if !auth.ValidSystemRole(*req.SystemRole) {
			httpx.Error(w, http.StatusBadRequest, "invalid_system_role", "systemRole must be admin|user|agent", nil)
			return
		}
		if *req.SystemRole != auth.SysAdmin && h.refuseLastAdmin(w, r, id) {
			return
		}
		upd["system_role"] = *req.SystemRole
	}
	// ExtraUnits is the one piece of org authority OpsCore owns rather than 1C:
	// departments are flat siblings there, so nothing in the structure can
	// express "this person also oversees Sales" or "the CEO sees everything".
	// Full replacement; [] clears every grant.
	if req.ExtraUnits != nil {
		upd["extra_units"] = cleanUnitIDs(*req.ExtraUnits)
	}
	// GraphEditor is the second OpsCore-owned grant: who may rewire the
	// knowledge graph. Applies to the person's next request through the grant
	// cache (httpx.CurrentGrants), not only after their token is re-issued.
	if req.GraphEditor != nil {
		upd["graph_editor"] = *req.GraphEditor
	}
	// MatrixEditor: who may import and edit the process catalog and the
	// responsibility matrix. Applies on the next request, like GraphEditor.
	if req.MatrixEditor != nil {
		upd["matrix_editor"] = *req.MatrixEditor
	}

	// HR fields. Date fields accept "YYYY-MM-DD" or RFC3339; empty string
	// clears (sets to null in Mongo). String fields are stored as-is after
	// trim — empty string clears.
	if req.BirthDate != nil {
		v, err := parseHRDate(*req.BirthDate)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid_birth_date", err.Error(), nil)
			return
		}
		upd["birth_date"] = v
	}
	if req.HireDate != nil {
		v, err := parseHRDate(*req.HireDate)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid_hire_date", err.Error(), nil)
			return
		}
		upd["hire_date"] = v
	}
	if req.Position != nil {
		upd["position"] = strings.TrimSpace(*req.Position)
	}
	if req.ManagerEmail != nil {
		upd["manager_email"] = strings.TrimSpace(*req.ManagerEmail)
	}
	if req.Phone != nil {
		upd["phone"] = strings.TrimSpace(*req.Phone)
	}
	if req.Department != nil {
		upd["department"] = strings.TrimSpace(*req.Department)
	}
	if req.ContractType != nil {
		upd["contract_type"] = strings.TrimSpace(*req.ContractType)
	}
	if req.Address != nil {
		upd["address"] = strings.TrimSpace(*req.Address)
	}
	if req.EmergencyName != nil {
		upd["emergency_name"] = strings.TrimSpace(*req.EmergencyName)
	}
	if req.EmergencyPhone != nil {
		upd["emergency_phone"] = strings.TrimSpace(*req.EmergencyPhone)
	}
	if req.EmergencyRelation != nil {
		upd["emergency_relation"] = strings.TrimSpace(*req.EmergencyRelation)
	}

	if len(upd) == 0 {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "no fields to update", nil)
		return
	}
	if err := h.repo.Update(r.Context(), id, upd); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	u, err := h.repo.FindByID(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return
	}
	if h.grants != nil {
		h.grants.Put(u)
	}
	if req.Name != nil && h.onRename != nil {
		go h.onRename(context.WithoutCancel(r.Context()))
	}
	httpx.JSON(w, http.StatusOK, h.rowOne(r.Context(), u))
}

type resetPasswordReq struct {
	Password string `json:"password"`
}

type resetPasswordResp struct {
	GeneratedPassword string `json:"generatedPassword,omitempty"`
}

// ResetPassword writes a new bcrypt hash for the user. If the body omits
// password, the server generates one and returns it in the response — that's
// the admin's only chance to read it.
func (h *Handler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req resetPasswordReq
	// Body is optional — empty body means "auto-generate".
	_ = httpx.DecodeJSON(w, r, &req)

	password := req.Password
	generated := ""
	if password == "" {
		gen, err := auth.GeneratePassword(generatedPasswordLen)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "gen_error", "failed to generate password", nil)
			return
		}
		password = gen
		generated = gen
	} else if len(password) < auth.MinPasswordLen {
		httpx.Error(w, http.StatusBadRequest, "weak_password", "password must be at least 8 characters", nil)
		return
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "hash_error", "failed to hash", nil)
		return
	}
	if err := h.repo.UpdateAndRevoke(r.Context(), id, bson.M{
		"pin_hash":             hash,
		"must_change_password": true,
	}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, resetPasswordResp{GeneratedPassword: generated})
}

// RevokeSessions ends every session and OAuth connection the person has, for a
// lost phone or a suspected leak. They sign in again with the same password.
// Access tokens already out run to their expiry.
func (h *Handler) RevokeSessions(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	if _, err := h.repo.FindByID(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return
	}
	if err := h.repo.UpdateAndRevoke(r.Context(), id, nil); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	actor := ""
	if c, ok := httpx.FromContext(r.Context()); ok {
		actor = c.Email
	}
	slog.Info("users.sessions_revoked", "actor", actor, "user", id)
	w.WriteHeader(http.StatusNoContent)
}

type telegramPauseReq struct {
	Paused bool `json:"paused"`
}

// SetTelegramPaused flips the telegram_paused flag on the user. Paused links
// stay bound to the chat (so the user doesn't need to re-verify after a
// vacation silence) but are skipped by every notifier path. No-op if the
// user has no linked chat — caller gets the unchanged user back.
func (h *Handler) SetTelegramPaused(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req telegramPauseReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if _, err := h.repo.FindByID(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return
	}
	if err := h.repo.Update(r.Context(), id, bson.M{"telegram_paused": req.Paused, "telegram_blocked_at": nil}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	u, err := h.repo.FindByID(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, h.rowOne(r.Context(), u))
}

// UnlinkTelegram clears telegram_chat_id and the pause flag, fully detaching
// the user from any Telegram chat. The user can re-link from scratch via the
// bot afterwards.
func (h *Handler) UnlinkTelegram(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	if _, err := h.repo.FindByID(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return
	}
	if err := h.repo.Update(r.Context(), id, bson.M{
		"telegram_chat_id":    "",
		"telegram_paused":     false,
		"telegram_username":   "",
		"telegram_blocked_at": nil,
	}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	u, err := h.repo.FindByID(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, h.rowOne(r.Context(), u))
}

// refuseLastAdmin answers the request and reports true when taking this person's
// admin role away would leave nobody able to administer OpsCore: no screen could
// undo it, only a manual edit of the database.
func (h *Handler) refuseLastAdmin(w http.ResponseWriter, r *http.Request, id string) bool {
	all, err := h.repo.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return true
	}
	if isLastAdmin(all, id) {
		httpx.Error(w, http.StatusConflict, "last_admin", "this is the last active admin; make someone else an admin first", nil)
		return true
	}
	return false
}

// isLastAdmin reports whether id is the only admin who can still sign in.
func isLastAdmin(all []auth.User, id string) bool {
	found := false
	for _, u := range all {
		if u.SystemRole != auth.SysAdmin || !u.CanLogin() {
			continue
		}
		if u.ID != id {
			return false
		}
		found = true
	}
	return found
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	if h.refuseLastAdmin(w, r, id) {
		return
	}
	if err := h.repo.Delete(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// parseHRDate accepts the lightweight inputs HR forms typically send:
// "YYYY-MM-DD", an empty string (= clear the field), or a full RFC3339
// timestamp (the frontend's <input type="date"> binding sometimes serialises
// either shape). Returns nil for empty input so Mongo stores `null` and the
// "field cleared" semantics are preserved end-to-end.
func parseHRDate(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return &t, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return &t, nil
	}
	return nil, errors.New("expected YYYY-MM-DD or RFC3339")
}
