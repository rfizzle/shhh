package chat

import (
	"testing"

	"github.com/rfizzle/shhh/internal/receipt"
	"github.com/rfizzle/shhh/internal/tools"
)

// File links share /ui window's switch and the terminal's own reading, so a
// terminal that is not known to take them gets today's bytes.
func TestFileLinks_FollowTheWindowSwitchAndTheTerminal(t *testing.T) {
	m := windowModel(t)
	m.wiring.Workspace = "/work"
	if m.fileLinkRoot() != "" {
		t.Error("a terminal not known to take links was offered one")
	}
	m.caps.Hyperlinks = true
	if got := m.fileLinkRoot(); got != "/work" {
		t.Errorf("link root = %q", got)
	}
	m.windowTitleOn = false
	if m.fileLinkRoot() != "" {
		t.Error("/ui window off left the links on")
	}
}

// A file row links the path it draws and nothing else.
func TestFileRowPath_IsTheFileToolsAndTheWholePath(t *testing.T) {
	read := receipt.Build(receipt.Call{Name: tools.ReadFileName, Args: `{"path":"a/b.go"}`})
	if got := fileRowPath(tools.ReadFileName, read); got != "a/b.go" {
		t.Errorf("read row path = %q", got)
	}
	if got := fileRowPath(tools.ListDirectoryName, read); got != "" {
		t.Errorf("a directory listing was linked: %q", got)
	}
	search := receipt.Build(receipt.Call{Name: tools.SearchName, Args: `{"pattern":"x","path":"internal"}`})
	if got := fileRowPath(tools.ReadFileName, search); got != "" {
		t.Errorf("a row that draws a pattern was linked: %q", got)
	}
}
