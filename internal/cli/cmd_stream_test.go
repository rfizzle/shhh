package cli

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/failure"
	"github.com/rfizzle/shhh/internal/raw"
)

func streamOf(evs ...llm.StreamEvent) <-chan llm.StreamEvent {
	ch := make(chan llm.StreamEvent, len(evs))
	for _, ev := range evs {
		ch <- ev
	}
	close(ch)
	return ch
}

func noWait(waits *[]time.Duration) *raw.Retry {
	return &raw.Retry{Wait: func(_ context.Context, d time.Duration) error {
		*waits = append(*waits, d)
		return nil
	}}
}

// The provider reports a request's own failure as the stream's one terminal
// event, never as the call's error, so a one-shot that asks for the stream
// has to look at its first event to know the request was turned away.
func TestStartStream_AFirstEventThatIsABusyFailureIsWaitedOut(t *testing.T) {
	busy := &failure.Failure{Class: failure.ClassOverloaded, Status: 529}
	asked := 0
	ask := func() (<-chan llm.StreamEvent, error) {
		asked++
		if asked == 1 {
			return streamOf(llm.StreamEvent{Err: busy, Done: true}), nil
		}
		return streamOf(llm.StreamEvent{Token: "ls "}, llm.StreamEvent{Token: "-la"}, llm.StreamEvent{Done: true}), nil
	}
	var waits []time.Duration
	events, err := startStream(t.Context(), noWait(&waits), ask)
	if err != nil {
		t.Fatalf("startStream: %v", err)
	}
	var got []llm.StreamEvent
	for ev := range events {
		got = append(got, ev)
	}
	if asked != 2 || len(waits) != 1 {
		t.Fatalf("asked %d times, waited %v", asked, waits)
	}
	if len(got) != 3 || got[0].Token != "ls " || got[1].Token != "-la" || !got[2].Done {
		t.Fatalf("the screen got %+v, want the second stream whole and in order", got)
	}
}

func TestStartStream_AFailureWaitingCannotFixReachesTheScreenAsBefore(t *testing.T) {
	denied := &failure.Failure{Class: failure.ClassAuth, Status: 401}
	asked := 0
	ask := func() (<-chan llm.StreamEvent, error) {
		asked++
		return streamOf(llm.StreamEvent{Err: denied, Done: true}), nil
	}
	var waits []time.Duration
	events, err := startStream(t.Context(), noWait(&waits), ask)
	if err != nil {
		t.Fatalf("startStream: %v", err)
	}
	ev := <-events
	if !errors.Is(ev.Err, denied) || asked != 1 || len(waits) != 0 {
		t.Fatalf("event %+v, asked %d, waits %v", ev, asked, waits)
	}
}

func TestStartStream_ABusyProviderThatStaysBusyEndsAsTheFailure(t *testing.T) {
	busy := &failure.Failure{Class: failure.ClassRateLimit, Status: 429}
	ask := func() (<-chan llm.StreamEvent, error) {
		return streamOf(llm.StreamEvent{Err: busy, Done: true}), nil
	}
	var waits []time.Duration
	rt := noWait(&waits)
	one := 1
	rt.Limit = &one
	if _, err := startStream(t.Context(), rt, ask); !errors.Is(err, busy) || len(waits) != 1 {
		t.Fatalf("err %v, waits %v", err, waits)
	}
}

func TestStartStream_ALaterFailureIsTheScreensToHandle(t *testing.T) {
	busy := &failure.Failure{Class: failure.ClassNetwork}
	asked := 0
	ask := func() (<-chan llm.StreamEvent, error) {
		asked++
		return streamOf(llm.StreamEvent{Token: "ls"}, llm.StreamEvent{Err: busy, Done: true}), nil
	}
	var waits []time.Duration
	events, err := startStream(t.Context(), noWait(&waits), ask)
	if err != nil {
		t.Fatalf("startStream: %v", err)
	}
	n := 0
	for range events {
		n++
	}
	if asked != 1 || n != 2 {
		t.Fatalf("asked %d, %d events", asked, n)
	}
}

func TestStartStream_ACancelStopsTheForwarding(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	src := make(chan llm.StreamEvent, 1)
	src <- llm.StreamEvent{Token: "a"}
	events, err := startStream(ctx, noWait(new([]time.Duration)), func() (<-chan llm.StreamEvent, error) { return src, nil })
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	// Nobody reads, so the channel closes only if the forwarder sees the
	// cancel; the test runner's own timeout is the failure otherwise.
	for range events {
	}
}
