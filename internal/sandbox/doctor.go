package sandbox

import (
	"fmt"
	"strings"
)

// Report describes the containment mechanism and resolved policy for `shhh
// code doctor` and the /sandbox slash command: which mechanism (and why not,
// when unavailable), the profile, how many of the session's long-running
// processes are running under it, and the resolved write grants and deny
// mask.
//
// running is counted because a command is over by the time its result is
// read and a started process is not: it is the part of the session still
// running when the report is asked for, so a report that named only the
// mechanism would describe what nothing is doing.
func Report(avail Availability, p Policy, running int) string {
	var b strings.Builder
	b.WriteString("Command containment:\n")
	if avail.OK {
		fmt.Fprintf(&b, "  mechanism: %s — %s\n", avail.Mechanism, avail.Detail)
	} else {
		fmt.Fprintf(&b, "  mechanism: unavailable — %s\n", avail.Detail)
		b.WriteString("  agent commands run unconfined in this session\n")
	}

	profile := p.Profile
	if profile == "" {
		profile = ProfileWorkspace
	}
	if AutoListed(avail, p) {
		// The profile in force depends on the mode, so the report names
		// both answers rather than whichever the session happens to be in.
		// See docs/capabilities/containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed.
		fmt.Fprintf(&b, "  profile:   %s (%s in every mode but auto)\n", profile, NetworkWords(avail, p))
		fmt.Fprintf(&b, "  auto mode: %s\n", AutoNetworkWords(avail, p))
	} else {
		fmt.Fprintf(&b, "  profile:   %s (%s)\n", profile, NetworkWords(avail, p))
	}
	fmt.Fprintf(&b, "  processes: %s\n", processLine(avail.OK, running))

	s, err := resolvePolicy(p, avail.Mechanism)
	if err != nil {
		fmt.Fprintf(&b, "  policy:    %v\n", err)
		if avail.OK {
			b.WriteString("  contained commands will fail until the policy is fixed; they never run bare\n")
		}
		return strings.TrimRight(b.String(), "\n")
	}

	fmt.Fprintf(&b, "  writable:  %s\n", pathList(s.write))
	fmt.Fprintf(&b, "  tmpdir:    %s\n", tmpLine(s))
	env := s.env
	if s.listed {
		// The proxy's address is known once a command starts it, and a
		// report starts nothing; the names are what the row reports anyway.
		env = withProxy(env, "")
	}
	fmt.Fprintf(&b, "  variables: %s\n", envList(env))
	masked := append(append([]string{}, s.denyDirs...), s.denyFiles...)
	if len(masked) == 0 {
		b.WriteString("  masked:    (none of the deny-mask paths exist)\n")
	} else {
		fmt.Fprintf(&b, "  masked:    %s\n", pathList(masked))
	}
	if len(p.DenyExtra) > 0 {
		// The person's additions as the load expanded them, named whether
		// or not a path exists yet: the row says what is in force, and
		// "masked" above lists only what was there to mount over.
		fmt.Fprintf(&b, "  deny_extra: %s\n", strings.Join(p.DenyExtra, ", "))
	}
	if len(s.gitReadOnly) > 0 {
		// Read-only rather than masked: git's readers need the store, and
		// what a contained command must not do is write a program into it.
		// See docs/capabilities/containment.md#the-repositorys-own-programs-are-read-only.
		fmt.Fprintf(&b, "  read-only: %s\n", pathList(s.gitReadOnly))
	}
	if len(s.gitUnheld) > 0 {
		fmt.Fprintf(&b, "  not held:  %s\n", pathList(s.gitUnheld))
		// Only bubblewrap leaves any: Seatbelt's rules are about names.
		b.WriteString("             (bubblewrap mounts only over a path that exists, and cannot hold a link)\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// processLine says what the session's long-running processes are running
// under, in the mechanism's own terms: contained where one is in force,
// unconfined where none is, and neither claim when none are running.
func processLine(contained bool, running int) string {
	switch {
	case running == 0:
		return "none running"
	case contained:
		return fmt.Sprintf("%s running under it", plural(running))
	}
	return fmt.Sprintf("%s running unconfined", plural(running))
}

func plural(n int) string {
	if n == 1 {
		return "1 process"
	}
	return fmt.Sprintf("%d processes", n)
}

// tmpLine says whose temporary directory the command gets. It is a row of its
// own rather than one more writable path because the answer changed: /tmp was
// a bind of the host's for as long as this package has existed, and a reader
// who remembers that is owed the sentence rather than the absence of a line.
func tmpLine(s spec) string {
	if s.tmpdir == "" {
		return "the host's — nothing is containing these commands"
	}
	if len(s.tmpHidden) > 0 && s.tmpdir != s.tmpHidden[0] {
		// Seatbelt: TMPDIR is the session's own, and the literal /tmp is the
		// host's, hidden, because nothing here can remap a path.
		return fmt.Sprintf("%s (private to this session; the host's is not reachable, and a write to the literal /tmp is refused)", s.tmpdir)
	}
	return fmt.Sprintf("%s (private to this session; the host's is not reachable)", s.tmpdir)
}

// envList names the variables a contained command carries, without their
// values: the report is read out loud and pasted into issues, and the point
// of the allowlist is which names crossed rather than what they said.
func envList(env []string) string {
	if len(env) == 0 {
		return "(none)"
	}
	names := make([]string, 0, len(env))
	for _, pair := range env {
		name, _, _ := strings.Cut(pair, "=")
		names = append(names, name)
	}
	return strings.Join(names, " ")
}

func pathList(paths []string) string {
	return strings.Join(paths, "\n             ")
}
