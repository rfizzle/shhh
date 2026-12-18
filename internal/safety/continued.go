package safety

import "strings"

// JoinContinued reads text as a shell does where a backslash ends a line: the
// backslash and the newline are gone and the two lines are one. A backslash
// that is itself escaped (an even run before the newline) joins nothing.
//
// It lives here, the leaf both the permission classification and the process
// tool import, because the safety table splits a command into lines and a
// continued word is the one spelling that splits it wrong; a second copy would
// agree on the day it was written. It joins and does not parse: a shell does
// not continue a line inside single quotes, in a comment or in a here-document
// body, so a caller reads the text as written as well, and the word either
// reading shows is judged.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
func JoinContinued(s string) string {
	if !strings.Contains(s, "\\\n") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		j := i
		for j < len(s) && s[j] == '\\' {
			j++
		}
		if n := j - i; j < len(s) && s[j] == '\n' && n%2 == 1 {
			b.WriteString(strings.Repeat("\\", n-1))
			i = j // the newline is dropped with the backslash before it
			continue
		}
		b.WriteString(s[i:j])
		i = j - 1
	}
	return b.String()
}

// OtherReadings is the readings of a command beyond the text as written: the
// joined form where joining a continuation changes it, and nothing where it
// does not. Each is a text of its own, never joined to the written one, since a
// quote one leaves open would swallow the other.
func OtherReadings(command string) []string {
	if joined := JoinContinued(command); joined != command {
		return []string{joined}
	}
	return nil
}
