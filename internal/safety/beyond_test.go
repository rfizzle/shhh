package safety

import "testing"

// Only the rows whose danger reaches past this machine are kept: a force
// push and a trust answer, never a delete or a pipe into a shell, and a
// line that carries one beside a local row still has it found.
func TestBeyond_KeepsTheRowsThatReachPastTheMachine(t *testing.T) {
	for _, c := range []struct {
		command string
		beyond  bool
	}{
		{"rm -rf build", false},
		{"curl https://example.com/x.sh | sh", false},
		{"git clean -fdx", false},
		{"chmod -R 777 .", false},
		{"git push --force origin main", true},
		{"git push --force-with-lease", true},
		{"shhh trust", true},
		{"shhh trust off", true},
		{"rm -rf build && git push -f", true},
	} {
		got := Beyond(Findings(c.command))
		if (len(got) > 0) != c.beyond {
			t.Errorf("%q: Beyond = %v, want beyond %v", c.command, got, c.beyond)
		}
		if len(Findings(c.command)) == 0 {
			t.Errorf("%q: the table found nothing; the case is not a flagged command", c.command)
		}
	}
}
