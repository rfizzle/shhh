//go:build unix

package tools

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/scope/mask"
)

const scratchMarker = "SCRATCH-OWN-FILE-CONTENT"

// scratchFixture is a data directory with the sign-in record, the store and a
// deeper file (evidence/x.dat) that has no identity entry of its own, and the
// scratch directory the sandbox would have made for this process, beside a
// sibling process's. Nothing is registered: a test says when.
type scratchFixture struct {
	data, record, store, deep string
	scratch, sibling          string
}

func newScratchFixture(t *testing.T) scratchFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "xdg"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "cfg"))
	f := scratchFixture{data: filepath.Join(root, "xdg", "shhh")}
	f.record = filepath.Join(f.data, "chatgpt", "credentials.json")
	f.store = filepath.Join(f.data, "shhh.db")
	f.deep = filepath.Join(f.data, "evidence", "x.dat")
	f.scratch = filepath.Join(f.data, "tmp", strconv.Itoa(os.Getpid()))
	f.sibling = filepath.Join(f.data, "tmp", strconv.Itoa(os.Getpid()+1))
	for _, d := range []string{filepath.Dir(f.record), filepath.Dir(f.deep), f.scratch, f.sibling} {
		must(t, os.MkdirAll(d, 0o700))
	}
	must(t, os.WriteFile(f.record, []byte(`{"refresh_token":"`+secretMarker+`"}`), 0o600))
	must(t, os.WriteFile(f.store, []byte("SQLite format 3\x00"+secretMarker), 0o600))
	must(t, os.WriteFile(f.deep, []byte("evidence "+secretMarker), 0o600))
	return f
}

// registerScratch is what the sandbox does where it builds the wrap. The
// registration is process-global, so it is put back when the test ends.
func registerScratch(t *testing.T, dir string) {
	t.Helper()
	mask.SetSessionTmpDir(dir)
	t.Cleanup(func() { mask.SetSessionTmpDir("") })
}

func write(t *testing.T, path, content string) string {
	t.Helper()
	must(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func refusedAsDataDir(out string, err error) bool {
	return err != nil && strings.Contains(err.Error(), "never shown to the model") && !strings.Contains(out, secretMarker) && !strings.Contains(out, scratchMarker)
}

func TestScratch_NothingIsExemptUntilTheSandboxRegistersIt(t *testing.T) {
	f := newScratchFixture(t)
	file := write(t, filepath.Join(f.scratch, "f"), scratchMarker)

	out, err := runTool(t, ReadFileName, map[string]any{"path": file})
	if !refusedAsDataDir(out, err) {
		t.Fatalf("an unregistered scratch was read: %q, %v", out, err)
	}

	registerScratch(t, f.scratch)
	out, err = runTool(t, ReadFileName, map[string]any{"path": file})
	if err != nil || !strings.Contains(out, scratchMarker) {
		t.Fatalf("a registered scratch was not read: %q, %v", out, err)
	}
}

func TestScratch_EveryReaderReadsTheSessionsOwnScratch(t *testing.T) {
	forceWalker(t)
	f := newScratchFixture(t)
	registerScratch(t, f.scratch)
	md := func(dir string) string {
		return write(t, filepath.Join(dir, "notes.md"), "# Heading\n"+scratchMarker+"\n")
	}
	db := func(dir string) string {
		return makeSqliteDB(t, dir, "x.db", `CREATE TABLE t (v TEXT)`, `INSERT INTO t VALUES ('`+scratchMarker+`')`)
	}
	for _, d := range []string{f.scratch, f.sibling} {
		write(t, filepath.Join(d, "data.json"), `[{"v":"`+scratchMarker+`"}]`)
	}
	mine, theirs := md(f.scratch), md(f.sibling)
	mineDB, theirDB := db(f.scratch), db(f.sibling)

	calls := func(dir, file, dbPath string) map[string]func() (string, error) {
		return map[string]func() (string, error){
			"read_file": func() (string, error) { return runTool(t, ReadFileName, map[string]any{"path": file}) },
			"list":      func() (string, error) { return runTool(t, ListDirectoryName, map[string]any{"path": dir}) },
			"glob":      func() (string, error) { return runTool(t, GlobName, map[string]any{"pattern": "*.md", "path": dir}) },
			"search": func() (string, error) {
				return runTool(t, SearchName, map[string]any{"pattern": "SCRATCH-OWN", "path": dir})
			},
			"query": func() (string, error) {
				return runTool(t, QueryName, map[string]any{"paths": []string{filepath.Join(dir, "data.json")}})
			},
			"outline": func() (string, error) { return runTool(t, DocumentSymbolName, map[string]any{"path": file}) },
			"sqlite": func() (string, error) {
				return runTool(t, SqliteName, map[string]any{"path": dbPath, "sql": "select v from t"})
			},
			"search file": func() (string, error) {
				return runTool(t, SearchName, map[string]any{"pattern": "SCRATCH-OWN", "path": file})
			},
		}
	}
	for name, call := range calls(f.scratch, mine, mineDB) {
		out, err := call()
		if err != nil {
			t.Errorf("%s over the session's own scratch: %v", name, err)
			continue
		}
		if name == "list" || name == "glob" || name == "outline" || name == "query" {
			continue // names and headings, not the marker
		}
		if !strings.Contains(out, scratchMarker) {
			t.Errorf("%s over the session's own scratch = %q; want the file's content", name, out)
		}
	}
	for name, call := range calls(f.sibling, theirs, theirDB) {
		if out, err := call(); !refusedAsDataDir(out, err) {
			t.Errorf("%s over a sibling's scratch = %q, %v; want the refusal", name, out, err)
		}
	}
	for name, dir := range map[string]string{"the directory that holds them all": filepath.Join(f.data, "tmp"), "the data directory": f.data} {
		if out, err := runTool(t, ListDirectoryName, map[string]any{"path": dir}); !refusedAsDataDir(out, err) {
			t.Errorf("list of %s = %q, %v; want the refusal", name, out, err)
		}
		if out, err := runTool(t, GlobName, map[string]any{"pattern": "*", "path": dir}); !refusedAsDataDir(out, err) {
			t.Errorf("glob of %s = %q, %v; want the refusal", name, out, err)
		}
	}
}

func TestScratch_ALinkInTheScratchToTheRecordIsRefused(t *testing.T) {
	forceWalker(t)
	f := newScratchFixture(t)
	registerScratch(t, f.scratch)
	plain := write(t, filepath.Join(f.scratch, "plain.txt"), scratchMarker+" refresh_token")
	must(t, os.Symlink(f.record, filepath.Join(f.scratch, "link-record")))
	must(t, os.Symlink(f.store, filepath.Join(f.scratch, "link-store")))
	must(t, os.Symlink(filepath.Dir(f.record), filepath.Join(f.scratch, "link-dir")))
	must(t, os.Symlink(filepath.Dir(f.deep), filepath.Join(f.scratch, "link-evidence")))

	for name, path := range map[string]string{
		"the record":                   filepath.Join(f.scratch, "link-record"),
		"the store":                    filepath.Join(f.scratch, "link-store"),
		"a file through a linked dir":  filepath.Join(f.scratch, "link-dir", "credentials.json"),
		"a deeper file through a link": filepath.Join(f.scratch, "link-evidence", "x.dat"),
	} {
		out, err := runTool(t, ReadFileName, map[string]any{"path": path})
		if !refusedAsDataDir(out, err) {
			t.Errorf("read_file of a link to %s = %q, %v; want the refusal", name, out, err)
		}
	}

	out, err := runTool(t, SearchName, map[string]any{"pattern": "refresh_token|evidence|SQLite", "path": f.scratch})
	if err != nil || !strings.Contains(out, "plain.txt") || strings.Contains(out, secretMarker) || strings.Contains(out, "link-") {
		t.Errorf("search over the scratch = %q, %v; want the plain file and nothing of the links", out, err)
	}
	if out, err := runTool(t, ReadFileName, map[string]any{"path": plain}); err != nil || !strings.Contains(out, scratchMarker) {
		t.Errorf("the plain file is unreadable: %q, %v", out, err)
	}
}

func TestScratch_ALinkInTheScratchLeadingOutIsNotTheScratchsConcern(t *testing.T) {
	f := newScratchFixture(t)
	registerScratch(t, f.scratch)
	outside := write(t, filepath.Join(t.TempDir(), "outside.txt"), "an ordinary file elsewhere")
	must(t, os.Symlink(outside, filepath.Join(f.scratch, "out")))

	out, err := runTool(t, ReadFileName, map[string]any{"path": filepath.Join(f.scratch, "out")})
	if err != nil || !strings.Contains(out, "ordinary file elsewhere") {
		t.Errorf("a link out of the scratch to an ordinary file = %q, %v; want it read", out, err)
	}
}

func TestScratch_AHardLinkInTheScratchIsNotTheScratchs(t *testing.T) {
	forceWalker(t)
	f := newScratchFixture(t)
	registerScratch(t, f.scratch)
	write(t, filepath.Join(f.scratch, "plain.txt"), scratchMarker)
	byIdentity := filepath.Join(f.scratch, "hard-record")
	byCount := filepath.Join(f.scratch, "hard-deep")
	must(t, os.Link(f.record, byIdentity))
	must(t, os.Link(f.deep, byCount))

	for name, path := range map[string]string{"a named secret": byIdentity, "a deeper file": byCount} {
		out, err := runTool(t, ReadFileName, map[string]any{"path": path})
		if !refusedAsDataDir(out, err) {
			t.Errorf("read_file of a hard link to %s = %q, %v; want the refusal", name, out, err)
		}
		// The path-only entry, which callers that never open the file use.
		if err := RefuseSecret(path); err == nil || !strings.Contains(err.Error(), "never shown to the model") {
			t.Errorf("RefuseSecret of a hard link to %s = %v; want the refusal", name, err)
		}
		out, err = runTool(t, DocumentSymbolName, map[string]any{"path": path + ".md"})
		if err == nil && strings.Contains(out, secretMarker) {
			t.Errorf("outline of %s: the content reached the answer", name)
		}
	}
	out, err := runTool(t, SearchName, map[string]any{"pattern": ".", "path": f.scratch})
	if err != nil || !strings.Contains(out, "plain.txt") || strings.Contains(out, secretMarker) || strings.Contains(out, "hard-") {
		t.Errorf("search = %q, %v; want the plain file only", out, err)
	}
	out, err = runTool(t, GlobName, map[string]any{"pattern": "*", "path": f.scratch})
	if err != nil || !strings.Contains(out, "plain.txt") || strings.Contains(out, "hard-") {
		t.Errorf("glob = %q, %v; want the plain file only", out, err)
	}
}

func TestScratch_TheRegisteredDirectoryIsMatchedWhereItResolves(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	real, link := filepath.Join(root, "real"), filepath.Join(root, "link")
	must(t, os.MkdirAll(real, 0o700))
	must(t, os.Symlink(real, link))
	t.Setenv("XDG_DATA_HOME", link)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "cfg"))
	pid := strconv.Itoa(os.Getpid())
	resolved := filepath.Join(real, "shhh", "tmp", pid)
	must(t, os.MkdirAll(resolved, 0o700))
	write(t, filepath.Join(resolved, "f"), scratchMarker)
	asked := filepath.Join(link, "shhh", "tmp", pid, "f")

	registerScratch(t, resolved)
	if out, err := runTool(t, ReadFileName, map[string]any{"path": asked}); err != nil || !strings.Contains(out, scratchMarker) {
		t.Errorf("the resolved registration, asked by the link spelling = %q, %v; want it read", out, err)
	}
	registerScratch(t, filepath.Join(link, "shhh", "tmp", pid))
	if out, err := runTool(t, ReadFileName, map[string]any{"path": asked}); !refusedAsDataDir(out, err) {
		t.Errorf("a registration that is not its own resolved form = %q, %v; want it to exempt nothing", out, err)
	}
}

func TestScratch_ASwapAfterTheJudgementIsNotRead(t *testing.T) {
	for name, target := range map[string]func(scratchFixture) string{
		"a link to the record":            func(f scratchFixture) string { return f.record },
		"a hard link to the record":       func(f scratchFixture) string { return f.record },
		"a hard link to a deeper file":    func(f scratchFixture) string { return f.deep },
		"a link to a deeper file":         func(f scratchFixture) string { return f.deep },
		"a hard link to the store":        func(f scratchFixture) string { return f.store },
		"a link to the data directory db": func(f scratchFixture) string { return f.store },
	} {
		t.Run(name, func(t *testing.T) {
			f := newScratchFixture(t)
			registerScratch(t, f.scratch)
			file := write(t, filepath.Join(f.scratch, "f"), scratchMarker)
			hard := strings.Contains(name, "hard")
			swapAt(t, "judged", func() {
				must(t, os.Remove(file))
				if hard {
					must(t, os.Link(target(f), file))
				} else {
					must(t, os.Symlink(target(f), file))
				}
			})
			out, err := runTool(t, ReadFileName, map[string]any{"path": file})
			if err == nil || strings.Contains(out, secretMarker) {
				t.Fatalf("a swap after the judgement was read: %q, %v", out, err)
			}
			if hard && !refusedAsDataDir(out, err) {
				t.Errorf("a hard link swapped in = %q, %v; want the refusal", out, err)
			}
		})
	}
}

func TestScratch_TheWritersWriteTheScratchAndNotThroughALinkInIt(t *testing.T) {
	f := newScratchFixture(t)
	registerScratch(t, f.scratch)
	fresh := filepath.Join(f.scratch, "new.txt")

	if _, err := mutateTool(t, WriteFileName, map[string]any{"path": fresh, "content": "first\n"}); err != nil {
		t.Fatalf("write_file into the scratch: %v", err)
	}
	if _, err := mutateTool(t, EditFileName, map[string]any{"path": fresh, "old_text": "first", "new_text": "second"}); err != nil {
		t.Fatalf("edit_file in the scratch: %v", err)
	}
	if got, err := os.ReadFile(fresh); err != nil || string(got) != "second\n" {
		t.Fatalf("the scratch file = %q, %v", got, err)
	}

	record := func() string {
		b, err := os.ReadFile(f.record)
		must(t, err)
		return string(b)
	}
	want := record()
	soft, hard := filepath.Join(f.scratch, "soft"), filepath.Join(f.scratch, "hard")
	must(t, os.Symlink(f.record, soft))
	must(t, os.Link(f.record, hard))
	deepWant, err := os.ReadFile(f.deep)
	must(t, err)
	hardDeep := filepath.Join(f.scratch, "hard-deep")
	must(t, os.Link(f.deep, hardDeep))
	for name, path := range map[string]string{"a link to the record": soft, "a hard link to the record": hard, "a hard link to a deeper file": hardDeep} {
		if _, err := mutateTool(t, WriteFileName, map[string]any{"path": path, "content": "overwritten"}); err == nil {
			t.Errorf("write_file onto %s was allowed", name)
		}
		if _, err := mutateTool(t, EditFileName, map[string]any{"path": path, "old_text": "evidence", "new_text": "x"}); err == nil {
			t.Errorf("edit_file onto %s was allowed", name)
		}
	}
	if got := record(); got != want {
		t.Errorf("the record was written through a link: %q", got)
	}
	if got, _ := os.ReadFile(f.deep); string(got) != string(deepWant) {
		t.Errorf("a deeper file was written through a hard link: %q", got)
	}
}

func TestScratch_ADenyMaskOverTheScratchStillHolds(t *testing.T) {
	f := newScratchFixture(t)
	registerScratch(t, f.scratch)
	file := write(t, filepath.Join(f.scratch, "f"), scratchMarker)
	mask.SetDenyExtra([]string{filepath.Dir(f.data)})
	t.Cleanup(func() { mask.SetDenyExtra(nil) })

	out, err := runTool(t, ReadFileName, map[string]any{"path": file})
	if err == nil || !strings.Contains(err.Error(), "under the deny mask") || strings.Contains(out, scratchMarker) {
		t.Fatalf("read_file under a deny entry above the data directory = %q, %v; want the deny sentence", out, err)
	}
}

func TestScratch_ARemovedScratchExemptsNothing(t *testing.T) {
	f := newScratchFixture(t)
	registerScratch(t, f.scratch)
	file := write(t, filepath.Join(f.scratch, "f"), scratchMarker)
	must(t, os.RemoveAll(f.scratch))

	out, err := runTool(t, ReadFileName, map[string]any{"path": file})
	if !refusedAsDataDir(out, err) {
		t.Fatalf("a path under a removed scratch = %q, %v; want the data-directory refusal", out, err)
	}
}
