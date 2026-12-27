package me

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/bonuses"
	"github.com/ruslan-hut/ops-core/api/internal/playbooks"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
	"github.com/ruslan-hut/ops-core/api/internal/vacations"
)

// MeDashboard is the top-level response shape returned by GET /me/dashboard.
type MeDashboard struct {
	Profile           ProfileBlock      `json:"profile"`
	Metrics           MetricsBlock      `json:"metrics"`
	UpcomingDeadlines []DeadlineEntry   `json:"upcomingDeadlines"`
	RecentKudos       []KudosEntry      `json:"recentKudos"`
	MyLearnings       []LearningEntry   `json:"myLearnings"`
	Escalations       EscalationsBlock  `json:"escalations"`
	ManagerZone       *ManagerZoneBlock `json:"managerZone,omitempty"`
	BirthdaysThisWeek []BirthdayEntry   `json:"birthdaysThisWeek"`
	MyRuns            []RunSummary      `json:"myRuns"`
	// Vacation balance (Phase H2.1) — pure computation off self.HireDate;
	// `used` stays 0 until H2.2 when approved requests start writing back.
	Vacation vacations.Balance `json:"vacation"`

	// Sick leave usage (Phase H2.3) — calendar-year + calendar-quarter
	// totals against the company caps.
	Sick vacations.SickBalance `json:"sick"`

	// Achievements grid (Phase: gamification MVP). Eight badges total,
	// computed on the fly from existing data — both unlocked and
	// in-progress are returned so the UI can render greyscale + counter
	// for the locked ones.
	Achievements []Achievement `json:"achievements"`

	// Cross-functional bonus block — what the caller earned this month.
	// Populated only when the bonuses repo is wired; otherwise total=0
	// and the entries list is empty (the UI hides the section).
	Bonuses BonusBlock `json:"bonuses"`

	// MyKudos — caller's rank + count in the current month's kudos
	// leaderboard. Rank=0 means "you didn't receive any kudos this
	// month yet"; the UI hides the block in that case.
	MyKudos MyKudosBlock `json:"myKudos"`
}

// BonusBlock — sum + per-record breakdown for the current calendar month.
type BonusBlock struct {
	Period  string           `json:"period"` // "YYYY-MM" the totals are for
	Total   float64          `json:"total"`  // sum across Entries
	Entries []bonuses.Record `json:"entries"`
}

// ProfileBlock — public profile + HR fields, plus the resolved manager (so
// the UI can show "Your manager: Volodymyr" without a second round-trip).
type ProfileBlock struct {
	ID             string     `json:"id"`
	Email          string     `json:"email"`
	Name           string     `json:"name"`
	SystemRole     string     `json:"systemRole"`
	Position       string     `json:"position,omitempty"`
	Department     string     `json:"department,omitempty"`
	BirthDate      *time.Time `json:"birthDate,omitempty"`
	HireDate       *time.Time `json:"hireDate,omitempty"`
	Phone          string     `json:"phone,omitempty"`
	ManagerEmail   string     `json:"managerEmail,omitempty"`
	ManagerName    string     `json:"managerName,omitempty"`
	TenureDays     int        `json:"tenureDays"` // 0 if hireDate is unset
	TelegramLinked bool       `json:"telegramLinked"`
}

// MetricsBlock — counts and rates over the caller's tasks.
type MetricsBlock struct {
	OpenInProgress   int     `json:"openInProgress"` // status in_progress
	InReview         int     `json:"inReview"`       // status review
	DoneThisMonth    int     `json:"doneThisMonth"`  // moved to done in the last 30 days
	Overdue          int     `json:"overdue"`        // open + past deadline
	Backlog          int     `json:"backlog"`
	UnpackRate       float64 `json:"unpackRate"`       // 0..1 over tasks the user created
	CreatedTaskCount int     `json:"createdTaskCount"` // denominator of UnpackRate
	CheckinsThisWeek int     `json:"checkinsThisWeek"`
}

// DeadlineEntry — one upcoming task on the caller.
type DeadlineEntry struct {
	TaskID    string    `json:"taskId"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	Priority  string    `json:"priority"`
	Deadline  time.Time `json:"deadline"`
	IsOverdue bool      `json:"isOverdue"`
}

// KudosEntry — a kudos message directed at the caller (anywhere they were
// in responsible[] or createdBy at the time the kudos was added).
type KudosEntry struct {
	TaskID     string    `json:"taskId"`
	TaskTitle  string    `json:"taskTitle"`
	Author     string    `json:"author"` // email
	AuthorName string    `json:"authorName"`
	Text       string    `json:"text"`
	At         time.Time `json:"at"`
}

// LearningEntry — a learning note the caller wrote when closing a task.
type LearningEntry struct {
	TaskID    string `json:"taskId"`
	TaskTitle string `json:"taskTitle"`
	Note      string `json:"note"`
	At        string `json:"at"` // RFC3339
}

// EscalationsBlock — split between escalations the caller initiated and
// escalations targeting tasks the caller is responsible for.
type EscalationsBlock struct {
	IInitiated []EscalationEntry `json:"iInitiated"`
	OnMe       []EscalationEntry `json:"onMe"`
}

type EscalationEntry struct {
	TaskID    string    `json:"taskId"`
	TaskTitle string    `json:"taskTitle"`
	Level     int       `json:"level"`
	Reason    string    `json:"reason"`
	At        time.Time `json:"at"`
	Resolved  bool      `json:"resolved"`
}

// ManagerZoneBlock — populated only when the caller has at least one
// processRole. Shows the team that lives under that zone and the
// task-level state of the zone.
type ManagerZoneBlock struct {
	Roles           []string       `json:"roles"`
	OpenInZone      int            `json:"openInZone"`
	OverdueInZone   int            `json:"overdueInZone"`
	NoCheckinInZone int            `json:"noCheckinInZone"` // open tasks with newest checkin > 7d ago
	ZoneEmployees   []ZoneEmployee `json:"zoneEmployees"`
}

type ZoneEmployee struct {
	Email        string `json:"email"`
	Name         string `json:"name"`
	OpenTasks    int    `json:"openTasks"`
	OverdueTasks int    `json:"overdueTasks"`
}

// BirthdayEntry — a colleague whose birthday lands in the next 7 days
// (visible to everyone).
type BirthdayEntry struct {
	Email   string    `json:"email"`
	Name    string    `json:"name"`
	Date    time.Time `json:"date"`    // upcoming occurrence (this year or next)
	DaysOff int       `json:"daysOff"` // 0 = today, 1 = tomorrow, …
}

// RunSummary — a playbook run the caller created or has steps in. Capped
// at 5 most recent.
type RunSummary struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	StartDate  time.Time `json:"startDate"`
	TotalTasks int       `json:"totalTasks"`
	MyOpen     int       `json:"myOpen"` // open tasks in this run that are on me
	MyDone     int       `json:"myDone"`
}

// ── builders ─────────────────────────────────────────────────────────────────

func buildProfile(self auth.User, byEmail map[string]auth.User, now time.Time) ProfileBlock {
	p := ProfileBlock{
		ID:             self.ID,
		Email:          self.Email,
		Name:           self.Name,
		SystemRole:     self.SystemRole,
		Position:       self.Position,
		Department:     self.Department,
		BirthDate:      self.BirthDate,
		HireDate:       self.HireDate,
		Phone:          self.Phone,
		ManagerEmail:   self.ManagerEmail,
		TelegramLinked: self.TelegramChatID != "",
	}
	if self.ManagerEmail != "" {
		if mgr, ok := byEmail[strings.ToLower(self.ManagerEmail)]; ok {
			p.ManagerName = mgr.Name
		}
	}
	if self.HireDate != nil {
		p.TenureDays = int(now.Sub(*self.HireDate) / (24 * time.Hour))
		if p.TenureDays < 0 {
			p.TenureDays = 0
		}
	}
	return p
}

func buildMetrics(all []tasks.Task, me string, now time.Time) MetricsBlock {
	monthAgo := now.AddDate(0, 0, -30)
	weekAgo := now.AddDate(0, 0, -7)
	m := MetricsBlock{}
	createdUnpacked := 0
	for _, t := range all {
		if isMine(t, me) {
			switch t.Status {
			case tasks.StatusInProgress:
				m.OpenInProgress++
			case tasks.StatusAwaitingReview:
				m.InReview++
			case tasks.StatusDraft, tasks.StatusAwaitingAcceptance:
				m.Backlog++
			}
			if t.Status == tasks.StatusClosed {
				if at := latestHistoryAt(t, tasks.StatusClosed); !at.IsZero() && at.After(monthAgo) {
					m.DoneThisMonth++
				}
			}
			if t.OverdueForDoer(now) {
				m.Overdue++
			}
			for _, c := range t.Checkins {
				if strings.EqualFold(c.Author, me) && c.At.After(weekAgo) {
					m.CheckinsThisWeek++
				}
			}
		}
		// Unpack rate is over tasks the caller created (regardless of who's
		// responsible) — that's the methodology metric.
		if strings.EqualFold(t.CreatedBy, me) && t.Status != tasks.StatusArchived {
			m.CreatedTaskCount++
			if t.IsUnpacked {
				createdUnpacked++
			}
		}
	}
	if m.CreatedTaskCount > 0 {
		m.UnpackRate = float64(createdUnpacked) / float64(m.CreatedTaskCount)
	}
	return m
}

func buildUpcoming(all []tasks.Task, me string, now time.Time) []DeadlineEntry {
	cutoff := now.AddDate(0, 0, 7)
	out := make([]DeadlineEntry, 0, 16)
	for _, t := range all {
		if !isMine(t, me) {
			continue
		}
		// Deadlines still the doer's: work handed in for review is not.
		if !t.DeadlineOnDoer() || t.Deadline == nil {
			continue
		}
		if t.Deadline.After(cutoff) {
			continue
		}
		out = append(out, DeadlineEntry{
			TaskID:    t.ID,
			Title:     t.Title,
			Status:    t.Status,
			Priority:  t.Priority,
			Deadline:  *t.Deadline,
			IsOverdue: t.OverdueForDoer(now),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Deadline.Before(out[j].Deadline) })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

func buildKudos(all []tasks.Task, me string) []KudosEntry {
	out := make([]KudosEntry, 0)
	for _, t := range all {
		if !isMine(t, me) {
			continue
		}
		for _, k := range t.Kudos {
			// Don't show kudos the user wrote themselves — that's awkward.
			if strings.EqualFold(k.Author, me) {
				continue
			}
			out = append(out, KudosEntry{
				TaskID:     t.ID,
				TaskTitle:  t.Title,
				Author:     k.Author,
				AuthorName: k.Name,
				Text:       k.Text,
				At:         k.At,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

func buildLearnings(all []tasks.Task, me string) []LearningEntry {
	out := make([]LearningEntry, 0)
	for _, t := range all {
		// Archiving a closed task keeps its note.
		if !wasClosed(t) || t.LearningNote == "" {
			continue
		}
		// The note is written in the close dialog, so it is the closer's:
		// the latest move to closed in the history, the author when the
		// history has none (closedBy).
		if !strings.EqualFold(closedBy(t), me) {
			continue
		}
		at := latestHistoryAt(t, tasks.StatusClosed)
		if at.IsZero() {
			at = t.UpdatedAt
		}
		out = append(out, LearningEntry{
			TaskID: t.ID, TaskTitle: t.Title,
			Note: t.LearningNote, At: at.Format(time.RFC3339),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At > out[j].At })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

func buildEscalations(all []tasks.Task, me string) EscalationsBlock {
	b := EscalationsBlock{
		IInitiated: []EscalationEntry{},
		OnMe:       []EscalationEntry{},
	}
	for _, t := range all {
		mine := isMine(t, me)
		for _, e := range t.Escalations {
			entry := EscalationEntry{
				TaskID: t.ID, TaskTitle: t.Title,
				Level: e.Level, Reason: e.Reason,
				At:       e.CreatedAt,
				Resolved: e.ResolvedAt != nil,
			}
			// Raising an escalation is no ticket to a task you can no longer
			// see: a restricted task shows here only to the people on it.
			if strings.EqualFold(e.Initiator, me) && (mine || !t.Closed()) {
				b.IInitiated = append(b.IInitiated, entry)
			}
			if mine {
				b.OnMe = append(b.OnMe, entry)
			}
		}
	}
	sort.Slice(b.IInitiated, func(i, j int) bool { return b.IInitiated[i].At.After(b.IInitiated[j].At) })
	sort.Slice(b.OnMe, func(i, j int) bool { return b.OnMe[i].At.After(b.OnMe[j].At) })
	if len(b.IInitiated) > 10 {
		b.IInitiated = b.IInitiated[:10]
	}
	if len(b.OnMe) > 10 {
		b.OnMe = b.OnMe[:10]
	}
	return b
}

func buildZone(all []tasks.Task, allUsers []auth.User, self auth.User, org auth.OrgLookup, now time.Time) ManagerZoneBlock {
	weekAgo := now.AddDate(0, 0, -7)
	z := ManagerZoneBlock{Roles: []string{}, ZoneEmployees: []ZoneEmployee{}}
	perEmployee := map[string]*ZoneEmployee{}

	for _, t := range all {
		// Single shared zone rule — org tree first, legacy codes as the
		// fallback. This used to be a local inMyZone() that only looked at
		// process codes, so a chief whose tasks were routed by unit saw an
		// empty zone block.
		if !auth.UserCoversTask(self, taskUnit(t), org) {
			continue
		}
		open := t.Status != tasks.StatusClosed && t.Status != tasks.StatusArchived
		if open {
			z.OpenInZone++
			if t.OverdueForDoer(now) {
				z.OverdueInZone++
			}
			// "No check-in" — newest checkin (or updatedAt fallback) > 7d ago.
			latest := t.UpdatedAt
			for _, c := range t.Checkins {
				if c.At.After(latest) {
					latest = c.At
				}
			}
			if latest.Before(weekAgo) {
				z.NoCheckinInZone++
			}
		}
		// Per-employee aggregation — count by responsible[].
		for _, p := range t.Responsible {
			key := strings.ToLower(p.Email)
			if key == "" {
				continue
			}
			ze, ok := perEmployee[key]
			if !ok {
				ze = &ZoneEmployee{Email: p.Email, Name: p.Name}
				perEmployee[key] = ze
			}
			if open {
				ze.OpenTasks++
				if t.OverdueForDoer(now) {
					ze.OverdueTasks++
				}
			}
		}
	}
	for _, ze := range perEmployee {
		// Resolve a friendlier display name from the users collection if the
		// task didn't carry one (older tasks sometimes have empty Name).
		if ze.Name == "" {
			for _, u := range allUsers {
				if strings.EqualFold(u.Email, ze.Email) {
					ze.Name = u.Name
					break
				}
			}
		}
		z.ZoneEmployees = append(z.ZoneEmployees, *ze)
	}
	sort.Slice(z.ZoneEmployees, func(i, j int) bool {
		if z.ZoneEmployees[i].OpenTasks != z.ZoneEmployees[j].OpenTasks {
			return z.ZoneEmployees[i].OpenTasks > z.ZoneEmployees[j].OpenTasks
		}
		return z.ZoneEmployees[i].Name < z.ZoneEmployees[j].Name
	})
	return z
}

func buildBirthdays(all []auth.User, now time.Time) []BirthdayEntry {
	out := make([]BirthdayEntry, 0)
	for _, u := range all {
		if u.BirthDate == nil {
			continue
		}
		// Move the birthday's month+day onto the current/next year so we can
		// compute "days off" cleanly. If today's already past this year's,
		// roll to next year.
		bd := *u.BirthDate
		next := time.Date(now.Year(), bd.Month(), bd.Day(), 0, 0, 0, 0, now.Location())
		if next.Before(now.Truncate(24 * time.Hour)) {
			next = next.AddDate(1, 0, 0)
		}
		days := int(next.Sub(now.Truncate(24*time.Hour)) / (24 * time.Hour))
		if days < 0 || days > 7 {
			continue
		}
		out = append(out, BirthdayEntry{
			Email: u.Email, Name: u.Name,
			Date: next, DaysOff: days,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DaysOff < out[j].DaysOff })
	return out
}

func buildMyRuns(ctx context.Context, runs *playbooks.RunRepo, all []tasks.Task, me string) ([]RunSummary, error) {
	if runs == nil {
		return []RunSummary{}, nil
	}
	allRuns, err := runs.List(ctx, playbooks.RunQuery{})
	if err != nil {
		return nil, err
	}
	// runID → my open / done count
	type counts struct{ open, done int }
	perRun := map[string]*counts{}
	for _, t := range all {
		if t.LinkedRunID == "" {
			continue
		}
		if !isMine(t, me) {
			continue
		}
		c, ok := perRun[t.LinkedRunID]
		if !ok {
			c = &counts{}
			perRun[t.LinkedRunID] = c
		}
		if t.Status == tasks.StatusClosed || t.Status == tasks.StatusArchived {
			c.done++
		} else {
			c.open++
		}
	}
	out := make([]RunSummary, 0)
	for _, r := range allRuns {
		c := perRun[r.ID]
		isMineRun := strings.EqualFold(r.CreatedBy, me) || (c != nil)
		if !isMineRun {
			continue
		}
		s := RunSummary{
			ID: r.ID, Name: r.Name, Status: r.Status,
			StartDate: r.StartDate, TotalTasks: r.TaskCount,
		}
		if c != nil {
			s.MyOpen = c.open
			s.MyDone = c.done
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartDate.After(out[j].StartDate) })
	if len(out) > 5 {
		out = out[:5]
	}
	return out, nil
}

// ── helpers ─────────────────────────────────────────────────────────────────

// isMine — task belongs to the caller (responsible, owner_email, or creator).
func isMine(t tasks.Task, meLower string) bool {
	if strings.EqualFold(t.OwnerEmail, meLower) {
		return true
	}
	if strings.EqualFold(t.CreatedBy, meLower) {
		return true
	}
	for _, p := range t.Responsible {
		if strings.EqualFold(p.Email, meLower) {
			return true
		}
	}
	return false
}

// taskUnit projects a task onto the ownership triple auth's User-record
// helpers take.
func taskUnit(t tasks.Task) auth.TaskUnit {
	return auth.TaskUnit{
		UnitID:     t.UnitID,
		Restricted: t.Closed(),
	}
}

func latestHistoryAt(t tasks.Task, target string) time.Time {
	var latest time.Time
	for _, h := range t.History {
		if h.To == target && h.At.After(latest) {
			latest = h.At
		}
	}
	return latest
}
