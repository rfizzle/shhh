//go:build windows

package process

import (
	"errors"
	"os/exec"
	"strconv"
)

// sendSignal is a plain refusal here: a console program can be sent Ctrl+C
// only through a console it shares, which a supervised process does not have,
// and the one tool left is the hard end that stop already is.
func sendSignal(pid int, sig userSignal) error {
	return errors.New("signals are not available on Windows; stop ends the process")
}

// signalGroup ends a process and everything below it.
//
// Windows has no process groups to signal and no graceful signal to send one:
// a console application can be sent Ctrl+C only through the console it shares,
// which a supervised background process deliberately does not have. taskkill
// is the supported way to reach a tree, and /T is what makes it the tree
// rather than the one process.
//
// The consequence is that the grace period the supervisor gives a process
// before killing it does not buy it a clean shutdown here — /F is a hard
// terminate either way, and the softer form without it is a request a
// non-windowed process never receives. The sequence is kept because the
// supervisor's contract is the same on both platforms; what differs is that
// on Windows the first attempt is no gentler than the second.
func signalGroup(pid int, sig termSignal) {
	if !signalable(pid) {
		return
	}
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
}
