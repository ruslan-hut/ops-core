package sections

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// store is what the service needs from Repo; tests fake it.
type store interface {
	All(ctx context.Context) ([]Rule, error)
	Put(ctx context.Context, rule Rule) error
	Record(ctx context.Context, c Change) error
	Changes(ctx context.Context, section string, limit int64) ([]Change, error)
}

// ClosureFunc flattens org units into themselves plus everything beneath them
// (orgstructure.Tree.Closure on the current tree).
type ClosureFunc func(unitIDs ...string) []string

// Service answers "may this caller open that section". Rules are few and
// small, so they live in memory: a change applies to the next request, not
// after the access token is re-issued. Membership of a unit is read from the
// caller's token (UnitID), so a move in the org structure arrives with the
// next token, like every other org-derived right.
type Service struct {
	store   store
	closure ClosureFunc

	mu    sync.RWMutex
	rules map[string]Rule
	// writeMu serialises Set, so two admins saving at once cannot leave the
	// memory and the database holding different rules.
	writeMu sync.Mutex
}

// NewService wires the service. Call Load before serving.
func NewService(s store, closure ClosureFunc) *Service {
	return &Service{store: s, closure: closure, rules: map[string]Rule{}}
}

// Load reads every stored rule into memory.
func (s *Service) Load(ctx context.Context) error {
	all, err := s.store.All(ctx)
	if err != nil {
		return err
	}
	m := make(map[string]Rule, len(all))
	for _, r := range all {
		m[r.Key] = r
	}
	s.mu.Lock()
	s.rules = m
	s.mu.Unlock()
	return nil
}

// Rule returns the stored rule of a section (empty when none was set).
func (s *Service) Rule(key string) Rule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.rules[key]
	if !ok {
		return Rule{Key: key, UnitIDs: []string{}, UserIDs: []string{}}
	}
	return r
}

// Via says how a caller comes to open a section.
type Via string

// The ways in, in the order Grant checks them.
const (
	ViaNone   Via = ""
	ViaRole   Via = "role"   // a system admin in an AdminsIn section
	ViaPerson Via = "person" // named in the rule
	ViaUnit   Via = "unit"   // placed in one of the rule's units or beneath it
)

// Grant reports how the caller may open the section, and for ViaUnit which of
// the rule's units lets them in. A system admin gets no pass unless the section
// is AdminsIn: otherwise the rule has to name them. A section managed by its
// module is never granted here — the module answers for it.
func (s *Service) Grant(c *httpx.Claims, key string) (Via, string) {
	if c == nil {
		return ViaNone, ""
	}
	sec, ok := Lookup(key)
	if !ok || sec.ManagedByModule {
		return ViaNone, ""
	}
	if sec.AdminsIn && auth.IsSystemAdmin(c) {
		return ViaRole, ""
	}
	r := s.Rule(key)
	if c.UserID != "" && slices.Contains(r.UserIDs, c.UserID) {
		return ViaPerson, ""
	}
	if c.UnitID == "" || s.closure == nil {
		return ViaNone, ""
	}
	for _, unit := range r.UnitIDs {
		if slices.Contains(s.closure(unit), c.UnitID) {
			return ViaUnit, unit
		}
	}
	return ViaNone, ""
}

// Allowed reports whether the caller may open the section (see Grant).
func (s *Service) Allowed(c *httpx.Claims, key string) bool {
	via, _ := s.Grant(c, key)
	return via != ViaNone
}

// Mine lists the registry sections the caller may open, in registry order.
// Module-managed sections are left to their modules.
func (s *Service) Mine(c *httpx.Claims) []string {
	out := []string{}
	for _, sec := range Registry {
		if s.Allowed(c, sec.Key) {
			out = append(out, sec.Key)
		}
	}
	return out
}

// Set replaces a section's rule, journals what changed and applies it at once.
// Ids are trimmed and de-duplicated; validating that they exist is the
// caller's job (the handler checks the org tree and the users).
func (s *Service) Set(ctx context.Context, key string, unitIDs, userIDs []string, actor string) (Rule, error) {
	sec, ok := Lookup(key)
	if !ok {
		return Rule{}, ErrUnknownSection
	}
	if sec.ManagedByModule {
		return Rule{}, ErrManagedByModule
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	old := s.Rule(key)
	next := Rule{
		Key: key, UnitIDs: clean(unitIDs), UserIDs: clean(userIDs),
		UpdatedAt: time.Now().UTC(), UpdatedBy: actor,
	}
	change := Change{
		At: next.UpdatedAt, Actor: actor, Section: key,
		AddedUnits: minus(next.UnitIDs, old.UnitIDs), RemovedUnits: minus(old.UnitIDs, next.UnitIDs),
		AddedUsers: minus(next.UserIDs, old.UserIDs), RemovedUsers: minus(old.UserIDs, next.UserIDs),
	}
	if change.Empty() {
		return old, nil
	}
	if err := s.store.Put(ctx, next); err != nil {
		return Rule{}, err
	}
	s.mu.Lock()
	s.rules[key] = next
	s.mu.Unlock()
	// The rule is in force; a lost journal row must not undo it.
	_ = s.store.Record(ctx, change)
	return next, nil
}

// SetPerson names one person in a section's rule (on) or takes them out of it,
// leaving the rest of the rule as it is — the switch on a person's access
// panel. Read and write happen under the same lock as Set, so two admins
// switching two people at once cannot drop one of the changes. Journaled like
// Set; a switch that changes nothing writes nothing.
func (s *Service) SetPerson(ctx context.Context, key, userID string, on bool, actor string) (Rule, error) {
	sec, ok := Lookup(key)
	if !ok {
		return Rule{}, ErrUnknownSection
	}
	if sec.ManagedByModule {
		return Rule{}, ErrManagedByModule
	}
	userID = strings.TrimSpace(userID)
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	old := s.Rule(key)
	has := slices.Contains(old.UserIDs, userID)
	if userID == "" || has == on {
		return old, nil
	}
	users := slices.Clone(old.UserIDs)
	change := Change{Actor: actor, Section: key}
	if on {
		users = append(users, userID)
		change.AddedUsers = []string{userID}
	} else {
		users = slices.DeleteFunc(users, func(id string) bool { return id == userID })
		change.RemovedUsers = []string{userID}
	}
	next := Rule{
		Key: key, UnitIDs: slices.Clone(old.UnitIDs), UserIDs: users,
		UpdatedAt: time.Now().UTC(), UpdatedBy: actor,
	}
	if next.UnitIDs == nil {
		next.UnitIDs = []string{}
	}
	change.At = next.UpdatedAt
	if err := s.store.Put(ctx, next); err != nil {
		return Rule{}, err
	}
	s.mu.Lock()
	s.rules[key] = next
	s.mu.Unlock()
	_ = s.store.Record(ctx, change)
	return next, nil
}

// Changes returns a section's journal, newest first.
func (s *Service) Changes(ctx context.Context, key string, limit int64) ([]Change, error) {
	return s.store.Changes(ctx, key, limit)
}

func clean(in []string) []string {
	out := []string{}
	for _, id := range in {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// minus returns the ids of a that are not in b.
func minus(a, b []string) []string {
	var out []string
	for _, id := range a {
		if !slices.Contains(b, id) {
			out = append(out, id)
		}
	}
	return out
}
