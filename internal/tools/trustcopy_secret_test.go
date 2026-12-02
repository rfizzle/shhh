package tools_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/tools"
)

// The copy trust keeps of a checkout's covered files may hold an MCP list with
// inline values in env, so it is shhh's own data: the store it lives in is
// refused to the model's readers, by name and through a link, whatever tool
// asks.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func TestTheStoreHoldingTheTrustCopyIsRefusedToTheModel(t *testing.T) {
	const marker = "INLINE-ENV-VALUE-IN-A-KEPT-COPY"
	ws := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(ws, "xdg"))
	db, err := storage.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.TrustProject("/repo", "fp", nil, []storage.TrustedFile{
		{Path: ".shhh/mcp.json", Digest: "d", Content: []byte(`{"servers":{"s":{"env":{"TOKEN":"` + marker + `"}}}}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(ws, "xdg", "shhh", "shhh.db")
	if _, err := os.Stat(store); err != nil {
		t.Fatalf("the store is not where the data directory says: %v", err)
	}
	link := filepath.Join(ws, "innocent.db")
	if err := os.Symlink(store, link); err != nil {
		t.Fatal(err)
	}

	for name, path := range map[string]string{"by name": store, "through a link": link} {
		for tool, args := range map[string]map[string]any{
			tools.ReadFileName: {"path": path},
			tools.SqliteName:   {"path": path, "sql": []string{"SELECT content FROM project_trust_files"}},
		} {
			raw, _ := json.Marshal(args)
			out, err := tools.NewRecorder().Execute(context.Background(), tool, raw)
			if err == nil || !strings.Contains(err.Error(), "never shown to the model") {
				t.Errorf("%s %s = %q, %v; want the refusal", tool, name, out, err)
			}
			if strings.Contains(out, marker) || (err != nil && strings.Contains(err.Error(), marker)) {
				t.Errorf("%s %s: the kept copy reached the model", tool, name)
			}
		}
	}
}
