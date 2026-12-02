package kinds

import (
	"fmt"
	"strings"
)

// A SKILL.md's frontmatter, read under the skill loader's own grammar: plain
// scalars, the block scalars |, >, |- and >-, one level of nested mapping,
// comment lines, and a trailing comment on an unquoted value. The loader
// reads the file itself and keeps the reader unexported, so this is its
// grammar over the caller's bytes, case for case, and the table test beside
// it is the loader's own fixtures. A review that said "will not parse" of a
// skill the session loads would be wrong about the thing it is for.

// frontmatter is the split file's scalars and nested mappings.
type frontmatter struct {
	scalars  map[string]string
	mappings map[string]map[string]string
}

// readFrontmatter separates the block between the leading --- lines from
// the body, and parses it.
func readFrontmatter(content string) (frontmatter, error) {
	content = strings.TrimPrefix(content, string(rune(0xfeff)))
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	if strings.TrimRight(lines[0], " \t") != "---" {
		return frontmatter{}, fmt.Errorf("no frontmatter: the file must start with ---")
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			return parseFrontmatter(strings.Join(lines[1:i], "\n"))
		}
	}
	return frontmatter{}, fmt.Errorf("frontmatter is not closed: no second --- line")
}

func parseFrontmatter(fm string) (frontmatter, error) {
	out := frontmatter{scalars: map[string]string{}, mappings: map[string]map[string]string{}}
	lines := strings.Split(fm, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if blankOrComment(line) {
			continue
		}
		if indentOf(line) > 0 {
			return out, fmt.Errorf("frontmatter line %d: unexpected indentation", i+1)
		}
		key, rest, ok := splitKey(line)
		if !ok {
			return out, fmt.Errorf("frontmatter line %d: expected key: value", i+1)
		}
		switch rest {
		case "|", ">", "|-", ">-":
			block, next := indentedBlock(lines, i+1)
			sep := "\n"
			if strings.HasPrefix(rest, ">") {
				sep = " "
			}
			out.scalars[key] = strings.Join(block, sep)
			i = next - 1
		case "":
			block, next := indentedBlock(lines, i+1)
			i = next - 1
			if len(block) == 0 {
				out.scalars[key] = ""
				continue
			}
			m := map[string]string{}
			for _, b := range block {
				if blankOrComment(b) {
					continue
				}
				k, v, ok := splitKey(b)
				if !ok {
					return out, fmt.Errorf("frontmatter %s: expected key: value, got %q", key, strings.TrimSpace(b))
				}
				m[k] = unquote(v)
			}
			out.mappings[key] = m
		default:
			out.scalars[key] = unquote(rest)
		}
	}
	return out, nil
}

func blankOrComment(line string) bool {
	t := strings.TrimSpace(line)
	return t == "" || strings.HasPrefix(t, "#")
}

// splitKey splits "key: rest" at the first colon; a colon not followed by a
// space or a tab is not a key.
func splitKey(line string) (key, rest string, ok bool) {
	line = strings.TrimSpace(line)
	idx := strings.Index(line, ":")
	if idx <= 0 {
		return "", "", false
	}
	key, rest = strings.TrimSpace(line[:idx]), line[idx+1:]
	if rest != "" && !strings.HasPrefix(rest, " ") && !strings.HasPrefix(rest, "\t") {
		return "", "", false
	}
	return key, strings.TrimSpace(rest), true
}

// indentedBlock is the run of indented or blank lines from start, with the
// common indentation stripped and trailing blanks dropped, and the index of
// the first line past it.
func indentedBlock(lines []string, start int) (block []string, next int) {
	indent := -1
	for next = start; next < len(lines); next++ {
		line := lines[next]
		if strings.TrimSpace(line) == "" {
			block = append(block, "")
			continue
		}
		in := indentOf(line)
		if in == 0 {
			break
		}
		if indent < 0 || in < indent {
			indent = in
		}
		block = append(block, line)
	}
	for len(block) > 0 && block[len(block)-1] == "" {
		block = block[:len(block)-1]
	}
	for i, b := range block {
		if b != "" && indent > 0 && len(b) >= indent {
			block[i] = b[indent:]
		}
	}
	return block, next
}

func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

// unquote strips one layer of matching quotes, or a trailing comment from an
// unquoted value.
func unquote(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 {
		switch {
		case v[0] == '"' && v[len(v)-1] == '"':
			inner := strings.ReplaceAll(v[1:len(v)-1], `\"`, `"`)
			return strings.ReplaceAll(inner, `\n`, "\n")
		case v[0] == '\'' && v[len(v)-1] == '\'':
			return strings.ReplaceAll(v[1:len(v)-1], "''", "'")
		}
	}
	if idx := strings.Index(v, " #"); idx >= 0 {
		v = strings.TrimSpace(v[:idx])
	}
	return v
}
