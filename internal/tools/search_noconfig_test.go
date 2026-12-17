package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every start of ripgrep reads no configuration file, so a variable in the
// person's environment that points inside the checkout loads nothing from it.
func TestSearch_EveryRipgrepStartReadsNoConfiguration(t *testing.T) {
	log := filepath.Join(t.TempDir(), "argv")
	fakeRg(t, "echo \"$@\" >> '"+log+"'\nexit 1\n")
	rg, _ := lookupRg()
	dir := t.TempDir()
	args := searchArgs{Pattern: "x", Path: dir, limit: 10}

	if _, _, err := searchWithRipgrep(context.Background(), rg, args); err != nil {
		t.Fatalf("searchWithRipgrep: %v", err)
	}
	_ = ripgrepGzipFiles(context.Background(), rg, nil, args)
	_, _ = ripgrepFiles(context.Background(), rg, args)

	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 ripgrep starts, got %d: %q", len(lines), lines)
	}
	for _, l := range lines {
		if !strings.Contains(" "+l+" ", " --no-config ") {
			t.Errorf("a ripgrep start reads configuration: %q", l)
		}
	}
}
