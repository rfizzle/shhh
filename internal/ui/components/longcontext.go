package components

import (
	"fmt"
	"strings"
)

// LongContextWord is what the rail says once any request of the session was
// billed at a model's higher, long-context rate. It is words and never a
// colour, so it reads the same under NO_COLOR.
const LongContextWord = "long-context rate"

// wrapWords breaks a sentence at spaces into lines no wider than room, where a
// clipped sentence would lose the words that say what it is about.
func wrapWords(s string, room int) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(s) {
		if line != "" && len(line)+1+len(w) > room {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += w
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// LongContextLine is the sentence that counts them against every request the
// figure covers, or "" where none was billed at the higher rate: a row that
// has none says nothing about it.
func LongContextLine(long, requests int) string {
	if long <= 0 {
		return ""
	}
	noun := "requests"
	if requests == 1 {
		noun = "request"
	}
	return fmt.Sprintf("%d of %d %s at the %s", long, requests, noun, LongContextWord)
}
