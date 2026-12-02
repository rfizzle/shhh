package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/scope/mask"
)

const denyMarker = "PRIVATE-KEY-MARKER"

// denyHome is a home directory with a masked key in it and, in a directory
// of its own outside the home, an ordinary file: the shape of a session that
// reads the standard library or the module cache beside a person's keys.
func denyHome(t *testing.T) (home, key, elsewhere string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "data"))
	t.Cleanup(func() { mask.SetDenyExtra(nil) })
	key = filepath.Join(home, ".ssh", "id_ed25519")
	must(t, os.MkdirAll(filepath.Dir(key), 0o700))
	must(t, os.WriteFile(key, []byte(denyMarker+"\n"), 0o600))
	elsewhere = t.TempDir()
	must(t, os.WriteFile(filepath.Join(elsewhere, "std.md"), []byte("# std\n\n"+denyMarker+"\n"), 0o644))
	return home, key, elsewhere
}

func refusedByTheMask(out string, err error) bool {
	return err != nil && strings.Contains(err.Error(), "deny mask") && !strings.Contains(out, denyMarker)
}

// A reader opens a path under the sandbox's deny mask in no mode: the readers
// run in shhh's own process, as the person, so the mask that hides ~/.ssh from
// a contained command has to be honoured by them too.
func TestDenyMask_EveryReaderRefusesAMaskedPathAndLeavesOthersAlone(t *testing.T) {
	_, key, elsewhere := denyHome(t)
	std := filepath.Join(elsewhere, "std.md")
	keyDir := filepath.Dir(key)

	for _, tc := range []struct {
		name   string
		masked func() (string, error)
		other  func() (string, error)
	}{
		{"read_file",
			func() (string, error) { return runTool(t, ReadFileName, map[string]any{"path": key}) },
			func() (string, error) { return runTool(t, ReadFileName, map[string]any{"path": std}) }},
		{"search",
			func() (string, error) {
				return runTool(t, SearchName, map[string]any{"pattern": "MARKER", "path": keyDir})
			},
			func() (string, error) {
				return runTool(t, SearchName, map[string]any{"pattern": "MARKER", "path": elsewhere})
			}},
		{"glob",
			func() (string, error) { return runTool(t, GlobName, map[string]any{"pattern": "*", "path": keyDir}) },
			func() (string, error) { return runTool(t, GlobName, map[string]any{"pattern": "*", "path": elsewhere}) }},
		{"list_directory",
			func() (string, error) { return runTool(t, ListDirectoryName, map[string]any{"path": keyDir}) },
			func() (string, error) { return runTool(t, ListDirectoryName, map[string]any{"path": elsewhere}) }},
		{"query",
			func() (string, error) { return runTool(t, QueryName, map[string]any{"paths": []string{key}}) },
			func() (string, error) { return runTool(t, QueryName, map[string]any{"paths": []string{std}}) }},
		{"sqlite",
			func() (string, error) {
				return runTool(t, SqliteName, map[string]any{"path": key, "sql": "select 1"})
			},
			func() (string, error) {
				return runTool(t, SqliteName, map[string]any{"path": std, "sql": "select 1"})
			}},
		{"document_symbol",
			func() (string, error) {
				md := filepath.Join(keyDir, "notes.md")
				must(t, os.WriteFile(md, []byte("# "+denyMarker+"\n"), 0o600))
				return runTool(t, DocumentSymbolName, map[string]any{"path": md})
			},
			func() (string, error) { return runTool(t, DocumentSymbolName, map[string]any{"path": std}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := tc.masked()
			if !refusedByTheMask(out, err) {
				t.Errorf("masked path = %q, %v; want the deny mask's refusal", out, err)
			}
			out, err = tc.other()
			if err != nil && strings.Contains(err.Error(), "deny mask") {
				t.Errorf("unmasked out-of-workspace path = %q, %v; want it left as it was", out, err)
			}
		})
	}

	// The same call every other reader makes: the lsp readers and the sd
	// preview ask it, so they are covered by it.
	if err := RefuseSecret(key); err == nil || !strings.Contains(err.Error(), "ask the person to read it themselves") {
		t.Errorf("RefuseSecret(key) = %v; want the refusal naming the person", err)
	}
	if err := RefuseSecret(std); err != nil {
		t.Errorf("RefuseSecret(unmasked) = %v; want nil", err)
	}
}

func TestDenyMask_ReadFileOnAMaskedPathIsRefusedWhateverItIsCalled(t *testing.T) {
	home, key, _ := denyHome(t)
	ws := t.TempDir()
	link := filepath.Join(ws, "innocent")
	must(t, os.Symlink(key, link))
	dirLink := filepath.Join(ws, "dirlink")
	must(t, os.Symlink(filepath.Dir(key), dirLink))
	// A home that is itself reached through a link: the mask is judged by
	// where the path resolves to.
	homeLink := filepath.Join(ws, "homelink")
	must(t, os.Symlink(home, homeLink))

	for name, path := range map[string]string{
		"direct":         key,
		"symlinked file": link,
		"symlinked dir":  filepath.Join(dirLink, "id_ed25519"),
		"dot-dot":        filepath.Join(home, ".ssh", "..", ".ssh", "id_ed25519"),
		"linked home":    filepath.Join(homeLink, ".ssh", "id_ed25519"),
		"not yet there":  filepath.Join(home, ".ssh", "new_key"),
	} {
		out, err := runTool(t, ReadFileName, map[string]any{"path": path})
		if !refusedByTheMask(out, err) {
			t.Errorf("%s: read_file = %q, %v; want the deny mask's refusal", name, out, err)
		}
	}
}

func TestDenyMask_AWalkOverAParentSkipsTheMaskedDirectoryAndSaysNothing(t *testing.T) {
	home, _, _ := denyHome(t)
	must(t, os.WriteFile(filepath.Join(home, "work.txt"), []byte(denyMarker+" plain\n"), 0o644))

	t.Run("search walker", func(t *testing.T) {
		forceWalker(t)
		out, err := runTool(t, SearchName, map[string]any{"pattern": "MARKER", "path": home})
		if err != nil || !strings.Contains(out, "work.txt") || strings.Contains(out, "id_ed25519") {
			t.Errorf("search = %q, %v; want only work.txt", out, err)
		}
	})
	t.Run("glob", func(t *testing.T) {
		out, err := runTool(t, GlobName, map[string]any{"pattern": "**/*", "path": home})
		if err != nil || !strings.Contains(out, "work.txt") || strings.Contains(out, "id_ed25519") {
			t.Errorf("glob = %q, %v; want only work.txt", out, err)
		}
	})
	t.Run("list_directory", func(t *testing.T) {
		out, err := runTool(t, ListDirectoryName, map[string]any{"path": home, "depth": 3})
		if err != nil || !strings.Contains(out, "work.txt") || strings.Contains(out, ".ssh") || strings.Contains(out, "id_ed25519") {
			t.Errorf("list = %q, %v; want the masked directory left out", out, err)
		}
	})
	t.Run("query glob", func(t *testing.T) {
		out, err := runTool(t, QueryName, map[string]any{"paths": []string{filepath.Join(home, "**", "*")}})
		if strings.Contains(out, "id_ed25519") || strings.Contains(out, ".ssh") {
			t.Errorf("query = %q, %v; want the masked directory left out", out, err)
		}
	})
}

func TestDenyMask_ThePersonsAdditionsAreInTheSameMask(t *testing.T) {
	_, _, elsewhere := denyHome(t)
	std := filepath.Join(elsewhere, "std.md")
	if err := RefuseSecret(std); err != nil {
		t.Fatalf("before the addition: %v", err)
	}
	mask.SetDenyExtra([]string{elsewhere})
	out, err := runTool(t, ReadFileName, map[string]any{"path": std})
	if !refusedByTheMask(out, err) {
		t.Errorf("read_file under deny_extra = %q, %v; want the deny mask's refusal", out, err)
	}
}

// The preview of an edit reads the file, and a near miss answers with a count
// of its matches or a line of its text, so the mutating tools refuse a file
// under the mask before they read it: nothing of it reaches the model, at the
// preview or at the execute.
func TestDenyMask_AnEditThatMissesLearnsNothingOfAMaskedFile(t *testing.T) {
	home, key, _ := denyHome(t)
	aws := filepath.Join(home, ".aws", "credentials")
	must(t, os.MkdirAll(filepath.Dir(aws), 0o700))
	must(t, os.WriteFile(aws, []byte("aws_secret_access_key = "+denyMarker+"\nkey = "+denyMarker+"\n"), 0o600))

	for _, path := range []string{key, aws} {
		for _, old := range []string{"no such text", denyMarker, "key"} {
			raw, err := json.Marshal(map[string]any{"path": path, "old_text": old, "new_text": "x"})
			must(t, err)
			_, perr := PreviewMutation(EditFileName, raw)
			out, xerr := ExecuteMutating(context.Background(), EditFileName, raw)
			for door, err := range map[string]error{"preview": perr, "execute": xerr} {
				if err == nil || !strings.Contains(err.Error(), "deny mask") ||
					strings.Contains(err.Error(), denyMarker) || strings.Contains(err.Error(), "matches") {
					t.Errorf("%s of %s with %q = %v; want the mask refusal and nothing of the file", door, path, old, err)
				}
			}
			if strings.Contains(out, denyMarker) {
				t.Errorf("execute of %s returned the file's content: %q", path, out)
			}
		}
	}
}

// A link inside the mask that leads out of it is still a name the mask holds:
// reading it would tell the model the name exists and is a link.
func TestDenyMask_ALinkInsideTheMaskThatLeadsOutIsRefused(t *testing.T) {
	home, _, elsewhere := denyHome(t)
	link := filepath.Join(home, ".ssh", "outward")
	must(t, os.Symlink(filepath.Join(elsewhere, "std.md"), link))
	for name, path := range map[string]string{
		"as written": link,
		"dot-dot":    filepath.Join(home, ".ssh", "..", ".ssh", "outward"),
	} {
		out, err := runTool(t, ReadFileName, map[string]any{"path": path})
		if !refusedByTheMask(out, err) {
			t.Errorf("%s: read_file = %q, %v; want the deny mask's refusal", name, out, err)
		}
	}
}

func TestDenyMask_TheGrantableCredentialStoresAreNotRefused(t *testing.T) {
	home, _, _ := denyHome(t)
	kube := filepath.Join(home, ".kube", "config")
	must(t, os.MkdirAll(filepath.Dir(kube), 0o700))
	must(t, os.WriteFile(kube, []byte("apiVersion: v1\n"), 0o600))
	if err := RefuseSecret(kube); err != nil {
		t.Errorf("RefuseSecret(~/.kube/config) = %v; want it left to a grant", err)
	}
}
