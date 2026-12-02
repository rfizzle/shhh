package changeset

// Undo. Taking a turn back is reading the store's before-content and
// putting it on disk — deliberately not a git operation, so it works in a
// directory that was never a repository and never touches the user's index
// or stash. Where the record holds both of a file's modes and they differ,
// the permissions come back too: that mode is the turn's own doing, and for
// a file the turn chmod'd and nothing else it is the whole of the change.
//
// Planning and applying are separate because the interesting part happens
// between them. The plan reads each file as it is now and compares it with
// what the turn left behind; a file that no longer matches has drifted, and
// the workspace holds something the record never saw. Nothing is overwritten
// on that basis alone: the plan says which files drifted, the user chooses,
// and Apply is told what they chose.
//
// Every restore produces its own Record, so the undo can be recorded as a
// changeset of its own — which is what makes an undo reviewable, and
// undoable.

import (
	"fmt"
	"os"
	"path/filepath"
)

// undoFileMode is what a restored file is created with when its record
// carries no mode of its own.
const undoFileMode os.FileMode = 0o644

// UndoFile is one file's part in an undo: the record that says what to put
// back, and the file as it is on disk right now.
type UndoFile struct {
	Record Record
	// Now is the file's current content; NowExists distinguishes an empty
	// file from a missing one, the same way the record does. NowMode is its
	// permission bits, so the reverse record carries what a second undo
	// would have to put back.
	Now       string
	NowExists bool
	NowMode   os.FileMode
	// Drifted says the workspace no longer holds what the turn left behind,
	// so restoring would discard a change the record never saw.
	Drifted bool
}

// Path is the file the record is about.
func (f UndoFile) Path() string { return f.Record.Path }

// Removes reports a file the undo deletes rather than rewrites — one the
// turn created, which has no before-content to put back.
func (f UndoFile) Removes() bool { return !f.Record.BeforeExists }

// UndoPlan is what undoing a turn would do to the workspace. It is a
// snapshot: the disk was read when the plan was built, so a plan held across
// a long confirmation describes the workspace as it was when it was offered.
type UndoPlan struct {
	Turn  int64
	Files []UndoFile
	// Kept are the records with no before side — what a command changed and
	// what a claim made the session's. They are in the turn, and nothing
	// can put them back: the content they replaced was never read. The plan
	// names them so the confirm can say so for exactly these paths, and
	// reads them against the disk the way it reads the rest, so a commit
	// built off the plan can tell which of them moved since.
	// See docs/capabilities/coding-agent.md#a-rewind-can-put-the-files-back.
	Kept []UndoFile
}

// PlanUndo builds the plan for turn t, restricted to paths when it is
// non-empty — the selection review stages — and covering every record
// otherwise. Records keep their turn order, so the plan reads in the order
// the turn wrote.
func PlanUndo(t Turn, paths []string) UndoPlan {
	want := make(map[string]bool, len(paths))
	for _, p := range paths {
		want[p] = true
	}
	plan := UndoPlan{Turn: t.N}
	for _, r := range t.Records {
		if len(want) > 0 && !want[r.Path] {
			continue
		}
		f := UndoFile{Record: r}
		if data, err := os.ReadFile(r.Path); err == nil {
			f.Now, f.NowExists = string(data), true
			if fi, err := os.Stat(r.Path); err == nil {
				f.NowMode = fi.Mode().Perm()
			}
		}
		f.Drifted = f.NowExists != r.AfterExists || f.Now != r.After
		// A record that changed the mode is the one case where the undo will
		// write permissions, so permissions are the one case where a mode
		// nobody here set counts as drift: without this a chmod somebody made
		// since would be silently reversed, which is exactly what the content
		// check exists to stop.
		if r.ModeChanged() && f.NowExists && f.NowMode != 0 && f.NowMode.Perm() != r.AfterMode.Perm() {
			f.Drifted = true
		}
		if r.BeforeUnknown() {
			plan.Kept = append(plan.Kept, f)
			continue
		}
		plan.Files = append(plan.Files, f)
	}
	return plan
}

// Empty reports a plan with nothing in it — nothing to put back and nothing
// to say it cannot.
func (p UndoPlan) Empty() bool { return len(p.Files) == 0 && len(p.Kept) == 0 }

// KeptPaths names the files the plan cannot put back, in turn order.
func (p UndoPlan) KeptPaths() []string {
	out := make([]string, 0, len(p.Kept))
	for _, f := range p.Kept {
		out = append(out, f.Path())
	}
	return out
}

// Drifted names the files that changed since the turn, in plan order.
func (p UndoPlan) Drifted() []string {
	var out []string
	for _, f := range p.Files {
		if f.Drifted {
			out = append(out, f.Path())
		}
	}
	return out
}

// Restores is how many files the undo would write back — content the turn
// replaced, plus files the turn deleted.
func (p UndoPlan) Restores() int {
	n := 0
	for _, f := range p.Files {
		if !f.Removes() {
			n++
		}
	}
	return n
}

// Removes is how many files the undo would delete: the ones the turn created.
func (p UndoPlan) Removes() int {
	n := 0
	for _, f := range p.Files {
		if f.Removes() {
			n++
		}
	}
	return n
}

// Touches is how many files the undo would actually act on. Without force a
// drifted file is left alone, so the count the confirm states is this one and
// not the file count.
func (p UndoPlan) Touches(force bool) int {
	if force {
		return len(p.Files)
	}
	return len(p.Files) - len(p.Drifted())
}

// UndoFailure is one file the undo could not restore, and why.
type UndoFailure struct {
	Path string
	Err  error
}

// UndoOutcome is what an undo actually did.
type UndoOutcome struct {
	// Records are the reverse edits, in the order they were applied — the
	// undo's own changeset.
	Records []Record
	// Skipped names the drifted files left exactly as they were.
	Skipped []string
	// Failed names the files whose restore errored. A failure stops that
	// file, not the undo: the rest of the turn still comes back.
	Failed []UndoFailure
}

// Apply restores the plan's files. A drifted file is skipped unless force
// says to overwrite it, which is the choice the confirm put to the user.
//
// The Records it returns describe the undo as an edit in its own right —
// from the file as it was found to the content the turn had replaced — so
// the caller can record them and the undo becomes reviewable like any turn.
func (p UndoPlan) Apply(force bool) UndoOutcome {
	var out UndoOutcome
	for _, f := range p.Files {
		if f.Drifted && !force {
			out.Skipped = append(out.Skipped, f.Path())
			continue
		}
		rec, err := f.restore()
		if err != nil {
			out.Failed = append(out.Failed, UndoFailure{Path: f.Path(), Err: err})
			continue
		}
		out.Records = append(out.Records, rec)
	}
	return out
}

// restore puts one file back and returns the record of having done so. The
// reverse record's before-side is the file as it was found, not what the turn
// wrote — with force that is the drifted content, which is exactly what a
// second undo would need to restore.
func (f UndoFile) restore() (Record, error) {
	r := f.Record
	rev := Record{
		Path:         r.Path,
		Before:       f.Now,
		After:        r.Before,
		BeforeExists: f.NowExists,
		BeforeMode:   f.NowMode,
		AfterExists:  r.BeforeExists,
		Agent:        MainAgent,
		Origin:       Approved,
		Track:        r.Track,
	}
	// The reverse record's after side is the mode this restore leaves on
	// disk, which is the mode found unless the restore is about to change
	// it. Without it a mode-only undo reads as a record with no change in
	// it at all, and the undo of the undo has nothing to put back.
	if f.NowExists {
		rev.AfterMode = f.NowMode
	}
	if !r.BeforeExists {
		// The turn created the file; taking the turn back removes it. A file
		// already gone is the state undo wanted, not an error.
		if err := os.Remove(r.Path); err != nil && !os.IsNotExist(err) {
			return Record{}, err
		}
		return rev, nil
	}
	// A file the turn wrote is not written back through a link that has
	// taken its name since: a forced restore would put the old content into
	// wherever the link now leads. An ordinary link the person owns, which
	// the file still matches the turn through, is restored as it always was;
	// the person's own saves, which nothing guarded, are too.
	if f.Drifted && r.Origin != ByPerson {
		if fi, err := os.Lstat(r.Path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return Record{}, fmt.Errorf("%s became a link since the turn wrote it, so it was not restored", r.Path)
		}
	}
	if dir := filepath.Dir(r.Path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return Record{}, err
		}
	}
	// The mode argument takes effect only where WriteFile creates the file,
	// so a file still on disk keeps the permissions it has: an undo restores
	// content and has no business reversing a chmod it never made — the
	// chmod the record itself holds being the exception below. A file the
	// turn deleted is created right here, and it is created with the mode
	// the record kept — so a script the turn removed comes back executable,
	// rather than needing a chmod the model has to be approved for.
	// See docs/capabilities/coding-agent.md#a-turn-ends-with-what-changed.
	//
	// Whether this write is the creation is asked of disk rather than of the
	// plan: a plan can sit through a long confirmation, and the mode below
	// would then either be skipped on a file that is being created after all
	// or forced onto one that came back in the meantime.
	_, statErr := os.Stat(r.Path)
	creating := os.IsNotExist(statErr)
	mode := restoreMode(r)
	if err := os.WriteFile(r.Path, []byte(r.Before), mode); err != nil {
		return Record{}, err
	}
	if !creating && r.ModeChanged() {
		// The turn changed this file's permissions, so taking it back puts
		// them back. This is the one time an undo touches access somebody
		// could have set by hand, and it is allowed because the turn is what
		// set it — a mode the person changed since is drift, and the plan
		// has already refused to come here without being told to.
		//
		// Where the mode was the whole of the change, a chmod that failed
		// restored nothing, and returning the file as restored would put a
		// record in the history for work that did not happen. Where there
		// was content too, the content is back and the file is restored —
		// but the mode on it is still the one found, so the reverse record
		// is left saying that rather than what the chmod meant to write.
		if err := os.Chmod(r.Path, mode); err != nil {
			if r.ModeOnly() {
				return Record{}, err
			}
		} else {
			rev.AfterMode = mode
		}
	}
	if creating && r.BeforeMode != 0 {
		// WriteFile's mode is masked by the process umask, which would drop
		// the very bits being restored; Chmod is not masked. A record with no
		// mode is deliberately left to the umask instead: it gets the default
		// a new file has always got here, masked the way it always was.
		//
		// A failure does not fail the restore. The content is already back,
		// and calling the file unrestored would drop the reverse record and
		// say the wrong thing about what is on disk; the file keeps the mode
		// the write gave it, which is where it stood before any of this. The
		// reverse record's after side is left unknown in that case, because
		// what the umask allowed through is not what was asked for.
		if err := os.Chmod(r.Path, mode); err == nil {
			rev.AfterMode = mode
		}
	}
	return rev, nil
}

// restoreMode is the mode a file the turn deleted is put back with. A record
// carrying none — one made before the mode was recorded, or by a path that
// never read it — takes the default rather than a guess: reading a #! line or
// an extension would hand out an execute bit nobody granted, and quietly
// making a file executable is a worse failure than the one being fixed.
func restoreMode(r Record) os.FileMode {
	if r.BeforeMode != 0 {
		return r.BeforeMode.Perm()
	}
	return undoFileMode
}
