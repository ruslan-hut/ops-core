package paymentreq

import (
	"context"
	"errors"
	"log/slog"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

type authorLookup interface {
	FindByOneCRef(ctx context.Context, ref string) (auth.User, error)
}

type statusSink interface {
	WritePaymentRequestStatus(ctx context.Context, ref, number, status, comment, recipient string) error
	WritePaymentRequestDeleted(ctx context.Context, ref, number, recipient string) error
}

// StatusNotifier tells the author that 1C moved their request to a new status
// or marked it for deletion.
type StatusNotifier struct {
	authors authorLookup
	access  *AccessHandler
	scopes  auth.ScopeResolver
	sink    statusSink
}

// NewStatusNotifier wires the notifier.
func NewStatusNotifier(authors authorLookup, access *AccessHandler, scopes auth.ScopeResolver, sink statusSink) *StatusNotifier {
	return &StatusNotifier{authors: authors, access: access, scopes: scopes, sink: sink}
}

// Notify handles the changes of one push. One person's failure does not stop the
// others, and the push itself has already been answered.
func (n *StatusNotifier) Notify(ctx context.Context, changes []StatusChange) {
	for _, change := range changes {
		if err := n.NotifyOne(ctx, change); err != nil {
			slog.Warn("paymentreq.status_notice_failed", "ref", change.Ref, "err", err)
		}
	}
}

// NotifyOne tells the author of one change. It applies the screen's own access rule: an author who lost the right
// must not learn a status from a notice they could not open.
func (n *StatusNotifier) NotifyOne(ctx context.Context, change StatusChange) error {
	if change.ApplicantRef == "" {
		return nil
	}
	author, err := n.authors.FindByOneCRef(ctx, change.ApplicantRef)
	if errors.Is(err, auth.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if author.Email == "" {
		return nil
	}
	v, err := n.access.viewerOf(ctx, author, auth.ResolveScope(author, n.scopes).Scope)
	if err != nil {
		return err
	}
	if !v.CanView(Request{ApplicantRef: change.ApplicantRef, UnitRef: change.UnitRef, ApproverRef: change.ApproverRef}) {
		return nil
	}
	if change.Deleted {
		return n.sink.WritePaymentRequestDeleted(ctx, change.Ref, change.Number, author.Email)
	}
	return n.sink.WritePaymentRequestStatus(ctx, change.Ref, change.Number, change.To, change.Comment, author.Email)
}
