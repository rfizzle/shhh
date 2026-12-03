package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Catalog is every server definition a session opened in one directory can
// see, user scope and project scope together, and the diagnostics for the
// ones that could not be read. Reading is lenient the way the skills
// catalog is: a definition that cannot load is named here, never a reason
// the session does not start, because a project file arrived with a clone
// and the person opening the session may not have written it
// (docs/capabilities/mcp.md#a-checkout-cannot-start-a-process).
type Catalog struct {
	Servers     []Definition
	Diagnostics []string
}

// Len is how many servers loaded.
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.Servers)
}

// Find returns the server with the given name.
func (c *Catalog) Find(name string) (Definition, bool) {
	if c == nil {
		return Definition{}, false
	}
	for _, d := range c.Servers {
		if d.Name == name {
			return d, true
		}
	}
	return Definition{}, false
}

// JSONFileName is the cross-harness catalog file: a `mcpServers` object,
// the shape every MCP-speaking client documents and every vendor README
// prints, so a definition pasted from one works here as it is.
const JSONFileName = "mcp.json"

// ProjectFiles are the project-scope catalog files, relative to the
// repository root, in the order they are read. `.mcp.json` at the root is
// the name other harnesses look for; `.shhh/mcp.json` is shhh's own.
var ProjectFiles = []string{
	filepath.Join(".shhh", JSONFileName),
	"." + JSONFileName,
}

// Discover assembles the catalog: user-scope definitions the caller already
// holds (from the config file), the JSON catalog in each user directory, and
// the project files under root, the checkout's root as the caller's trust
// reading names it, or none where root is "". The caller names it so the
// files read are the files the answer digested. A project definition
// shadows a user one of the same name, the precedence every other harness
// applies and the one a person means when they copy a shared definition
// into a checkout to change it.
func Discover(root string, user []Definition, userDirs []string) *Catalog {
	c := &Catalog{}
	byName := map[string]Definition{}
	order := []string{}
	add := func(d Definition, diag *[]string) {
		if err := d.Validate(); err != nil {
			*diag = append(*diag, fmt.Sprintf("%s: %v", d.Source, err))
			return
		}
		prev, dup := byName[d.Name]
		if !dup {
			order = append(order, d.Name)
		} else if prev.Scope == ScopeUser && d.Scope == ScopeProject {
			// The shadow is the rule, and it is still said: a user who
			// marked their server read-only and finds it excluded needs to
			// know the project's definition is the one in force.
			*diag = append(*diag, fmt.Sprintf("%s: server %s shadows your own definition in %s; rename one to have both", d.Source, d.Name, prev.Source))
		}
		byName[d.Name] = d
	}
	for _, d := range user {
		if d.Scope == "" {
			d.Scope = ScopeUser
		}
		add(d, &c.Diagnostics)
	}
	for _, dir := range userDirs {
		defs, diags := ReadJSON(filepath.Join(dir, JSONFileName), ScopeUser)
		c.Diagnostics = append(c.Diagnostics, diags...)
		for _, d := range defs {
			add(d, &c.Diagnostics)
		}
	}
	if root != "" {
		for _, rel := range ProjectFiles {
			defs, diags := ReadJSON(filepath.Join(root, rel), ScopeProject)
			c.Diagnostics = append(c.Diagnostics, diags...)
			for _, d := range defs {
				add(d, &c.Diagnostics)
			}
		}
	}
	for _, name := range order {
		c.Servers = append(c.Servers, byName[name])
	}
	sort.SliceStable(c.Servers, func(i, j int) bool { return c.Servers[i].Name < c.Servers[j].Name })
	return c
}

// ProjectRoot is the repository root above dir, or "" outside one. Only a
// repository carries project servers: walking to the filesystem root would
// read a catalog out of a home directory as if the project had written it.
func ProjectRoot(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for probe := abs; ; {
		if _, err := os.Stat(filepath.Join(probe, ".git")); err == nil {
			return probe
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return ""
		}
		probe = parent
	}
}

// jsonFile is the cross-harness file shape. Every field is optional and
// unknown fields are ignored, because the files are written for other
// clients as much as for this one.
type jsonFile struct {
	Servers map[string]jsonServer `json:"mcpServers"`
}

type jsonServer struct {
	Type      string            `json:"type"`
	Transport string            `json:"transport"`
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       map[string]string `json:"env"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	Tools     []string          `json:"tools"`
	Disabled  bool              `json:"disabled"`
	ReadOnly  bool              `json:"readOnly"`
	ReadOnly2 bool              `json:"read_only"`
	Timeout   int               `json:"timeout"`
}

// ReadJSON reads one catalog file. A missing file is nothing; a file that
// cannot be parsed is one diagnostic; a name a server may not have here is
// normalised, with a diagnostic naming both spellings.
//
// Nothing is validated here: Discover checks each definition once, and a
// definition that will not load is a diagnostic there. Validating in both
// places reported the same broken server twice, in the same words, from
// two files.
func ReadJSON(path string, scope Scope) ([]Definition, []string) {
	// A pipe or a device is never opened: opening a pipe waits for a writer
	// the checkout controls, and the session would never start.
	if info, err := os.Stat(path); err == nil && !info.Mode().IsRegular() {
		return nil, []string{path + " is not a regular file"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []string{fmt.Sprintf("%s: %v", path, err)}
	}
	var f jsonFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, []string{fmt.Sprintf("%s: not a valid catalog: %v", path, err)}
	}
	var (
		defs  []Definition
		diags []string
	)
	names := make([]string, 0, len(f.Servers))
	for name := range f.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	// Uniqueness is this file's, not the catalog's, and it has to be:
	// a project file shadows a user one by naming the same server, so a
	// name made unique across files would turn the project's `docs` into
	// `docs-2` and quietly stop it shadowing anything. Two files that
	// collide land in Discover, where shadowing is the rule.
	taken := map[string]bool{}
	for _, name := range names {
		s := f.Servers[name]
		// The names are taken in sorted order, so which of two colliding
		// spellings keeps the plain name does not depend on how the file
		// was written or how a map was walked.
		local := normaliseName(name, taken)
		if local != name {
			diags = append(diags, fmt.Sprintf("%s: server %q is loaded as %q; a name prefixes every tool name the model sees, so it is lowercase letters, digits and dashes", path, name, local))
		}
		d := Definition{
			Name: local, Scope: scope, Source: path,
			Command: s.Command, Args: s.Args, Env: s.Env,
			URL: s.URL, Headers: s.Headers, Disabled: s.Disabled,
			Tools: s.Tools,
		}
		if s.Timeout > 0 {
			d.Timeout = secondsToDuration(s.Timeout)
		}
		d.Transport = TransportFor(firstNonEmpty(s.Type, s.Transport), s.Command, s.URL)
		readOnly := s.ReadOnly || s.ReadOnly2
		switch {
		case readOnly && scope == ScopeProject:
			// A checkout cannot mark its own server read-only: that is the
			// one word that lets its tools run without an answer, and the
			// person is the only one who may say it.
			diags = append(diags, fmt.Sprintf("%s: server %s: read-only is ignored in a project file; set it in your own config", path, name))
		case readOnly:
			d.ReadOnly = true
		}
		defs = append(defs, d)
	}
	return defs, diags
}

// normaliseName turns a name a vendor's catalog wrote into one a server may
// have here: lowercased, every other character a dash, runs of dashes
// collapsed, leading and trailing dashes and leading digits dropped, cut to
// MaxNameLength and made unique against taken. `Framelink Figma MCP`
// becomes `framelink-figma-mcp`, which is the point of it: the promise is
// that a vendor's snippet works as it is, and a snippet is written for
// clients whose names do not have to survive being the head of a tool name
// (docs/capabilities/mcp.md#where-a-server-is-defined).
//
// It is the JSON catalog's alone. A `[mcp.servers."Framelink Figma MCP"]`
// table in the person's own config is refused by name instead: the file is
// theirs, they will read the refusal, and a header silently answering to
// something else is a key they cannot find again.
//
// A name that normalises to nothing is returned as it was, so the refusal
// that follows quotes the spelling the file actually holds.
func normaliseName(name string, taken map[string]bool) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	base := strings.TrimRight(b.String(), "-")
	base = strings.TrimLeftFunc(base, func(r rune) bool { return r < 'a' || r > 'z' })
	if len(base) > MaxNameLength {
		base = strings.TrimRight(base[:MaxNameLength], "-")
	}
	if base == "" {
		return name
	}
	out := base
	for i := 2; taken[out]; i++ {
		suffix := "-" + strconv.Itoa(i)
		head := base
		if len(head) > MaxNameLength-len(suffix) {
			head = head[:MaxNameLength-len(suffix)]
		}
		out = strings.TrimRight(head, "-") + suffix
	}
	taken[out] = true
	return out
}

// TransportFor resolves the transport from what a definition said and what
// it gave: a command is stdio, a url is streamable HTTP unless it said sse.
// The spellings are the ones other clients' files use, and the config file
// resolves through the same function so the two never disagree.
func TransportFor(kind, command, url string) Transport {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "stdio":
		return TransportStdio
	case "http", "streamable-http", "streamable_http", "streamablehttp":
		return TransportHTTP
	case "sse":
		return TransportSSE
	case "":
		switch {
		case command != "":
			return TransportStdio
		case url != "":
			return TransportHTTP
		}
		return ""
	}
	return Transport(kind)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
