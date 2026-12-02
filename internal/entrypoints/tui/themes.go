package tui

import (
	"fmt"
	"strconv"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// The Skills screen by theme (docs/design-v3.md 5.4): the default view of the
// tab. The rows are the same as in the plain list; only their order and the
// headers differ, so every action plans from the same row in either view.

// keyToggleView switches the Skills screen between the themes and the list.
// The design proposed v, but v already opens the SKILL.md of the skill, so the
// design's own rule applies: choose another key when one collides.
const keyToggleView = "w"

// themeEntry is one stop of the themed list: a theme header or a skill under
// it. A skill with two themes has an entry under each.
type themeEntry struct {
	theme  string
	header bool
	// row is the index in skillRows of a skill entry; -1 for a header.
	row int
	// count is how many skills the theme holds, for a header; folded tells
	// whether they are hidden.
	count  int
	folded bool
}

// themed reports whether the Skills screen shows the themes.
func (m *Model) themed() bool { return !m.skillsAsList }

// insightOf is the ficha of a row: the app's, or one by the name alone for a
// row with no inventory skill behind it.
func (m *Model) insightOf(r SkillRow) app.SkillInsight {
	if in, ok := m.insights[r.ID]; ok {
		return in
	}
	return app.InsightOfName(r.RawName)
}

// rebuildThemeEntries lays out the rows shown (skillRows) under their themes,
// in the order of the design, leaving the skills of a folded theme out.
func (m *Model) rebuildThemeEntries() {
	items := make([]app.ThemeItem, len(m.skillRows))
	for i, r := range m.skillRows {
		items[i] = app.ThemeItem{Key: strconv.Itoa(i), Name: r.RawName, Themes: m.insightOf(r).Themes}
	}
	m.themeEntries = m.themeEntries[:0]
	for _, g := range app.GroupByTheme(items, text.ThemeLabel) {
		folded := m.foldedThemes[g.Theme]
		m.themeEntries = append(m.themeEntries, themeEntry{theme: g.Theme, header: true, row: -1, count: len(g.Keys), folded: folded})
		if folded {
			continue
		}
		for _, k := range g.Keys {
			i, _ := strconv.Atoi(k)
			m.themeEntries = append(m.themeEntries, themeEntry{theme: g.Theme, row: i})
		}
	}
}

// skillsListLen is how many stops the Skills cursor walks.
func (m *Model) skillsListLen() int {
	if m.themed() {
		return len(m.themeEntries)
	}
	return len(m.skillRows)
}

// cursorRow is the index in skillRows of the skill under the cursor; false on a
// theme header or without rows.
func (m *Model) cursorRow() (int, bool) {
	idx := m.skillsList.Cursor()
	if !m.themed() {
		return idx, idx >= 0 && idx < len(m.skillRows)
	}
	if idx < 0 || idx >= len(m.themeEntries) || m.themeEntries[idx].header {
		return 0, false
	}
	return m.themeEntries[idx].row, true
}

// selectedHeader is the theme header under the cursor.
func (m *Model) selectedHeader() (themeEntry, bool) {
	idx := m.skillsList.Cursor()
	if !m.themed() || idx < 0 || idx >= len(m.themeEntries) || !m.themeEntries[idx].header {
		return themeEntry{}, false
	}
	return m.themeEntries[idx], true
}

// cursorEntry is the entry under the cursor of the themed list.
func (m *Model) cursorEntry() (themeEntry, bool) {
	idx := m.skillsList.Cursor()
	if !m.themed() || idx < 0 || idx >= len(m.themeEntries) {
		return themeEntry{}, false
	}
	return m.themeEntries[idx], true
}

// cursorOnRow moves the cursor to the first stop of the skill row i.
func (m *Model) cursorOnRow(i int) {
	if !m.themed() {
		m.skillsList.SetCursor(i)
		return
	}
	for idx, e := range m.themeEntries {
		if !e.header && e.row == i {
			m.skillsList.SetCursor(idx)
			return
		}
	}
	m.skillsList.SetCursor(0)
}

// landOnFirstSkill moves the cursor of the themed list to its first skill: a
// new view of the list (a search, a filter) starts on a skill, not on a
// header, so its keys act at once.
func (m *Model) landOnFirstSkill() {
	for idx, e := range m.themeEntries {
		if !e.header {
			m.skillsList.SetCursor(idx)
			return
		}
	}
}

// refreshAfterLayout redraws the list after its entries or its cursor moved.
func (m *Model) refreshAfterLayout() {
	m.refreshSkillsDisplay()
	m.syncSkillsScroll()
	m.refreshSelectionCache()
}

// toggleSkillsView goes from the themes to the plain list and back, keeping
// the selected skill.
func (m *Model) toggleSkillsView() {
	i, had := m.cursorRow()
	m.skillsAsList = !m.skillsAsList
	m.skillsList.SetLen(m.skillsListLen())
	if had {
		m.cursorOnRow(i)
	} else {
		m.skillsList.SetCursor(0)
	}
	m.refreshAfterLayout()
}

// setThemeFolded folds or unfolds a theme and leaves the cursor on its header.
func (m *Model) setThemeFolded(theme string, folded bool) {
	if m.foldedThemes == nil {
		m.foldedThemes = map[string]bool{}
	}
	if folded {
		m.foldedThemes[theme] = true
	} else {
		delete(m.foldedThemes, theme)
	}
	m.rebuildThemeEntries()
	m.skillsList.SetLen(m.skillsListLen())
	for idx, e := range m.themeEntries {
		if e.header && e.theme == theme {
			m.skillsList.SetCursor(idx)
			break
		}
	}
	m.refreshAfterLayout()
}

// handleThemeKey folds and unfolds the themes: space and enter on a header
// switch it, ← folds the theme of the cursor and → unfolds it. ok is false for
// any other key.
func (m *Model) handleThemeKey(k string) bool {
	e, onEntry := m.cursorEntry()
	if !onEntry {
		return false
	}
	switch k {
	case "space", " ":
		if e.header {
			m.setThemeFolded(e.theme, !e.folded)
		}
		return e.header
	case "enter":
		if e.header {
			m.setThemeFolded(e.theme, !e.folded)
		}
		return e.header
	case "left":
		m.setThemeFolded(e.theme, true)
		return true
	case "right":
		m.setThemeFolded(e.theme, false)
		return true
	}
	return false
}

// buildThemeDisplay is the themed list as rows: a header per theme and, under
// it unless folded, its skills with their icon, their name and what they are
// for.
func (m *Model) buildThemeDisplay() []listItem {
	items := make([]listItem, 0, len(m.themeEntries))
	for _, e := range m.themeEntries {
		if e.header {
			items = append(items, listItem{
				name:      text.TUIThemeHeader(e.theme, e.count, e.folded),
				header:    true,
				focusable: true,
			})
			continue
		}
		r := m.skillRows[e.row]
		in := m.insightOf(r)
		short := text.SummaryShown(in.Summary, in.SummaryStale)
		if short == "" {
			short = m.rowShort(r)
		}
		items = append(items, listItem{
			icon:   r.Kind.Icon(),
			style:  m.styles.icons[r.Kind],
			name:   m.rowName(r),
			short:  short,
			indent: 2,
			column: true,
		})
	}
	return items
}

// themePanelLines is the panel of a selected theme header.
func (m *Model) themePanelLines(e themeEntry, width int) []string {
	wrap := m.styles.wrapLines(width)
	lines := []string{m.styles.title.Render(text.TUIPanelThemeTitle(e.theme, e.count))}
	if e.folded {
		lines = append(lines, wrap(text.TUIPanelThemeFolded)...)
	}
	lines = append(lines, "")
	return append(lines, wrap(text.TUIPanelThemeHint)...)
}

// insightLines are the first lines of a skill's panel: what it is for and, in
// one line, its theme, its technologies and, when it is not automatic, where
// they come from.
func (m *Model) insightLines(r SkillRow, wrap func(string) []string) []string {
	in := m.insightOf(r)
	var lines []string
	if in.Summary != "" {
		lines = append(lines, wrap(text.TUIPanelPurpose(text.SummaryShown(in.Summary, in.SummaryStale)))...)
	}
	var techs string
	if len(in.Technologies) > 0 {
		techs = text.TUIPanelTechnologies(in.Technologies)
	}
	lines = append(lines, wrap(text.TUIPanelFicha(text.TUIPanelThemes(in.Themes), techs, text.TUIPanelClassification(in.Source, in.Stale)))...)
	return append(lines, "")
}

// viewToggleKey announces the key that switches the Skills view.
func (m *Model) viewToggleKey() string {
	if m.themed() {
		return text.TUIKeyViewAsList
	}
	return text.TUIKeyViewByTheme
}

// skillsFilterSignature identifies what the filters keep, so that a change of
// search, state or agent starts the list on its first skill.
func (m *Model) skillsFilterSignature(query string) string {
	return fmt.Sprintf("%q|%d|%s", query, m.stateFilter, m.agentFilter)
}
