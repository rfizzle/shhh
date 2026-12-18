//go:build !windows

package process

import (
	"encoding/json"
	"strings"
	"testing"
)

func signalCall(name, sig string) string {
	raw, _ := json.Marshal(map[string]string{"action": "signal", "name": name, "signal": sig})
	return string(raw)
}

func startCallJSON(name, command string, pty bool) string {
	raw, _ := json.Marshal(map[string]any{"action": "start", "name": name, "command": command, "pty": pty})
	return string(raw)
}

func running(t *testing.T, s *Supervisor, name string) bool {
	t.Helper()
	return strings.Contains(execute(t, s, `{"action":"status","name":"`+name+`"}`), ": running")
}

// An interrupt reaches a program that handles it, and the program goes on
// running: the session keeps what it started.
func TestSignal_AnInterruptIsHandledAndTheProcessLives(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, startCallJSON("trap", `trap "echo got-int" INT; echo ready; while :; do sleep 0.1; done`, false))
	waitFor(t, "the trap to be set", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"trap"}`), "ready")
	})
	if got := execute(t, s, signalCall("trap", "interrupt")); got != "sent interrupt to trap" {
		t.Fatalf("result = %q", got)
	}
	waitFor(t, "the handler to run", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"trap"}`), "got-int")
	})
	if !running(t, s, "trap") {
		t.Fatal("an interrupt the program handles must leave it running")
	}
}

// A terminate ends a program that does not trap it.
func TestSignal_ATerminateEndsAProcessThatDoesNotTrapIt(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, startCallJSON("plain", `sleep 30`, false))
	if got := execute(t, s, signalCall("plain", "terminate")); got != "sent terminate to plain" {
		t.Fatalf("result = %q", got)
	}
	waitFor(t, "the process to exit", func() bool { return !running(t, s, "plain") })
	if got := execute(t, s, `{"action":"status","name":"plain"}`); !strings.Contains(got, "exited") {
		t.Fatalf("status = %q", got)
	}
}

// On a terminal the interrupt is the character a person's Ctrl-C types: the
// terminal signals what is in the foreground, the shell is left at its prompt.
func TestSignal_AnInterruptOnATerminalReturnsTheShellToItsPrompt(t *testing.T) {
	s := newTestSupervisor(t, nil)
	if _, err := s.Execute(json.RawMessage(startCallJSON("tty", "sh -i", true))); err != nil {
		t.Skipf("no pseudo-terminal on this host (%v)", err)
	}
	typeInto(t, s, "tty", "sleep 30\n")
	waitFor(t, "the shell to take the line", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"tty"}`), "sleep 30")
	})
	execute(t, s, signalCall("tty", "interrupt"))
	typeInto(t, s, "tty", "echo alive-$((1+1))\n")
	waitFor(t, "the shell to answer without waiting out the sleep", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"tty"}`), "alive-2")
	})
	if !running(t, s, "tty") {
		t.Fatal("the shell must still be running")
	}
}

func TestSignal_Refusals(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, startCallJSON("gone", `true`, false))
	waitFor(t, "the process to exit", func() bool { return !running(t, s, "gone") })
	execute(t, s, startCallJSON("live", `sleep 30`, false))

	for _, tc := range []struct{ name, args, want string }{
		{"an unknown name", signalCall("ghost", "interrupt"), `no process named "ghost" this session`},
		{"an exited process", signalCall("gone", "interrupt"), `process "gone" has exited`},
		{"a bad signal", signalCall("live", "hangup"), `unknown signal "hangup" (valid: interrupt, terminate)`},
		{"a number", signalCall("live", "9"), `unknown signal "9" (valid: interrupt, terminate)`},
		{"no signal", `{"action":"signal","name":"live"}`, `signal is required (valid: interrupt, terminate)`},
		{"no name", `{"action":"signal","signal":"interrupt"}`, `name is required`},
	} {
		err := executeErr(t, s, tc.args)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", tc.name, err, tc.want)
		}
	}
	if !running(t, s, "live") {
		t.Error("a refused signal must leave the process alone")
	}
}

// A process whose wrap made it a container engine's client is not reached by a
// signal to that client, so the signal is refused and nothing is sent.
func TestSignal_AContainerStartIsRefused(t *testing.T) {
	s := newTestSupervisor(t, nil)
	s.SetContainment(Containment{Mechanism: "container", Wrap: func(_ string, _, _ []string) ([]string, []string, error) {
		// Ends when its stdin is hung up, which is how the attached stop
		// begins, so the cleanup does not sit out the far end's grace.
		return []string{"/bin/sh", "-c", `trap "echo got-int" INT; echo ready; cat >/dev/null`},
			[]string{"/bin/true"}, nil
	}})
	execute(t, s, startCallJSON("boxed", "ignored", false))
	waitFor(t, "ready", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"boxed"}`), "ready")
	})
	err := executeErr(t, s, signalCall("boxed", "interrupt"))
	if err == nil || !strings.Contains(err.Error(), "not available under the container mechanism") {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(execute(t, s, `{"action":"read","name":"boxed"}`), "got-int") {
		t.Fatal("a refused signal must not be sent")
	}
}

// A mechanism that runs the program's own group on this machine (no second
// exec) is signalled as an uncontained start is.
func TestSignal_AWrappedStartOnThisMachineIsReached(t *testing.T) {
	s := newTestSupervisor(t, nil)
	s.SetContainment(Containment{Mechanism: "testwrap", Wrap: func(_ string, _, _ []string) ([]string, []string, error) {
		return []string{"/bin/sh", "-c", `trap "echo got-int" INT; echo ready; while :; do sleep 0.1; done`}, nil, nil
	}})
	execute(t, s, startCallJSON("wrapped", "ignored", false))
	waitFor(t, "ready", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"wrapped"}`), "ready")
	})
	execute(t, s, signalCall("wrapped", "interrupt"))
	waitFor(t, "the handler to run", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"wrapped"}`), "got-int")
	})
}

// A mechanism whose wrapper is a process of its own, in the program's group,
// would end with an interrupt and take the program with it, so an interrupt is
// refused there and says which mechanism; a terminate is allowed.
func TestSignal_AnInterruptIsRefusedWhereTheWrapperWouldEndWithIt(t *testing.T) {
	s := newTestSupervisor(t, nil)
	s.SetContainment(Containment{Mechanism: "testwrap", InterruptEndsWrapper: true,
		Wrap: func(_ string, _, _ []string) ([]string, []string, error) {
			return []string{"/bin/sh", "-c", `trap "echo got-int" INT; echo ready; while :; do sleep 0.1; done`}, nil, nil
		}})
	execute(t, s, startCallJSON("wrapped", "ignored", false))
	waitFor(t, "ready", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"wrapped"}`), "ready")
	})
	want := `interrupt is not available under the testwrap mechanism (process "wrapped" runs there): the signal would also end its wrapper, and the program with it; stop it instead`
	if err := executeErr(t, s, signalCall("wrapped", "interrupt")); err == nil || err.Error() != want {
		t.Fatalf("error = %v, want %q", err, want)
	}
	if strings.Contains(execute(t, s, `{"action":"read","name":"wrapped"}`), "got-int") || !running(t, s, "wrapped") {
		t.Fatal("a refused interrupt must send nothing")
	}
	execute(t, s, signalCall("wrapped", "terminate"))
	waitFor(t, "the process to exit", func() bool { return !running(t, s, "wrapped") })
}

// A signal is not typed text: what was typed before it is still remembered
// after it, since a program may not have discarded the line, and forgetting it
// would read the next call as less than the program reads.
func TestSignal_LeavesTheTypedLineAsItWas(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, startCallJSON("sh", `trap "" INT; cat`, true))
	typeInto(t, s, "sh", "tou")
	execute(t, s, signalCall("sh", "interrupt"))
	line, earlier, err := lineOf(t, s, "sh", "ch X\n")
	if err != nil || line != "touch X\n" || earlier != "tou" {
		t.Fatalf("after an interrupt the line is %q (earlier %q, %v), want it joined to %q", line, earlier, err, "tou")
	}
}

// Nothing about a signal call is judged as typed text, and none is written.
func TestSignal_IsNotGatedAndIsDecidedAsStopIs(t *testing.T) {
	s := newTestSupervisor(t, nil)
	for _, verb := range []string{"stop", "signal"} {
		args := `{"action":"` + verb + `","name":"sh","signal":"interrupt"}`
		if NeedsApproval(json.RawMessage(args)) {
			t.Errorf("%s must not be gated", verb)
		}
		c, gated, ok, _ := s.CommandOf(ToolName, json.RawMessage(args))
		if gated || !ok || c.Typed || c.Line != "" {
			t.Errorf("%s: %+v gated=%v ok=%v", verb, c, gated, ok)
		}
	}
}
