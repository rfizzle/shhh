// Package trust holds what a checkout is allowed to make a session load: the
// record of the person's answer, the digests of every file it covers, and the
// held, accepted and refused states read from them. It owns the paths of the
// files a checkout keeps under its shhh directory that the answer covers, so
// the survey package can name them without this one importing it.
package trust

// What a checkout is allowed to make a session load. A clone arrives with
// files that name skills to activate, personas to spawn, check commands to
// run, servers to start and settings that say which commands run without
// asking, and every one of them is somebody else's writing executing as the
// person who cloned it. So none of them load until that person has said so,
// once, for the whole checkout — and the answer is about what those files
// said when they gave it. A change since is not something they answered for:
// a pull that rewrote a suite's command line, or a session's model that wrote
// a hook the next session would run, would otherwise load on the strength of
// an answer about other words. So a trusted checkout whose files moved loads
// none of them until the person accepts the change, with one answer, and the
// notice says which files moved. See
// docs/capabilities/approvals-and-safety.md#a-checkout-declares-what-it-runs.
//
// Instruction files are deliberately not in this set. AGENTS.md and its
// siblings are prose: the worst a checkout can do with them is ask, and a
// session that would not read the file it was pointed at is a session with
// no project context at all. A wording under .shhh/prompts is in the set for
// the other half of that same line: it is not a file the model chooses to
// read, it is what shhh itself says at a stage that changes the tree without
// asking, and a checkout that could rewrite that could take the standards
// sentence out of every run in every clone. A backlog profile is that same
// text plus the shape of the run that sends it — which steps there are, what
// each may do to the tree, where the person is asked — so it is in the set
// on both counts. A toolchain declaration is install lines that will run to
// prepare the place a session's commands run in, so it is in the set as
// command text, like a suite.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/rfizzle/shhh/internal/covered"
)

// Kind is one class of thing a checkout can put into a session, in the words
// every surface says it with. A withheld list is read by someone deciding
// whether to trust the checkout, so the names are what they would look for
// in it rather than the identifiers behind them.
type Kind string

const (
	KindSkills    Kind = "skills"
	KindAgents    Kind = "agent profiles"
	KindGate      Kind = "quality suites"
	KindHooks     Kind = "hooks"
	KindServers   Kind = "MCP servers"
	KindSettings  Kind = "settings"
	KindPrompts   Kind = "wordings"
	KindProfile   Kind = "backlog profile"
	KindToolchain Kind = "toolchain"
)

// The paths of the files a checkout keeps under its shhh directory that the
// answer covers, relative to the checkout. The survey package names them
// again as its own, under the same names.
const (
	ConfigFile     = ".shhh/config.toml"
	HooksFile      = ".shhh/hooks.json"
	PromptsDir     = ".shhh/prompts"
	TodoProfileDir = ".shhh/todo/profile"
	ToolchainFile  = ".shhh/toolchain.toml"
)

// resource is one kind and the paths, relative to the root, it is read from.
// A path that is not there is still part of the fingerprint: writing the
// file is itself a change worth telling.
type resource struct {
	Kind  Kind
	Paths []string
}

// resources is everything the trust answer covers, in the order a listing
// names it. Adding a way for a checkout to name something that runs means
// adding it here — the fingerprint and the withheld list are both this
// list, so a kind that is loaded but not listed cannot happen quietly.
var resources = []resource{
	{KindSkills, []string{".shhh/skills", ".agents/skills", ".claude/skills"}},
	{KindAgents, []string{".shhh/agents"}},
	{KindGate, []string{".shhh/quality.json"}},
	{KindHooks, []string{HooksFile}},
	{KindServers, []string{".shhh/mcp.json", ".mcp.json"}},
	{KindSettings, []string{ConfigFile}},
	{KindPrompts, []string{PromptsDir}},
	{KindProfile, []string{TodoProfileDir}},
	{KindToolchain, []string{ToolchainFile}},
}

// Store is where the answer is kept: outside the checkout, because a file in
// the checkout is the thing being decided about. A nil store trusts nothing,
// which is the safe reading of "cannot tell".
type Store interface {
	// ProjectTrusted returns the digest of each kind the checkout under
	// root was last read at, keyed by the kind's name, and of each path the
	// kinds are read from, keyed by the path, if it was ever trusted. An
	// answer recorded before digests were kept per kind comes back with
	// none, and reads as trusted and unchanged; one recorded before they
	// were kept per path names the kinds that moved and not the files.
	ProjectTrusted(root string) (digests map[string]string, ok bool)
}

// Trust is one checkout's standing, as a session reads it at startup.
//
// The zero value withholds. Every field that could open something is a
// positive statement someone had to make, so a surface that forgets to ask,
// a store that will not open and a root nobody could name all land on the
// same answer.
type Trust struct {
	// Root is the directory the answer is keyed on.
	Root string
	// Fingerprint is the checkout's resource set as it stands now, Digests
	// is the same reading one kind at a time, and PathDigests one path at a
	// time — what an answer records, so the next session can say which
	// kinds and which files moved.
	Fingerprint string
	Digests     map[Kind]string
	PathDigests map[string]string
	// Granted is the answer: the person trusted this checkout and has not
	// withdrawn it. It is keyed on the root, so it outlives an edit; what
	// an edit takes away is that the answer covers what the files say now.
	Granted bool
	// Changed are the kinds whose files moved since the answer was given,
	// in listing order, and ChangedFiles the paths among them, root-relative
	// and in listing order. While either is set the checkout is held: the
	// answer stands, and nothing it declares loads until the person accepts
	// the change by trusting the checkout again.
	Changed      []Kind
	ChangedFiles []string
	// Unrecorded says the answer carried no digests at all, so the hold is
	// over everything the checkout holds rather than over what moved: the
	// answer was recorded before changes were tracked, or its record is
	// damaged.
	Unrecorded bool
	// Outdated says the record lacks digests this reading has and nothing it
	// held moved: an answer recorded before digests were kept per kind or per
	// path. The session start writes the current ones. A record whose
	// digests moved is never stamped by a session: only the person's answer
	// moves it.
	Outdated bool
	// Present are the kinds this checkout actually holds, in listing order.
	// A clone with no skills and no suites has nothing to withhold, and
	// saying otherwise would put a warning on every empty repository.
	Present []Kind
	// Refusals are what the reading met that no answer can cover, in the
	// order it met them: derived on every read, never stored.
	Refusals []Refusal
}

// Refusal is one thing the answer cannot cover — a link out of what trust
// covers, a special file, a directory past the walk's bound — which keeps its
// whole kind from loading while the rest of the checkout loads. Trusting
// again does not lift it. Why is the sentence every surface says. A Refusal
// with no Kind is a note: a path no kind reads, named and refusing nothing.
// See docs/capabilities/approvals-and-safety.md#a-link-loads-only-into-what-trust-covers.
type Refusal struct {
	Kind Kind
	Path string
	Why  string
}

// FirstRefusals is the first refusal of each kind, the notes counted as one
// kind, in the order they were met, and how many more there are. A checkout
// names every refused path and may hold thousands, so a surface says one
// sentence per kind and the count.
func (t Trust) FirstRefusals() (first []Refusal, more int) {
	for _, r := range t.Refusals {
		if slices.ContainsFunc(first, func(f Refusal) bool { return f.Kind == r.Kind }) {
			more++
			continue
		}
		first = append(first, r)
	}
	return first, more
}

// Loads reports whether the checkout's kind may load: the answer allows it
// and nothing of the kind is refused. Every loader asks this.
func (t Trust) Loads(kind Kind) bool { return t.Allows() && !refusesKind(t.Refusals, kind) }

// RefusesPath reports whether rel, one of the covered paths, is read as a
// kind the reading refuses: what it holds was not all digested, so a file
// found there is not one the answer vouches for.
func (t Trust) RefusesPath(rel string) bool {
	k := kindOf(rel)
	return k != "" && refusesKind(t.Refusals, k)
}

// Refused are the kinds with a refusal, in listing order.
func (t Trust) Refused() []Kind {
	var out []Kind
	for _, res := range resources {
		if refusesKind(t.Refusals, res.Kind) {
			out = append(out, res.Kind)
		}
	}
	return out
}

// Allows reports whether the checkout's own resources may load: the person
// trusted it, and nothing it declares moved since they did.
func (t Trust) Allows() bool { return t.Granted && !t.Held() }

// Held reports whether a trusted checkout's declared files moved since the
// answer was given, so that none of them load until the person accepts the
// change. The answer is not taken away — one `shhh trust` or `/trust`
// accepts what the files say now — but it is not stretched over words it was
// never given about.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func (t Trust) Held() bool { return t.Granted && len(t.Changed) > 0 }

// RunsOwnPrograms reports whether a program the checkout itself carries may
// be run by something shhh starts. It is the same answer Allows gives, under
// the name of the question a caller outside the resource list is asking.
//
// The caller is the commit: git runs whatever core.hooksPath names, and a
// checkout can point that at a directory inside itself — which is how every
// hook manager in the field works. So a commit made on an untrusted checkout
// runs no hooks, and the receipt says so. It is the line trust already draws,
// asked about a program that is not in the resource set because it is not a
// file shhh reads; nothing here changes what is fingerprinted.
func (t Trust) RunsOwnPrograms() bool { return t.Allows() }

// Withheld is what this session did not load and would have, or nothing
// when the checkout is trusted and unchanged or holds none of it. It is a
// diagnostic: nothing here stops a session starting.
func (t Trust) Withheld() []Kind {
	if t.Allows() {
		return nil
	}
	return t.Present
}

// WithheldNames is Withheld as a surface prints it.
func (t Trust) WithheldNames() []string { return kindNames(t.Withheld()) }

// ChangedNames is Changed as a surface prints it.
func (t Trust) ChangedNames() []string { return kindNames(t.Changed) }

// DigestNames is Digests keyed by the kinds' names and PathDigests by the
// paths, in the one map the store keeps. A kind's name is words and a path
// starts with a dot, so the two cannot meet.
func (t Trust) DigestNames() map[string]string {
	out := make(map[string]string, len(t.Digests)+len(t.PathDigests))
	for k, d := range t.Digests {
		out[string(k)] = d
	}
	for p, d := range t.PathDigests {
		out[p] = d
	}
	return out
}

func kindNames(kinds []Kind) []string {
	if len(kinds) == 0 {
		return nil
	}
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, string(k))
	}
	return out
}

// ReadTrust is a session's standing in the checkout rooted at root: what it
// holds, whether the person has answered for it, and which kinds and files
// moved since the answer was given.
func ReadTrust(root string, store Store) Trust {
	t := Trust{Root: root}
	if root == "" {
		return t
	}
	var w walk
	t.Fingerprint, t.Digests, t.PathDigests, t.Present, w = fingerprint(root)
	t.Refusals = w.refused()
	if store == nil {
		return t
	}
	recorded, ok := store.ProjectTrusted(root)
	if !ok {
		return t
	}
	t.Granted = true
	if len(recorded) == 0 {
		// An answer with no digests — recorded before they were kept, or a
		// record that would not parse — says nothing about what the files
		// said when it was given, so nothing can be shown to be unchanged.
		// Everything the checkout holds is held until the person accepts it
		// once; a checkout that holds nothing has nothing to hold, and its
		// record is stamped so the next file written is a change.
		t.Unrecorded = true
		for _, res := range resources {
			if !slices.Contains(t.Present, res.Kind) {
				continue
			}
			t.Changed = append(t.Changed, res.Kind)
			for _, rel := range res.Paths {
				if t.PathDigests[rel] != absentDigest {
					t.ChangedFiles = append(t.ChangedFiles, rel)
				}
			}
		}
		t.Outdated = len(t.Changed) == 0
		return t
	}
	for _, res := range resources {
		was, known := recorded[string(res.Kind)]
		// A kind the record never named is one the code learned about
		// since; it is news only if the checkout holds some of it.
		if !known && !slices.Contains(t.Present, res.Kind) {
			continue
		}
		if was != t.Digests[res.Kind] {
			t.Changed = append(t.Changed, res.Kind)
			t.ChangedFiles = append(t.ChangedFiles, t.movedPaths(res, recorded)...)
		}
	}
	if len(t.Changed) > 0 {
		return t
	}
	for p := range t.PathDigests {
		if _, known := recorded[p]; !known {
			t.Outdated = true
			break
		}
	}
	return t
}

// movedPaths are the paths of one kind that moved since the record was made.
// A record kept before digests were kept per path cannot say which of the
// kind's paths it was, so it names every one the checkout now holds — or, if
// it holds none, every one it could, since the change was a removal.
func (t Trust) movedPaths(res resource, recorded map[string]string) []string {
	var moved, held []string
	perPath := false
	for _, rel := range res.Paths {
		was, known := recorded[rel]
		perPath = perPath || known
		if was != t.PathDigests[rel] {
			moved = append(moved, rel)
		}
		if t.PathDigests[rel] != absentDigest {
			held = append(held, rel)
		}
	}
	switch {
	case perPath:
		return moved
	case len(held) > 0:
		return held
	}
	return res.Paths
}

// Accepts reports whether data, read just now from path, is the content the
// answer covers for the resource path rel — so a file a session reads again
// while it runs (the suites at each gate run, the toolchain declaration) is
// held to the answer and not only to the reading the session started on. A
// link or anything else that is not a regular file is never accepted: the
// answer records a link as the link, so what is read through one was never
// what anybody answered for.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func (t Trust) Accepts(rel, path string, data []byte) bool {
	if !t.Loads(kindOf(rel)) {
		return false
	}
	want, ok := t.PathDigests[rel]
	return ok && ContentDigest(path, data) == want
}

// KindUnchanged reports whether every path of kind still reads as the
// answer covers it: a kind read again while a session runs — a project skill
// activated mid-session — is held to the answer as a file read again is.
func (t Trust) KindUnchanged(kind Kind) bool {
	if !t.Loads(kind) {
		return false
	}
	// The whole reading again, not the kind's paths alone: a link's digest is
	// its target string, so a landing refused since moves no digest of the
	// kind holding the link, and only a fresh judgement sees it.
	_, _, paths, _, w := fingerprint(t.Root)
	if refusesKind(w.refused(), kind) {
		return false
	}
	for _, res := range resources {
		if res.Kind != kind {
			continue
		}
		for _, rel := range res.Paths {
			if paths[rel] != t.PathDigests[rel] {
				return false
			}
		}
	}
	return true
}

// kindOf is the kind the covered path rel is read as, or "" for a path the
// answer does not cover.
func kindOf(rel string) Kind {
	for _, res := range resources {
		if slices.Contains(res.Paths, rel) {
			return res.Kind
		}
	}
	return ""
}

// ContentDigest is the per-path digest of a regular file at path whose bytes
// are data, as the fingerprint would record it, or "" where path is not a
// regular file. The bytes are the caller's, read once, so the digest is of
// what was read and not of a second read that could differ.
func ContentDigest(path string, data []byte) string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	h := sha256.New()
	fmt.Fprint(h, "file")
	h.Write(data)
	fmt.Fprintf(h, "\x00%d", len(data))
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// absentDigest is the digest of a path that is not there, which is a state
// like any other: writing the file for the first time moves it.
var absentDigest = func() string {
	h := sha256.New()
	fmt.Fprint(h, "absent")
	return hex.EncodeToString(h.Sum(nil)[:16])
}()

// Fingerprint identifies the checkout's resource set by its contents, and
// reports which kinds it holds. Two checkouts whose declared resources are
// byte for byte the same fingerprint the same, and any edit to any of them
// — including writing one of the files for the first time — changes it.
//
// Contents rather than paths, because what a notice says is that what those
// files say has moved. A fingerprint over the names alone would keep reading
// as current across an edit that replaced the command a suite runs, which is
// the one change worth telling.
func Fingerprint(root string) (string, []Kind) {
	whole, _, _, present, _ := fingerprint(root)
	return whole, present
}

// fingerprint is Fingerprint with the digest of each kind and of each path
// beside the whole, read in the one walk: the whole is what the row has
// always carried, the kinds are what the answer is checked against, and the
// paths are what lets a notice name the file that changed. The walk is
// returned for what it refused.
func fingerprint(root string) (string, map[Kind]string, map[string]string, []Kind, walk) {
	h := sha256.New()
	digests := make(map[Kind]string, len(resources))
	paths := make(map[string]string)
	var present []Kind
	w := walk{root: root}
	for _, res := range resources {
		kh := sha256.New()
		found := false
		w.kind = res.Kind
		for _, rel := range res.Paths {
			fmt.Fprintf(io.MultiWriter(h, kh), "\x00%s\x00", rel)
			ph := sha256.New()
			if w.hashPath(io.MultiWriter(h, kh, ph), rel) {
				found = true
			}
			paths[rel] = hex.EncodeToString(ph.Sum(nil)[:16])
		}
		digests[res.Kind] = hex.EncodeToString(kh.Sum(nil)[:16])
		if found {
			present = append(present, res.Kind)
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:16]), digests, paths, present, w
}

// walk is one reading of the covered paths under root: the kind being read,
// what it refused, and each link it let load with the kind it lands in. None
// of it enters the digest stream, so no recorded answer reads differently.
type walk struct {
	root     string
	kind     Kind
	refusals []Refusal
	links    []Refusal
	into     []Kind
}

// refuse records that path, met while reading the current kind, keeps it
// from loading.
func (w *walk) refuse(path, why string) {
	rel := covered.Plain(relSlash(w.root, path))
	w.refusals = append(w.refusals, Refusal{Kind: w.kind, Path: rel, Why: rel + " " + why})
}

// link judges one link met under a covered path: it loads only where it
// lands inside another covered path that is not itself a link, whose files
// the walk digests under their own names. An error judging it refuses.
func (w *walk) link(path, target string) {
	rel := covered.Plain(relSlash(w.root, path))
	into, err := covered.Inside(w.root, ResourceNames(), path)
	if err != nil {
		w.refusals = append(w.refusals, Refusal{Kind: w.kind, Path: rel, Why: err.Error()})
		return
	}
	w.links = append(w.links, Refusal{Kind: w.kind, Path: rel,
		Why: rel + " is a link to " + covered.Plain(target) + ", inside " + into + ", which does not load"})
	w.into = append(w.into, kindOf(into))
}

// refused is the walk's refusals with each link into a refused kind refusing
// its own: a loader following it reads the other kind's files.
func (w walk) refused() []Refusal {
	out := slices.Clone(w.refusals)
	for moved := true; moved; {
		moved = false
		for i, l := range w.links {
			if refusesKind(out, w.into[i]) && !refusesKind(out, l.Kind) {
				out, moved = append(out, l), true
			}
		}
	}
	return out
}

func refusesKind(rs []Refusal, kind Kind) bool {
	return slices.ContainsFunc(rs, func(r Refusal) bool { return r.Kind == kind })
}

// maxFingerprintFiles bounds the walk of one resource directory. It is a
// ceiling on a pathological tree rather than a tuned number: a skills
// directory is tens of files, and a checkout that puts a hundred thousand
// under one would otherwise make every session start with a full walk of it.
// Past the bound the fingerprint stops being sensitive to further files,
// which is stated in the digest so a tree that crosses the line reads
// differently from one that does not — and the kind does not load, since
// what lies past the bound was never covered by the answer.
const maxFingerprintFiles = 4096

// hashPath writes one resource path, rel under the walk's root, into the
// digest and reports whether anything was there. A missing path is written
// as such: the absence is part of what was read, so creating the file is a
// change like any other.
func (w *walk) hashPath(h io.Writer, rel string) bool {
	path := filepath.Join(w.root, filepath.FromSlash(rel))
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		fmt.Fprint(h, "absent")
		return false
	case info.Mode()&fs.ModeSymlink != 0:
		// A symlink is recorded as the link, not as what it points at:
		// following it would hash a directory outside the checkout and make
		// the answer depend on a tree the person was never shown.
		target, _ := os.Readlink(path)
		fmt.Fprintf(h, "link\x00%s", target)
		w.link(path, target)
		return true
	case !info.IsDir() && !info.Mode().IsRegular():
		// A pipe, a socket or a device is never opened: opening a pipe waits
		// for a writer the checkout controls.
		fmt.Fprint(h, "special")
		w.refuse(path, "is not a regular file")
		return true
	case !info.IsDir():
		fmt.Fprint(h, "file")
		hashFile(h, path)
		return true
	}
	fmt.Fprint(h, "dir")
	files, capped := 0, false
	// WalkDir reads each directory in lexical order, so the digest does not
	// depend on how the filesystem happens to return entries.
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			// A directory that cannot be read is recorded as unreadable
			// rather than skipped, so a permission change is a change.
			fmt.Fprintf(h, "\x00%s\x00unreadable", relSlash(path, p))
			return fs.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		if files >= maxFingerprintFiles {
			capped = true
			return fs.SkipAll
		}
		files++
		fmt.Fprintf(h, "\x00%s\x00", relSlash(path, p))
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			fmt.Fprintf(h, "link\x00%s", target)
			w.link(p, target)
		case !d.Type().IsRegular():
			fmt.Fprint(h, "special")
			w.refuse(p, "is not a regular file")
		default:
			hashFile(h, p)
		}
		return nil
	})
	if files >= maxFingerprintFiles {
		fmt.Fprintf(h, "\x00over %d files", maxFingerprintFiles)
	}
	if capped {
		w.refuse(path, fmt.Sprintf("holds more than %d,%03d files, past what trust reads",
			maxFingerprintFiles/1000, maxFingerprintFiles%1000))
	}
	return true
}

// hashFile folds one file's bytes into the digest, with the count after
// them so two files cannot run together into the same stream a differently
// split pair would produce. A file that cannot be read contributes the
// reason instead: an unreadable file is a state of the checkout and not a
// reason to answer "unchanged".
func hashFile(h io.Writer, path string) {
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprint(h, "unreadable")
		return
	}
	defer f.Close()
	n, err := io.Copy(h, f)
	if err != nil {
		fmt.Fprint(h, "unreadable")
		return
	}
	fmt.Fprintf(h, "\x00%d", n)
}

// relSlash is p stated from base with forward slashes, so the same checkout
// fingerprints the same on either kind of filesystem.
func relSlash(base, p string) string {
	rel, err := filepath.Rel(base, p)
	if err != nil {
		rel = p
	}
	return filepath.ToSlash(rel)
}

// ResourceNames lists every path the trust answer covers, root-relative and
// sorted, as the doctor and the docs name them. It is derived from the same
// list the fingerprint walks, so a surface cannot describe a set the code
// does not read.
func ResourceNames() []string {
	var out []string
	for _, res := range resources {
		out = append(out, res.Paths...)
	}
	sort.Strings(out)
	return out
}

// CoveredFile is path stated from root when it is exactly one of the files
// the answer covers — a settings file, a server list, the suites — and ok is
// false for anything else, a file inside a covered directory included: a
// directory is recorded whole, so a yes about one file in it is not an
// answer about the rest.
func CoveredFile(root, path string) (rel string, ok bool) {
	if root == "" || path == "" {
		return "", false
	}
	if !filepath.IsAbs(path) {
		return "", false
	}
	r, err := filepath.Rel(root, filepath.Clean(path))
	if err != nil {
		return "", false
	}
	r = filepath.ToSlash(r)
	for _, res := range resources {
		for _, p := range res.Paths {
			if p == r && filepath.Ext(p) != "" {
				return p, true
			}
		}
	}
	return "", false
}

// GatedKind is the kind a file at path would be read as, if it lies at or
// under one of the paths the trust answer covers, and ok is false where it
// does not. It is read off the path's own components, anywhere along it and
// regardless of case, because the checkout root a write lands in is not
// always the one the session was started in — a sub-agent's worktree, a
// nested clone — and a case-insensitive filesystem opens .SHHH/config.toml
// as the same file. Following links is the caller's: this answers for the
// spelling it is given.
//
// It is the reading behind the rule that a model's write to one of these
// files is always put to the person: the answer that lets them load was
// given about what they said, and a session that could rewrite them could
// widen its own allowlist or add a hook the next session runs.
// See docs/capabilities/approvals-and-safety.md#a-write-to-what-trust-covers-is-always-asked.
func GatedKind(path string) (Kind, bool) {
	parts := splitSlash(path)
	for _, res := range resources {
		for _, rel := range res.Paths {
			want := splitSlash(rel)
			for i := 0; i+len(want) <= len(parts); i++ {
				if componentsFold(parts[i:i+len(want)], want) {
					return res.Kind, true
				}
			}
		}
	}
	return "", false
}

func splitSlash(p string) []string {
	return strings.FieldsFunc(filepath.ToSlash(p), func(r rune) bool { return r == '/' })
}

func componentsFold(a, b []string) bool {
	for i := range b {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}
