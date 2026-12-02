package chat

import (
	"github.com/rfizzle/agentcore/agent"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// contextBook is the session's account of its context window: what the
// provider reported and what the estimator has learned, what the tool
// definitions and the project prompt cost, the usage history, and the
// pressure card and compaction that answer a full window. It is embedded in
// the Model, so its fields are promoted and read as they did when they were
// the Model's own; it is a value, copied with the Model every frame, and its
// pointers are shared by copies exactly as they were on the Model.
type contextBook struct {
	// sessionUp and sessionDown carry the session's token counts from the
	// figure on screen to the figure the session has measured — a step per
	// frame of the spinner. They are the only pair: the running turn's
	// own account is not drawn anywhere, and what it is spending reaches the
	// screen inside these (turnstatus.go, vitals.go).
	sessionUp, sessionDown components.Odometer
	// contextTokens is what the provider last reported the request carrying,
	// and contextReportedAt how long the message list was when that report
	// arrived. The report describes those messages and nothing else, so the
	// accounting estimates whatever joined the list after it and adds that on
	// top: a round that returns 400 KB of tool output has to move the figure
	// the trim reads, and anchoring on the report alone is how it moved it by
	// zero. Zero tokens means nothing has been reported about this
	// conversation and the whole figure is an estimate, which every surface
	// showing it says. The index is only read while contextTokens is
	// non-zero, and the two are written together.
	contextTokens     int64
	contextReportedAt int
	// calibration is what this session has learned about its own estimator
	// from the reports that have arrived, and it scales every estimate the
	// accounting makes once a report has been compared against one. It is the
	// session's, not the conversation's: /clear and a compaction throw away
	// the messages, and neither changes how the model counts them.
	calibration agent.Calibration
	// vitals is the session's per-turn usage history and the burn series
	// behind the rail's sparkline; projectTokens is the estimated
	// size of the project context inside the system prompt, which the
	// occupancy breakdown names separately.
	vitals        vitals
	projectTokens int64
	toolDefTokens int64
	// toolDefs are the tool definitions the context surface itemises the
	// tool category into, and toolDefTokens their total. They start as the
	// wiring's and change when a server joins (mcp.go).
	toolDefs []ToolTokens
	// compacting marks an in-flight /compact request: the streamed
	// response is a summary handled by finishCompact, not conversation text.
	compacting bool
	// compactRun is what a compaction in flight remembers about the
	// conversation it is about to replace, so the receipt it leaves can
	// account for the act the way every other row accounts for one: how full
	// the window was, what the session had spent, and when the request went
	// out (context.go). It is read once and dropped, because none of it can
	// be recovered afterwards — the conversation it describes is gone by the
	// time the summary lands, and a record left standing would be the next
	// compaction's figures. Nil whenever no compaction is running, which is
	// nearly always.
	compactRun *compactStart
	// compactResume marks a compaction the turn asked for rather than the
	// reader: the round tail found the window still full after its trim, so
	// what follows the summary is the request that round was about to send
	// rather than the input.
	compactResume bool
	// autoCompacted is the bound on the compaction a round tail asks for
	// when a trim could not clear the line (context.go): one per crossing,
	// re-armed only by occupancy falling back under the line. Unlike the
	// card's flag it is deliberately not re-armed by a compaction, and the
	// asymmetry is the escalation — the round tail asks once and silently,
	// and where that did not clear the line the card is still put to the
	// reader when the turn ends.
	autoCompacted bool
	// The context-pressure card: the card while it is up, and
	// whether this crossing of the alert threshold has already been
	// answered. The flag is cleared by falling back under the threshold, so
	// the card arrives once per crossing rather than once per turn.
	pressure      *components.PressureCard
	pressureShown bool
}
