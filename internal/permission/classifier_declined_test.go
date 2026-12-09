package permission

import (
	"context"
	"testing"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/decision"
	"github.com/rfizzle/llm/failure"
)

func declinedFailure() error {
	return &failure.Failure{
		Class:   failure.ClassDeclined,
		Message: "request was declined by the model's safety system (content_filter)",
	}
}

// A reply the provider declined to give arrives as a failure with its own
// class. It is the model's answer to this evidence, so it is asked once,
// waits for nothing, and is a failure to judge that asks the person.
func TestClassifier_ADeclinedFailureIsARefusalSpendingNoRetryOrWait(t *testing.T) {
	cases := map[string]func() (<-chan llm.StreamEvent, error){
		"terminal stream event": func() (<-chan llm.StreamEvent, error) {
			return eventsOf(llm.StreamEvent{Token: "partial", Err: declinedFailure(), Done: true}), nil
		},
		"request error": func() (<-chan llm.StreamEvent, error) { return nil, declinedFailure() },
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			p := &fakeClassifierProvider{fn: func(int, llm.CompletionOpts) (<-chan llm.StreamEvent, error) { return reply() }}
			cl := NewClassifier(p, ClassifierConfig{Model: "m", Retries: 3})
			s := &sleeps{}
			cl.sleep = s.sleep
			v := cl.Judge(context.Background(), testRequest())
			if v.Decision != Ask || !v.Failed || !v.Refused {
				t.Fatalf("verdict = %+v, want a failed refusal", v)
			}
			if p.calls != 1 || len(s.waits) != 0 {
				t.Fatalf("calls %d, waits %v, want one ask and no wait", p.calls, s.waits)
			}
			plain := Action{Kind: ActionCommand, Command: "go test ./..."}
			if got, _ := ResolveAuto(plain, v); got != Ask {
				t.Errorf("ResolveAuto = %v, want the person asked", got)
			}
			if got, _ := ResolveUnattended(plain, v); got != Deny {
				t.Errorf("ResolveUnattended = %v, want a refusal", got)
			}
		})
	}
}

func TestClassifier_DecisionsBackendTreatsADeclinedFailureAsARefusal(t *testing.T) {
	d := &fakeDecider{fakeClassifierProvider: &fakeClassifierProvider{}, offers: true,
		decide: func(int, context.Context) (decision.Result, error) {
			return decision.Result{}, declinedFailure()
		}}
	cl := NewClassifier(d, ClassifierConfig{Model: "m", Backend: BackendDecisions, Retries: 3})
	s := &sleeps{}
	cl.sleep = s.sleep
	v := cl.Judge(context.Background(), testRequest())
	if v.Decision != Ask || !v.Failed || !v.Refused {
		t.Fatalf("verdict = %+v, want a failed refusal", v)
	}
	if d.decided != 1 || len(s.waits) != 0 {
		t.Fatalf("asked %d times, waits %v", d.decided, s.waits)
	}
}
