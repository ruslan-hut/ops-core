package me

import (
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Achievement is one entry in the /me "Мої досягнення" grid. Computed on
// the fly from existing data (kudos arrays on tasks, the tenure start, task
// statuses + learning notes) — no separate persistence layer.
//
// Locked achievements still render so the user can see what's coming;
// `Progress / Target` drives the "12/25" overlay on the greyscale badge, in
// `Unit` when it isn't a plain count.
type Achievement struct {
	Code     string `json:"code"`
	TitleKey string `json:"titleKey"` // i18n key like "me.achievements.firstKudos"
	Icon     string `json:"icon"`     // Material Symbols ligature
	Tier     string `json:"tier"`     // bronze | silver | gold
	Unlocked bool   `json:"unlocked"`
	Progress int    `json:"progress"`
	Target   int    `json:"target"`
	// Unit is what Progress and Target count: empty for a plain count,
	// "month" or "year" for tenure.
	Unit string `json:"unit,omitempty"`
}

// Units of a tenure badge's progress.
const (
	UnitMonth = "month"
	UnitYear  = "year"
)

// AchievementsForUser walks the dataset once per evaluator. The set is
// fixed (eight MVP badges) so we don't bother with a registry pattern —
// just evaluate each one inline in the order they should render.
//
// `all` must hold the caller's own restricted work too: these are counts
// shown only to the caller, so a closed task of theirs is no leak.
func AchievementsForUser(self auth.User, all []tasks.Task, now time.Time) []Achievement {
	me := strings.ToLower(self.Email)

	// Single pass collects everything we need: kudos directed at me +
	// distinct kudos givers + closed tasks I'm responsible for + learning
	// notes I left when closing. Doing it in one loop avoids four
	// full-collection scans.
	var kudosCount int
	givers := map[string]struct{}{}
	closedTasksOnMe := 0
	learningCount := 0
	for _, t := range all {
		closed := wasClosed(t)

		// Tasks where the user is responsible — count closed ones. Archiving
		// is the normal end of a closed task's life and takes nothing away.
		isMine := false
		for _, p := range t.Responsible {
			if strings.EqualFold(p.Email, me) {
				isMine = true
				break
			}
		}
		if isMine && closed {
			closedTasksOnMe++
		}

		// Kudos are for the work, so they go to the people doing it — the
		// responsible — whatever the task's status. Authorship earns none,
		// and self-kudos never count.
		if isMine {
			for _, k := range t.Kudos {
				if strings.EqualFold(k.Author, me) {
					continue
				}
				kudosCount++
				if k.Author != "" {
					givers[strings.ToLower(k.Author)] = struct{}{}
				}
			}
		}

		// Learning notes — written in the close dialog, so they belong to
		// whoever closed the task.
		if closed && t.LearningNote != "" && strings.EqualFold(closedBy(t), me) {
			learningCount++
		}
	}

	months := tenureMonths(tenureStart(self), now)

	out := []Achievement{
		// — Receiving kudos —
		mkAch("first_kudos", "me.achievements.firstKudos", "favorite", "bronze",
			kudosCount, 1),
		mkAch("collector", "me.achievements.collector", "favorite_border", "silver",
			kudosCount, 10),
		mkAch("star", "me.achievements.star", "whatshot", "gold",
			kudosCount, 25),

		// — Cross-team appreciation —
		mkAch("crowd_favorite", "me.achievements.crowdFavorite", "groups", "silver",
			len(givers), 5),

		// — Tenure —
		withUnit(mkAch("first_year", "me.achievements.firstYear", "cake", "bronze",
			months, 12), UnitMonth),
		withUnit(mkAch("veteran", "me.achievements.veteran", "military_tech", "gold",
			months/12, 3), UnitYear),

		// — Work output —
		mkAch("workhorse", "me.achievements.workhorse", "task_alt", "gold",
			closedTasksOnMe, 100),
		mkAch("chronicler", "me.achievements.chronicler", "school", "silver",
			learningCount, 10),
	}
	return out
}

// tenureStart is when the person's tenure counts from for the badges: the
// hire date on the HR card, else the day they appeared in OPS. Nil when
// neither is known — a zero CreatedAt (rows older than the field) must not
// turn into two thousand years of service. Only the badges use this
// fallback: the profile line and the vacation balance keep HireDate alone.
func tenureStart(u auth.User) *time.Time {
	if u.HireDate != nil && !u.HireDate.IsZero() {
		return u.HireDate
	}
	if !u.CreatedAt.IsZero() {
		c := u.CreatedAt
		return &c
	}
	return nil
}

// tenureMonths counts the full calendar months from start to now: 15.01 →
// 14.02 is 0, 15.01 → 15.02 is 1. Zero for nil or a start in the future.
func tenureMonths(start *time.Time, now time.Time) int {
	if start == nil {
		return 0
	}
	s := start.In(now.Location())
	m := (now.Year()-s.Year())*12 + int(now.Month()-s.Month())
	if now.Day() < s.Day() {
		m--
	}
	if m < 0 {
		return 0
	}
	return m
}

// wasClosed reports whether a task reached closed: it is closed now, or it
// was archived after being closed. An archived task that never closed (a
// cancelled one) earns nothing.
func wasClosed(t tasks.Task) bool {
	switch t.Status {
	case tasks.StatusClosed:
		return true
	case tasks.StatusArchived:
		return !latestHistoryAt(t, tasks.StatusClosed).IsZero()
	}
	return false
}

// closedBy is who closed the task — the latest move to closed in its
// history — falling back to its author when no such entry exists (rows
// older than the history).
func closedBy(t tasks.Task) string {
	var by string
	var at time.Time
	for _, h := range t.History {
		if h.To == tasks.StatusClosed && h.By != "" && !h.At.Before(at) {
			by, at = h.By, h.At
		}
	}
	if by == "" {
		return t.CreatedBy
	}
	return by
}

// mkAch is a small builder so the evaluator list above stays dense and
// readable. Cap progress at target so the UI never shows "27/25" — it
// just says "Unlocked" once the threshold is crossed.
func mkAch(code, titleKey, icon, tier string, progress, target int) Achievement {
	a := Achievement{
		Code: code, TitleKey: titleKey, Icon: icon, Tier: tier,
		Target: target, Progress: progress, Unlocked: progress >= target,
	}
	if a.Progress > a.Target {
		a.Progress = a.Target
	}
	return a
}

func withUnit(a Achievement, unit string) Achievement {
	a.Unit = unit
	return a
}
