//go:build unix

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mutateTool runs an approved write or edit.
func mutateTool(t *testing.T, name string, args any) (string, error) {
	t.Helper()
	raw, err := json.Marshal(args)
	must(t, err)
	return ExecuteMutating(context.Background(), name, raw)
}

// swapOnJudgement installs a seam that runs swap at the nth "judged" stage,
// the moment after a path was judged and before it is opened. A write call
// judges its file once to read it and once to write it, so the second is the
// write's own.
func swapOnJudgement(t *testing.T, nth int, swap func()) {
	t.Helper()
	swapOnStage(t, "judged", nth, swap)
}

// swapOnStage is swapOnJudgement for any stage of the seam.
func swapOnStage(t *testing.T, stage string, nth int, swap func()) {
	t.Helper()
	seen := 0
	judgedSeam = func(s string) {
		if s != stage {
			return
		}
		if seen++; seen == nth {
			swap()
		}
	}
	t.Cleanup(func() { judgedSeam = nil })
}

func keyUntouched(t *testing.T, key string) {
	t.Helper()
	got, err := os.ReadFile(key)
	must(t, err)
	if string(got) != denyMarker+"\n" {
		t.Fatalf("the masked file was written: %q", got)
	}
}

// A file created by write_file whose name became a link into the mask after
// the path was judged is not written through.
func TestWriteJudged_ALinkPlantedAtANewFileIsNotWrittenThrough(t *testing.T) {
	_, key, _ := denyHome(t)
	file := filepath.Join(t.TempDir(), "new.txt")
	swapOnJudgement(t, 2, func() { must(t, os.Symlink(key, file)) })

	out, err := mutateTool(t, WriteFileName, map[string]any{"path": file, "content": "OVERWRITTEN\n"})
	if err == nil {
		t.Fatalf("a write through a planted link succeeded: %q", out)
	}
	keyUntouched(t, key)
	if strings.Contains(err.Error(), key) {
		t.Errorf("the error names where the link points: %v", err)
	}
}

// An edit whose file became a link into the mask between the read and the
// write is refused, and so is one whose link arrived before the read.
func TestWriteJudged_AnEditedFileSwappedForALinkIsNotWrittenThrough(t *testing.T) {
	for _, nth := range []int{1, 2} {
		_, key, _ := denyHome(t)
		file := filepath.Join(t.TempDir(), "f.txt")
		must(t, os.WriteFile(file, []byte("PRIVATE-KEY-MARKER\n"), 0o644))
		swapOnJudgement(t, nth, func() {
			must(t, os.Remove(file))
			must(t, os.Symlink(key, file))
		})

		out, err := mutateTool(t, EditFileName, map[string]any{"path": file, "old_text": "PRIVATE-KEY", "new_text": "X"})
		if err == nil {
			t.Fatalf("judgement %d: an edit through a swapped link succeeded: %q", nth, out)
		}
		keyUntouched(t, key)
		if strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), file) {
			t.Errorf("judgement %d: the error does not name the spelling alone: %v", nth, err)
		}
	}
}

// Each file of an edit across a list is opened as judged: the second one,
// swapped after the first was written, is refused and the first stays.
func TestWriteJudged_AnEditAcrossFilesJudgesEachFile(t *testing.T) {
	_, key, _ := denyHome(t)
	ws := t.TempDir()
	a, b := filepath.Join(ws, "a.txt"), filepath.Join(ws, "b.txt")
	must(t, os.WriteFile(a, []byte("PRIVATE-KEY-MARKER\n"), 0o644))
	must(t, os.WriteFile(b, []byte("PRIVATE-KEY-MARKER\n"), 0o644))
	for _, p := range []string{a, b} {
		if _, err := runTool(t, ReadFileName, map[string]any{"path": p}); err != nil {
			t.Fatal(err)
		}
	}
	swapOnJudgement(t, 4, func() {
		must(t, os.Remove(b))
		must(t, os.Symlink(key, b))
	})

	out, err := mutateTool(t, EditFileName, map[string]any{"paths": []string{a, b}, "old_text": "PRIVATE-KEY", "new_text": "X"})
	keyUntouched(t, key)
	if err == nil && !strings.Contains(out, "failed") {
		t.Fatalf("the swapped file was not refused: %q", out)
	}
	if got, _ := os.ReadFile(a); !strings.HasPrefix(string(got), "X-MARKER") {
		t.Errorf("the first file was not edited: %q", got)
	}
}

// The preview reads the judged file too.
func TestWriteJudged_ThePreviewIsRefusedForASwappedLink(t *testing.T) {
	_, key, _ := denyHome(t)
	file := filepath.Join(t.TempDir(), "f.txt")
	must(t, os.WriteFile(file, []byte("alpha\n"), 0o644))
	swapOnJudgement(t, 1, func() {
		must(t, os.Remove(file))
		must(t, os.Symlink(key, file))
	})
	raw, err := json.Marshal(map[string]any{"path": file, "old_text": "PRIVATE-KEY", "new_text": "X"})
	must(t, err)
	m, err := PreviewMutation(EditFileName, raw)
	if err == nil || strings.Contains(m.OldText, denyMarker) {
		t.Fatalf("the preview read the masked file: %+v err=%v", m, err)
	}
}

// A link that becomes a path git runs after the call began is refused.
func TestWriteJudged_ALinkSwappedToAGitHookIsRefused(t *testing.T) {
	denyHome(t)
	ws := t.TempDir()
	hook := filepath.Join(ws, ".git", "hooks", "pre-commit")
	must(t, os.MkdirAll(filepath.Dir(hook), 0o755))
	must(t, os.WriteFile(hook, []byte("#!/bin/sh\n"), 0o755))
	file := filepath.Join(ws, "new.txt")
	swapOnJudgement(t, 2, func() { must(t, os.Symlink(hook, file)) })

	_, err := mutateTool(t, WriteFileName, map[string]any{"path": file, "content": "echo hi\n"})
	if err == nil {
		t.Fatal("a link swapped to a git hook was written through")
	}
	if got, _ := os.ReadFile(hook); string(got) != "#!/bin/sh\n" {
		t.Fatalf("the hook was written: %q", got)
	}
}

// A path that came to be one the checkout's trust covers, with no ask made
// about it, is refused; one asked about as such is written.
func TestWriteJudged_ALinkSwappedToATrustCoveredFileIsRefused(t *testing.T) {
	denyHome(t)
	ws := t.TempDir()
	hooks := filepath.Join(ws, ".shhh", "hooks.json")
	must(t, os.MkdirAll(filepath.Dir(hooks), 0o755))
	must(t, os.WriteFile(hooks, []byte("x\n"), 0o644))
	ordinary := filepath.Join(ws, "ordinary.md")
	must(t, os.WriteFile(ordinary, []byte("x\n"), 0o644))
	file := filepath.Join(ws, "notes.md")
	must(t, os.Symlink(ordinary, file))

	// The approval reads the call: the link is ordinary, so nothing is asked.
	call := func(path, from, to string) (context.Context, json.RawMessage) {
		raw, err := json.Marshal(map[string]any{"path": path, "old_text": from, "new_text": to})
		must(t, err)
		return WithTrustAsked(context.Background(), TrustAskedPaths(EditFileName, string(raw))), raw
	}
	ctx, raw := call(file, "x", "y")
	// The link is re-pointed after the approval and before the call begins.
	must(t, os.Remove(file))
	must(t, os.Symlink(hooks, file))

	_, err := ExecuteMutating(ctx, EditFileName, raw)
	if err == nil || !strings.Contains(err.Error(), "trust covers") {
		t.Fatalf("a link swapped to a covered file was written through: %v", err)
	}
	if got, _ := os.ReadFile(hooks); string(got) != "x\n" {
		t.Fatalf("the covered file was written: %q", got)
	}

	// A covered file the approval named is written; one with no verdict at
	// all is refused.
	direct := filepath.Join(ws, ".shhh", "config.toml")
	must(t, os.WriteFile(direct, []byte("a = 1\n"), 0o644))
	ctx, raw = call(direct, "a = 1", "a = 2")
	if _, err := ExecuteMutating(ctx, EditFileName, raw); err != nil {
		t.Fatalf("a covered file the approval named was refused: %v", err)
	}
	_, raw = call(direct, "a = 2", "a = 3")
	if _, err := ExecuteMutating(context.Background(), EditFileName, raw); err == nil {
		t.Fatal("a covered file with no verdict was written")
	}
}

// A link to nothing whose target's directory is missing fails as it always
// has, and makes no directory there.
func TestWriteJudged_ADanglingLinkMakesNoDirectoryAtItsTarget(t *testing.T) {
	denyHome(t)
	ws := t.TempDir()
	target := filepath.Join(t.TempDir(), "gone", "x.txt")
	link := filepath.Join(ws, "l.txt")
	must(t, os.Symlink(target, link))

	_, err := mutateTool(t, WriteFileName, map[string]any{"path": link, "content": "hi\n"})
	if err == nil || !os.IsNotExist(errors.Unwrap(errors.Unwrap(err))) && !strings.Contains(err.Error(), "no such file") {
		t.Fatalf("the write through the link should fail with no such file: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(target)); err == nil {
		t.Fatal("a directory was made at the link's target")
	}
}

// What the writers did before stays: a workspace link the person owns is
// written through to its target and stays a link, a link to nothing creates
// its target, an overwrite keeps the mode and an executable write adds the
// execute bits.
func TestWriteJudged_OrdinaryWritesAreUnchanged(t *testing.T) {
	denyHome(t)
	ws := t.TempDir()
	target := filepath.Join(ws, "real.conf")
	link := filepath.Join(ws, "app.conf")
	must(t, os.WriteFile(target, []byte("one\n"), 0o600))
	must(t, os.Symlink(target, link))
	if _, err := mutateTool(t, EditFileName, map[string]any{"path": link, "old_text": "one", "new_text": "two"}); err != nil {
		t.Fatalf("edit through an ordinary link: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "two\n" {
		t.Errorf("the target was not written: %q", got)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the workspace link was replaced")
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode changed: %v", fi.Mode())
	}

	dangling := filepath.Join(ws, "later.txt")
	made := filepath.Join(ws, "sub", "made.txt")
	must(t, os.MkdirAll(filepath.Dir(made), 0o755))
	must(t, os.Symlink(made, dangling))
	if _, err := mutateTool(t, WriteFileName, map[string]any{"path": dangling, "content": "hi\n"}); err != nil {
		t.Fatalf("write through a link to nothing: %v", err)
	}
	if got, _ := os.ReadFile(made); string(got) != "hi\n" {
		t.Errorf("the link's target was not created: %q", got)
	}

	script := filepath.Join(ws, "run.sh")
	must(t, os.WriteFile(script, []byte("#!/bin/sh\n"), 0o755))
	if _, err := mutateTool(t, EditFileName, map[string]any{"path": script, "append": "echo hi\n"}); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(script); fi.Mode().Perm() != 0o755 {
		t.Errorf("an edited script lost its mode: %v", fi.Mode())
	}

	fresh := filepath.Join(ws, "deep", "dir", "tool.sh")
	if _, err := mutateTool(t, WriteFileName, map[string]any{"path": fresh, "content": "x\n", "executable": true}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(fresh); err != nil || fi.Mode().Perm()&0o111 == 0 {
		t.Errorf("a new executable file: %v %v", fi, err)
	}
}
