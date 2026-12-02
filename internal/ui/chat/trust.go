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
	"strings"

	"github.com/rfizzle/shhh/internal/permission"
	"github.com/rfizzle/shhh/internal/project"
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
	// Changed names the files that moved since the person trusted the
	// checkout, root-relative. While it is set the checkout is held: the
	// answer stands, Withheld is everything the checkout declares, and every
	// session says so until the person accepts the change with /trust.
	// See docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it.
	Changed []string
	// Manage backs the /trust slash command.
	Manage func(args []string) string
	// Granted is the answer itself: the checkout was trusted and the answer
	// has not been withdrawn. Withheld is the list a reader is shown and is
	// empty both for a trusted checkout and for one that declares nothing,
	// so it cannot answer this question — and a commit hook is a program the
	// checkout can point git at, which is a decision that needs the answer
	// and not the list.
	// See docs/capabilities/approvals-and-safety.md#a-checkout-declares-what-it-runs.
	Granted bool
}

// trust is what the checkout was not allowed to put into this session.
func (m Model) trust() Trust {
	if m.start == nil {
		return Trust{}
	}
	return m.start.Trust
}

// withholding reports whether anything at all was left out.
func (t Trust) withholding() bool { return len(t.Withheld) > 0 }

// held reports whether the checkout was trusted and its files moved since.
func (t Trust) held() bool { return len(t.Changed) > 0 }

// withholds reports whether one kind of resource is in the withheld list.
func (t Trust) withholds(kind project.Kind) bool {
	for _, name := range t.Withheld {
		if name == string(kind) {
			return true
		}
	}
	return false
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

// status is trustStatus of a standing handed over rather than read off the
// start screen, which is what /safety holds in a conversation: that session
// draws no start screen, and its checkout was answered for all the same.
func (t Trust) status() string {
	if t.held() {
		return "Held\n" + joinAnd(t.Changed) + " changed since you trusted this checkout, so its " +
			joinAnd(t.Withheld) + " are not in this session.\n" +
			"/trust accepts the change from the next session on; /trust off withdraws the answer."
	}
	if !t.withholding() {
		return ""
	}
	return "Withheld\nThis checkout is not trusted, so its " + joinAnd(t.Withheld) +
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
	return trustGatedNote(kind)
}

// trustGatedNote is that row for a write of one kind.
func trustGatedNote(kind project.Kind) string {
	return "writes this checkout's " + string(kind) + " · next session waits for /trust"
}

// trustCommand is `/trust`: the answer, and `/trust off` to withdraw it.
func (m Model) trustCommand(args []string) string {
	manage := m.trust().Manage
	if manage == nil {
		return "trust is not answered from this session; `shhh trust` records it"
	}
	return manage(args)
}
