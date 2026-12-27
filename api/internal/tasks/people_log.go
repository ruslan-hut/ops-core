package tasks

import (
	"context"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Which list a PeopleChange is about.
const (
	PeopleResponsible  = "responsible"
	PeopleReviewer     = "reviewer"
	PeopleParticipants = "participants"
)

// peopleFields is the order PeopleChange rows of one edit are logged in.
var peopleFields = []string{PeopleResponsible, PeopleReviewer, PeopleParticipants}

// peopleChanges lists what a pending patch does to the people on t — one row
// per list that changes, with who was added and who was taken off. A list sent
// back the same (a whole form saved) is no row.
func peopleChanges(t Task, set map[string]any, c *httpx.Claims, now time.Time) []PeopleChange {
	status, role := changeStamp(c, t)
	var out []PeopleChange
	for _, field := range peopleFields {
		v, ok := set[field]
		if !ok {
			continue
		}
		var before, after []Person
		switch field {
		case PeopleResponsible:
			before, after = t.Responsible, v.([]Person)
		case PeopleParticipants:
			before, after = t.Participants, v.([]Person)
		case PeopleReviewer:
			before, after = onePerson(t.Reviewer), onePerson(v.(*Person))
		}
		added, removed := peopleDiff(before, after), peopleDiff(after, before)
		if len(added) == 0 && len(removed) == 0 {
			continue
		}
		ch := PeopleChange{Field: field, Added: added, Removed: removed, At: now, Status: status, Role: role}
		if c != nil {
			ch.By, ch.ByName = c.Email, c.Name
		}
		out = append(out, ch)
	}
	return out
}

func onePerson(p *Person) []Person {
	if p == nil || strings.TrimSpace(p.Email) == "" {
		return nil
	}
	return []Person{*p}
}

// peopleDiff is the people of b absent from a, by address.
func peopleDiff(a, b []Person) []Person {
	had := map[string]bool{}
	for _, p := range a {
		had[strings.ToLower(strings.TrimSpace(p.Email))] = true
	}
	var out []Person
	for _, p := range b {
		e := strings.ToLower(strings.TrimSpace(p.Email))
		if e == "" || had[e] {
			continue
		}
		had[e] = true
		out = append(out, p)
	}
	return out
}

// PeopleChangedNotifier is the Telegram half of telling people they were put
// on a task or taken off it. Satisfied by *tg.Bot; optional, like the rest of
// h.tg.
type PeopleChangedNotifier interface {
	NotifyPeopleChanged(ctx context.Context, t Task, ch PeopleChange, added, removed []string)
}

// notifyPeopleChanged tells whoever an edit of accepted work put on the task
// or took off it (inbox + Telegram), the actor excepted. A draft and a task
// waiting for acceptance have the acceptance round to say it. Returns who was
// told, so the generic "changed" ping can leave them out. Best-effort.
func (h *Handler) notifyPeopleChanged(t Task, changes []PeopleChange, c *httpx.Claims) []string {
	if t.Status == StatusDraft || t.Status == StatusAwaitingAcceptance || len(changes) == 0 {
		return nil
	}
	var told []string
	type note struct {
		ch             PeopleChange
		added, removed []string
	}
	notes := make([]note, 0, len(changes))
	for _, ch := range changes {
		added := emailsExcept(personEmails(ch.Added), c.Email)
		removed := emailsExcept(personEmails(ch.Removed), c.Email)
		if len(added) == 0 && len(removed) == 0 {
			continue
		}
		notes = append(notes, note{ch, added, removed})
		told = append(append(told, added...), removed...)
	}
	if len(notes) == 0 {
		return nil
	}
	fireAndForget(func(ctx context.Context) {
		for _, n := range notes {
			role := peopleRole(n.ch.Field)
			if h.mentions != nil {
				// A newly responsible person already gets the "assigned" row
				// Patch sends on every path.
				if n.ch.Field != PeopleResponsible && len(n.added) > 0 {
					_ = h.mentions.WriteAssigned(ctx, t.ID, t.Title, c.Email, c.Name, role, n.added)
				}
				if len(n.removed) > 0 {
					_ = h.mentions.WriteChanged(ctx, t.ID, t.Title, c.Email, c.Name, changeRoleRemoved,
						map[string]string{"role": role}, n.removed)
				}
			}
			if tg, ok := h.tg.(PeopleChangedNotifier); ok && tg != nil {
				tg.NotifyPeopleChanged(ctx, t, n.ch, n.added, n.removed)
			}
		}
	})
	return told
}

// peopleRole is the role code a notification names a list by
// (`notifications.role.*`).
func peopleRole(field string) string {
	switch field {
	case PeopleResponsible:
		return "responsible"
	case PeopleReviewer:
		return "reviewer"
	}
	return "participant"
}
