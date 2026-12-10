package chat

// Stream resume and the cheaper-model fallback. The two paths are
// tested apart because they are apart: a drop has something to keep and never
// re-requests on its own, and a wait has nothing to keep and does.

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/agentcore/meter"
	"github.com/rfizzle/agentcore/retry"
	"github.com/rfizzle/llm"
	"github.com/rfizzle/llm/failure"
	"github.com/rfizzle/llm/pricing"
	"github.com/rfizzle/shhh/internal/observe"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/keys"
)

// resumeModel is a session with two priced models from one provider, so the
// fallback has something honest to name.
func resumeModel(t *testing.T) Model {
	t.Helper()
	table := pricing.NewTable(map[string]pricing.ModelPricing{
		"gpt-4o":      {InputCostPerToken: 0.00001, OutputCostPerToken: 0.00003},
		"gpt-4o-mini": {InputCostPerToken: 0.0000006, OutputCostPerToken: 0.0000024},
		"gpt-4.1":     {InputCostPerToken: 0.000002, OutputCostPerToken: 0.000008},
	})
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}}
	m := New(msgs, mockStream, Wiring{
		Prices:       table,
		ModelName:    "gpt-4o",
		ModelOptions: []string{"gpt-4o", "gpt-4.1", "gpt-4o-mini"},
		SwitchModel:  func(string) {},
	})
	m.providerName = "openai"
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 40})
	return updated.(Model)
}

// streamed puts the model mid-turn with text already on screen.
func streamed(m Model, partial string) Model {
	m.turnOpen = true
	m.turnStarted = time.Now()
	m.setTurnState(stateStreaming)
	m.streaming = partial
	return m
}

// dropEntry finds the stream-drop row in a transcript.
func dropEntry(t *testing.T, m Model) entry {
	t.Helper()
	for _, e := range m.transcript {
		if e.kind == entryStreamDrop {
			return e
		}
	}
	t.Fatalf("no stream-drop row in %d entries", len(m.transcript))
	return entry{}
}

func networkFailure() *failure.Failure {
	return &failure.Failure{
		Class: failure.ClassNetwork, Provider: "openai",
		Message: "unexpected EOF",
	}
}

func TestStreamDrop_KeepsThePartialAndOffersBothWaysOn(t *testing.T) {
	m := streamed(resumeModel(t), "so I'll thread the sentinel through runRound and then")
	updated, _ := m.Update(streamErrMsg{err: networkFailure()})
	next := updated.(Model)

	e := dropEntry(t, next)
	if e.resume.text == "" {
		t.Fatal("the partial reply is the whole point of the row")
	}
	view := stripANSI(next.dropRow(e).View(110))
	for _, want := range []string{
		"stream", "dropped mid-reply", "tokens kept", "partial",
		"…so I'll thread the sentinel", "[g]", "continue from here",
		"[r]", "ask again from scratch", "the partial reply stays",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the row should say %q, got:\n%s", want, view)
		}
	}
	// The classified failure keeps its own row above the offer.
	var failures int
	for _, entry := range next.transcript {
		if entry.kind == entryFailure {
			failures++
		}
	}
	if failures != 1 {
		t.Errorf("the failure is still a row of its own, got %d", failures)
	}
	// Nothing is re-requested behind your back.
	if next.turnState() != stateInput {
		t.Errorf("state = %v, want the input back", next.turnState())
	}
}

func TestStreamDrop_ContinueSendsThePartialBackAsContext(t *testing.T) {
	m := streamed(resumeModel(t), "half a sentence")
	updated, _ := m.Update(streamErrMsg{err: networkFailure()})
	next := updated.(Model)

	before := len(next.agent.Messages())
	next.focusIdx = indexOfKind(t, next, entryStreamDrop)
	resumed, cmd, claimed := next.dropKey(keys.Shown(keys.Row.Resume))
	if !claimed {
		t.Fatal("[g] should be claimed by the focused drop row")
	}
	after := resumed.(Model)
	if cmd == nil {
		t.Fatal("continuing should ask the model")
	}
	if after.turnState() != stateStreaming {
		t.Errorf("state = %v, want streaming", after.turnState())
	}

	msgs := after.agent.Messages()
	if len(msgs) != before+2 {
		t.Fatalf("continuing adds the partial turn and the instruction, got %d new", len(msgs)-before)
	}
	assistant := msgs[len(msgs)-2]
	if assistant.Role != llm.RoleAssistant || assistant.Content != "half a sentence" {
		t.Errorf("the partial should go back as the assistant's own turn, got %+v", assistant)
	}
	if last := msgs[len(msgs)-1]; last.Role != llm.RoleUser || !strings.Contains(last.Content, "Continue it") {
		t.Errorf("the instruction to carry on should follow it, got %+v", last)
	}
	// Taking the offer spends it: the same partial cannot be sent twice.
	if _, _, claimed := after.dropKey(keys.Shown(keys.Row.Resume)); claimed {
		t.Error("a spent offer should stop claiming its key")
	}
	if keys := after.dropKeys(dropEntry(t, after).resume); len(keys) != 0 {
		t.Errorf("a spent offer keeps its words and loses its keys, got %v", keys)
	}
}

func TestStreamDrop_ContinueWithToolCallsResumesTheRound(t *testing.T) {
	m := streamed(resumeModel(t), "reading the file first")
	calls := []llm.ToolCall{{ID: "call_1", Name: "read_file", Arguments: `{"path":"a.go"}`}}
	updated, _ := m.Update(streamErrMsg{err: networkFailure(), calls: calls})
	next := updated.(Model)

	e := dropEntry(t, next)
	if len(e.resume.calls) != 1 {
		t.Fatalf("the finished call should be kept, got %+v", e.resume.calls)
	}
	if !strings.Contains(stripANSI(next.dropRow(e).View(110)), "1 tool call") {
		t.Errorf("the row should count what it kept:\n%s", stripANSI(next.dropRow(e).View(110)))
	}

	next.focusIdx = indexOfKind(t, next, entryStreamDrop)
	resumed, _, claimed := next.dropKey(keys.Shown(keys.Row.Resume))
	if !claimed {
		t.Fatal("[g] should be claimed with tool calls too")
	}
	after := resumed.(Model)
	msgs := after.agent.Messages()
	last := msgs[len(msgs)-1]
	if last.Role != llm.RoleAssistant || len(last.ToolCalls) != 1 {
		t.Fatalf("continuing a call round appends the assistant turn that made them, got %+v", last)
	}
	if last.ToolCalls[0].ID != "call_1" {
		t.Errorf("the call kept should be the call resumed, got %+v", last.ToolCalls[0])
	}
	// No second "carry on" instruction: the calls are the continuation.
	if msgs[len(msgs)-1].Role == llm.RoleUser {
		t.Error("a resumed tool round should not also be nudged in prose")
	}
}

func TestStreamDrop_AskAgainDiscardsThePartial(t *testing.T) {
	m := streamed(resumeModel(t), "half a sentence")
	updated, _ := m.Update(streamErrMsg{err: networkFailure()})
	next := updated.(Model)
	before := len(next.agent.Messages())

	next.focusIdx = indexOfKind(t, next, entryStreamDrop)
	again, cmd, claimed := next.dropKey(keys.Shown(keys.Row.Retry))
	if !claimed {
		t.Fatal("[r] should be claimed by the drop row")
	}
	after := again.(Model)
	if cmd == nil || after.turnState() != stateStreaming {
		t.Fatalf("asking again reopens the turn, state = %v", after.turnState())
	}
	if len(after.agent.Messages()) != before {
		t.Errorf("asking again from scratch adds nothing to the conversation, got %d new",
			len(after.agent.Messages())-before)
	}
}

func TestStreamDrop_FocusOpensOnTheOffer(t *testing.T) {
	m := streamed(resumeModel(t), "half a sentence")
	updated, _ := m.Update(streamErrMsg{err: networkFailure()})
	next := updated.(Model)
	next.invalidateRenderCache()

	focused, _ := next.enterFocusMode()
	after := focused.(Model)
	if after.transcript[after.focusIdx].kind != entryStreamDrop {
		t.Errorf("focus should open on the row holding the way out, got %v",
			after.transcript[after.focusIdx].kind)
	}
}

func rateLimit(after time.Duration) *failure.Failure {
	return &failure.Failure{
		Class: failure.ClassRateLimit, Status: 429, Provider: "openai",
		Message: "Rate limit reached for gpt-4o. Please try again in 20s.", RetryAfter: after,
	}
}

func TestRateLimit_WaitsOnACountdownWithItsBound(t *testing.T) {
	m := streamed(resumeModel(t), "")
	updated, _ := m.Update(streamErrMsg{err: rateLimit(20 * time.Second)})
	next := updated.(Model)

	if next.turnState() != stateRetryWait || next.retry == nil {
		t.Fatalf("a rate limit with nothing to keep should wait, state = %v", next.turnState())
	}
	// The wait the provider named, plus the spread that keeps a fan-out from
	// coming back in step. The spread only ever adds: asking again before
	// the window the provider named has rolled over is the one thing a wait
	// must not do.
	if next.retry.wait < 20*time.Second || next.retry.wait > 25*time.Second {
		t.Errorf("the provider's own wait should be believed, got %v", next.retry.wait)
	}
	block := stripANSI(next.retryWaitBlock(110))
	for _, want := range []string{"▎↻ retry", "openai rate limited", "attempt 1 of 3", "in 2", "[m]", "gpt-4.1", "[ctrl+c]"} {
		if !strings.Contains(block, want) {
			t.Errorf("the wait should say %q, got:\n%s", want, block)
		}
	}
	// The row above it is the classified failure, without a second set of
	// keys answering the same stall.
	e := next.transcript[indexOfKind(t, next, entryFailure)]
	if row := next.failureRow(e); len(row.Keys) != 0 {
		t.Errorf("the stalled row hands its offers to the countdown, got %v", row.Keys)
	}
	// The turn is still in flight, and the input is not taking keys.
	if !next.working() || next.inputLive() {
		t.Errorf("working = %v, inputLive = %v; a wait is a turn with the keyboard", next.working(), next.inputLive())
	}
}

func TestRetryWait_TickResumesWhenTheCountdownRunsOut(t *testing.T) {
	m := streamed(resumeModel(t), "")
	updated, _ := m.Update(streamErrMsg{err: rateLimit(0)})
	next := updated.(Model)
	if next.retry == nil {
		t.Fatal("a rate limit without a named wait still waits")
	}
	// A tick before the deadline redraws and schedules the next one.
	ticked, cmd := next.Update(retryTickMsg{seq: next.retry.seq})
	if cmd == nil || ticked.(Model).turnState() != stateRetryWait {
		t.Fatal("a tick inside the wait keeps waiting")
	}
	// A tick after it sends the request again.
	next.retry.deadline = time.Now().Add(-time.Second)
	fired, cmd := next.Update(retryTickMsg{seq: next.retry.seq})
	after := fired.(Model)
	if after.turnState() != stateStreaming || cmd == nil {
		t.Fatalf("the retry should go out when the countdown runs out, state = %v", after.turnState())
	}
	if after.retry != nil {
		t.Error("the wait is over once the request is out")
	}
	// A tick from a wait that has been superseded changes nothing.
	stale, cmd := after.Update(retryTickMsg{seq: 0})
	if cmd != nil || stale.(Model).turnState() != stateStreaming {
		t.Error("a stale tick should be ignored")
	}
}

func TestRetryWait_CtrlCStopsWithoutLosingTheTurn(t *testing.T) {
	m := streamed(resumeModel(t), "")
	updated, _ := m.Update(streamErrMsg{err: rateLimit(30 * time.Second)})
	next := updated.(Model)
	before := len(next.transcript)

	// Esc has nothing to leave here: the countdown keeps running.
	kept, _ := next.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if kept.(Model).turnState() != stateRetryWait || kept.(Model).retry == nil {
		t.Fatalf("esc must not stop the countdown, state = %v", kept.(Model).turnState())
	}

	// One ctrl+c stops it, arms no quit window, and keeps what the turn did.
	stopped, _ := next.Update(ctrlC)
	after := stopped.(Model)
	if after.turnState() != stateInput || after.retry != nil {
		t.Fatalf("ctrl+c should end the wait, state = %v", after.turnState())
	}
	if after.turnOutcome != components.TurnCancelled {
		t.Errorf("outcome = %v, want cancelled — you stopped it", after.turnOutcome)
	}
	if len(after.transcript) < before {
		t.Error("stopping keeps everything the turn already did")
	}
	if after.armed.open(armQuit) {
		t.Error("a stop opens no quit window: the next ctrl+c is a new first press")
	}
}

func TestRetryWait_BoundIsHonoured(t *testing.T) {
	m := streamed(resumeModel(t), "")
	for i := 1; i <= retry.MaxRetryAttempts; i++ {
		updated, _ := m.Update(streamErrMsg{err: rateLimit(time.Second)})
		m = updated.(Model)
		if m.turnState() != stateRetryWait {
			t.Fatalf("attempt %d should still be waiting, state = %v", i, m.turnState())
		}
		if m.retry.attempt != i {
			t.Fatalf("attempt = %d, want %d", m.retry.attempt, i)
		}
		if !strings.Contains(stripANSI(m.retryWaitBlock(110)), "of 3") {
			t.Error("the bound is stated on every attempt")
		}
		m.setTurnState(stateStreaming)
	}
	// One more failure is past the bound: it becomes an ordinary failure row
	// with its own keys, and the turn ends.
	updated, _ := m.Update(streamErrMsg{err: rateLimit(time.Second)})
	last := updated.(Model)
	if last.turnState() != stateInput || last.retry != nil {
		t.Fatalf("past the bound the turn ends, state = %v", last.turnState())
	}
	e := last.transcript[indexOfKind(t, last, entryFailure)]
	if len(last.failureKeys(e.fail)) == 0 {
		t.Error("the row that reports the bound keeps its own way out")
	}
}

func TestRetryChain_ResetByARequestThatWasAnswered(t *testing.T) {
	m := streamed(resumeModel(t), "")
	updated, _ := m.Update(streamErrMsg{err: rateLimit(time.Second)})
	next := updated.(Model)
	if next.backoff.Attempt() != 1 {
		t.Fatalf("attempt = %d, want 1", next.backoff.Attempt())
	}
	answered, _ := next.Update(tokenMsg{text: "hello"})
	done := answered.(Model)
	if done.backoff.Attempt() != 0 {
		t.Error("a provider that answered ends the stall; the next one gets its own bound")
	}
}

func TestRetryWait_FallbackFinishesOnACheaperModel(t *testing.T) {
	m := streamed(resumeModel(t), "")
	updated, _ := m.Update(streamErrMsg{err: rateLimit(30 * time.Second)})
	next := updated.(Model)
	// Closest cheaper, not cheapest: the turn still has to finish.
	if next.retry.fallback != "gpt-4.1" {
		t.Fatalf("fallback = %q, want the closest cheaper model from the same provider", next.retry.fallback)
	}

	switched, cmd := next.Update(keyPress('m'))
	after := switched.(Model)
	if after.modelName != "gpt-4.1" {
		t.Fatalf("model = %q, want the fallback", after.modelName)
	}
	if after.turnState() != stateStreaming || cmd == nil {
		t.Fatalf("the fallback finishes the turn rather than waiting out a limit it is not under, state = %v", after.turnState())
	}
	// The switch is on the record in the transcript…
	var noted bool
	for _, e := range after.transcript {
		if e.kind == entrySystem && strings.Contains(e.text, "gpt-4.1") {
			noted = true
		}
	}
	if !noted {
		t.Error("switching model mid-turn belongs in the transcript")
	}
	// …and on the bill /stats opens, under the model that answered, so the
	// cost attribution stays honest. The gate is what records a request
	// against the model it went to.
	ledger := meter.New(nil)
	after.wiring.Ledger = ledger
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4o", llm.Usage{PromptTokens: 400, CompletionTokens: 20})
	ledger.Record(meter.Origin{Source: meter.SourceAgent}, "gpt-4.1", llm.Usage{PromptTokens: 100, CompletionTokens: 50})
	var models []string
	for _, r := range after.spendScreenData().Rows {
		if r.Kind == components.SpendModel {
			models = append(models, r.Name)
		}
	}
	if strings.Join(models, ",") != "gpt-4o,gpt-4.1" {
		t.Errorf("/stats should split the spend by model, got %v", models)
	}
}

func TestCheaperModel_ClosestBelowAndNothingInvented(t *testing.T) {
	m := resumeModel(t)
	// Closest cheaper, not cheapest: the turn still has to finish, and the
	// least capable model in the catalog is the one least likely to.
	if got := m.cheaperModel(); got != "gpt-4.1" {
		t.Errorf("cheaperModel = %q, want the closest below gpt-4o", got)
	}
	// Already on the cheapest: nothing to offer.
	m.modelName = "gpt-4o-mini"
	if got := m.cheaperModel(); got != "" {
		t.Errorf("nothing is cheaper than the cheapest, got %q", got)
	}
	// No price for the model in hand: no honest comparison, so no offer.
	m.modelName = "some-local-model"
	if got := m.cheaperModel(); got != "" {
		t.Errorf("an unpriced model has no cheaper, got %q", got)
	}
}

func TestRetryWait_NoFallbackOfferedWhenThereIsNone(t *testing.T) {
	m := resumeModel(t)
	m.modelName = "gpt-4o-mini"
	m = streamed(m, "")
	updated, _ := m.Update(streamErrMsg{err: rateLimit(10 * time.Second)})
	next := updated.(Model)
	if next.retry.fallback != "" {
		t.Fatalf("fallback = %q, want none", next.retry.fallback)
	}
	block := stripANSI(next.retryWaitBlock(110))
	if strings.Contains(block, "[m]") {
		t.Errorf("a key the session cannot honour is not offered:\n%s", block)
	}
	if !strings.Contains(block, "[ctrl+c] stop the turn") || strings.Contains(block, "[esc]") {
		t.Errorf("ctrl+c is always offered, and esc has nothing to leave — a wait you cannot stop is a hang:\n%s", block)
	}
	// And the key does nothing when it is not on the row.
	pressed, _ := next.Update(keyPress('m'))
	if pressed.(Model).turnState() != stateRetryWait {
		t.Error("an unoffered key should not act")
	}
}

func TestCountdownText_WholeSeconds(t *testing.T) {
	for _, tc := range []struct {
		in   time.Duration
		want string
	}{
		{20 * time.Second, "20s"},
		{1500 * time.Millisecond, "2s"},
		{100 * time.Millisecond, "1s"},
		{0, "0s"},
		{75 * time.Second, "1m 15s"},
	} {
		if got := countdownText(tc.in); got != tc.want {
			t.Errorf("countdownText(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCancelledStream_IsNeitherADropNorAWait(t *testing.T) {
	m := streamed(resumeModel(t), "half a sentence")
	updated, _ := m.Update(streamErrMsg{err: &failure.Failure{Class: failure.ClassCancelled}})
	next := updated.(Model)
	for _, e := range next.transcript {
		if e.kind == entryStreamDrop {
			t.Fatal("a stop you asked for is not a stall to recover from")
		}
	}
	if next.retry != nil || next.turnState() != stateInput {
		t.Errorf("a cancellation ends the turn, state = %v", next.turnState())
	}
}

// indexOfKind is the first transcript index holding a kind.
func indexOfKind(t *testing.T, m Model, kind entryKind) int {
	t.Helper()
	for i, e := range m.transcript {
		if e.kind == kind {
			return i
		}
	}
	t.Fatalf("no entry of kind %v in %d entries", kind, len(m.transcript))
	return -1
}

// The session records the wait it draws. The meter is what the person sees;
// the signal is what the count of "which surface is being throttled" is made
// of, and a surface that only drew the wait would be missing from it.
func TestRetryWait_IsOnTheRecord(t *testing.T) {
	type signal struct{ code, reason string }
	var signals []signal
	m := resumeModel(t)
	m.wiring.Observer = observe.Observer{
		Signal: func(_ observe.Pos, code, reason string) {
			signals = append(signals, signal{code, reason})
		},
	}
	updated, _ := streamed(m, "").Update(streamErrMsg{err: rateLimit(time.Second)})
	if updated.(Model).turnState() != stateRetryWait {
		t.Fatal("a rate limit should put the turn on a wait")
	}
	if len(signals) != 1 || signals[0].code != observe.SignalRetry || signals[0].reason != "rate-limit" {
		t.Fatalf("expected one retry signal naming its class, got %+v", signals)
	}
}

// A reply the model stopped writing at its output ceiling. Nothing broke, so
// there is no failure row and no wait — what there is instead is a real
// answer that is not finished, and the offer to have it finished.
func TestCeilingStop_KeepsTheReplyAndOffersToFinishIt(t *testing.T) {
	m := streamed(resumeModel(t), "The first half of the answer")
	updated, _ := m.Update(doneMsg{stop: llm.StopLength})
	next := updated.(Model)

	for _, e := range next.transcript {
		if e.kind == entryFailure {
			t.Error("a ceiling is not a failure and draws no failure row")
		}
	}
	// The answer itself is in the conversation, once, and on screen as the
	// model's own turn.
	msgs := next.agent.Messages()
	last := msgs[len(msgs)-1]
	if last.Role != llm.RoleAssistant || last.Content != "The first half of the answer" {
		t.Fatalf("the reply should be the last message, got %+v", last)
	}
	e := dropEntry(t, next)
	if !e.resume.truncated {
		t.Fatal("the row should know why the reply stopped")
	}
	view := stripANSI(next.dropRow(e).View(110))
	for _, want := range []string{
		"stream", "cut at the output ceiling", "tokens written", "partial",
		"[g]", "continue from here", "the reply is in the conversation",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the row should say %q, got:\n%s", want, view)
		}
	}
	// Asking again from scratch is not on offer: the reply is already
	// standing under the question.
	if strings.Contains(view, "ask again from scratch") {
		t.Errorf("a truncated reply cannot be re-asked from the top:\n%s", view)
	}
	if next.turnState() != stateInput {
		t.Errorf("state = %v, want the input back", next.turnState())
	}
}

// What was typed while the model was answering was typed against an answer
// that is not finished, so it comes back to the input rather than being sent
// past the offer standing on the row.
func TestCeilingStop_SteeringComesBackToTheInput(t *testing.T) {
	m := streamed(resumeModel(t), "The first half of the answer")
	m.steering = []steeringItem{{text: "and check the parser"}}
	updated, _ := m.Update(doneMsg{stop: llm.StopLength})
	next := updated.(Model)

	if len(next.steering) != 0 {
		t.Errorf("the queue should be drained, got %v", next.steering)
	}
	if got := next.input.Value(); !strings.Contains(got, "and check the parser") {
		t.Errorf("the typed message should be back in the input, got %q", got)
	}
	if next.turnState() != stateInput {
		t.Errorf("state = %v, want the input back rather than a second request", next.turnState())
	}
}

func TestCeilingStop_ContinueAsksForTheRestWithoutRepeatingIt(t *testing.T) {
	m := streamed(resumeModel(t), "The first half of the answer")
	updated, _ := m.Update(doneMsg{stop: llm.StopLength})
	next := updated.(Model)

	before := len(next.agent.Messages())
	next.focusIdx = indexOfKind(t, next, entryStreamDrop)
	resumed, cmd, claimed := next.dropKey(keys.Shown(keys.Row.Resume))
	if !claimed {
		t.Fatal("[g] should be claimed by the focused row")
	}
	if cmd == nil {
		t.Fatal("continuing should ask the model")
	}
	after := resumed.(Model)
	msgs := after.agent.Messages()
	// One message, not two: the reply joined the conversation when the turn
	// closed, and sending it again would hand the model two copies of its
	// own words.
	if len(msgs) != before+1 {
		t.Fatalf("continuing a truncated reply adds the instruction alone, got %d new", len(msgs)-before)
	}
	if last := msgs[len(msgs)-1]; last.Role != llm.RoleUser || last.Content != agent.ContinueAfterCeiling {
		t.Fatalf("the instruction should name the ceiling, got %+v", last)
	}
	var assistants int
	for _, msg := range msgs {
		if msg.Role == llm.RoleAssistant && msg.Content == "The first half of the answer" {
			assistants++
		}
	}
	if assistants != 1 {
		t.Errorf("the reply should be in the conversation once, found %d copies", assistants)
	}
}

// A round of tool calls that ended at the ceiling runs what survived and says
// what it lost. There is nothing to offer here — the results come back and
// the model writes on — only the fact that a call it had not finished
// writing was dropped rather than dispatched as half a request.
func TestCeilingStop_ARoundThatLostACallSaysSo(t *testing.T) {
	m := streamed(resumeModel(t), "reading the file first")
	calls := []llm.ToolCall{{ID: "call_1", Name: "read_file", Arguments: `{"path":"a.go"}`}}
	updated, _ := m.Update(toolCallsMsg{calls: calls, stop: llm.StopLength})
	next := updated.(Model)

	var said bool
	for _, e := range next.transcript {
		if e.kind == entrySystem && e.text == agent.TruncatedRoundNotice {
			said = true
		}
		if e.kind == entryStreamDrop {
			t.Error("a round that goes on has nothing to offer and draws no offer")
		}
	}
	if !said {
		t.Error("a round that lost a call should say so in the transcript")
	}
}

// The same case in the session: nothing written, the round's only call cut
// away, and a turn that would otherwise end on silence.
func TestCeilingStop_AnEmptyTruncatedReplySaysWhyTheTurnEnded(t *testing.T) {
	m := streamed(resumeModel(t), "")
	updated, _ := m.Update(doneMsg{stop: llm.StopLength})
	next := updated.(Model)

	var said bool
	for _, e := range next.transcript {
		if e.kind == entrySystem && e.text == agent.TruncatedRoundNotice {
			said = true
		}
		if e.kind == entryStreamDrop {
			t.Error("there is no half sentence to offer to finish")
		}
	}
	if !said {
		t.Error("a turn that ends on nothing should say why")
	}
}

// The key the row does not draw is the key it does not answer. `r` reaches
// the focused row from the cursor whether or not it was hinted, and asking
// the question again over a conversation that already ends in the model's own
// half answer is the one thing a truncated reply must not do.
func TestCeilingStop_RetryIsNotLiveOnATruncatedRow(t *testing.T) {
	m := streamed(resumeModel(t), "The first half of the answer")
	updated, _ := m.Update(doneMsg{stop: llm.StopLength})
	next := updated.(Model)

	before := len(next.agent.Messages())
	next.focusIdx = indexOfKind(t, next, entryStreamDrop)
	after, cmd, claimed := next.dropKey(keys.Shown(keys.Row.Retry))
	if claimed {
		t.Fatal("a key the row does not offer must not be claimed by it")
	}
	if cmd != nil {
		t.Fatal("nothing should have been asked of the model")
	}
	rest := after.(Model)
	if len(rest.agent.Messages()) != before {
		t.Errorf("the conversation should be untouched, gained %d", len(rest.agent.Messages())-before)
	}
	if dropEntry(t, rest).resume.spent {
		t.Error("the continue offer should still stand")
	}
}

func declinedFailure() *failure.Failure {
	return &failure.Failure{Class: failure.ClassDeclined, Provider: "openai", Message: "content filter"}
}

// A reply the provider declined is not a stall to continue: the words that
// streamed before it stay, marked as cut, and the failure card follows them
// with nothing that sends them back.
func TestStreamDrop_ADeclinedReplyIsNotOfferedForContinuing(t *testing.T) {
	m := streamed(resumeModel(t), "I can start with the first step and then")
	calls := []llm.ToolCall{{ID: "call_1", Name: "read_file", Arguments: `{"path":"a.go"}`}}
	before := len(m.agent.Messages())
	updated, _ := m.Update(streamErrMsg{err: declinedFailure(), calls: calls})
	next := updated.(Model)

	drop, fail := indexOfKind(t, next, entryStreamDrop), indexOfKind(t, next, entryFailure)
	if drop >= fail {
		t.Errorf("the cut reply stands above its failure card, got drop at %d and failure at %d", drop, fail)
	}
	e := next.transcript[drop]
	view := stripANSI(next.dropRow(e).View(110))
	for _, want := range []string{"cut when the provider declined", "…I can start with the first step"} {
		if !strings.Contains(view, want) {
			t.Errorf("the cut row should say %q, got:\n%s", want, view)
		}
	}
	if len(e.resume.calls) != 0 {
		t.Errorf("a declined reply's finished calls are not kept to run, got %+v", e.resume.calls)
	}
	if offers := next.dropKeys(e.resume); len(offers) != 0 {
		t.Errorf("a declined reply offers no continue or retry, got %v", offers)
	}
	next.focusIdx = drop
	if _, _, claimed := next.dropKey(keys.Shown(keys.Row.Resume)); claimed {
		t.Error("[g] must not continue a declined reply")
	}
	card := stripANSI(next.failureCardFor(next.transcript[fail], rowUnselected).View(110))
	if !strings.Contains(card, "declined") {
		t.Errorf("the card should say the provider declined the request:\n%s", card)
	}
	if next.retry != nil || next.turnState() != stateInput {
		t.Errorf("a declined reply is never waited out: retry=%v state=%v", next.retry, next.turnState())
	}
	if len(next.agent.Messages()) != before {
		t.Error("nothing of a declined reply joins the conversation")
	}
}

func TestStreamDrop_ADeclinedFailureOffersNoResend(t *testing.T) {
	m := resumeModel(t)
	m.wiring.SwitchProvider = func(string) error { return nil }
	for _, o := range m.failureKeys(declinedFailure()) {
		if strings.Contains(o.Label, "again") || strings.Contains(o.Label, "continue") {
			t.Errorf("a declined failure offers %q, which sends the same request", o.Label)
		}
	}
}

func TestStreamDrop_ADeclinedReplyWithNoTextDrawsOnlyTheCard(t *testing.T) {
	m := streamed(resumeModel(t), "")
	calls := []llm.ToolCall{{ID: "call_1", Name: "read_file", Arguments: `{"path":"a.go"}`}}
	updated, _ := m.Update(streamErrMsg{err: declinedFailure(), calls: calls})
	next := updated.(Model)
	for _, e := range next.transcript {
		if e.kind == entryStreamDrop {
			t.Fatal("no words were cut, so there is no cut row")
		}
	}
	indexOfKind(t, next, entryFailure)
	if next.retry != nil {
		t.Error("a declined reply is never waited out")
	}
}
