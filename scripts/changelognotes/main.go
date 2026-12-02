// Command changelognotes prints one release's section of CHANGELOG.md: the
// lines under "## <version>" or "## <version> - <date>" up to the next "## "
// heading. The release workflow passes the output to goreleaser as the
// release notes, so the release page and the changelog say the same thing.
//
// Usage: go run ./scripts/changelognotes <version> [CHANGELOG.md]
//
// The version may carry a leading "v" or not. A version with no heading exits
// 1 and names the heading it looked for.
package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	if len(os.Args) < 2 || len(os.Args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: changelognotes <version> [CHANGELOG.md]")
		os.Exit(2)
	}
	path := "CHANGELOG.md"
	if len(os.Args) == 3 {
		path = os.Args[2]
	}
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "changelognotes:", err)
		os.Exit(2)
	}
	section, err := extract(string(data), os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "changelognotes: %s: %v\n", path, err)
		os.Exit(1)
	}
	fmt.Print(section)
}

// extract returns the body of the version's section, trimmed of blank lines
// at both ends and ending in one newline.
func extract(changelog, version string) (string, error) {
	want := "v" + strings.TrimPrefix(strings.TrimSpace(version), "v")
	var body []string
	found := false
	for _, line := range strings.Split(changelog, "\n") {
		if strings.HasPrefix(line, "## ") {
			if found {
				break
			}
			head := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			if head == want || strings.HasPrefix(head, want+" - ") {
				found = true
			}
			continue
		}
		if found {
			body = append(body, line)
		}
	}
	if !found {
		return "", fmt.Errorf("no section headed %q (or %q)", "## "+want, "## "+want+" - <date>")
	}
	text := strings.TrimSpace(strings.Join(body, "\n"))
	if text == "" {
		return "", fmt.Errorf("the section %q is empty", "## "+want)
	}
	return text + "\n", nil
}
