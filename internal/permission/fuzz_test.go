package permission

import (
	"strings"
	"testing"
)

// unquotedRemainder is what the shell would act on in line: the text with
// single-quoted spans, double-quoted spans and backslash-escaped characters
// removed, read independently of shellWords. A `$` or a backtick inside double
// quotes still expands, so those are kept in the remainder. ok is false for a
// line whose quotes do not close.
func unquotedRemainder(line string) (rest string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(line); i++ {
		switch c := line[i]; c {
		case '\\':
			i++
		case '\'':
			end := strings.IndexByte(line[i+1:], '\'')
			if end < 0 {
				return "", false
			}
			i += end + 1
		case '"':
			for i++; ; i++ {
				if i >= len(line) {
					return "", false
				}
				if line[i] == '"' {
					break
				}
				if line[i] == '\\' {
					i++
					continue
				}
				if line[i] == '$' || line[i] == '`' {
					b.WriteByte(line[i])
				}
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

// FuzzAllowlistLine holds shellWords to its documented rule: a line it reads
// as one plain command carries no newline and none of allowlistUnsafe where
// the shell would act on it (unquoted anywhere, or a `$` or backtick inside
// double quotes); with posix false, none of them anywhere.
func FuzzAllowlistLine(f *testing.F) {
	for _, s := range []string{
		`go list -f '{{.ImportPath}}|{{len .GoFiles}}' ./...`,
		`grep -E 'a|b;c&d(e)<f>' internal`,
		`grep "a|b;c&d(e)<f>" internal`,
		`grep 'a$b' internal`,
		"grep 'a`id`b' internal",
		`grep "a\"; rm -rf ~; \"b" internal`,
		`grep a\|b internal`,
		`find . -exec rm {} \;`,
		`git status; rm -rf ~`,
		`git status "$(rm -rf ~)"`,
		`git status $(id)`,
		"git status `id`",
		`git status 'unterminated`,
		`git status \`,
		`git status \'; rm -rf ~; echo \'`,
		`git status 'a\'; rm -rf ~; echo '`,
		"git status '\nrm -rf ~\n'",
		"git status #'\nrm -rf ~\n'",
		`git status 'a'|sh`,
		`grep 'a b' C:\dir`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if _, ok := shellWords(line, false); ok && strings.ContainsAny(line, allowlistUnsafe) {
			t.Fatalf("shellWords(%q, false) read one command, with a metacharacter in it", line)
		}
		if _, ok := shellWords(line, true); !ok {
			return
		}
		if strings.Contains(line, "\n") {
			t.Fatalf("shellWords(%q, true) read one command across a newline", line)
		}
		rest, closed := unquotedRemainder(line)
		if !closed {
			t.Fatalf("shellWords(%q, true) accepted a line whose quote never closes", line)
		}
		if i := strings.IndexAny(rest, allowlistUnsafe); i >= 0 {
			t.Fatalf("shellWords(%q, true) read one command with %q live in it", line, rest[i])
		}
	})
}
