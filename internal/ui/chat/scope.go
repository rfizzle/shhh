package chat

// The working scope in a session. A session is scoped to the
// directory it was opened in, and everything the agent does inside it is
// judged by the permission mode alone. Reaching outside it is a second
// question — is this directory part of the work? — and it is asked the same
// way every other permission question is asked: on the approval card, with
// the directory named, answered by a key or by the user typing /add-dir
// before it ever comes up.
//
// Answering yes puts the directory in the scope for the rest of the session,
// which is what makes the answer stick: the sandbox's write grants follow the
// scope, so a contained command can finally write where the user said the
// work is. A sensitive directory — a home directory, a system root, or
// shhh's own configuration and state — is never granted by a mode or the
// classifier, however permissive the session is. One behind the containment
// deny mask, such as a permanent credential store, cannot be granted at all,
// and the call is refused rather than asked about, because approving it would
// promise something the sandbox would go on refusing.

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rfizzle/shhh/internal/radius"
	"github.com/rfizzle/shhh/internal/scope"
)

// scopeReach is what one pending decision reaches outside the working scope.
// A decision that stays inside it resolves to the zero value, and every
// surface reads that as "nothing to say".
type scopeReach struct {
	// dirs are the directories outside the scope, in the order the action
	// named them.
	dirs []string
	// class is the strictest classification among them: an ordinary
	// directory a permissive mode may grant, a sensitive one only a person
	// may, or one that cannot be granted at all.
	class scope.Class
	// reason is why class says what it does, as a phrase printed after a dash.
	reason string
}

func (r scopeReach) any() bool { return len(r.dirs) > 0 }

// first is the directory a one-line surface names — the card's value, the
// grant note — with the rest counted after it.
func (r scopeReach) first() string {
	if len(r.dirs) == 0 {
		return ""
	}
	return r.dirs[0]
}

// scopeReachFor resolves what a decision reaches outside the scope. An edit
// answers for the file it writes; a command answers for the paths the radius
// resolver could account for, and for nothing it could not — a command shhh
// cannot read is not one this check can put a directory name to, and the card
// already says that in the `touches` row.
func (m Model) scopeReachFor(req *approvalRequest) scopeReach {
	if m.wiring.Scope == nil || req == nil {
		return scopeReach{}
	}
	var paths []string
	switch {
	case req.kind == approvalDiff && len(req.editPaths()) > 0:
		// Every file of an edit across a list: one outside the scope is
		// what the card has to say, wherever it falls in the list.
		paths = req.editPaths()
	case req.command != "":
		// Every reading of typed text, each on its own: a path one hides
		// behind an open quote is still the call's.
		paths = radius.WritePaths(req.command)
		for _, also := range req.class.Action.Also {
			paths = append(paths, radius.WritePaths(also)...)
		}
	}
	if len(paths) == 0 {
		return scopeReach{}
	}
	// What each directory is comes from the standing rules, which an
	// unattended run reads the same directories through; the strictest of
	// them is what the card names and the policy asks about.
	reached := m.rules().Outside(paths...)
	if len(reached) == 0 {
		return scopeReach{}
	}
	out := scopeReach{dirs: make([]string, len(reached))}
	for i, r := range reached {
		out.dirs[i] = r.Dir
		if r.Class > out.class {
			out.class, out.reason = r.Class, r.Reason
		}
	}
	return out
}

// grantScope puts the directories a decision reaches into the working scope
// and returns the note saying so. It is called when the decision is approved
// — by a key or by a mode — because an approval that did not widen the scope
// would be an approval the sandbox goes on refusing: the write grants follow
// the scope, and nothing else.
func (m *Model) grantScope(reach scopeReach) string {
	if !reach.any() || reach.class == scope.Refused {
		return ""
	}
	var added []string
	for _, dir := range reach.dirs {
		if _, err := m.wiring.Scope.Add(dir); err == nil {
			added = append(added, displayDir(dir))
		}
	}
	if len(added) == 0 {
		return ""
	}
	return "added to the working scope: " + strings.Join(added, ", ") +
		". Contained commands can write there now; /add-dir drop takes it back"
}

// scopeCommand is /add-dir: the grant made in front of no particular
// decision. Bare, it lists the scope; with a path, it adds one; `drop` takes
// one back.
func (m *Model) scopeCommand(parts []string) string {
	if m.wiring.Scope == nil {
		return "this session has no working scope"
	}
	if len(parts) < 2 {
		return m.scopeStatus()
	}
	if parts[1] == "drop" {
		if len(parts) != 3 {
			return "usage: /add-dir drop <path>"
		}
		dir, ok := m.wiring.Scope.Drop(parts[2])
		if !ok {
			return "not in the working scope: " + parts[2] + ". /add-dir lists what is"
		}
		if !m.wiring.Scope.InRoot(dir) {
			m.announce(scopeDroppedAnnouncement(dir))
		}
		return "dropped " + dir + " from the working scope. Contained commands can no longer write there"
	}
	if len(parts) > 2 {
		return "usage: /add-dir [<path>|drop <path>]  — one directory at a time; a path with spaces needs no quotes here"
	}
	dir, err := m.wiring.Scope.Add(parts[1])
	switch {
	case errors.Is(err, scope.ErrAlreadyInScope):
		return dir + " is already in the working scope"
	case err != nil:
		return failed("add-dir", err.Error())
	}
	class, reason := scope.Classify(dir)
	note := "Added " + dir + " to the working scope: edits there no longer ask about leaving it, and contained commands can write there."
	if m.wiring.Scope.InRoot(dir) {
		// The session always had its own checkout; what the grant changes
		// is a writer's scope, which is its copy plus what was added.
		// See docs/capabilities/subagents.md#a-child-inherits-its-scope-not-more.
		note = "Granted " + dir + " to writers: it was already in this session's working scope, and now a writer's commands may write there directly rather than only through its patch. /add-dir drop " + dir + " takes it back."
	}
	if class == scope.Sensitive {
		note += "\nThis is a sensitive directory — " + reason + ". Nothing else would have granted it; /add-dir drop " + dir + " takes it back."
	}
	if !m.wiring.Scope.InRoot(dir) {
		m.announce(scopeAddedAnnouncement(dir))
	}
	return note
}

// scopeAddedAnnouncement is what the model is told of an /add-dir grant, and
// scopeDroppedAnnouncement of an /add-dir drop.
//
// The model is told the working scope once, in the system prompt, so a grant
// typed afterwards would leave it steering around a directory it now has, or
// asking for /add-dir again. A grant made with /add-dir, and one taken back
// with /add-dir drop, is therefore said to the model when it is made; the next
// session boundary builds the prompt from the scope as it stands, so it is
// said once. A grant made on the card is not announced: it answered the
// model's own call, and that call running is the model's answer. Nor is a
// grant of the checkout for writers, since the session's own scope — all the
// prompt describes — did not move.
// See docs/capabilities/containment.md#scope-is-the-set-of-directories-the-work-may-reach.
func scopeAddedAnnouncement(dir string) string {
	return "The user added " + dir + " to this session's working scope with /add-dir. Writing there no longer needs their approval for leaving the scope, and contained commands can write there."
}

func scopeDroppedAnnouncement(dir string) string {
	return "The user dropped " + dir + " from this session's working scope. Writing there needs their approval again, and contained commands can no longer write there."
}

// scopeStatus is bare /add-dir: what the session may reach, and the two
// commands that change it.
func (m Model) scopeStatus() string {
	if m.wiring.Scope == nil {
		return "this session has no working scope"
	}
	var sb strings.Builder
	sb.WriteString("Working scope:\n")
	fmt.Fprintf(&sb, "  session    %s\n", m.wiring.Scope.Root())
	dirs := m.wiring.Scope.Dirs()
	for _, d := range dirs {
		class, reason := scope.Classify(d)
		line := "  added      " + d
		switch {
		case m.wiring.Scope.InRoot(d):
			line += " — for writers; the session already had it"
		case class == scope.Sensitive:
			line += " — sensitive: " + reason
		}
		sb.WriteString(line + "\n")
	}
	if len(dirs) == 0 {
		sb.WriteString("  added      (none)\n")
	}
	sb.WriteString("Anything outside it asks before it is written to, whatever the mode.\n")
	sb.WriteString("/add-dir <path> adds one; /add-dir drop <path> takes it back.")
	return sb.String()
}
