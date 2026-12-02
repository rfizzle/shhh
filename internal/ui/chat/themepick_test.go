package chat

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/rfizzle/shhh/internal/ui/components"
	"github.com/rfizzle/shhh/internal/ui/golden"
)

// press sends one key to the open picker and returns the model it leaves.
func pressPick(t *testing.T, m Model, code rune) Model {
	t.Helper()
	next, _ := m.updatePick(tea.KeyPressMsg{Code: code})
	return next.(Model)
}

func TestThemePick_TheCursorRepaintsAndEscPutsTheOldTableBack(t *testing.T) {
	themeRestore(t)
	components.SetMono(false)
	if err := components.SetTheme(components.ThemeDark); err != nil {
		t.Fatal(err)
	}
	m := readyModel(t)
	var written []string
	m.wiring.ConfigWriter = func(key, value string) error {
		written = append(written, key+"="+value)
		return nil
	}

	opened, _ := m.handleSlashPick("/ui theme")
	m = opened
	if m.picker.card == nil || m.state != statePick {
		t.Fatal("bare /ui theme should open the picker")
	}
	if got := m.picker.card.Options[m.picker.card.Focus].Label; got != components.ThemeDark {
		t.Fatalf("the cursor should start on the table in use, got %q", got)
	}

	m = pressPick(t, m, tea.KeyDown)
	m = pressPick(t, m, tea.KeyDown)
	if got := components.ThemeName(); got != components.ThemeCharm {
		t.Fatalf("two rows down should have repainted with charm, got %q", got)
	}
	m = pressPick(t, m, tea.KeyEscape)
	if got := components.ThemeName(); got != components.ThemeDark {
		t.Fatalf("esc should put dark back, got %q", got)
	}
	if len(written) != 0 || m.state == statePick {
		t.Fatalf("esc should write nothing and close the picker: %v", written)
	}

	opened, _ = m.handleSlashPick("/ui theme")
	m = pressPick(t, opened, tea.KeyDown)
	m = pressPick(t, m, tea.KeyEnter)
	if got := components.ThemeName(); got != components.ThemeLight {
		t.Fatalf("enter should keep the row, got %q", got)
	}
	if len(written) != 1 || written[0] != "appearance.theme=light" {
		t.Fatalf("enter should write where /ui theme <name> writes, got %v", written)
	}
}

// handleSlashPick runs a slash line through the command table the way the
// draft does and returns the model it leaves.
func (m Model) handleSlashPick(line string) (Model, tea.Cmd) {
	m.input.SetValue(line)
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	return next.(Model), cmd
}

func TestGolden_ThemePicker(t *testing.T) {
	themeRestore(t)
	captureGolden(t, "theme-picker", "the /ui theme picker, repainting as the cursor moves", goldenWidths, func(width int) []golden.Panel {
		if err := components.SetTheme(components.ThemeDark); err != nil {
			t.Fatal(err)
		}
		m := frameModel(t, width, 40)
		opened, _ := m.openThemePick()
		m = opened.(Model)
		first := strings.Join(m.pickerLines(), "\n")
		m = pressPick(t, pressPick(t, m, tea.KeyDown), tea.KeyDown)
		second := strings.Join(m.pickerLines(), "\n")
		return []golden.Panel{
			{Label: "the cursor on the table in use", View: first},
			{Label: "two rows down: the card is drawn in the table it is on", View: second},
		}
	})
}

// Bare /ui theme from the draft opens the picker, two rows down repaints,
// and esc closes it on the table that was in use.
func TestProgram_TheThemePickerRepaintsOnTheCursorAndEscPutsTheOldOneBack(t *testing.T) {
	themeRestore(t)
	components.SetMono(false)
	m, _ := scriptedSession(programTurn{text: "Hello from the scripted provider."})
	tm := runProgramAt(t, m, 80, 40)
	send(tm, "say hi")
	waitForText(t, tm, "Hello from the scripted provider")

	send(tm, "/ui theme")
	waitForAll(t, tm, "Theme", "[esc] back")
	programPress(t, tm, "down", "down")
	waitForText(t, tm, "❯  3. light")
	programPress(t, tm, "esc")
	waitForGone(t, tm, "[esc] back")

	frameHas(t, finalFrame(t, tm), "Hello from the scripted provider")
	if got := components.ThemeName(); got != components.ThemeAuto {
		t.Fatalf("esc should leave the table that was in use, got %q", got)
	}
}
