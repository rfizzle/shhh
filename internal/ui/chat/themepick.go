package chat

import (
	tea "charm.land/bubbletea/v2"

	"github.com/rfizzle/shhh/internal/ui/components"
)

// openThemePick is bare /ui theme: the one picker over the colour tables, on
// the table in use, repainting as the cursor moves. Enter keeps the row and
// saves it where /ui theme <name> does; esc puts the table that was in use
// back and writes nothing (docs/interface/surfaces.md#selectors).
func (m Model) openThemePick() (tea.Model, tea.Cmd) {
	opts := make([]components.SelectOption, len(themeChoices))
	focus := 0
	was := components.ThemeName()
	for i, c := range themeChoices {
		opts[i] = components.SelectOption{Label: c.value, Desc: c.desc}
		if c.value == was {
			focus = i
		}
	}
	updated, cmd := m.openPickerWith("Theme", opts, focus, pickerAlt{}, false, func(m *Model, idx int, _ bool) (string, tea.Cmd) {
		return m.themeCommand([]string{"/ui", "theme", themeChoices[idx].value}), nil
	})
	next := updated.(Model)
	next.picker.onMove = func(m *Model, idx int) {
		name := was
		if idx >= 0 {
			name = themeChoices[idx].value
		}
		if components.SetTheme(name) == nil {
			m.invalidateRenderCache()
		}
	}
	return next, cmd
}
