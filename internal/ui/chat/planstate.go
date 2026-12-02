package chat

import (
	"github.com/rfizzle/shhh/internal/plan"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// planState is the plan-approval card and the plan it approved. It is
// embedded in the Model, so its fields are promoted and read as they did
// when they were the Model's own; it is a value, copied with the Model every
// frame, and planRun is a pointer exactly as it was on the Model.
type planState struct {
	// planChoice is the focused row of the plan-approval prompt.
	planChoice int
	// The armed plan: planDoc is the planning response parsed into
	// steps, planFacts and planDetail the radius line computed from it. All
	// three are resolved once, when the prompt opens, because pricing the
	// plan asks git about every file it names.
	planDoc    plan.Plan
	planFacts  []components.PlanFact
	planDetail string
	// planRun is the plan the user approved, for as long as it is being
	// carried out: it numbers the transcript's steps, fills the
	// rail's PLAN block and answers /plan. Nil when no plan is running.
	planRun *planRun
	// planned is the durable record the last approval wrote: the plan, what
	// was asked for, and the handles of what the research kept. It is kept on
	// the model rather than only in the store because it is what a session
	// boundary carries over, and a boundary crossed by a session with no
	// store still has a plan to carry
	// (docs/capabilities/coding-agent.md#an-approved-plan-is-an-artifact).
	planned plan.Record
}

// clearPlan drops the armed plan once the prompt is answered, so nothing
// stale can be rendered or saved by a later keystroke.
func (p *planState) clearPlan() {
	p.planDoc = plan.Plan{}
	p.planFacts, p.planDetail = nil, ""
}
