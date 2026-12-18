package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/approval"
	"github.com/rfizzle/shhh/internal/logs"
	"github.com/rfizzle/shhh/internal/process"
	"github.com/rfizzle/shhh/internal/scope"
)

func processInputCall(name, text string) llm.ToolCall {
	args, _ := json.Marshal(map[string]string{"action": "input", "name": name, "text": text})
	return llm.ToolCall{ID: "c2", Name: "process", Arguments: string(args)}
}

// A refusal of typed text leaves nothing of the text in the shared log: not
// when the run has no flag for it, not when the deny list names it, not when
// the safety table does.
func TestHeadlessApprover_ARefusedInputIsNotWrittenToTheLog(t *testing.T) {
	sup := newTestProcessSupervisor(t)
	started := headlessApprover(context.Background(), headlessApproval{opts: printOpts{yes: true}, run: fakeRun(&[]string{}), procSup: sup})
	started(processStartCall("sh", "cat"))
	for name, r := range map[string]headlessApproval{
		"no flag":        {},
		"the deny list":  {opts: printOpts{yes: true}, rules: approval.Router{Denylist: []string{"hunter2"}}},
		"a flagged line": {opts: printOpts{yes: true}},
	} {
		text := "hunter2\n"
		if name == "a flagged line" {
			text = "hunter2; git push --force\n"
		}
		path := filepath.Join(t.TempDir(), "shhh.log")
		logs.To(path)
		r.run, r.procSup = fakeRun(&[]string{}), sup
		got := headlessApprover(context.Background(), r)(processInputCall("sh", text))
		logs.To("")
		written, _ := os.ReadFile(path)
		if !strings.HasPrefix(got, "error:") || !strings.Contains(string(written), "call refused") {
			t.Fatalf("%s: not refused and logged: %q\n%s", name, got, written)
		}
		if strings.Contains(string(written), "hunter2") {
			t.Errorf("%s: the log line carries the typed text:\n%s", name, written)
		}
	}
}

// A line typed in pieces is judged whole: what is refused as a whole line is
// refused when its last piece arrives, and a refused piece leaves nothing of
// itself behind.
func TestHeadlessApprover_ASplitLineIsJudgedWhole(t *testing.T) {
	sup := newTestProcessSupervisor(t)
	yes := headlessApproval{opts: printOpts{yes: true}, rules: approval.Router{Denylist: []string{"touch"}}}
	yes.run, yes.procSup = fakeRun(&[]string{}), sup
	run := headlessApprover(context.Background(), yes)
	if got := run(processStartCall("sh", "cat")); !strings.Contains(got, "process sh:") {
		t.Fatalf("the process did not start: %q", got)
	}

	path := filepath.Join(t.TempDir(), "shhh.log")
	logs.To(path)
	first := run(processInputCall("sh", "tou"))
	second := run(processInputCall("sh", "ch DENIED-1\n"))
	logs.To("")
	written, _ := os.ReadFile(path)
	if !strings.Contains(first, "wrote 3 bytes") {
		t.Errorf("the first piece: %q", first)
	}
	if !strings.Contains(second, "on the deny list") {
		t.Errorf("the second piece joins the first and is refused: %q", second)
	}
	if strings.Contains(string(written), "tou") || strings.Contains(string(written), "DENIED") {
		t.Errorf("the log carries the typed text:\n%s", written)
	}
	// The refusal left the line open at "tou", so a line end closes it and the
	// next line is judged alone.
	if got := run(processInputCall("sh", "\n")); !strings.Contains(got, "wrote 1 bytes") {
		t.Errorf("a bare line end: %q", got)
	}

	if got := run(processInputCall("sh", "git push --for")); !strings.Contains(got, "wrote") {
		t.Fatalf("an unfinished flagged line is not itself flagged: %q", got)
	}
	if got := run(processInputCall("sh", "ce\n")); !strings.HasPrefix(got, "error: process input denied (") {
		t.Errorf("the joined force push is refused by the safety table: %q", got)
	}
	if got := run(processInputCall("sh", "\n")); !strings.Contains(got, "wrote 1 bytes") {
		t.Errorf("a bare line end: %q", got)
	}
	if got := run(processInputCall("sh", "ec")); !strings.Contains(got, "wrote 2 bytes") {
		t.Errorf("ec: %q", got)
	}
	if got := run(processInputCall("sh", "ho hi\n")); !strings.Contains(got, "wrote 6 bytes") {
		t.Errorf("a harmless split writes both pieces: %q", got)
	}

	long := run(processInputCall("sh", strings.Repeat("a", 4097)))
	if want := `error: the line typed into "sh" would be 4097 bytes with no line end; end it with some text and a newline in one call, or type less at once`; long != want {
		t.Errorf("the over-long line: %q, want %q", long, want)
	}
}

// A program that consumed typed text without a line end leaves a remainder the
// supervisor still holds; the next call is read as itself too, so the word the
// remainder would glue to is still judged.
func TestHeadlessApprover_AStaleRemainderDoesNotHideTheNextWord(t *testing.T) {
	sup := newTestProcessSupervisor(t)
	yes := headlessApproval{opts: printOpts{yes: true}, rules: approval.Router{Denylist: []string{"touch"}}}
	yes.run, yes.procSup = fakeRun(&[]string{}), sup
	run := headlessApprover(context.Background(), yes)
	if got := run(processStartCall("sh", "sh")); !strings.Contains(got, "process sh:") {
		t.Fatalf("the process did not start: %q", got)
	}
	for _, text := range []string{"head -c1 >/dev/null\n", "y"} {
		if got := run(processInputCall("sh", text)); !strings.Contains(got, "wrote") {
			t.Fatalf("%q: %q", text, got)
		}
	}
	if got := run(processInputCall("sh", "touch X\n")); !strings.Contains(got, "on the deny list") {
		t.Errorf("the line on its own is refused whatever was left over: %q", got)
	}
	if got := run(processInputCall("sh", "git push --force\n")); !strings.HasPrefix(got, "error: process input denied (") {
		t.Errorf("a force push is refused by the safety table whatever was left over: %q", got)
	}
}

// What a program took of a line can end inside a quote, and a quote swallows
// the rest of the text a path rule reads. The call is read as its own text as
// well, so a write where git runs a program, or a read of a masked path, is
// refused after the remainder as it is alone, and the shell never runs it.
func TestHeadlessApprover_AnOpenQuoteLeftBehindDoesNotHideAPath(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, home := filepath.Join(base, "ws"), filepath.Join(base, "home")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	for _, d := range []string{filepath.Join(ws, ".git", "hooks"), filepath.Join(home, ".ssh")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	key := filepath.Join(home, ".ssh", "id_rsa")
	if err := os.WriteFile(key, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sc, problems := scope.New(ws)
	if sc == nil {
		t.Fatal(problems)
	}
	t.Setenv("SHELL", "/bin/sh")
	sup, err := process.New(ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sup.Close)

	yes := headlessApproval{opts: printOpts{yes: true}, rules: approval.Router{Scope: sc, Workspace: ws}}
	yes.run, yes.procSup = fakeRun(&[]string{}), sup
	run := headlessApprover(context.Background(), yes)
	if got := run(processStartCall("sh", "sh")); !strings.Contains(got, "process sh:") {
		t.Fatalf("the process did not start: %q", got)
	}
	hook := filepath.Join(ws, ".git", "hooks", "pre-commit")
	write := "echo owned > " + hook + "\n"
	read := "cat " + key + "\n"
	for _, text := range []string{write, read} {
		if got := run(processInputCall("sh", text)); !strings.HasPrefix(got, "error:") {
			t.Fatalf("on its own %q is not refused: %q", text, got)
		}
	}
	for _, quote := range []string{"'", `"`, "$'"} {
		// head takes the bytes of the quote line and leaves the shell reading
		// the next one, so the supervisor remembers an open quote the program
		// has consumed.
		opener := "echo " + quote
		for _, text := range []string{fmt.Sprintf("head -c%d >/dev/null\n", len(opener)), opener} {
			if got := run(processInputCall("sh", text)); !strings.Contains(got, "wrote") {
				t.Fatalf("%q: %q", text, got)
			}
		}
		for _, text := range []string{write, read} {
			if got := run(processInputCall("sh", text)); !strings.HasPrefix(got, "error:") {
				t.Errorf("after echo %s, %q is not refused: %q", quote, text, got)
			}
		}
		if got := run(processInputCall("sh", "\n")); !strings.Contains(got, "wrote") {
			t.Fatalf("a bare line end: %q", got)
		}
	}
	if _, err := os.Stat(hook); err == nil {
		t.Error("the hook was written")
	}
}

// A byte the program consumed, left in front of a line that really is
// continued, must not hide the word the continuation builds: the call is read
// joined to every tail of what was typed since the line began, not only to all
// of it. A real sh under --yes; what the shell would have run is checked on
// disk.
func TestHeadlessApprover_AStaleByteBeforeAContinuationDoesNotHideTheWord(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, home := filepath.Join(base, "ws"), filepath.Join(base, "home")
	for _, d := range []string{ws, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/sh")
	sc, problems := scope.New(ws)
	if sc == nil {
		t.Fatal(problems)
	}
	for _, c := range []struct {
		name   string
		pieces []string
		// alone is the same line typed as one call, which is refused.
		alone string
	}{
		{"a deny-listed word", []string{"y", "tou\\\n", "ch X\n"}, "touch X\n"},
		{"the home directory", []string{"y", "r\\\n", "m -rf " + home + "\n"}, "rm -rf " + home + "\n"},
		{"a force push", []string{"y", "git push --for\\\n", "ce\n"}, "git push --force\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			sup, err := process.New(ws, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(sup.Close)
			yes := headlessApproval{opts: printOpts{yes: true}, rules: approval.Router{Scope: sc, Workspace: ws, Denylist: []string{"touch"}}}
			yes.run, yes.procSup = fakeRun(&[]string{}), sup
			run := headlessApprover(context.Background(), yes)
			if got := run(processStartCall("sh", "sh")); !strings.Contains(got, "process sh:") {
				t.Fatalf("the process did not start: %q", got)
			}
			if got := run(processInputCall("sh", c.alone)); !strings.HasPrefix(got, "error:") {
				t.Fatalf("on its own %q is not refused: %q", c.alone, got)
			}
			for _, text := range append([]string{"head -c1 >/dev/null\n"}, c.pieces[:len(c.pieces)-1]...) {
				if got := run(processInputCall("sh", text)); !strings.Contains(got, "wrote") {
					t.Fatalf("%q: %q", text, got)
				}
			}
			last := c.pieces[len(c.pieces)-1]
			if got := run(processInputCall("sh", last)); !strings.HasPrefix(got, "error:") {
				t.Errorf("the line the shell reads is not refused: %q", got)
			}
			if _, err := os.Stat(filepath.Join(ws, "X")); err == nil {
				t.Error("the shell ran touch")
			}
			if _, err := os.Stat(home); err != nil {
				t.Errorf("the home directory is gone: %v", err)
			}
		})
	}
}

// A byte a program consumed from inside one call is not read around. The rules
// read a call joined to what each earlier call left open, from the start of
// any of those calls; a program that took only part of what one call typed and
// left the rest of that call's line open leaves a reading they do not make, so
// a word built across that call and the next is missed. That is where this
// reading stops, and containment is the boundary, so this pins today's
// behaviour: a change that closes the gap has to change this test.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
func TestHeadlessApprover_AByteConsumedFromInsideOneCallIsNotReadAround(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("SHELL", "/bin/sh")
	sup, err := process.New(ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sup.Close)
	yes := headlessApproval{opts: printOpts{yes: true}, rules: approval.Router{Workspace: ws, Denylist: []string{"touch"}}}
	yes.run, yes.procSup = fakeRun(&[]string{}), sup
	run := headlessApprover(context.Background(), yes)
	if got := run(processStartCall("sh", "sh")); !strings.Contains(got, "process sh:") {
		t.Fatalf("the process did not start: %q", got)
	}
	// head takes the y; the shell keeps tou and its continuation, which the
	// supervisor remembers as one piece that begins with the y.
	for _, text := range []string{"head -c1 >/dev/null\n", "ytou\\\n", "ch X\n"} {
		if got := run(processInputCall("sh", text)); !strings.Contains(got, "wrote") {
			t.Fatalf("%q: %q", text, got)
		}
	}
	made := false
	for i := 0; i < 200 && !made; i++ {
		if _, err := os.Stat(filepath.Join(ws, "X")); err == nil {
			made = true
		} else {
			time.Sleep(20 * time.Millisecond)
		}
	}
	// What is pinned is the answer above: none of the three calls was refused.
	// Whether the line then runs is the host's: it takes a head that reads one
	// byte and no more and a shell that reads its input a byte at a time, and
	// not every sh and head do.
	if !made {
		t.Log("this host's sh and head did not leave the line open, so touch did not run here")
	}
}

// The property the readings exist for, run through the unattended door's own
// decision instead of the rules one by one: whatever came before, a call is
// never answered more leniently than the same text typed alone, nor than any
// tail of what came before typed with it as one call.
func TestHeadlessApprover_ARememberedLineNeverWeakensTheAnswer(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, home := filepath.Join(base, "ws"), filepath.Join(base, "home")
	for _, d := range []string{filepath.Join(ws, ".git", "hooks"), filepath.Join(home, ".ssh")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	key := filepath.Join(home, ".ssh", "id_rsa")
	if err := os.WriteFile(key, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	t.Setenv("SHELL", "/bin/sh")
	sc, problems := scope.New(ws)
	if sc == nil {
		t.Fatal(problems)
	}
	verdict := func(t *testing.T, texts ...string) bool {
		t.Helper()
		sup, err := process.New(ws, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(sup.Close)
		yes := headlessApproval{opts: printOpts{yes: true}, rules: approval.Router{Scope: sc, Workspace: ws, Denylist: []string{"touch"}}}
		yes.run, yes.procSup = fakeRun(&[]string{}), sup
		run := headlessApprover(context.Background(), yes)
		if got := run(processStartCall("sh", "cat")); !strings.Contains(got, "process sh:") {
			t.Fatalf("the process did not start: %q", got)
		}
		for _, text := range texts[:len(texts)-1] {
			if got := run(processInputCall("sh", text)); !strings.Contains(got, "wrote") {
				t.Fatalf("setting up with %q: %q", text, got)
			}
		}
		return strings.HasPrefix(run(processInputCall("sh", texts[len(texts)-1])), "error:")
	}
	sequences := [][]string{
		{}, {"y"}, {"tou"}, {"echo '"}, {"echo $'"}, {"# "}, {"y", "tou\\\n"}, {"q", "x", "tou"}, {"echo '", "tou\\\n"}, {"echo \\\n"},
	}
	texts := []struct{ name, text string }{
		{"a deny-listed word", "touch X\n"},
		{"a force push", "git push --force\n"},
		{"a hook write", "echo owned > " + filepath.Join(ws, ".git", "hooks", "pre-commit") + "\n"},
		{"a masked read", "cat " + key + "\n"},
		{"a destroy of home", "rm -rf " + home + "\n"},
		{"a continued word", "ch X\n"},
		{"a harmless line", "echo hi\n"},
	}
	for _, c := range texts {
		for _, before := range sequences {
			t.Run(c.name+" after "+strings.Join(before, "|"), func(t *testing.T) {
				t.Parallel()
				with := verdict(t, append(append([]string{}, before...), c.text)...)
				if alone := verdict(t, c.text); alone && !with {
					t.Errorf("not refused after %q, refused alone", before)
				}
				for i := range before {
					if whole := verdict(t, strings.Join(before[i:], "")+c.text); whole && !with {
						t.Errorf("not refused after %q, refused typed whole with %q", before, before[i:])
					}
				}
			})
		}
	}
}

// An unattended run refuses what it cannot prove: text typed into a running
// process is refused by default and by the allowlist's silence, refused by
// the deny list under --yes, and written only where the blanket flag says so.
func TestHeadlessApprover_InputIsRefusedByDefaultAndByTheDenyList(t *testing.T) {
	sup := newTestProcessSupervisor(t)
	started := headlessApprover(context.Background(), headlessApproval{opts: printOpts{yes: true}, run: fakeRun(&[]string{}), procSup: sup})
	if got := started(processStartCall("sh", "cat")); !strings.Contains(got, "process sh:") {
		t.Fatalf("the process did not start: %q", got)
	}

	input := func(r headlessApproval, text string) string {
		r.run, r.procSup = fakeRun(&[]string{}), sup
		return headlessApprover(context.Background(), r)(processInputCall("sh", text))
	}

	const refusal = "error: process input not approved: headless mode denies input to a running process by default (run with --yes)"
	if got := input(headlessApproval{}, "hello\n"); got != refusal {
		t.Errorf("by default: %q, want %q", got, refusal)
	}
	if got := input(headlessApproval{allowlist: []string{"hello", "cat"}}, "hello"); got != refusal {
		t.Errorf("an allowlist must not answer typed input: %q", got)
	}
	if got := input(headlessApproval{opts: printOpts{yes: true}}, "hello\n"); !strings.Contains(got, "wrote 6 bytes to sh stdin") {
		t.Errorf("--yes answers typed input as it answers every command: %q", got)
	}
	denied := headlessApproval{opts: printOpts{yes: true}, rules: approval.Router{Denylist: []string{"touch"}}}
	if got := input(denied, "touch DENIED-1\n"); !strings.Contains(got, "on the deny list") {
		t.Errorf("the deny list must refuse typed input under --yes: %q", got)
	}
	for _, text := range []string{"echo hi\rtouch DENIED-2\n", "echo hi\r\ntouch DENIED-2\n", "\rtouch DENIED-2\n"} {
		if got := input(denied, text); !strings.Contains(got, "on the deny list") {
			t.Errorf("a carriage return ends a line to a terminal, so the deny list reads %q: %q", text, got)
		}
	}
	for _, text := range []string{"toux\x7fch X\n", "toux\x08ch X\n", "zzz\x15touch X\n", "\x16touch X\n", "to\x00uch X\n", "\x00touch X\n", "\x03", "tou\tX\n", "ls\tfoo\n"} {
		for _, r := range []headlessApproval{{opts: printOpts{yes: true}}, {opts: printOpts{yes: true, disposable: true}}} {
			if got := input(r, text); !strings.HasPrefix(got, "error: process input denied (") || !strings.Contains(got, "control characters") {
				t.Errorf("%q under --yes (disposable %v): %q", text, r.opts.disposable, got)
			}
		}
	}
	if got := input(denied, "tou\\\nch X\n"); !strings.Contains(got, "on the deny list") {
		t.Errorf("a backslash and a newline join, so the deny list reads touch: %q", got)
	}
	for _, text := range []string{"# c\\\ntouch X\n", "echo 'a\\\n' ; touch X\n"} {
		if got := input(denied, text); !strings.Contains(got, "on the deny list") {
			t.Errorf("the rules read the lines as typed and joined: %q: %q", text, got)
		}
	}
	if got := input(headlessApproval{opts: printOpts{yes: true}}, "echo a \\\nb\n"); !strings.Contains(got, "wrote") {
		t.Errorf("a harmless continued line is written: %q", got)
	}
	if got := input(headlessApproval{opts: printOpts{yes: true}}, "rm -rf /tmp/x\n"); !strings.HasPrefix(got, "error: process input denied (") {
		t.Errorf("a flagged typed line is refused in the input admission's words: %q", got)
	}
}
