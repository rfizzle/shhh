package structural

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/rfizzle/llm"
	"github.com/rfizzle/shhh/internal/receipt/describe"
	"github.com/rfizzle/shhh/internal/tools"
)

var fdTool = llm.Tool{
	Name: FdToolName,
	Description: "Find files and directories by name with fd: fast, gitignore-aware. Prefer this over shelling out to find or ls pipelines. " +
		"The pattern is a regular expression by default (smart case); set glob for glob syntax or literal for a fixed string. " +
		"Returns matching paths, one per line.",
	Parameters: json.RawMessage(`{
		"type": "object",
		"properties": {
			"pattern": {"type": "string", "description": "Name pattern to match (regex by default). Omit to list everything under path, bounded by limit"},
			"path": {"type": "string", "description": "Directory to search, relative to the workspace root (default: the workspace root)"},
			"extension": {"type": "string", "description": "Only files with this extension, e.g. \"go\" (no leading dot)"},
			"type": {"type": "string", "enum": ["file", "directory"], "description": "Only entries of this type: files or directories"},
			"glob": {"type": "boolean", "description": "Treat pattern as a glob instead of a regex"},
			"literal": {"type": "boolean", "description": "Treat pattern as a fixed string instead of a regex"},
			"ignore_case": {"type": "boolean", "description": "Match case-insensitively (default: smart case)"},
			"hidden": {"type": "boolean", "description": "Include hidden files and directories"},
			"no_ignore": {"type": "boolean", "description": "Include files that .gitignore excludes"},
			"max_depth": {"type": "integer", "description": "Limit directory recursion depth"},
			"limit": {"type": "integer", "description": "Maximum results (default 200, max 500)"}
		}
	}`),
}

// fdReceipt is how an fd call reads: a glob, counted in the paths it found,
// one line each.
var fdReceipt = describe.Describer{Kind: describe.KindSearch, Verb: "glob", Count: tools.CountItems}

type fdArgs struct {
	Pattern    string `json:"pattern"`
	Path       string `json:"path"`
	Extension  string `json:"extension"`
	Type       string `json:"type"`
	Glob       bool   `json:"glob"`
	Literal    bool   `json:"literal"`
	IgnoreCase bool   `json:"ignore_case"`
	Hidden     bool   `json:"hidden"`
	NoIgnore   bool   `json:"no_ignore"`
	MaxDepth   int    `json:"max_depth"`
	Limit      int    `json:"limit"`

	// exclude are flags the tool adds, never the model: the masked
	// directories under the search path.
	exclude []string
}

// buildFdArgv constructs fd's argv. Invariants: the search path rides
// attached as --search-path=<value> — never fd's bare positional, which is
// ambiguous between a pattern and a path — and the pattern always follows a
// literal "--" delimiter, so a leading "-" can never become an option.
func buildFdArgv(a fdArgs, searchPath string) ([]string, error) {
	if a.Glob && a.Literal {
		return nil, fmt.Errorf("glob and literal are mutually exclusive")
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > MaxFindResults {
		limit = MaxFindResults
	}

	argv := []string{"--color=never"}
	switch a.Type {
	case "":
	case "file":
		argv = append(argv, "--type=f")
	case "directory":
		argv = append(argv, "--type=d")
	default:
		return nil, fmt.Errorf("invalid type %q: use \"file\" or \"directory\"", a.Type)
	}
	if a.Extension != "" {
		argv = append(argv, "--extension="+a.Extension)
	}
	if a.Glob {
		argv = append(argv, "--glob")
	}
	if a.Literal {
		argv = append(argv, "--fixed-strings")
	}
	if a.IgnoreCase {
		argv = append(argv, "--ignore-case")
	}
	if a.Hidden {
		argv = append(argv, "--hidden")
	}
	if a.NoIgnore {
		argv = append(argv, "--no-ignore")
	}
	if a.MaxDepth > 0 {
		argv = append(argv, "--max-depth="+strconv.Itoa(a.MaxDepth))
	}
	argv = append(argv, a.exclude...)
	argv = append(argv, "--max-results="+strconv.Itoa(limit))
	argv = append(argv, "--search-path="+searchPath)
	if a.Pattern != "" {
		argv = append(argv, "--", a.Pattern)
	}
	return argv, nil
}

func (t *Toolset) executeFd(ctx context.Context, raw json.RawMessage) (string, error) {
	var args fdArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	searchPath, err := t.resolvePath(args.Path)
	if err != nil {
		return "", err
	}
	args.exclude = fdExcludes(searchPath)
	argv, err := buildFdArgv(args, searchPath)
	if err != nil {
		return "", err
	}
	out, err := t.run(ctx, FdToolName, argv)
	if err != nil {
		return "", err
	}
	// The cap is fd's, so it is judged on what fd returned, before the lines
	// the mask drops: a listing the filter shortens is still cut.
	returned := strings.Count(strings.TrimRight(out, "\n"), "\n") + 1
	if strings.TrimSpace(out) == "" {
		returned = 0
	}
	out = strings.TrimRight(t.unmasked(out), "\n")
	if out == "" {
		// fd and glob ask the same question of a tree, so a fruitless one is
		// answered in the same words — and in one place, because anything
		// measuring a result has to recognise the sentence to keep from
		// counting it as a path.
		return tools.NoFilesMatched, nil
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > MaxFindResults {
		limit = MaxFindResults
	}
	if returned >= limit {
		out += fmt.Sprintf("\n… (results capped at %d; narrow the pattern or path to see more)", limit)
	}
	return out, nil
}
