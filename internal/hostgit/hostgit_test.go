package hostgit

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/hostgit/hostgittest"
)

// An inherited override set is replaced whole rather than extended: the
// variables are numbered, and GIT_CONFIG_PARAMETERS is read after them.
func TestEnvReplacesWhateverConfigWasInherited(t *testing.T) {
	base := []string{
		"HOME=/home/someone",
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=core.fsmonitor",
		"GIT_CONFIG_VALUE_0=/tmp/attacker",
		"GIT_CONFIG_PARAMETERS='core.fsmonitor'='/tmp/attacker'",
	}
	env := Env(base)
	want := []string{
		"HOME=/home/someone",
		"GIT_CONFIG_COUNT=3",
		"GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=",
		"GIT_CONFIG_KEY_1=diff.ignoreSubmodules", "GIT_CONFIG_VALUE_1=all",
		"GIT_CONFIG_KEY_2=submodule.recurse", "GIT_CONFIG_VALUE_2=false",
	}
	if !slices.Equal(env, want) {
		t.Fatalf("Env(base) =\n%q\nwant\n%q", env, want)
	}
	for _, pair := range env {
		if strings.Contains(pair, "attacker") {
			t.Fatalf("an inherited program survived: %q", pair)
		}
	}
}

// Every command the session runs is handed git's own switches for the
// programs a reading can do without, in place of whatever it inherited: an
// inherited numbered set would renumber them, GIT_CONFIG_PARAMETERS would be
// read after them, and an inherited pager or lock setting is replaced.
func TestSessionEnvReplacesWhatWasInherited(t *testing.T) {
	base := []string{
		"HOME=/home/someone",
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=core.fsmonitor",
		"GIT_CONFIG_VALUE_0=/tmp/attacker",
		"GIT_CONFIG_PARAMETERS='core.fsmonitor'='/tmp/attacker'",
		"GIT_OPTIONAL_LOCKS=1",
		"GIT_PAGER=/tmp/attacker",
	}
	env := SessionEnv(base)
	want := []string{
		"HOME=/home/someone",
		"GIT_CONFIG_COUNT=4",
		"GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=",
		"GIT_CONFIG_KEY_1=log.showSignature", "GIT_CONFIG_VALUE_1=false",
		"GIT_CONFIG_KEY_2=diff.submodule", "GIT_CONFIG_VALUE_2=short",
		"GIT_CONFIG_KEY_3=log.diffMerges", "GIT_CONFIG_VALUE_3=separate",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_PAGER=cat",
	}
	if !slices.Equal(env, want) {
		t.Fatalf("SessionEnv(base) =\n%q\nwant\n%q", env, want)
	}
	if !slices.Equal(SessionPairs(), want[1:]) {
		t.Fatalf("SessionPairs() = %q, want %q", SessionPairs(), want[1:])
	}
	if got := SessionEnv(nil); !slices.Contains(got, "GIT_PAGER=cat") || len(got) <= len(want)-1 {
		t.Fatalf("a nil base is this process's environment with the pairs, got %q", got)
	}
}

// shhh's own git keeps exactly its own overrides, whatever the session's
// environment it is handed carries: the session's pairs are dropped, not
// merged, so a reading of the index between rounds still refreshes it.
func TestEnvStillCarriesOnlyItsThreeOverrides(t *testing.T) {
	env := Env(SessionEnv([]string{"HOME=/home/someone"}))
	want := []string{
		"HOME=/home/someone",
		"GIT_CONFIG_COUNT=3",
		"GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=",
		"GIT_CONFIG_KEY_1=diff.ignoreSubmodules", "GIT_CONFIG_VALUE_1=all",
		"GIT_CONFIG_KEY_2=submodule.recurse", "GIT_CONFIG_VALUE_2=false",
	}
	if !slices.Equal(env, want) {
		t.Fatalf("Env(SessionEnv(base)) =\n%q\nwant\n%q", env, want)
	}
}

// The drivers reported are the checkout's own — its local and worktree
// configuration, and what that includes — and never the person's global
// configuration; a directory outside any repository names none, and a store
// that cannot be read is an error, never an empty answer.
func TestNamedProgramsReadsTheCheckoutsOwnScopeOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	ctx := context.Background()
	repo := func(t *testing.T, config string) string {
		t.Helper()
		dir := t.TempDir()
		if out, err := Command(ctx, dir, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init: %v: %s", err, out)
		}
		f, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(config); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	local := repo(t, "[diff \"x\"]\n\ttextconv = mk\n")
	if got, err := NamedPrograms(ctx, local); err != nil || !slices.Equal(got, []string{"diff.x.textconv"}) {
		t.Fatalf("a local converter: got %q, %v", got, err)
	}
	ext := repo(t, "[diff]\n\texternal = mk\n[diff \"Y\"]\n\tcommand = mk\n[diff \"z\"]\n\tcachetextconv = true\n")
	if got, err := NamedPrograms(ctx, ext); err != nil || !slices.Equal(got, []string{"diff.external", "diff.Y.command"}) &&
		!slices.Equal(got, []string{"diff.external", "diff.y.command"}) {
		t.Fatalf("an external diff and a driver command: got %q, %v", got, err)
	}
	// A format that verifies a signature is a program the configuration
	// chooses too: a pretty alias or format.pretty holding %G, and no other.
	formats := repo(t, "[pretty]\n\tsig = %h %G?\n\tplain = %h %s\n[format]\n\tpretty = %GS\n")
	if got, err := NamedPrograms(ctx, formats); err != nil || !slices.Equal(got, []string{"pretty.sig", "format.pretty"}) {
		t.Fatalf("a signature format: got %q, %v", got, err)
	}
	for key, want := range map[string]bool{"pretty.sig": true, "format.pretty": true, "diff.x.textconv": false, "diff.external": false} {
		if FormatKey(key) != want {
			t.Errorf("FormatKey(%q) = %v", key, !want)
		}
	}

	included := repo(t, "[include]\n\tpath = ../inc.cfg\n")
	if err := os.WriteFile(filepath.Join(included, "inc.cfg"), []byte("[diff \"x\"]\n\ttextconv = mk\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := NamedPrograms(ctx, included); err != nil || !slices.Equal(got, []string{"diff.x.textconv"}) {
		t.Fatalf("a converter a working-tree file includes: got %q, %v", got, err)
	}

	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[diff \"g\"]\n\ttextconv = mine\n[diff]\n\texternal = mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := NamedPrograms(ctx, repo(t, "")); err != nil || len(got) != 0 {
		t.Fatalf("the person's global configuration is theirs: got %q, %v", got, err)
	}
	if got, err := NamedPrograms(ctx, t.TempDir()); err != nil || len(got) != 0 {
		t.Fatalf("outside a repository: got %q, %v", got, err)
	}

	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, ".git"), []byte("gitdir: "+filepath.Join(broken, "missing")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := NamedPrograms(ctx, broken); err == nil {
		t.Fatalf("a store that cannot be read answered %q and no error", got)
	}
	bad := repo(t, "[diff \"x\"\n\ttextconv = mk\n")
	if got, err := NamedPrograms(ctx, bad); err == nil {
		t.Fatalf("a configuration that does not parse answered %q and no error", got)
	}
}

func TestCommandPutsEachVerbsFlagsAfterIt(t *testing.T) {
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"status", "--porcelain"},
			[]string{"--no-pager", "-C", "/w", "status", IgnoreSubmodules, "--porcelain"}},
		{[]string{"diff", "HEAD", "--binary"},
			[]string{"--no-pager", "-C", "/w", "diff", "--no-ext-diff", "--no-textconv", IgnoreSubmodules, "HEAD", "--binary"}},
		{[]string{"diff-index", "HEAD"},
			[]string{"--no-pager", "-C", "/w", "diff-index", IgnoreSubmodules, "HEAD"}},
		{[]string{"log", "-1"},
			[]string{"--no-pager", "-C", "/w", "log", "--no-ext-diff", "--no-textconv", "--no-show-signature", "-1"}},
		// A -c's value is not the verb, and a verb with nothing to shut
		// takes nothing.
		{[]string{"-c", "user.name=shhh", "commit", "-m", "x"},
			[]string{"--no-pager", "-C", "/w", "-c", "user.name=shhh", "commit", "-m", "x"}},
		{[]string{"rev-parse", "HEAD"},
			[]string{"--no-pager", "-C", "/w", "rev-parse", "HEAD"}},
	}
	for _, c := range cases {
		cmd := Command(context.Background(), "/w", c.args...)
		if got := cmd.Args[1:]; !slices.Equal(got, c.want) {
			t.Errorf("Command(%q) =\n%q\nwant\n%q", c.args, got, c.want)
		}
		if !slices.Contains(cmd.Env, "GIT_CONFIG_KEY_0=core.fsmonitor") {
			t.Errorf("Command(%q) should run under Env", c.args)
		}
	}
	if got := Command(context.Background(), "", "merge-file", "-p").Args[1:]; !slices.Equal(got, []string{"--no-pager", "merge-file", "-p"}) {
		t.Errorf("an empty dir should pass no -C, got %q", got)
	}
}

// A submodule a contained command made and staged, with a store it wrote,
// is not asked anything by the readings that compare the working tree.
func TestTheReadingsRunNothingFromAPlantedSubmodule(t *testing.T) {
	p := hostgittest.PlantedSubmodule(t)
	p.Control(t, "status", "--porcelain")

	for _, args := range [][]string{
		{"status", "--porcelain=v2", "--branch", "--untracked-files=normal", "-z"},
		{"status", "--porcelain", "-z", "-uall"},
		{"diff"},
		{"diff", "HEAD", "--binary"},
		{"diff-index", "HEAD"},
		{"diff-files"},
	} {
		p.Stir(t)
		if out, err := Command(context.Background(), p.Root, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
		}
		if p.Ran() {
			t.Fatalf("git %s ran the planted submodule's filter", strings.Join(args, " "))
		}
	}
}

// The index is consulted: a tracked file that matches a pattern is not
// ignored, an untracked one is, and a list with none of them is an empty
// answer and not a failure.
func TestHostGit_CheckIgnoreConsultsTheIndex(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := Command(context.Background(), dir, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init")
	for name, body := range map[string]string{".gitignore": "*.log\n", "kept.log": "x\n", "scratch.log": "x\n", "plain.txt": "x\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run("add", "-f", "kept.log")

	got, err := CheckIgnore(context.Background(), dir, []string{"kept.log", "scratch.log", "plain.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got["scratch.log"] {
		t.Fatalf("only the untracked match is ignored, got %v", got)
	}
	got, err = CheckIgnore(context.Background(), dir, []string{"plain.txt"})
	if err != nil || len(got) != 0 {
		t.Fatalf("none ignored is an empty answer, got %v, %v", got, err)
	}
	if _, err := CheckIgnore(context.Background(), t.TempDir(), []string{"a.log"}); err == nil {
		t.Fatal("outside a checkout the call fails")
	}
}
