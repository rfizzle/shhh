package chat

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/rfizzle/shhh/internal/project"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// goldenScrollPalette is the palette open on the fixture's commands, on a
// screen too short to hold them all.
func goldenScrollPalette(t *testing.T, width int) Model {
	t.Helper()
	m := frameModel(t, width, 30)
	m.recentFiles = func() []project.RecentFile {
		return []project.RecentFile{
			{Path: "internal/agent/loop.go", Mod: goldenNow.Add(-4*time.Minute - time.Second)},
			{Path: "README.md", Mod: goldenNow.Add(-2*time.Hour - time.Second)},
		}
	}
	opened, _ := m.openPalette()
	m = opened.(Model)
	pinPaletteReach(&m)
	return m
}

// TestGolden_PaletteScrolled captures the palette with the pointer walked past
// the first page — the markers say what is above and below the window — and
// with the rest opened by the row that counts it: the commands where the row
// was, the pointer on the first of them.
func TestGolden_PaletteScrolled(t *testing.T) {
	captureGolden(t, "palette-scrolled", "the palette's list scrolled, and the rest opened in place", goldenWidths, func(width int) []golden.Panel {
		scrolled := paletteDown(t, goldenScrollPalette(t, width), 12)

		rest := goldenScrollPalette(t, width)
		for range len(rest.palette.rows) {
			if row, ok := rest.paletteFocus(); ok && row.more > 0 {
				break
			}
			rest = paletteDown(t, rest, 1)
		}
		next, _ := rest.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		rest = next.(Model)

		return []golden.Panel{
			{Label: "the pointer past the first page", View: strings.Join(scrolled.pickerLines(), "\n")},
			{Label: "the rest opened in place, the pointer on the first command it revealed", View: strings.Join(rest.pickerLines(), "\n")},
		}
	})
}
