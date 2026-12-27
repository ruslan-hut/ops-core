// Package onecsync ingests the company org structure from 1C.
//
// Three resources, each with an upsert and a delete, mirroring the three 1C
// entities (ШтатноеРасписание / Сотрудники / ДолжностиСотрудников). 1C calls
// the one that changed, when it changes.
//
// Two properties are worth stating up front, because most of the design
// follows from them:
//
//   - Writes accept whatever arrives. There is no cross-entity validation
//     and no required ordering: a position may land before its department,
//     an assignment before its employee. Broken references are reported by
//     orgstructure.Tree.Problems on the next read, never repaired here.
//     Order-independence isn't engineered, it falls out of storing only
//     what 1C sent and deriving structure in memory.
//
//   - Nothing is hard-deleted. Units go inactive, people go inactive,
//     assignments lose Актуальность. A departed employee still authored
//     tasks and comments; a retired department still owns closed work.
//     Re-upserting the same Ref_Key revives the row, which is the
//     documented way to undo a deletion.
package onecsync

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/mailer"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
	"github.com/ruslan-hut/ops-core/api/internal/paymentreq"
)

// generatedPasswordLen matches users.generatedPasswordLen — the length of
// an admin-issued password elsewhere in the system.
const generatedPasswordLen = 12

// Settings is the runtime configuration this package reads. Narrowed to an
// interface so the package doesn't depend on the whole settings store.
type Settings interface {
	WelcomeMailEnabled() bool
}

// Resolver is the subset of orgstructure.Resolver used here: refresh the
// cached tree after a write, and read it for delete guards.
type Resolver interface {
	Refresh(ctx context.Context) error
	Tree() *orgstructure.Tree
}

// Syncer applies pushed rows.
type Syncer struct {
	org      *orgstructure.Repo
	users    *auth.Repo
	mail     *mailer.Client
	settings Settings
	resolver Resolver
	log      *LogRepo
	loginURL string
	// onPeopleChanged runs after an employee push changed someone we already
	// had — in practice, to rewrite the copies of their name stored across
	// tasks, comments and history. Nil-safe.
	onPeopleChanged func(context.Context)
	// onEmailMoved runs when a push moved someone's login to another
	// address, to carry their references there: access is email-keyed, so
	// what is not moved stops being theirs. Nil-safe.
	onEmailMoved func(ctx context.Context, oldEmail, newEmail string)

	paymentRequests        PaymentRequestStore
	onPaymentRequestStatus func(context.Context, []paymentreq.StatusChange)

	// influence is the Marketing module's store (products and stock).
	influence InfluenceStore
	// shipments is the parcel hand-off: the queue 1C pulls, its
	// acknowledgements and the documents it pushes back.
	shipments ShipmentStore
}

// errPaymentRequestNotFound means 1C retired a request OpsCore never received.
var errPaymentRequestNotFound = errors.New("payment request not found")

// PaymentRequestStore is the mirror of ЗаявкаНаОплату. An interface so the rules
// around it can be tested without a database.
type PaymentRequestStore interface {
	Upsert(ctx context.Context, q paymentreq.Request) (paymentreq.Outcome, error)
	Retire(ctx context.Context, ref string, now time.Time) (bool, *paymentreq.StatusChange, error)
	ListForSync(ctx context.Context) ([]paymentreq.SyncRow, error)
	SetOneCAccess(ctx context.Context, employeeRefs []string, now time.Time) error
	RemoveOneCAccess(ctx context.Context, employeeRef string, now time.Time) error
	RecordAccessChange(ctx context.Context, c paymentreq.AccessChange) error
}

// WithPaymentRequests sets the mirror's store.
func (s *Syncer) WithPaymentRequests(store PaymentRequestStore) *Syncer {
	s.paymentRequests = store
	return s
}

// WithPaymentRequestStatusHook sets what runs after a push moved live requests
// to a new status. The changes are already in the rows' outbox (the same write
// as the rows), so the hook only wakes their delivery: it runs before 1C is
// answered and must not block.
func (s *Syncer) WithPaymentRequestStatusHook(fn func(context.Context, []paymentreq.StatusChange)) *Syncer {
	s.onPaymentRequestStatus = fn
	return s
}

// WithPeopleChangedHook sets what runs after an employee push updated an
// existing user. Called in the background: the push answers 1C without
// waiting for it.
func (s *Syncer) WithPeopleChangedHook(fn func(context.Context)) *Syncer {
	s.onPeopleChanged = fn
	return s
}

// WithEmailMovedHook sets what carries a person's references to their new
// address. Called inline, before the names are rewritten: a reference still
// pointing at the old address resolves to nobody, so the name beside it
// could not be refreshed either.
func (s *Syncer) WithEmailMovedHook(fn func(ctx context.Context, oldEmail, newEmail string)) *Syncer {
	s.onEmailMoved = fn
	return s
}

func NewSyncer(
	org *orgstructure.Repo,
	users *auth.Repo,
	mail *mailer.Client,
	settings Settings,
	resolver Resolver,
	log *LogRepo,
	loginURL string,
) *Syncer {
	return &Syncer{
		org: org, users: users, mail: mail,
		settings: settings, resolver: resolver, log: log,
		loginURL: loginURL,
	}
}

// Result is the per-request report returned to 1C and recorded in
// onec_sync_log. Skipped rows carry a reason so a malformed push is
// diagnosable from the response alone.
type Result struct {
	Created   int      `json:"created"`
	Updated   int      `json:"updated"`
	Retired   int      `json:"retired,omitempty"`
	Skipped   int      `json:"skipped,omitempty"`
	Reasons   []string `json:"reasons,omitempty"`
	Provision []string `json:"provisioned,omitempty"` // emails newly given credentials
	Mailed    int      `json:"mailed,omitempty"`
	DryRun    bool     `json:"dryRun,omitempty"`
}

func (r *Result) skip(reason string) {
	r.Skipped++
	r.note(reason)
}

// note records a reason without counting the row as skipped — for a row that
// was applied with one field held back.
func (r *Result) note(reason string) {
	// Cap the list: a 5,000-row push with a systematic mapping error would
	// otherwise return a response larger than the request.
	if len(r.Reasons) < 50 {
		r.Reasons = append(r.Reasons, reason)
	}
}

// ---------- units ----------

// UpsertUnits applies ШтатноеРасписание rows.
func (s *Syncer) UpsertUnits(ctx context.Context, rows []wireUnit, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}
	now := time.Now().UTC()

	for i, row := range rows {
		unit, err := row.toUnit(now)
		if err != nil {
			res.skip(rowLabel(i, row.RefKey) + ": " + err.Error())
			continue
		}
		if dryRun {
			existing, err := s.org.GetUnit(ctx, unit.ID)
			switch {
			case errors.Is(err, orgstructure.ErrUnitNotFound):
				res.Created++
			case err != nil:
				return res, err
			default:
				if unitChanged(existing, unit) {
					res.Updated++
				}
			}
			continue
		}
		created, err := s.org.UpsertUnit(ctx, unit)
		if err != nil {
			return res, err
		}
		if created {
			res.Created++
		} else {
			res.Updated++
		}
	}

	return res, s.after(ctx, dryRun)
}

func unitChanged(old, new orgstructure.Unit) bool {
	return old.ParentID != new.ParentID ||
		old.Name != new.Name ||
		old.IsChiefPosition != new.IsChiefPosition ||
		!old.Active
}

// ErrUnitNotEmpty blocks deleting a unit that still has live children or
// members. Cascading has to be asked for explicitly: an accidental delete
// of a parent is the one destructive mistake per-entity pushes make easy,
// and this is the guard for it.
var ErrUnitNotEmpty = errors.New("unit still has active children or members")

// DeleteUnit deactivates a unit. With cascade, its whole subtree goes too.
func (s *Syncer) DeleteUnit(ctx context.Context, ref string, cascade, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}

	if _, err := s.org.GetUnit(ctx, ref); err != nil {
		return res, err
	}

	tree := s.resolver.Tree()
	subtree := tree.Closure(ref)
	members := 0
	for _, id := range subtree {
		members += len(tree.MembersOf(id))
	}

	children, err := s.org.ActiveChildren(ctx, ref)
	if err != nil {
		return res, err
	}

	if !cascade && (len(children) > 0 || members > 0) {
		return res, ErrUnitNotEmpty
	}

	targets := []string{ref}
	if cascade {
		targets = subtree
		if len(targets) == 0 {
			targets = []string{ref}
		}
	}
	if dryRun {
		res.Retired = len(targets)
		return res, nil
	}

	n, err := s.org.DeactivateUnits(ctx, targets)
	if err != nil {
		return res, err
	}
	res.Retired = int(n)
	return res, s.after(ctx, dryRun)
}

// ---------- assignments ----------

// UpsertAssignments applies ДолжностиСотрудников rows.
func (s *Syncer) UpsertAssignments(ctx context.Context, rows []wireAssignment, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}
	now := time.Now().UTC()

	for i, row := range rows {
		a, err := row.toAssignment(now)
		if err != nil {
			res.skip(rowLabel(i, row.Employee) + ": " + err.Error())
			continue
		}
		if dryRun {
			res.Updated++
			continue
		}
		created, err := s.org.UpsertAssignment(ctx, a)
		if err != nil {
			return res, err
		}
		if created {
			res.Created++
		} else {
			res.Updated++
		}
	}

	return res, s.after(ctx, dryRun)
}

// RetireAssignment clears Актуальность on one binding. Reports false when
// the pair is unknown so the handler can 404 rather than silently succeed.
func (s *Syncer) RetireAssignment(ctx context.Context, employeeRef, positionRef string, dryRun bool) (Result, bool, error) {
	res := Result{DryRun: dryRun}
	if dryRun {
		res.Retired = 1
		return res, true, nil
	}
	found, err := s.org.RetireAssignment(ctx, employeeRef, positionRef)
	if err != nil || !found {
		return res, found, err
	}
	res.Retired = 1
	return res, true, s.after(ctx, dryRun)
}

// ---------- payment requests ----------

// UpsertPaymentRequests applies ЗаявкаНаОплату rows. A bad row is skipped and
// reported; the rest of the batch still lands.
func (s *Syncer) UpsertPaymentRequests(ctx context.Context, rows []wirePaymentRequest, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}
	now := time.Now().UTC()
	var changes []paymentreq.StatusChange

	for i, row := range rows {
		q, err := row.toPaymentRequest(now)
		if err != nil {
			res.skip(rowLabel(i, row.RefKey) + ": " + err.Error())
			continue
		}
		if dryRun {
			res.Updated++
			continue
		}
		outcome, err := s.paymentRequests.Upsert(ctx, q)
		if err != nil {
			s.notifyPaymentRequestStatus(ctx, changes)
			return res, err
		}
		switch {
		case outcome.Stale:
			res.skip(rowLabel(i, row.RefKey) + ": ДатаИзменения is older than the stored row")
			continue
		case outcome.Created:
			res.Created++
		default:
			res.Updated++
		}
		if outcome.Change != nil {
			changes = append(changes, *outcome.Change)
		}
		if outcome.CardDropped {
			res.note(rowLabel(i, row.RefKey) + ": НомерКарты not stored, encryption key is not configured")
		}
		// The ads this payment covers, if any. Inline rather than in the
		// background: the next read of the ad should already show it paid,
		// and the work is one update per named ad.
		s.linkAdPayment(ctx, q)
	}

	s.notifyPaymentRequestStatus(ctx, changes)
	return res, nil
}

// notifyPaymentRequestStatus also runs when a batch fails midway, for the
// rows already written.
func (s *Syncer) notifyPaymentRequestStatus(ctx context.Context, changes []paymentreq.StatusChange) {
	if len(changes) == 0 || s.onPaymentRequestStatus == nil {
		return
	}
	s.onPaymentRequestStatus(ctx, changes)
}

// RetirePaymentRequest marks a request deleted in 1C; it stays readable and
// its author is told.
func (s *Syncer) RetirePaymentRequest(ctx context.Context, ref string, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}
	ref = normRef(ref)
	if dryRun {
		res.Retired = 1
		return res, nil
	}
	found, change, err := s.paymentRequests.Retire(ctx, ref, time.Now().UTC())
	if err != nil {
		return res, err
	}
	if !found {
		return res, errPaymentRequestNotFound
	}
	if change != nil {
		s.notifyPaymentRequestStatus(ctx, []paymentreq.StatusChange{*change})
	}
	res.Retired = 1
	return res, nil
}

// SetPaymentRequestAccess replaces the list of employees holding the 1C role.
func (s *Syncer) SetPaymentRequestAccess(ctx context.Context, employeeRefs []string, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun, Updated: len(employeeRefs)}
	if dryRun {
		return res, nil
	}
	return res, s.paymentRequests.SetOneCAccess(ctx, employeeRefs, time.Now().UTC())
}

// ---------- employees ----------

// UpsertEmployees applies Сотрудники rows, provisioning accounts as it goes.
//
// Provisioning rules:
//
//   - email present  → credentials generated, must_change_password set,
//     account_state active, welcome mail sent if the switch is on.
//   - email absent    → account_state no_login and no password hash. The
//     person appears in the tree and headcount but cannot sign in and
//     cannot be assigned work. 1C leaves Емейл blank often enough that
//     skipping these would leave visible holes in the org chart.
//   - email arrives later → the no_login row is promoted: credentials
//     generated, mail sent, state flipped to active.
func (s *Syncer) UpsertEmployees(ctx context.Context, rows []wireEmployee, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}
	now := time.Now().UTC()

	for i, row := range rows {
		emp, err := row.normalise()
		if err != nil {
			res.skip(rowLabel(i, row.RefKey) + ": " + err.Error())
			continue
		}

		existing, found, err := s.findUser(ctx, emp)
		if err != nil {
			return res, err
		}

		switch {
		case !found:
			if err := s.createUser(ctx, emp, now, dryRun, &res); err != nil {
				return res, err
			}
		default:
			if err := s.updateUser(ctx, existing, emp, dryRun, &res); err != nil {
				return res, err
			}
		}
	}

	if !dryRun && res.Updated > 0 && s.onPeopleChanged != nil {
		// Detached from the request: 1C's call returns now, and a cancelled
		// request context must not cut the rewrite short.
		go s.onPeopleChanged(context.WithoutCancel(ctx))
	}
	return res, s.after(ctx, dryRun)
}

// findUser resolves identity: 1C ref first, then email. Ref takes
// precedence so a person who changes address updates their existing row
// instead of gaining a second one.
func (s *Syncer) findUser(ctx context.Context, emp employee) (auth.User, bool, error) {
	u, err := s.users.FindByOneCRef(ctx, emp.Ref)
	if err == nil {
		return u, true, nil
	}
	if !errors.Is(err, auth.ErrNotFound) {
		return auth.User{}, false, err
	}
	if emp.Email == "" {
		return auth.User{}, false, nil
	}
	u, err = s.users.FindByEmail(ctx, emp.Email)
	if err == nil {
		return u, true, nil
	}
	if errors.Is(err, auth.ErrNotFound) {
		return auth.User{}, false, nil
	}
	return auth.User{}, false, err
}

func (s *Syncer) createUser(ctx context.Context, emp employee, now time.Time, dryRun bool, res *Result) error {
	res.Created++
	if emp.Email == "" {
		if dryRun {
			return nil
		}
		return s.users.Insert(ctx, auth.User{
			ID:           uuid.NewString(),
			Email:        "",
			Name:         emp.Name,
			LastName:     emp.LastName,
			FirstName:    emp.FirstName,
			MiddleName:   emp.MiddleName,
			OneCRef:      emp.Ref,
			AccountState: auth.AccountNoLogin,
			SystemRole:   auth.SysUser,
			Phone:        emp.Phone,
			Address:      emp.Address,
			BirthDate:    optionalTime(emp.BirthDate),
			CreatedAt:    now,
		})
	}

	if dryRun {
		res.Provision = append(res.Provision, emp.Email)
		return nil
	}

	password, err := auth.GeneratePassword(generatedPasswordLen)
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	u := auth.User{
		ID:                 uuid.NewString(),
		Email:              auth.NormalizeEmail(emp.Email),
		Name:               emp.Name,
		LastName:           emp.LastName,
		FirstName:          emp.FirstName,
		MiddleName:         emp.MiddleName,
		OneCRef:            emp.Ref,
		AccountState:       auth.AccountActive,
		SystemRole:         auth.SysUser,
		PinHash:            hash,
		MustChangePassword: true,
		Phone:              emp.Phone,
		Address:            emp.Address,
		BirthDate:          optionalTime(emp.BirthDate),
		CreatedAt:          now,
	}
	if err := s.users.Insert(ctx, u); err != nil {
		return err
	}
	res.Provision = append(res.Provision, u.Email)
	s.sendWelcome(ctx, u, password, res)
	return nil
}

// claimEmail clears the way for an address 1C moves onto an existing user.
//
// The address is unique in `users`, so a change to one another row holds used
// to fail the whole $set (name included) with E11000 and abort the batch at
// that row. Two cases, decided by emailHolderAction:
//
//   - the holder is what a merge leaves behind (inactive, no 1C link): it is
//     nobody now, so it gives the address up;
//   - the holder is a live account: two people claim one address, which is
//     for an admin to settle (usually a merge). The address change is held
//     back, the rest of the row is applied, and the reason goes to the log.
func (s *Syncer) claimEmail(ctx context.Context, existing auth.User, emp employee, dryRun bool, res *Result) (employee, error) {
	want := auth.NormalizeEmail(emp.Email)
	if want == "" || want == existing.Email {
		return emp, nil
	}
	holder, err := s.users.FindByEmail(ctx, want)
	if errors.Is(err, auth.ErrNotFound) {
		return emp, nil
	}
	if err != nil {
		return emp, err
	}
	if holder.ID == existing.ID {
		return emp, nil
	}
	if emailHolderAction(holder) == releaseEmail {
		if !dryRun {
			if err := s.users.Update(ctx, holder.ID, bson.M{"email": ""}); err != nil {
				return emp, err
			}
		}
		return emp, nil
	}
	res.note("[" + emp.Ref + "]: email " + want + " belongs to another account (" + holder.Name +
		"); kept the current address, applied the rest — merge the two on the user page")
	emp.Email = ""
	return emp, nil
}

type emailHolder int

const (
	keepEmail emailHolder = iota
	releaseEmail
)

// emailHolderAction decides whether the account holding an address 1C wants
// elsewhere may give it up. Any inactive account may: a merge's leftover, or
// someone who left — they cannot sign in, and a rehire gets an address from
// 1C again. A live account keeps it; two live claimants are for an admin.
func emailHolderAction(holder auth.User) emailHolder {
	if holder.AccountState == auth.AccountInactive {
		return releaseEmail
	}
	return keepEmail
}

// userPlan is the decision about an existing user, separated from the write
// so it can be tested without a database. The promotion and reactivation
// rules are the subtlest part of this package; keeping them pure is what
// makes them checkable.
type userPlan struct {
	// Fields is the $set payload, excluding credentials (which the caller
	// generates only when Promote is set).
	Fields bson.M
	// Promote means: 1C has finally supplied an address for someone who
	// had none, so issue credentials and mail them.
	Promote bool
	// NoOp means nothing about this row differs from what we hold.
	NoOp bool
}

// planUser diffs a 1C employee row against the user we already have.
//
// Only non-empty incoming values overwrite: 1C omits fields it doesn't
// track, and treating an absent value as "clear this" would silently wipe
// data an admin entered by hand.
func planUser(existing auth.User, emp employee) userPlan {
	fields := bson.M{}

	if existing.OneCRef != emp.Ref {
		fields["onec_ref"] = emp.Ref
	}
	if emp.Name != "" && emp.Name != existing.Name {
		fields["name"] = emp.Name
	}
	if emp.LastName != "" && emp.LastName != existing.LastName {
		fields["last_name"] = emp.LastName
	}
	if emp.FirstName != "" && emp.FirstName != existing.FirstName {
		fields["first_name"] = emp.FirstName
	}
	if emp.MiddleName != "" && emp.MiddleName != existing.MiddleName {
		fields["middle_name"] = emp.MiddleName
	}
	if emp.Phone != "" && emp.Phone != existing.Phone {
		fields["phone"] = emp.Phone
	}
	if emp.Address != "" && emp.Address != existing.Address {
		fields["address"] = emp.Address
	}
	if !emp.BirthDate.IsZero() && (existing.BirthDate == nil || !existing.BirthDate.Equal(emp.BirthDate)) {
		fields["birth_date"] = emp.BirthDate
	}

	// Promotion: someone stored as no_login now has an address. Credentials
	// are issued by the caller; this only records the intent.
	promote := emp.Email != "" &&
		existing.PinHash == "" &&
		existing.AccountState != auth.AccountActive

	switch {
	case promote:
		fields["email"] = auth.NormalizeEmail(emp.Email)
		fields["account_state"] = auth.AccountActive
	case existing.AccountState == auth.AccountInactive:
		// A person reappearing in 1C is a rehire, or an undone deletion.
		// Reactivate rather than leaving them locked out — but only to a
		// state their credentials support.
		if existing.PinHash != "" {
			fields["account_state"] = auth.AccountActive
		} else {
			fields["account_state"] = auth.AccountNoLogin
		}
	}

	if !promote && emp.Email != "" && auth.NormalizeEmail(emp.Email) != existing.Email {
		// Address changed on an account that already has credentials.
		// The secret is untouched: 1C owns the identity, not the password. The
		// sessions end: they were opened under an address that no longer holds.
		fields["email"] = auth.NormalizeEmail(emp.Email)
		fields["session_version"] = existing.SessionVersion + 1
	}

	return userPlan{Fields: fields, Promote: promote, NoOp: len(fields) == 0 && !promote}
}

// guardIdentity holds back what 1C may not do to an account. 1C is told who
// people are, but the push key and the right to edit an employee aren't worth an
// admin's account: with an address changed, a password reset goes to whoever
// changed it. Returns false when the row must not touch the account at all.
func guardIdentity(existing auth.User, emp employee, res *Result) (employee, bool) {
	// Found by address, but already another person in 1C. Binding it would hand
	// the account to the new ref. Same person recreated in 1C: an admin merges.
	if existing.OneCRef != "" && existing.OneCRef != emp.Ref {
		res.note("[" + emp.Ref + "]: email " + auth.NormalizeEmail(emp.Email) + " belongs to an account linked to another employee (" +
			existing.Name + "); nothing applied — merge the two on the user page")
		return emp, false
	}
	if systemAccount(existing) && emp.Email != "" && auth.NormalizeEmail(emp.Email) != auth.NormalizeEmail(existing.Email) {
		res.note("[" + emp.Ref + "]: " + existing.Name + " is an admin or agent account, its address changes only in OpsCore; kept the current one")
		emp.Email = ""
	}
	return emp, true
}

// systemAccount reports an account with a system role, which 1C doesn't own.
func systemAccount(u auth.User) bool {
	return u.SystemRole == auth.SysAdmin || u.SystemRole == auth.SysAgent
}

func (s *Syncer) updateUser(ctx context.Context, existing auth.User, emp employee, dryRun bool, res *Result) error {
	emp, ok := guardIdentity(existing, emp, res)
	if !ok {
		return nil
	}
	emp, err := s.claimEmail(ctx, existing, emp, dryRun, res)
	if err != nil {
		return err
	}
	plan := planUser(existing, emp)
	if plan.NoOp {
		return nil
	}
	if plan.Promote {
		res.Provision = append(res.Provision, auth.NormalizeEmail(emp.Email))
	}
	if dryRun {
		res.Updated++
		return nil
	}

	var password string
	if plan.Promote {
		pw, err := auth.GeneratePassword(generatedPasswordLen)
		if err != nil {
			return err
		}
		hash, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		password = pw
		plan.Fields["pin_hash"] = hash
		plan.Fields["must_change_password"] = true
	}

	if err := s.users.Update(ctx, existing.ID, plan.Fields); err != nil {
		return err
	}
	res.Updated++

	if newEmail, ok := plan.Fields["email"].(string); ok && !plan.Promote {
		if s.onEmailMoved != nil {
			s.onEmailMoved(ctx, existing.Email, newEmail)
		}
		s.sendEmailChanged(ctx, existing, newEmail)
	}
	if plan.Promote {
		promoted := existing
		promoted.Email = auth.NormalizeEmail(emp.Email)
		if promoted.Name == "" {
			promoted.Name = emp.Name
		}
		s.sendWelcome(ctx, promoted, password, res)
	}
	return nil
}

// DeleteEmployee deactivates a person and retires their positions.
func (s *Syncer) DeleteEmployee(ctx context.Context, ref string, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}

	u, err := s.users.FindByOneCRef(ctx, ref)
	if err != nil {
		return res, err
	}
	if systemAccount(u) {
		// The positions go, the account stays: only an admin ends an admin.
		res.note("[" + ref + "]: " + u.Name + " is an admin or agent account, it stays active; deactivate it in OpsCore if meant")
		if dryRun {
			return res, nil
		}
		if _, err := s.org.RetireAssignmentsForEmployee(ctx, ref); err != nil {
			return res, err
		}
		if err := s.dropPaymentAccess(ctx, u, false); err != nil {
			return res, err
		}
		slog.Warn("onecsync.system_account_delete_held", "ref", ref, "email", u.Email)
		return res, s.after(ctx, dryRun)
	}
	if dryRun {
		res.Retired = 1
		return res, nil
	}
	// Revoked as well as blocked: a person rehired later must not find a token
	// from before they left working again.
	if err := s.users.UpdateAndRevoke(ctx, u.ID, bson.M{"account_state": auth.AccountInactive}); err != nil {
		return res, err
	}
	if _, err := s.org.RetireAssignmentsForEmployee(ctx, ref); err != nil {
		return res, err
	}
	if err := s.dropPaymentAccess(ctx, u, true); err != nil {
		return res, err
	}
	res.Retired = 1
	slog.Info("onecsync.employee_deactivated", "ref", ref, "email", u.Email)
	return res, s.after(ctx, dryRun)
}

// dropPaymentAccess ends the access to payment requests of someone 1C removed, so
// that a rehire starts from nothing. The 1C role always goes. An admin's grants go
// too, unless the account stays (grants false): only an admin ends an admin.
func (s *Syncer) dropPaymentAccess(ctx context.Context, u auth.User, grants bool) error {
	if s.paymentRequests == nil {
		return nil
	}
	now := time.Now().UTC()
	if err := s.paymentRequests.RemoveOneCAccess(ctx, u.OneCRef, now); err != nil {
		return err
	}
	if !grants || (!u.PaymentRequestsGrant && !u.PaymentRequestsViewAll) {
		return nil
	}
	off := false
	if err := s.paymentRequests.RecordAccessChange(ctx, paymentreq.AccessChange{
		At: now, Actor: paymentreq.ActorOneC, UserID: u.ID, UserEmail: u.Email, Granted: &off, ViewAll: &off,
	}); err != nil {
		return err
	}
	return s.users.Update(ctx, u.ID, bson.M{
		"payment_requests_grant":    false,
		"payment_requests_view_all": false,
		"payment_requests_grant_by": paymentreq.ActorOneC,
		"payment_requests_grant_at": now,
	})
}

// ---------- shared ----------

// welcomeMailTimeout bounds one detached send. Generous — Brevo's own client
// timeout is 10s — but finite so a hung provider can't leak goroutines.
const welcomeMailTimeout = 30 * time.Second

// sendWelcome hands credentials to the mailer, honouring the runtime switch.
//
// Dispatched in its own goroutine on a detached context, for two reasons.
// A provider round-trip per recipient would otherwise dominate the request:
// a 40-person backfill with mail on could spend half a minute in HTTP calls
// and trip the server's 30s timeout, leaving the import half-applied. And the
// context must be detached because the request's own context is cancelled the
// moment the handler returns, which would abort every in-flight send.
//
// The same best-effort pattern the Telegram mention push already uses.
// Failures are logged, never returned: the account exists either way and an
// admin can reset the password from the UI, so a mail outage must not fail an
// import and leave 1C retrying a write that already landed.
//
// Res.Mailed therefore counts messages *handed to the mailer*, not delivered
// — which was always the case, since provider-side delivery is async.
func (s *Syncer) sendWelcome(ctx context.Context, u auth.User, password string, res *Result) {
	if u.Email == "" || password == "" {
		return
	}
	if s.settings != nil && !s.settings.WelcomeMailEnabled() {
		slog.Info("onecsync.welcome_mail_suppressed", "email", u.Email)
		return
	}
	name := u.Name
	if name == "" {
		name = u.Email
	}
	res.Mailed++

	// WithoutCancel keeps request-scoped values (request id, for log
	// correlation) while shedding the cancellation that ends with the
	// response.
	sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), welcomeMailTimeout)
	go func() {
		defer cancel()
		err := s.mail.SendTemplate(sendCtx, "welcome",
			[]mailer.Recipient{{Email: u.Email, Name: name}},
			map[string]any{
				"Name":     name,
				"Email":    u.Email,
				"Password": password,
				"LoginURL": s.loginURL,
			},
			"welcome", "onec")
		if err != nil {
			slog.Error("onecsync.welcome_mail_failed", "email", u.Email, "err", err)
		}
	}()
}

// sendEmailChanged tells the old address the login moved. It is the owner's only
// chance to notice a change they didn't ask for, so unlike the welcome mail no
// switch silences it. A failure is logged: the sync has already happened.
func (s *Syncer) sendEmailChanged(ctx context.Context, u auth.User, newEmail string) {
	if !s.mail.Enabled() || u.Email == "" {
		return
	}
	name := u.Name
	if name == "" {
		name = u.Email
	}
	sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), welcomeMailTimeout)
	go func() {
		defer cancel()
		err := s.mail.SendTemplate(sendCtx, "email-changed",
			[]mailer.Recipient{{Email: u.Email, Name: name}},
			map[string]any{"Name": name, "OldEmail": u.Email, "NewEmail": newEmail},
			"email-changed", "onec")
		if err != nil {
			slog.Error("onecsync.email_changed_mail_failed", "email", u.Email, "err", err)
		}
	}()
}

// after refreshes the cached tree so the next read reflects this write.
// A refresh failure is logged rather than returned — the write itself
// succeeded, and the background ticker will pick the change up regardless.
func (s *Syncer) after(ctx context.Context, dryRun bool) error {
	if dryRun || s.resolver == nil {
		return nil
	}
	if err := s.resolver.Refresh(ctx); err != nil {
		slog.Error("onecsync.tree_refresh_failed", "err", err)
	}
	return nil
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// rowLabel identifies a bad row by position and ref, since a systematic
// mapping error otherwise produces 500 indistinguishable messages.
func rowLabel(i int, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = "(no ref)"
	}
	return "row " + itoa(i+1) + " [" + ref + "]"
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}
