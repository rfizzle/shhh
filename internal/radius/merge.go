package radius

import (
	"slices"

	"github.com/rfizzle/shhh/internal/safety"
)

// ResolveReadings is Resolve over the command as written and as a shell joins
// its backslash continuations, merged: the worst case of the two.
func ResolveReadings(root, command string) Command {
	out := Resolve(root, command)
	for _, other := range safety.OtherReadings(command) {
		out = out.Merge(Resolve(root, other))
	}
	return out
}

// Merge is the worst case of two readings of one command: the risks and
// unresolved parts of both, each said once, every path either writes, the
// higher level, and a network, privilege or recursive reading either has. The
// result keeps c's unexported reading (where relative paths are measured
// from), so it is for the card to print and not to resolve again. A command a
// backslash continues is read as written and as a shell joins it, and a card
// that stated only one would disagree with the rules that read both.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
func (c Command) Merge(other Command) Command {
	out := c
	out.Risks = slices.Clone(c.Risks)
	for _, r := range other.Risks {
		if !slices.Contains(out.Risks, r) {
			out.Risks = append(out.Risks, r)
		}
	}
	out.Writes = slices.Clone(c.Writes)
	for _, w := range other.Writes {
		if !slices.ContainsFunc(out.Writes, func(t Target) bool { return t.Path == w.Path }) {
			out.Writes = append(out.Writes, w)
		}
	}
	out.Unresolved = slices.Clone(c.Unresolved)
	for _, u := range other.Unresolved {
		if !slices.Contains(out.Unresolved, u) {
			out.Unresolved = append(out.Unresolved, u)
		}
	}
	out.Net = c.Net || other.Net
	out.Sudo = c.Sudo || other.Sudo
	out.Recursive = c.Recursive || other.Recursive
	out.Level = max(c.Level, other.Level)
	return out
}
