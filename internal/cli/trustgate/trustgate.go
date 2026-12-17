// Package trustgate is what stands between the trust review and the record:
// whether a start shows the review, the check an accept has to pass before
// anything is written, and the sentences each refusal is said in
// (docs/capabilities/approvals-and-safety.md#the-review-before-the-session).
//
// An accept is an answer about what the person was shown. So it is taken only
// where the tree still reads as the review read it, every file the review
// listed still holds the bytes it showed, and the review showed everything:
// otherwise the accept would be an answer about files nobody saw.
package trustgate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/rfizzle/shhh/internal/storage"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/trustreview"
)

// Waiting reports whether a checkout has something for the review to show:
// a held one, or one nobody trusted that declares anything. A trusted,
// unchanged checkout and one that declares nothing have nothing to review.
func Waiting(t trust.Trust) bool {
	return t.Root != "" && (t.Held() || (!t.Granted && len(t.Present) > 0))
}

// AtRoot reports whether dir is the checkout's root. A session opened below
// it reads skills from directories trust does not cover, so the review, which
// shows only what trust covers, is not offered there.
func AtRoot(t trust.Trust, dir string) bool {
	wd, err := filepath.Abs(dir)
	return err == nil && filepath.Clean(wd) == filepath.Clean(t.Root)
}

// Store is what the review reads and writes of the local store.
type Store interface {
	DeclinedTrust(root string) (fingerprint string, ok bool)
	DeclineTrust(root, fingerprint string) error
	TrustedFiles(root string) (map[string]storage.TrustedFile, error)
	Close() error
}

// Door is what the review needs from whoever shows it: the store, the
// reading's builder, the screen's host and the recording of an accept.
type Door struct {
	Open   func() (Store, error)
	Build  func(string, trust.Trust, map[string]trustreview.Before) trustreview.Reading
	Show   func(*trustreview.Screen) (trustreview.Answer, error)
	Accept func(trustreview.Reading) error
	// Servers is the language servers an accept would let start, which the
	// review says in a sentence. The review package does not look for them.
	Servers []string
}

// Review shows the review of t and acts on the answer: an accept records the
// reading shown, if it still stands (Accept is held to Verify by its caller),
// and a skip remembers the decline for exactly these files, which a start
// honours and `shhh trust` does not. done reports an accept recorded; err is
// what stopped the review or refused the accept, and never leaves anything
// recorded. The store is closed before the screen is up: a session opens its
// own once the review is answered.
func (d Door) Review(t trust.Trust, honourDecline bool) (done bool, err error) {
	db, err := d.Open()
	if err != nil {
		return false, NotRun(err)
	}
	if fp, ok := db.DeclinedTrust(t.Root); honourDecline && ok && fp == t.Fingerprint {
		return false, db.Close()
	}
	kept, _ := db.TrustedFiles(t.Root)
	_ = db.Close()
	reading, err := Reading(d.Build, t, kept)
	reading.Servers = d.Servers
	if err == nil {
		var answer trustreview.Answer
		answer, err = d.Show(trustreview.New(reading))
		if err == nil {
			return d.Answered(reading, answer)
		}
	}
	return false, NotRun(err)
}

// Answered acts on one answer to reading: an accept goes to Accept, a skip
// remembers the decline, and anything else records nothing. It is the one
// place an answer becomes a write, for the door and for a running session.
func (d Door) Answered(reading trustreview.Reading, answer trustreview.Answer) (done bool, err error) {
	switch answer {
	case trustreview.Accept:
		err = d.Accept(reading)
		return err == nil, NotRun(err)
	case trustreview.Skip:
		err = d.decline(reading)
	}
	return false, NotRun(err)
}

// Pane is the review of t built fresh for a running session to show in a
// pane of its own, with the answer to carry out when the pane is answered:
// the same Answered the door uses, so an accept passes the same check and
// goes through the same recording. A decline already remembered is not
// honoured: the person asked to see it.
func (d Door) Pane(t trust.Trust) (*trustreview.Screen, func(trustreview.Answer) (bool, error), error) {
	db, err := d.Open()
	if err != nil {
		return nil, nil, NotRun(err)
	}
	kept, _ := db.TrustedFiles(t.Root)
	_ = db.Close()
	reading, err := Reading(d.Build, t, kept)
	if err != nil {
		return nil, nil, NotRun(err)
	}
	reading.Servers = d.Servers
	return trustreview.New(reading), func(a trustreview.Answer) (bool, error) { return d.Answered(reading, a) }, nil
}

// decline remembers that the person carried on without the checkout as the
// review read it; a change to any of its files is a new question.
func (d Door) decline(r trustreview.Reading) error {
	db, err := d.Open()
	if err != nil {
		return err
	}
	defer db.Close()
	return db.DeclineTrust(r.Root, r.Fingerprint)
}

// The refusals and notices the review can end in. Each says what happened
// and what to do, and Said is the same answer in the few words the start
// screen's trust row has room for.
var (
	// ErrNotAllShown is a reading that listed less than the checkout holds.
	ErrNotAllShown = errors.New("the review could not show everything this checkout declares, so it was not accepted from the review: " +
		"look at the checkout yourself, then run `shhh trust --yes` in your own terminal if you still want it")
	// ErrMoved is a tree that no longer reads as it did on the screen.
	ErrMoved = errors.New("the checkout changed while you were reading, so nothing was recorded; the review shows it as it is now at the next start")
	// ErrNotAtRoot is a start below the checkout's root.
	ErrNotAtRoot = errors.New("this checkout's review runs from its root")
	// ErrNotRun is a review that could not be shown or answered.
	ErrNotRun = errors.New("the review did not run, so nothing was recorded")
)

// Restart is what a session returns when it ended on the person's restart key
// after an accept: it carries the slot the conversation was saved in ("" when
// there was nothing to save). It is a return value and never a command or a
// setting, so only a session that took the key can produce one.
type Restart struct{ Slot string }

func (Restart) Error() string { return "the session was restarted on the person's key" }

// NotAtRoot is ErrNotAtRoot naming the root.
func NotAtRoot(root string) error {
	return fmt.Errorf("%w, %s: start shhh there to see what it declares, or run `shhh trust --yes` there to accept it as it stands", ErrNotAtRoot, root)
}

// NotRun is ErrNotRun with why, or nil where nothing went wrong.
func NotRun(err error) error {
	if err == nil || errors.Is(err, ErrMoved) || errors.Is(err, ErrNotAllShown) {
		return err
	}
	return fmt.Errorf("%w: %w; `shhh trust --yes` accepts the checkout as it stands without it", ErrNotRun, err)
}

// Said is err in the start screen's words: what became of the review, and
// why or what to do.
func Said(err error) (value, detail string) {
	switch {
	case errors.Is(err, ErrMoved):
		return "not accepted", "the checkout changed while you were reading"
	case errors.Is(err, ErrNotAllShown):
		return "not accepted", "it could not all be shown · look, then shhh trust --yes"
	case errors.Is(err, ErrNotAtRoot):
		return "not shown here", "it runs from the checkout's root"
	}
	return "did not run", "shhh trust --yes accepts without it"
}

// The smallest terminal the review is drawn in: under it the counts and the
// keys would crowd out the files.
const minWidth, minHeight = 60, 16

// Fits is the size of the terminal at fd, refusing one the review will not
// draw in.
func Fits(fd uintptr) (width, height int, err error) {
	if width, height, err = term.GetSize(fd); err != nil {
		return width, height, err
	}
	return width, height, fitsIn(width, height)
}

func fitsIn(width, height int) error {
	if width < minWidth || height < minHeight {
		return errors.New("the terminal is smaller than " + strconv.Itoa(minWidth) + "×" + strconv.Itoa(minHeight) +
			"; `shhh trust` shows the review in a larger one")
	}
	return nil
}

// Reading builds the review's reading with build, against the stored copy of
// what was last accepted. A reading that cannot be built is an error, never a
// crash.
func Reading(build func(string, trust.Trust, map[string]trustreview.Before) trustreview.Reading,
	t trust.Trust, kept map[string]storage.TrustedFile) (r trustreview.Reading, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("the reading could not be built: %v", p)
		}
	}()
	before := make(map[string]trustreview.Before, len(kept))
	for rel, f := range kept {
		before[rel] = trustreview.Before{Digest: f.Digest, Content: f.Content}
	}
	return build(t.Root, t, before), nil
}

// Counts is what an accept without the review took, one line a kind with
// its count, from the files it covered.
func Counts(files []storage.TrustedFile) []string {
	counts := map[trust.Kind]int{}
	for _, f := range files {
		if kind, ok := trust.GatedKind(f.Path); ok {
			counts[kind]++
		}
	}
	var out []string
	for _, kind := range trustreview.Order {
		switch n := counts[kind]; n {
		case 0:
		case 1:
			out = append(out, string(kind)+" · 1 file")
		default:
			out = append(out, string(kind)+" · "+strconv.Itoa(n)+" files")
		}
	}
	return out
}

// Verify is the check an accept has to pass, against now, the trust reading
// taken after the accept key. It refuses unless the review listed every file
// it counted, now fingerprints as the reading did, and every file the review
// listed still holds the bytes it showed, read again here; a listed file the
// review did not read in full refuses rather than passing on the
// fingerprint alone.
func Verify(r trustreview.Reading, now trust.Trust) error {
	if r.Capped {
		return ErrNotAllShown
	}
	for _, g := range r.Groups {
		if g.Capped || g.More > 0 {
			return ErrNotAllShown
		}
	}
	if r.Root == "" || now.Root != r.Root || now.Fingerprint != r.Fingerprint {
		return ErrMoved
	}
	for _, g := range r.Groups {
		for _, f := range g.Files {
			if err := stillShown(r, f); err != nil {
				return err
			}
		}
	}
	return nil
}

// stillShown is one listed file as it stands now against what was shown.
// A removed file is held by the fingerprint: it is still gone or the
// fingerprint moved.
func stillShown(r trustreview.Reading, f trustreview.File) error {
	if f.Mark == trustreview.MarkRemoved {
		return nil
	}
	path := filepath.Join(r.Root, filepath.FromSlash(f.Rel))
	if f.Link != "" {
		target, err := os.Readlink(path)
		if err != nil || target != r.Links[f.Rel] {
			return ErrMoved
		}
		return nil
	}
	shown, ok := r.Shown[f.Rel]
	if !ok {
		return ErrNotAllShown
	}
	// Only a regular file no larger than the review reads is opened, so a
	// pipe swapped in since is refused rather than waited on; a file read
	// past that bound digests to something else and refuses below.
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxRead {
		return ErrMoved
	}
	fh, err := os.Open(path)
	if err != nil {
		return ErrMoved
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, maxRead+1))
	if err != nil || trust.ContentDigest(path, data) != shown {
		return ErrMoved
	}
	return nil
}

// maxRead is the review's own bound on a file it reads: a file it showed is
// no larger, so a longer one now is a file that moved.
const maxRead = 1 << 20

// settle is how long after the review is first drawn no key reaches it. Keys
// typed before shhh drew anything were typed at a prompt the person expected,
// and are not an answer to a screen they had not seen.
const settle = 300 * time.Millisecond

// Settled is the review as the take-over host shows it: the same screen,
// taking no key until it has been drawn and has settled. The host passes it
// key presses and nothing else, so a paste or a mouse event never reaches it.
type Settled struct {
	*trustreview.Screen
	shown time.Time
	clock func() time.Time
}

// Settle wraps s.
func Settle(s *trustreview.Screen) *Settled { return &Settled{Screen: s, clock: time.Now} }

// Update passes the screen a key once it has been drawn and has settled.
func (s *Settled) Update(msg tea.KeyPressMsg) (bool, trustreview.Answer) {
	if s.shown.IsZero() || s.clock().Sub(s.shown) < settle {
		return false, trustreview.Back
	}
	return s.Screen.Update(msg)
}

// View draws the screen, noting when it was first drawn.
func (s *Settled) View(width int) string {
	if s.shown.IsZero() {
		s.shown = s.clock()
	}
	return s.Screen.View(width)
}
