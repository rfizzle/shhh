package kinds

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/rfizzle/shhh/internal/config"
)

// settingEntries are a checkout settings file's keys, one each: with a kept
// copy, the keys that moved as old → new; without one, every key and its
// value. A key the load refuses to a checkout says so with the reason, so the
// review never shows as effective a key the session would refuse. A key
// whose value is a secret shows that it is set and never the value.
//
// The loader takes a checkout's settings file whole or not at all: one key
// it refuses or does not know and nothing in the file loads. So the file is
// put to the loader's own check first, over a scratch configuration, and a
// refusal leads the rows as what it is, rather than the keys under it reading
// as if they took effect.
func settingEntries(data, was []byte) ([]Entry, error) {
	now, err := flatSettings(data)
	if err != nil {
		return nil, err
	}
	var out []Entry
	if _, _, err := config.LayerProjectData(config.Config{}, ".shhh/config.toml", data); err != nil {
		out = append(out, Entry{Text: "nothing in this file loads: " + err.Error(), Warns: true})
	}
	var before map[string]any
	compare := was != nil
	if compare {
		// A kept copy that will not parse is a before with no keys: every
		// key now reads as new rather than the review failing on a file the
		// session no longer loads.
		before, _ = flatSettings(was)
	}
	keys := sortedKeys(now)
	for k := range before {
		if _, ok := now[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		v, has := now[k]
		old, had := before[k]
		secret := secretKey(k)
		var text string
		switch {
		case compare && had && !has:
			text = k + " removed"
		case compare && had && valueText(old) == valueText(v):
			continue
		case compare && had && secret:
			text = k + " changed · value not shown"
		case compare && had:
			text = k + ": " + valueText(old) + " → " + valueText(v)
		case secret:
			text = k + " = set · value not shown"
		default:
			text = k + " = " + valueText(v)
		}
		refused := false
		if reason := config.RefusedInProject(k); reason != "" && has {
			text += " · refused: " + reason
			refused = true
		}
		out = append(out, Entry{Text: text, Key: true, Warns: refused})
	}
	return out, nil
}

// flatSettings is a TOML file as dotted keys and their leaf values.
func flatSettings(data []byte) (map[string]any, error) {
	var tree map[string]any
	if _, err := toml.Decode(string(data), &tree); err != nil {
		return nil, err
	}
	out := map[string]any{}
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		for k, v := range m {
			key := k
			if prefix != "" {
				key = prefix + "." + k
			}
			if sub, ok := v.(map[string]any); ok {
				walk(key, sub)
				continue
			}
			out[key] = v
		}
	}
	walk("", tree)
	return out, nil
}

// secretKey reports a key whose value is a credential: one the settings
// table marks secret, anything under an env or headers table (the values a
// program or a server is handed), and a key named for a token, a password
// or a key.
func secretKey(key string) bool {
	if s, ok := config.Lookup(key); ok && s.Secret {
		return true
	}
	parts := strings.Split(strings.ToLower(key), ".")
	for _, p := range parts[:len(parts)-1] {
		if p == "env" || p == "headers" {
			return true
		}
	}
	return secretName(parts[len(parts)-1])
}

// valueText is a value as one row says it: a string quoted, a list in
// brackets, an inline table in braces with each of its keys held to the
// same secret rule as a key of its own, anything else as Go prints it.
func valueText(v any) string {
	switch x := v.(type) {
	case string:
		return strconv.Quote(maskCommand(x))
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = valueText(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		var parts []string
		for _, k := range sortedKeys(x) {
			if secretKey(k) {
				parts = append(parts, k+" = set · value not shown")
				continue
			}
			parts = append(parts, k+" = "+valueText(x[k]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case []map[string]any:
		return plural(len(x), "table")
	}
	return fmt.Sprint(v)
}
