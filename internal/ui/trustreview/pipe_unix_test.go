//go:build unix

package trustreview

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/rfizzle/shhh/internal/project"
)

// A pipe under a covered path is listed and never opened: opening one waits
// for a writer the checkout controls.
func TestReading_APipeIsListedNotOpened(t *testing.T) {
	root := seed(t, map[string]string{".shhh/prompts/a.md": "a"})
	// The trust reading is taken first: the fingerprint's own walk opens
	// what it finds, which is not this package's to change.
	tr := project.ReadTrust(root, nil)
	if err := syscall.Mkfifo(filepath.Join(root, ".shhh/prompts/p.md"), 0o644); err != nil {
		t.Skip("no fifo here:", err)
	}
	done := make(chan Reading, 1)
	go func() { done <- Build(root, tr, nil) }()
	select {
	case r := <-done:
		if f := file(t, r, ".shhh/prompts/p.md"); f.Problem != "not a regular file · not read" {
			t.Errorf("pipe: %q", f.Problem)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the reading waited on the pipe")
	}
}
