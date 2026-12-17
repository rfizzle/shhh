//go:build !windows

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/trust"
)

// A checkout can hold thousands of refused paths, each named by the checkout:
// every surface says one sentence per kind and how many more, so the text
// stays small however many there are.
func TestManyRefusalsStayBounded(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".shhh", "skills")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.MkdirAll(filepath.Join(root, ".shhh", "agents"), 0o755))
	for i := range 3000 {
		must(t, os.Symlink(fmt.Sprintf("../gone-%04d-%s", i, strings.Repeat("x", 100)), filepath.Join(dir, fmt.Sprintf("l%04d", i))))
	}
	must(t, os.Symlink("../nowhere", filepath.Join(root, ".shhh", "agents", "a.toml")))
	tr := trust.ReadTrust(root, nil)
	tr.Root, tr.Granted = root, true
	if len(tr.Refusals) != 3001 {
		t.Fatalf("refusals = %d", len(tr.Refusals))
	}
	withProjectTrust(t, tr)
	const bound = 1500
	note := trustStartupNote(nil)
	f := doctorTrust(tr, true, nil)
	block := trustPromptBlock(tr, false, nil)
	for what, text := range map[string]string{"headless line": note, "doctor": f.Consequence + strings.Join(f.Fix, "\n"), "prompt": block} {
		if len(text) > bound {
			t.Errorf("the %s is %d bytes:\n%.400s", what, len(text), text)
		}
	}
	if !strings.Contains(note, "and 2999 more") || !strings.Contains(f.Consequence, "and 2999 more") {
		t.Errorf("the rest are not counted: %q / %q", note, f.Consequence)
	}
	if strings.Contains(block, "gone-") {
		t.Errorf("the model was handed a link target:\n%s", block)
	}
}
