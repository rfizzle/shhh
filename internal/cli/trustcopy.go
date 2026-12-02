package cli

// The copy trust keeps of what it accepted: each covered file as it stood when
// the person said yes, kept in the store beside the record so a later change
// can be shown against it. It is shhh's own data, never sent to the model and
// in no export.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/storage"
)

// The bounds on what is kept. The store holds the same two content bounds and
// drops what passes them, so a walk that forgot one could not store more; they
// are stated here because the walk must stop reading before it holds a
// gigabyte of skills.
const (
	trustFileMax     = 256 << 10
	trustCheckoutMax = 2 << 20
	trustFilesMax    = 4096
)

// coveredCopy is every covered file under the checkout t was read from, as the
// answer being recorded accepts them: at most trustFilesMax files and
// trustCheckoutMax bytes of content, none for a file past
// trustFileMax or for a link, which is listed and never followed. A
// file past a bound keeps its digest and no content, never a part of it.
//
// The walk is a second read of the tree, so it is kept only if the tree still
// fingerprints as t does: a copy that could disagree with its record is worse
// than none, and none reads as "no before kept".
func coveredCopy(t project.Trust) []storage.TrustedFile {
	files := walkCovered(t.Root)
	if now, _ := project.Fingerprint(t.Root); now != t.Fingerprint {
		return nil
	}
	return files
}

// walkCovered lists the files under the paths the answer covers, in the order
// the fingerprint reads them.
func walkCovered(root string) []storage.TrustedFile {
	var out []storage.TrustedFile
	budget := trustCheckoutMax
	add := func(abs string) {
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return
		}
		if f, ok := copyOf(abs, filepath.ToSlash(rel), &budget); ok {
			out = append(out, f)
		}
	}
	for _, rel := range project.ResourceNames() {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Lstat(abs)
		switch {
		case err != nil:
		case info.IsDir():
			_ = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return fs.SkipDir
				}
				if d.IsDir() {
					return nil
				}
				if len(out) >= trustFilesMax {
					return fs.SkipAll
				}
				add(p)
				return nil
			})
		default:
			add(abs)
		}
		if len(out) >= trustFilesMax {
			break
		}
	}
	return out
}

// copyOf is one file as the answer takes it, and false for what is neither a
// regular file nor a link. The digest is the one project.ContentDigest gives
// the same bytes, taken in the one read the content is taken in. budget is the
// content still allowed for the checkout.
func copyOf(abs, rel string, budget *int) (storage.TrustedFile, bool) {
	info, err := os.Lstat(abs)
	if err != nil {
		return storage.TrustedFile{}, false
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, _ := os.Readlink(abs)
		sum := sha256.Sum256([]byte("link\x00" + target))
		return storage.TrustedFile{Path: rel, Digest: hex.EncodeToString(sum[:16])}, true
	case !info.Mode().IsRegular():
		return storage.TrustedFile{}, false
	}
	f, err := os.Open(abs)
	if err != nil {
		return storage.TrustedFile{Path: rel, Digest: "unreadable"}, true
	}
	defer f.Close()
	h := sha256.New()
	fmt.Fprint(h, "file")
	body := &cappedBuffer{max: min(trustFileMax, *budget)}
	n, err := io.Copy(io.MultiWriter(h, body), f)
	if err != nil {
		return storage.TrustedFile{Path: rel, Digest: "unreadable"}, true
	}
	fmt.Fprintf(h, "\x00%d", n)
	file := storage.TrustedFile{Path: rel, Digest: hex.EncodeToString(h.Sum(nil)[:16])}
	if !body.over {
		file.Content = append([]byte{}, body.buf...)
		*budget -= len(file.Content)
	}
	return file, true
}

// cappedBuffer collects what is written to it until it would pass max, and
// from then on holds nothing: content past a bound is dropped whole.
type cappedBuffer struct {
	buf  []byte
	max  int
	over bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if !c.over {
		if len(c.buf)+len(p) > c.max {
			c.over, c.buf = true, nil
		} else {
			c.buf = append(c.buf, p...)
		}
	}
	return len(p), nil
}

// ownFileCopy is the copy of the one covered file at path that the person's
// own write of it moves: the bytes whose digest the record now holds for rel,
// the card's shown bytes where it had them and the file read once otherwise.
// It says no when what is there does not digest to what the record holds, so
// a file that moved again between the record's reading and this one is never
// recorded as accepted.
func ownFileCopy(rel, path string, shown []byte) func(project.Trust) (storage.TrustedFile, bool) {
	return func(after project.Trust) (storage.TrustedFile, bool) {
		data := shown
		if data == nil {
			var err error
			if data, err = os.ReadFile(path); err != nil {
				return storage.TrustedFile{}, false
			}
		}
		digest := project.ContentDigest(path, data)
		if digest == "" || digest != after.PathDigests[rel] {
			return storage.TrustedFile{}, false
		}
		return keptBytes(rel, digest, data), true
	}
}

// keptBytes is a file's copy for bytes already read: content unless it is past
// the per-file bound.
func keptBytes(rel, digest string, data []byte) storage.TrustedFile {
	f := storage.TrustedFile{Path: rel, Digest: digest}
	if len(data) <= trustFileMax {
		f.Content = data
	}
	return f
}
