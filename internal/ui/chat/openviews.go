package chat

import (
	"github.com/rfizzle/shhh/internal/changeset"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// openViews is what borrows the pane: the full-screen viewers, the review,
// the undo and rewind confirms, the staged preview, the key list, and the
// screens a register row holds, each with the surface it goes back to. It
// is embedded in the Model, so its fields are promoted and read as they did
// when they were the Model's own; it is a value, copied with the Model every
// frame, and its pointers are shared by copies exactly as they were on the
// Model. screens is a map written copy-on-write for that reason (overlay.go).
type openViews struct {
	// keyList is what `?` opened over a card or reading mode (keylist.go),
	// and the surface it goes back to; nil while no list is open.
	keyList *keyListView
	// Rich diff rendering: fullDiff is the viewer showing full
	// screen, diffReturn where esc goes back to.
	fullDiff   *components.DiffView
	diffReturn state
	// The full-screen output view (outputview.go): fullOutput is the viewer
	// while it has the pane, outputIdx the transcript entry it came from
	// (noOutputEntry for the command card's full view), outputReturn where
	// esc goes back to.
	fullOutput   *components.OutputView
	outputIdx    int
	outputReturn state
	// The staged attachment preview: preview is the card while it has the
	// pane.
	preview *components.AttachmentView
	// pasteRead is the staged paste open for reading, which the fold in the
	// draft leads to (preview.go). It is a pointer so the offset the reader
	// scrolled to survives the frames drawn under it.
	pasteRead *pasteReader
	// Review mode: review is the surface while it has the screen,
	// reviewTurnN the turn it is reviewing (0 for a review of something
	// else), and reviewReturn where esc goes back to.
	review       *components.ReviewView
	reviewTurnN  int64
	reviewReturn state
	// Undo: undoAsk is the confirm while it is up, undoPlan what it
	// would do to the workspace (read once, when the confirm was offered),
	// and undoReturn where declining hands the screen back to.
	undoAsk    *components.UndoConfirm
	undoPlan   changeset.UndoPlan
	undoReturn state
	// undoSubject is what the armed plan is taking back, in words: a turn,
	// or the run of turns a rewind puts back (undo.go).
	undoSubject undoSubject
	// rewindScope is the scope card while it is up: the turn picked, the
	// turns a restore would put back, and what the card states about each
	// half (rewind.go). A pointer, nil while the card is down, because it is
	// one surface's state and nothing else on the model reads it.
	rewindScope *rewindScope
	// screens is every screen a register row holds while it is up — the
	// context, sources, steps, readings, turns, safety, notes, backlog and
	// settings screens — keyed by the row's state (overlay.go). Each is built
	// once per opening and kept rather than rebuilt per frame, because what
	// it draws is what the session held when the reader asked, and the
	// pointer, filters and tab the reader moved to are what the surface is.
	screens heldScreens
	// contextOpen is which of the surface's folds the reader had open when
	// they last left it, by label. It outlives the screen because the screen
	// is rebuilt from the accounting on every opening.
	contextOpen map[string]bool
}
