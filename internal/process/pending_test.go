package process

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPendingAfter(t *testing.T) {
	for _, tc := range []struct{ prev, text, want string }{
		{"", "tou", "tou"},
		{"", "tou\n", ""},
		{"", "a\rb", "b"},
		{"", "a\r\n", ""},
		{"", "tou\\\n", "tou\\\n"},
		{"", "a\\\\\n", ""},
		{"", "# c\\\n", "# c\\\n"},
		{"tou", "ch x\nls", "ls"},
		// A carriage return alone is a line end, so what follows it is the line.
		{"ec", "ho hi\rls", "ls"},
		{"ec", "ho hi\r", ""},
		// A continued line stays open across the call that continued it.
		{"tou\\\n", "ch x", "tou\\\nch x"},
		{"tou\\\n", "ch x\n", ""},
		// Three pieces.
		{"to", "u", "tou"},
		{"tou", "ch", "touch"},
		// A piece that is nothing changes nothing.
		{"tou", "", "tou"},
		{"", "", ""},
		// A backslash escaped by another and then continued: odd run continues.
		{"", "a\\\\\\\n", "a\\\\\\\n"},
	} {
		if got := pendingAfter(tc.prev, tc.text); got != tc.want {
			t.Errorf("pendingAfter(%q, %q) = %q, want %q", tc.prev, tc.text, got, tc.want)
		}
	}
}

func inputCall(name, text string) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"action": "input", "name": name, "text": text})
	return raw
}

// typeInto judges a call as a door does and then delivers it.
func typeInto(t *testing.T, s *Supervisor, name, text string) {
	t.Helper()
	if _, _, _, err := s.CommandOf(ToolName, inputCall(name, text)); err != nil {
		t.Fatalf("CommandOf(%q): %v", text, err)
	}
	if _, err := s.Execute(inputCall(name, text)); err != nil {
		t.Fatalf("Execute(%q): %v", text, err)
	}
}

func lineOf(t *testing.T, s *Supervisor, name, text string) (line, earlier string, err error) {
	t.Helper()
	c, gated, ok, err := s.CommandOf(ToolName, inputCall(name, text))
	if !ok || !gated || (err == nil && !c.Typed) {
		t.Fatalf("CommandOf(%q) = %+v gated=%v ok=%v err=%v", text, c, gated, ok, err)
	}
	return c.Line, c.Earlier, err
}

// readingsAfter is every text the rules read of a call: the first reading and
// then each of the others, each a text of its own.
func readingsAfter(t *testing.T, s *Supervisor, name, text string) []string {
	t.Helper()
	c, _, _, err := s.CommandOf(ToolName, inputCall(name, text))
	if err != nil {
		t.Fatalf("CommandOf(%q): %v", text, err)
	}
	return append([]string{c.Line}, c.Also...)
}

func TestSupervisor_CommandOfJoinsTheLineTypedSoFar(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)

	if line, earlier, err := lineOf(t, s, "sh", "tou"); err != nil || line != "tou" || earlier != "" {
		t.Fatalf("first piece: line %q earlier %q err %v", line, earlier, err)
	}
	typeInto(t, s, "sh", "tou")

	line, earlier, err := lineOf(t, s, "sh", "ch X\n")
	if err != nil || line != "touch X\n" || earlier != "tou" {
		t.Fatalf("second piece: line %q earlier %q err %v", line, earlier, err)
	}
	if got := readingsAfter(t, s, "sh", "ch X\n"); !slices.Equal(got, []string{"touch X\n", "ch X\n"}) {
		t.Fatalf("second piece read as %q", got)
	}
	// Judging commits nothing: the same call reads the same again.
	if line2, earlier2, _ := lineOf(t, s, "sh", "ch X\n"); line2 != line || earlier2 != earlier {
		t.Errorf("a second judgement read %q/%q, the first %q/%q", line2, earlier2, line, earlier)
	}
	typeInto(t, s, "sh", "ch X\n")

	if line, earlier, _ := lineOf(t, s, "sh", "ls\n"); line != "ls\n" || earlier != "" {
		t.Errorf("after a line end: line %q earlier %q", line, earlier)
	}

	// A continued line stays open: both readings of the whole.
	typeInto(t, s, "sh", "tou\\\n")
	line, earlier, _ = lineOf(t, s, "sh", "ch Y\n")
	want := []string{"tou\\\nch Y\n", "touch Y\n", "ch Y\n"}
	if got := readingsAfter(t, s, "sh", "ch Y\n"); !slices.Equal(got, want) || line != want[0] || earlier != "tou\\\n" {
		t.Errorf("a continued line: readings %q earlier %q, want %q", got, earlier, want)
	}

	// A name with no process and an exited process read as nothing pending.
	if line, earlier, err := lineOf(t, s, "nobody", "ch X\n"); err != nil || line != "ch X\n" || earlier != "" {
		t.Errorf("an unknown name: %q %q %v", line, earlier, err)
	}
	execute(t, s, `{"action":"stop","name":"sh"}`)
	if line, earlier, err := lineOf(t, s, "sh", "ch X\n"); err != nil || line != "ch X\n" || earlier != "" {
		t.Errorf("an exited process: %q %q %v", line, earlier, err)
	}
}

// What is remembered may be stale: a program can consume typed text without a
// line end (a pager's q, a read of one byte), and a remainder glued to the
// front of the next call hides its first word from every rule that anchors on
// a line's leading word, or leaves a quote open over the rest of the text. So
// with something remembered the rules read the line joined and the call's own
// text, as texts of their own and never one string; with nothing, only the call.
func TestSupervisor_CommandOfReadsTheLineBothWays(t *testing.T) {
	for _, tc := range []struct {
		name, before, text string
		want               []string
	}{
		{"nothing remembered", "", "touch X\n", []string{"touch X\n"}},
		{"a stale remainder", "y", "touch X\n", []string{"ytouch X\n", "touch X\n"}},
		{"a stale remainder before a force push", "q", "git push --force\n", []string{"qgit push --force\n", "git push --force\n"}},
		{"an open quote", "echo '", "cat X\n", []string{"echo 'cat X\n", "cat X\n"}},
		{"a split word", "tou", "ch X\n", []string{"touch X\n", "ch X\n"}},
		{"a continued line", "tou\\\n", "ch X\n", []string{"tou\\\nch X\n", "touch X\n", "ch X\n"}},
		{"a continued line in the call alone", "", "tou\\\nch X\n", []string{"tou\\\nch X\n", "touch X\n"}},
		{"a line end clears it", "tou\n", "ls\n", []string{"ls\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestSupervisor(t, nil)
			execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)
			if tc.before != "" {
				typeInto(t, s, "sh", tc.before)
			}
			if got := readingsAfter(t, s, "sh", tc.text); !slices.Equal(got, tc.want) {
				t.Errorf("read %q after %q as %q, want %q", tc.text, tc.before, got, tc.want)
			}
		})
	}
}

func TestPendingPieces(t *testing.T) {
	for _, tc := range []struct {
		prev []string
		text string
		want []string
	}{
		{nil, "tou", []string{"tou"}},
		{nil, "tou\n", nil},
		{[]string{"y"}, "tou\\\n", []string{"y", "tou\\\n"}},
		{[]string{"y", "tou\\\n"}, "ch X\n", nil},
		{[]string{"y", "tou\\\n"}, "ch X\nls", []string{"ls"}},
		{[]string{"tou"}, "ch", []string{"tou", "ch"}},
		{[]string{"ec"}, "ho hi\rls", []string{"ls"}},
		// A bare newline after a backslash is a continued line, so it is kept.
		{[]string{"echo \\"}, "\n", []string{"echo \\", "\n"}},
		// An even run of backslashes ends the line.
		{[]string{"echo \\"}, "\\\n", nil},
	} {
		if got := pendingPieces(tc.prev, tc.text); !slices.Equal(got, tc.want) {
			t.Errorf("pendingPieces(%q, %q) = %q, want %q", tc.prev, tc.text, got, tc.want)
		}
	}
}

// A byte the program consumed may sit in front of a line that really is
// continued, so the call is read joined to every tail of the pieces, the
// stale one included and left out, and on its own.
func TestSupervisor_CommandOfReadsEveryTailOfThePieces(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)
	typeInto(t, s, "sh", "y")
	typeInto(t, s, "sh", "tou\\\n")
	want := []string{"ytou\\\nch X\n", "ytouch X\n", "tou\\\nch X\n", "touch X\n", "ch X\n"}
	if got := readingsAfter(t, s, "sh", "ch X\n"); !slices.Equal(got, want) {
		t.Errorf("read as %q, want %q", got, want)
	}
	// What the card shows is every piece joined, once.
	if _, earlier, _ := lineOf(t, s, "sh", "ch X\n"); earlier != "ytou\\\n" {
		t.Errorf("earlier = %q", earlier)
	}
}

// A line may stay open across MaxPendingPieces calls and no more: the write
// that would leave one more is refused with a count and no text, nothing is
// dropped, and a line end or a restart leaves it empty.
func TestSupervisor_InputRefusesALineLeftOpenAcrossTooManyCalls(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)
	for i := 0; i < MaxPendingPieces; i++ {
		typeInto(t, s, "sh", "a")
	}
	want := fmt.Sprintf("the line typed into %q would stand open across %d calls with no line end; end it with some text and a newline in one call, or type less at once", "sh", MaxPendingPieces+1)
	if _, _, _, err := s.CommandOf(ToolName, inputCall("sh", "hunter2")); err == nil || err.Error() != want {
		t.Errorf("the judging door: %v, want %q", err, want)
	}
	if _, err := s.Execute(inputCall("sh", "hunter2")); err == nil || err.Error() != want {
		t.Errorf("the write: %v, want %q", err, want)
	}
	if _, earlier, _ := lineOf(t, s, "sh", "x"); earlier != strings.Repeat("a", MaxPendingPieces) {
		t.Errorf("a refused write changed the pieces: %q", earlier)
	}
	// A call that ends the line is never refused for the count.
	typeInto(t, s, "sh", "b\n")
	if _, earlier, _ := lineOf(t, s, "sh", "x"); earlier != "" {
		t.Errorf("a line end left %q", earlier)
	}
	// A restart under the same name begins empty.
	for i := 0; i < 3; i++ {
		typeInto(t, s, "sh", "a")
	}
	execute(t, s, `{"action":"stop","name":"sh"}`)
	execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)
	if _, earlier, _ := lineOf(t, s, "sh", "x"); earlier != "" {
		t.Errorf("a restarted process remembers %q", earlier)
	}
}

// The refusal has to say what ends the line in either state. Where the open
// line ends in a backslash a bare newline continues it, so it would be one
// piece more and is itself refused; some text and a newline in one call ends
// it in both.
func TestSupervisor_TheRefusalSaysWhatEndsALineInEitherState(t *testing.T) {
	const sentence = "the line typed into %q would stand open across %d calls with no line end; end it with some text and a newline in one call, or type less at once"
	for _, tc := range []struct {
		name   string
		pieces []string
		// refused is a call the state refuses.
		refused string
	}{
		{"open at a letter", slices.Repeat([]string{"a"}, MaxPendingPieces), "hunter2"},
		{"open at a backslash", append(slices.Repeat([]string{"a"}, MaxPendingPieces-1), "\\"), "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestSupervisor(t, nil)
			execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)
			for _, piece := range tc.pieces {
				typeInto(t, s, "sh", piece)
			}
			want := fmt.Sprintf(sentence, "sh", MaxPendingPieces+1)
			if _, err := s.Execute(inputCall("sh", tc.refused)); err == nil || err.Error() != want {
				t.Errorf("%q: %v, want %q", tc.refused, err, want)
			}
			// What the sentence says ends it, does.
			typeInto(t, s, "sh", "x\n")
			if _, earlier, _ := lineOf(t, s, "sh", "y"); earlier != "" {
				t.Errorf("some text and a newline left %q open", earlier)
			}
		})
	}
}

func TestSupervisor_ThreePiecesAndAnEmptyOne(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)
	typeInto(t, s, "sh", "to")
	typeInto(t, s, "sh", "u")
	if line, earlier, _ := lineOf(t, s, "sh", "ch\n"); line != "touch\n" || earlier != "tou" {
		t.Errorf("three pieces: %q %q", line, earlier)
	}
	// An empty piece is no call: it is an error, and writes nothing.
	if _, _, _, err := s.CommandOf(ToolName, inputCall("sh", "")); err == nil {
		t.Error("an empty piece should be a malformed call")
	}
	if _, err := s.Execute(inputCall("sh", "")); err == nil {
		t.Error("an empty piece should be refused by the write")
	}
	if _, earlier, _ := lineOf(t, s, "sh", "x"); earlier != "tou" {
		t.Errorf("an empty piece changed the pending text to %q", earlier)
	}
}

func TestSupervisor_ACarriageReturnEndsTheLine(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)
	typeInto(t, s, "sh", "touch X\r")
	if line, earlier, _ := lineOf(t, s, "sh", "ls"); line != "ls" || earlier != "" {
		t.Errorf("after a carriage return: %q %q", line, earlier)
	}
	typeInto(t, s, "sh", "ec")
	if _, earlier, _ := lineOf(t, s, "sh", "ho\r"); earlier != "ec" {
		t.Errorf("earlier = %q", earlier)
	}
}

// What is refused, denied or never delivered leaves nothing behind: the
// supervisor only keeps what it wrote.
func TestSupervisor_ACallNotWrittenLeavesThePendingTextAlone(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)
	typeInto(t, s, "sh", "tou")
	// Judged, and then refused by a door or declined: never executed. A text
	// that carries a control character is one a door refuses.
	for _, text := range []string{"ch X\x03\n", "ch X\n"} {
		if _, _, _, err := s.CommandOf(ToolName, inputCall("sh", text)); err != nil {
			t.Fatal(err)
		}
	}
	// A call for a process that is not there is an error and changes nothing.
	if _, err := s.Execute(inputCall("nobody", "x\n")); err == nil {
		t.Error("input to no process should fail")
	}
	if _, earlier, _ := lineOf(t, s, "sh", "z"); earlier != "tou" {
		t.Errorf("pending = %q after calls that were not written", earlier)
	}
}

func TestSupervisor_ARestartedProcessStartsEmpty(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)
	typeInto(t, s, "sh", "tou")
	execute(t, s, `{"action":"stop","name":"sh"}`)
	waitFor(t, "the process to exit", func() bool {
		return strings.Contains(execute(t, s, `{"action":"status","name":"sh"}`), "exited")
	})
	execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)
	if line, earlier, _ := lineOf(t, s, "sh", "ch X\n"); line != "ch X\n" || earlier != "" {
		t.Errorf("a restarted process: %q %q", line, earlier)
	}
}

func TestSupervisor_InputRefusesALineLongerThanATerminalKeeps(t *testing.T) {
	s := newTestSupervisor(t, nil)
	execute(t, s, `{"action":"start","name":"sh","command":"cat"}`)

	long := strings.Repeat("a", MaxPendingBytes+1)
	_, _, _, cerr := s.CommandOf(ToolName, inputCall("sh", long))
	_, ierr := s.Execute(inputCall("sh", long))
	if cerr == nil || ierr == nil || cerr.Error() != ierr.Error() {
		t.Fatalf("the door's error %v and the write's %v should be one sentence", cerr, ierr)
	}
	want := fmt.Sprintf("the line typed into %q would be %d bytes with no line end; end it with some text and a newline in one call, or type less at once", "sh", MaxPendingBytes+1)
	if cerr.Error() != want {
		t.Errorf("sentence = %q, want %q", cerr, want)
	}
	if got := execute(t, s, `{"action":"read","name":"sh"}`); strings.Contains(got, "aaaa") {
		t.Errorf("a refused line was written: %q", got)
	}
	if _, earlier, _ := lineOf(t, s, "sh", "x"); earlier != "" {
		t.Errorf("a refused write changed the pending text to %d bytes", len(earlier))
	}

	// The same bytes with a line end are short once written.
	if _, _, _, err := s.CommandOf(ToolName, inputCall("sh", long+"\n")); err != nil {
		t.Errorf("a line that ends is never refused for its length: %v", err)
	}
	typeInto(t, s, "sh", long+"\n")

	// Exactly the bound is fine; one more byte on top of it is not.
	typeInto(t, s, "sh", strings.Repeat("b", MaxPendingBytes))
	if _, _, _, err := s.CommandOf(ToolName, inputCall("sh", "c")); err == nil {
		t.Error("one byte over the bound should be refused")
	}
	typeInto(t, s, "sh", "c\n")

	// 4000 then 200 and a newline are both written.
	typeInto(t, s, "sh", strings.Repeat("d", 4000))
	typeInto(t, s, "sh", strings.Repeat("e", 200)+"\n")
}

func TestSupervisor_ThePendingTextIsShownNowhere(t *testing.T) {
	s := newTestSupervisor(t, nil)
	// sleep never reads its stdin, so nothing is ever echoed.
	execute(t, s, `{"action":"start","name":"sh","command":"sleep 30"}`)
	typeInto(t, s, "sh", "hunter2")
	shown := []string{
		execute(t, s, `{"action":"status","name":"sh"}`),
		execute(t, s, `{"action":"status"}`),
		s.List(),
		fmt.Sprintf("%+v", s.Snapshot()),
		execute(t, s, `{"action":"read","name":"sh"}`),
		execute(t, s, `{"action":"read","name":"sh","stream":"stderr"}`),
	}
	for i, got := range shown {
		if strings.Contains(got, "hunter2") {
			t.Errorf("surface %d shows the pending text: %q", i, got)
		}
	}
}

// recorder is a stdin that remembers what it was given, in order.
type recorder struct {
	inner io.Closer
	mu    sync.Mutex
	got   strings.Builder
	cut   int   // write only this many bytes of a call, when positive
	fail  error // and then fail with this
}

func (r *recorder) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cut > 0 && r.cut < len(b) {
		r.got.Write(b[:r.cut])
		return r.cut, r.fail
	}
	r.got.Write(b)
	return len(b), nil
}

func (r *recorder) Close() error { return r.inner.Close() }

// recordedProcess holds a process that is not a real one, whose stdin is the
// recorder: nothing to signal, and gone from the supervisor before it closes.
func recordedProcess(t *testing.T, s *Supervisor, name string) (*recorder, *proc) {
	t.Helper()
	r := &recorder{inner: nopCloser{}}
	p := &proc{
		name: name, command: "fake", stdin: r, started: time.Now(),
		stdout: newStreamBuf(RingBytes, 0, nil), stderr: newStreamBuf(RingBytes, 0, nil),
		exited: make(chan struct{}),
	}
	s.mu.Lock()
	s.procs[name] = p
	s.mu.Unlock()
	t.Cleanup(func() {
		s.mu.Lock()
		delete(s.procs, name)
		s.mu.Unlock()
	})
	return r, p
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

// A write that stops short has delivered the first bytes, and a program that
// closed its stdin mid-write may have read them: that much is kept.
func TestSupervisor_APartialWriteKeepsWhatWasWritten(t *testing.T) {
	s := newTestSupervisor(t, nil)
	r, p := recordedProcess(t, s, "sh")
	r.cut, r.fail = 2, errors.New("broken pipe")

	_, _, _, _ = s.CommandOf(ToolName, inputCall("sh", "ls\nrm"))
	if _, err := s.Execute(inputCall("sh", "ls\nrm")); err == nil {
		t.Fatal("a short write is an error")
	}
	// Two bytes, "ls", were written: the line is open at "ls".
	if _, earlier, _ := lineOf(t, s, "sh", "x"); earlier != "ls" {
		t.Errorf("pending after a partial write = %q, want %q", earlier, "ls")
	}

	// A write that delivered nothing changes nothing.
	p.mu.Lock()
	p.stdin = failing{}
	p.mu.Unlock()
	if _, err := s.Execute(inputCall("sh", "more")); err == nil {
		t.Fatal("a failed write is an error")
	}
	if _, earlier, _ := lineOf(t, s, "sh", "x"); earlier != "ls" {
		t.Errorf("pending after a write that wrote nothing = %q", earlier)
	}
}

type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, errors.New("closed") }
func (failing) Close() error              { return nil }

// Two calls racing on one process: the order the bytes reached the program is
// the order they were committed in, so the pending text is the text after the
// last line end of what was actually written.
func TestSupervisor_ConcurrentInputsCommitInTheOrderWritten(t *testing.T) {
	s := newTestSupervisor(t, nil)
	r, _ := recordedProcess(t, s, "sh")

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			text := fmt.Sprintf("p%d", i)
			if i%3 == 0 {
				text += "\n"
			}
			_, _ = s.Execute(inputCall("sh", text))
			_, _, _, _ = s.CommandOf(ToolName, inputCall("sh", "x"))
		}(i)
	}
	wg.Wait()

	r.mu.Lock()
	written := r.got.String()
	r.mu.Unlock()
	_, earlier, _ := lineOf(t, s, "sh", "x")
	if want := pendingAfter("", written); earlier != want {
		t.Errorf("pending = %q, but the bytes written %q leave %q", earlier, written, want)
	}
}

// The premise on a real terminal: the pieces reach the program as one line,
// and the supervisor now reads them as one.
func TestSupervisor_PiecesTypedIntoATerminalAreOneLine(t *testing.T) {
	s := newTestSupervisor(t, nil)
	if _, err := s.Execute(json.RawMessage(`{"action":"start","name":"tty","command":"cat","pty":true}`)); err != nil {
		t.Skipf("no pseudo-terminal on this host; the terminal premise was not checked (%v)", err)
	}
	typeInto(t, s, "tty", "tou")
	line, earlier, err := lineOf(t, s, "tty", "ch X\n")
	if err != nil || line != "touch X\n" || earlier != "tou" {
		t.Fatalf("second piece: %q %q %v", line, earlier, err)
	}
	typeInto(t, s, "tty", "ch X\n")
	waitFor(t, "the terminal to carry the pieces as one line", func() bool {
		return strings.Contains(execute(t, s, `{"action":"read","name":"tty"}`), "touch X")
	})
}
