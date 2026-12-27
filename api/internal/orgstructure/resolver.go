package orgstructure

import (
	"context"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Employee links an OpsCore account to the identity 1C knows it by.
type Employee struct {
	Ref      string
	Email    string
	Inactive bool // has left; see Input.InactiveRefs
}

// EmployeeRefsFunc yields every user OpsCore has a 1C link for. Injected
// rather than imported so this package doesn't depend on `auth` (which depends
// on httpx, which nothing here should pull in).
type EmployeeRefsFunc func(ctx context.Context) ([]Employee, error)

// RefreshInterval is the background rebuild cadence. Writes refresh
// synchronously, so this only covers drift from changes we didn't make —
// a direct mongosh edit, or a multi-process deployment later on.
const RefreshInterval = 5 * time.Minute

// Resolver owns the cached Tree.
//
// Readers get the current snapshot through Tree(), which is a single
// atomic load — no lock, no DB round-trip, and never a partially built
// tree, because a rebuild swaps a fully constructed value in one step.
type Resolver struct {
	repo *Repo
	refs EmployeeRefsFunc

	tree atomic.Pointer[Tree]
	// byEmail maps a lower-cased address to its 1C ref. Kept on the resolver
	// rather than inside Tree because it's OpsCore's own account data, not
	// part of the structure 1C owns — Tree stays keyed purely by Ref_Key.
	byEmail atomic.Pointer[map[string]string]
	// byRef is the same index the other way round, so a tree answer (which is
	// always a ref) can be turned back into an address for notification
	// fan-out. Built in the same pass and published in the same swap, so the
	// two can never disagree about who someone is.
	byRef   atomic.Pointer[map[string]string]
	builtAt atomic.Int64 // unix nanos

	// rebuild serialises builders so a burst of writes doesn't run N
	// identical rebuilds concurrently. It guards the build, not the read.
	rebuild sync.Mutex

	// lastFingerprint dedupes problem logging. Problems are logged when
	// the *set* changes rather than on every build — otherwise the
	// five-minute timer would reprint the same warnings forever and the
	// signal would be worthless.
	fingerprintMu   sync.Mutex
	lastFingerprint string
}

func NewResolver(repo *Repo, refs EmployeeRefsFunc) *Resolver {
	r := &Resolver{repo: repo, refs: refs}
	// Publish an empty tree immediately so Tree() is never nil, even if
	// the first Refresh fails or hasn't run yet. An empty tree grants
	// nobody any scope, which is the correct fail-closed default.
	r.tree.Store(Build(Input{}))
	empty := map[string]string{}
	r.byEmail.Store(&empty)
	emptyRefs := map[string]string{}
	r.byRef.Store(&emptyRefs)
	return r
}

// Tree returns the current snapshot. Never nil.
func (r *Resolver) Tree() *Tree { return r.tree.Load() }

// Roots returns the top-level unit ids. Whoever heads one has the whole
// company in scope.
func (r *Resolver) Roots() []string { return r.Tree().Roots() }

// Populated reports whether any structure has been pushed yet. Consumers use
// it to avoid scoping reads by a tree that doesn't exist — before the first 1C
// sync there is nothing to scope by, and a strict empty result would be wrong
// rather than safe.
func (r *Resolver) Populated() bool { return r.Tree().Size() > 0 }

// CoversUnit reports whether the person's chief scope includes the given unit.
//
// The User-record equivalent of auth.InScope, for the paths that work from
// stored rows rather than from a token — notification fan-out, digests,
// dashboards. Keeping both on the same tree is what stops the two from
// drifting the way the old duplicate zone checks did.
func (r *Resolver) CoversUnit(onecRef, unitID string) bool {
	if onecRef == "" || unitID == "" {
		return false
	}
	return slices.Contains(r.Tree().ScopeOf(onecRef), unitID)
}

// LeadsUnit reports whether the person manages the unit's work as a team lead —
// the User-record equivalent of auth.InLead.
func (r *Resolver) LeadsUnit(onecRef, unitID string) bool {
	if onecRef == "" || unitID == "" {
		return false
	}
	return slices.Contains(r.Tree().LeadScopeOf(onecRef), unitID)
}

// ManagesWorkOf reports whether the doer is on the manager's team: in a unit
// the manager heads or leads, or — for a team lead — anywhere in their
// department. The stored-row twin of auth.InTeam || auth.ManagesUnit, addressed
// by email for the paths with no token (tasks.WorkOverseer). False when either
// isn't in the tree.
func (r *Resolver) ManagesWorkOf(managerEmail, doerEmail string) bool {
	ref := r.RefForEmail(managerEmail)
	unit := r.UnitOfEmail(doerEmail)
	if ref == "" || unit == "" {
		return false
	}
	t := r.Tree()
	if slices.Contains(t.ScopeOf(ref), unit) || slices.Contains(t.LeadScopeOf(ref), unit) {
		return true
	}
	dept := t.DepartmentOfPerson(ref)
	return len(t.LedBy(ref)) > 0 && dept != "" && t.DepartmentOf(unit) == dept
}

// DepartmentFor returns the department of the person's primary post: the
// top-level unit their unit sits under. Empty outside the tree.
func (r *Resolver) DepartmentFor(onecRef string) string {
	return r.Tree().DepartmentOfPerson(onecRef)
}

// UnitFor returns the unit containing the person's position.
func (r *Resolver) UnitFor(onecRef string) string { return r.Tree().UnitOf(onecRef) }

// ContainerOf returns the unit that work aimed at this node belongs to — a
// position's department, or the node itself. See Tree.ContainerOf.
func (r *Resolver) ContainerOf(unitID string) string { return r.Tree().ContainerOf(unitID) }

// ChiefRefFor returns the employee accountable for this person — see
// Tree.ChiefOf. Empty means nobody in the tree is, which callers must treat as
// "no approver" rather than falling open.
func (r *Resolver) ChiefRefFor(onecRef string) string { return r.Tree().ChiefOf(onecRef) }

// ChiefOfEmail returns the address of the person this one answers to (ChiefRefFor).
// Empty when nobody is, or when they have no OpsCore account.
func (r *Resolver) ChiefOfEmail(email string) string {
	return r.EmailForRef(r.ChiefRefFor(r.RefForEmail(email)))
}

// TeamLeadOfEmail returns the address of the team lead over this person
// (Tree.TeamLeadOf). Empty when there is none, or when they have no OpsCore
// account.
func (r *Resolver) TeamLeadOfEmail(email string) string {
	return r.EmailForRef(r.Tree().TeamLeadOf(r.RefForEmail(email)))
}

// HeadsAnyUnit reports whether the person runs anything at all.
func (r *Resolver) HeadsAnyUnit(onecRef string) bool {
	return onecRef != "" && len(r.Tree().HeadedBy(onecRef)) > 0
}

// HeadedUnits lists the units the person heads directly (1C `Руководитель`),
// not their subtrees — what the admin's access panel names as the source.
func (r *Resolver) HeadedUnits(onecRef string) []string {
	if onecRef == "" {
		return nil
	}
	return r.Tree().HeadedBy(onecRef)
}

// LedUnits lists the units the person leads directly as a team lead (1C
// `Тимлид`), not their subtrees.
func (r *Resolver) LedUnits(onecRef string) []string {
	if onecRef == "" {
		return nil
	}
	return r.Tree().LedBy(onecRef)
}

// RefForEmail resolves an OpsCore address to the 1C identity behind it.
// Comparison is case-insensitive; empty when the person has no 1C link.
func (r *Resolver) RefForEmail(email string) string {
	m := r.byEmail.Load()
	if m == nil {
		return ""
	}
	return (*m)[strings.ToLower(strings.TrimSpace(email))]
}

// EmailForRef resolves a 1C identity back to the OpsCore address behind it.
// Empty when the person has no account, which callers must treat as
// "unreachable" rather than skipping the check that produced the ref.
func (r *Resolver) EmailForRef(ref string) string {
	m := r.byRef.Load()
	if m == nil {
		return ""
	}
	return (*m)[ref]
}

// ChiefEmailForUnit returns the address of whoever is accountable for a unit —
// its own head, or the nearest one above it. Empty for an unrouted unit, for a
// headless chain, or for a head with no OpsCore account.
//
// This is the notification counterpart of auth.InScope: the same person the
// permission layer would let manage the work is the one told about it.
func (r *Resolver) ChiefEmailForUnit(unitID string) string {
	if unitID == "" {
		return ""
	}
	return r.EmailForRef(r.Tree().HeadOf(unitID))
}

// UnitOfEmail resolves an address straight to the unit containing that
// person's position. Empty when they have no 1C link or no assignment —
// callers treat that as "unrouted" rather than guessing.
func (r *Resolver) UnitOfEmail(email string) string {
	ref := r.RefForEmail(email)
	if ref == "" {
		return ""
	}
	return r.Tree().UnitOf(ref)
}

// HeadedUnitOfEmail returns the unit this person heads — the one their own
// post sits in when they head it, else the first they head. Empty for someone
// who heads nothing. It is where work handed to a chief lands (see
// tasks.Assignable and the task hand-off).
func (r *Resolver) HeadedUnitOfEmail(email string) string {
	ref := r.RefForEmail(email)
	if ref == "" {
		return ""
	}
	t := r.Tree()
	headed := t.HeadedBy(ref)
	if len(headed) == 0 {
		return ""
	}
	own := t.UnitOf(ref)
	for _, u := range headed {
		if u == own {
			return u
		}
	}
	return headed[0]
}

// UnitsNamed lists the units whose name contains term, case-insensitively —
// inactive ones too, since old work stays filed under them.
func (r *Resolver) UnitsNamed(term string) []string {
	term = strings.ToLower(strings.TrimSpace(term))
	if term == "" {
		return nil
	}
	var out []string
	for _, u := range r.Tree().Units() {
		if strings.Contains(strings.ToLower(u.Name), term) {
			out = append(out, u.ID)
		}
	}
	return out
}

// HasUnit reports whether the unit exists in the current snapshot.
func (r *Resolver) HasUnit(unitID string) bool {
	_, ok := r.Tree().Lookup(unitID)
	return unitID != "" && ok
}

// Note there is deliberately no ScopeFor method returning auth.OrgScope here.
// This package must not import `auth`: `auth` is the consumer of the tree, and
// the adapter that bridges the two lives in cmd/api alongside the other
// adapters. Tree.UnitOf and Tree.ScopeOf are all it needs.

// BuiltAt reports when the current snapshot was built. Zero if only the
// empty bootstrap tree has ever been published.
func (r *Resolver) BuiltAt() time.Time {
	ns := r.builtAt.Load()
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, ns).UTC()
}

// Refresh rebuilds from Mongo and publishes the result. Called after every
// ingest write and by the background ticker.
//
// On error the previous snapshot stays published — a failed reload must not
// blank out everyone's permissions.
func (r *Resolver) Refresh(ctx context.Context) error {
	r.rebuild.Lock()
	defer r.rebuild.Unlock()

	var people []Employee
	if r.refs != nil {
		var err error
		people, err = r.refs(ctx)
		if err != nil {
			// The employee list only drives problem reporting and the email
			// index, so a failure here degrades those rather than the tree.
			slog.Warn("orgtree.employee_refs_failed", "err", err)
			people = nil
		}
	}

	refs := make([]string, 0, len(people))
	var inactive []string
	emails := make(map[string]string, len(people))
	addrs := make(map[string]string, len(people))
	for _, p := range people {
		if p.Ref == "" {
			continue
		}
		refs = append(refs, p.Ref)
		if p.Inactive {
			inactive = append(inactive, p.Ref)
		}
		if p.Email != "" {
			emails[strings.ToLower(strings.TrimSpace(p.Email))] = p.Ref
			addrs[p.Ref] = strings.TrimSpace(p.Email)
		}
	}

	in, err := r.repo.Load(ctx, refs)
	if err != nil {
		return err
	}
	in.InactiveRefs = inactive

	tree := Build(in)
	r.tree.Store(tree)
	r.byEmail.Store(&emails)
	r.byRef.Store(&addrs)
	r.builtAt.Store(time.Now().UTC().UnixNano())
	r.logProblems(tree)
	return nil
}

// Run drives periodic refreshes until ctx is cancelled. Start it once at
// boot in a goroutine.
func (r *Resolver) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = RefreshInterval
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := r.Refresh(ctx); err != nil {
				slog.Error("orgtree.refresh_failed", "err", err)
			}
		}
	}
}

// logProblems emits one warn line per problem kind, with the offending
// refs, so a broken push is visible in the log without anyone opening the
// admin screen. Silent when the problem set is unchanged since the last
// build, and emits a single "cleared" line when the last problem goes away.
func (r *Resolver) logProblems(t *Tree) {
	problems := t.Problems()

	byKind := map[ProblemKind][]string{}
	for _, p := range problems {
		byKind[p.Kind] = append(byKind[p.Kind], p.Ref)
	}
	fp := fingerprint(byKind)

	r.fingerprintMu.Lock()
	unchanged := fp == r.lastFingerprint
	previous := r.lastFingerprint
	r.lastFingerprint = fp
	r.fingerprintMu.Unlock()

	if unchanged {
		return
	}
	if len(problems) == 0 {
		if previous != "" {
			slog.Info("orgtree.problems_cleared", "units", t.Size())
		}
		return
	}

	kinds := make([]ProblemKind, 0, len(byKind))
	for k := range byKind {
		kinds = append(kinds, k)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })

	for _, k := range kinds {
		refs := byKind[k]
		sort.Strings(refs)
		slog.Warn("orgtree."+string(k),
			"count", len(refs),
			"refs", strings.Join(refs, ","),
		)
	}
}

func fingerprint(byKind map[ProblemKind][]string) string {
	if len(byKind) == 0 {
		return ""
	}
	kinds := make([]string, 0, len(byKind))
	for k := range byKind {
		kinds = append(kinds, string(k))
	}
	sort.Strings(kinds)

	var b strings.Builder
	for _, k := range kinds {
		refs := append([]string(nil), byKind[ProblemKind(k)]...)
		sort.Strings(refs)
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(strconv.Itoa(len(refs)))
		b.WriteByte(':')
		b.WriteString(strings.Join(refs, ","))
		b.WriteByte(';')
	}
	return b.String()
}
