package chat

// What the checkout was not allowed to put into this session, and what
// changed in one that was. A repository names skills, agent profiles, quality
// suites, hooks and servers, and none of them load until the person has
// answered for the checkout, so a session in a fresh clone is quietly smaller
// than the same session in a trusted one — quietly being the failure this
// states out loud. A trusted checkout whose files moved since is held: none
// of them load until the person accepts the change, and every session until
// then names the files that moved.
// See
// docs/capabilities/approvals-and-safety.md#a-checkout-declares-what-it-runs.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/trust"
	"github.com/rfizzle/shhh/internal/ui/components"
)

// Trust is the checkout's standing as the session read it at startup. The
// zero value is a session with nothing withheld, which is what a trusted
// checkout, an empty one and every non-chat host all look like.
//
// It arrives inside StartInfo rather than through a setter of its own
// because it is one more thing the CLI learned about this checkout while it
// was surveying it, read once and never again while the session runs:
// trusting takes effect in the next session, so a value is the honest shape
// and a callback would imply otherwise.
type Trust struct {
	// Withheld names what this checkout declares and the session did not
	// load, in the words the doctor uses for the same list.
	Withheld []string
	// Servers is the language servers this session did not start, composed
	// by the caller as one noun ("language servers (gopls)") because the same
	// answer withheld them; empty where none was. The chat package names no
	// server itself.
	// See docs/capabilities/approvals-and-safety.md#a-language-server-starts-only-in-a-trusted-checkout.
	Servers string
	// Changed names the files that moved since the person trusted the
	// checkout, root-relative. While it is set the checkout is held: the
	// answer stands, Withheld is everything the checkout declares, and every
	// session says so until the person accepts the change with /trust.
	// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
	Changed []string
	// Unrecorded says the hold is because the answer was recorded before
	// changes were tracked, so Changed is everything the checkout holds
	// rather than what moved.
	Unrecorded bool
	// Refusals are what a trusted checkout declares and the answer could not
	// cover — a link out of what trust covers, a special file, a directory
	// past the walk's bound — each keeping its kind from loading. Trusting
	// again does not lift one; fixing the path does.
	// See docs/capabilities/approvals-and-safety.md#a-link-loads-only-into-what-trust-covers.
	Refusals []trust.Refusal
	// Review is what the trust review at this session's start ended in, where
	// it ended without loading anything for a reason the person has to hear:
	// the line said before the session is under its screen.
	Review components.StartNote
	// Manage backs the /trust slash command.
	Manage func(args []string) string
	// ReviewPane is the trust review as /trust opens it, built from the checkout
	// as it stands when it is asked; the zero value is nothing to review, and
	// /trust is Manage's. See trustpane.go.
	ReviewPane func() TrustReview
	// Granted is the answer itself: the checkout was trusted and the answer
	// has not been withdrawn. Withheld is the list a reader is shown and is
	// empty both for a trusted checkout and for one that declares nothing,
	// so it cannot answer this question — and a commit hook is a program the
	// checkout can point git at, which is a decision that needs the answer
	// and not the list.
	// See docs/capabilities/approvals-and-safety.md#a-checkout-declares-what-it-runs.
	Granted bool
	// CardAccepts is asked, as a card for a write to a covered file is drawn,
	// whether a yes on it would accept the change: path is one covered file
	// of the trusted checkout, and nothing else it covers has moved. others
	// is the second half failing — something else moved, so the yes writes
	// and the checkout stays held. Nil is a session with no answer to move.
	CardAccepts func(path string) (accepts, others bool)
	// AcceptWrite runs write — the write a yes on such a card approved — and
	// moves the answer past path where CardAccepts still holds and the file
	// holds exactly shown, the content the card showed. It never moves the
	// answer for anything else.
	// See docs/capabilities/approvals-and-safety.md#a-write-to-what-trust-covers-is-always-asked.
	AcceptWrite func(path string, shown []byte, write func())
}

// trust is what the checkout was not allowed to put into this session.
func (m Model) trust() Trust {
	if m.start == nil {
		return Trust{}
	}
	return m.start.Trust
}

// withholding reports whether anything at all was left out.
func (t Trust) withholding() bool { return len(t.Withheld) > 0 || t.Servers != "" }

// withheldNames is what was left out as a list: the kinds, then the language
// servers as one more name.
func (t Trust) withheldNames() []string {
	if t.Servers == "" {
		return t.Withheld
	}
	return append(slices.Clone(t.Withheld), t.Servers)
}

// held reports whether the checkout was trusted and its files moved since.
func (t Trust) held() bool { return len(t.Changed) > 0 }

// withholds reports whether one kind of resource is in the withheld list.
func (t Trust) withholds(kind trust.Kind) bool {
	for _, name := range t.Withheld {
		if name == string(kind) {
			return true
		}
	}
	return false
}

// refusal is the first sentence refusing kind, and "" where it loads.
func (t Trust) refusal(kind trust.Kind) string {
	for _, r := range t.Refusals {
		if r.Kind == kind {
			return r.Why
		}
	}
	return ""
}

// notLoaded is what the refusals keep out — each kind, and a note's path —
// in the order they were met, one sentence each, and how many more the
// checkout named: it can name thousands, and the screen is not its to fill.
func (t Trust) notLoaded() (names, why []string, more int) {
	first, more := trust.Trust{Refusals: t.Refusals}.FirstRefusals()
	for _, r := range first {
		name := string(r.Kind)
		if name == "" {
			name = r.Path
		}
		names, why = append(names, name), append(why, r.Why)
	}
	return names, why, more
}

// joinAnd is a list inside a sentence rather than in a column.
func joinAnd(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// trustStatus is the withheld list in words for `/status`, or the kinds a
// trusted checkout changed since it was last read, and nothing at all when
// there is neither. It is on the same screen as the tool sources because it
// is the same question — what is not here, or not as it was — asked of the
// checkout rather than of the servers.
func (m Model) trustStatus() string { return m.trust().status() }

// settingsStatus is the keys the checkout's settings file named that the load
// did not read, in words, and "" when there are none. It reads the start
// screen's answer, so a conversation session, which draws none, says nothing
// here; the line printed before every session still said it.
func (m Model) settingsStatus() string {
	if m.start == nil || len(m.start.NotRead) == 0 {
		return ""
	}
	// A notice of several lines is drawn as it came, neither wrapped nor
	// clipped, and a reason is a sentence long enough to run off the pane, so
	// the lines are wrapped here at the width they will be drawn at.
	wrap := func(line string) string {
		return m.wordWrap(line, max(m.contentWidth()-components.GridPointerWidth-2, 0))
	}
	var sb strings.Builder
	sb.WriteString("Settings\n")
	sb.WriteString(wrap(fmt.Sprintf("%s is in force without %s.", m.start.Project.ConfigFile, joinAnd(notReadKeys(m.start.NotRead)))))
	for _, line := range m.start.NotReadLines {
		sb.WriteString("\n" + wrap(line+"."))
	}
	return sb.String()
}

// status is trustStatus of a standing handed over rather than read off the
// start screen, which is what /safety holds in a conversation: that session
// draws no start screen, and its checkout was answered for all the same.
func (t Trust) status() string {
	if t.held() {
		why := joinAnd(t.Changed) + " changed since you trusted this checkout"
		if t.Unrecorded {
			why = "Your trust in this checkout was recorded before changes were tracked"
		}
		return "Held\n" + why + ", so its " +
			joinAnd(t.withheldNames()) + " are not in this session.\n" +
			"/trust accepts the change from the next session on; /trust off withdraws the answer."
	}
	if names, why, more := t.notLoaded(); len(names) > 0 {
		if more > 0 {
			why = append(why, fmt.Sprintf("and %d more", more))
		}
		return "Not loaded\n" + strings.Join(why, ".\n") + ".\nSo this checkout's " + joinAnd(names) +
			" are not in this session, and /trust does not change it: fixing the path does."
	}
	if !t.withholding() {
		return ""
	}
	return "Withheld\nThis checkout is not trusted, so its " + joinAnd(t.withheldNames()) +
		" are not in this session.\n/trust loads them from the next session on."
}

// trustGated is the warning row an edit card carries when the edit writes a
// file the checkout's trust covers, or "" for any other request. The policy
// has already put the call in front of the reader whatever the mode; what the
// row adds is what saying yes costs, which the diff cannot show — the next
// session holds what the checkout declares until the change is accepted.
// See docs/capabilities/approvals-and-safety.md#a-write-to-what-trust-covers-is-always-asked.
func (m Model) trustGated(req *approvalRequest) string {
	if req == nil || req.kind != approvalDiff {
		return ""
	}
	kind, gated := permission.TrustGated(baseAction(req))
	if !gated {
		return ""
	}
	if req.shownSet && m.trust().CardAccepts != nil {
		switch accepts, others := m.trust().CardAccepts(req.path); {
		case accepts:
			return "writes this checkout's " + string(kind) + " · your yes trusts this change"
		case others:
			return "writes this checkout's " + string(kind) + " · other files moved: stays held"
		}
	}
	return trustGatedNote(kind)
}

// trustGatedNote is that row for a write of one kind whose yes accepts
// nothing: a child's, a directory's file, an edit across files, or a
// checkout nobody trusted.
func trustGatedNote(kind trust.Kind) string {
	return "writes this checkout's " + string(kind) + " · next session waits for /trust"
}

// trustCardWrite is the wrap a yes on this session's own card puts around a
// write to a covered file, or nil where the yes accepts nothing. Only this
// card: a child's routed request, a served client's answer and an unattended
// run never reach here, and only a write whose whole result the card showed.
func (m Model) trustCardWrite(req *approvalRequest) func(write func()) {
	if req == nil || !req.shownSet || req.autoRule != "" || m.trust().AcceptWrite == nil {
		return nil
	}
	if _, gated := permission.TrustGated(baseAction(req)); !gated {
		return nil
	}
	accept, path, shown := m.trust().AcceptWrite, req.path, []byte(req.shown)
	return func(write func()) { accept(path, shown, write) }
}

// trustCommand is `/trust`: the answer, and `/trust off` to withdraw it.
func (m Model) trustCommand(args []string) string {
	manage := m.trust().Manage
	if manage == nil {
		return "trust is not answered from this session; `shhh trust` records it"
	}
	return manage(args)
}
