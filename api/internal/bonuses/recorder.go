package bonuses

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// UserResolver is the subset of auth.Repo the recorder needs. Declared as
// an interface so tests can plug a stub without spinning up Mongo, and so
// the bonuses package doesn't tightly couple to auth's full surface.
type UserResolver interface {
	FindByEmail(ctx context.Context, email string) (auth.User, error)
}

// Recorder fires per-task close events into the `bonus_records`
// collection. Created once at startup; the tasks Move handler holds a
// pointer and calls RecordTaskClose on every successful move-to-done.
//
// Safe to call with a nil receiver — RecordTaskClose just returns nil
// when the recorder isn't wired (matches the *tg.Bot nil-receiver
// pattern used elsewhere). That keeps the close-task path working in
// tests / partial deployments without a hard dependency.
type Recorder struct {
	repo  *Repo
	users UserResolver
	// org resolves which unit each person belongs to, for the
	// cross-functional multiplier. Nil-safe — without it every record pays
	// out at the base multiplier.
	org auth.OrgLookup
}

func NewRecorder(repo *Repo, users UserResolver) *Recorder {
	return &Recorder{repo: repo, users: users}
}

// WithOrgTree attaches the org structure used to count distinct departments.
func (r *Recorder) WithOrgTree(org auth.OrgLookup) *Recorder {
	if r != nil {
		r.org = org
	}
	return r
}

// RecordTaskClose computes one Record per task.Responsible and writes
// them in a single Mongo round-trip. Returns nil + skips silently when:
//   - recorder is nil
//   - task.KPIBonus <= 0 (no bonus configured)
//   - task has no responsible[] (defensive — shouldn't happen post-create)
//
// Failure to look up a user does NOT abort the batch — that user just
// gets a record with zero zones (their share still pays out at the base
// multiplier). The expectation: every responsible is in `users`, but
// pre-existing tasks created before the user account exists shouldn't
// silently swallow the bonus.
func (r *Recorder) RecordTaskClose(ctx context.Context, t tasks.Task) error {
	if r == nil || r.repo == nil {
		return nil
	}
	if t.KPIBonus <= 0 || len(t.Responsible) == 0 {
		return nil
	}

	// First pass — collect the distinct org units the responsible people
	// belong to. The multiplier rewards cross-functional work, and "people
	// from different departments" measures that more directly than the
	// process-role codes this used to count: two holders of the same code
	// aren't collaborating across a boundary, and someone with no code at all
	// used to register as no contribution.
	//
	// Look up each user by email; missing accounts and unplaced people
	// contribute no unit but still get a record.
	zoneSet := map[string]struct{}{}
	resolved := make([]auth.User, 0, len(t.Responsible))
	for _, p := range t.Responsible {
		u, err := r.users.FindByEmail(ctx, p.Email)
		if err != nil {
			if errors.Is(err, auth.ErrNotFound) {
				resolved = append(resolved, auth.User{Email: p.Email, Name: p.Name})
				continue
			}
			return err
		}
		resolved = append(resolved, u)
		if r.org != nil && u.OneCRef != "" {
			if unit := r.org.UnitFor(u.OneCRef); unit != "" {
				zoneSet[unit] = struct{}{}
			}
		}
	}

	multiplier := Multiplier(len(zoneSet))
	zones := make([]string, 0, len(zoneSet))
	for z := range zoneSet {
		zones = append(zones, z)
	}
	sort.Strings(zones)

	now := time.Now().UTC()
	period := PeriodOf(now)
	share := t.KPIBonus / float64(len(t.Responsible))
	effective := round2(share * multiplier)

	recs := make([]Record, 0, len(resolved))
	for _, u := range resolved {
		recs = append(recs, Record{
			ID:          "bn" + uuid.NewString(),
			TaskID:      t.ID,
			TaskTitle:   t.Title,
			UserEmail:   strings.ToLower(u.Email),
			UserName:    u.Name,
			BaseBonus:   t.KPIBonus,
			SharedAmong: len(t.Responsible),
			Multiplier:  multiplier,
			Effective:   effective,
			Zones:       zones,
			Period:      period,
			EarnedAt:    now,
		})
	}
	return r.repo.InsertMany(ctx, recs)
}

// round2 truncates to whole-cent precision (e.g. $123.4567 → $123.45).
// Truncating instead of rounding so the company never overpays by
// fractions of a cent across many records.
func round2(v float64) float64 { return math.Floor(v*100) / 100 }
