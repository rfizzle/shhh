package project

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

// recordedTree is a checkout holding something of every kind and nothing but
// regular files and directories: the tree whose recorded answer has to read
// the same after the walk learned to refuse what it cannot cover.
func recordedTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{
		".shhh/skills/a/SKILL.md":      "---\nname: a\n---\n",
		".agents/skills/b/SKILL.md":    "---\nname: b\n---\nbody\n",
		".agents/skills/b/notes/x.txt": "x",
		".shhh/agents/r.toml":          "name = \"r\"\n",
		".shhh/quality.json":           `{"suites":{}}`,
		HooksFile:                      "{}",
		".mcp.json":                    `{"mcpServers":{}}`,
		ConfigFile:                     "[behavior]\n",
		PromptsDir + "/commit.md":      "say it\n",
		TodoProfileDir + "/run.toml":   "steps = []\n",
		ToolchainFile:                  "tools = []\n",
	} {
		write(t, root, rel, body)
	}
	return root
}

// recordedDigests is what the walk wrote for recordedTree before it judged
// links, special files and the cap, captured from that code and pinned: an
// answer recorded then is the answer read now, so no trusted checkout has to
// be trusted again.
var recordedDigests = map[string]string{
	".agents/skills":       "d7c752cc7e44dcea572657fb2be59543",
	".claude/skills":       "5ad38304b535c2987dbd24657c1a11b8",
	".mcp.json":            "7e1bb42828be0f8d4e174736a261f634",
	".shhh/agents":         "ff9888d3bec698a7eb6157ef9a546ea5",
	".shhh/config.toml":    "c9d65945715f142902092edc63ebb9b5",
	".shhh/hooks.json":     "c3c3687612b1231042728055d47d87bb",
	".shhh/mcp.json":       "5ad38304b535c2987dbd24657c1a11b8",
	".shhh/prompts":        "62ed6bfb2c21f21ad7769e18d630ccab",
	".shhh/quality.json":   "e38e9037265ad764fcda382e3a5e8266",
	".shhh/skills":         "5442bc6c851db98bce8c05db264d2a94",
	".shhh/todo/profile":   "d24195b5978071988b0f1f37b63f37e7",
	".shhh/toolchain.toml": "37e077a9137a35e9dea06ae64292df1a",
	"MCP servers":          "4ecff6022a99df5da8c176a1728432a2",
	"agent profiles":       "0f70275abd23366bd21473fbeca9cb18",
	"backlog profile":      "9cf3d41c864c33e7ce6d901a20e625c8",
	"hooks":                "8ffb47c5fee044e4728aaf819c538266",
	"quality suites":       "678a02dd1b8d1c0e54a9e2ddf5f634be",
	"settings":             "f32ed40f1b1823d43491b4ef2bd23f60",
	"skills":               "bde75aa6c1a7fe40f92569ebda58ce66",
	"toolchain":            "b562c4aaf408399685ded1aa0ed0d93f",
	"wordings":             "d224f5eec0763a9cd0d290063e4af9fe",
}

// A tree with no special file digests byte for byte as it did, so the answer
// recorded before the walk judged anything still allows it.
func TestARecordedAnswerStillAllowsAnOrdinaryTree(t *testing.T) {
	root := recordedTree(t)
	tr := ReadTrust(root, store{root: recordedDigests})
	if got := tr.DigestNames(); !maps.Equal(got, recordedDigests) {
		t.Fatalf("the digests moved for a tree with no special file: %v", got)
	}
	if !tr.Allows() || tr.Held() || tr.Outdated || len(tr.Refusals) != 0 {
		t.Fatalf("recorded answer = %+v", tr)
	}
	for _, k := range tr.Present {
		if !tr.Loads(k) {
			t.Errorf("%s does not load", k)
		}
	}
}

// A kind whose walk stopped at the bound is not loaded while the rest of the
// checkout is: past the bound nothing a file says moves the digest, so what
// lies there was never covered by the answer. Exactly at the bound the walk
// saw everything, and the kind loads.
func TestACappedKindDoesNotLoad(t *testing.T) {
	for _, tc := range []struct {
		files int
		loads bool
	}{{maxFingerprintFiles, true}, {maxFingerprintFiles + 1, false}} {
		root := t.TempDir()
		write(t, root, ".shhh/quality.json", `{"suites":{}}`)
		for i := range tc.files {
			write(t, root, fmt.Sprintf(".agents/skills/many/f%05d", i), "")
		}
		first := ReadTrust(root, nil)
		tr := ReadTrust(root, store{root: first.DigestNames()})
		if !tr.Allows() || !tr.Loads(KindGate) {
			t.Fatalf("%d files: the rest of the checkout does not load: %+v", tc.files, tr.Refusals)
		}
		if tr.Loads(KindSkills) != tc.loads {
			t.Errorf("%d files: skills load = %v, want %v", tc.files, !tc.loads, tc.loads)
		}
		if tc.loads {
			continue
		}
		want := []Refusal{{Kind: KindSkills, Path: ".agents/skills",
			Why: ".agents/skills holds more than 4,096 files, past what trust reads"}}
		if !slices.Equal(tr.Refusals, want) || !slices.Equal(tr.Refused(), []Kind{KindSkills}) {
			t.Errorf("refusals = %+v, refused = %v", tr.Refusals, tr.Refused())
		}
	}
}

// A refusal holds its kind whatever else asks: a file read again under the
// answer, or a kind re-read mid-session, is not accepted for a kind that
// does not load.
func TestARefusedKindAcceptsNothing(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".shhh/quality.json", `{"suites":{}}`)
	tr := ReadTrust(root, store{})
	tr = ReadTrust(root, store{root: tr.DigestNames()})
	path := filepath.Join(root, ".shhh", "quality.json")
	if !tr.Accepts(".shhh/quality.json", path, []byte(`{"suites":{}}`)) || !tr.KindUnchanged(KindGate) {
		t.Fatal("a loaded kind is not accepted")
	}
	tr.Refusals = []Refusal{{Kind: KindGate, Path: ".shhh/quality.json", Why: "x"}}
	if tr.Accepts(".shhh/quality.json", path, []byte(`{"suites":{}}`)) || tr.KindUnchanged(KindGate) {
		t.Error("a refused kind is accepted")
	}
}
