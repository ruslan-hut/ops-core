package auth

import (
	"strings"
	"time"
)

// User is the authenticated identity stored in the `users` collection.
//
// One stored role axis, plus a derived one:
//
//   - SystemRole controls platform authority — manage users, reset passwords,
//     integration settings, management-health. Values: "admin" | "user".
//
//   - Org position is NOT stored here. Where someone sits and what they run
//     comes from the 1C tree, keyed by OneCRef and resolved by
//     orgstructure.Resolver. There used to be an `org_role` flag and a set of
//     `process_roles` codes; both were dropped once the tree could answer the
//     same questions, because a hand-set flag drifts from the real org chart
//     and a role code says what someone's *function* is rather than who they
//     actually work with.
type User struct {
	ID    string `bson:"_id"   json:"id"`
	Email string `bson:"email" json:"email"`
	// Name is the display form, "Ім'я Прізвище" — what every screen, token,
	// message and denormalised copy shows. Composed by DisplayName from the
	// parts below whenever they are known; for a hand-made account without
	// parts it is whatever the admin typed.
	Name string `bson:"name"  json:"name"`

	// Name parts as 1C holds them (Фамилия / Имя / Отчество). Stored apart so
	// the display order is ours to choose and search can reach each part;
	// the patronymic is kept but not shown.
	LastName   string `bson:"last_name,omitempty"   json:"lastName,omitempty"`
	FirstName  string `bson:"first_name,omitempty"  json:"firstName,omitempty"`
	MiddleName string `bson:"middle_name,omitempty" json:"middleName,omitempty"`

	SystemRole string `bson:"system_role,omitempty" json:"systemRole"`

	// OneCRef is Сотрудники.Ref_Key — the identity 1C knows this person
	// by. It is the primary match key on sync, ahead of email, so a
	// changed address updates the existing row instead of creating a
	// second one. Empty for accounts created before the 1C integration
	// or by hand in the admin UI.
	OneCRef string `bson:"onec_ref,omitempty" json:"onecRef,omitempty"`

	// AccountState gates login. Empty counts as active so every account
	// that predates the 1C integration keeps working untouched — do not
	// "tidy" that up into a required field without backfilling first.
	//
	//   active   — normal account.
	//   no_login — 1C has the person but no email, so no credentials
	//              exist. They appear in the org tree and headcount but
	//              cannot sign in and cannot be assigned work. Supplying
	//              an email on a later sync promotes them to active.
	//   inactive — deleted in 1C. Retained because their tasks,
	//              comments and history still reference them.
	AccountState string `bson:"account_state,omitempty" json:"accountState,omitempty"`

	// ExtraUnits grants chief scope over departments beyond the one this
	// person's position sits in. Admin-managed in OpsCore; 1C never writes it.
	//
	// It exists because 1C's departments are flat siblings — there is no root
	// unit whose subtree is the company — so cross-department and company-wide
	// visibility cannot be derived from the structure at all. A CEO is given
	// every department here; a shared-services lead might be given two.
	//
	// Each entry is expanded to its full subtree at token-issue time, exactly
	// like a unit the person heads.
	ExtraUnits []string `bson:"extra_units,omitempty" json:"extraUnits,omitempty"`

	// GraphEditor grants write access to the company knowledge graph
	// (/graph/* writes and the MCP graph write tools) to someone who is not
	// a system admin. Admin-managed, never derived from the 1C tree: who may
	// re-wire "which document regulates which task" is an explicit grant,
	// not a consequence of heading a department. Carried in the JWT as `ge`.
	GraphEditor bool `bson:"graph_editor,omitempty" json:"graphEditor,omitempty"`

	// MatrixEditor grants write access to the process catalog and the
	// responsibility matrix (/responsibility/{catalog,matrix} writes and
	// their Sheets import, `replace` mode included) to someone who is not a
	// system admin. Admin-managed and never derived from the 1C tree, like
	// GraphEditor. Carried in the JWT as `me`.
	MatrixEditor bool `bson:"matrix_editor,omitempty" json:"matrixEditor,omitempty"`

	// PaymentRequestsGrant is an admin's grant of the right to enter payment
	// requests; see paymentreq.Viewer for how it combines with the 1C role. Kept
	// out of JSON because /users is open to chiefs: only the admin endpoint shows
	// it, along with who set it and when.
	PaymentRequestsGrant   bool       `bson:"payment_requests_grant,omitempty"    json:"-"`
	PaymentRequestsGrantBy string     `bson:"payment_requests_grant_by,omitempty" json:"-"`
	PaymentRequestsGrantAt *time.Time `bson:"payment_requests_grant_at,omitempty" json:"-"`
	// PaymentRequestsViewAll is an admin's grant to read every payment request,
	// for a role that checks them without entering or approving any. The fields
	// above record who changed it, like the grant.
	PaymentRequestsViewAll bool `bson:"payment_requests_view_all,omitempty" json:"-"`
	// WikiEditor is an admin's grant to keep wiki sections: create sections and
	// subsections and write documents in them — only one's own (see
	// documents.wikiActor). A post gives nothing here. Shown in JSON so the
	// client can offer the actions; the server reads it from the record on
	// every write, so taking it away works at once.
	WikiEditor   bool       `bson:"wiki_editor,omitempty"    json:"wikiEditor,omitempty"`
	WikiEditorBy string     `bson:"wiki_editor_by,omitempty" json:"-"`
	WikiEditorAt *time.Time `bson:"wiki_editor_at,omitempty" json:"-"`

	PinHash string `bson:"pin_hash"                       json:"-"`
	// SessionVersion is stamped into refresh tokens. Raising it ends every
	// session and OAuth connection the person has; access tokens already out
	// run to their expiry (JWT.AccessTTL). See SessionLive.
	SessionVersion int    `bson:"session_version,omitempty"      json:"-"`
	TelegramChatID string `bson:"telegram_chat_id"               json:"telegramChatId,omitempty"`
	TelegramPaused bool   `bson:"telegram_paused,omitempty"      json:"telegramPaused,omitempty"`
	// TelegramBlockedAt is when Telegram refused a message to the chat with
	// 403 (the person blocked the bot or deleted their account); the bot paused
	// the link then. Their next message to the bot, a manual pause or resume
	// and a new link clear it.
	TelegramBlockedAt *time.Time `bson:"telegram_blocked_at,omitempty" json:"telegramBlockedAt,omitempty"`
	// TelegramUsername is the linked chat's @handle without the "@". The bot
	// reads it from Telegram at linking and refreshes it daily; empty when the
	// person has none.
	TelegramUsername   string `bson:"telegram_username,omitempty" json:"telegramUsername,omitempty"`
	MustChangePassword bool   `bson:"must_change_password,omitempty" json:"mustChangePassword,omitempty"`
	// LastSeenAt is the last sign-in or token refresh — the last time the
	// person used the portal, give or take an access token's life. Written by
	// the auth handler, never by hand; /users shows it to admins only.
	LastSeenAt *time.Time `bson:"last_seen_at,omitempty" json:"lastSeenAt,omitempty"`
	CreatedAt  time.Time  `bson:"created_at"                     json:"createdAt"`

	// HR fields (Phase H1) — populated by admin via PATCH /users/:id or the bulk
	// HR-import script; empty means "not on file yet". GET /users shows these and
	// the H2 fields below only to an admin, the person, and whoever runs a unit
	// they work in (users.userRow.maskedFor). The birthdays widget reads apart.
	BirthDate    *time.Time `bson:"birth_date,omitempty"    json:"birthDate,omitempty"`
	HireDate     *time.Time `bson:"hire_date,omitempty"     json:"hireDate,omitempty"`
	Position     string     `bson:"position,omitempty"      json:"position,omitempty"`
	ManagerEmail string     `bson:"manager_email,omitempty" json:"managerEmail,omitempty"`
	Phone        string     `bson:"phone,omitempty"         json:"phone,omitempty"`
	// Department — free-text org-unit label (e.g. "Marketing",
	// "Sales", "Production"). Distinct from ProcessRoles (which are
	// functional role codes like CTO / CMO). Drives the dept filter
	// chip on the kanban: tasks are matched via their responsible[]
	// emails. Free-text by design — the team can populate organically
	// without an admin pre-defining the list.
	Department string `bson:"department,omitempty" json:"department,omitempty"`

	// HR fields (Phase H2) — full HR card, editable only by system admins.
	// Banking and salary deliberately live elsewhere (out of OpsCore scope).
	ContractType      string `bson:"contract_type,omitempty"     json:"contractType,omitempty"`
	Address           string `bson:"address,omitempty"           json:"address,omitempty"`
	EmergencyName     string `bson:"emergency_name,omitempty"    json:"emergencyName,omitempty"`
	EmergencyPhone    string `bson:"emergency_phone,omitempty"   json:"emergencyPhone,omitempty"`
	EmergencyRelation string `bson:"emergency_relation,omitempty" json:"emergencyRelation,omitempty"`
}

// TelegramActive reports whether u has a linked chat that is currently
// receiving notifications. Paused links count as silenced — the chat stays
// bound so resuming is a one-click action, but no fan-out targets the chat.
// An account that can't sign in (1C deactivated it) gets nothing either; the
// link stays, so a rehire receives again without relinking.
func (u User) TelegramActive() bool {
	return u.TelegramChatID != "" && !u.TelegramPaused && u.CanLogin()
}

// System role values.
const (
	SysAdmin = "admin"
	SysUser  = "user"
	// SysAgent is an AI agent's account: a user, except that it carries on with
	// the tasks it filed (CanProgressTask, CanReleaseTask).
	SysAgent = "agent"
)

// Org position is derived from the 1C tree, not stored — see the User doc.
// `OrgManager` / `OrgEmployee` / `ValidOrgRole` lived here until Phase O4.

// Account states. See User.AccountState.
const (
	AccountActive   = "active"
	AccountNoLogin  = "no_login"
	AccountInactive = "inactive"
)

// CanLogin reports whether this account may authenticate. The empty state
// is treated as active for backwards compatibility with pre-1C accounts.
func (u User) CanLogin() bool {
	return u.AccountState == "" || u.AccountState == AccountActive
}

// Assignable reports whether the user may be put on a task as responsible.
// Same rule as CanLogin today, but named separately because they answer
// different questions and will diverge if we ever add a state that can
// hold work without signing in (a shared-inbox role, say).
func (u User) Assignable() bool { return u.CanLogin() }

// NormalizeEmail is the canonical form for storing and comparing an email
// address. Every write path must go through it; comparisons that can't
// (existing mixed-case rows) are handled by Repo.FindByEmail.
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// ValidSystemRole reports whether s is one of the system-role values.
func ValidSystemRole(s string) bool { return s == SysAdmin || s == SysUser || s == SysAgent }
