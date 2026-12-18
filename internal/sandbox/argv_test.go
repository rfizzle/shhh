package sandbox

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeSocketPath is a real socket file for the tests that need the mask to
// have somewhere to land: the mask only covers a path something is listening
// on, so a made-up one would assert nothing.
func writeSocketPath(t *testing.T) string {
	t.Helper()
	// A unix socket path is capped at about a hundred bytes, and a scratch
	// directory named after the test runs past that on macOS, where the
	// three tests that need one would then skip and the Seatbelt half of
	// the mask would never be put to a kernel. A short scratch directory
	// under the same temp root keeps them running.
	dir, err := os.MkdirTemp("", "shhh-sock-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "agent.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Skipf("no unix socket here: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	// Resolved, because that is the spelling the mask uses and a scratch
	// directory is behind a symlink on some hosts.
	resolved, err := resolvePath(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestResolveReadOnlyWorkspaceOmitsWorkspaceGrant(t *testing.T) {
	testHome(t)
	policy, ws := workspacePolicy(t)
	resolvedWS, _ := filepath.EvalSymlinks(ws)

	s, err := resolvePolicy(policy, "bwrap")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(s.write, resolvedWS) {
		t.Fatalf("default policy must grant workspace write, write=%v", s.write)
	}

	policy.ReadOnlyWorkspace = true
	s, err = resolvePolicy(policy, "bwrap")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(s.write, resolvedWS) {
		t.Fatalf("read-only policy must withhold the workspace grant, write=%v", s.write)
	}
	if s.workspace != resolvedWS {
		t.Fatalf("workspace should still resolve, got %q", s.workspace)
	}
}

func TestWrapArgvBwrapRunsArgvDirectly(t *testing.T) {
	testHome(t)
	policy, _ := workspacePolicy(t)
	avail := Availability{Mechanism: "bwrap", OK: true}

	argv, err := WrapArgv(avail, policy, []string{"/usr/bin/go", "test", "./..."})
	if err != nil {
		t.Fatal(err)
	}
	sep := slices.Index(argv, "--")
	if sep < 0 {
		t.Fatalf("bwrap argv needs the -- separator: %v", argv)
	}
	if got := argv[sep+1:]; !slices.Equal(got, []string{"/usr/bin/go", "test", "./..."}) {
		t.Fatalf("the check argv must ride verbatim after --, got %v", got)
	}
	if slices.Contains(argv, "-c") {
		t.Fatalf("no shell may sit between containment and the check: %v", argv)
	}
}

func TestWrapArgvSeatbeltRunsArgvDirectly(t *testing.T) {
	testHome(t)
	policy, _ := workspacePolicy(t)
	avail := Availability{Mechanism: "sandbox-exec", OK: true}

	argv, err := WrapArgv(avail, policy, []string{"/usr/bin/go", "vet"})
	if err != nil {
		t.Fatal(err)
	}
	if argv[0] != seatbeltPath || argv[1] != "-p" {
		t.Fatalf("seatbelt prefix missing: %v", argv)
	}
	if got := argv[len(argv)-2:]; !slices.Equal(got, []string{"/usr/bin/go", "vet"}) {
		t.Fatalf("the check argv must ride verbatim at the end, got %v", got)
	}
	if strings.Contains(strings.Join(argv, " "), " -c ") {
		t.Fatalf("no shell may sit between containment and the check: %v", argv)
	}
}

func TestWrapArgvRefusals(t *testing.T) {
	testHome(t)
	policy, _ := workspacePolicy(t)

	if _, err := WrapArgv(Availability{Detail: "nope"}, policy, []string{"true"}); err == nil || !strings.Contains(err.Error(), "wrap unsupported") {
		t.Fatalf("unavailable mechanism must refuse, got %v", err)
	}
	if _, err := WrapArgv(Availability{Mechanism: "bwrap", OK: true}, policy, nil); err == nil {
		t.Fatal("empty argv must refuse")
	}
	if _, err := WrapArgv(Availability{Mechanism: "warden", OK: true}, policy, []string{"true"}); err == nil {
		t.Fatal("unknown mechanism must refuse")
	}
}

// A command is over by the time its result is read and a started process is
// not, so the report counts the ones still running — under the mechanism
// where there is one, and unconfined where there is not.
func TestReportCountsRunningProcesses(t *testing.T) {
	testHome(t)
	policy, _ := workspacePolicy(t)
	contained := Availability{Mechanism: "bwrap", OK: true, Detail: "ok"}

	if r := Report(contained, policy, 0); !strings.Contains(r, "processes: none running") {
		t.Fatalf("a session with no processes should say so:\n%s", r)
	}
	if r := Report(contained, policy, 1); !strings.Contains(r, "processes: 1 process running under it") {
		t.Fatalf("one contained process should be counted singular:\n%s", r)
	}
	if r := Report(contained, policy, 3); !strings.Contains(r, "processes: 3 processes running under it") {
		t.Fatalf("contained processes should be counted under the mechanism:\n%s", r)
	}
	bare := Availability{Detail: "bubblewrap (bwrap) not found on PATH"}
	if r := Report(bare, policy, 2); !strings.Contains(r, "processes: 2 processes running unconfined") {
		t.Fatalf("with no mechanism the report must not soften it:\n%s", r)
	}
}

// The namespaces and the environment are the half of containment that needs
// nothing configured, so they are asserted on the argv rather than left to
// the one host that happens to run the integration test.
func TestBwrapUnsharesTheNamespacesAndRebuildsTheEnvironment(t *testing.T) {
	testHome(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	sock := writeSocketPath(t)
	t.Setenv("SSH_AUTH_SOCK", sock)
	t.Setenv("AWS_SESSION_TOKEN", "borrowed")
	policy, _ := workspacePolicy(t)
	policy.Env = []string{"PATH=/usr/bin:/bin", "SSH_AUTH_SOCK=" + sock, "DEPLOY_KEY=hunter2"}
	policy.SecretNames = []string{"DEPLOY_KEY"}

	argv, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--unshare-pid", "--unshare-ipc", "--unshare-uts", "--clearenv"} {
		if !slices.Contains(argv, want) {
			t.Errorf("the wrap must carry %s: %v", want, argv)
		}
	}
	line := strings.Join(argv, " ")
	if !strings.Contains(line, "--setenv PATH /usr/bin:/bin") {
		t.Errorf("a command with no PATH cannot find a program: %v", argv)
	}
	// The vault's names cross because the vault named them, and nothing else
	// about a name is consulted.
	if !strings.Contains(line, "--setenv DEPLOY_KEY hunter2") {
		t.Errorf("a declared secret must still reach the command: %v", argv)
	}
	// The agent socket is the whole reason the environment is an allowlist:
	// a contained command that inherits it is holding a signing oracle.
	for i, a := range argv {
		if a == "--setenv" && i+1 < len(argv) && argv[i+1] == "SSH_AUTH_SOCK" {
			t.Errorf("the agent socket address crossed into containment: %v", argv)
		}
	}
	// A variable nobody named does not travel, whatever it looks like.
	if strings.Contains(line, "AWS_SESSION_TOKEN") {
		t.Errorf("an unnamed variable must not cross: %v", argv)
	}
}

// A contained command is handed git's switches for the programs a reading can
// do without, past the allowlist and in place of anything a declared name
// carried, under both mechanisms and in the report an empty one prints.
func TestAContainedCommandGetsTheSessionsGitSwitches(t *testing.T) {
	testHome(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	policy, _ := workspacePolicy(t)
	policy.Env = []string{"PATH=/usr/bin:/bin", "GIT_PAGER=less", "GIT_CONFIG_COUNT=1"}
	policy.SecretNames = []string{"GIT_PAGER", "GIT_CONFIG_COUNT"}
	want := []string{
		"GIT_CONFIG_COUNT=4", "GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=",
		"GIT_CONFIG_KEY_1=log.showSignature", "GIT_CONFIG_VALUE_1=false",
		"GIT_CONFIG_KEY_2=diff.submodule", "GIT_CONFIG_VALUE_2=short",
		"GIT_CONFIG_KEY_3=log.diffMerges", "GIT_CONFIG_VALUE_3=separate",
		"GIT_OPTIONAL_LOCKS=0", "GIT_PAGER=cat",
	}

	for _, mechanism := range []string{"", "bwrap", "sandbox-exec"} {
		s, err := resolvePolicy(policy, mechanism)
		if err != nil {
			t.Fatal(err)
		}
		for _, pair := range want {
			if !slices.Contains(s.env, pair) {
				t.Errorf("%q: the spec's environment lacks %s: %q", mechanism, pair, s.env)
			}
		}
		for _, gone := range []string{"GIT_PAGER=less", "GIT_CONFIG_COUNT=1"} {
			if slices.Contains(s.env, gone) {
				t.Errorf("%q: a declared %s outranked the switch", mechanism, gone)
			}
		}
	}

	argv, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Join(argv, " ")
	for _, set := range []string{"--setenv GIT_CONFIG_KEY_0 core.fsmonitor", "--setenv GIT_CONFIG_VALUE_0  ", "--setenv GIT_PAGER cat", "--setenv GIT_OPTIONAL_LOCKS 0"} {
		if !strings.Contains(line, set) {
			t.Errorf("the bubblewrap argv lacks %q: %v", set, argv)
		}
	}
	argv, err = Wrap(Availability{Mechanism: "sandbox-exec", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range want {
		if !slices.Contains(argv, pair) {
			t.Errorf("the Seatbelt argv lacks %s: %v", pair, argv)
		}
	}
}

// The address is gone from the environment, but the path is a convention as
// much as an address, so each mechanism also refuses the socket itself.
func TestTheAgentSocketIsMaskedByBothMechanisms(t *testing.T) {
	testHome(t)
	sock := writeSocketPath(t)
	t.Setenv("SSH_AUTH_SOCK", sock)
	policy, _ := workspacePolicy(t)

	argv, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(argv, " "), "--ro-bind /dev/null "+sock) {
		t.Errorf("bubblewrap should mask the agent socket: %v", argv)
	}

	argv, err = Wrap(Availability{Mechanism: "sandbox-exec", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	profile := argv[2]
	if !strings.Contains(profile, `(deny network-outbound`) || !strings.Contains(profile, sbplQuote(sock)) {
		t.Errorf("Seatbelt should deny the agent socket:\n%s", profile)
	}
	// Seatbelt has no environment option of its own, so the allowlist is
	// applied by starting from nothing on the way in.
	if !slices.Contains(argv, "-i") || !slices.Contains(argv, envPath) {
		t.Errorf("Seatbelt should hand the command a rebuilt environment: %v", argv)
	}
}

// A host with no agent binds nothing rather than failing the wrap.
func TestNoAgentSocketMasksNothing(t *testing.T) {
	testHome(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	policy, _ := workspacePolicy(t)

	argv, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(argv, " "), "--ro-bind /dev/null") {
		t.Errorf("nothing to mask, nothing bound: %v", argv)
	}
}

// A mount needs somewhere to land and bubblewrap fails the whole wrap when
// it has nowhere: an address left over from a dead agent would stop every
// command in the session rather than hide a socket that is not there. So a
// path nothing is listening on is masked by not being masked.
func TestAStaleAgentAddressMasksNothingAndStillRuns(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(dir, "gone.sock"))
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws

	argv, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(argv, "--ro-bind") && strings.Contains(strings.Join(argv, " "), "gone.sock") {
		t.Fatalf("a path nothing listens on must not be bound over: %v", argv)
	}
	if avail := detectBwrap(); avail.OK {
		// The claim the argv cannot make: bubblewrap accepts this wrap.
		argv, err = Wrap(avail, policy, "echo ran")
		if err != nil {
			t.Fatal(err)
		}
		if out, err := capture(t, argv[0], argv[1:]...); err != nil || !strings.Contains(out, "ran") {
			t.Fatalf("a stale agent address must not fail the wrap: %v: %s", err, out)
		}
	}
}

// A socket shhh itself listens on is masked the way the agent's is, under both
// mechanisms, so a contained command cannot connect to a session's own door.
func TestARegisteredSocketIsMaskedByBothMechanisms(t *testing.T) {
	testHome(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	sock := writeSocketPath(t)
	t.Cleanup(MaskSocket(sock))
	policy, _ := workspacePolicy(t)

	argv, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(argv, " "), "--ro-bind /dev/null "+sock) {
		t.Errorf("bubblewrap should mask a registered socket: %v", argv)
	}

	argv, err = Wrap(Availability{Mechanism: "sandbox-exec", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	profile := argv[2]
	for _, rule := range []string{"(deny network-outbound\n  (literal " + sbplQuote(sock) + "))", "(deny file-read* file-write*\n  (literal " + sbplQuote(sock) + "))"} {
		if !strings.Contains(profile, rule) {
			t.Errorf("Seatbelt should carry %q:\n%s", rule, profile)
		}
	}
}

// Seatbelt's directory mask stops reads and writes and not a connect, and a
// sibling session's socket is one this process cannot name, so the directory
// shhh keeps inboxes in is refused for connections as a whole. It is the last
// word in the profile, so no later allowance can bring it back, and it is
// spelled as the resolved path whether or not the directory exists yet.
func TestSeatbeltRefusesConnectionsIntoTheInboxDirectory(t *testing.T) {
	testHome(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	dir, err := InboxDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	parent, err := resolvePath(filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	want := "(deny network-outbound\n  (remote unix-socket (subpath " + sbplQuote(filepath.Join(parent, "inbox")) + ")))\n"
	policy, _ := workspacePolicy(t)

	for _, name := range []string{"absent", "present"} {
		if name == "present" {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range []Policy{policy, {Workspace: policy.Workspace, Profile: ProfileWorkspaceNetless, Cwd: policy.Cwd}} {
			argv, err := Wrap(Availability{Mechanism: "sandbox-exec", OK: true}, p, "true")
			if err != nil {
				t.Fatal(err)
			}
			if profile := argv[2]; !strings.HasSuffix(profile, want) {
				t.Errorf("the inbox directory (%s) should end the profile, %s profile:\n%s", name, p.Profile, profile)
			}
		}
	}

	argv, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(argv, " "), "unix-socket") {
		t.Errorf("bubblewrap has no connect rule to carry: %v", argv)
	}
}

// The directory sockets of other sessions live in is masked from a contained
// command whatever the grants and the workspace say about the directory above
// it: a person who answered for the data directory did not answer for another
// session's door, and a writable data directory would otherwise let a command
// move a socket out from under a rule that names the directory.
func TestTheInboxDirectoryIsMaskedWhereverTheDataDirectoryIsGranted(t *testing.T) {
	variants := []struct {
		name  string
		setup func(t *testing.T, data string, p *Policy)
	}{
		{"ordinary", func(*testing.T, string, *Policy) {}},
		{"workspace inside the data directory", func(t *testing.T, data string, p *Policy) {
			p.Workspace = mkdir(t, filepath.Join(data, "work"))
			p.Cwd = p.Workspace
		}},
		{"a grant that is the data directory", func(t *testing.T, data string, p *Policy) {
			p.WriteExtra = []string{data}
		}},
		{"a grant inside the data directory", func(t *testing.T, data string, p *Policy) {
			p.WriteExtra = []string{mkdir(t, filepath.Join(data, "grant"))}
		}},
	}
	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			testHome(t)
			t.Setenv("SSH_AUTH_SOCK", "")
			policy, _ := workspacePolicy(t)
			inbox, err := InboxDir()
			if err != nil {
				t.Fatal(err)
			}
			data := mkdir(t, filepath.Dir(inbox))
			v.setup(t, data, &policy)
			// The directory is made by the wrap, so it does not have to exist.
			resolvedData, err := resolvePath(data)
			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(resolvedData, "inbox")

			argv, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true")
			if err != nil {
				t.Fatal(err)
			}
			if argvIndex(argv, "--tmpfs", want) < 0 {
				t.Errorf("bubblewrap should hide the inbox directory %s:\n%v", want, argv)
			}

			argv, err = Wrap(Availability{Mechanism: "sandbox-exec", OK: true}, policy, "true")
			if err != nil {
				t.Fatal(err)
			}
			masked := false
			for _, form := range strings.Split(argv[2], "\n(") {
				if strings.HasPrefix(form, "deny file-read* file-write*") && strings.Contains(form, "(subpath "+sbplQuote(want)+")") {
					masked = true
				}
			}
			if !masked {
				t.Errorf("Seatbelt should deny files under the inbox directory %s:\n%s", want, argv[2])
			}
		})
	}
}

// A report resolves the policy and wraps nothing, so it leaves the data
// directory as it found it; a wrap makes the inbox directory, so the mask has
// somewhere to land.
func TestOnlyAWrapMakesTheInboxDirectory(t *testing.T) {
	testHome(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	policy, _ := workspacePolicy(t)
	inbox, err := InboxDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, mechanism := range []string{"", "bwrap", "sandbox-exec"} {
		if _, err := resolvePolicy(policy, mechanism); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(inbox); err == nil {
			t.Fatalf("a report under %q made %s", mechanism, inbox)
		}
	}
	if _, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(inbox); err != nil || !info.IsDir() {
		t.Errorf("a wrap should have made %s: %v", inbox, err)
	}
}

// A mask that cannot be put somewhere to land is a wrap that does not start,
// not a command that runs with the directory open.
func TestAWrapRefusesWhereTheInboxDirectoryCannotBeMade(t *testing.T) {
	testHome(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	policy, _ := workspacePolicy(t)
	// A file where the data directory's parent should be: nothing can be made
	// below it, whoever is asking.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", blocker)
	for _, mechanism := range []string{"bwrap", "sandbox-exec"} {
		argv, err := Wrap(Availability{Mechanism: mechanism, OK: true}, policy, "true")
		if err == nil || !strings.Contains(err.Error(), "wrap unsupported") {
			t.Errorf("%s: want a refusal, got argv %v, err %v", mechanism, argv, err)
		}
		if _, err := WrapArgv(Availability{Mechanism: mechanism, OK: true}, policy, []string{"true"}); err == nil {
			t.Errorf("%s: WrapArgv should refuse too", mechanism)
		}
	}
}

// A registered path nothing listens on masks nothing, for the reason a stale
// agent address does: bubblewrap fails the whole wrap at a mount it cannot
// make.
func TestAStaleRegisteredSocketMasksNothing(t *testing.T) {
	testHome(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	t.Cleanup(MaskSocket(filepath.Join(t.TempDir(), "gone.sock")))
	policy, _ := workspacePolicy(t)

	argv, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(argv, " "), "gone.sock") {
		t.Errorf("a path nothing listens on must not be bound over: %v", argv)
	}
}

// A process that listens on two sockets has both masked, and letting go of one
// leaves the other: the registry adds and removes a socket, and does not
// replace the set.
func TestTwoRegisteredSocketsAreBothMasked(t *testing.T) {
	testHome(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	first, second := writeSocketPath(t), writeSocketPath(t)
	releaseFirst := MaskSocket(first)
	t.Cleanup(releaseFirst)
	releaseSecond := MaskSocket(second)
	t.Cleanup(releaseSecond)
	policy, _ := workspacePolicy(t)

	argv, err := Wrap(Availability{Mechanism: "bwrap", OK: true}, policy, "true")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(argv, " ")
	for _, sock := range []string{first, second} {
		if !strings.Contains(joined, "--ro-bind /dev/null "+sock) {
			t.Errorf("bubblewrap should mask %s: %v", sock, argv)
		}
	}

	releaseFirst()
	releaseFirst() // letting go twice is not letting go of the other
	if got := MaskedSockets(); !slices.Equal(got, []string{second}) {
		t.Errorf("after releasing the first, want only %s masked, got %v", second, got)
	}
	releaseSecond()
	if got := MaskedSockets(); len(got) != 0 {
		t.Errorf("after releasing both, still masked: %v", got)
	}
}

// The same path registered twice is one entry, and one release of it leaves it
// registered for the other holder.
func TestASocketRegisteredTwiceStaysMaskedUntilBothLetGo(t *testing.T) {
	sock := writeSocketPath(t)
	one, two := MaskSocket(sock), MaskSocket(sock)
	t.Cleanup(one)
	t.Cleanup(two)
	if got := MaskedSockets(); !slices.Equal(got, []string{sock}) {
		t.Fatalf("want one entry for %s, got %v", sock, got)
	}
	one()
	if got := MaskedSockets(); !slices.Equal(got, []string{sock}) {
		t.Errorf("one holder letting go unmasked a socket another still holds: %v", got)
	}
	two()
	if got := MaskedSockets(); len(got) != 0 {
		t.Errorf("still masked after both let go: %v", got)
	}
}
