package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rfizzle/llm"
	llmattachment "github.com/rfizzle/llm/attachment"
	"github.com/rfizzle/shhh/internal/attachment"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/receipt/describe"
)

type Definition struct {
	Tool    llm.Tool
	Execute func(ctx context.Context, args json.RawMessage) (string, error)
	// Receipt is how a call to the tool reads on a receipt. It sits beside
	// the schema rather than in it: no model reads it.
	Receipt describe.Describer
}

// The read-only tool names. They are constants because two other decisions
// are made by name: the reduction pipeline asks which results are already
// bounded (SelfBounding), and the mutation rail asks which are not.
const (
	ReadFileName      = "read_file"
	ListDirectoryName = "list_directory"
	SearchName        = "search"
	GlobName          = "glob"
)

func ReadOnly() []Definition { return shared.ReadOnly() }

// ReadOnly with r as the record a read files what it showed in. Only read_file
// shows the model a file, so it is the only definition the owner reaches for
// that; search files the paths its answer names, which is what the editor's
// list of files is checked against (seen.go); query and sqlite reach it for the evidence store a cut answer keeps
// the rest of itself in, which belongs to the same owner.
func (r *Recorder) ReadOnly() []Definition {
	read := readFile
	read.Execute = r.executeReadFile
	q := query
	q.Execute = r.executeQuery
	db := sqliteTool
	db.Execute = r.executeSqlite
	find := search
	find.Execute = r.executeSearch
	return []Definition{read, listDirectory, find, globFiles, q, db, documentSymbol}
}

// SelfBounding reports whether a tool already bounds its own output.
//
// Every tool named here has a cap in limits.go chosen for the shape of what
// it returns, and a truncation notice that says how to continue past it. A
// second, shape-blind reduction on top of that is not a saving: it takes a
// result the tool sized deliberately and cuts a head and a tail out of it,
// dropping the middle of a file the model was told to read in one call. The
// reduction pipeline exists for output nothing else bounds — a command's, a
// server's, a page's — and that is the only place it earns its cost.
//
// It answers only for the tools in this package, and it is not the whole
// list. A language server's outline, an fd search and a git blame over the
// window the model asked for are all bounded by the tool that returned them
// and all invisible from here; a surface declares those to the pipeline as
// it registers them, which is the only place that knows which of them this
// session has. A tool answering here is one that exists in every session.
// See docs/capabilities/evidence.md#reduction-is-for-unbounded-output.
func SelfBounding(name string) bool {
	switch name {
	case ReadFileName, ListDirectoryName, SearchName, GlobName, QueryName, SqliteName, DocumentSymbolName:
		return true
	}
	return false
}

// skipWalk reports whether a directory is one no tool walks into. glob,
// search and list_directory all skip the same three, so they say so in one
// place: a directory missing from one of the three lists is a tool that
// floods its own cap with objects nobody asked for.
//
// Being hidden is not on the list, and .git is here because of that: every
// walk in this package sees dotfiles, and search tells ripgrep to see them
// too, so what keeps a repository's object database out of an answer is this
// name and ripgrep's matching glob rather than the leading dot.
func skipWalk(name string) bool {
	return name == ".git" || name == "node_modules" || name == "vendor"
}

// walkIgnore carries the .gitignore rules down a filepath.WalkDir.
//
// Every reader that walks a tree honours them, because a build directory git
// refuses to look at is not an answer to "where does this live" — and because
// search already behaves this way wherever ripgrep is installed, which made
// the same question return different trees on two machines. The rules are
// resolved per directory rather than once at the root: a nested .gitignore
// applies inside its own directory and nowhere else.
//
// WalkDir hands a directory over before anything inside it, so a directory's
// rules can always be built from its parent's, which is what the map holds.
// Rules above the walk's root are not read: a root the caller named is one
// they have already decided to look in.
// See docs/capabilities/coding-agent.md#what-git-will-not-look-at-the-agent-does-not-offer.
type walkIgnore struct {
	root  string
	rules map[string]project.Ignore
}

func newWalkIgnore(root string) *walkIgnore {
	root = filepath.Clean(root)
	return &walkIgnore{
		root:  root,
		rules: map[string]project.Ignore{root: project.LoadIgnore(root)},
	}
}

// dir records the rules inside p and reports whether p itself is ignored. The
// walk's own root never is.
func (w *walkIgnore) dir(p string) bool {
	if p == w.root {
		return false
	}
	parent := w.rules[filepath.Dir(p)]
	if parent.Ignored(p, true) {
		return true
	}
	w.rules[p] = parent.Descend(p)
	return false
}

// file reports whether the file at p is ignored.
func (w *walkIgnore) file(p string) bool {
	return w.rules[filepath.Dir(p)].Ignored(p, false)
}

func Definitions() []llm.Tool {
	defs := ReadOnly()
	tools := make([]llm.Tool, len(defs))
	for i, d := range defs {
		tools[i] = d.Tool
	}
	return tools
}

// ExecCommandName is the tool the chat UI intercepts for user approval; it is
// deliberately not executable through Execute.
const ExecCommandName = "execute_command"

// What the description has to say, and why it is four times the length it
// used to be.
//
// It used to say that the command is approved and that stdout, stderr and an
// exit code come back — 203 bytes, against `process`'s 1,200. Everything else the harness enforces the model had to discover by
// spending a round on it: that every call is its own shell, so `cd sub` and
// the build that follows it have to be one command line; that a command still
// printing at the session's ceiling is moved to the background rather than
// killed, so its output stops arriving here and starts arriving through
// `process`; that a long result comes back as its two ends with the whole of
// it in the evidence store, so the missing middle is a call away rather than
// a re-run with a pipe into `tail`; and that a server or a watcher belongs in
// `process` from the start, because started here it is a command that never
// returns.
//
// It opens by saying what a command is for, and which built-in tool does
// each of the file jobs a shell gets used for instead — naming the shell
// idiom each replaces, since the idiom is what the model was about to type.
// A read through a command is a card or a classifier round, and a piped one
// is refused in a read-only session; the readers are neither. Every tool it
// names is one every session registers beside this one, which is why fd,
// ast-grep and the language server are not in it: those have toolbox lines
// of their own, written only where they exist.
// See docs/capabilities/coding-agent.md#the-built-in-tools-come-before-the-shell.
//
// What contains the commands and whether they can reach the network is the
// one fact that is not the same in two sessions, so it is not here: it is
// resolved per session and stated in the prompt beside the working scope.
// See docs/capabilities/containment.md#the-model-is-told-what-its-commands-run-under.
func ExecCommandTool() llm.Tool { return execCommandTool(true) }

// ExecCommandToolNoEdits is the definition for an agent that holds commands
// and not the edit tools — a profile granted execute and not write. Told to
// edit with a tool it does not have, it calls one that is not there; its
// commands are its only way to change a file, and its prompt says so.
func ExecCommandToolNoEdits() llm.Tool { return execCommandTool(false) }

// execCommandReceipt is how a command the model asked for reads: a run. It
// is declared beside the two definitions rather than in a Definition because
// neither is one: the approval path runs the command, not Execute.
var execCommandReceipt = describe.Describer{Kind: describe.KindRun, Verb: "run",
	Does: "one shell command"}

func execCommandTool(edits bool) llm.Tool {
	jobs := "It is for building, testing and running programs, not for working with files: " +
		"read a file, a range of it or its end with read_file (not cat, head, tail or wc), " +
		"find text with search (not grep or rg), find files by name with glob (not find or ls -R), " +
		"and read JSON, YAML, TOML, CSV or a SQLite database with query or sqlite (not jq, yq or sqlite3)"
	if edits {
		jobs += ", and change a file or add to its end with edit_file (not sed -i, a heredoc or >>). " +
			"The readers run without an approval in every mode, and an edit is decided as the diff it makes rather than as a command line to judge. "
	} else {
		jobs += ". The readers run without an approval in every mode. "
	}
	return llm.Tool{
		Name: ExecCommandName,
		Description: "Run a shell command in the user's working directory and return its combined stdout/stderr and exit code. " +
			jobs +
			"Whether it runs straight away or is shown to the user for approval first is the session's permission mode's to decide; a declined call returns an error result. " +
			"Each call is a fresh shell: a cd, a shell variable or a source does not carry to the next one, so chain what depends on it into one command line. " +
			"A command still running at the session's time limit is moved to the background as a named process rather than killed, and the result says so. " +
			"A pipeline ending in a filter such as tail, grep -c, sort or wc prints nothing until it ends, so a long one is started with the process tool. " +
			"Output over 4KB comes back as its head and tail with the whole of it stored as evidence; the evidence tool reads the rest. " +
			"Anything meant to keep running — a server, a watcher, a log tail — belongs in the process tool instead, which is where its output, its input and its stop live; a command of that kind is refused with a redirect there.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"command": {"type": "string", "description": "The shell command to run"}
			},
			"required": ["command"]
		}`),
	}
}

// DefinitionsWithExec returns the read-only tool definitions plus the
// user-approved execute_command tool.
func DefinitionsWithExec() []llm.Tool {
	return append(Definitions(), ExecCommandTool())
}

// Execute dispatches an auto-run tool call. Only read-only tools are
// reachable here: mutating tools (Mutating) and execute_command must go
// through user approval and are deliberately unknown to this path.
func Execute(ctx context.Context, name string, args json.RawMessage) (string, error) {
	return shared.Execute(ctx, name, args)
}

// Execute dispatching into r's record, which is what an owner that does not
// share the process's record hands the executor chain.
func (r *Recorder) Execute(ctx context.Context, name string, args json.RawMessage) (string, error) {
	for _, d := range r.ReadOnly() {
		if d.Tool.Name == name {
			return d.Execute(ctx, args)
		}
	}
	return "", UnknownTool(name, ReadOnlyNames())
}

// ReadOnlyNames is the auto-run set, in the order Execute searches it.
func ReadOnlyNames() []string {
	defs := ReadOnly()
	names := make([]string, len(defs))
	for i, d := range defs {
		names[i] = d.Tool.Name
	}
	return names
}

// maxUnknownToolNames bounds the list of names an unknown-tool error carries.
// A session with a language server, the structural binaries and two MCP
// servers registers something like forty tools, and the whole set spelled out
// is the better part of a kilobyte in a result whose only job is to redirect
// one call. Six hundred bytes is around forty names at this codebase's
// average, so the bound is reached by the sessions that have most of a
// toolset rather than by ordinary ones, and what is dropped is counted.
const maxUnknownToolNames = 600

// UnknownTool is the error a call to a name nothing registered gets, at every
// place that can give one: the auto-run dispatch, and the surface that
// offered only part of the toolset. It names what is registered because the
// caller holds that list and the model is otherwise left guessing — a model
// that called `bash` guesses `shell` next, and the round it spends doing that
// buys nothing the answer could not have carried.
//
// The names are sorted so two sessions with the same toolset give the same
// sentence, and bounded so the answer stays a line rather than a catalogue.
func UnknownTool(name string, registered []string) error {
	if len(registered) == 0 {
		return fmt.Errorf("unknown tool: %s", name)
	}
	sorted := append([]string{}, registered...)
	sort.Strings(sorted)
	// Whole names only. A bound applied to the joined string would cut one
	// in half, and a half-name is worse than a missing one: it is a name the
	// model can call.
	var b strings.Builder
	listed := 0
	for _, n := range sorted {
		if b.Len()+len(n)+2 > maxUnknownToolNames {
			break
		}
		if listed > 0 {
			b.WriteString(", ")
		}
		b.WriteString(n)
		listed++
	}
	if listed == 0 {
		return fmt.Errorf("unknown tool: %s", name)
	}
	list := b.String()
	if listed < len(sorted) {
		list = fmt.Sprintf("%s, … and %d more", list, len(sorted)-listed)
	}
	return fmt.Errorf("unknown tool: %s (registered: %s)", name, list)
}

// What a description tells a model to do.
//
// This one used to lead with "Large files are truncated with a notice; use
// start_line/end_line to page through the rest", and paging was what it got:
// sessions reading twenty and forty line windows out of files well under the
// cap, a round apiece. Nothing was wrong with the tool — MaxReadFileLines is
// two thousand — but the salient sentence of a description is the
// instruction, and that sentence described the exception. The common case
// leads now, and paging is what it actually is: how to continue through a
// file the tool has already told you it could not finish.
//
// It also used to send a file past the ceiling to "a command", and the end
// of a log, a file's size and a document's headings were read that way —
// `tail`, `wc` and `grep '^#'`, each a card or a classifier round. tail_lines,
// the size line and the over-ceiling answer take those here.
// See docs/capabilities/coding-agent.md#finding-things.
var readFile = Definition{
	Receipt: describe.Describer{Kind: describe.KindRead, Verb: "read", Count: countRead,
		Does: "one file, or a run of its lines"},
	Tool: llm.Tool{
		Name: ReadFileName,
		Description: "Read the contents of a file. Each line is returned as `<line number>\t<text>`; the number is a reading aid, not part of the file. " +
			"Read the whole file by default — it is one call, and reading it in small windows is not cheaper. " +
			"start_line/end_line are for continuing through a file too large to return at once, which the result says explicitly when it happens; tail_lines reads the end of a file, such as a log's last entries, numbered as in the file. " +
			"A result that shows part of a file opens with a line giving the whole file's line and byte count. " +
			"An entry inside a .zip, .jar, .tar, .tar.gz or .tgz archive is read as `archive.zip!/path/in/it`, and a .gz file as the text it decompresses to — nothing is extracted, one call decompresses at most 10 MB, and an archive inflating past 100 to 1 is refused. " +
			"A file over the size ceiling is answered with its size, its line count and, for Markdown, its headings instead of its contents — search it for what you need, or read its end with tail_lines — and a binary file comes back as a one-line notice of what it is, images attached where the model can see one.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"path": {"type": "string", "description": "Absolute or relative file path to read"},
				"start_line": {"type": "integer", "description": "Optional 1-based start line"},
				"end_line": {"type": "integer", "description": "Optional 1-based end line (inclusive)"},
				"tail_lines": {"type": "integer", "description": "Optional: read only the last N lines of the file, numbered as in the file — the end of a log or a list. Give it without start_line/end_line"}
			},
			"required": ["path"]
		}`),
	},
	// Execute is filled in by ReadOnly, which is where the record a read
	// files what it showed in is known.
}

type readFileArgs struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	// TailLines is a pointer so an explicit zero is refused rather than read
	// as the argument being absent.
	TailLines *int `json:"tail_lines"`
}

func (r *Recorder) executeReadFile(_ context.Context, raw json.RawMessage) (string, error) {
	var args readFileArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.Path == "" {
		return "", fmt.Errorf("path is required")
	}
	tail := 0
	if args.TailLines != nil {
		if args.StartLine > 0 || args.EndLine > 0 {
			return "", fmt.Errorf("tail_lines reads the end of the file on its own; give it without start_line/end_line")
		}
		if *args.TailLines < 1 {
			return "", fmt.Errorf("tail_lines must be at least 1")
		}
		tail = *args.TailLines
	}

	// An archive's entry and a .gz are read as the text they hold, which is
	// not the file on disk: neither is recorded as seen. A record of the
	// entry's bytes under the archive's path, or of the decompressed text
	// under the .gz's, would be a fingerprint of content the file does not
	// have — every later write to it refused as stale, or worse, a whole
	// read vouching for a file the model never saw.
	opened := args.Path
	if archive, _, ok := splitArchivePath(args.Path); ok {
		opened = archive
	}
	if err := refuseSecret(opened); err != nil {
		return "", err
	}
	var data []byte
	var notice string
	var err error
	onDisk := false
	if archive, entry, ok := splitArchivePath(args.Path); ok {
		data, notice, err = readArchiveEntry(archive, entry)
	} else if isGzipFile(args.Path) {
		data, notice, err = readGzipForModel(args.Path)
	} else {
		data, notice, err = readForModel(args.Path, tail)
		onDisk = true
	}
	if err != nil {
		return "", err
	}
	if notice != "" {
		// Nothing was shown, so nothing is recorded as seen: a mutation
		// built on a notice is a mutation built on nothing.
		return notice, nil
	}
	windowed := args.StartLine > 0 || args.EndLine > 0 || tail > 0

	// The text after the last newline is a line; the empty string after a
	// final newline is not one, and numbering it would give the file a line
	// it does not have — and a tail read a blank last line.
	lines := strings.Split(string(data), "\n")
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	total := len(lines)
	start := 1
	end := total
	if args.StartLine > 0 || args.EndLine > 0 {
		if args.StartLine > 1 {
			start = args.StartLine
		}
		if args.EndLine > 0 && args.EndLine < end {
			end = args.EndLine
		}
		if start > total {
			return "", fmt.Errorf("start_line %d exceeds file length (%d lines)", start, total)
		}
		if end < start {
			return "", fmt.Errorf("end_line %d is before start_line %d", end, start)
		}
	}
	if tail > 0 && tail < total {
		start = total - tail + 1
	}

	var content string
	var truncated bool
	if tail > 0 {
		start, content, truncated = tailWindow(lines, start, end)
	} else {
		content, truncated = headWindow(lines[start-1 : end])
	}
	shown := strings.Count(content, "\n") + 1
	lastLine := start + shown - 1
	// Number after the caps, never before: MaxReadFileBytes is a budget for
	// the file, and spending part of it on the numbering would mean a reader
	// asking for a whole file got less of one than limits.go promises.
	content = numberLines(content, start)
	switch {
	case truncated && tail > 0:
		content += fmt.Sprintf("\n… (cut: showing the last %d lines, %d-%d of %d; read the lines before with start_line/end_line)", shown, start, lastLine, total)
	case truncated:
		content += fmt.Sprintf("\n… (truncated: showing lines %d-%d of %d; call read_file again with start_line=%d to continue)", start, lastLine, total, lastLine+1)
	}
	if windowed || truncated {
		content = sizeLine(args.Path, lineCount(data), int64(len(data)), start, lastLine) + "\n" + content
	}

	// What the model has now been shown, so a later mutation can tell a
	// change from a clobber (seen.go). The fingerprint is of the whole file
	// even for a windowed read — the question a mutation asks is whether the
	// file moved, and a window is still a reading of the file it came from.
	// A tail read is a window whatever it covered: it was asked for the end,
	// and a whole-file write built on it is built on the end.
	if onDisk {
		r.noteShown(args.Path, data, !windowed && !truncated)
	}

	return content, nil
}

// headWindow joins the lines a read shows, cutting at the end to the line and
// byte caps.
func headWindow(selected []string) (string, bool) {
	truncated := false
	if len(selected) > MaxReadFileLines {
		selected = selected[:MaxReadFileLines]
		truncated = true
	}
	content := strings.Join(selected, "\n")
	if cut, wasCut := TruncateOutput(content, MaxReadFileBytes); wasCut {
		// Drop the trailing partial line so the paging notice counts whole
		// lines — unless the cut landed inside the only line we have.
		if i := strings.LastIndexByte(cut, '\n'); i > 0 {
			cut = cut[:i]
		}
		content = cut
		truncated = true
	}
	return content, truncated
}

// tailWindow is headWindow for a read of the end: when the lines asked for
// are over either cap, what is dropped is the lines at the front, because the
// end is what was asked for. It returns the first line it kept.
func tailWindow(lines []string, start, end int) (int, string, bool) {
	truncated := false
	if end-start+1 > MaxReadFileLines {
		start = end - MaxReadFileLines + 1
		truncated = true
	}
	size := 0
	first := end + 1
	for i := end; i >= start; i-- {
		add := len(lines[i-1])
		if i < end {
			add++
		}
		if size+add > MaxReadFileBytes {
			truncated = true
			break
		}
		size += add
		first = i
	}
	if first > end {
		// The last line alone is over the byte cap: show its head, which is
		// all of it a reader can be pointed back to.
		cut, _ := TruncateOutput(lines[end-1], MaxReadFileBytes)
		return end, cut, true
	}
	return first, strings.Join(lines[first-1:end], "\n"), truncated
}

// readCeiling is MaxReadFileSize as read_file applies it. It is a variable so
// a test can put a file past it without writing ten megabytes.
var readCeiling int64 = MaxReadFileSize

// tailBlock is how far each step of a tail read past the ceiling seeks back.
const tailBlock = 64 << 10

// tailOverCeiling is a tail read of a file past the read ceiling: the last
// lines, read back from the end a block at a time until the read holds n of
// them or more than a result can carry, and numbered from the file's line
// count — the one streaming pass the over-ceiling answer already pays for,
// which is also what the size line states. Everything is read out of the
// first size bytes, the file as it was statted, so a log still being written
// is counted and quoted as one file rather than numbered against lines that
// arrived between the two.
//
// A file too large for the count to finish (MaxScanBytes) has no line number
// to give its end, and is answered as any other file past the ceiling is.
// See docs/capabilities/coding-agent.md#the-readers-refuse-before-they-spend.
func tailOverCeiling(path string, f io.ReaderAt, size int64, n int) (string, error) {
	o, err := scanFile(io.NewSectionReader(f, 0, size), IsMarkdown(path))
	if err != nil {
		return "", fmt.Errorf("cannot read file: %w", err)
	}
	if o.partial {
		return overCeilingAnswer(path, o, size), nil
	}
	total := o.lines

	// Read back until the text after the first newline held is n whole
	// lines, or until it is past the byte cap, where tailWindow would drop
	// anything further back anyway. The final newline ends the last line
	// rather than starting an empty one after it.
	var buf, body []byte
	pos := size
	for pos > 0 {
		step := min(int64(tailBlock), pos)
		pos -= step
		chunk := make([]byte, step)
		if _, err := f.ReadAt(chunk, pos); err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("cannot read file: %w", err)
		}
		buf = append(chunk, buf...)
		body = bytes.TrimSuffix(buf, []byte{'\n'})
		if bytes.Count(body, []byte{'\n'}) >= n || len(body) > MaxReadFileBytes {
			break
		}
	}
	if last := body[bytes.LastIndexByte(body, '\n')+1:]; len(last) > MaxReadFileBytes {
		// The last line alone is longer than a result holds, and a read that
		// seeks from the end may never reach where it starts. Its end is what
		// a tail read asked for, so its end is what is shown, cut to a
		// character boundary.
		last = last[len(last)-MaxReadFileBytes:]
		for len(last) > 0 && !utf8.RuneStart(last[0]) {
			last = last[1:]
		}
		return fmt.Sprintf("%s\n%s\n… (cut: line %s is longer than one result holds; showing its last %s bytes. The file is over the read ceiling, so search it for the lines before)",
			sizeLine(path, total, size, total, total), numberLines(string(last), total), commas(total), commas(len(last))), nil
	}
	if pos > 0 {
		// The text before the first newline held is the tail of a line that
		// starts further back: not a line this read can show whole. There is
		// a newline, since the last line is within the cap and the read
		// went past it.
		body = body[bytes.IndexByte(body, '\n')+1:]
	}

	lines := strings.Split(string(body), "\n")
	held := len(lines)
	first, content, truncated := tailWindow(lines, max(1, held-n+1), held)
	// Asked for more lines than the read could hold, and the file has lines
	// before the ones held: that is a cut as much as tailWindow's own.
	truncated = truncated || (n > held && total > held)
	firstLine := total - held + first
	shown := strings.Count(content, "\n") + 1
	lastLine := firstLine + shown - 1
	out := sizeLine(path, total, size, firstLine, lastLine) + "\n" + numberLines(content, firstLine)
	if truncated {
		out += fmt.Sprintf("\n… (cut: showing the last %d lines, %d-%d of %d. The file is over the read ceiling, so search it for the lines before)", shown, firstLine, lastLine, total)
	}
	return out, nil
}

// notRegular refuses a path that is neither a regular file nor a directory,
// naming what it is, and every reader that opens a path asks it first with
// the stat it already took. Opening a named pipe blocks until a writer comes
// and nothing bounds that wait; a socket or a device has no contents a reader
// could quote either.
func notRegular(path string, info fs.FileInfo) error {
	mode := info.Mode()
	if mode.IsRegular() || mode.IsDir() {
		return nil
	}
	kind := "special file"
	switch {
	case mode&fs.ModeNamedPipe != 0:
		kind = "named pipe"
	case mode&fs.ModeSocket != 0:
		kind = "socket"
	case mode&fs.ModeDevice != 0:
		kind = "device"
	}
	return fmt.Errorf("%s is a %s, not a regular file; name a file", path, kind)
}

// readForModel opens a file on read_file's behalf: the size ceiling and the
// binary sniff both happen here, before the file is read whole, and either
// can end the call without its contents.
//
// Neither is an error. "This is a PNG" is a complete answer to what was
// asked, and an error there invites the retry with a smaller range — the same
// call again, for a file that has no lines. A text file past the ceiling is
// answered with what it is — its size, its line count and a Markdown file's
// headings, taken in one streaming pass — because a bare refusal was answered
// with `wc` and `grep '^#'`, which is the same pass run as a command. It
// still says that a narrower range will not help, so the next call is not the
// same call scoped smaller.
//
// The end of such a file is the exception, because reading it costs a seek
// and not the file: a tail read (tail > 0) past the ceiling is answered by
// tailOverCeiling rather than by the size and outline. Either way the answer
// comes back as the notice, so nothing past the ceiling is recorded as seen.
// See docs/capabilities/coding-agent.md#the-readers-refuse-before-they-spend.
func readForModel(path string, tail int) (data []byte, notice string, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, "", fmt.Errorf("cannot read file: %w", err)
	}
	if info.IsDir() {
		return nil, "", fmt.Errorf("%s is a directory; list_directory is the tool for one", path)
	}
	if err := notRegular(path, info); err != nil {
		return nil, "", err
	}

	f, err := openJudged(path)
	if err != nil {
		return nil, "", fmt.Errorf("cannot read file: %w", err)
	}
	defer f.Close()
	if err := refuseOpened(f, path); err != nil {
		return nil, "", err
	}

	head := make([]byte, SniffBytes)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, "", fmt.Errorf("cannot read file: %w", err)
	}
	head = head[:n]
	if mediaType, text := sniffText(head); !text {
		if archiveKindOf(path) != notArchive {
			return nil, archiveNotice(path, info.Size()), nil
		}
		return nil, binaryNotice(path, mediaType, head, f, info.Size()), nil
	}
	if info.Size() > readCeiling {
		if tail > 0 {
			notice, err := tailOverCeiling(path, f, info.Size(), tail)
			return nil, notice, err
		}
		notice, err := overCeiling(path, io.MultiReader(bytes.NewReader(head), f), info.Size())
		return nil, notice, err
	}

	rest, err := io.ReadAll(f)
	if err != nil {
		return nil, "", fmt.Errorf("cannot read file: %w", err)
	}
	return append(head, rest...), "", nil
}

// sniffText reports what a file's opening bytes are, and whether they are
// text a reader can return as lines.
//
// Both halves of the test earn their place. The content sniffer names the
// file — "image/png" tells the model to stop reaching for this tool, where
// "binary" tells it nothing — but it reads only the first 512 bytes, so a
// file that opens with a page of text and continues as bytes passes it. The
// NUL scan over the whole sniffed window is what catches that one, and it is
// git's own rule, so a file this calls binary is one git, search and the
// diffs all call binary too.
func sniffText(head []byte) (mediaType string, text bool) {
	mediaType = http.DetectContentType(head)
	if i := strings.IndexByte(mediaType, ';'); i >= 0 {
		mediaType = strings.TrimSpace(mediaType[:i])
	}
	return mediaType, strings.HasPrefix(mediaType, "text/") && !bytes.ContainsRune(head, 0)
}

// binaryNotice is the whole result for a file that has no text to return: one
// line naming what it is and how big it is. An image is also left for the
// dispatcher to carry as an attachment, so a model that can see one is shown
// the file instead of being told about it.
//
// The notice is the key the bytes are collected by, so it is built after the
// attempt to attach and says which of the two happened. Claiming an image was
// attached when the read failed would leave the model waiting for a picture
// that is not coming.
func binaryNotice(path, mediaType string, head []byte, rest io.Reader, size int64) string {
	name := filepath.Base(path)
	if att, ok := imageAttachment(name, mediaType, head, rest, size); ok {
		notice := fmt.Sprintf("%s is an image (%s, %s), attached to this result for models that can see one; it has no text to return.",
			path, mediaType, attachment.HumanSize(int(size)))
		attachment.NoteResult(notice, att)
		return notice
	}
	return fmt.Sprintf("%s is a binary file (%s, %s); read_file returns text and there is none in it. Search it, or read part of it with a command, if you need what is inside.",
		path, mediaType, attachment.HumanSize(int(size)))
}

// imageAttachment reads the rest of an image and classifies it the way a
// pasted or dragged-in file is classified, so there is one answer to what
// shhh can put in front of a model. A format no provider takes, or a file
// past the attachment ceiling, is not an image as far as this is concerned:
// it is bytes, and the notice says so.
func imageAttachment(name, mediaType string, head []byte, rest io.Reader, size int64) (llmattachment.Attachment, bool) {
	if !strings.HasPrefix(mediaType, "image/") || size > attachment.MaxBytes {
		return llmattachment.Attachment{}, false
	}
	tail, err := io.ReadAll(rest)
	if err != nil {
		return llmattachment.Attachment{}, false
	}
	att, err := attachment.FromBytes(name, append(head, tail...))
	if err != nil || att.Kind != llmattachment.Image {
		return llmattachment.Attachment{}, false
	}
	return att, true
}

// numberLines prefixes each line with its 1-based number in the file and a
// tab, so a reader can cite file:line without counting and can point an edit
// at the right place. The separator is a tab because the prefix has to be
// unambiguously strippable from a line of source that may start with
// anything — including spaces.
func numberLines(content string, start int) string {
	lines := strings.Split(content, "\n")
	var b strings.Builder
	b.Grow(len(content) + len(lines)*6)
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strconv.Itoa(start + i))
		b.WriteByte('\t')
		b.WriteString(line)
	}
	return b.String()
}

var listDirectory = Definition{
	Receipt: describe.Describer{Kind: describe.KindRead, Verb: "read", Count: CountItems,
		Does: "a directory's entries"},
	Tool: llm.Tool{
		Name: ListDirectoryName,
		Description: "List files and directories at a given path. Returns one entry per line with type prefix (file: or dir:), and each file's size after a tab, so a file can be sized before it is opened. " +
			"Reports .git, node_modules and vendor without descending into them, and leaves out anything .gitignore names — " +
			"list an ignored directory by naming it directly if you need to see inside it. " +
			"A .zip, .jar, .tar, .tar.gz or .tgz file lists like a directory — its entries with their decompressed sizes, depth applying, `archive.zip!/dir` for one directory in it — and an archive inside it is listed, not opened.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"path": {"type": "string", "description": "Directory path to list"},
				"depth": {"type": "integer", "description": "Optional max recursion depth (default 1, max 3)"}
			},
			"required": ["path"]
		}`),
	},
	Execute: executeListDirectory,
}

type listDirectoryArgs struct {
	Path  string `json:"path"`
	Depth int    `json:"depth"`
}

func executeListDirectory(ctx context.Context, raw json.RawMessage) (string, error) {
	var args listDirectoryArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.Path == "" {
		return "", fmt.Errorf("path is required")
	}
	if args.Depth < 1 {
		args.Depth = 1
	}
	if args.Depth > 3 {
		args.Depth = 3
	}

	listed := args.Path
	if archive, _, ok := splitArchivePath(args.Path); ok {
		listed = archive
	}
	if err := refuseSecret(listed); err != nil {
		return "", err
	}

	var lines []string
	var err error
	if archive, inner, ok := splitArchivePath(args.Path); ok {
		lines, err = listArchive(archive, inner, args.Depth)
	} else if info, statErr := os.Stat(args.Path); statErr == nil && info.Mode().IsRegular() && archiveKindOf(args.Path) != notArchive {
		lines, err = listArchive(args.Path, "", args.Depth)
	} else {
		err = walkDir(ctx, args.Path, "", args.Depth, project.LoadIgnore(args.Path), &lines)
	}
	if err != nil {
		return "", err
	}
	if len(lines) > MaxListEntries {
		lines = lines[:MaxListEntries]
		return strings.Join(lines, "\n") + fmt.Sprintf("\n… (truncated at %d entries; list a subdirectory or use a smaller depth to see more)", MaxListEntries), nil
	}
	return strings.Join(lines, "\n"), nil
}

// walkDir lists one directory, carrying the ignore rules gathered on the way
// down. An ignored entry is left out entirely rather than named and not
// entered: .git is skipped because descending into it is expensive, and the
// reader still wants to know it is there, but a path git refuses to see is
// not part of the answer at all.
func walkDir(ctx context.Context, base, prefix string, depth int, rules project.Ignore, lines *[]string) error {
	if depth < 1 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Join(base, prefix)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("cannot list directory: %w", err)
	}
	secret := newSecretGuard()
	for _, e := range entries {
		rel := filepath.Join(prefix, e.Name())
		full := filepath.Join(base, rel)
		if rules.Ignored(full, e.IsDir()) || secret.skips(full, e) {
			continue
		}
		if e.IsDir() {
			*lines = append(*lines, "dir: "+rel)
			// The directory is named but not entered. Descending into .git
			// spent most of a 500-entry budget on object shards — a listing
			// the reader then had to narrow by hand, one wasted round for a
			// question nobody asked.
			if depth > 1 && !skipWalk(e.Name()) {
				_ = walkDir(ctx, base, rel, depth-1, rules.Descend(full), lines)
				if err := ctx.Err(); err != nil {
					return err
				}
			}
		} else {
			*lines = append(*lines, "file: "+rel+entrySize(e))
		}
	}
	return nil
}

// entrySize is what a listing says of a file's size: a tab and the size, from
// the stat the walk already has, or nothing for an entry that is not a
// regular file. It is the size and not the line count because a line count is
// a read of every file listed, and a listing of five hundred entries would
// cost five hundred reads to answer a question about one of them; read_file's
// first line gives the lines of a file somebody opens. The tab is the
// separator because a path can hold a space and cannot usefully hold a tab.
// See docs/capabilities/coding-agent.md#finding-things.
func entrySize(e fs.DirEntry) string {
	if !e.Type().IsRegular() {
		return ""
	}
	info, err := e.Info()
	if err != nil {
		return ""
	}
	return "\t" + llmattachment.HumanSize(int(info.Size()))
}
