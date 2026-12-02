package chat

import (
	"time"

	llmattachment "github.com/rfizzle/llm/attachment"
	"github.com/rfizzle/shhh/internal/attachment"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// draftState is the draft and what rides on it: the input history and its
// search, the attachments and pastes staged for the next message, and the
// messages queued while a turn runs. It is embedded in the Model, so its
// fields are promoted and read as they did when they were the Model's own;
// it is a value, copied with the Model every frame, and its slices and
// pointers are shared by copies exactly as they were on the Model.
type draftState struct {
	// Input recall: inputHistory holds previously submitted inputs;
	// historyIdx == len(inputHistory) means "not browsing".
	inputHistory []string
	historyIdx   int
	// histSearch is the open reverse search over the ring, or nil
	// (historysearch.go).
	histSearch *historySearch
	// lastKeypress is when the keyboard was last touched, whatever it was
	// pointed at. It is the second half of "nobody is typing into it": an
	// empty draft is not the same thing as an idle one, and a reader between
	// two words has an empty draft for as long as the backspace held.
	lastKeypress time.Time
	// attachments are the images and files staged for the next message
	// (attachments.go). They ride on whichever user message goes out
	// next — a fresh turn, or a line queued while a turn runs, which takes
	// them with it into the queue — and are never rendered, only named.
	attachments []llmattachment.Attachment
	// handles is the conversation's count of attachment handles, per kind
	// (attachments.go): zeroed at the session boundary, read back off the
	// saved messages when a conversation is resumed or loaded.
	handles attachment.Handles
	// pasteLines and pasteColumns are the shape past which a paste is staged
	// as one of them rather than typed into the draft
	// (appearance.paste_lines / appearance.paste_columns). They hold the
	// defaults rather than zero, so a session wired without thresholds
	// still stages a log.
	pasteLines   int
	pasteColumns int
	// pasteDrop is the open `/paste drop` selector and pasteDropConfirm the
	// inline confirm the one-chip case asks through (attachments.go).
	pasteDrop        *components.MultiSelect
	pasteDropConfirm *components.Confirm
	// clipOffer is the name of what the clipboard held at the last read the
	// attach offer asked for, empty when it held nothing attachable
	// (attachoffer.go).
	clipOffer string
	// staged is the staging area's doors: where reading mode's cursor stands
	// on the strip, and where the card or reader up now came from
	// (stagedstrip.go).
	staged stagedDoor
	// steering holds messages queued while the agent is working; they
	// are injected before the next stream request.
	steering []steeringItem
	// followUps are drafts queued with the queue chord while a turn was live,
	// sent one per turn end once the session is idle (followup.go). held
	// stops the automatic send after a cancel: the queue survives, the rail
	// says so, and the reader decides what still applies.
	followUps     []steeringItem
	followUpsHeld bool
	// queue is the queue's own: the next id a queued message is given and
	// the one the pointer is on while the keyboard is in it (msgqueue.go).
	queue queueState
}

func (d draftState) browsingHistory() bool {
	return d.historyIdx < len(d.inputHistory)
}

func (d *draftState) recordInput(text string) {
	if n := len(d.inputHistory); n == 0 || d.inputHistory[n-1] != text {
		d.inputHistory = append(d.inputHistory, text)
	}
	d.historyIdx = len(d.inputHistory)
}
