package raw

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/rfizzle/agentcore/retry"
	"github.com/rfizzle/llm/failure"
)

// Retry waits out a provider that is busy, for the one-shot command. It
// takes the session's count and its delay rule from agentcore's retry
// package, so a one-shot and a session agree about how long a stall is
// worth, and it says on Stderr that it is waiting, so a command that has
// gone quiet is not mistaken for one that hung. A zero Retry retries by the
// default count.
//
// It is for a call that has written nothing yet: the answer is held until it
// is whole, so a failure part-way through costs the person nothing already
// seen.
// See docs/capabilities/providers.md#a-busy-provider-is-waited-out-where-an-answer-is-needed.
type Retry struct {
	// Limit is behavior.provider_retries; nil is the library's default.
	Limit *int
	// Stderr is where the wait is said; nil says nothing.
	Stderr io.Writer
	// Wait sleeps; nil is a real timer that stops with the context. A test
	// sets it so no wait is real.
	Wait func(ctx context.Context, d time.Duration) error

	backoff retry.Backoff
	limited bool
}

// Do runs f, and again after each failure the library says waiting can fix,
// until it succeeds, the count is spent, or ctx ends. It returns f's last
// error, or the context's if the wait was cut short.
func (r *Retry) Do(ctx context.Context, f func() error) error {
	if !r.limited {
		r.backoff.SetLimit(r.Limit)
		r.limited = true
	}
	wait := r.Wait
	if wait == nil {
		wait = sleep
	}
	for {
		err := f()
		if err == nil {
			return nil
		}
		n, ok := r.backoff.Next(err)
		if !ok {
			return err
		}
		if r.Stderr != nil {
			fmt.Fprintf(r.Stderr, "» %s\n", n.Notice)
		}
		if werr := wait(ctx, n.Wait); werr != nil {
			// A cancel is reported as the library reports one that reaches
			// it mid-request, as a classified cancellation, so the line a
			// person reads is the one a cancel has always printed.
			return failure.NewClassifier(n.Failure.Provider, "", "")(werr)
		}
	}
}

// sleep waits d or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
