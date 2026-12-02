package safety

import "testing"

// Answering the checkout's trust is the person's, however the line spells
// the program: every one of these asks.
func TestAnsweringTrustIsFlagged(t *testing.T) {
	for _, line := range []string{
		"shhh trust",
		"shhh trust off",
		"/usr/local/bin/shhh trust",
		"./bin/shhh trust",
		"env -u SHHH_SESSION_COMMAND shhh trust",
		"cd /tmp && shhh trust",
		`sh -c "shhh trust"`,
		"true; shhh trust",
	} {
		if ws := Check(line); len(ws) == 0 || ws[0].Pattern != "shhh trust" {
			t.Errorf("%q = %v, want the trust row", line, ws)
		}
	}
	for _, line := range []string{"shhh doctor", "shhh config set behavior.mode manual", "echo trust", "git trust"} {
		for _, w := range Check(line) {
			if w.Pattern == "shhh trust" {
				t.Errorf("%q was read as answering trust", line)
			}
		}
	}
}
