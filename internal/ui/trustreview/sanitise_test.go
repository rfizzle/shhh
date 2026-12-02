package trustreview

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Every way a checkout's text could act on the terminal or hide a difference
// comes out as something the reader can see, and nothing else changes. The
// invisible characters are written as their UTF-8 bytes so the table itself
// hides nothing.
func TestSanitise_NothingFromTheCheckoutReachesTheTerminalRaw(t *testing.T) {
	for _, c := range []struct {
		name, in, want string
	}{
		{"plain text", "make lint", "make lint"},
		{"a colour", "\x1b[31mred\x1b[0m", "␛[31mred␛[0m"},
		{"an erase and a carriage return", "evil \x1b[2K\rok", "evil ␛[2K<U+000D>ok"},
		{"a title set by OSC, BEL-terminated", "a\x1b]0;pwned\x07b", "a␛]0;pwned<U+0007>b"},
		{"a hyperlink, ST-terminated", "\x1b]8;;http://x\x1b\\link", "␛]8;;http://x␛\\link"},
		{"an escape at the end", "a\x1b", "a␛"},
		{"a backspace", "a\x08b", "a<U+0008>b"},
		{"a C1 control introducer", "a\xc2\x9b31mb", "a<U+009B>31mb"},
		{"a raw byte that is not UTF-8", "a\x9bb", "a<0x9B>b"},
		{"a right-to-left override", "file\xe2\x80\xaetxt.exe", "file<U+202E>txt.exe"},
		{"an isolate", "a\xe2\x81\xa6b\xe2\x81\xa9c", "a<U+2066>b<U+2069>c"},
		{"a zero-width space", "rm\xe2\x80\x8b -rf", "rm<U+200B> -rf"},
		{"a byte-order mark", "\xef\xbb\xbfname", "<U+FEFF>name"},
		{"a tag character", "ok\xf3\xa0\x81\x81", "ok<U+E0041>"},
		{"a tab", "a\tb", "a   b"},
		{"delete", "a\x7fb", "a<U+007F>b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := cleanField(c.in); got != c.want {
				t.Errorf("cleanField(%q) = %q, want %q", c.in, got, c.want)
			}
			for _, r := range cleanField(c.in) {
				if r < 0x20 || (r >= 0x7f && r <= 0x9f) || invisible(r) {
					t.Errorf("cleanField(%q) kept %U", c.in, r)
				}
			}
		})
	}
}

// A field on one row shows its line breaks; a file's line shows its
// carriage return.
func TestSanitise_LineBreaks(t *testing.T) {
	if got := cleanField("one\ntwo\r\nthree"); got != "one↵two↵three" {
		t.Errorf("field = %q", got)
	}
	// A line of a file keeps its carriage return visible.
	if got := cleanLine("one\r"); got != "one<U+000D>" {
		t.Errorf("line = %q", got)
	}
}

// A line past the bound is cut with a count, never silently.
func TestSanitise_ALongLineSaysWhatWasCut(t *testing.T) {
	const tail = " … 25 more characters on this line"
	got := cleanLine(strings.Repeat("x", maxLineRunes+25))
	if !strings.HasSuffix(got, tail) {
		t.Fatalf("a cut line does not say so: …%q", got[len(got)-50:])
	}
	if n := utf8.RuneCountInString(strings.TrimSuffix(got, tail)); n != maxLineRunes {
		t.Errorf("kept %d runes, want %d", n, maxLineRunes)
	}
}
