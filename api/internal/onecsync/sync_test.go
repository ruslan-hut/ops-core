package onecsync

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

func TestPlanUserNoOpWhenNothingChanged(t *testing.T) {
	existing := auth.User{
		ID: "u1", Email: "olena@example.com", Name: "Тимченко Олена",
		OneCRef: "ref-1", PinHash: "hash", AccountState: auth.AccountActive,
	}
	emp := employee{Ref: "ref-1", Name: "Тимченко Олена", Email: "olena@example.com"}

	plan := planUser(existing, emp)
	if !plan.NoOp {
		t.Fatalf("want NoOp, got fields %v (promote=%v) — a re-push of unchanged data must not write", plan.Fields, plan.Promote)
	}
}

func TestPlanUserPromotesNoLoginOnEmailArrival(t *testing.T) {
	existing := auth.User{
		ID: "u1", Email: "", Name: "Тимченко",
		OneCRef: "ref-1", AccountState: auth.AccountNoLogin,
	}
	emp := employee{Ref: "ref-1", Name: "Тимченко", Email: "Olena@Example.com"}

	plan := planUser(existing, emp)
	if !plan.Promote {
		t.Fatal("a no_login row gaining an email must be promoted")
	}
	if got := plan.Fields["email"]; got != "olena@example.com" {
		t.Fatalf("email = %v, want lowercased", got)
	}
	if got := plan.Fields["account_state"]; got != auth.AccountActive {
		t.Fatalf("account_state = %v, want active", got)
	}
	// Credentials are the caller's job — planUser must not invent them.
	if _, ok := plan.Fields["pin_hash"]; ok {
		t.Fatal("planUser must not set pin_hash; the caller generates credentials")
	}
}

func TestPlanUserDoesNotRepromoteActiveAccount(t *testing.T) {
	existing := auth.User{
		ID: "u1", Email: "olena@example.com", Name: "Олена",
		OneCRef: "ref-1", PinHash: "hash", AccountState: auth.AccountActive,
	}
	// Same person, new address. Must NOT regenerate a password or re-mail:
	// 1C owns the identity, not the secret.
	emp := employee{Ref: "ref-1", Name: "Олена", Email: "o.tymchenko@example.com"}

	plan := planUser(existing, emp)
	if plan.Promote {
		t.Fatal("an account that already has credentials must never be re-promoted")
	}
	if got := plan.Fields["email"]; got != "o.tymchenko@example.com" {
		t.Fatalf("email = %v, want the new address", got)
	}
	if _, ok := plan.Fields["must_change_password"]; ok {
		t.Fatal("changing an address must not force a password change")
	}
}

func TestPlanUserReactivation(t *testing.T) {
	tests := []struct {
		name      string
		existing  auth.User
		emp       employee
		wantState any
		wantPromo bool
	}{
		{
			name: "rehire with credentials returns to active",
			existing: auth.User{
				OneCRef: "ref-1", Email: "olena@example.com",
				PinHash: "hash", AccountState: auth.AccountInactive,
			},
			emp:       employee{Ref: "ref-1", Email: "olena@example.com"},
			wantState: auth.AccountActive,
			wantPromo: false,
		},
		{
			name: "rehire without credentials and without email stays no_login",
			existing: auth.User{
				OneCRef: "ref-1", AccountState: auth.AccountInactive,
			},
			emp:       employee{Ref: "ref-1"},
			wantState: auth.AccountNoLogin,
			wantPromo: false,
		},
		{
			name: "rehire without credentials but with email is promoted",
			existing: auth.User{
				OneCRef: "ref-1", AccountState: auth.AccountInactive,
			},
			emp:       employee{Ref: "ref-1", Email: "olena@example.com"},
			wantState: auth.AccountActive,
			wantPromo: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			plan := planUser(tc.existing, tc.emp)
			if plan.Promote != tc.wantPromo {
				t.Fatalf("Promote = %v, want %v", plan.Promote, tc.wantPromo)
			}
			if got := plan.Fields["account_state"]; got != tc.wantState {
				t.Fatalf("account_state = %v, want %v", got, tc.wantState)
			}
		})
	}
}

func TestPlanUserOnlyOverwritesWithNonEmptyValues(t *testing.T) {
	birth := time.Date(1990, 5, 20, 0, 0, 0, 0, time.UTC)
	existing := auth.User{
		OneCRef: "ref-1", Email: "olena@example.com", Name: "Тимченко Олена",
		Phone: "+380501112233", Address: "Kyiv", BirthDate: &birth,
		PinHash: "hash", AccountState: auth.AccountActive,
	}
	// 1C omits most columns on a partial push. Absent must mean "unknown",
	// never "clear the value an admin typed in".
	emp := employee{Ref: "ref-1", Email: "olena@example.com"}

	plan := planUser(existing, emp)
	for _, key := range []string{"name", "phone", "address", "birth_date"} {
		if _, ok := plan.Fields[key]; ok {
			t.Fatalf("%s was overwritten from an empty 1C value — absent must mean unknown", key)
		}
	}
	if !plan.NoOp {
		t.Fatalf("want NoOp, got %v", plan.Fields)
	}
}

func TestPlanUserBackfillsOneCRefOnEmailMatch(t *testing.T) {
	// A user created by hand before the integration: matched by email, so
	// the ref has to be written or every later push re-matches by email.
	existing := auth.User{
		ID: "u1", Email: "olena@example.com", Name: "Олена",
		PinHash: "hash", AccountState: auth.AccountActive,
	}
	emp := employee{Ref: "ref-1", Name: "Олена", Email: "olena@example.com"}

	plan := planUser(existing, emp)
	if got := plan.Fields["onec_ref"]; got != "ref-1" {
		t.Fatalf("onec_ref = %v, want it backfilled so later pushes match by ref", got)
	}
}

func TestPlanUserUpdatesChangedHRFields(t *testing.T) {
	existing := auth.User{
		OneCRef: "ref-1", Email: "olena@example.com", Name: "Тимченко",
		Phone: "+380500000000", PinHash: "hash", AccountState: auth.AccountActive,
	}
	birth := time.Date(1990, 5, 20, 0, 0, 0, 0, time.UTC)
	emp := employee{
		Ref: "ref-1", Email: "olena@example.com",
		Name: "Тимченко Олена Іванівна", Phone: "+380501112233",
		Address: "Kyiv", BirthDate: birth,
	}

	plan := planUser(existing, emp)
	if plan.NoOp {
		t.Fatal("changed fields must produce a write")
	}
	if got := plan.Fields["name"]; got != "Тимченко Олена Іванівна" {
		t.Fatalf("name = %v", got)
	}
	if got := plan.Fields["phone"]; got != "+380501112233" {
		t.Fatalf("phone = %v", got)
	}
	if got := plan.Fields["address"]; got != "Kyiv" {
		t.Fatalf("address = %v", got)
	}
	if got := plan.Fields["birth_date"]; got != birth {
		t.Fatalf("birth_date = %v", got)
	}
}

func TestResultSkipReasonsAreCapped(t *testing.T) {
	var res Result
	for i := 0; i < 200; i++ {
		res.skip("row is bad")
	}
	if res.Skipped != 200 {
		t.Fatalf("Skipped = %d, want every skip counted", res.Skipped)
	}
	// A systematic mapping error must not return a response bigger than the
	// request that caused it.
	if len(res.Reasons) > 50 {
		t.Fatalf("len(Reasons) = %d, want capped at 50", len(res.Reasons))
	}
}

// An inactive account — a merge's leftover or someone who left — gives up an
// address 1C moves elsewhere; a live account never does.
func TestEmailHolderAction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		holder auth.User
		want   emailHolder
	}{
		{"merge leftover", auth.User{AccountState: auth.AccountInactive}, releaseEmail},
		{"departed employee", auth.User{AccountState: auth.AccountInactive, OneCRef: "ref"}, releaseEmail},
		{"live hand-made account", auth.User{AccountState: auth.AccountActive}, keepEmail},
		{"live account, empty state", auth.User{}, keepEmail},
		{"live 1C account", auth.User{OneCRef: "ref"}, keepEmail},
	} {
		if got := emailHolderAction(tc.holder); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A changed address ends the sessions; an unchanged one leaves them alone.
func TestPlanUserEmailChangeRevokesSessions(t *testing.T) {
	existing := auth.User{Email: "old@x", PinHash: "h", AccountState: auth.AccountActive, OneCRef: "R", SessionVersion: 2}
	plan := planUser(existing, employee{Ref: "R", Email: "new@x"})
	if plan.Fields["email"] != "new@x" || plan.Fields["session_version"] != 3 {
		t.Errorf("email change: %v", plan.Fields)
	}
	plan = planUser(existing, employee{Ref: "R", Email: "OLD@x"})
	if _, ok := plan.Fields["session_version"]; ok {
		t.Errorf("same address revoked sessions: %v", plan.Fields)
	}
}

// What 1C may not do to an account, whoever holds its key.
func TestGuardIdentity(t *testing.T) {
	admin := auth.User{Email: "root@x", Name: "Root", OneCRef: "R", PinHash: "h", SystemRole: auth.SysAdmin}
	agent := auth.User{Email: "bot@x", Name: "Bot", PinHash: "h", SystemRole: auth.SysAgent}
	person := auth.User{Email: "a@x", Name: "A", OneCRef: "R", PinHash: "h", SystemRole: auth.SysUser}
	cases := []struct {
		name      string
		user      auth.User
		emp       employee
		apply     bool
		wantEmail string
		noted     bool
	}{
		{"admin's address held", admin, employee{Ref: "R", Email: "evil@x", Name: "N"}, true, "", true},
		{"admin's own address passes", admin, employee{Ref: "R", Email: "ROOT@x"}, true, "ROOT@x", false},
		{"agent's address held", agent, employee{Ref: "R2", Email: "evil@x"}, true, "", true},
		{"admin bound to another ref", admin, employee{Ref: "EVIL", Email: "root@x"}, false, "root@x", true},
		{"person's address passes", person, employee{Ref: "R", Email: "new@x"}, true, "new@x", false},
		{"person bound to another ref", person, employee{Ref: "EVIL", Email: "a@x"}, false, "a@x", true},
		{"person without a ref links", auth.User{Email: "a@x", SystemRole: auth.SysUser}, employee{Ref: "R", Email: "a@x"}, true, "a@x", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := &Result{}
			emp, apply := guardIdentity(c.user, c.emp, res)
			if apply != c.apply || emp.Email != c.wantEmail {
				t.Errorf("apply=%v email=%q, want %v %q", apply, emp.Email, c.apply, c.wantEmail)
			}
			if (len(res.Reasons) > 0) != c.noted {
				t.Errorf("notes %v, want noted=%v", res.Reasons, c.noted)
			}
		})
	}
	// With the address held, planUser changes neither it nor the sessions.
	emp, _ := guardIdentity(admin, employee{Ref: "R", Email: "evil@x"}, &Result{})
	plan := planUser(admin, emp)
	if _, ok := plan.Fields["email"]; ok {
		t.Errorf("admin's address planned: %v", plan.Fields)
	}
}
