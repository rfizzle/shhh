// Package trustreview is the screen a checkout's own declarations are
// reviewed on before any of them load: every file trust covers, grouped by
// kind, marked new, changed or removed, and what each would run or allow
// (docs/interface/surfaces.md#the-trust-review).
//
// It reads and decodes and nothing else. No parser here starts a process,
// opens a connection or reads a second file, because the person has not
// answered yet and the review is the thing they answer from. Each file is
// read once; what is shown, what is parsed and what is digested are the same
// bytes, so an accept can be held to exactly what was on the screen.
package trustreview

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rfizzle/shhh/internal/covered"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/trustreview/kinds"
)

// Mark is what a file did since the checkout was last accepted.
type Mark int

const (
	// MarkNew is a file of a checkout nobody has answered for. In a held
	// checkout a file the kept copy has no row for is changed with no
	// before, since the copy cannot say it was not there.
	MarkNew Mark = iota
	// MarkChanged is a file whose bytes moved since they were accepted.
	MarkChanged
	// MarkRemoved is a file that was accepted and is gone.
	MarkRemoved
)

// Word is the mark as the screen says it. The word is the mark: colour only
// helps find it (docs/interface/principles.md#colour-never-carries-meaning-alone).
func (m Mark) Word() string {
	switch m {
	case MarkChanged:
		return "changed"
	case MarkRemoved:
		return "removed"
	}
	return "new"
}

// Before is one covered file as it was when the person last accepted the
// checkout: the store's kept copy, keyed by its checkout-relative path. A
// path the copy has no row for is a file whose before was not kept, never a
// file that was added: whether a path is new is the trust record's to say.
type Before struct {
	// Digest is trust.ContentDigest of the accepted bytes, or, for a path
	// that was a link, linkDigest of its target.
	Digest string
	// Content is the accepted bytes, or nil where none were kept (a file
	// over the store's cap, or a link).
	Content []byte
}

// linkDigest is the digest the kept copy records for a link: of the link,
// not of what it points at.
func linkDigest(target string) string {
	sum := sha256.Sum256([]byte("link\x00" + target))
	return hex.EncodeToString(sum[:16])
}

// Order is the kinds in the order the review lists them: what runs a command
// first, then what widens what runs, then what is read. A hostile checkout
// cannot put a harmless kind above a hook by how its files are named.
var Order = []trust.Kind{
	trust.KindHooks, trust.KindServers, trust.KindGate, trust.KindToolchain,
	trust.KindSettings, trust.KindAgents, trust.KindSkills, trust.KindPrompts,
	trust.KindProfile,
}

// The bounds a reading keeps to. A checkout decides how many files it holds
// and how large they are; the review decides how much of that it reads and
// draws, and says what it left.
const (
	// maxWalk is the fingerprint's own bound on one covered directory, so
	// the review lists what the fingerprint saw.
	maxWalk = 4096
	// maxRead is the largest file read; a larger one is listed by size and
	// not read, and an accept is held to it by the fingerprint alone.
	maxRead = 1 << 20
	// maxReadTotal bounds the bytes one reading reads across every file.
	maxReadTotal = 16 << 20
	// maxShow is how much of one file the detail draws; the rest is counted.
	maxShow = 64 << 10
	// maxListed is how many files one kind lists before it counts the rest.
	maxListed = 200
)

// File is one covered file in the review.
type File struct {
	// Rel is the path from the checkout root, with forward slashes.
	Rel  string
	Kind trust.Kind
	Mark Mark
	// NoBefore says the file changed and no copy of what was accepted was
	// kept, so the detail shows only what would load.
	NoBefore bool
	// Link is the target of a path that is a symlink; links are listed and
	// never followed.
	Link string
	// Into is the covered path a link lands in, where the loaders follow it
	// and trust digests what it reaches under that path's own names.
	Into string
	// Refused is the sentence the start screen says for a file that keeps its
	// whole kind from loading: a link that lands outside what trust covers, a
	// dangling one, a file that is not a regular file. It comes from the trust
	// reading's refusals and covered.Inside, never a second rule.
	Refused string
	// Size is the file's length in bytes.
	Size int64
	// Entries are what the file declares, one line each, in the order the
	// review shows them: what runs a command first.
	Entries []Entry
	// Problem is why the file was not read or will not parse; it still
	// counts, and it still loads or fails to on accept.
	Problem string
	// Withhold says the detail shows the entries only and never the raw
	// bytes, because the file may hold values (a server's env) the review
	// shows by name only.
	Withhold bool

	// now and was are the bytes read and the kept copy's, each nil where
	// there is none.
	now, was []byte
}

// Entry is one thing a file declares. A File's entries are already cleaned
// for the terminal; one that starts a program or reaches a server is drawn
// with the activity table's glyph for the act.
type Entry = kinds.Entry

// summarise fills f's entries from the bytes it was read as, or from the
// kept copy for a file that is gone, and cleans every word of them. A file
// that will not parse says why and still counts.
func (f *File) summarise(refused []trust.Kind) {
	data, was := f.now, f.was
	if data == nil {
		data, was = f.was, nil
	}
	if data == nil || f.Link != "" {
		return
	}
	entries, withhold, err := kinds.Read(f.Kind, f.Rel, data, was, refused...)
	f.Withhold = withhold
	if err != nil {
		f.Problem = "will not parse: " + cleanField(err.Error())
		return
	}
	for i := range entries {
		entries[i].Text = cleanField(entries[i].Text)
		for j, d := range entries[i].Detail {
			entries[i].Detail[j] = cleanField(d)
		}
	}
	f.Entries = entries
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// sizeWords is a byte count as the screen says it.
func sizeWords(n int64) string {
	switch {
	case n >= 1<<20:
		return strconv.FormatInt(n>>20, 10) + " MiB"
	case n >= 1<<10:
		return strconv.FormatInt(n>>10, 10) + " KiB"
	}
	return plural(int(n), "byte")
}

// Group is one kind's files.
type Group struct {
	Kind  trust.Kind
	Files []File
	// More is how many files past maxListed the kind holds and does not list.
	More int
	// Capped says a directory of this kind holds more than the walk reads:
	// what lies past the bound is neither listed nor held by trust, so an
	// accept would load files nobody was shown. The kind does not load.
	Capped bool
	// NotLoaded says the kind does not load whatever the person answers: a
	// refused file in it, or a walk that stopped at the bound.
	NotLoaded bool
}

// Count is every file the kind holds, listed or not.
func (g Group) Count() int { return len(g.Files) + g.More }

// Reading is what the review shows, and what an accept is checked against.
type Reading struct {
	Root string
	// Fingerprint is the trust reading's whole-checkout digest at the time
	// the review was built; an accept that finds another records nothing.
	Fingerprint string
	// Untrusted says nobody has answered for this checkout; otherwise it is
	// held and the files are what moved.
	Untrusted bool
	// Before says a kept copy of what was accepted was there to compare.
	Before bool
	Groups []Group
	// Shown is trust.ContentDigest of the bytes each regular file was read
	// as, keyed by Rel. A file listed and not read (over the bounds) is
	// absent, and is held to the fingerprint alone.
	Shown map[string]string
	// Links is each listed symlink's target, keyed by Rel.
	Links map[string]string
	// Capped says some kind's walk stopped at its bound (Group.Capped): the
	// reading did not see the whole checkout, so a plain accept of it is an
	// accept of files nobody was shown.
	Capped bool
	// Servers names the language servers on this machine that an accept would
	// let start in the checkout. The caller supplies them: the review reads
	// and decodes and starts nothing, and it does not look at PATH.
	// See docs/capabilities/approvals-and-safety.md#a-language-server-starts-only-in-a-trusted-checkout.
	Servers []string
}

// Files counts every file the reading holds.
func (r Reading) Files() int {
	n := 0
	for _, g := range r.Groups {
		n += g.Count()
	}
	return n
}

// Build reads the covered files under root for the trust reading t, against
// before, the kept copy of what was last accepted (nil or empty where none
// was kept: a record from before copies were kept has none, and reads as no
// before rather than as every file new).
// An untrusted checkout lists every file as new. A held one lists what moved:
// against the kept copy file by file, or, without one, every file of each
// path trust named as moved, marked changed with no before.
func Build(root string, t trust.Trust, before map[string]Before) Reading {
	r := Reading{
		Root: root, Fingerprint: t.Fingerprint, Untrusted: !t.Granted,
		Before: len(before) > 0 && t.Granted && !t.Unrecorded,
		Shown:  map[string]string{},
		Links:  map[string]string{},
	}
	if root == "" {
		return r
	}
	budget := maxReadTotal
	byKind := map[trust.Kind][]File{}
	cappedKind := map[trust.Kind]bool{}
	for _, rel := range trust.ResourceNames() {
		kind, _ := trust.GatedKind(rel)
		if !r.Untrusted && !r.Before && !slices.Contains(t.ChangedFiles, rel) {
			continue
		}
		seen := map[string]bool{}
		var unreadable []string
		files, capped := walk(root, rel)
		for _, f := range files {
			seen[f.Rel] = true
			f.Kind = kind
			r.judge(&f, kind, t)
			switch {
			case f.Problem != "":
				// A directory the walk could not read, or a path that is not
				// a regular file, arrives with a problem and is not opened;
				// what was kept under such a directory is unread, not removed.
				unreadable = append(unreadable, f.Rel+"/")
			case f.Link == "":
				r.read(&f, &budget)
			}
			if !r.mark(&f, before) {
				delete(r.Shown, f.Rel)
				continue
			}
			if f.Link != "" {
				r.Links[f.Rel] = f.Link
			}
			f.summarise(t.Refused())
			byKind[kind] = append(byKind[kind], f)
		}
		if capped {
			// Past the walk's bound a kept file not reached is not known to
			// be gone, so nothing is called removed; the kind says it stopped.
			cappedKind[kind], r.Capped = true, true
			continue
		}
		byKind[kind] = append(byKind[kind], r.removed(rel, kind, before, seen, unreadable)...)
	}
	for _, kind := range Order {
		files := byKind[kind]
		if len(files) == 0 && !cappedKind[kind] {
			continue
		}
		slices.SortStableFunc(files, func(a, b File) int { return runsFirst(a, b) })
		g := Group{Kind: kind, Files: files, Capped: cappedKind[kind]}
		g.NotLoaded = g.Capped || slices.Contains(t.Refused(), kind) ||
			slices.ContainsFunc(files, func(f File) bool { return f.Refused != "" })
		if len(files) > maxListed {
			g.Files, g.More = files[:maxListed], len(files)-maxListed
		}
		r.Groups = append(r.Groups, g)
	}
	return r
}

// judge says whether f keeps its kind from loading, from the trust reading's
// refusals, which are what the loaders ask; and, for a link, where it lands.
func (r Reading) judge(f *File, kind trust.Kind, t trust.Trust) {
	plain := covered.Plain(f.Rel)
	for _, ref := range t.Refusals {
		if ref.Kind == kind && ref.Path == plain {
			f.Refused = ref.Why
			break
		}
	}
	if f.Link == "" {
		return
	}
	into, err := covered.Inside(r.Root, trust.ResourceNames(), filepath.Join(r.Root, filepath.FromSlash(f.Rel)))
	switch {
	case err != nil && f.Refused == "":
		f.Refused = err.Error()
	case err == nil:
		f.Into = into
	}
}

// mark decides what f did since the checkout was accepted, and whether it
// is listed at all: a file whose bytes match the kept copy did nothing.
func (r Reading) mark(f *File, before map[string]Before) bool {
	switch {
	case r.Untrusted:
		f.Mark = MarkNew
		return true
	case !r.Before:
		f.Mark, f.NoBefore = MarkChanged, true
		return true
	}
	// A file the copy has no row for is one whose before was not kept: the
	// copy is bounded, and a row missing says nothing about whether the
	// file was there when the person accepted it.
	f.Mark = MarkChanged
	was, ok := before[f.Rel]
	if !ok {
		f.NoBefore = true
		return true
	}
	now := r.Shown[f.Rel]
	if f.Link != "" {
		now = linkDigest(f.Link)
	}
	if now != "" && now == was.Digest {
		return false
	}
	f.NoBefore = was.Content == nil
	f.was = was.Content
	return true
}

// removed is each file the kept copy holds under rel that the walk did not
// find, leaving out what lies under a directory it could not read.
func (r Reading) removed(rel string, kind trust.Kind, before map[string]Before, seen map[string]bool, unreadable []string) []File {
	var out []File
	if r.Untrusted {
		return nil
	}
	if !r.Before {
		// Trust named the path as moved and nothing is there now. A record
		// kept before digests were kept per path names every path of a
		// moved kind, so with no copy the reading cannot tell a removal
		// from a path that never held anything, and says so.
		if len(seen) == 0 {
			out = append(out, File{Rel: rel, Kind: kind, Mark: MarkRemoved, NoBefore: true,
				Problem: "not there now; with no copy kept, what was here cannot be shown"})
		}
		return out
	}
	for p, was := range before {
		if seen[p] || (p != rel && !strings.HasPrefix(p, rel+"/")) {
			continue
		}
		if slices.ContainsFunc(unreadable, func(dir string) bool { return strings.HasPrefix(p, dir) }) {
			continue
		}
		f := File{Rel: p, Kind: kind, Mark: MarkRemoved, was: was.Content, NoBefore: was.Content == nil}
		f.summarise(nil)
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Rel, b.Rel) })
	return out
}

// read reads f once and digests the bytes; summarise parses those same
// bytes.
func (r Reading) read(f *File, budget *int) {
	path := filepath.Join(r.Root, filepath.FromSlash(f.Rel))
	if f.Size > maxRead || f.Size > int64(*budget) {
		f.Problem = "not read: " + sizeWords(f.Size) + " is past what the review reads"
		return
	}
	data, err := readBounded(path, maxRead)
	if err != nil {
		f.Problem = "not read: " + cleanField(err.Error())
		return
	}
	*budget -= len(data)
	f.Size = int64(len(data))
	// A path that stopped being a regular file between the read and the
	// digest has no digest, and an accept is held to the fingerprint alone.
	if d := trust.ContentDigest(path, data); d != "" {
		r.Shown[f.Rel] = d
	}
	f.now = data
}

// readBounded reads at most limit bytes of path, refusing a longer file
// rather than showing part of it as if it were whole.
func readBounded(path string, limit int64) ([]byte, error) {
	// The walk judged the mode; it is judged again at the open, so a pipe
	// swapped in since is refused rather than waited on.
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New(sizeWords(int64(len(data))) + " or more is past what the review reads")
	}
	return data, nil
}

// walk lists the files at rel under root the way the fingerprint walks
// them: a file as itself, a link as its target and never followed, a
// directory in lexical order to the same bound. capped says the bound was
// reached and files past it were not listed.
func walk(root, rel string) (files []File, capped bool) {
	base := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(base)
	switch {
	case err != nil:
		return nil, false
	case info.Mode()&fs.ModeSymlink != 0:
		target, _ := os.Readlink(base)
		return []File{{Rel: rel, Link: target}}, false
	case !info.IsDir():
		return []File{regular(rel, info)}, false
	}
	var out []File
	count := 0
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		sub := rel
		if r, rerr := filepath.Rel(base, p); rerr == nil && r != "." {
			sub += "/" + filepath.ToSlash(r)
		}
		if err != nil {
			out = append(out, File{Rel: sub, Problem: "not read: the directory cannot be read"})
			return fs.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		if count >= maxWalk {
			capped = true
			return fs.SkipAll
		}
		count++
		f := File{Rel: sub}
		if d.Type()&fs.ModeSymlink != 0 {
			target, _ := os.Readlink(p)
			f.Link = target
		} else if fi, err := d.Info(); err == nil {
			f = regular(sub, fi)
		}
		out = append(out, f)
		return nil
	})
	return out, capped
}

// regular is a path that is not a link or a directory, by the mode the walk
// already has: a regular file with its size, or anything else (a pipe, a
// device, a socket) listed and never opened, since opening a pipe waits for
// a writer the checkout controls.
func regular(rel string, info fs.FileInfo) File {
	if !info.Mode().IsRegular() {
		return File{Rel: rel, Problem: "not a regular file · not read", Refused: covered.Plain(rel) + " is not a regular file"}
	}
	return File{Rel: rel, Size: info.Size()}
}

// runsFirst orders a kind's files: a file that runs something above one that
// does not, then by path.
func runsFirst(a, b File) int {
	ra, rb := a.runs(), b.runs()
	switch {
	case ra && !rb:
		return -1
	case rb && !ra:
		return 1
	}
	return strings.Compare(a.Rel, b.Rel)
}

// runs reports whether any of the file's entries starts a program or
// reaches a server, or the file is refused: a refused file holds its whole
// kind back, so it is what the person sees first.
func (f File) runs() bool {
	return f.Refused != "" || slices.ContainsFunc(f.Entries, func(e Entry) bool { return e.Runs || e.Remote })
}
