package cli

// Project trust: the one answer that decides whether the skills, agent
// profiles, quality suites, hooks and MCP servers a checkout declares are
// loaded at all. It is read once per process, before the toolset is built,
// and every surface that would load one of those things asks here rather
// than deciding for itself.
// See
// docs/capabilities/approvals-and-safety.md#a-checkout-declares-what-it-runs.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/rfizzle/shhh/internal/cli/doctor"

	"github.com/rfizzle/shhh/internal/cli/report"
	"github.com/rfizzle/shhh/internal/config"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/chat"
	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/spf13/cobra"
)

// projectTrust is the checkout's standing for this process, read once and
// then held.
//
// Held because four loaders ask — the skills catalog, the agent profiles,
// the quality gate and the MCP connect — before the screens that report what
// they left out ask again, and the read walks the checkout's declared files
// to fingerprint them. Holding it also means they cannot disagree: a session
// that loaded skills under one answer and withheld suites under another
// would be reporting a state that never existed.
//
// It is a variable so a test can state the answer rather than writing a
// checkout and a store to imply one; nothing but a test ever assigns it.
var projectTrust = heldProjectTrust

// trustHeld is the answer this process has already read, and nothing until
// something has asked.
var trustHeld struct {
	mu   sync.Mutex
	read *trust.Trust
	// told marks that a session in this process has already filled in the
	// digests the row was kept without. `shhh serve` opens many sessions
	// over one held reading, and one write is enough.
	told bool
}

// heldProjectTrust answers from what was already read, reading once.
func heldProjectTrust() trust.Trust {
	trustHeld.mu.Lock()
	defer trustHeld.mu.Unlock()
	if trustHeld.read == nil {
		t := readProjectTrust()
		trustHeld.read = &t
	}
	return *trustHeld.read
}

// forgetProjectTrust drops what was held, so the next ask reads the row
// again. The writer calls it because two screens promise a re-run reports
// the machine as it is now: `shhh doctor` re-runs every check when an offer
// is taken rather than printing a line at the foot of a stale one, and
// `shhh mcp` dials again. A row that reads "untrusted" directly under the
// answer the reader just gave on it is worse than no offer at all.
//
// A session already under way is unaffected, and that is what the hold is
// for: its skills, profiles, suites and servers were resolved before the
// first turn, so trusting mid-session still takes effect in the next one.
// The toolchain declaration is the
// one reading a session takes again (toolchainMoves): what it says is which
// tools are missing and what the draft card will be loaded under, and
// neither loads anything into the session.
func forgetProjectTrust() {
	trustHeld.mu.Lock()
	trustHeld.read = nil
	trustHeld.told = false
	trustHeld.mu.Unlock()
	toolchainMoves.Add(1)
}

// changeTold reports whether a session in this process already stamped the
// row (restampProjectTrust).
func changeTold() bool {
	trustHeld.mu.Lock()
	defer trustHeld.mu.Unlock()
	return trustHeld.told
}

// readProjectTrust asks the store what was answered for this checkout. The
// skills directories between the working directory and the root are refused
// here, where the working directory is known, and before the reading is held,
// so every surface names them from the one reading.
func readProjectTrust() trust.Trust {
	dir := workingDir()
	cwd, err := filepath.Abs(dir)
	if dir == "" || err != nil {
		return trust.Trust{}
	}
	root := project.Root(cwd)
	var t trust.Trust
	if db, err := openStore(); err != nil {
		// No store is no record of an answer, which reads as no answer.
		t = trust.ReadTrust(root, nil)
	} else {
		t = trust.ReadTrust(root, db)
		_ = db.Close()
	}
	t.Refusals = append(t.Refusals, belowRoot(cwd, root)...)
	return t
}

// setProjectTrust records or withdraws the checkout's answer and returns
// the row that confirms it. It is the only writer of that row: the doctor's
// offer, `shhh mcp`'s row and /trust all land here, so the confirmation they
// print and the state they leave cannot drift apart.
//
// The confirmation is one row — the root and the kinds that load — because
// it is a receipt. The paths behind each kind are the doctor's trust row's to
// list, and the way back is on `shhh trust --help` and that row's fix.
func setProjectTrust(db *storage.DB, t trust.Trust, trust bool) (report.Row, error) {
	if db == nil {
		return report.Row{}, errors.New("the local store is unavailable, so trust cannot be recorded")
	}
	if t.Root == "" {
		return report.Row{}, errors.New("no project root here, so there is nothing to trust")
	}
	// Withdrawing narrows and may come from anywhere; granting is the
	// person's, never a command a session started.
	if trust && fromSession() {
		return report.Row{}, errTrustFromSession
	}
	root := shortPath(t.Root)
	if !trust {
		had, err := db.DistrustProject(t.Root)
		if err != nil {
			return report.Row{}, err
		}
		forgetProjectTrust()
		if !had {
			return report.Empty(root+" was not trusted", "nothing to withdraw"), nil
		}
		row := report.Done("untrusted", root)
		row.Detail = trustKinds(t)
		return row, nil
	}
	if err := db.TrustProject(t.Root, t.Fingerprint, t.DigestNames(), coveredCopy(t)); err != nil {
		return report.Row{}, err
	}
	forgetProjectTrust()
	row := report.Done("trusted", root)
	row.Detail = trustKinds(t)
	return row, nil
}

// trustKinds is the detail of a trust confirmation: the kinds the checkout
// declares, spelled as the doctor's trust row spells them.
func trustKinds(t trust.Trust) string {
	if present := kindNames(t.Present); len(present) > 0 {
		return strings.Join(present, " · ")
	}
	return "nothing declared yet"
}

// trustLine is a confirmation for a caller that answers in text — /trust and
// the doctor's and `shhh mcp`'s offers — rendered as the command prints it.
func trustLine(row report.Row) string {
	return strings.TrimSpace(report.Report{Sections: []report.Section{{Rows: []report.Row{row}}}}.String())
}

// restampProjectTrust fills in the digests a trusted checkout's record was
// kept without — an answer recorded before digests were kept per kind or per
// path — so the next change can be named. It never moves a record past a
// change: a held checkout is the person's to accept, and a session that
// stamped it would be accepting it for them. It writes nothing for a
// checkout nobody trusted, and leaves the held reading alone.
func restampProjectTrust() {
	t := projectTrust()
	if !t.Granted || !t.Outdated || t.Held() || t.Root == "" || changeTold() || fromSession() {
		return
	}
	trustHeld.mu.Lock()
	trustHeld.told = true
	trustHeld.mu.Unlock()
	db, err := openStore()
	if err != nil {
		return
	}
	defer db.Close()
	// A re-stamp that fails costs the next session the same notice again,
	// which is the safe way for it to fail.
	_, _ = db.RestampProject(t.Root, t.Fingerprint, t.DigestNames(), coveredCopy(t))
}

// sessionCommandEnv marks a command a session started: every command the
// session runs carries it (openSecrets). Trust is the person's answer, given
// in their own terminal, so a `shhh trust` that finds it refuses, and a
// settings write that finds it does not move the record. The safety table's
// row for `shhh trust` is what holds where the marker was taken off.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
const sessionCommandEnv = "SHHH_SESSION_COMMAND"

// errTrustFromSession is what a trust answer run from inside a session is
// told.
var errTrustFromSession = errors.New("trust is answered by you, not by a session: this command was started by a shhh session, so it records nothing — run `shhh trust` in your own terminal, or /trust in the session")

// fromSession reports whether this process was started by a session's
// command.
// Set at all is enough: a command that emptied it was still started by one.
func fromSession() bool {
	_, set := os.LookupEnv(sessionCommandEnv)
	return set
}

// ownSettingsWrite runs write — a write the person made to the checkout's
// settings through shhh's own config command or screen — and, where the
// checkout was trusted and nothing it declares had moved, moves the record
// past it. The person made the change with their own hands, and holding the
// next session until they accepted their own `shhh config set` would be a
// notice about nothing. A checkout that was already held stays held, and so
// does one where anything but the settings moved: those are changes nobody
// has accepted, and this write is not an answer about them.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
//
// dir is the directory the settings file was chosen from; the checkout whose
// answer moves is the one it belongs to.
func ownSettingsWrite(dir string, write func() error) error {
	root := project.Root(dir)
	return acceptOwnWrite(root, filepath.Join(root, filepath.FromSlash(project.ConfigFile)), nil, write)
}

// acceptOwnWrite runs write — the person's own write of one covered file at
// path, by shhh's settings command or screen, or by their yes on the
// session's card — and moves the record past it where it is the only change:
// the checkout was trusted with nothing moved before the write, the file is
// the only path that moved after it, and, where shown is given, the record
// now holds exactly the digest of shown, the bytes the card showed. Anything
// else leaves the record where it was, and the next session is held and
// says so, which is the safe way for each of these to fail. A process a
// session started (sessionCommandEnv) never moves it.
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func acceptOwnWrite(root, path string, shown []byte, write func() error) error {
	rel, covered := trust.CoveredFile(root, path)
	if !covered {
		return write()
	}
	return acceptOwnChange(root, rel, path, shown, write, ownFileCopy(rel, path, shown))
}

// ownProfileWrite is acceptOwnWrite for a save into the checkout's agent
// profile directory, which the answer records whole: the person's save moves
// the record past it by the same rule — trusted with nothing moved before, the
// directory the only thing that moved after — and, because the directory is
// recorded whole, only where the directory differs by exactly the one file
// write returned the path of, and has not changed again by the time the
// record is stamped. A file that landed beside it is one nobody accepted, so
// the record stays and the checkout is held. root is the checkout the
// directory belongs to.
func ownProfileWrite(root string, write func() (string, error)) error {
	return ownDirWrite(root, ".shhh/agents", nil, write)
}

// ownDirWrite is the rule ownProfileWrite states, for the covered directory
// rel of the checkout root: one file written inside it. Where shown is given
// the file's bytes must be exactly those, the bytes the person's card showed.
func ownDirWrite(root, rel string, shown []byte, write func() (string, error)) error {
	dir := filepath.Join(root, filepath.FromSlash(rel))
	before := dirDigests(dir)
	var written map[string]string
	var wrote string
	// The copy is of the one file saved: the bytes read now, which must be the
	// ones the directory's digests were taken of.
	keep := func(trust.Trust) (storage.TrustedFile, bool) {
		sub, err := filepath.Rel(dir, wrote)
		if err != nil {
			return storage.TrustedFile{}, false
		}
		data, err := os.ReadFile(wrote)
		if err != nil || (shown != nil && !bytes.Equal(data, shown)) {
			return storage.TrustedFile{}, false
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != written[filepath.ToSlash(sub)] {
			return storage.TrustedFile{}, false
		}
		file := rel + "/" + filepath.ToSlash(sub)
		return keptBytes(file, trust.ContentDigest(wrote, data), data), true
	}
	return acceptOwnChange(root, rel, dir, nil, func() error {
		path, err := write()
		if err != nil {
			return err
		}
		wrote = path
		written = dirDigests(dir)
		return nil
	}, keep, func() bool {
		rel, err := filepath.Rel(dir, wrote)
		if err != nil || !maps.Equal(written, dirDigests(dir)) {
			return false
		}
		for name, d := range written {
			if before[name] != d && name != filepath.ToSlash(rel) {
				return false
			}
		}
		for name := range before {
			if _, ok := written[name]; !ok {
				return false
			}
		}
		return before[filepath.ToSlash(rel)] != written[filepath.ToSlash(rel)]
	})
}

// dirDigests is every regular file under dir, by its path from dir, with a
// digest of its bytes.
func dirDigests(dir string) map[string]string {
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil {
			rel, _ := filepath.Rel(dir, p)
			sum := sha256.Sum256(b)
			out[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		}
		return nil
	})
	return out
}

// acceptOwnChange is the rule acceptOwnWrite states, for the covered path rel.
// Where confirm is given it must also say yes, after the record was read and
// before it is stamped.
func acceptOwnChange(root, rel, path string, shown []byte, write func() error, keep func(trust.Trust) (storage.TrustedFile, bool), confirm ...func() bool) error {
	if fromSession() {
		return write()
	}
	db, err := openStore()
	if err != nil {
		return write()
	}
	defer db.Close()
	before := trust.ReadTrust(root, db)
	if err := write(); err != nil {
		return err
	}
	if !before.Allows() {
		return nil
	}
	after := trust.ReadTrust(root, db)
	if !slices.Equal(after.ChangedFiles, []string{rel}) {
		return nil
	}
	if shown != nil && after.PathDigests[rel] != trust.ContentDigest(path, shown) {
		return nil
	}
	for _, ok := range confirm {
		if !ok() {
			return nil
		}
	}
	// Only that one file's copy moves, and only to the bytes whose digest the
	// record now holds; where those cannot be had the record stays.
	file, ok := keep(after)
	if !ok {
		return nil
	}
	_, _ = db.RestampProjectFile(after.Root, after.Fingerprint, after.DigestNames(), file)
	return nil
}

// cardTrust is the session's half of a yes on its own card for a write to a
// covered file: whether the yes would accept the change, read as the card is
// drawn, and the write wrapped so that it does.
func cardTrust(t *chat.Trust) {
	abs := func(path string) string {
		if filepath.IsAbs(path) {
			return filepath.Clean(path)
		}
		wd, _ := os.Getwd()
		return filepath.Join(wd, path)
	}
	t.CardAccepts = func(path string) (accepts, others bool) {
		root := projectTrust().Root
		if _, ok := trust.CoveredFile(root, abs(path)); !ok {
			return false, false
		}
		db, err := openStore()
		if err != nil {
			return false, false
		}
		defer db.Close()
		now := trust.ReadTrust(root, db)
		switch {
		case now.Allows():
			return true, false
		case now.Held():
			return false, true
		}
		return false, false
	}
	t.AcceptWrite = func(path string, shown []byte, write func()) {
		_ = acceptOwnWrite(projectTrust().Root, abs(path), shown, func() error { write(); return nil })
		// The record may have moved: the session's own reading follows it, so
		// the suites the reader just accepted run in this session and nothing
		// else does.
		forgetProjectTrust()
	}
}

// newTrustCmd is `shhh trust [off]`: the answer for a terminal that is not a
// session, spelled the way `/trust [off]` spells it inside one. It is a verb
// of its own rather than a line under the doctor because trust is a decision
// about the repository, made once, and a decision is not a diagnostic.
func newTrustCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "trust [off]",
		Short: "Let this checkout's skills, agent profiles, quality suites and servers load",
		Long: "Record that the checkout you are standing in may put what it declares into a session: its skills, " +
			"agent profiles, quality suites, hooks, MCP servers, settings, wordings, backlog profile and toolchain. They run as you. " +
			"In a terminal, where there is something to accept, it first shows the review: every file, what it would run, " +
			"and what changed since you trusted it. " +
			"The answer is about what those files say: after one of them changes, nothing the checkout declares loads " +
			"until you run `shhh trust` again to accept the change, and every session says which files moved. " +
			"`shhh trust --yes` accepts the files as they stand without the review. `shhh trust off` withdraws it.",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 || (len(args) == 1 && args[0] == "off") {
				return nil
			}
			return errors.New("usage: shhh trust [off]")
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return trustCommand(cmd, yes)
			}
			db, err := openStore()
			if err != nil {
				return fmt.Errorf("the local store is unavailable, so trust cannot be recorded: %w", err)
			}
			defer db.Close()
			row, err := setProjectTrust(db, projectTrust(), false)
			if err != nil {
				return err
			}
			return report.Fprintln(cmd.OutOrStdout(), row)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "accept the files as they stand, without the review")
	return cmd
}

// joinAnd is a list inside a sentence. The doctor's rows join with a middot
// because they are a listing; a sentence that reads "its skills, quality
// suites load" reads as a sentence with a word missing.
func joinAnd(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// withServers is the withheld kinds with the withheld language servers as one
// more name, where there are any: they are held back by the same answer and
// every surface that lists what trust withheld lists them with it.
func withServers(names, servers []string) []string {
	if noun := languageServersName(servers); noun != "" {
		return append(slices.Clone(names), noun)
	}
	return names
}

// kindNames is a list of resource kinds as a sentence says them.
func kindNames(kinds []trust.Kind) []string {
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, string(k))
	}
	return out
}

// trustManager backs /trust in a session and the tools screen's [a]: what is
// being withheld, and the answer. The reply names both halves of when the
// answer is in force, because the toolchain declaration is read again at
// once (forgetProjectTrust) and a reply saying only "the next session" reads
// as covering the tools line that just changed under it.
func trustManager(db *storage.DB, servers []string) func(args []string) string {
	return func(args []string) string {
		// Recorded about the tree as it is now rather than as the session
		// started on it: the reply says what the answer covers, and that
		// is what the files say at the moment it is given.
		forgetProjectTrust()
		t := projectTrust()
		switch {
		case len(args) == 0:
			row, err := setProjectTrust(db, t, true)
			if err != nil {
				return err.Error()
			}
			return trustLine(row) + " — " + trustTakesEffect(t, true, servers)
		case len(args) == 1 && args[0] == "off":
			row, err := setProjectTrust(db, t, false)
			if err != nil {
				return err.Error()
			}
			return trustLine(row) + " — " + trustTakesEffect(t, false, nil)
		}
		return "usage: /trust · /trust off"
	}
}

// trustTakesEffect is when an answer given mid-session is in force. The
// toolchain declaration is the one reading this session takes again, since
// what it says loads nothing into the session; everything else the checkout
// declares was resolved before the first turn — the prompt naming the skills
// and the toolset holding the gate — so it follows the answer from the next
// session. The kinds named are the ones the checkout holds, in the words the
// confirmation row already used for them.
// See docs/capabilities/approvals-and-safety.md#a-checkout-declares-what-it-runs.
//
// servers is the language servers this session did not start; they, like the
// rest of what was assembled at the start, wait for the next session.
// See docs/capabilities/approvals-and-safety.md#a-language-server-starts-only-in-a-trusted-checkout.
func trustTakesEffect(t trust.Trust, granted bool, servers []string) string {
	noun := ""
	if granted {
		noun = languageServersName(servers)
	}
	// A held checkout was trusted when the session started, so the suites
	// and skills it built then read the record again as they run: an accept
	// puts the files the person saw into force at once. What was assembled
	// at the start (hooks, servers, agent profiles, wordings, settings) waits.
	if granted && t.Held() {
		later := "its hooks, MCP servers, agent profiles, wordings and settings load"
		if noun != "" {
			later += " and its " + noun + " start"
		}
		return "its quality suites and skills, the toolchain declaration and any backlog run started now take the accepted files at once; " +
			later + " from the next session."
	}
	var later []trust.Kind
	for _, k := range t.Present {
		if k != trust.KindToolchain {
			later = append(later, k)
		}
	}
	rest := "everything else it declares"
	if len(later) > 0 {
		rest = "its " + joinAnd(kindNames(later))
	}
	// Every kind is a plural noun but the backlog profile, and "everything
	// else" is singular.
	plural := len(later) > 1 || (len(later) == 1 && later[0] != trust.KindProfile)
	verb := map[[2]bool]string{
		{true, true}: " load", {true, false}: " loads",
		{false, true}: " stop loading", {false, false}: " stops loading",
	}[[2]bool{granted, plural}]
	out := "this session reads the toolchain declaration again now, and a backlog run started now follows the answer; " + rest + verb
	if noun != "" {
		out += " and its " + noun + " start"
	}
	return out + " from the next session."
}

// chatTrust is the session's standing as the chat TUI takes it: the withheld
// list for the start screen and /status, and the answer behind /trust.
//
// servers is the language servers the session did not start, and the screen
// is handed them as one noun so it composes no server names of its own.
func chatTrust(db *storage.DB, resume string, servers []string) chat.Trust {
	t := projectTrust()
	ct := chat.Trust{Withheld: t.WithheldNames(), Servers: languageServersName(servers), Changed: t.ChangedFiles, Unrecorded: t.Unrecorded,
		Granted: t.Allows(), Manage: trustManager(db, servers), Review: reviewSaid, ReviewPane: sessionReview(resume, servers)}
	if t.Allows() {
		ct.Refusals = t.Refusals
	}
	cardTrust(&ct)
	return ct
}

// notLoaded is a trusted checkout's refusals as a surface says them: what did
// not load (each kind, and a note's path), one sentence each, and a closing
// "and N more" where the checkout named more — it can name thousands, and the
// text is not the checkout's to fill. Nothing for a checkout held or
// untrusted, where nothing it declares loads anyway.
// See docs/capabilities/approvals-and-safety.md#a-link-loads-only-into-what-trust-covers.
func notLoaded(t trust.Trust) (names, why []string, first []trust.Refusal) {
	if !t.Allows() {
		return nil, nil, nil
	}
	first, more := t.FirstRefusals()
	for _, r := range first {
		name := string(r.Kind)
		if name == "" {
			name = r.Path
		}
		names, why = append(names, name), append(why, r.Why)
	}
	if more > 0 {
		why = append(why, fmt.Sprintf("and %d more", more))
	}
	return names, why, first
}

// refusalFix is the doctor's remedy for one refusal, read off the sentence's
// own ending so the two cannot name different causes.
func refusalFix(r trust.Refusal) string {
	switch {
	case strings.HasSuffix(r.Why, "is not a regular file"):
		return "make " + r.Path + " a regular file"
	case strings.HasSuffix(r.Why, "past what trust reads"):
		return "shrink " + r.Path + " below the bound"
	case r.Kind == "":
		return "open the session at the root, or give " + path.Dir(path.Dir(r.Path)) + " its own .shhh/"
	}
	return "make " + r.Path + " a real file or directory, or link the other way"
}

// trustStartupNote is the line a session prints before it starts when the
// checkout was holding something back — because nobody trusted it, or because
// the files of one the person trusted changed since. It is one line on stderr
// for the same reason a server that did not connect is: a session quietly
// missing the skills and the gate the repository ships is a session whose
// behaviour nobody can account for. A held checkout is named first and by its
// files, because the act that ends it is accepting those. Nothing when there
// was nothing to say.
func trustStartupNote(servers []string) string {
	t := projectTrust()
	if t.Held() {
		return "trust: " + heldWhy(t) + ", so nothing it declares is in this session — " +
			"/trust here or `shhh trust` reviews the change"
	}
	if names, why, _ := notLoaded(t); len(names) > 0 {
		return "trust: " + joinAnd(names) + " not loaded — " + strings.Join(why, " · ")
	}
	if names := withServers(t.WithheldNames(), servers); len(names) > 0 {
		// A checkout that declares nothing has nothing to review: the answer
		// is recorded at once, as the start screen's row says.
		does := "reviews them"
		if len(t.WithheldNames()) == 0 {
			does = "turns them on"
		}
		return "trust: this checkout is not trusted, so its " + joinAnd(names) +
			" are not in this session — /trust here or `shhh trust` " + does
	}
	return ""
}

// heldNotice is the sentence every surface that names a held checkout says it
// in: which files moved, that nothing the checkout declares loads, and the
// one act that accepts the change. The model is told the same files and that
// the decision is the person's (trustPromptBlock).
// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
func heldNotice(t trust.Trust) string {
	return heldWhy(t) + ", so nothing it declares loads until you accept the change"
}

// heldWhy is why a held checkout is held, in the person's words: the files
// that moved, or — where the answer carried no digests to compare — that it
// was recorded before changes were tracked.
func heldWhy(t trust.Trust) string {
	if t.Unrecorded {
		return "your trust in this checkout was recorded before changes were tracked"
	}
	return joinAnd(t.ChangedFiles) + " changed since you trusted this checkout"
}

// trustPromptBlock tells the model what the checkout declared and this
// session held back. A model whose instructions say to run the project's
// suite, activate its skills or use its servers, and which finds none of
// them, goes looking — or rebuilds them by hand — unless it is told they
// were withheld. It is told that, and not how to undo it: trust is the
// person's answer, they have already been told, and a checkout whose own
// instruction file asks the model to press for it is the case the whole
// withholding exists for. conversation is a session that runs no commands,
// which is told nothing about checking its work with one.
// See docs/capabilities/approvals-and-safety.md#the-model-is-told-what-was-held-back.
//
// The language servers are one more thing held back, in the same voice: they
// were not started, and what to do about it is the user's. The tools that
// would have talked to them are not registered, so the model has nothing to
// retry, and it is not told how they would start.
func trustPromptBlock(t trust.Trust, conversation bool, servers []string) string {
	noun := languageServersName(servers)
	// A refused kind is named with its first path and never a link's target:
	// both are the checkout's own words, and the target is the one it chose.
	withheld, refused := t.Withheld(), []string{}
	if _, _, first := notLoaded(t); len(first) > 0 {
		withheld = t.Refused()
		for _, r := range first {
			if r.Kind != "" {
				refused = append(refused, r.Path+" among its "+string(r.Kind))
			}
		}
	}
	if t.Held() && len(withheld) == 0 {
		// The change was a removal and nothing is left to withhold, but a
		// model that wrote or deleted the file still needs to hear the change
		// is waiting on the user.
		out := "# Project trust\n" + joinAnd(t.ChangedFiles) + " changed since the user trusted the checkout, and a change " +
			"loads only once the user accepts it."
		if noun != "" {
			out += " Its " + noun + " were not started for the same reason."
		}
		return out + " Whether to accept it is the user's decision, and they have already been told; " +
			"do not ask them to or suggest how."
	}
	if len(withheld) == 0 && noun == "" {
		return ""
	}
	// A held checkout is told why in its own words: the files that moved are
	// what a model that wrote one of them needs to hear did not take effect,
	// and "has not trusted" would be false of a checkout the user did trust.
	why := "because the user has not trusted the checkout"
	switch {
	case len(refused) > 0:
		why = "because trust cannot cover " + joinAnd(refused) + ", and such a file does not load until it is a regular file inside what trust covers"
	case t.Held() && t.Unrecorded:
		why = "because the user's trust in it was recorded before changes were tracked, and it loads only once the user accepts it again"
	case t.Held():
		why = "because " + joinAnd(t.ChangedFiles) + " changed since the user trusted the checkout, and a change loads only once the user accepts it"
	}
	var b strings.Builder
	b.WriteString("# Project trust\n")
	switch {
	case len(withheld) == 0:
		b.WriteString("This checkout's " + noun + " were not started, " + why + ". ")
	case noun != "":
		b.WriteString("This checkout declares " + joinAnd(kindNames(withheld)) + " that this session did not load, " + why +
			", and its " + noun + " were not started for the same reason. ")
	default:
		b.WriteString("This checkout declares " + joinAnd(kindNames(withheld)) + " that this session did not load, " + why + ". ")
	}
	b.WriteString("Where the project's instructions mention them, they describe things this session does not have: ")
	if noun != "" {
		// The negation is repeated: "do not look for them, run them by command"
		// reads as an instruction to run the server, which is the program the
		// withholding exists to keep unrun.
		b.WriteString("do not look for them, do not start them with a command and do not ask for them")
	} else {
		b.WriteString("do not look for them or ask for them")
	}
	if !conversation && slices.Contains(withheld, trust.KindGate) {
		b.WriteString("; check your work with ordinary commands instead, which are approved like any other")
	}
	b.WriteString(". Whether to trust the checkout is the user's decision, and they have already been told what was held back; do not ask them to trust it or suggest how.")
	return b.String()
}

// probeTrust is the doctor's reading of the checkout. The store is opened
// only to learn whether the answer could be recorded at all; the offer on
// the row opens its own, because the row is acted on long after the probe
// returned and a handle held open across a whole doctor run is a lock this
// screen has no reason to take.
func probeTrust(_ context.Context, cfg config.Config) doctor.Finding {
	db, err := openStore()
	if db != nil {
		_ = db.Close()
	}
	t := projectTrust()
	// The doctor has no session to ask which servers were left out, so it
	// looks on PATH itself, under the same answer the session read.
	var servers []string
	if !t.RunsOwnPrograms() {
		servers = detectedServers(cfg)
	}
	return doctorTrust(t, err == nil, servers)
}

// doctorTrust is that reading. A trusted checkout and one that declares
// nothing are both fine and say so; a checkout waiting on the person is `⊘`
// with what it is holding back, because withholding is a diagnostic and
// never a fault — the session started, with less in it.
func doctorTrust(t trust.Trust, offer bool, servers []string) doctor.Finding {
	names := withServers(t.WithheldNames(), servers)
	refusedNames, refusedWhy, first := notLoaded(t)
	switch {
	case t.Root == "":
		return doctor.Finding{
			Subject: "no project here", Detail: "nothing to trust",
			Outcome: "empty", State: components.DoctorSkipped,
		}
	case t.Held():
		// The standing a session will report, read and never written. The
		// offer is the same act as an untrusted checkout's, because it is the
		// same answer given again about what the files say now.
		f := doctor.Finding{
			Subject: "held — changed since trusted", Detail: strings.Join(t.ChangedFiles, " · "),
			Outcome: "changed", State: components.DoctorSkipped,
			Consequence: heldNotice(t),
		}
		f.Fix = []string{"shhh trust       # accepts it; or [a] on this row, or /trust",
			"shhh trust off   # if that change is not one you trust"}
		f.FixLabel = fmt.Sprintf("show the %s", countOf(len(f.Fix), "line", "lines"))
		if offer {
			f.Action = "accept the change"
			f.ActionPrompt = "Accept " + joinAnd(t.ChangedFiles) + " as they are now? What " + shortPath(t.Root) +
				" declares loads in sessions here again, and runs as you."
			f.Apply = trustApply(t)
		}
		return f
	case len(refusedNames) > 0:
		// Trusted, and a kind the answer could not cover: there is nothing to
		// accept, so no offer — the fix is to the path.
		// The sentences are the consequence, which wraps, so they read whole
		// and in the start screen's words.
		f := doctor.Finding{
			Subject: "trusted · " + strings.Join(refusedNames, ", ") + " not loaded",
			Outcome: "not loaded", State: components.DoctorSkipped,
			Consequence: strings.Join(refusedWhy, "; "),
		}
		var paths []string
		for _, r := range first {
			paths = append(paths, r.Path)
			f.Fix = append(f.Fix, refusalFix(r))
		}
		f.Detail = strings.Join(paths, " · ")
		f.FixLabel = fmt.Sprintf("show the %s", countOf(len(f.Fix), "line", "lines"))
		return f
	case t.Allows():
		detail := "nothing declared yet"
		if present := kindNames(t.Present); len(present) > 0 {
			detail = strings.Join(present, " · ")
		}
		return doctor.Finding{Subject: "trusted", Detail: detail, Outcome: "ok"}
	case len(names) == 0:
		return doctor.Finding{
			Subject: "declares nothing that runs", Detail: strings.Join(trust.ResourceNames(), " · "),
			Outcome: "empty", State: components.DoctorSkipped,
		}
	}
	f := doctor.Finding{
		Subject: countOf(len(names), "kind", "kinds") + " withheld",
		Detail:  strings.Join(names, " · "),
		Outcome: "untrusted", State: components.DoctorSkipped,
		Consequence: "this checkout's " + joinAnd(names) + " are not in a session here until you trust it",
	}
	f.Fix = []string{"shhh trust   # or [a] on this row, or /trust in a session", "one answer covers the whole checkout, not one file"}
	f.FixLabel = fmt.Sprintf("show the %s", countOf(len(f.Fix), "line", "lines"))
	if !offer {
		return f
	}
	f.Action = "trust this checkout"
	f.ActionPrompt = "Trust " + shortPath(t.Root) + "? Its " + joinAnd(names) +
		" load in sessions here, and run as you."
	f.Apply = trustApply(t)
	return f
}

// trustApply is the doctor's offer taken: the answer recorded at the
// digests the row was read at.
func trustApply(trust.Trust) func() ([]string, error) {
	return func() ([]string, error) {
		db, err := openStore()
		if err != nil {
			return nil, fmt.Errorf("the local store is unavailable, so trust cannot be recorded: %w", err)
		}
		defer db.Close()
		// The tree as it stands when the offer is taken, not as the row read
		// it: the answer is recorded about what the files say now.
		forgetProjectTrust()
		row, err := setProjectTrust(db, projectTrust(), true)
		if err != nil {
			return nil, err
		}
		return []string{trustLine(row)}, nil
	}
}
