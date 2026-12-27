package tasks

import (
	"context"
	"time"
)

// notifyTimeout caps every fire-and-forget Telegram send. Long enough that a
// well-behaved bot call has plenty of headroom; short enough that the
// goroutine cannot outlive a graceful shutdown forever.
const notifyTimeout = 30 * time.Second

// fireAndForget runs fn on a background goroutine with a notifyTimeout-bounded
// context, detached from the request lifecycle. Used to dispatch Telegram
// notifications without blocking the HTTP response or the sweep tick.
//
// The context is cancelled when fn returns, so a fast bot call doesn't leak
// the timer; a hung call is force-cancelled at notifyTimeout.
func fireAndForget(fn func(ctx context.Context)) {
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	go func() {
		defer cancel()
		fn(ctx)
	}()
}
