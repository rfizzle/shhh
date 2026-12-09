package raw

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/failure"
)

func busyFailure() error {
	return &failure.Failure{Class: failure.ClassRateLimit, Status: 429, RetryAfter: 4 * time.Second}
}

// flaky answers each request from a script: an error, or events. The last
// step repeats.
type flaky struct {
	script []func() (<-chan llm.StreamEvent, error)
	calls  int
}

func (f *flaky) Name() string { return "flaky" }

func (f *flaky) StreamCompletion(context.Context, []llm.Message, llm.CompletionOpts) (<-chan llm.StreamEvent, error) {
	f.calls++
	return f.script[min(f.calls, len(f.script))-1]()
}

func fails(err error) func() (<-chan llm.StreamEvent, error) {
	return func() (<-chan llm.StreamEvent, error) { return nil, err }
}

func answers(tokens ...string) func() (<-chan llm.StreamEvent, error) {
	return func() (<-chan llm.StreamEvent, error) {
		ch := make(chan llm.StreamEvent, len(tokens)+1)
		for _, tok := range tokens {
			ch <- llm.StreamEvent{Token: tok}
		}
		ch <- llm.StreamEvent{Done: true}
		close(ch)
		return ch, nil
	}
}

// newRetry is a Retry whose waits are recorded, not made.
func newRetry(stderr *bytes.Buffer, waits *[]time.Duration) *Retry {
	return &Retry{
		Stderr: stderr,
		Wait: func(_ context.Context, d time.Duration) error {
			*waits = append(*waits, d)
			return nil
		},
	}
}

func TestRun_AWaitedOutFailureIsRetriedAndSaysSo(t *testing.T) {
	p := &flaky{script: []func() (<-chan llm.StreamEvent, error){fails(busyFailure()), answers("ls -la")}}
	var stdout, stderr bytes.Buffer
	var waits []time.Duration
	err := Run(context.Background(), Opts{
		Provider: p, Prompt: "list", Stdout: &stdout, Stderr: &stderr,
		Retry: newRetry(&stderr, &waits),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if stdout.String() != "ls -la\n" || p.calls != 2 {
		t.Fatalf("stdout %q after %d calls", stdout.String(), p.calls)
	}
	// The session's delay rule: the provider's own wait, plus at most a
	// quarter of it.
	if len(waits) != 1 || waits[0] < 4*time.Second || waits[0] > 5*time.Second {
		t.Fatalf("waits = %v, want the provider's 4s and its spread", waits)
	}
	if !strings.Contains(stderr.String(), "asking again in") {
		t.Fatalf("stderr = %q, want the wait said", stderr.String())
	}
}

// A stream that fails before the answer is whole is the same stall: nothing
// has been printed.
func TestRun_AFailureInTheStreamIsRetriedToo(t *testing.T) {
	broken := func() (<-chan llm.StreamEvent, error) {
		ch := make(chan llm.StreamEvent, 2)
		ch <- llm.StreamEvent{Token: "ls "}
		ch <- llm.StreamEvent{Err: &failure.Failure{Class: failure.ClassNetwork}}
		close(ch)
		return ch, nil
	}
	p := &flaky{script: []func() (<-chan llm.StreamEvent, error){broken, answers("pwd")}}
	var stdout, stderr bytes.Buffer
	var waits []time.Duration
	err := Run(context.Background(), Opts{
		Provider: p, Prompt: "where", Stdout: &stdout, Stderr: &stderr,
		Retry: newRetry(&stderr, &waits),
	})
	if err != nil || stdout.String() != "pwd\n" {
		t.Fatalf("err %v, stdout %q", err, stdout.String())
	}
}

func TestRun_ItStopsAtTheConfiguredCountThenReportsTheFailure(t *testing.T) {
	p := &flaky{script: []func() (<-chan llm.StreamEvent, error){fails(busyFailure())}}
	var stdout, stderr bytes.Buffer
	var waits []time.Duration
	r := newRetry(&stderr, &waits)
	two := 2
	r.Limit = &two
	err := Run(context.Background(), Opts{
		Provider: p, Prompt: "list", Stdout: &stdout, Stderr: &stderr, Retry: r,
	})
	if _, ok := failure.As(err); !ok {
		t.Fatalf("err = %v, want the provider's failure", err)
	}
	if p.calls != 3 || len(waits) != 2 || stdout.Len() != 0 {
		t.Fatalf("calls %d, waits %v, stdout %q", p.calls, waits, stdout.String())
	}
}

func TestRun_AFailureWaitingCannotFixIsNotRetried(t *testing.T) {
	for name, err := range map[string]error{
		"rejected": &failure.Failure{Class: failure.ClassAuth, Status: 401},
		"plain":    errors.New("boom"),
	} {
		t.Run(name, func(t *testing.T) {
			p := &flaky{script: []func() (<-chan llm.StreamEvent, error){fails(err)}}
			var stderr bytes.Buffer
			var waits []time.Duration
			got := Run(context.Background(), Opts{
				Provider: p, Prompt: "list", Stdout: &bytes.Buffer{}, Stderr: &stderr,
				Retry: newRetry(&stderr, &waits),
			})
			if got == nil || p.calls != 1 || len(waits) != 0 {
				t.Fatalf("err %v, calls %d, waits %v", got, p.calls, waits)
			}
		})
	}
}

// A caller that names no Retry, the eval suite among them, asks once.
func TestRun_WithoutARetryItAsksOnce(t *testing.T) {
	p := &flaky{script: []func() (<-chan llm.StreamEvent, error){fails(busyFailure()), answers("ls")}}
	if err := Run(context.Background(), Opts{Provider: p, Prompt: "list", Stdout: &bytes.Buffer{}}); err == nil || p.calls != 1 {
		t.Fatalf("err %v after %d calls", err, p.calls)
	}
}

func TestRun_ACancelInTheWaitStopsThere(t *testing.T) {
	p := &flaky{script: []func() (<-chan llm.StreamEvent, error){fails(busyFailure()), answers("ls")}}
	ctx, cancel := context.WithCancel(context.Background())
	var stderr bytes.Buffer
	var waits []time.Duration
	r := newRetry(&stderr, &waits)
	r.Wait = func(ctx context.Context, d time.Duration) error {
		cancel()
		return ctx.Err()
	}
	err := Run(ctx, Opts{Provider: p, Prompt: "list", Stdout: &bytes.Buffer{}, Stderr: &stderr, Retry: r})
	if f, ok := failure.As(err); !ok || f.Class != failure.ClassCancelled || !errors.Is(err, context.Canceled) || p.calls != 1 {
		t.Fatalf("err %v after %d calls", err, p.calls)
	}
}

func TestWait_ReturnsAtOnceWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if err := sleep(ctx, time.Hour); err == nil || time.Since(start) > time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
}
