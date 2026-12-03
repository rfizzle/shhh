//go:build !windows

package mcp

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A pipe where a project catalog is expected is named and never opened:
// opening one waits for a writer the checkout controls.
func TestAPipeCatalogIsNotOpened(t *testing.T) {
	root := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(root, ".mcp.json"), 0o644); err != nil {
		t.Skip("no fifo here:", err)
	}
	done := make(chan *Catalog, 1)
	go func() { done <- Discover(root, nil, nil) }()
	select {
	case c := <-done:
		if !strings.Contains(strings.Join(c.Diagnostics, "\n"), "is not a regular file") {
			t.Errorf("diagnostics = %v", c.Diagnostics)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the catalog waited on the pipe")
	}
}
