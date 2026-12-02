package chat

import (
	"github.com/rfizzle/shhh/internal/subagent"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// childState is what the session holds about its child agents: the asks
// they have queued, the child the screen is attached to, and the agent
// manager. It is embedded in the Model, so its fields are promoted and read
// as they did when they were the Model's own; it is a value, copied with the
// Model every frame, and its maps and pointers are shared by copies exactly
// as they were on the Model.
type childState struct {
	childAsks []*subagent.Ask
	// childBlast is each queued request's resolved blast-radius block, taken
	// when the request arrives. It is stashed for the reason approval.blast is:
	// a card is rebuilt every frame, and resolving one of these inside a
	// render would stat the filesystem and shell out to git on every frame a
	// child spends waiting for an answer (radius.go).
	childBlast map[*subagent.Ask]blastRadius
	// Sub-agent management and steering: attachedTo focuses the chat
	// surface on a child ("" = orchestrator); childViews holds each child's
	// mirrored transcript and scroll state so attach/detach loses nothing;
	// agentList is the open agent manager, killConfirm/killTargets its armed
	// stop confirmation — the names a kill is handed, which are a list
	// because a stop over a group row reaches every child under it — and
	// answerAgent the row whose approval is being answered over the list
	// rather than inside the child.
	attachedTo  string
	childViews  map[string]*childView
	parentView  viewState
	agentList   *components.AgentList
	killConfirm *components.StopConfirm
	killTargets []string
	answerAgent string
}

// pendingAskFor is the approval this agent is waiting on, if the session
// still holds it.
func (c childState) pendingAskFor(name string) *subagent.Ask {
	for _, ask := range c.childAsks {
		if ask.Agent == name {
			return ask
		}
	}
	return nil
}

// othersWaiting counts the agents with a request queued that the surface in
// front of the reader is not showing: attached, every child but the one whose
// transcript this is. It counts agents and not requests, because what the
// rail is telling the reader is that somebody else is stopped — a child that
// queued two calls is one agent to go and see
// (docs/interface/surfaces.md#the-agent-manager).
func (c childState) othersWaiting() int {
	if c.attachedTo == "" {
		return 0
	}
	seen := map[string]bool{}
	for _, ask := range c.childAsks {
		if ask.Agent != c.attachedTo {
			seen[ask.Agent] = true
		}
	}
	return len(seen)
}

// forgetChildBlast drops the stashed blocks of requests that have left the
// queue. Their readings describe a decision nobody can make any more, and a
// session that answers a hundred of them should not still be holding a
// hundred of these.
func (c *childState) forgetChildBlast(asks ...*subagent.Ask) {
	for _, a := range asks {
		delete(c.childBlast, a)
	}
}
