package notices

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

// Users finds the accounts named as recipients. Satisfied by *auth.Repo.
type Users interface {
	FindByID(ctx context.Context, id string) (auth.User, error)
}

// Inbox writes the inbox rows. Satisfied by *notifications.InboxSink.
type Inbox interface {
	WriteNotice(ctx context.Context, typ, dedupKey, subject, text, objectKey, link string, recipients []string) error
}

// Telegram mirrors a notice to one person, if their chat is linked. Satisfied
// by *tg.Bot; nil when the bot is off.
type Telegram interface {
	NotifyNotice(ctx context.Context, recipientEmail, subject, text, objectKey, link string)
}

// Service delivers events to the recipients of their type.
type Service struct {
	repo   *Repo
	users  Users
	inbox  Inbox
	tg     Telegram
	window time.Duration
	now    func() time.Time
}

// NewService wires the service; tg may be nil.
func NewService(repo *Repo, users Users, inbox Inbox, tg Telegram) *Service {
	return &Service{repo: repo, users: users, inbox: inbox, tg: tg, window: DedupWindow,
		now: func() time.Time { return time.Now().UTC() }}
}

// eligible is whether a named account still receives notices: it can sign
// in and it is a person, not an agent's account.
func eligible(u auth.User) bool {
	return u.Email != "" && u.CanLogin() && u.SystemRole != auth.SysAgent
}

// recipientEmails resolves the type's recipients now, so a person who left
// or whose address 1C moved is handled without touching the setting. A
// removed account is skipped; any other lookup failure is an error, so a
// flaky store never turns into a 200 with fewer recipients.
func (s *Service) recipientEmails(ctx context.Context, ids []string) ([]string, error) {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		u, err := s.users.FindByID(ctx, id)
		if errors.Is(err, auth.ErrNotFound) {
			slog.Warn("notices.recipient_gone", "user", id)
			continue
		}
		if err != nil {
			return nil, err
		}
		if eligible(u) {
			out = append(out, u.Email)
		}
	}
	return out, nil
}

// Deliver handles normalized events and answers one Outcome per event, in
// the order sent. The fresh events of one type — they share the type's
// recipients — become one inbox row and one Telegram message per person
// (see compose); a key repeated within the batch or within DedupWindow is a
// duplicate and stays out of the group. Types are delivered in the order
// they first appear.
//
// An error means a store failed part way: the types before it were
// delivered, every key of the failing group was released, and a resend of
// the whole batch answers the delivered ones as duplicates. If the failing
// inbox write had landed for some recipients before it failed, they get that
// group twice — accepted over losing it for the rest.
func (s *Service) Deliver(ctx context.Context, events []Event, dryRun bool) ([]Outcome, error) {
	set, err := s.repo.Recipients(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Outcome, len(events))
	var order []string
	byType := map[string][]int{}
	for i, e := range events {
		out[i].DedupKey = e.DedupKey
		if _, ok := byType[e.Type]; !ok {
			order = append(order, e.Type)
		}
		byType[e.Type] = append(byType[e.Type], i)
	}
	// done is the answer after a failure: the events of the types handled,
	// in the order sent.
	done := func(handled map[int]bool) []Outcome {
		part := make([]Outcome, 0, len(handled))
		for i := range out {
			if handled[i] {
				part = append(part, out[i])
			}
		}
		return part
	}
	handled := map[int]bool{}
	for _, typ := range order {
		idx := byType[typ]
		to, err := s.recipientEmails(ctx, set[typ])
		if err != nil {
			return done(handled), err
		}
		for _, i := range idx {
			out[i].Recipients = len(to)
		}
		switch {
		case len(to) == 0:
			for _, i := range idx {
				out[i].Status = StatusNoRecipients
			}
		case dryRun:
			for _, i := range idx {
				out[i].Status = StatusDryRun
			}
		default:
			if err := s.deliver(ctx, typ, events, idx, to, out); err != nil {
				return done(handled), err
			}
		}
		for _, i := range idx {
			handled[i] = true
		}
	}
	return out, nil
}

type claimed struct {
	key  string
	prev *time.Time
}

// deliver claims the events at idx (all of type typ), writes the fresh ones
// as one inbox notice and fills their outcomes. On failure every claim it
// made is released.
func (s *Service) deliver(ctx context.Context, typ string, events []Event, idx []int, to []string, out []Outcome) error {
	// The bookkeeping after a claim must run even when 1C hung up: a release
	// lost to a cancelled request would swallow its retry for a day.
	keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var (
		got   []claimed
		fresh []Event
	)
	releaseAll := func() {
		for _, c := range got {
			if rerr := s.repo.release(keep, c.key, c.prev); rerr != nil {
				slog.Error("notices.release", "key", c.key, "err", rerr)
			}
		}
	}
	for _, i := range idx {
		e := events[i]
		ok, prev, err := s.repo.claim(ctx, e, s.now(), s.window)
		if err != nil {
			releaseAll()
			return err
		}
		if !ok {
			out[i].Status, out[i].Recipients = StatusDuplicate, 0
			continue
		}
		out[i].Status = StatusDelivered
		got = append(got, claimed{e.DedupKey, prev})
		fresh = append(fresh, e)
	}
	if len(fresh) == 0 {
		return nil
	}
	inbox, telegram := compose(typ, fresh)
	if err := s.inbox.WriteNotice(ctx, typ, fresh[0].DedupKey, inbox.subject, inbox.text, inbox.objectKey, inbox.link, to); err != nil {
		releaseAll()
		return err
	}
	for _, c := range got {
		if err := s.repo.setDelivered(keep, c.key, to); err != nil {
			slog.Warn("notices.trace", "key", c.key, "err", err)
		}
	}
	if s.tg != nil {
		// Telegram is a courtesy copy of the inbox row: it must not hold 1C's
		// request open, nor fail it.
		go func(ctx context.Context) {
			for _, email := range to {
				s.tg.NotifyNotice(ctx, email, telegram.subject, telegram.text, telegram.objectKey, telegram.link)
			}
		}(context.WithoutCancel(ctx))
	}
	return nil
}
