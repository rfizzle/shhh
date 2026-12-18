package process

import (
	"strings"
	"sync"
	"testing"
)

// Under containment the wrap carries a start's pairs to the program inside, by
// the mechanism's own means, and the process the supervisor spawns is the
// wrapper, which is a host program: it is not given the pairs. A container
// engine's client reads its own environment (where it connects, which program
// it runs), so a pair meant for the program inside would steer a host program
// outside the wrap. The session's own declared secrets stay on the wrapper,
// which is how the engine carries them in by name.
func TestStart_UnderContainmentTheWrapperIsNotHandedThePairs(t *testing.T) {
	s := newTestSupervisor(t, nil)
	s.SetEnv([]string{"SHHH_TEST_SESSION=kept"})
	var (
		mu     sync.Mutex
		sawEnv []string
	)
	s.SetContainment(Containment{
		Mechanism: "testwrap",
		Wrap: func(dir string, argv, env []string) ([]string, []string, error) {
			mu.Lock()
			defer mu.Unlock()
			sawEnv = env
			return []string{"/bin/sh", "-c", `echo "wrapper:${PROBE_VAR-unset}:${SHHH_TEST_SESSION-unset}"`}, nil, nil
		},
	})
	execute(t, s, `{"action":"start","name":"srv","command":"true","env":{"PROBE_VAR":"from-the-model"}}`)
	waitFor(t, "the wrapper to print", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"srv","stream":"stdout","offset":0}`), "wrapper:")
	})
	out := execute(t, s, `{"action":"read","name":"srv","stream":"stdout","offset":0}`)
	if !strings.Contains(out, "wrapper:unset:kept") {
		t.Errorf("the wrapper's environment must lack the pair and keep the session's: %q", out)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sawEnv) != 1 || sawEnv[0] != "PROBE_VAR=from-the-model" {
		t.Errorf("the wrap is still handed the pairs to carry inside, got %v", sawEnv)
	}
}

// An uncontained start has no wrapper: the program itself is given the pairs.
func TestStart_UncontainedTheProgramIsHandedThePairs(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, `{"action":"start","name":"srv","command":"echo \"got:${PROBE_VAR-unset}\"","env":{"PROBE_VAR":"from-the-model"}}`)
	waitFor(t, "the program to print", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"srv","stream":"stdout","offset":0}`), "got:")
	})
	if out := execute(t, s, `{"action":"read","name":"srv","stream":"stdout","offset":0}`); !strings.Contains(out, "got:from-the-model") {
		t.Errorf("output %q", out)
	}
}
