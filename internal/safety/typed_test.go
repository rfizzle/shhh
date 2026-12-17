package safety

import "testing"

// Text typed into a running program can be rewritten by the terminal's line
// editing or dropped by it before the program reads it, so any control byte
// but a line end and a tab makes the text one nobody can read reliably.
func TestCheckTyped_FlagsControlBytes(t *testing.T) {
	for _, text := range []string{
		"toux\x7fch X\n", "toux\x08ch X\n", "zzz\x15touch X\n", "\x16touch X\n",
		"to\x00uch X\n", "\x00touch X\n", "\x03", "echo \x1b[2J\n",
		// A tab completes a word in a program that reads a line with
		// readline, so it can spell a word the text does not hold.
		"tou\tX\n", "ls\tfoo\n",
	} {
		if got := CheckTyped(text); len(got) == 0 || got[0].Risk != ControlRisk {
			t.Errorf("%q: not flagged for control characters: %+v", text, got)
		}
	}
	for _, text := range []string{"plain text\n", "echo hi\r\nls\r\n", "caf\u00e9 \u2603\n"} {
		if got := CheckTyped(text); len(got) != 0 {
			t.Errorf("%q: flagged: %+v", text, got)
		}
	}
	if got := CheckTyped("rm -rf /tmp/x\n"); len(got) == 0 {
		t.Error("the ordinary rows still read typed text")
	}
}
