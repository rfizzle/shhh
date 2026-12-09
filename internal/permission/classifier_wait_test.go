package permission

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/decision"
	"github.com/rfizzle/llm/failure"
)

// sleeps records the waits a classifier asked for instead of making them.
type sleeps struct {
	waits []time.Duration
}

func (s *sleeps) sleep(_ context.Context, d time.Duration) error {
	s.waits = append(s.waits, d)
	return nil
}

func busy(after time.Duration) error {
	return &failure.Failure{Class: failure.ClassOverloaded, Status: 529, RetryAfter: after}
}

// A busy provider is waited out before the next attempt: for as long as it
// named when it named one, else a short doubling backoff, and never past the
// bound a held card allows.
func TestClassifier_WaitsOutABusyProviderBeforeTheNextAttempt(t *testing.T) {
	cases := []struct {
		name    string
		after   time.Duration
		retries int
		want    []time.Duration
	}{
		{"the provider's wait", 3 * time.Second, 1, []time.Duration{3 * time.Second}},
		{"an hour is bounded", time.Hour, 1, []time.Duration{maxClassifierWait}},
		{"no wait named backs off", 0, 3, []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}},
		{"backoff is bounded", 0, 5, []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, maxClassifierWait, maxClassifierWait}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &fakeClassifierProvider{fn: func(int, llm.CompletionOpts) (<-chan llm.StreamEvent, error) {
				return nil, busy(c.after)
			}}
			cl := NewClassifier(p, ClassifierConfig{Model: "m", Retries: c.retries})
			s := &sleeps{}
			cl.sleep = s.sleep
			v := cl.Judge(context.Background(), testRequest())
			if v.Decision != Ask || !v.Failed {
				t.Fatalf("a busy provider that stays busy must fail closed, got %+v", v)
			}
			if p.calls != c.retries+1 {
				t.Fatalf("attempts = %d, want %d", p.calls, c.retries+1)
			}
			if !slices.Equal(s.waits, c.want) {
				t.Fatalf("waits = %v, want %v (none after the last attempt)", s.waits, c.want)
			}
		})
	}
}

func TestClassifier_AnAnswerAfterTheWaitIsTheVerdict(t *testing.T) {
	p := &fakeClassifierProvider{fn: func(attempt int, _ llm.CompletionOpts) (<-chan llm.StreamEvent, error) {
		if attempt == 1 {
			return nil, busy(2 * time.Second)
		}
		return eventsOf(decisionCall(`{"decision":"allow","reason":"ok"}`)), nil
	}}
	cl := NewClassifier(p, ClassifierConfig{Model: "m", Retries: 1})
	s := &sleeps{}
	cl.sleep = s.sleep
	v := cl.Judge(context.Background(), testRequest())
	if v.Decision != Allow || v.Failed {
		t.Fatalf("verdict = %+v", v)
	}
	if !slices.Equal(s.waits, []time.Duration{2 * time.Second}) {
		t.Fatalf("waits = %v", s.waits)
	}
}

// A failure waiting cannot fix spends no wait, and a decline by the
// provider's filter, whether it arrives as a failure or as a refusal stop,
// fails closed to a person's card or an unattended refusal.
func TestClassifier_ANonRecoverableFailureSpendsNoWait(t *testing.T) {
	for name, err := range map[string]error{
		"rejected": &failure.Failure{Class: failure.ClassAuth, Status: 401},
		"plain":    errors.New("boom"),
	} {
		t.Run(name, func(t *testing.T) {
			p := &fakeClassifierProvider{fn: func(int, llm.CompletionOpts) (<-chan llm.StreamEvent, error) {
				return nil, err
			}}
			cl := NewClassifier(p, ClassifierConfig{Model: "m", Retries: 2})
			s := &sleeps{}
			cl.sleep = s.sleep
			v := cl.Judge(context.Background(), testRequest())
			if v.Decision != Ask || !v.Failed {
				t.Fatalf("must fail closed, got %+v", v)
			}
			if len(s.waits) != 0 {
				t.Fatalf("a failure waiting cannot fix spent waits %v", s.waits)
			}
			plain := Action{Kind: ActionCommand, Command: "go test ./..."}
			if got, _ := ResolveUnattended(plain, v); got != Deny {
				t.Errorf("ResolveUnattended = %v, want a refusal", got)
			}
			if got, _ := ResolveAuto(plain, v); got != Ask {
				t.Errorf("ResolveAuto = %v, want the person asked", got)
			}
		})
	}
}

// A session that ends while the classifier waits stops the wait and the
// attempts.
func TestClassifier_ACancelDuringTheWaitStopsAtOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := &fakeClassifierProvider{fn: func(int, llm.CompletionOpts) (<-chan llm.StreamEvent, error) {
		return nil, busy(time.Hour)
	}}
	cl := NewClassifier(p, ClassifierConfig{Model: "m", Retries: 3})
	cl.sleep = func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	}
	v := cl.Judge(ctx, testRequest())
	if v.Decision != Ask || !v.Failed {
		t.Fatalf("verdict = %+v", v)
	}
	if p.calls != 1 {
		t.Fatalf("a cancel in the wait must not attempt again, got %d attempts", p.calls)
	}
}

func TestSleepContext_ReturnsAtOnceWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if err := sleepContext(ctx, time.Hour); err == nil || time.Since(start) > time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
	if err := sleepContext(context.Background(), time.Millisecond); err != nil {
		t.Fatalf("a finished wait = %v", err)
	}
}

func TestClassifier_DecisionsBackendWaitsOutABusyProvider(t *testing.T) {
	d := &fakeDecider{fakeClassifierProvider: &fakeClassifierProvider{}, offers: true,
		decide: func(attempt int, _ context.Context) (decision.Result, error) {
			if attempt == 1 {
				return decision.Result{}, busy(time.Hour)
			}
			return predicate(0.9), nil
		}}
	cl := NewClassifier(d, ClassifierConfig{Model: "m", Backend: BackendDecisions, Retries: 1})
	s := &sleeps{}
	cl.sleep = s.sleep
	v := cl.Judge(context.Background(), testRequest())
	if v.Failed || v.Decision != Allow {
		t.Fatalf("verdict = %+v", v)
	}
	if !slices.Equal(s.waits, []time.Duration{maxClassifierWait}) {
		t.Fatalf("waits = %v", s.waits)
	}

	// A failure waiting cannot fix spends none and still fails closed.
	d = &fakeDecider{fakeClassifierProvider: &fakeClassifierProvider{}, offers: true,
		decide: func(int, context.Context) (decision.Result, error) {
			return decision.Result{}, &failure.Failure{Class: failure.ClassAuth, Status: 401}
		}}
	cl = NewClassifier(d, ClassifierConfig{Model: "m", Backend: BackendDecisions, Retries: 1})
	s = &sleeps{}
	cl.sleep = s.sleep
	if v := cl.Judge(context.Background(), testRequest()); v.Decision != Ask || !v.Failed || len(s.waits) != 0 {
		t.Fatalf("verdict = %+v, waits %v", v, s.waits)
	}
}
