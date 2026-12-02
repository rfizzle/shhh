package main

import (
	"strings"
	"testing"
)

const sample = `# Changelog

## Unreleased

### Added

- Something new.

## v0.2.0 - 2026-02-01

### Fixed

- A bug.

## v0.1.0 - 2026-01-01

- The first.
`

func TestExtract(t *testing.T) {
	tests := []struct {
		name, version, want string
	}{
		{"present", "v0.2.0", "### Fixed\n\n- A bug.\n"},
		{"without the v", "0.2.0", "### Fixed\n\n- A bug.\n"},
		{"last section", "v0.1.0", "- The first.\n"},
		{"unreleased is not a version", "Unreleased", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := extract(sample, tt.version)
			if tt.want == "" {
				if err == nil {
					t.Fatalf("want an error, got %q", got)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("extract(%q) = %q, %v; want %q", tt.version, got, err, tt.want)
			}
		})
	}
}

func TestExtract_AnAbsentVersionNamesTheHeading(t *testing.T) {
	_, err := extract(sample, "v0.3.0")
	if err == nil || !strings.Contains(err.Error(), "## v0.3.0") {
		t.Fatalf("err = %v, want it to name %q", err, "## v0.3.0")
	}
}

func TestExtract_AHeadingWithoutADateMatchesAndAPrefixDoesNot(t *testing.T) {
	if _, err := extract(sample, "v0.2"); err == nil {
		t.Fatal("v0.2 must not match v0.2.0")
	}
	if _, err := extract("## v1.0.0\n\n- x\n", "1.0.0"); err != nil {
		t.Fatalf("a heading without a date: %v", err)
	}
}
