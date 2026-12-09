package tools

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rfizzle/shhh/internal/scope/mask"
	"github.com/rfizzle/shhh/internal/storage/datadir"
)

// secretGuard answers whether a path the model names is one of shhh's own
// secret files: everything under the data directory, which holds the sign-in
// record (<datadir>/chatgpt/credentials.json), the session store and the
// sandbox records. The read tools consult it whatever the containment
// setting, because containment only masks what a contained command can
// reach and these tools run in shhh's own process.
//
// A path is judged by where it resolves to, never by how it is spelled: its
// symlinks and ".." are resolved, and each ancestor is compared with the
// root by identity (os.SameFile) as well as by name, so a case variant on a
// case-insensitive disk or a link in the workspace is the same file it
// names. The guard fails closed: a path that cannot be resolved for any
// reason other than being absent is refused.
//
// One directory under the data directory is exempt: the scratch containment
// registered as this process's TMPDIR. It is matched where it resolves to, it
// lifts only the data-directory root (never the named files, the config
// files or the deny mask), and it does not cover a regular file in it with
// more than one name, which is somebody else's file under the scratch's name.
// See docs/capabilities/coding-agent.md#shhhs-own-files-are-not-the-models-to-read
// and docs/capabilities/containment.md#the-temporary-directory-is-the-sessions-own.
type secretGuard []secretRoot

type secretRoot struct {
	path string
	info os.FileInfo
	// deny marks a root that comes from the sandbox's deny mask and not from
	// shhh's own files, which only changes the sentence the model reads.
	deny bool
	// dir marks the data directory itself, the one root the session's own
	// scratch may be read through; the files named inside it and the config
	// files are not.
	dir bool
}

// newSecretGuard resolves the roots now, so the answer follows the data
// directory the process is using (XDG_DATA_HOME can differ between tests and
// between sessions).
func newSecretGuard() secretGuard {
	return append(ownRoots(), denyRoots()...)
}

// ownRoots are shhh's own files: the data directory and the config files.
func ownRoots() secretGuard {
	dir, err := datadir.Dir()
	if err != nil {
		return nil
	}
	var g secretGuard
	add := func(p string, isDir bool) {
		r := secretRoot{path: p, dir: isDir}
		r.info, _ = os.Stat(p)
		g = append(g, r)
	}
	add(dir, true)
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
		add(real, true)
	}
	// The files themselves, by identity: a hard link to one is the same
	// file under a name outside the directory, and no path comparison sees
	// it. The directory's own files and the sign-in directory's are the
	// whole of what shhh keeps; the config file holds keys and server
	// environments, and is named by file so that the skills and profiles
	// beside it stay readable.
	for _, d := range []string{dir, filepath.Join(dir, "chatgpt")} {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.Type().IsRegular() {
				add(filepath.Join(d, e.Name()), false)
			}
		}
	}
	for _, p := range configFilePaths() {
		add(p, false)
		if real, err := filepath.EvalSymlinks(p); err == nil && real != p {
			add(real, false)
		}
	}
	return g
}

// denyRoots are the sandbox's deny mask, the person's additions included:
// what no contained command can see is no more to be read in-process. The
// list is the one the sandbox applies (internal/scope/mask), so there is no
// second copy to drift from it, and it is read even where the sandbox is not
// linked. A mask entry is a root by name, by where it resolves to and by
// identity, like every other root here. The grantable credential stores are
// not among them: a person can grant one.
// See docs/capabilities/containment.md#the-readers-honour-the-deny-mask.
func denyRoots() secretGuard {
	var g secretGuard
	add := func(p string) {
		r := secretRoot{path: p, deny: true}
		r.info, _ = os.Stat(p)
		g = append(g, r)
	}
	for _, p := range mask.Denied() {
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		add(p)
		if real, err := filepath.EvalSymlinks(p); err == nil && real != p {
			add(real)
		}
	}
	return g
}

// RefuseSecret is the check a tool outside this package makes on a path the
// model named, before it reads the file.
func RefuseSecret(path string) error { return refuseSecret(path) }

// refuseOpened is the check made on the file actually opened, which is the
// one that counts when the name was changed between the check and the open.
// The sentence names spelled, the model's own spelling, because the file's
// own name is the resolved path and says where a link points.
func refuseOpened(f *os.File, spelled string) error {
	info, err := f.Stat()
	if err != nil {
		return secretPathRefusal(spelled)
	}
	if r, ok := newSecretGuard().match(info); ok {
		return r.refusal(spelled)
	}
	// The identity check above names the files the guard knows; a regular
	// file in the scratch with a second name is one it may not, and the
	// scratch is exempt only for files that have the one.
	if s := scratchDir(); s != "" && under(s, f.Name()) && info.Mode().IsRegular() && linkCount(info) > 1 {
		return secretPathRefusal(spelled)
	}
	return nil
}

// scratchDir is the session's own scratch as the sandbox registered it, if it
// still resolves to itself and is a directory; "" otherwise, and "" exempts
// nothing.
func scratchDir() string {
	s := mask.SessionTmpDir()
	if s == "" {
		return ""
	}
	real, err := filepath.EvalSymlinks(s)
	if err != nil || real != s {
		return ""
	}
	fi, err := os.Lstat(real)
	if err != nil || !fi.IsDir() {
		return ""
	}
	return real
}

// inScratch reports whether p (absolute; resolved or as spelled) is the
// scratch or inside it, and not a regular file with more than one name. A hard
// link planted in the scratch is a file from somewhere else wearing the
// scratch's name: the ones the guard knows by identity are caught before this
// is asked, and the ones it does not are caught by their link count. A file
// not yet there is judged by where it lands. An unknown link count exempts
// nothing.
//
// The directories of p are resolved and its last name is not, so a data
// directory reached through a link is the scratch under the spelling the
// person gave it, and a link in the scratch is still judged as the link it is.
func inScratch(p, scratch string) bool {
	if scratch == "" {
		return false
	}
	dir, err := resolveLoose(filepath.Dir(p))
	if err != nil {
		return false
	}
	p = filepath.Join(dir, filepath.Base(p))
	if !under(scratch, p) {
		return false
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	return !fi.Mode().IsRegular() || linkCount(fi) == 1
}

// matches reports whether info is one of the guarded files or directories.
func (g secretGuard) matches(info os.FileInfo) bool {
	_, ok := g.match(info)
	return ok
}

// match is matches, and the root it matched.
func (g secretGuard) match(info os.FileInfo) (secretRoot, bool) {
	for _, r := range g {
		if r.info != nil && os.SameFile(info, r.info) {
			return r, true
		}
	}
	return secretRoot{}, false
}

// resolveLoose is EvalSymlinks for a path that may not exist: the deepest
// part that does is resolved and the rest is appended, so a file not yet
// there under a linked directory is judged by the directory it lands in.
func resolveLoose(p string) (string, error) {
	real, err := filepath.EvalSymlinks(p)
	if err == nil {
		return real, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		return abs, nil
	}
	rp, err := resolveLoose(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(rp, filepath.Base(abs)), nil
}

// secretPathRefusal is the sentence the model reads.
func secretPathRefusal(path string) error {
	return fmt.Errorf("%s is under shhh's own data directory, which holds sign-in tokens and records and is never shown to the model, so nothing under it can be read. If the task needs a file from there, ask the person", path)
}

// refuseSecret is the check a tool makes on a path it was named, before it
// opens it.
func refuseSecret(path string) error {
	if r, ok := newSecretGuard().holder(path); ok {
		return r.refusal(path)
	}
	return nil
}

// refusal is the sentence the model reads for a path this root holds.
func (r secretRoot) refusal(path string) error {
	if r.deny {
		return denyMaskRefusal(path)
	}
	return secretPathRefusal(path)
}

// denyMaskRefusal is the sentence the model reads for a path under the
// sandbox's deny mask. It names the mask and what to do instead; the reason
// is in docs/capabilities/containment.md#the-readers-honour-the-deny-mask.
func denyMaskRefusal(path string) error {
	return fmt.Errorf("%s is under the deny mask, which holds credentials and keys (~/.ssh, ~/.aws, ~/.config/gh, ~/.netrc, ~/.gnupg and the person's own additions) and is never shown to the model, so nothing under it can be read. If the task needs a file from there, ask the person to read it themselves", path)
}

// holds reports whether p, once resolved, is a secret root or inside one.
func (g secretGuard) holds(p string) bool {
	_, ok := g.holder(p)
	return ok
}

// holder is holds, and the root that holds p. A path that cannot be resolved
// is held by no root in particular and is answered as shhh's own.
func (g secretGuard) holder(p string) (secretRoot, bool) {
	if len(g) == 0 {
		return secretRoot{}, false
	}
	abs, err := resolveLoose(p)
	if err != nil {
		return secretRoot{}, true
	}
	// Both spellings are judged: where the path resolves to, and the path as
	// written. A link inside a root that leads out of it resolves outside, and
	// reading it would still tell the model the name exists and is a link.
	spellings := []string{abs}
	if lex, err := filepath.Abs(p); err != nil {
		return secretRoot{}, true
	} else if lex != abs {
		spellings = append(spellings, lex)
	}
	scratch := scratchDir()
	for _, s := range spellings {
		for a := s; ; a = filepath.Dir(a) {
			if r, ok := g.root(a); ok {
				if r.dir && inScratch(s, scratch) {
					// This spelling is the session's own scratch: the data
					// directory does not hold it, but a root of another
					// kind that holds the same directory (a deny entry on
					// it) still does, and so does what is above it. The
					// other spelling still has to pass.
					if r, ok := g.rootWhere(a, true); ok {
						return r, true
					}
				} else {
					return r, true
				}
			}
			if up := filepath.Dir(a); up == a {
				break
			}
		}
	}
	return secretRoot{}, false
}

// isRoot reports whether the directory a is a secret root, by name or by
// identity.
func (g secretGuard) isRoot(a string) bool {
	_, ok := g.root(a)
	return ok
}

// root is isRoot, and the root a is.
func (g secretGuard) root(a string) (secretRoot, bool) { return g.rootWhere(a, false) }

// rootWhere is root, leaving out the data-directory roots where skipDir is
// set: the answer for a path the scratch exemption lifts that root from.
func (g secretGuard) rootWhere(a string, skipDir bool) (secretRoot, bool) {
	var info os.FileInfo
	statted := false
	for _, r := range g {
		if skipDir && r.dir {
			continue
		}
		if a == r.path {
			return r, true
		}
		if r.info == nil {
			continue
		}
		if !statted {
			info, _ = os.Stat(a)
			statted = true
		}
		if info != nil && os.SameFile(info, r.info) {
			return r, true
		}
	}
	return secretRoot{}, false
}

// skips reports whether a walk leaves entry p out: a directory that is a
// secret root, or a symlink that leads into one. A walk does not descend
// symlinked directories, so a link is the only way a name inside the
// searched tree reaches a root without passing through it. Nothing is said
// of an entry skipped, so a search over a parent answers as if the secret
// files were not there.
func (g secretGuard) skips(p string, d fs.DirEntry) bool {
	if len(g) == 0 {
		return false
	}
	if d.IsDir() {
		abs, err := filepath.Abs(p)
		return err != nil || g.isRoot(abs)
	}
	if d.Type()&fs.ModeSymlink != 0 {
		return g.holds(p)
	}
	if d.Type().IsRegular() {
		info, err := d.Info()
		if err != nil || g.matches(info) {
			return true
		}
		if linkCount(info) > 1 { // cheap first; almost every file has one name
			abs, err := resolveLoose(p)
			s := scratchDir()
			return err != nil || (s != "" && under(s, abs))
		}
		return false
	}
	return false
}

// configFilePaths are the config files, in config.Paths' search order. The
// list is kept here and not imported: the config package reaches the hook
// package, which this package's dependants test, and an import cycle is a
// build that fails in a test binary. secretpaths_test.go holds the two lists
// equal.
func configFilePaths() []string {
	var out []string
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		out = append(out, filepath.Join(xdg, "shhh", "config.toml"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".config", "shhh", "config.toml"))
	}
	return out
}
