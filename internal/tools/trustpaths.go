package tools

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/rfizzle/shhh/internal/project"
)

// TrustGatedPath reports whether a write to path lands on a file the
// checkout's trust answer covers, and which kind it would be read as. A
// relative path is read against root, or the directory shhh runs in where
// root is empty. The path is cleaned and its links followed, as
// GitProgramPath reads one, and either reading is enough: a link named
// notes.md that points at .shhh/hooks.json writes the hooks file.
//
// Unlike a path git runs it is not refused. The person may mean the write —
// a skill they asked for, a suite they are fixing — so it is put to them in
// every mode that writes, and the change it makes waits for them to accept
// it before a session loads it.
// See docs/capabilities/approvals-and-safety.md#a-write-to-what-trust-covers-is-always-asked.
func TrustGatedPath(root, path string) (project.Kind, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", false
	}
	if root == "" {
		root, _ = os.Getwd()
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	lexical := filepath.Clean(path)
	for _, p := range []string{lexical, followLinks(lexical)} {
		if kind, ok := project.GatedKind(p); ok {
			return kind, true
		}
	}
	return "", false
}
