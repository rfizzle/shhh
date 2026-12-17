package config

// A key that moved. The settings table is the file's version — there is no
// number written into the file and no migration run at startup — so a key
// that changes its spelling is the one kind of change the table alone cannot
// describe: the old spelling is no longer a row, and a file still holding it
// would read as a typo. This table is what says otherwise, and it is read in
// three places: the load, which reads the value as the new key until the next
// major version and says so once; `config init --update`, which writes the
// value under the new name; and the doctor's config row, which counts it
// (docs/capabilities/configuration.md#an-older-file-is-brought-up-to-date).

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

// Rename is one key that moved: the spelling a file may still hold, the key
// the table reads now, and when it moved, which is what the comment the
// update leaves beside the value says.
type Rename struct {
	From  string
	To    string
	Moved string
}

// renames is every key that moved, oldest first. An entry stays for as long
// as a file written before the move may still be out there, which is to say
// it stays.
var renames = []Rename{
	// The role models were one key each before any role could have a
	// profile table of its own.
	{From: "agents.researcher_model", To: "agents.profiles.researcher.model", Moved: "v0.9.5"},
	{From: "agents.writer_model", To: "agents.profiles.writer.model", Moved: "v0.9.5"},
	{From: "agents.reviewer_model", To: "agents.profiles.reviewer.model", Moved: "v0.9.5"},
}

// retired is every key that was removed because nothing read it. A file
// still holding one is refused like any unknown key, and the refusal says
// what happened to it instead of offering a nearby key it was never meant to
// be. The value is the sentence.
var retired = map[string]string{
	"appearance.accent_color": "removed, it never changed a colour; delete the line",
}

// retiredNote is the sentence for a key that was removed, or "".
func retiredNote(key string) string {
	for k, note := range retired {
		if strings.EqualFold(k, key) {
			return note
		}
	}
	return ""
}

// Renames is the table, for a surface that lists what moved.
func Renames() []Rename { return renames }

// renameOf is the entry for a key a file spells the old way. The decoder
// matches a file's keys without regard to case, so this does too.
func renameOf(key string) (Rename, bool) {
	for _, r := range renames {
		if strings.EqualFold(r.From, key) {
			return r, true
		}
	}
	return Rename{}, false
}

// Respelled is a renamed key a file read at this start still spells the old
// way: the file, the entry, and whether the file also set the new key, in
// which case the new one was used and the old one ignored.
type Respelled struct {
	Path   string
	Update string
	Rename
	Both bool
}

// Notice is the one line that says so. It names both spellings and the
// command that rewrites the file, or, where both were set, the line to
// delete, because the update will not choose between two values.
func (r Respelled) Notice() string {
	head := fmt.Sprintf("config %s: %q is now %q", r.Path, r.From, r.To)
	if r.Both {
		return head + "; the file sets both, so the new one is used and the old line is ignored: delete it"
	}
	return head + "; the old spelling keeps working until the next major version, and `" + r.Update + "` rewrites the file"
}

var respelled struct {
	mu   sync.Mutex
	seen []Respelled
}

// RespelledKeys is every renamed key a file read so far spells the old way,
// once each however many times the files were read. The notice a start gives
// is made from it; it is never handed to the model.
func RespelledKeys() []Respelled {
	respelled.mu.Lock()
	defer respelled.mu.Unlock()
	return slices.Clone(respelled.seen)
}

func noteRespelled(r Respelled) {
	respelled.mu.Lock()
	defer respelled.mu.Unlock()
	for i, s := range respelled.seen {
		if s.Path == r.Path && s.From == r.From {
			respelled.seen[i] = r
			return
		}
	}
	respelled.seen = append(respelled.seen, r)
}

// mapRenames is the file's text with every renamed key it holds written under
// its new name, which is what lets the file load: it runs before the decode,
// the unknown-key check and the checkout's merge, so everything after reads
// the new key and a rule that rides on it — the union of deny lists, the keys
// a checkout may not decide — applies to a value however it was spelled. A
// file holding no old spelling comes back untouched, byte for byte. Where
// the file sets both spellings the new one is kept and the old is dropped.
// A file that does not parse comes back as it was, for the decode to report.
// See docs/capabilities/configuration.md#a-renamed-key-keeps-working.
//
// A file that holds one table under two letter cases is never rewritten
// either: the encoder would write them sorted, and which of the two the
// decoder lets win would then depend on a spelling elsewhere in the file. It
// is read, or refused, exactly as it was before a key could be renamed. A
// path that is not absolute is a review's read of a checkout's file and
// registers nothing: the real load, under the real path, says it once.
//
// The bool is whether the text was rewritten, which is what a later decode
// error needs to know before it cites a line.
func mapRenames(path, update string, data []byte) ([]byte, bool) {
	var tree map[string]any
	if _, err := toml.Decode(string(data), &tree); err != nil || foldedTwice(tree) {
		return data, false
	}
	var used []Respelled
	for _, r := range renames {
		parent, leaf, ok := foldPath(tree, strings.Split(r.From, "."))
		if !ok {
			continue
		}
		value := parent[leaf]
		delete(parent, leaf)
		both := setFold(tree, strings.Split(r.To, "."), value)
		used = append(used, Respelled{Path: path, Update: update, Rename: r, Both: both})
	}
	if len(used) == 0 {
		return data, false
	}
	var out bytes.Buffer
	if err := toml.NewEncoder(&out).Encode(tree); err != nil {
		return data, false
	}
	if filepath.IsAbs(path) {
		for _, u := range used {
			noteRespelled(u)
		}
	}
	return out.Bytes(), true
}

// decodeRenamed decodes the file with its renamed keys read as the new ones.
// A decode that fails over rewritten text would cite a line of text the
// person did not write, so the error is taken from the file as written where
// that fails too, and otherwise names the key and no line.
func decodeRenamed(path, update string, data []byte, v *Config) (toml.MetaData, error) {
	mapped, changed := mapRenames(path, update, data)
	meta, err := toml.Decode(string(mapped), v)
	if err == nil || !changed {
		return meta, err
	}
	if _, werr := toml.Decode(string(data), new(Config)); werr != nil {
		return meta, werr
	}
	var pe toml.ParseError
	if errors.As(err, &pe) {
		return meta, fmt.Errorf("key %q: %s (the file holds an old spelling of a renamed key)", pe.LastKey, pe.Message)
	}
	return meta, err
}

// foldedTwice says some table holds two keys that are one key to the
// decoder, which matches without regard to case.
func foldedTwice(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		seen := map[string]bool{}
		for k, sub := range t {
			f := strings.ToLower(k)
			if seen[f] || foldedTwice(sub) {
				return true
			}
			seen[f] = true
		}
	case []map[string]any:
		for _, sub := range t {
			if foldedTwice(sub) {
				return true
			}
		}
	case []any:
		for _, sub := range t {
			if foldedTwice(sub) {
				return true
			}
		}
	}
	return false
}

// foldPath finds the table holding the last segment of path and the key as
// the file spelled it, matching without regard to case as the decoder does.
func foldPath(tree map[string]any, path []string) (map[string]any, string, bool) {
	m := tree
	for i, seg := range path {
		key, ok := foldKey(m, seg)
		if !ok {
			return nil, "", false
		}
		if i == len(path)-1 {
			return m, key, true
		}
		next, isTable := m[key].(map[string]any)
		if !isTable {
			return nil, "", false
		}
		m = next
	}
	return nil, "", false
}

func foldKey(m map[string]any, seg string) (string, bool) {
	for k := range m {
		if strings.EqualFold(k, seg) {
			return k, true
		}
	}
	return "", false
}

// setFold writes value at path, making the tables on the way, and reports
// that the key was already there, in which case it is left as it was.
func setFold(tree map[string]any, path []string, value any) (existed bool) {
	m := tree
	for i, seg := range path {
		key, ok := foldKey(m, seg)
		if i == len(path)-1 {
			if ok {
				return true
			}
			m[seg] = value
			return false
		}
		next, isTable := m[key].(map[string]any)
		if ok && !isTable {
			// The new key's table is something else; the new spelling wins.
			return true
		}
		if !ok {
			next = map[string]any{}
			m[seg] = next
		}
		m = next
	}
	return false
}
