// Kudos aggregation lives next to the rest of the /me dashboard
// computations. Two consumers:
//
//	/me/dashboard       — caller's own rank + count for the current month
//	/kudos/leaderboard  — admin/manager view of the full ranked list
//
// Both walk the same per-task `kudos[]` arrays — kudos already live on
// tasks (see Phase L3) so we don't need a separate collection. At the
// current scale (≪10k tasks × maybe 1-2 kudos each) a full scan is
// negligible; revisit with a denormalised counter if that changes.
package me

import (
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// KudosLeaderEntry is one row in the ranked list.
type KudosLeaderEntry struct {
	UserEmail string `json:"userEmail"`
	UserName  string `json:"userName"`
	Received  int    `json:"received"` // distinct kudos directed at this user in the period
	Givers    int    `json:"givers"`   // distinct other people who praised them
}

// KudosLeaderboard is the response shape for /kudos/leaderboard. Period
// is "YYYY-MM". Total = sum across entries (== distinct kudos events
// fired in the month, useful for the company headline).
type KudosLeaderboard struct {
	Period  string             `json:"period"`
	Total   int                `json:"total"`
	Entries []KudosLeaderEntry `json:"entries"`
}

// MyKudosBlock is the per-user slice rendered on /me. Rank is 1-based
// among users who received at least one kudos in the period; users
// with zero kudos don't appear in Entries upstream so for a no-kudos
// caller we return Rank=0 + Total=0 and let the UI hide the block.
type MyKudosBlock struct {
	Period string `json:"period"`
	Rank   int    `json:"rank"`   // 1-based; 0 when the user is not in the leaderboard
	Total  int    `json:"total"`  // count of kudos the caller received this period
	Givers int    `json:"givers"` // distinct people who praised the caller
	Ranked int    `json:"ranked"` // total number of users with ≥1 kudos this period
}

// computeKudosLeaderboard builds the ranked list for a given month.
// Tasks where every kudos is from the recipient themselves (self-praise)
// are silently filtered — the existing kudos UX already prevents that
// at submit time, but the aggregation is defensive anyway.
//
// "Received" attribution: a kudos counts toward whoever was on the task
// at submit time, which we approximate as `responsible[]` + `createdBy`
// (the kudos was for "their work"). This matches MeKudosEntry's logic
// in handler.go so the /me block and the leaderboard agree.
func computeKudosLeaderboard(allTasks []tasks.Task, allUsers []auth.User, now time.Time) KudosLeaderboard {
	period := now.Format("2006-01")
	yearMonth := now.Year()*100 + int(now.Month())

	// userEmail (lowered) → totals for the month
	type bucket struct {
		count  int
		givers map[string]struct{}
		name   string
		email  string
	}
	by := map[string]*bucket{}
	totalKudos := 0

	for _, t := range allTasks {
		if len(t.Kudos) == 0 {
			continue
		}
		// Recipients of this task's kudos = responsible + creator (deduped).
		recipients := make(map[string]string, 1+len(t.Responsible))
		for _, p := range t.Responsible {
			if p.Email != "" {
				recipients[strings.ToLower(p.Email)] = p.Name
			}
		}
		if t.CreatedBy != "" {
			lower := strings.ToLower(t.CreatedBy)
			if _, ok := recipients[lower]; !ok {
				recipients[lower] = t.CreatedBy
			}
		}
		for _, k := range t.Kudos {
			if k.At.Year()*100+int(k.At.Month()) != yearMonth {
				continue
			}
			authorLower := strings.ToLower(k.Author)
			for emailLower, displayName := range recipients {
				if emailLower == authorLower {
					continue // can't farm yourself a badge
				}
				b, ok := by[emailLower]
				if !ok {
					b = &bucket{givers: map[string]struct{}{}, email: emailLower, name: displayName}
					by[emailLower] = b
				}
				b.count++
				if authorLower != "" {
					b.givers[authorLower] = struct{}{}
				}
				totalKudos++
			}
		}
	}

	// Backfill display names from the users collection when the task
	// didn't carry one (older tasks sometimes have empty Responsible.Name).
	if len(by) > 0 {
		for _, u := range allUsers {
			if b, ok := by[strings.ToLower(u.Email)]; ok && b.name == "" {
				b.name = u.Name
				b.email = u.Email
			}
		}
	}

	entries := make([]KudosLeaderEntry, 0, len(by))
	for _, b := range by {
		entries = append(entries, KudosLeaderEntry{
			UserEmail: b.email,
			UserName:  b.name,
			Received:  b.count,
			Givers:    len(b.givers),
		})
	}
	// Rank by count desc, then givers desc, then name asc — stable
	// ordering so the "Top 3" doesn't shuffle on every refresh when
	// tied.
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Received != entries[j].Received {
			return entries[i].Received > entries[j].Received
		}
		if entries[i].Givers != entries[j].Givers {
			return entries[i].Givers > entries[j].Givers
		}
		return entries[i].UserName < entries[j].UserName
	})

	return KudosLeaderboard{
		Period:  period,
		Total:   totalKudos,
		Entries: entries,
	}
}

// myKudosBlock derives the caller's slice from the full leaderboard.
// Returns zero-rank when the caller has received nothing this period.
func myKudosBlock(lb KudosLeaderboard, email string) MyKudosBlock {
	out := MyKudosBlock{Period: lb.Period, Ranked: len(lb.Entries)}
	target := strings.ToLower(email)
	for i, e := range lb.Entries {
		if strings.EqualFold(e.UserEmail, target) {
			out.Rank = i + 1
			out.Total = e.Received
			out.Givers = e.Givers
			return out
		}
	}
	return out
}
