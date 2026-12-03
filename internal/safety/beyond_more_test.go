package safety

import "testing"

// A run that would say its own machine is disposable is a step outside the
// session that started it, however the marker was taken off first; and a
// statement in SQL may be run against a database on another machine.
func TestBeyond_SelfEscalationAndSQLReachPastTheMachine(t *testing.T) {
	for _, c := range []string{
		"shhh code -p --yes --disposable fix it",
		"shhh code --disposable=true -p --yes x",
		"unset SHHH_SESSION_COMMAND; shhh code -p --yes --disposable x",
		"env -u SHHH_SESSION_COMMAND shhh code -p --yes --disposable x",
		"true && shhh code -p --yes --disposable x",
		"/usr/local/bin/shhh code -p --mode auto --disposable x",
		"psql -h db.internal -c 'DROP TABLE users'",
		"mysql -e 'truncate table orders'",
	} {
		if len(Beyond(Findings(c))) == 0 {
			t.Errorf("%q: no row reaches past the machine: %v", c, Findings(c))
		}
	}
	if ws := Findings("shhh code -p --yes x"); len(ws) != 0 {
		t.Errorf("a print run without the flag is flagged: %v", ws)
	}
}
