package process

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/calltier"
	"github.com/rfizzle/shhh/internal/receipt/describe"
)

// ToolName is the model-facing process tool. Its start and input actions are
// approval-gated (NeedsApproval); status, read and stop auto-run against
// processes the user already approved starting.
const ToolName = "process"

// Definition is the process tool registered for agent sessions.
func Definition() llm.Tool {
	return llm.Tool{
		Name: ToolName,
		Description: "Start a named process and read it later: use this for a server, a watcher, a log tail, a long build you will check on, anything you will read more than once or that does not end on its own; a command that ends belongs in execute_command, which refuses a server or a watcher with a redirect here. " +
			"Action \"start\" launches a command under a name — the user must approve it like any command — with cwd contained to the workspace and an environment of PATH and HOME plus any env vars you pass. " +
			"\"status\" reports one process (or all, when name is omitted); \"read\" pages a stream's captured output (byte-clamped; use offset from a previous read to continue, omit it for the tail); " +
			"\"input\" writes text to the process's stdin verbatim (include a trailing newline to submit a line); each input is judged as a command is — the deny list, the safety table and the user's approval — because a line typed into a shell or an interpreter runs like one, and a control character in it is always put to the user; \"signal\" sends signal \"interrupt\" or \"terminate\" to the process you started, the way to interrupt it and keep it (an interrupt is not available where the sandbox wraps the program in a process of its own; stop is), and its reaction is read with read; \"stop\" terminates the whole process tree. " +
			"Pass pty:true on start only for a command that needs to believe a terminal is attached — an interactive REPL, a prompt for a passphrase, a runner whose progress output goes quiet down a pipe; a terminal has one stream, so such a process captures everything as stdout and nothing as stderr. " +
			"Recent output lives in a bounded buffer; the full log (bounded) is stored as evidence when the process ends. " +
			"Every process is terminated when the session ends. It keeps running while you work: start a server, probe it, read its logs, stop it.",
		Parameters: json.RawMessage(strings.Replace(`{
			"type": "object",
			"properties": {
				"action": {"type": "string", "enum": ["start", "status", "read", "input", "signal", "stop"], "description": "What to do with the named process; each field below says which action reads it"},
				"name": {"type": "string", "description": "Process name (letters, digits, . _ -); required except for status of all processes"},
				"command": {"type": "string", "description": "start: the shell command to run"},
				"cwd": {"type": "string", "description": "start: working directory, relative to the workspace root (default: the root)"},
				"env": {"type": "object", "additionalProperties": {"type": "string"}, "description": "start: extra environment variables, each shown to the user on the approval card; PATH and HOME cannot be overridden, and neither can a variable that loads code before the command runs: {{refused}}"},
				"pty": {"type": "boolean", "description": "start: give the process a terminal instead of pipes, for commands that behave differently without one; its output all arrives as stdout"},
				"stream": {"type": "string", "enum": ["stdout", "stderr"], "description": "read: which stream (default stdout)"},
				"offset": {"type": "integer", "description": "read: absolute byte offset to read from (omit for the tail)"},
				"limit": {"type": "integer", "description": "read: max bytes to return (default 4096, max 16384)"},
				"text": {"type": "string", "description": "input: text written to stdin verbatim"},
				"signal": {"type": "string", "enum": ["interrupt", "terminate"], "description": "signal: which to send to the process"}
			},
			"required": ["action"]
		}`, "{{refused}}", strings.Join(RefusedEnvNames(), ", "), 1)),
	}
}

// Describers is how a call to the process tool reads, by tool name: a run.
func Describers() map[string]describe.Describer {
	return map[string]describe.Describer{ToolName: {Kind: describe.KindRun, Verb: "run"}}
}

type toolArgs struct {
	Action  string            `json:"action"`
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Cwd     string            `json:"cwd"`
	Env     map[string]string `json:"env"`
	PTY     bool              `json:"pty"`
	Stream  string            `json:"stream"`
	Offset  *int64            `json:"offset"`
	Limit   int               `json:"limit"`
	Text    string            `json:"text"`
	Signal  string            `json:"signal"`
}

// NeedsApproval reports whether one process tool call must go through the
// approval queue: a start launches something, and an input types into a
// program that may be a shell or an interpreter, so each is judged as a
// command is; status, read and stop only look at or end what the user
// approved, and a signal is decided as a stop is, since a signal to the
// session's own process can lose at most what ending it loses. Unparsable
// arguments gate too (fail closed; the preview builder then rejects them with
// a clean error result).
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
func NeedsApproval(args json.RawMessage) bool {
	var a toolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return true
	}
	return a.Action == "start" || a.Action == "input"
}

// StartSummary extracts the name and command of a start call for the approval
// preview; an error means the arguments are invalid and the call is skipped.
// A start that sets a variable the tool refuses is invalid here, so it is
// refused ahead of any card, at every door that asks.
func StartSummary(args json.RawMessage) (name, command string, err error) {
	name, command, _, err = startParts(args)
	return name, command, err
}

// startParts is StartSummary with the start's environment pairs, read from the
// one parse the card, the rules and the spawn all take their pairs from.
func startParts(args json.RawMessage) (name, command string, env []string, err error) {
	var a toolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return "", "", nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if a.Action != "start" {
		return "", "", nil, fmt.Errorf("not a start action")
	}
	if a.Name == "" || strings.TrimSpace(a.Command) == "" {
		return "", "", nil, fmt.Errorf("start needs both name and command")
	}
	env, err = extraPairs(a.Env)
	if err != nil {
		return "", "", nil, err
	}
	return a.Name, a.Command, env, nil
}

// Execute dispatches one process tool call.
func (s *Supervisor) Execute(args json.RawMessage) (string, error) {
	var a toolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	switch a.Action {
	case "start":
		if a.Name == "" {
			return "", fmt.Errorf("name is required")
		}
		return s.start(a.Name, a.Command, a.Cwd, a.Env, a.PTY)
	case "status":
		return s.status(a.Name)
	case "read":
		offset := int64(-1)
		if a.Offset != nil {
			offset = *a.Offset
		}
		return s.read(a.Name, a.Stream, offset, a.Limit)
	case "input":
		return s.input(a.Name, a.Text)
	case "stop":
		return s.stop(a.Name)
	case "signal":
		return s.signal(a.Name, a.Signal)
	}
	return "", fmt.Errorf("unknown action %q (valid: start, status, read, input, signal, stop)", a.Action)
}

// WrapExecutor returns an executor that dispatches process calls and hands
// everything else to next.
func (s *Supervisor) WrapExecutor(next func(ctx context.Context, name string, args json.RawMessage) (string, error)) func(context.Context, string, json.RawMessage) (string, error) {
	return func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		if name == ToolName {
			return s.Execute(args)
		}
		return next(ctx, name, args)
	}
}

// terminalLines reads text as a terminal does, where a carriage return and a
// carriage return with a line feed each end a line.
var terminalLines = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// TypedLines is typed text as a person reads it: each line end a newline and
// nothing else changed. It is what a card shows, and the first of the two
// strings formed from one text; JudgedLines is the second.
func TypedLines(text string) string { return terminalLines.Replace(text) }

// JudgedLines is what the rules read of typed text: the lines as typed, and,
// where a backslash before a newline would make a shell join two of them,
// the joined lines after them. A shell does not continue a comment, so which
// reading is the shell's depends on quoting and comments this does not parse;
// reading both means a word either shows is judged, and the cost is a
// prompt, never a gap. Where nothing joins, it is TypedLines.
func JudgedLines(text string) string {
	typed := TypedLines(text)
	if joined := joinContinued(typed); joined != typed {
		return typed + "\n" + joined
	}
	return typed
}

// joinContinued reads text as a shell does where a backslash ends a line: the
// backslash and the newline are gone and the two lines are one. A backslash
// that is itself escaped (an even run before the newline) joins nothing.
func joinContinued(s string) string {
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

// InputSummary extracts the name and text of an input call for the approval
// preview; an error means the arguments are invalid and the call is skipped.
func InputSummary(args json.RawMessage) (name, text string, err error) {
	var a toolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return "", "", fmt.Errorf("invalid arguments: %w", err)
	}
	if a.Action != "input" {
		return "", "", fmt.Errorf("not an input action")
	}
	if a.Name == "" || a.Text == "" {
		return "", "", fmt.Errorf("input needs both name and text")
	}
	return a.Name, a.Text, nil
}

// MaxPendingBytes bounds the text typed into a process since its last line
// end that the supervisor keeps. Past it a terminal drops canonical input, and
// any truncation here would read a line the program reads whole as a shorter
// one, so a write that would leave more pending is refused instead.
const MaxPendingBytes = 4096

// pendingAfter is the text typed into a program since its last line end, once
// text is typed after prev: both read as a terminal reads them, everything
// after the last newline that is not continued. A newline a backslash
// continues does not end the line, since a shell joins what follows it to
// what came before, so a line begun in one call and finished in the next is
// judged whole. With no line end, it is all of it.
func pendingAfter(prev, text string) string {
	s := TypedLines(prev + text)
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] != '\n' {
			continue
		}
		n := 0
		for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
			n++
		}
		if n%2 == 0 {
			return s[i+1:]
		}
	}
	return s
}

// MaxPendingPieces bounds how many calls an unfinished line may stand across.
// Every tail of those calls is a reading of the next one, so the number is
// kept to what one terminal line could ever need, and a write that would leave
// more open is refused rather than any of them dropped.
const MaxPendingPieces = 16

// pendingPieces is what was typed into a program since its last line end, one
// piece for each call that left the line open, once text is typed after prev.
// A call that ends the line leaves nothing; one that ends a line and begins
// another leaves what it began, as one piece; one that ends none adds itself.
// The pieces joined are pendingAfter of the same text.
func pendingPieces(prev []string, text string) []string {
	joined := strings.Join(prev, "")
	rest := pendingAfter(joined, text)
	switch {
	case rest == "":
		return nil
	case rest == TypedLines(joined+text):
		return append(slices.Clone(prev), TypedLines(text))
	}
	return []string{rest}
}

// endTheLine is what a refusal for an unfinished line tells the model to do.
// Some text and a newline in one call ends the line whatever it was left at; a
// bare newline does not where the line ends in a backslash, since a shell
// joins what follows it, so that newline would be one more piece.
const endTheLine = "end it with some text and a newline in one call, or type less at once"

// settle is the pieces left once text is typed after prev, or the refusal of
// a write that would leave more than MaxPendingBytes of an unfinished line, or
// more than MaxPendingPieces calls of one. The judging door and the write both
// ask it, so they cannot disagree.
func settle(name string, prev []string, text string) ([]string, error) {
	after := pendingPieces(prev, text)
	if n := len(strings.Join(after, "")); n > MaxPendingBytes {
		return nil, fmt.Errorf("the line typed into %q would be %d bytes with no line end; "+endTheLine, name, n)
	}
	if len(after) > MaxPendingPieces {
		return nil, fmt.Errorf("the line typed into %q would stand open across %d calls with no line end; "+endTheLine, name, len(after))
	}
	return after, nil
}

// readingsOf is what the rules read of text typed after pieces, as a list of
// texts each judged on its own: the call joined to every tail of the pieces,
// all of them first and none last, and for each the line as typed and, where a
// backslash before a newline would make a shell join two lines, the joined
// lines. What is remembered may be stale, since a program can take typed text
// without a line end (a pager's q, a read of one byte), and a stale piece glued
// to the front of a call hides its first word from every rule that anchors on
// a line's leading word, or leaves a quote open over the rest; it may also sit
// in front of a line that really is continued, so a tail that starts after it
// is read as well. A shell does not continue a comment either, so which
// reading is the shell's depends on quoting and comments this does not parse.
// The readings are never joined into one string, because a quote one leaves
// open would swallow the next, and a word any of them shows is judged: a
// prompt, never a gap. With nothing remembered the first two are all there is.
// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
func readingsOf(pieces []string, text string) []string {
	var out []string
	add := func(s string) {
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	var wholes []string
	for i := range pieces {
		wholes = append(wholes, strings.Join(pieces[i:], "")+text)
	}
	wholes = append(wholes, text)
	for _, whole := range wholes {
		typed := TypedLines(whole)
		add(typed)
		add(joinContinued(typed))
	}
	return out
}

// CommandOf is a call to this tool as the approval classifier reads it: ok is
// false for any other tool, gated is whether the call is put to a decision —
// a start, which runs something, and an input, which types into something
// already running; arguments that do not parse count as one, failing closed
// as NeedsApproval does — and c and err are the call's own reading: a start's
// line is its command, an input's is the line the program will read, which is
// what was typed into it since its last line end joined to the text, marked
// typed. It commits nothing: a call is read more than once, and only a write
// changes what was typed. A surface that holds this tool hands it to the
// classifier, which cannot import it.
func (s *Supervisor) CommandOf(name string, args json.RawMessage) (c calltier.Contribution, gated, ok bool, err error) {
	if name != ToolName {
		return calltier.Contribution{}, false, false, nil
	}
	gated = NeedsApproval(args)
	var a toolArgs
	if json.Unmarshal(args, &a) == nil && a.Action == "input" {
		_, text, err := InputSummary(args)
		var pieces []string
		if p, perr := s.get(a.Name); err == nil && perr == nil {
			pieces = p.remainder()
		}
		if err == nil {
			_, err = settle(a.Name, pieces, text)
		}
		// A terminal makes a line end of a carriage return, so the line the
		// rules read has each one as a newline; the bytes written are the
		// text verbatim. Over-reading on a pipe costs a prompt, never a gap.
		// See docs/capabilities/approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow.
		readings := readingsOf(pieces, text)
		c = calltier.Contribution{Typed: true, Earlier: strings.Join(pieces, "")}
		if len(readings) > 0 {
			c.Line, c.Also = readings[0], readings[1:]
		}
		return c, gated, true, err
	}
	_, command, env, err := startParts(args)
	return calltier.Contribution{Line: command, Env: env}, gated, true, err
}
