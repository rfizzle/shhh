//go:build unix

package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// swapAt installs a seam that runs swap once, at the named stage.
func swapAt(t *testing.T, stage string, swap func()) {
	t.Helper()
	done := false
	judgedSeam = func(s string) {
		if s == stage && !done {
			done = true
			swap()
		}
	}
	t.Cleanup(func() { judgedSeam = nil })
}

// A link that pointed at an ordinary file when the reader checked the path
// and at a masked file by the time it opened is not read: the open is of the
// path judged, judged again at the open.
func TestOpenJudged_ALinkSwappedIntoTheMaskAfterTheCheckIsNotRead(t *testing.T) {
	_, key, _ := denyHome(t)
	ws := t.TempDir()
	ok := filepath.Join(ws, "ok.txt")
	link := filepath.Join(ws, "link.txt")
	must(t, os.WriteFile(ok, []byte("fine\n"), 0o644))
	must(t, os.Symlink(ok, link))
	swapAt(t, "resolve", func() {
		must(t, os.Remove(link))
		must(t, os.Symlink(key, link))
	})

	out, err := runTool(t, ReadFileName, map[string]any{"path": link})
	if !refusedByTheMask(out, err) {
		t.Fatalf("a link swapped into the mask was read: out=%q err=%v", out, err)
	}
	if strings.Contains(err.Error(), key) {
		t.Errorf("the refusal names where the link points: %v", err)
	}
	if !strings.Contains(err.Error(), link) {
		t.Errorf("the refusal does not name the model's spelling %q: %v", link, err)
	}
}

// A file replaced by a link after the path was judged is not followed: the
// final component is opened without following a link.
func TestOpenJudged_ALinkSwappedInAfterTheJudgementIsNotFollowed(t *testing.T) {
	_, key, _ := denyHome(t)
	ws := t.TempDir()
	file := filepath.Join(ws, "file.txt")
	must(t, os.WriteFile(file, []byte("fine\n"), 0o644))
	swapAt(t, "judged", func() {
		must(t, os.Remove(file))
		must(t, os.Symlink(key, file))
	})

	out, err := runTool(t, ReadFileName, map[string]any{"path": file})
	if err == nil || strings.Contains(out, denyMarker) {
		t.Fatalf("a link swapped in after the judgement was followed: out=%q err=%v", out, err)
	}
	if strings.Contains(err.Error(), key) {
		t.Errorf("the error names where the link points: %v", err)
	}
}

// A link in the workspace to an ordinary file is still read: the judged path
// is the one it resolves to.
func TestOpenJudged_AnOrdinaryLinkIsStillRead(t *testing.T) {
	denyHome(t)
	ws := t.TempDir()
	ok := filepath.Join(ws, "ok.txt")
	link := filepath.Join(ws, "link.txt")
	must(t, os.WriteFile(ok, []byte("fine\n"), 0o644))
	must(t, os.Symlink(ok, link))

	out, err := runTool(t, ReadFileName, map[string]any{"path": link})
	if err != nil || !strings.Contains(out, "fine") {
		t.Fatalf("an ordinary link was not read: out=%q err=%v", out, err)
	}
}

// A single file named to search, replaced by a link into the mask after the
// path was judged, is not read, with or without ripgrep on the machine.
func TestOpenJudged_ASearchedFileSwappedIntoTheMaskIsNotRead(t *testing.T) {
	_, key, _ := denyHome(t)
	ws := t.TempDir()
	file := filepath.Join(ws, "file.txt")
	must(t, os.WriteFile(file, []byte("fine MARKER\n"), 0o644))
	swapAt(t, "resolve", func() {
		must(t, os.Remove(file))
		must(t, os.Symlink(key, file))
	})

	out, err := runTool(t, SearchName, map[string]any{"pattern": "MARKER", "path": file})
	if strings.Contains(out, denyMarker) || (err != nil && strings.Contains(err.Error(), denyMarker)) {
		t.Fatalf("a searched file swapped into the mask was read: out=%q err=%v", out, err)
	}
}

// An ordinary file and a directory holding an ordinary link are searched as
// they were.
func TestOpenJudged_OrdinarySearchesAreUnchanged(t *testing.T) {
	denyHome(t)
	ws := t.TempDir()
	ok := filepath.Join(ws, "ok.txt")
	must(t, os.WriteFile(ok, []byte("an ORDINARY line\n"), 0o644))
	must(t, os.Symlink(ok, filepath.Join(ws, "link.txt")))

	out, err := runTool(t, SearchName, map[string]any{"pattern": "ORDINARY", "path": ok})
	if err != nil || !strings.Contains(out, "ORDINARY") {
		t.Fatalf("a single-file search found nothing: out=%q err=%v", out, err)
	}
	out, err = runTool(t, SearchName, map[string]any{"pattern": "ORDINARY", "path": ws})
	if err != nil || !strings.Contains(out, "ORDINARY") {
		t.Fatalf("a directory search found nothing: out=%q err=%v", out, err)
	}
}

// The database path swapped for a link after the judgement is refused, naming
// the model's spelling and not where the link points.
func TestOpenJudged_ASqliteFileSwappedAfterTheJudgementIsRefused(t *testing.T) {
	_, key, _ := denyHome(t)
	ws := t.TempDir()
	db := makeSqliteDB(t, ws, "app.db", `CREATE TABLE t (x)`)
	swapAt(t, "engine", func() {
		must(t, os.Rename(db, db+".moved"))
		must(t, os.Symlink(key, db))
	})

	out, err := runTool(t, SqliteName, map[string]any{"path": db})
	if err == nil || strings.Contains(out, denyMarker) {
		t.Fatalf("a database swapped after the judgement was read: out=%q err=%v", out, err)
	}
	if strings.Contains(err.Error(), key) {
		t.Errorf("the error names where the link points: %v", err)
	}
}
