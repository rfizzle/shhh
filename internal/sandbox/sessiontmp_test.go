package sandbox

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/rfizzle/shhh/internal/scope/mask"
	"github.com/rfizzle/shhh/internal/storage"
)

// forgetScratch clears the registration the readers see, now and when the
// test ends: it is process-global, and a test that leaves it set leaks the
// exemption into the next.
func forgetScratch(t *testing.T) {
	t.Helper()
	mask.SetSessionTmpDir("")
	t.Cleanup(func() { mask.SetSessionTmpDir("") })
}

// The readers may read one directory under shhh's own files, so it is
// registered only where TMPDIR really points at it: Seatbelt's. Bubblewrap's
// TMPDIR is a private tmpfs, and what is registered there would exempt a
// directory the command never sees.
func TestPrivatiseTmp_RegistersTheScratchOnlyWhereTmpdirPointsAtIt(t *testing.T) {
	testHome(t)
	stubHostTemp(t)
	forgetScratch(t)
	policy, _ := workspacePolicy(t)

	b, err := resolvePolicy(policy, "bwrap")
	if err != nil {
		t.Fatal(err)
	}
	if got := mask.SessionTmpDir(); got != "" {
		t.Fatalf("bubblewrap's tmpdir %q is not the session's own scratch, but %q is registered", b.tmpdir, got)
	}

	s, err := resolvePolicy(policy, "sandbox-exec")
	if err != nil {
		t.Fatal(err)
	}
	if got := mask.SessionTmpDir(); got == "" || got != s.tmpdir {
		t.Fatalf("registered %q, want the directory TMPDIR points at, %q", got, s.tmpdir)
	}
}

// A nested contained process reuses the directory it inherited; it is the one
// registered, since it is the one TMPDIR names.
func TestPrivatiseTmp_RegistersAnInheritedScratch(t *testing.T) {
	testHome(t)
	stubHostTemp(t)
	forgetScratch(t)
	state, err := storage.Dir()
	if err != nil {
		t.Fatal(err)
	}
	inherited := mkdir(t, filepath.Join(state, "tmp", "outer-session"))
	t.Setenv("TMPDIR", inherited)
	policy, _ := workspacePolicy(t)

	s, err := resolvePolicy(policy, "sandbox-exec")
	if err != nil {
		t.Fatal(err)
	}
	want := resolvedPath(t, inherited)
	if s.tmpdir != want || mask.SessionTmpDir() != want {
		t.Fatalf("tmpdir %q, registered %q, want both %q", s.tmpdir, mask.SessionTmpDir(), want)
	}
}

// A number that has gone can be given to a new process before any sweep: it
// must not find the leftovers of the one that had it, because the readers
// read this directory.
func TestSessionTmpDir_StartsEmptyWhenAGoneProcessLeftItsName(t *testing.T) {
	testHome(t)
	state, err := storage.Dir()
	if err != nil {
		t.Fatal(err)
	}
	mine := mkdir(t, filepath.Join(state, "tmp", strconv.Itoa(os.Getpid())))
	stale := filepath.Join(mine, "stale")
	if err := os.WriteFile(stale, []byte("left by a process that had this number"), 0o600); err != nil {
		t.Fatal(err)
	}
	scratchMu.Lock()
	was := scratchMade
	scratchMade = false
	scratchMu.Unlock()
	t.Cleanup(func() {
		scratchMu.Lock()
		scratchMade = was
		scratchMu.Unlock()
	})

	dir, err := sessionTmpDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "stale")); !os.IsNotExist(err) {
		t.Fatalf("the first make in a process must start empty, stat err = %v", err)
	}

	kept := filepath.Join(dir, "kept")
	if err := os.WriteFile(kept, []byte("this process's own"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := sessionTmpDir(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(kept); err != nil {
		t.Fatalf("a later call must keep this process's own files: %v", err)
	}
}

// The name can be swapped between the check that it is a directory and the
// resolve that returns it. The value returned is what must be this process's
// own name below the resolved base, so a resolve that lands elsewhere is
// refused and nothing stays registered.
func TestSessionTmpDir_RefusesAResolveThatLandsElsewhere(t *testing.T) {
	testHome(t)
	stubHostTemp(t)
	forgetScratch(t)
	state, err := storage.Dir()
	if err != nil {
		t.Fatal(err)
	}
	policy, _ := workspacePolicy(t)
	if _, err := resolvePolicy(policy, "sandbox-exec"); err != nil {
		t.Fatal(err)
	}
	elsewhere := mkdir(t, filepath.Join(state, "evidence"))
	old := resolveScratch
	resolveScratch = func(string) (string, error) { return elsewhere, nil }
	t.Cleanup(func() { resolveScratch = old })

	if dir, err := sessionTmpDir(); err == nil {
		t.Fatalf("sessionTmpDir() = %q, nil; want an error for a resolve that lands elsewhere", dir)
	}
	if _, err := resolvePolicy(policy, "sandbox-exec"); err == nil {
		t.Fatal("a wrap was built over a scratch that resolved elsewhere")
	}
	if got := mask.SessionTmpDir(); got != "" {
		t.Fatalf("%q is still registered after the refusal", got)
	}
}

// A contained command can remove its own TMPDIR and put a link of the same
// name in its place. The directory is then not the one this process made, and
// the target must not become the scratch, be handed out as TMPDIR or stay
// registered from the call before.
func TestSessionTmpDir_RefusesAScratchReplacedByALink(t *testing.T) {
	testHome(t)
	stubHostTemp(t)
	forgetScratch(t)
	state, err := storage.Dir()
	if err != nil {
		t.Fatal(err)
	}
	policy, _ := workspacePolicy(t)
	if _, err := resolvePolicy(policy, "sandbox-exec"); err != nil {
		t.Fatal(err)
	}
	if mask.SessionTmpDir() == "" {
		t.Fatal("the first call should have registered the scratch")
	}

	mine := filepath.Join(state, "tmp", strconv.Itoa(os.Getpid()))
	target := mkdir(t, filepath.Join(state, "evidence"))
	if err := os.RemoveAll(mine); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, mine); err != nil {
		t.Fatal(err)
	}

	if dir, err := sessionTmpDir(); err == nil {
		t.Fatalf("sessionTmpDir() = %q, nil; want an error for a link in place of the directory", dir)
	}
	if _, err := resolvePolicy(policy, "sandbox-exec"); err == nil {
		t.Fatal("a wrap was built over a scratch that is a link")
	}
	if got := mask.SessionTmpDir(); got != "" {
		t.Fatalf("%q is still registered after the refusal", got)
	}
}
