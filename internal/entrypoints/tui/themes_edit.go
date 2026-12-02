package tui

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// The correction of the themes of a skill (docs/design-v3.md 5.5): t on the
// Skills tab opens one check box per theme. Saving writes only insights.json.

// keyEditThemes opens the correction of the themes of the selected skill. It
// was free on the Skills tab (on the Updates tab, t applies all).
const keyEditThemes = "t"

// themeEdit is the correction open in modeEditThemes.
type themeEdit struct {
	skill  domain.Skill
	cursor int
	marked map[string]bool
}

// rowName is the name of a row as the lists show it: marked when the user
// corrected its themes.
func (m *Model) rowName(r SkillRow) string {
	name := text.SafeLine(r.RawName)
	if m.insightOf(r).Source == app.InsightSourceUser {
		name += " " + text.TUICorrectedMark
	}
	return name
}

// openThemeEdit opens the boxes for the skill under the cursor.
func (m *Model) openThemeEdit() (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}
	row, ok := m.selectedRow()
	if !ok {
		return m, nil // a theme header, or nothing
	}
	if row.Project != nil || row.ParkedKey != "" {
		m.setStatus(statusInfo, text.TUIThemesNotHere)
		return m, nil
	}
	sk, ok := m.selectedSkill()
	if !ok {
		return m, nil
	}
	marked := map[string]bool{}
	for _, th := range m.insightOf(row).Themes {
		marked[th] = true
	}
	m.themeEdit = themeEdit{skill: sk, marked: marked}
	m.mode = modeEditThemes
	return m, nil
}

// chosen are the marked themes, in the order of the list of themes.
func (e themeEdit) chosen() []string {
	var out []string
	for _, id := range app.ThemeIDs() {
		if e.marked[id] {
			out = append(out, id)
		}
	}
	return out
}

func (m *Model) handleThemeEditKey(k string) (tea.Model, tea.Cmd) {
	ids := app.ThemeIDs()
	e := &m.themeEdit
	switch k {
	case "up", "k":
		e.cursor = max(0, e.cursor-1)
	case "down", "j":
		e.cursor = min(len(ids)-1, e.cursor+1)
	case "space", " ":
		e.marked[ids[e.cursor]] = !e.marked[ids[e.cursor]]
	case "esc", "q":
		m.mode = modeNormal
	case "enter":
		if m.busy {
			return m, nil
		}
		chosen := e.chosen()
		if len(chosen) == 0 {
			m.setStatus(statusWarn, text.TUIThemesNeedOne)
			return m, nil
		}
		m.busy = true
		return m, saveThemesCmd(m.app, e.skill, chosen)
	case "a":
		if m.busy {
			return m, nil
		}
		m.busy = true
		return m, saveThemesCmd(m.app, e.skill, nil)
	}
	return m, nil
}

// themesSavedMsg is the end of saving, or clearing, a correction.
type themesSavedMsg struct {
	skill domain.Skill
	clear bool
	err   error
}

// saveThemesCmd saves themes as the correction of s, or clears it when themes
// is nil.
func saveThemesCmd(a *app.App, s domain.Skill, themes []string) tea.Cmd {
	return func() tea.Msg {
		if themes == nil {
			return themesSavedMsg{skill: s, clear: true, err: a.ClearThemes(context.Background(), s)}
		}
		return themesSavedMsg{skill: s, err: a.SetThemes(context.Background(), s, themes)}
	}
}

func (m *Model) handleThemesSaved(msg themesSavedMsg) (tea.Model, tea.Cmd) {
	m.busy = false
	m.mode = modeNormal
	if msg.err != nil {
		if errors.Is(msg.err, ports.ErrInsightsCorrupt) || errors.Is(msg.err, ports.ErrInsightsVersion) {
			m.setStatus(statusError, text.TUIInsightsRefusal(msg.err))
		} else {
			m.setStatus(statusError, ExplainError(msg.err))
		}
		return m, nil
	}
	if msg.clear {
		m.setStatus(statusSuccess, text.TUIThemesAuto(msg.skill.Name))
	} else {
		m.setStatus(statusSuccess, text.TUIThemesSaved(msg.skill.Name))
	}
	m.themeFocus = msg.skill.ID
	return m, m.loadData()
}

func (m *Model) renderEditThemes(boxW int) string {
	e := m.themeEdit
	ids := app.ThemeIDs()
	rows := make([]string, len(ids))
	for i, id := range ids {
		cur, box := "  ", "[ ]"
		if i == e.cursor {
			cur = "> "
		}
		if e.marked[id] {
			box = "[x]"
		}
		rows[i] = cur + box + " " + text.ThemeLabel(id)
	}
	return m.renderChoiceBox(boxW, m.styles.title.Render(text.TUIThemesQuestion(e.skill.Name)), "", "", rows, e.cursor, 0)
}
