package tasks

import "strings"

// IsMine reports whether the task is this person's own work: they do it
// (owner, responsible), take part in it, watch it or sign it off (reviewer, in
// any status — a reviewer follows the work before it reaches them). Creating a
// task doesn't make it yours. The in-memory twin of the
// Query.AttachedTo filter, kept in step with it and with the web client's
// taskIsMine (shared/task-mine.ts).
func (t Task) IsMine(email string) bool {
	if email == "" {
		return false
	}
	if strings.EqualFold(t.OwnerEmail, email) {
		return true
	}
	for _, list := range [][]Person{t.Responsible, t.Participants, t.Watchers} {
		if isAmong(email, list) {
			return true
		}
	}
	return t.Reviewer != nil && strings.EqualFold(t.Reviewer.Email, email)
}

// IsDoneBy reports whether this person does the task: its responsible, or its
// owner (the legacy field that also moves the work along). The "doing" lens —
// narrower than IsMine, which adds taking part, watching and reviewing. The
// in-memory twin of Query.DoneBy, kept in step with the web client's
// taskDoneBy (shared/task-mine.ts).
func (t Task) IsDoneBy(email string) bool {
	if email == "" {
		return false
	}
	return strings.EqualFold(t.OwnerEmail, email) || isAmong(email, t.Responsible)
}

// InTeam reports whether the task's owner or any responsible is one of team
// (lower-cased addresses). The twin of the web client's taskInTeam
// (features/work/work-scope.ts).
func (t Task) InTeam(team map[string]bool) bool {
	if team[strings.ToLower(t.OwnerEmail)] {
		return true
	}
	for _, p := range t.Responsible {
		if team[strings.ToLower(p.Email)] {
			return true
		}
	}
	return false
}
