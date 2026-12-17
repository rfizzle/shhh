package structural

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/receipt/describe"
)

// The how of a bounded answer lives here, beside the tool: output past
// MaxOutputBytes is cut off and not kept anywhere, because this tool is exempt
// from the evidence pipeline, and a common pattern over a whole repository
// runs to hundreds of kilobytes, so the path, the language and the context
// are what bound the answer.
// See docs/capabilities/evidence.md#reduction-is-for-unbounded-output.
//
// The pattern's description names the Go shape that parses as something other
// than the call it was written as, because an empty result from it reads as
// proof there are no call sites and one search is meant to answer the question.
// See docs/capabilities/coding-agent.md#finding-things.
var astGrepTool = llm.Tool{
	Name: AstGrepToolName,
	Description: "Language-aware structural code search with ast-grep. Prefer this over regex search for structural questions " +
		"(find every call of a function, match a syntax shape regardless of formatting). The pattern is code with metavariables, " +
		"e.g. \"foo($$$ARGS)\" or \"if $COND { $$$BODY }\". With rewrite set, returns a PREVIEW diff of the proposed transform — " +
		"it never modifies files; apply changes with edit_file. " +
		"Scope the search to the question: point path at the directory or file that holds the matches and set lang, and leave context off unless the lines around a match are what you need. " +
		"Output past 64 KiB is cut off and lost, so a result that says it was truncated is not every match and a truncated rewrite is not the whole diff: run it again over a narrower path rather than acting on the part you saw.",
	Parameters: json.RawMessage(`{
		"type": "object",
		"properties": {
			"pattern": {"type": "string", "description": "Structural pattern to search for (code with $META and $$$MULTI metavariables). In Go a call written alone with one argument, such as errors.New($A) or fmt.Errorf($$$ARGS), parses as a type conversion and matches nothing: write it inside a function body, \"func _() { errors.New($A) }\", and set selector to \"call_expression\""},
			"selector": {"type": "string", "description": "Syntax node kind inside the pattern that is the actual match, e.g. \"call_expression\"; set it when the pattern wraps the code in more code only so that it parses"},
			"rewrite": {"type": "string", "description": "Optional rewrite template; the result is a preview diff, no file is changed"},
			"lang": {"type": "string", "description": "Language to parse, e.g. \"go\", \"ts\", \"py\" (recommended; inferred from extensions otherwise); it also keeps other languages' files out of the result"},
			"path": {"type": "string", "description": "File or directory to search, relative to the workspace root (default: the workspace root); name the narrowest one that holds the matches"},
			"context": {"type": "integer", "description": "Lines of context to show around each match; each line multiplies the output, so leave it unset unless the surrounding lines are needed"}
		},
		"required": ["pattern"]
	}`),
}

// astGrepReceipt is how an ast_grep call reads: a search. Its output is
// ast-grep's own, with its own context lines, so its count is how many lines
// came back, which is the only thing that is true.
var astGrepReceipt = describe.Describer{Kind: describe.KindSearch, Verb: "search"}

// NoMatches is what ast_grep returns when the pattern matched nothing. It is
// named for the same reason search's and glob's sentences are: anything
// measuring the result has to know that this one line is not one finding.
const NoMatches = "No matches."

type astGrepArgs struct {
	Pattern  string `json:"pattern"`
	Rewrite  string `json:"rewrite"`
	Lang     string `json:"lang"`
	Selector string `json:"selector"`
	Path     string `json:"path"`
	Context  int    `json:"context"`

	// skip are masked directories under the search path, set by the tool and
	// never the model.
	skip []string

	// config is the project file ast-grep is told to read, set by the tool.
	config string
}

// astGrepConfigName and astGrepConfig are the project file ast-grep reads
// instead of the checkout's: no rules and no custom languages.
const (
	astGrepConfigName = "sgconfig.yml"
	astGrepConfig     = "ruleDirs: []\n"
)

// buildAstGrepArgv constructs ast-grep's argv. Invariants: pattern, rewrite,
// lang and selector always ride attached as --flag=value so a leading "-" can never
// inject an option; the search path follows a literal "--" delimiter; and
// -U/--update-all is never passed, so rewrite only ever previews a diff.
func buildAstGrepArgv(a astGrepArgs, searchPath string) []string {
	argv := []string{"run", "--color=never"}
	if a.config != "" {
		argv = append(argv, "--config="+a.config)
	}
	argv = append(argv, "--pattern="+a.Pattern)
	if a.Rewrite != "" {
		argv = append(argv, "--rewrite="+a.Rewrite)
	}
	if a.Lang != "" {
		argv = append(argv, "--lang="+a.Lang)
	}
	if a.Selector != "" {
		argv = append(argv, "--selector="+a.Selector)
	}
	if a.Context > 0 {
		argv = append(argv, "--context="+strconv.Itoa(a.Context))
	}
	for _, g := range a.skip {
		argv = append(argv, "--globs=!"+g)
	}
	return append(argv, "--", searchPath)
}

func (t *Toolset) executeAstGrep(ctx context.Context, raw json.RawMessage) (string, error) {
	var args astGrepArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.Pattern == "" {
		return "", fmt.Errorf("pattern is required")
	}
	searchPath, err := t.resolvePath(args.Path)
	if err != nil {
		return "", err
	}
	args.skip = anyDepthGlobs(searchPath)

	// ast-grep reads a project file and loads the custom-language library it
	// names before it picks a language, so started in the checkout it would run
	// the checkout's code on a read. It starts in a directory of ours holding
	// our own file, and is told to read that one.
	// See docs/capabilities/coding-agent.md#a-search-reads-no-project-file-from-the-checkout.
	dir, err := os.MkdirTemp("", "shhh-astgrep-")
	if err != nil {
		return "", fmt.Errorf("ast_grep could not make its working directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cfg := filepath.Join(dir, astGrepConfigName)
	if err := os.WriteFile(cfg, []byte(astGrepConfig), 0o600); err != nil {
		return "", fmt.Errorf("ast_grep could not write its configuration: %w", err)
	}
	args.config = cfg

	out, err := t.runCappedIn(ctx, AstGrepToolName, dir, buildAstGrepArgv(args, searchPath), MaxOutputBytes)
	if err != nil {
		return "", err
	}
	out = strings.TrimRight(out, "\n")
	if out == "" {
		return NoMatches, nil
	}
	if args.Rewrite != "" {
		out = "Preview only — no file was changed. Apply wanted changes with edit_file.\n\n" + out
	}
	return out, nil
}
