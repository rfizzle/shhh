package permission

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/rfizzle/shhh/internal/calltier"
	"github.com/rfizzle/shhh/internal/safety"
	"github.com/rfizzle/shhh/internal/structural"
	"github.com/rfizzle/shhh/internal/tools"
	"github.com/rfizzle/shhh/internal/web"
)

// Tier is the security tier one tool call sits at.
type Tier int

const (
	// TierRead runs without a decision, through the dispatcher that has no
	// case for anything else.
	TierRead Tier = iota
	// TierWrite changes the tree, and is answered the way an edit is.
	TierWrite
	// TierCommand runs a program or reaches past the tree, and is answered
	// by its own kind; an edit grant never answers it.
	TierCommand
)

// String is the tier's name, for a test's failure message and a log line.
func (t Tier) String() string {
	switch t {
	case TierWrite:
		return "write"
	case TierCommand:
		return "command"
	}
	return "read"
}

// Classified is what the classifier says about one call.
type Classified struct {
	// Tier is the call's tier, which is a property of the call and never of
	// the surface asking.
	Tier Tier
	// Action is what the policy is asked about: the kind the tier is
	// answered as, the command line the call stands for — the command a
	// command runs, the line a git write stands for — and, for a command,
	// whether the safety table flags it, and for a fetch, the reading of its
	// host. The path an edit names and the host a fetch leaves for are the
	// surface's to fill in, read by its own previewer.
	Action Action
	// Gated is whether the call is put to a decision: it sits above the read
	// tier and the surface has an answer for it.
	Gated bool
	// AfterRedirect is whether a command is one the surface already answered
	// with the editor and is now running as it always did.
	AfterRedirect bool
}

// errInvalidCommand is the error a command call with no command in it is
// classified with, in the words every surface has always skipped one with.
var errInvalidCommand = errors.New("invalid command arguments")

// Answers is a surface's statement of what it holds, which is the one thing
// about a call the classifier cannot read off the name.
type Answers struct {
	// Has reports whether the surface has an answer for a call to name at
	// all: what it registered, and the cards or rules it can answer one with.
	// Nil has none.
	Has func(name string) bool
	// Command reads a call to a tool the surface holds that starts a program
	// of its own, or types into one, the way the process tool does: ok is
	// false for any other name, gated is whether this call is put to a
	// decision, the contribution is the line the call stands for — a start's
	// command, or the text typed, marked as typed — and err is a call that
	// names nothing to run or type. Nil is a surface that holds no such tool.
	// It is the tool's own reading, handed in by the surface that registered
	// it, because the package that owns it cannot be imported from here.
	Command func(name string, args json.RawMessage) (c calltier.Contribution, gated, ok bool, err error)
	// Redirects is the surface's memory of the commands it has answered with
	// the editor. Nil is a surface that answers none.
	Redirects *Redirects
}

func (a Answers) has(name string) bool { return a.Has != nil && a.Has(name) }

// ClassifyCall is the one reading of which tier a tool call sits at and what
// the policy is asked about it. Every surface that puts a call to a decision —
// the session's card, a scripted run, a served session's gate, a child — asks
// it rather than reading the tier off a chain of names of its own, because a
// second copy of that reading agrees on the day it is written and the next
// tool that has to be answered for is added to whichever copy the author was
// looking at.
//
// What the surface holds decides only two things: whether a call above the
// read tier is gated, and whether a name the classifier does not know sits at
// the command tier, as the strictest kind there is, or at the read tier, where
// the dispatcher answers it as a tool that does not exist. It never lowers the
// tier of a name the classifier knows.
//
// The error is a call whose arguments say nothing the policy could be asked
// about — a command with no command, a start that names nothing — and the
// tier and kind are still set beside it, so a surface that answers the
// containment refusal ahead of the arguments can still do so.
// See docs/capabilities/approvals-and-safety.md#one-classifier-names-a-calls-tier.
func ClassifyCall(name string, args json.RawMessage, answers Answers) (Classified, error) {
	has := answers.has(name)
	c, err := classify(name, args, has, answers.Command, answers.Redirects)
	c.Gated = has && c.Tier != TierRead
	return c, err
}

// classify is the table itself. The order is the order of precedence, and
// the names it knows are the ones whose tier does not depend on the surface.
func classify(name string, args json.RawMessage, has bool,
	starts func(string, json.RawMessage) (calltier.Contribution, bool, bool, error), redirects *Redirects) (Classified, error) {
	switch {
	case name == tools.ExecCommandName:
		c := Classified{Tier: TierCommand, Action: Action{Kind: ActionCommand}}
		var a struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(args, &a); err != nil || strings.TrimSpace(a.Command) == "" {
			return c, errInvalidCommand
		}
		// The line as the model wrote it: a surface that runs a trimmed one
		// trims it itself, and the safety table reads each line trimmed
		// either way.
		c.Action.Command = a.Command
		// A line a backslash continues is read as written and as a shell joins
		// it, each on its own: a word either shows is judged.
		// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
		c.Action.Also = safety.OtherReadings(a.Command)
		c.Action.SafetyFlagged = Flagged(c.Action.Readings())
		// A shape that cannot finish is answered, not run: the same line
		// started as a process is the call that works. The person's own /run
		// and ! never come here.
		if tools.LongRunning(a.Command) {
			return c, tools.LongRunningError{}
		}
		// An edit written as a command is answered once with the editor; the
		// same line sent again runs. Asking does not spend the answer: the
		// surface that gives it to the model says so (Redirects.Spent).
		// See docs/capabilities/coding-agent.md#the-built-in-tools-come-before-the-shell.
		after, err := redirects.read(a.Command)
		if err != nil {
			return c, err
		}
		c.AfterRedirect = after
		return c, nil
	case starts != nil && claims(starts, name, args):
		// A background call's tier is its verb's: a start launches a command
		// and is answered as one, text typed into what is running is answered
		// as one too, and the verbs that only read what is already running
		// are reads. Its kind is a command whichever verb it is, so a surface
		// asked to answer a call that is not one says so in the tool's own
		// words. Typed text is the line the model wrote, marked, so the
		// refusing rules read it as a line and the standing allows
		// (Action.AllowLine) do not.
		// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
		got, gated, _, err := starts(name, args)
		c := Classified{Tier: TierRead, Action: Action{Kind: ActionCommand}}
		if gated {
			c.Tier = TierCommand
		}
		if err != nil {
			return c, err
		}
		c.Action.Command = got.Line
		c.Action.Typed = got.Typed
		c.Action.Earlier = got.Earlier
		c.Action.Also = got.Also
		c.Action.Env = got.Env
		// Typed text is read for the bytes a terminal acts on as well, and the
		// flag is what puts it to a person under every grant and refuses it
		// unattended: one place, so both doors get it.
		if got.Typed {
			for _, reading := range c.Action.Readings() {
				if len(safety.CheckTyped(reading)) > 0 {
					c.Action.SafetyFlagged = true
				}
			}
		} else {
			c.Action.SafetyFlagged = Flagged(c.Action.Readings())
		}
		return c, nil
	case declared(name):
		// A tool whose package declared its tier beside its definition
		// (calltier): the tier and kind come from the declaration, and what
		// the call adds to the action from the package that owns the tool. A
		// web fetch carries the reading every surface asks alike, so a host
		// is judged alike wherever the fetch was made; the writing half of
		// git carries the line it stands for, so a deny-list entry for `git
		// commit` refuses the commit verb by the match the command path uses.
		// See docs/capabilities/approvals-and-safety.md#the-writing-half-of-git-is-a-tool-too.
		return fromDeclaration(registry[name], name, args), nil
	case has:
		// A name only the surface knows — a server's tool, a child, a memory,
		// a question — that the surface has an answer for. It is the
		// strictest kind: asked in every mode that asks, refused in the two
		// that write nothing.
		return Classified{Tier: TierCommand, Action: Action{Kind: ActionOther}}, nil
	}
	// Not ActionEdit, which is the zero kind: a read-tier call is never put
	// to the policy, and one that somehow was would be asked about rather
	// than answered as an edit.
	return Classified{Tier: TierRead, Action: Action{Kind: ActionOther}}, nil
}

// Flagged reports whether the safety table flags any reading of a command, each
// read as a text of its own so a quote one leaves open hides nothing from the
// next. A start with no command reads as nothing, as it did.
func Flagged(readings []string) bool {
	for _, reading := range readings {
		if len(safety.Check(reading)) > 0 {
			return true
		}
	}
	return false
}

// registry is every tool's declared tier, built from what each package that
// defines a tool declares beside it. Building it refuses a tool with no tier,
// so one cannot be added without.
var registry = calltier.Must(tools.Tiers(), web.Tiers(), structural.Tiers())

func declared(name string) bool {
	_, ok := registry[name]
	return ok
}

// fromDeclaration is the classification a declared tool's call stands for.
func fromDeclaration(d calltier.Declaration, name string, args json.RawMessage) Classified {
	c := Classified{Tier: TierCommand}
	if d.Tier == calltier.Write {
		c.Tier = TierWrite
	}
	got := d.Read(name, args)
	switch d.Kind {
	case calltier.Fetch:
		c.Action.Kind = ActionFetch
		c.Action.Reading, _ = got.Reading.(web.Reading)
	case calltier.Run:
		c.Action.Kind = ActionCommand
		c.Action.Command = got.Line
	default:
		c.Action.Kind = ActionEdit
		c.Action.Path = got.Path
		if len(got.Paths) > 1 {
			c.Action.Paths = got.Paths
		}
		c.Action.Command = got.Line
	}
	return c
}

// claims reports whether a surface's start reader reads name as its own.
func claims(starts func(string, json.RawMessage) (calltier.Contribution, bool, bool, error), name string, args json.RawMessage) bool {
	_, _, ok, _ := starts(name, args)
	return ok
}
