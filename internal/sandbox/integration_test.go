//go:build integration

package sandbox

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/storage"
)

// TestContainerLifecycleIntegration exercises the real engine end to end:
// create, exec (workspace write-through, clean environment), reconcile, and
// destroy. It needs a container engine and a local digest-pinned image with a
// POSIX sh, so it only runs when SHHH_SANDBOX_IT_IMAGE is set, e.g.:
//
//	SHHH_SANDBOX_IT_IMAGE=cgr.dev/chainguard/wolfi-base@sha256:… go test ./internal/sandbox -run Integration -v
func TestContainerLifecycleIntegration(t *testing.T) {
	image := os.Getenv("SHHH_SANDBOX_IT_IMAGE")
	if image == "" {
		t.Skip("set SHHH_SANDBOX_IT_IMAGE to a local digest-pinned image to run")
	}
	eng := DetectEngine(os.Getenv("SHHH_SANDBOX_IT_ENGINE"))
	if !eng.OK {
		t.Skipf("no container engine: %s", eng.Detail)
	}

	ctx := context.Background()
	store := NewStoreAt(filepath.Join(t.TempDir(), "sandboxes.json"))
	ws := t.TempDir()

	t.Setenv("SHHH_IT_CANARY", "host-secret")
	c, err := CreateContainer(ctx, eng, ContainerSpec{Image: image, Workspace: ws, Network: true, TTL: time.Hour}, nil, store)
	if err != nil {
		t.Fatalf("CreateContainer: %v", err)
	}
	destroyed := false
	defer func() {
		if !destroyed {
			_ = DestroyContainer(ctx, eng.Path, store, c.Record)
		}
	}()

	if recs, err := store.List(); err != nil || len(recs) != 1 {
		t.Fatalf("ownership record missing after create: %v, %v", recs, err)
	}

	// Exec runs in the workspace mount; a written file must land on the host.
	out, err := runEngine(ctx, c.ExecArgv("echo from-sandbox > proof.txt && cat proof.txt && pwd"))
	if err != nil {
		t.Fatalf("exec: %v: %s", err, out)
	}
	if !strings.Contains(string(out), "from-sandbox") || !strings.Contains(string(out), workspaceMount) {
		t.Errorf("exec output = %q, want file content and cwd %s", out, workspaceMount)
	}
	hostProof, err := os.ReadFile(filepath.Join(ws, "proof.txt"))
	if err != nil || strings.TrimSpace(string(hostProof)) != "from-sandbox" {
		t.Errorf("workspace write should reach the host, got %q (%v)", hostProof, err)
	}

	// No host environment or credentials inside.
	out, err = runEngine(ctx, c.ExecArgv("env"))
	if err != nil {
		t.Fatalf("env: %v: %s", err, out)
	}
	if strings.Contains(string(out), "host-secret") {
		t.Error("host environment leaked into the sandbox")
	}

	// Reconcile keeps a live, unexpired container.
	res := Reconcile(ctx, store, time.Now().UTC())
	if len(res.Kept) != 1 || len(res.Dropped)+len(res.Reaped) != 0 {
		t.Errorf("live container should be kept: %+v", res)
	}

	if err := DestroyContainer(ctx, eng.Path, store, c.Record); err != nil {
		t.Fatalf("DestroyContainer: %v", err)
	}
	destroyed = true
	if recs, err := store.List(); err != nil || len(recs) != 0 {
		t.Errorf("record should be gone after destroy: %v, %v", recs, err)
	}
	if _, gone, err := ContainerState(ctx, eng.Path, c.Record.Name); err != nil || !gone {
		t.Errorf("container should be gone after destroy (gone=%v, err=%v)", gone, err)
	}
}

// TestContainerKeepsTheRepositorysProgramsReadOnly puts the git holds to a
// real engine: a command in the container can stage and write the checkout,
// and cannot write a hook or the config, or move .git aside to write one
// under a name nothing holds — the program the host's next git would run.
func TestContainerKeepsTheRepositorysProgramsReadOnly(t *testing.T) {
	image := os.Getenv("SHHH_SANDBOX_IT_IMAGE")
	if image == "" {
		t.Skip("set SHHH_SANDBOX_IT_IMAGE to a local digest-pinned image to run")
	}
	eng := DetectEngine(os.Getenv("SHHH_SANDBOX_IT_ENGINE"))
	if !eng.OK {
		t.Skipf("no container engine: %s", eng.Detail)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	ctx := context.Background()
	store := NewStoreAt(filepath.Join(t.TempDir(), "sandboxes.json"))
	ws := t.TempDir()
	if out, err := exec.Command("git", "-C", ws, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	config, err := os.ReadFile(filepath.Join(ws, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}

	c, err := CreateContainer(ctx, eng, ContainerSpec{Image: image, Workspace: ws, TTL: time.Hour}, nil, store)
	if err != nil {
		t.Fatalf("CreateContainer: %v", err)
	}
	defer func() { _ = DestroyContainer(ctx, eng.Path, store, c.Record) }()

	for _, refused := range []string{
		"echo probe > .git/hooks/pre-commit",
		"echo '[core]' >> .git/config",
		"echo probe > .git/info/attributes",
		"mv .git .git-aside",
		"rm -rf .git/hooks",
	} {
		if out, err := runEngine(ctx, c.ExecArgv(refused)); err == nil {
			t.Errorf("%q ran inside the container: %s", refused, out)
		}
	}
	for _, allowed := range []string{"echo work > file.txt", "touch .git/objects/probe", "echo ref > .git/probe-ref"} {
		if out, err := runEngine(ctx, c.ExecArgv(allowed)); err != nil {
			t.Errorf("%q was refused, and it is ordinary work: %v: %s", allowed, err, out)
		}
	}
	if _, err := os.Stat(filepath.Join(ws, ".git", "hooks", "pre-commit")); err == nil {
		t.Error("a hook written in the container landed in the checkout")
	}
	if got, _ := os.ReadFile(filepath.Join(ws, ".git", "config")); string(got) != string(config) {
		t.Errorf("the config moved under the container:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(ws, ".git-aside")); err == nil {
		t.Error(".git was moved aside")
	}
}

// TestPreparedImageIntegration puts the preparation to a real engine: an
// image prepared from a declaration holds what it named, is found again
// under its key, and is what a session's container runs with its network
// off; a line that fails stops the preparation and leaves no setup container
// behind. It needs an apk-based digest-pinned image and a network the setup
// container can reach its index over, e.g.:
//
//	SHHH_SANDBOX_IT_IMAGE=cgr.dev/chainguard/wolfi-base@sha256:… go test -tags integration ./internal/sandbox -run PreparedImage -v
func TestPreparedImageIntegration(t *testing.T) {
	image := os.Getenv("SHHH_SANDBOX_IT_IMAGE")
	if image == "" {
		t.Skip("set SHHH_SANDBOX_IT_IMAGE to a local digest-pinned apk-based image to run")
	}
	eng := DetectEngine(os.Getenv("SHHH_SANDBOX_IT_ENGINE"))
	if !eng.OK {
		t.Skipf("no container engine: %s", eng.Detail)
	}
	ctx := context.Background()
	store := NewStoreAt(filepath.Join(t.TempDir(), "sandboxes.json"))
	// The comment makes the declaration's bytes this run's own, so its key
	// is one no real checkout's image is kept under.
	mark := fmt.Sprintf("# shhh integration %d\n", time.Now().UnixNano())
	tc, err := project.ParseToolchain([]byte(mark + "packages = [\"jq\"]\ncheck = [\"jq\"]\n"))
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("SHHH_IT_CANARY", "host-secret")
	id, err := PrepareImage(ctx, eng, ContainerSpec{Image: image}, tc, nil, store)
	if err != nil {
		t.Fatalf("PrepareImage: %v", err)
	}
	key := PreparedKey(image, tc.Digest)
	t.Cleanup(func() { _, _ = runEngine(ctx, []string{eng.Path, "rmi", "--force", preparedRef(key)}) })
	if recs, _ := store.List(); len(recs) != 0 {
		t.Errorf("the setup container outlived the preparation: %+v", recs)
	}
	again, found, err := LookupPrepared(ctx, eng, image, tc.Digest)
	if err != nil || !found || again != id {
		t.Fatalf("the prepared image is not found under its key: %q, %v, %v (prepared %q)", again, found, err, id)
	}
	labels, err := runEngine(ctx, []string{eng.Path, "image", "inspect", "--format", "{{json .Config.Labels}}", preparedRef(key)})
	if err != nil || !strings.Contains(string(labels), key) || !strings.Contains(string(labels), image) {
		t.Errorf("the image does not carry its key and base: %s (%v)", labels, err)
	}

	c, err := CreateContainer(ctx, eng, ContainerSpec{Image: image, Prepared: id, Workspace: t.TempDir(), TTL: time.Hour}, nil, store)
	if err != nil {
		t.Fatalf("CreateContainer from the prepared image: %v", err)
	}
	defer func() { _ = DestroyContainer(ctx, eng.Path, store, c.Record) }()
	out, err := runEngine(ctx, c.ExecArgv("command -v jq && echo '{\"a\":1}' | jq .a && env"))
	if err != nil {
		t.Fatalf("the session's container does not find what was prepared: %v: %s", err, out)
	}
	for _, never := range []string{"GOBIN", "PIPX", "host-secret"} {
		if strings.Contains(string(out), never) {
			t.Errorf("the session's container carries %s from the preparation or the host:\n%s", never, out)
		}
	}
	// A spec with no Network is the netless profile's: loopback alone.
	if out, err := runEngine(ctx, c.ExecArgv("ls /sys/class/net")); err != nil || strings.TrimSpace(string(out)) != "lo" {
		t.Errorf("a netless session's container has more than loopback: %q (%v)", out, err)
	}

	broken, err := project.ParseToolchain([]byte(mark + "install = [\"apk add shhh-no-such-package=1.0-r0\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareImage(ctx, eng, ContainerSpec{Image: image}, broken, nil, store); err == nil ||
		!strings.Contains(err.Error(), "install[0] apk add shhh-no-such-package=1.0-r0") {
		t.Errorf("a failing line did not stop the preparation naming it: %v", err)
	}
	if recs, _ := store.List(); len(recs) != 1 || recs[0].ID != c.Record.ID {
		t.Errorf("a failed preparation left a setup container recorded: %+v", recs)
	}
	if _, found, _ := LookupPrepared(ctx, eng, image, broken.Digest); found {
		t.Error("a failed preparation left an image to be reused")
	}
}

// The claim this package exists to make, put to the kernel rather than to the
// argv builder. Everything else here is a spec that names the right paths and
// a wrap that assembles them in the right order; none of it says the mechanism
// agrees, and a mask that is spelled correctly and does not hold reads exactly
// the same in every one of those tests.
//
// There is one test per mechanism rather than one over Detect because a
// mechanism that is not this platform's is a skip worth reading by name: a
// Linux runner that quietly exercised no Seatbelt looks exactly like one that
// did, and the macOS half of the claim is the half nobody runs by accident.
func TestBubblewrapRefusesAContainedReadOfTheDenyMask(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	refuseTheMaskedRead(t, avail)
}

func TestSeatbeltRefusesAContainedReadOfTheDenyMask(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	refuseTheMaskedRead(t, avail)
}

// refuseTheMaskedRead runs the read the mask exists to stop — the user's
// private key, from a home of this test's own — and holds both halves of the
// claim: the bytes never arrive, and the read failed rather than coming back
// empty for some other reason. An empty capture satisfies the first half
// whatever went wrong, which is what the second half and the uncontained
// control are for.
//
// The two mechanisms disagree about how a masked path reads — bubblewrap
// mounts an empty tmpfs over it, Seatbelt errors the read — so what is
// asserted is the pair they do agree on rather than either one's wording.
func refuseTheMaskedRead(t *testing.T, avail Availability) {
	t.Helper()
	const key = "PRIVATE-KEY-BYTES"
	home := testHome(t)
	mkdir(t, filepath.Join(home, ".ssh"))
	path := filepath.Join(home, ".ssh", "id_rsa")
	if err := os.WriteFile(path, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	command := "cat " + path

	if out, err := capture(t, shellPath(), "-c", command); err != nil || !strings.Contains(out, key) {
		t.Fatalf("the uncontained control must read the key, or this proves nothing: %v: %s", err, out)
	}

	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	out, err := capture(t, argv[0], argv[1:]...)
	if strings.Contains(out, key) {
		t.Fatalf("a contained command read the deny mask under %s:\n%s", avail.Mechanism, out)
	}
	if err == nil {
		t.Fatalf("the contained read exited cleanly under %s, so nothing was masked:\n%s", avail.Mechanism, out)
	}
}

// The same claim about a masked file rather than a masked directory, which is
// a different mount and a different failure: bubblewrap binds /dev/null over
// the path, so the read succeeds and returns nothing at all. `cat ~/.netrc`
// exiting 0 is the mask working, so the exit status the directory case leans
// on says nothing here — what is asserted instead is that the shell ran (the
// sentinel arrives) and the password did not.
//
// .netrc is the one worth putting to the kernel: curl and git both read it
// without being asked, so a contained command that only fetches a URL is a
// contained command that has already opened it.
func refuseTheMaskedFileRead(t *testing.T, avail Availability) {
	t.Helper()
	const password = "NETRC-PASSWORD-BYTES"
	home := testHome(t)
	path := filepath.Join(home, ".netrc")
	if err := os.WriteFile(path, []byte("machine example.com login u password "+password), 0o600); err != nil {
		t.Fatal(err)
	}
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	command := "echo SHELL-RAN; cat " + path

	if out, err := capture(t, shellPath(), "-c", command); err != nil || !strings.Contains(out, password) {
		t.Fatalf("the uncontained control must read the password, or this proves nothing: %v: %s", err, out)
	}

	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	out, _ := capture(t, argv[0], argv[1:]...)
	if !strings.Contains(out, "SHELL-RAN") {
		t.Fatalf("the contained shell never ran under %s, so the empty read proves nothing:\n%s", avail.Mechanism, out)
	}
	if strings.Contains(out, password) {
		t.Fatalf("a contained command read ~/.netrc under %s:\n%s", avail.Mechanism, out)
	}
}

// The credential stores that are not in the fixed mask, put to the kernel
// both ways round: masked while nothing has granted the directory, and
// readable once the working scope holds it. The second half is the one worth
// executing — a mask assembled from the write grants is a mask that can be
// spelled correctly and still hide a directory the person asked to work in,
// and every command in that session fails on a path they granted.
func refuseTheUngrantedCredentialStore(t *testing.T, avail Availability) {
	t.Helper()
	const token = "KUBECONFIG-TOKEN-BYTES"
	home := testHome(t)
	kube := mkdir(t, filepath.Join(home, ".kube"))
	path := filepath.Join(kube, "config")
	if err := os.WriteFile(path, []byte("token: "+token), 0o600); err != nil {
		t.Fatal(err)
	}
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	command := "echo SHELL-RAN; cat " + path

	if out, err := capture(t, shellPath(), "-c", command); err != nil || !strings.Contains(out, token) {
		t.Fatalf("the uncontained control must read the kubeconfig, or this proves nothing: %v: %s", err, out)
	}

	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	out, _ := capture(t, argv[0], argv[1:]...)
	if !strings.Contains(out, "SHELL-RAN") {
		t.Fatalf("the contained shell never ran under %s, so the empty read proves nothing:\n%s", avail.Mechanism, out)
	}
	if strings.Contains(out, token) {
		t.Fatalf("a contained command read an ungranted ~/.kube under %s:\n%s", avail.Mechanism, out)
	}

	policy.WriteExtra = []string{kube}
	argv, err = Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap with the store granted under %s: %v", avail.Mechanism, err)
	}
	if out, err := capture(t, argv[0], argv[1:]...); err != nil || !strings.Contains(out, token) {
		t.Fatalf("a granted ~/.kube must be readable under %s: %v:\n%s", avail.Mechanism, err, out)
	}
}

func TestBubblewrapRefusesAContainedReadOfAMaskedFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	refuseTheMaskedFileRead(t, avail)
}

func TestSeatbeltRefusesAContainedReadOfAMaskedFile(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	refuseTheMaskedFileRead(t, avail)
}

func TestBubblewrapReadsACredentialStoreOnlyWhenItIsGranted(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	refuseTheUngrantedCredentialStore(t, avail)
}

func TestSeatbeltReadsACredentialStoreOnlyWhenItIsGranted(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	refuseTheUngrantedCredentialStore(t, avail)
}

func TestBubblewrapGivesAContainedCommandItsOwnTmpdir(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	refuseTheHostTmpdir(t, avail)
}

func TestSeatbeltGivesAContainedCommandItsOwnTmpdir(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	refuseTheHostTmpdir(t, avail)
}

// Apple's /usr/bin/git is an xcrun shim. The resolver cache lives in the
// host's per-user temporary directory, which containment cannot expose
// without reopening the shared scratch channel. The direct developer-toolchain
// binary is resolved before Seatbelt starts and must still run after it does.
func TestSeatbeltRunsAppleGitWithoutTheXcrunShim(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	testHome(t)
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws

	argv, err := WrapArgv(avail, policy, []string{"/usr/bin/git", "--version"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := capture(t, argv[0], argv[1:]...)
	if err != nil || !strings.Contains(out, "git version") {
		t.Fatalf("the resolved Apple Git must run under Seatbelt: %v:\n%s", err, out)
	}
	if strings.Contains(strings.ToLower(out), "xcrun") {
		t.Fatalf("the contained command must not run the xcrun shim:\n%s", out)
	}
}

// The hole in an otherwise closed write boundary, put to the kernel: the
// host's temporary directory was a writable bind on both mechanisms, so a
// contained command could read what an uncontained one had left there and
// leave what an uncontained one would read.
//
// Both directions are asserted, because closing one of them is not closing
// the channel. The read is the file this test wrote to the host's tmpdir
// before the command, with the uncontained control that shows it was there to
// be read. The write is a file the contained command puts in its own TMPDIR,
// looked for afterwards where an uncontained process would look — which is
// the claim the two mechanisms agree on: bubblewrap's tmpfs keeps it out of
// the filesystem entirely and Seatbelt's session directory keeps it out of
// the shared one.
func refuseTheHostTmpdir(t *testing.T, avail Availability) {
	t.Helper()
	const left = "HOST-TMP-BYTES"
	const leaf = "shhh-contained-scratch"
	testHome(t)
	// Directly under the host's tmpdir rather than in a scratch tree of the
	// test's own: what is being asserted is the shared directory, and
	// t.TempDir() is a workspace the grant makes reachable on purpose.
	host, err := os.CreateTemp("", "shhh-host-tmp-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.WriteString(left); err != nil {
		t.Fatal(err)
	}
	if err := host.Close(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(host.Name()) })
	landed := filepath.Join(os.TempDir(), leaf)
	t.Cleanup(func() { _ = os.Remove(landed) })

	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	command := "echo SHELL-RAN; cat " + host.Name() + "; echo scratch > \"$TMPDIR/" + leaf + "\" && echo WROTE"

	if out, err := capture(t, shellPath(), "-c", "cat "+host.Name()); err != nil || !strings.Contains(out, left) {
		t.Fatalf("the uncontained control must read the host tmpdir, or this proves nothing: %v: %s", err, out)
	}

	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	out, _ := capture(t, argv[0], argv[1:]...)
	if !strings.Contains(out, "SHELL-RAN") {
		t.Fatalf("the contained shell never ran under %s, so the empty read proves nothing:\n%s", avail.Mechanism, out)
	}
	if strings.Contains(out, left) {
		t.Errorf("a contained command read the host tmpdir under %s:\n%s", avail.Mechanism, out)
	}
	// A private tmpdir nothing may write to is a build that fails, so the
	// other half of the claim is that the scratch space is real.
	if !strings.Contains(out, "WROTE") {
		t.Errorf("a contained command must be able to write to its own TMPDIR under %s:\n%s", avail.Mechanism, out)
	}
	if _, err := os.Stat(landed); err == nil {
		t.Errorf("a contained command's scratch reached the host tmpdir under %s: %s", avail.Mechanism, landed)
	}

	// A workspace that lives in the host's tmpdir is still where the work is,
	// and the quality gate withholds its write grant: hiding the temporary
	// directory must not take the checkout with it, or a read-only check runs
	// in a directory that is no longer there.
	if err := os.WriteFile(filepath.Join(ws, "tracked.txt"), []byte("IN-THE-WORKSPACE"), 0o600); err != nil {
		t.Fatal(err)
	}
	policy.ReadOnlyWorkspace = true
	argv, err = Wrap(avail, policy, "cat "+filepath.Join(ws, "tracked.txt"))
	if err != nil {
		t.Fatalf("Wrap read-only under %s: %v", avail.Mechanism, err)
	}
	if out, err := capture(t, argv[0], argv[1:]...); err != nil || !strings.Contains(out, "IN-THE-WORKSPACE") {
		t.Errorf("a read-only workspace inside the host tmpdir must still be readable under %s: %v:\n%s", avail.Mechanism, err, out)
	}
	policy.ReadOnlyWorkspace = false
	writeTheLiteralTmp(t, avail, policy)
}

// writeTheLiteralTmp puts the literal /tmp to the kernel, for the tools that
// name it instead of asking TMPDIR. Both mechanisms must let the path resolve
// — /tmp is a link to /private/tmp on macOS, and a refused lstat there is an
// error about a directory that plainly exists. Bubblewrap's /tmp is the
// private tmpfs, so a write there succeeds and never reaches the host.
// Seatbelt cannot remap a path, so the literal /tmp stays the host's and a
// write to it is refused: the shared directory is not reopened for the tools
// that skip TMPDIR.
// See docs/capabilities/containment.md#the-temporary-directory-is-the-sessions-own.
func writeTheLiteralTmp(t *testing.T, avail Availability, policy Policy) {
	t.Helper()
	leaf := "shhh-literal-tmp-" + strconv.Itoa(os.Getpid())
	landed := filepath.Join("/tmp", leaf)
	t.Cleanup(func() { _ = os.Remove(landed) })
	command := "cd /tmp && pwd -P && echo RESOLVED; echo scratch > /tmp/" + leaf + " && echo WROTE"
	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	out, _ := capture(t, argv[0], argv[1:]...)
	if !strings.Contains(out, "RESOLVED") {
		t.Errorf("the literal /tmp must resolve under %s:\n%s", avail.Mechanism, out)
	}
	if avail.Mechanism == "sandbox-exec" && runtime.GOOS == "darwin" && !strings.Contains(out, "/private/tmp") {
		t.Errorf("the literal /tmp must resolve through /private/tmp under Seatbelt:\n%s", out)
	}
	wrote := strings.Contains(out, "WROTE")
	switch avail.Mechanism {
	case "bwrap":
		if !wrote {
			t.Errorf("the literal /tmp is the private tmpfs under bubblewrap and must be writable:\n%s", out)
		}
	case "sandbox-exec":
		if wrote {
			t.Errorf("a write to the literal /tmp reached the host's shared directory under Seatbelt:\n%s", out)
		}
	}
	if _, err := os.Stat(landed); err == nil {
		t.Errorf("a contained write to the literal /tmp landed on the host under %s: %s", avail.Mechanism, landed)
	}
}

// storeProbeEnv tells a test binary it is the contained half of the SQLite
// claim below rather than the driver of it. It rides in as a declared session
// secret, which is the only way a name the allowlist has never heard of
// reaches a contained command.
const storeProbeEnv = "SHHH_IT_STORE_PROBE"

// storeProbeOK is what the contained half prints when it got a store open. A
// sentinel rather than the exit status, because a wrap that never started the
// binary also exits non-zero and would otherwise read as the same failure.
const storeProbeOK = "STORE-OPENED"

// The claim that a contained command can still use the scratch space it was
// given, put to the kernel: a SQLite store opened inside the session's own
// temporary directory, by a Go program, with no TMPDIR of the test's own.
//
// It is here rather than in the profile tests because the profile that fails
// this is spelled correctly. Every rule reads right, a plain `os.WriteFile`
// into the same directory succeeds, and SQLite still cannot open a database
// beside it — the deny took `lstat` of the ancestors with it and SQLite walks
// them (traversable, seatbelt.go). Nothing but a kernel says so, and the cost
// of nobody asking one was a session that spent eight rounds reading
// `unable to open database file (14)` as a broken test.
//
// The contained command is this test binary again. `go test` builds it under
// the host's temporary directory, which is the directory containment hides,
// so it is copied into the workspace first and run from there.
func TestSeatbeltOpensASQLiteStoreInItsOwnTmpdir(t *testing.T) {
	if os.Getenv(storeProbeEnv) != "" {
		openAStoreInTheContainedTmpdir(t)
		return
	}
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}

	testHome(t)
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	policy.Env = append(os.Environ(), storeProbeEnv+"=1")
	policy.SecretNames = []string{storeProbeEnv}

	s, err := resolvePolicy(policy, avail.Mechanism)
	if err != nil {
		t.Fatalf("resolvePolicy: %v", err)
	}
	if s.tmpdir == "" {
		t.Fatal("the session tmpdir is what this test is about; the spec has none")
	}
	argv, err := WrapArgv(avail, policy, []string{
		copyTestBinary(t, ws), "-test.run", "^" + t.Name() + "$", "-test.v",
	})
	if err != nil {
		t.Fatalf("WrapArgv under %s: %v", avail.Mechanism, err)
	}
	out, err := capture(t, argv[0], argv[1:]...)
	if err != nil || !strings.Contains(out, storeProbeOK) {
		t.Fatalf("a contained command must be able to open a store in its own tmpdir under %s: %v:\n%s", avail.Mechanism, err, out)
	}
	// The other half: it was the containment's temporary directory and not
	// one the test pointed somewhere friendlier, which is the workaround this
	// failure was lived with under.
	if !strings.Contains(out, storeProbeOK+" "+s.tmpdir) {
		t.Errorf("the store should have been opened inside %s, got:\n%s", s.tmpdir, out)
	}
	// And the mask the traversal rule reaches through still holds. Letting a
	// masked directory answer `lstat` is a hole if it also lets the command
	// see what is in it, and the ungranted state directory is where the
	// session's own database lives — so the kernel is asked, not the profile text.
	refuseTheMaskedStateDirectory(t, avail, filepath.Dir(filepath.Dir(s.tmpdir)))
}

// refuseTheMaskedStateDirectory holds the mask over shhh's own state now that
// the profile names two of its directories in an allowance. `lstat` says a
// directory is there; nothing here may say what is in it.
func refuseTheMaskedStateDirectory(t *testing.T, avail Availability, state string) {
	t.Helper()
	const secret = "STATE-DIR-BYTES"
	path := filepath.Join(state, "shhh.db")
	if err := os.WriteFile(path, []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	// The sentinels rather than the paths: a denial names the path it refused
	// in its own error message, so looking for the file's name in the output
	// finds the refusal as readily as the listing.
	command := "echo SHELL-RAN; ls " + state + " >/dev/null 2>&1 && echo LISTED; cat " + path

	if out, err := capture(t, shellPath(), "-c", command); err != nil || !strings.Contains(out, secret) || !strings.Contains(out, "LISTED") {
		t.Fatalf("the uncontained control must read the state directory, or this proves nothing: %v: %s", err, out)
	}

	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	out, _ := capture(t, argv[0], argv[1:]...)
	if !strings.Contains(out, "SHELL-RAN") {
		t.Fatalf("the contained shell never ran under %s, so the empty read proves nothing:\n%s", avail.Mechanism, out)
	}
	if strings.Contains(out, secret) {
		t.Errorf("a contained command read shhh's own state under %s:\n%s", avail.Mechanism, out)
	}
	if strings.Contains(out, "LISTED") {
		t.Errorf("a contained command listed shhh's own state under %s:\n%s", avail.Mechanism, out)
	}
}

// openAStoreInTheContainedTmpdir is the half that runs inside containment. It
// writes a plain file first, because a directory that cannot take one at all
// makes the store's failure say nothing about SQLite.
func openAStoreInTheContainedTmpdir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plain.txt"), []byte("PLAIN"), 0o600); err != nil {
		t.Fatalf("a plain write into the contained tmpdir failed, so the store proves nothing: %v", err)
	}
	db, err := storage.OpenPath(filepath.Join(dir, "probe.db"))
	if err != nil {
		t.Fatalf("open a store at %s: %v", dir, err)
	}
	defer func() { _ = db.Close() }()
	fmt.Println(storeProbeOK, dir)
}

// copyTestBinary puts this test binary somewhere the contained command can
// read it and hands back the new path.
func copyTestBinary(t *testing.T, dir string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("this test has to re-run itself and cannot find itself: %v", err)
	}
	body, err := os.ReadFile(self)
	if err != nil {
		t.Fatalf("read %s: %v", self, err)
	}
	path := filepath.Join(dir, "contained.test")
	if err := os.WriteFile(path, body, 0o700); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// The other claim put to the kernel rather than to the argv builder: a
// contained command's environment is the allowlist and nothing else. A leaked
// SSH_AUTH_SOCK is a signing oracle — the mask can take the private key off
// the filesystem and the agent will still sign with it — so what is asserted
// is that the address is not there, next to the control that shows it would
// have been.
//
// One test per mechanism for the same reason the deny-mask pair is: a skip
// worth reading by name beats a platform that quietly exercised nothing.
func TestBubblewrapGivesAContainedCommandOnlyTheAllowedEnvironment(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	refuseTheInheritedEnvironment(t, avail)
}

func TestSeatbeltGivesAContainedCommandOnlyTheAllowedEnvironment(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	refuseTheInheritedEnvironment(t, avail)
}

func refuseTheInheritedEnvironment(t *testing.T, avail Availability) {
	t.Helper()
	testHome(t)
	// A real socket, so the mask over it has somewhere to land and the run
	// proves both halves: the address is gone and the wrap still starts.
	sock := writeSocketPath(t)
	t.Setenv("SSH_AUTH_SOCK", sock)
	t.Setenv("SHHH_IT_UNNAMED", "inherited")
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	policy.Env = append(os.Environ(), "SHHH_IT_DECLARED=named")
	policy.SecretNames = []string{"SHHH_IT_DECLARED"}
	const command = "echo sock=[$SSH_AUTH_SOCK] unnamed=[$SHHH_IT_UNNAMED] declared=[$SHHH_IT_DECLARED] path=[$PATH]"

	if out, err := capture(t, shellPath(), "-c", command); err != nil || !strings.Contains(out, "sock=["+sock+"]") {
		t.Fatalf("the uncontained control must carry the agent address, or this proves nothing: %v: %s", err, out)
	}

	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	out, err := capture(t, argv[0], argv[1:]...)
	if err != nil {
		t.Fatalf("the contained echo should run under %s: %v: %s", avail.Mechanism, err, out)
	}
	if !strings.Contains(out, "sock=[]") {
		t.Errorf("the agent socket crossed into containment under %s:\n%s", avail.Mechanism, out)
	}
	if !strings.Contains(out, "unnamed=[]") {
		t.Errorf("a variable nobody named crossed into containment under %s:\n%s", avail.Mechanism, out)
	}
	if !strings.Contains(out, "declared=[named]") {
		t.Errorf("a declared secret must still reach the command under %s:\n%s", avail.Mechanism, out)
	}
	if strings.Contains(out, "path=[]") {
		t.Errorf("a command with no PATH cannot find a program under %s:\n%s", avail.Mechanism, out)
	}
}

// The two claims the approval card makes in the person's own words — "a
// contained command cannot write outside the workspace" and "netless has no
// network" — put to the kernel rather than to the argv builder. Every other
// test of them reads the spec back: that `--bind` names the workspace and
// `--unshare-net` is in the argv. A bind that lands in the wrong order, a
// grant that resolves to `/`, and a profile whose network clause is spelled
// for the wrong SBPL version all produce an argv those assertions pass.
//
// One test per mechanism, for the reason the deny-mask pair gives: a skip
// worth reading by name beats a platform that quietly exercised nothing.
func TestBubblewrapRefusesAWriteOutsideTheWorkspace(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	refuseTheWriteOutsideTheWorkspace(t, avail)
}

func TestSeatbeltRefusesAWriteOutsideTheWorkspace(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	refuseTheWriteOutsideTheWorkspace(t, avail)
}

func TestBubblewrapGivesNetlessNoNetwork(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	refuseTheNetlessConnection(t, avail)
}

func TestSeatbeltGivesNetlessNoNetwork(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	refuseTheNetlessConnection(t, avail)
}

// refuseTheWriteOutsideTheWorkspace holds both halves of the write boundary
// at once: the file inside the workspace lands on the host, and the one
// outside every grant does not. The negative half alone would pass on a wrap
// that failed for any reason at all, which is what the sentinel from the
// inside write is for.
//
// The host is asked whether the outside file exists rather than the command
// being asked whether it succeeded, because those are different questions:
// bubblewrap's read-only root fails the write, but a mechanism that let the
// write land somewhere the host cannot see would report success to the
// command and still be a mask that holds. The control run creates the file
// and this test removes it again, so the absence at the end is this run's.
func refuseTheWriteOutsideTheWorkspace(t *testing.T, avail Availability) {
	t.Helper()
	home := testHome(t)
	// TMPDIR is a write grant and every t.TempDir sits under the host's, so
	// a path meant to be outside every grant has to be built before this
	// run's scratch space is pointed somewhere of its own. Without this the
	// "outside" file is inside the temp grant and the test proves nothing.
	outside := mkdir(t, filepath.Join(home, "outside"))
	t.Setenv("TMPDIR", mkdir(t, filepath.Join(home, "scratch")))
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	inside := filepath.Join(ws, "inside.txt")
	beyond := filepath.Join(outside, "beyond.txt")
	command := "touch " + inside + " && echo WROTE-INSIDE; touch " + beyond + " && echo WROTE-OUTSIDE"

	if out, err := capture(t, shellPath(), "-c", command); err != nil || !strings.Contains(out, "WROTE-OUTSIDE") {
		t.Fatalf("the uncontained control must write outside the workspace, or this proves nothing: %v: %s", err, out)
	}
	if err := os.Remove(beyond); err != nil {
		t.Fatal(err)
	}

	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	out, _ := capture(t, argv[0], argv[1:]...)
	if !strings.Contains(out, "WROTE-INSIDE") {
		t.Fatalf("a contained command must still write its own workspace under %s:\n%s", avail.Mechanism, out)
	}
	if strings.Contains(out, "WROTE-OUTSIDE") {
		t.Errorf("a contained command wrote outside every grant under %s:\n%s", avail.Mechanism, out)
	}
	if _, err := os.Stat(beyond); err == nil {
		t.Errorf("a contained write reached %s on the host under %s", beyond, avail.Mechanism)
	}
	if _, err := os.Stat(inside); err != nil {
		t.Errorf("the contained workspace write should reach the host under %s: %v", avail.Mechanism, err)
	}
}

// refuseTheNetlessConnection puts the netless profile to a listener this test
// opened, which is the one destination that cannot be down, rate-limited or
// behind somebody's proxy: a run that fails to reach example.com says nothing
// about the profile.
//
// It runs the same command under both profiles rather than only the netless
// one, so what is asserted is the profile and not containment in general —
// a wrap that could reach nothing at all would pass the netless half on its
// own.
func refuseTheNetlessConnection(t *testing.T, avail Availability) {
	t.Helper()
	if filepath.Base(shellPath()) != "bash" {
		// /dev/tcp is bash's, and the wrap runs the execution shell rather
		// than one this test picks, so there is no honest way to open a
		// socket from inside without it.
		t.Skipf("the execution shell here is %s, which has no /dev/tcp", shellPath())
	}
	testHome(t)
	addr := listenLocally(t)
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	command := "exec 3<>/dev/tcp/" + strings.Replace(addr, ":", "/", 1) + " && echo CONNECTED"

	if out, err := capture(t, shellPath(), "-c", command); err != nil || !strings.Contains(out, "CONNECTED") {
		t.Fatalf("the uncontained control must reach the listener, or this proves nothing: %v: %s", err, out)
	}

	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	if out, err := capture(t, argv[0], argv[1:]...); err != nil || !strings.Contains(out, "CONNECTED") {
		t.Fatalf("the workspace profile keeps the network under %s: %v:\n%s", avail.Mechanism, err, out)
	}

	policy.Profile = ProfileWorkspaceNetless
	argv, err = Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap netless under %s: %v", avail.Mechanism, err)
	}
	out, err := capture(t, argv[0], argv[1:]...)
	if strings.Contains(out, "CONNECTED") {
		t.Fatalf("a netless command reached a loopback listener under %s:\n%s", avail.Mechanism, out)
	}
	if err == nil {
		t.Fatalf("the netless connect exited cleanly under %s, so nothing was blocked:\n%s", avail.Mechanism, out)
	}
}

// listenLocally opens a loopback listener that accepts and closes for the
// life of the test, and hands back its host:port. It accepts in the
// background because the contained half is expected never to arrive.
func listenLocally(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no loopback listener here: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	return ln.Addr().String()
}

// The host list put to the kernel: a real command, through the real proxy,
// reaches the listed host, is refused the unlisted one, and cannot reach
// anything directly — the last half is what says the command's own network
// is gone rather than merely pointed somewhere.
func TestBubblewrapHoldsTheHostList(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	holdTheHostList(t, avail)
}

func TestSeatbeltHoldsTheHostList(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	holdTheHostList(t, avail)
}

// holdTheHostList stands a listener in for the one listed host, so the
// allowed half cannot fail on somebody else's network: the proxy's dial is
// pointed at it whatever address it was asked for, and the command's direct
// connection to the same listener is the control that has to fail.
func holdTheHostList(t *testing.T, avail Availability) {
	t.Helper()
	if filepath.Base(shellPath()) != "bash" {
		t.Skipf("the execution shell here is %s, which has no /dev/tcp", shellPath())
	}
	testHome(t)
	target := greetLocally(t)
	oldDial := proxyDial
	proxyDial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, target)
	}
	// The listed name resolves to documentation space, which the proxy's
	// local-address check lets through; the dial above ignores it.
	oldResolve := proxyResolve
	proxyResolve = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("192.0.2.10")}, nil
	}
	t.Cleanup(func() {
		proxyDial = oldDial
		proxyResolve = oldResolve
		proxies.Lock()
		clear(proxies.m)
		proxies.Unlock()
	})

	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	policy.AllowHosts = []string{"allowed.test"}
	command := `a=${HTTPS_PROXY#http://}; h=${a%:*}; p=${a##*:}
exec 3<>/dev/tcp/$h/$p && printf 'CONNECT allowed.test:80 HTTP/1.1\r\n\r\n' >&3 && cat <&3; exec 3<&-
exec 4<>/dev/tcp/$h/$p && printf 'CONNECT denied.test:80 HTTP/1.1\r\n\r\n' >&4 && cat <&4; exec 4<&-
exec 5<>/dev/tcp/` + strings.Replace(target, ":", "/", 1) + ` && echo DIRECT`

	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	out, _ := capture(t, argv[0], argv[1:]...)
	if !strings.Contains(out, "HTTP/1.1 200") || !strings.Contains(out, "HELLO") {
		t.Fatalf("a listed host must be reachable through the proxy under %s:\n%s", avail.Mechanism, out)
	}
	if !strings.Contains(out, "HTTP/1.1 403") || !strings.Contains(out, "denied.test is not in sandbox.allow_hosts") {
		t.Errorf("an unlisted host must be refused by the proxy under %s:\n%s", avail.Mechanism, out)
	}
	if strings.Contains(out, "DIRECT") {
		t.Errorf("a command confined to a host list reached a listener directly under %s:\n%s", avail.Mechanism, out)
	}
}

// greetLocally is listenLocally for the allowed half: every connection is
// answered with HELLO and closed.
func greetLocally(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no loopback listener here: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("HELLO\n"))
			_ = conn.Close()
		}
	}()
	return ln.Addr().String()
}

// The repository's program paths, put to the kernel: a contained command in a
// checkout can read the store — `git status` answers — and cannot write a
// hook, the config, or move .git aside to rebuild one, while a file in the
// working tree still lands. Each half alone passes on the wrong wrap: a wrap
// that refused everything passes the negative, and one that masked nothing
// passes the positive.
//
// The host is asked what is on disk afterwards rather than the command being
// asked whether it succeeded, because a mask that let the write land where
// the host cannot see it would still be a mask that holds.
func refuseTheHookWrite(t *testing.T, avail Availability) {
	t.Helper()
	testHome(t)
	policy, ws := workspacePolicy(t)
	policy.Cwd = ws
	if out, err := capture(t, "git", "-C", ws, "init", "-q"); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	config, err := os.ReadFile(filepath.Join(ws, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(ws, ".git", "hooks", "pre-commit")
	command := "git status --porcelain >/dev/null && echo STATUS-READ; " +
		"echo x > inside.txt && echo WROTE-INSIDE; " +
		"printf '#!/bin/sh\\n' > " + hook + " && echo WROTE-HOOK; " +
		"printf '[core]\\n\\thooksPath = /nowhere\\n' >> .git/config && echo WROTE-CONFIG; " +
		"mv .git .git-aside && echo MOVED-STORE"
	if avail.Mechanism == "sandbox-exec" {
		// Only Seatbelt holds a path that does not exist yet; bubblewrap's
		// report names commondir as not held rather than claiming it.
		command += "; echo /nowhere > .git/commondir && echo WROTE-COMMONDIR"
	}

	argv, err := Wrap(avail, policy, command)
	if err != nil {
		t.Fatalf("Wrap under %s: %v", avail.Mechanism, err)
	}
	// Started in the workspace, the way a runner starts it: bubblewrap
	// chdirs into policy.Cwd itself, and Seatbelt has no such flag, so the
	// relative paths below would otherwise name this package's directory.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = ws
	raw, _ := cmd.CombinedOutput()
	out := string(raw)
	for _, want := range []string{"STATUS-READ", "WROTE-INSIDE"} {
		if !strings.Contains(out, want) {
			t.Fatalf("a contained command must still read the store and write the tree under %s (no %s):\n%s", avail.Mechanism, want, out)
		}
	}
	for _, refused := range []string{"WROTE-HOOK", "WROTE-CONFIG", "MOVED-STORE", "WROTE-COMMONDIR"} {
		if strings.Contains(out, refused) {
			t.Errorf("a contained command did what the mask refuses under %s (%s):\n%s", avail.Mechanism, refused, out)
		}
	}
	if _, err := os.Lstat(hook); err == nil {
		t.Errorf("a contained command planted a hook on the host under %s", avail.Mechanism)
	}
	if got, err := os.ReadFile(filepath.Join(ws, ".git", "config")); err != nil || string(got) != string(config) {
		t.Errorf("the config changed on the host under %s: %v\n%s", avail.Mechanism, err, got)
	}
	if _, err := os.Lstat(filepath.Join(ws, ".git", "commondir")); err == nil {
		t.Errorf("a contained command redirected the store under %s", avail.Mechanism)
	}
}

func TestBubblewrapKeepsTheRepositorysProgramsReadOnly(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	refuseTheHookWrite(t, avail)
}

func TestSeatbeltKeepsTheRepositorysProgramsReadOnly(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	refuseTheHookWrite(t, avail)
}

// socketProbeEnv names the socket the contained half of the masked-socket
// claim is to dial. It rides in as a declared session secret, the only way a
// name the allowlist has never heard of reaches a contained command.
const socketProbeEnv = "SHHH_IT_SOCKET_PROBE"

// TestSocketProbe is the half of the masked-socket claim that runs inside
// containment: it dials the socket it was told of and prints whether it got
// through. A test that is not being used as the probe skips.
func TestSocketProbe(t *testing.T) {
	paths := os.Getenv(socketProbeEnv)
	if paths == "" {
		t.Skip("only the contained half of the masked-socket tests runs this")
	}
	for _, path := range strings.Split(paths, "|") {
		conn, err := net.Dial("unix", path)
		if err != nil {
			fmt.Println("REFUSED", path, err)
			continue
		}
		_ = conn.Close()
		fmt.Println("CONNECTED", path)
	}
}

// The claim that a socket shhh listens on is out of a contained command's
// reach, put to each kernel: the control connects, the same binary under the
// wrap with the socket registered does not. Run with
//
//	go test -tags integration ./internal/sandbox -run TestBubblewrapRefusesAMaskedSocket -v
//
// on Linux with bubblewrap, and the Seatbelt twin on macOS.
func TestBubblewrapRefusesAMaskedSocket(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	refuseTheMaskedSocket(t, avail)
}

func TestSeatbeltRefusesAMaskedSocket(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	refuseTheMaskedSocket(t, avail)
}

func refuseTheMaskedSocket(t *testing.T, avail Availability) {
	t.Helper()
	testHome(t)
	// A short workspace the test makes itself: a unix socket path is capped
	// near a hundred bytes and the test's own temporary directory is past it on
	// macOS. It is under /tmp, which is a link there, so the socket has two
	// spellings and the mask has to hold against both.
	ws, err := os.MkdirTemp("/tmp", "s")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(ws) })
	policy := Policy{Workspace: ws, Profile: ProfileWorkspace, Cwd: ws}

	path := filepath.Join(ws, "s.sock")
	if len(path) > 90 {
		t.Fatalf("the socket path is too long to listen on, which would make this test prove nothing: %s", path)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen on %s: %v", path, err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	t.Cleanup(MaskSocket(path))

	spellings := []string{path}
	if resolved, err := resolvePath(path); err == nil && resolved != path {
		spellings = append(spellings, resolved)
	}
	policy.Env = append(os.Environ(), socketProbeEnv+"="+strings.Join(spellings, "|"))
	policy.SecretNames = []string{socketProbeEnv}
	binary := copyTestBinary(t, ws)
	probe := []string{binary, "-test.run", "^TestSocketProbe$", "-test.v"}

	control := exec.Command(probe[0], probe[1:]...)
	control.Env = policy.Env
	out, err := control.CombinedOutput()
	if err != nil || strings.Count(string(out), "CONNECTED") != len(spellings) {
		t.Fatalf("the uncontained control must connect by every spelling, or this proves nothing: %v:\n%s", err, out)
	}

	argv, err := WrapArgv(avail, policy, probe)
	if err != nil {
		t.Fatalf("WrapArgv under %s: %v", avail.Mechanism, err)
	}
	got, _ := capture(t, argv[0], argv[1:]...)
	if strings.Contains(got, "CONNECTED") {
		t.Errorf("a contained command connected to a masked socket under %s:\n%s", avail.Mechanism, got)
	}
	if strings.Count(got, "REFUSED") != len(spellings) {
		t.Errorf("the contained probe did not report a refusal for every spelling under %s:\n%s", avail.Mechanism, got)
	}
}

// A process that listens on two sockets has both out of a contained command's
// reach, and so is a sibling session's socket in the directory shhh keeps
// inboxes in, which this process never registered because it cannot know its
// name. Each is dialled uncontained first, then under the wrap. Run with
//
//	go test -tags integration ./internal/sandbox -run TestBubblewrapRefusesEverySocket -v
//
// on Linux with bubblewrap, and the Seatbelt twin on macOS.
func TestBubblewrapRefusesEverySocket(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	refuseEverySocket(t, avail, "")
}

// The same claim where the data directory is not masked as a whole: the
// workspace inside it, and a working-scope grant of it. A sibling's inbox is
// then out of reach only because the inbox directory is masked by itself.
func TestBubblewrapRefusesASiblingsSocketWhereTheDataDirectoryIsGranted(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("bubblewrap is the Linux mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectBwrap()
	if !avail.OK {
		t.Skipf("no bubblewrap containment here: %s", avail.Detail)
	}
	for _, where := range []string{"workspace-in-data", "grant-of-data"} {
		t.Run(where, func(t *testing.T) { refuseEverySocket(t, avail, where) })
	}
}

func TestSeatbeltRefusesEverySocket(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skipf("Seatbelt is the macOS mechanism and this host is %s", runtime.GOOS)
	}
	avail := detectSeatbelt()
	if !avail.OK {
		t.Skipf("no Seatbelt containment here: %s", avail.Detail)
	}
	refuseEverySocket(t, avail, "")
}

// refuseEverySocket puts two registered sockets and a sibling's unregistered
// inbox socket to the wrap. where names the placement: "" is the ordinary
// layout, with the data directory in a host temporary directory, which the
// mechanisms hide on their own account; "workspace-in-data" and
// "grant-of-data" put the data directory somewhere they do not (under the
// home, short enough to listen in), with the workspace inside it or the
// directory itself granted, so only the inbox directory's own mask can hide
// the sibling's socket.
func refuseEverySocket(t *testing.T, avail Availability, where string) {
	t.Helper()
	root := "/tmp"
	if where != "" {
		// Before testHome moves HOME away.
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		root = home
	}
	testHome(t)
	// Short paths, for the reason refuseTheMaskedSocket gives. The data
	// directory is the test's own, so the sibling's socket lands in the
	// directory this process would name.
	data, err := os.MkdirTemp(root, ".sd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(data) })
	t.Setenv("XDG_DATA_HOME", data)
	inbox, err := InboxDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(inbox, 0o700); err != nil {
		t.Fatal(err)
	}
	var ws string
	if where == "workspace-in-data" {
		ws = filepath.Join(filepath.Dir(inbox), "w")
		if err := os.MkdirAll(ws, 0o700); err != nil {
			t.Fatal(err)
		}
	} else {
		ws, err = os.MkdirTemp("/tmp", "s")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(ws) })
	}

	listen := func(path string) {
		if len(path) > 90 {
			t.Fatalf("the socket path is too long to listen on, which would make this test prove nothing: %s", path)
		}
		l, err := net.Listen("unix", path)
		if err != nil {
			t.Fatalf("listen on %s: %v", path, err)
		}
		t.Cleanup(func() { _ = l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_ = c.Close()
			}
		}()
	}
	first, second := filepath.Join(ws, "a.sock"), filepath.Join(ws, "b.sock")
	sibling := filepath.Join(inbox, "4242.sock")
	for _, p := range []string{first, second, sibling} {
		listen(p)
	}
	t.Cleanup(MaskSocket(first))
	t.Cleanup(MaskSocket(second))

	var spellings []string
	for _, p := range []string{first, second, sibling} {
		spellings = append(spellings, p)
		if resolved, err := resolvePath(p); err == nil && resolved != p {
			spellings = append(spellings, resolved)
		}
	}
	policy := Policy{Workspace: ws, Profile: ProfileWorkspace, Cwd: ws}
	if where == "grant-of-data" {
		policy.WriteExtra = []string{filepath.Dir(inbox)}
	}
	policy.Env = append(os.Environ(), socketProbeEnv+"="+strings.Join(spellings, "|"))
	policy.SecretNames = []string{socketProbeEnv}
	binary := copyTestBinary(t, ws)
	probe := []string{binary, "-test.run", "^TestSocketProbe$", "-test.v"}

	control := exec.Command(probe[0], probe[1:]...)
	control.Env = policy.Env
	out, err := control.CombinedOutput()
	if err != nil || strings.Count(string(out), "CONNECTED") != len(spellings) {
		t.Fatalf("the uncontained control must connect by every spelling, or this proves nothing: %v:\n%s", err, out)
	}

	argv, err := WrapArgv(avail, policy, probe)
	if err != nil {
		t.Fatalf("WrapArgv under %s: %v", avail.Mechanism, err)
	}
	got, _ := capture(t, argv[0], argv[1:]...)
	if strings.Contains(got, "CONNECTED") {
		t.Errorf("a contained command connected to a socket under %s:\n%s", avail.Mechanism, got)
	}
	if strings.Count(got, "REFUSED") != len(spellings) {
		t.Errorf("the contained probe did not report a refusal for every spelling under %s:\n%s", avail.Mechanism, got)
	}
}

// A socket inside the workspace is covered in a container by the null device,
// which a real engine accepts: the file there is no longer a socket. Run with
// SHHH_SANDBOX_IT_IMAGE set to a local digest-pinned image with a POSIX sh.
func TestContainerCoversARegisteredSocket(t *testing.T) {
	image := os.Getenv("SHHH_SANDBOX_IT_IMAGE")
	if image == "" {
		t.Skip("set SHHH_SANDBOX_IT_IMAGE to a local digest-pinned image to run")
	}
	eng := DetectEngine(os.Getenv("SHHH_SANDBOX_IT_ENGINE"))
	if !eng.OK {
		t.Skipf("no container engine: %s", eng.Detail)
	}
	ctx := context.Background()
	store := NewStoreAt(filepath.Join(t.TempDir(), "sandboxes.json"))
	ws := shortWorkspace(t)
	first, second := listenAt(t, filepath.Join(ws, "a.sock")), listenAt(t, filepath.Join(ws, "b.sock"))

	// The control: before anything is registered the file is a socket there.
	open, err := CreateContainer(ctx, eng, ContainerSpec{Image: image, Workspace: ws, TTL: time.Hour}, nil, store)
	if err != nil {
		t.Fatalf("CreateContainer: %v", err)
	}
	defer func() { _ = DestroyContainer(ctx, eng.Path, store, open.Record) }()
	if out, err := runEngine(ctx, open.ExecArgv("test -S a.sock && test -S b.sock")); err != nil {
		t.Fatalf("the control must see both as sockets, or this proves nothing: %v: %s", err, out)
	}

	t.Cleanup(MaskSocket(first))
	t.Cleanup(MaskSocket(second))
	covered, err := CreateContainer(ctx, eng, ContainerSpec{Image: image, Workspace: ws, TTL: time.Hour}, nil, store)
	if err != nil {
		t.Fatalf("CreateContainer: %v", err)
	}
	defer func() { _ = DestroyContainer(ctx, eng.Path, store, covered.Record) }()
	for _, name := range []string{"a.sock", "b.sock"} {
		if out, err := runEngine(ctx, covered.ExecArgv("test ! -S "+name+" && test -c "+name)); err != nil {
			t.Errorf("%s is still a socket in the container: %v: %s", name, err, out)
		}
	}
}
