package permission

import (
	"errors"
	"fmt"

	"github.com/rfizzle/shhh/internal/safety"
)

// A run that says its machine is disposable — a throwaway container that is
// itself the containment — is lifted from the refusals that exist only
// because nobody is there to answer for this machine, and from nothing else.
// Which those are is decided here, so the surface that parses the flag only
// hands the answer on.
// See docs/capabilities/headless.md#a-throwaway-machine-can-be-said-so.

// DisposableHost is what a run's --disposable is refused on: the flags beside
// it, the configuration, where the process was started from, and whether
// this machine has a mechanism that can contain a command.
type DisposableHost struct {
	// Print is a run with nobody in front of it, and Answered one given
	// --yes or --mode auto.
	Print, Answered bool
	// Sandbox is --sandbox; RequireSandbox is --require-sandbox or
	// sandbox.require.
	Sandbox, RequireSandbox bool
	// FromSession is a process a session's command started.
	FromSession bool
	// Contained names the containment mechanism this machine can use, ""
	// for none. It is asked last, because asking runs a probe; nil is none.
	Contained func() string
}

// Refusal is why the flag cannot be honoured here, or nil where it can. Each
// is one sentence, and the run does not start on any of them.
func (h DisposableHost) Refusal() error {
	switch {
	case !h.Print:
		return errors.New("--disposable is for a run with nobody in front of it: pass it with --print")
	case !h.Answered:
		return errors.New("--disposable needs --yes or --mode auto: without one of them every command it would let through is still refused, so the flag would change nothing")
	case h.Sandbox:
		return errors.New("--disposable says this machine is already the containment and --sandbox asks for another one: pass one or the other")
	case h.RequireSandbox:
		return errors.New("--disposable says this machine is the containment and --require-sandbox or sandbox.require asks for a mechanism to contain commands on it: drop one of the two")
	case h.FromSession:
		return errors.New("--disposable is refused in a command a shhh session started: it would take that command outside the rules of the session that ran it")
	}
	if h.Contained != nil {
		if m := h.Contained(); m != "" {
			return fmt.Errorf("--disposable is refused because this machine can contain commands (%s), so it is not the throwaway the flag describes: drop the flag, or run inside the container", m)
		}
	}
	return nil
}

// DisposableNotice is a disposable run's first line on stderr: the setting
// changes what is refused, so whoever reads the log is told before anything
// else is.
const DisposableNotice = "» disposable: this machine is treated as a throwaway container — the working scope is the whole filesystem " +
	"and commands the safety rules flag are answered by the run's flags; the deny mask, shhh's own files, what trust covers, " +
	"`shhh trust`, a force push and another disposable run stay refused"

// unattendedRefusal is the clause a safety-flagged command is refused with
// in a run with nobody to ask, after the risks it matched.
const unattendedRefusal = "safety-flagged commands require interactive approval"

// beyondRefusal is that clause for a row a disposable run still refuses.
const beyondRefusal = "this reaches past this machine, and nobody here can answer for it"

// SafetyAnswer is what the safety table says about one command a run with
// nobody in front of it was sent.
type SafetyAnswer struct {
	// Risks are the rows that refuse it, empty where none does, and Refusal
	// the clause the model reads after them.
	Risks   []string
	Refusal string
	// Lifted says a row matched that the disposable setting hands to the
	// run's own answer — --yes or the classifier — instead of refusing.
	Lifted bool
}

// UnattendedSafety reads a command against the safety table for a run with
// nobody to ask. Every row refuses it, unless the run says its machine is
// disposable: then only a row whose danger reaches past this machine does,
// read across every command on every line so a local row first on a line
// cannot hide one behind it.
func UnattendedSafety(command string, disposable bool) SafetyAnswer {
	return unattendedSafety(command, disposable, safety.Check)
}

// UnattendedTypedSafety is UnattendedSafety for text typed into a running
// program, which is also refused for bytes the terminal acts on. That is not
// a danger that stays on this machine or leaves it, so a disposable machine
// does not lift it: nobody can say what the program will read.
func UnattendedTypedSafety(text string, disposable bool) SafetyAnswer {
	if risks := safety.CheckTyped(text); len(risks) > 0 && risks[0].Risk == safety.ControlRisk {
		return unattendedSafety(text, false, safety.CheckTyped)
	}
	return unattendedSafety(text, disposable, safety.Check)
}

// UnattendedReadingsSafety is UnattendedTypedSafety for every reading of
// typed text, each read as a text of its own: the first reading that refuses
// is the answer, and a row is lifted only where no reading refuses.
func UnattendedReadingsSafety(readings []string, disposable bool) SafetyAnswer {
	return unattendedEach(readings, disposable, UnattendedTypedSafety)
}

// UnattendedCommandSafety is UnattendedSafety for every reading of a command a
// backslash continues, by the same rule: the first reading that refuses is the
// answer, and a row is lifted only where no reading refuses.
func UnattendedCommandSafety(readings []string, disposable bool) SafetyAnswer {
	return unattendedEach(readings, disposable, UnattendedSafety)
}

func unattendedEach(readings []string, disposable bool, read func(string, bool) SafetyAnswer) SafetyAnswer {
	var answer SafetyAnswer
	for _, reading := range readings {
		got := read(reading, disposable)
		if len(got.Risks) > 0 {
			return got
		}
		answer.Lifted = answer.Lifted || got.Lifted
	}
	return answer
}

func unattendedSafety(command string, disposable bool, check func(string) []safety.Warning) SafetyAnswer {
	warnings := check(command)
	if len(warnings) == 0 {
		return SafetyAnswer{}
	}
	refusal := unattendedRefusal
	if disposable {
		warnings = safety.Beyond(safety.Findings(command))
		if len(warnings) == 0 {
			return SafetyAnswer{Lifted: true}
		}
		refusal = beyondRefusal
	}
	risks := make([]string, 0, len(warnings))
	for _, w := range warnings {
		risks = append(risks, w.Risk)
	}
	return SafetyAnswer{Risks: risks, Refusal: refusal}
}
