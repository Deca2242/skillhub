package tui

import (
	"cmp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// keySortWeight toggles sorting the Skills list by estimated context weight.
// It is unbound on ScreenSkills; confirmation modals use y independently.
const keySortWeight = "y"

func indexSimilarPairs(pairs []app.SimilarPair) map[string][]app.SimilarPair {
	if len(pairs) == 0 {
		return nil
	}
	byID := make(map[string][]app.SimilarPair, len(pairs)*2)
	for _, p := range pairs {
		byID[p.A] = append(byID[p.A], p)
		byID[p.B] = append(byID[p.B], p)
	}
	return byID
}

func (m *Model) weightOf(r SkillRow) app.SkillWeight {
	if r.ParkedKey != "" || r.Project != nil || r.Missing != nil || m.weights.Skills == nil {
		return app.SkillWeight{ID: r.ID}
	}
	return m.weights.Skills[r.ID]
}

func compareKnownWeight(xKnown bool, x int, yKnown bool, y int) int {
	switch {
	case xKnown != yKnown:
		if xKnown {
			return -1
		}
		return 1
	case !xKnown:
		return 0
	}
	return cmp.Compare(y, x)
}

func (m *Model) compareByWeight(a, b SkillRow) int {
	wa, wb := m.weightOf(a), m.weightOf(b)
	return cmp.Or(
		compareKnownWeight(wa.AlwaysKnown, wa.AlwaysTokens, wb.AlwaysKnown, wb.AlwaysTokens),
		compareKnownWeight(wa.FullKnown, wa.FullTokens, wb.FullKnown, wb.FullTokens),
		cmp.Compare(strings.ToLower(a.RawName), strings.ToLower(b.RawName)),
		cmp.Compare(a.ID, b.ID),
	)
}

func (m *Model) sortRowsByWeight(rows []SkillRow) {
	slices.SortStableFunc(rows, m.compareByWeight)
}

func (m *Model) weightRowText(r SkillRow, nameW int) string {
	return text.WeightRow("", m.rowName(r), nameW, m.weightOf(r))
}

func (m *Model) weightNameWidth(rows []SkillRow, inner, indent int) int {
	names := make([]string, 0, len(rows))
	tailW := 0
	for _, r := range rows {
		names = append(names, m.rowName(r))
		// Measure the formatted tail directly from WeightRow to avoid duplicating its layout.
		tailW = max(tailW, ansi.StringWidth(text.WeightRow("", "", 0, m.weightOf(r))))
	}
	want := text.WeightNameWidth(names)
	avail := inner - indent - iconColumns - tailW
	if avail < 8 {
		return min(want, 8)
	}
	return min(want, avail)
}

func (m *Model) weightNoteLines(width int) []string {
	if !m.sortByWeight || len(m.skillRows) == 0 {
		return nil
	}
	var out []string
	for _, l := range text.WeightListNote() {
		out = append(out, fitLines(l, max(1, width))...)
	}
	return out
}

func (m *Model) toggleWeightSort() {
	selectedRow, hadRow := m.selectedRow()
	m.sortByWeight = !m.sortByWeight
	// In flat list mode refreshSkillsTable does not track the selected row by ID,
	// so restore it explicitly after re-sorting.
	m.refreshSkillsTable()
	if !m.themed() && hadRow {
		if idx := slices.IndexFunc(m.skillRows, func(r SkillRow) bool {
			return r.ID == selectedRow.ID && r.ParkedKey == selectedRow.ParkedKey && r.Ignored == selectedRow.Ignored
		}); idx >= 0 {
			m.skillsList.SetCursor(idx)
			m.syncSkillsScroll()
			m.refreshSelectionCache()
		}
	}
}

func (m *Model) weightSortKey() string {
	if m.sortByWeight {
		return text.TUIKeySortPrevious
	}
	return text.TUIKeySortByWeight
}

func (m *Model) agentWeightOf(id string) (app.AgentWeight, bool) {
	if !m.weightsLoaded {
		return app.AgentWeight{}, false
	}
	for _, aw := range m.weights.Agents {
		if aw.Agent == id {
			return aw, true
		}
	}
	return app.AgentWeight{}, false
}

func (m *Model) agentWeightLines(id string) []string {
	if id == "" {
		return []string{text.TUIWeightAgentNote}
	}
	aw, ok := m.agentWeightOf(id)
	if !ok {
		return []string{text.TUIWeightUnavailable}
	}
	return text.AgentWeightLines(m.agentDisplayName(id), aw)
}

func (m *Model) agentFilterWeightPrefix(w int) string {
	if m.agentFilter == "" {
		return ""
	}
	var lines []string
	if aw, ok := m.agentWeightOf(m.agentFilter); ok {
		all := text.AgentWeightLines(m.agentDisplayName(m.agentFilter), aw)
		if len(all) > 1 {
			// Skip line 0 (agent display name); the list title already names it.
			lines = all[1:]
		}
	} else {
		lines = []string{text.TUIWeightUnavailable}
	}
	var out []string
	for _, l := range lines {
		for _, wl := range fitLines(l, max(1, w)) {
			out = append(out, m.styles.muted.Render(wl))
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

func (m *Model) hasSimilar(id string) bool {
	return len(m.similarByID[id]) > 0
}

func (m *Model) similarLines(id string, wrap func(string) []string) []string {
	pairs := m.similarByID[id]
	if len(pairs) == 0 {
		return nil
	}
	var lines []string
	seen := make(map[string]bool, len(pairs))
	for _, p := range pairs {
		otherID := p.B
		if p.B == id {
			otherID = p.A
		}
		if seen[otherID] {
			continue
		}
		seen[otherID] = true
		lines = append(lines, wrap(text.TUIPanelSimilarLine(m.skillDisplayName(otherID), p.Shared))...)
	}
	return lines
}

func (m *Model) similarEmptyText() string {
	if len(m.unreadData) > 0 || m.sightings == nil {
		return text.TUISimilarIncomplete
	}
	if m.agentFilter != "" || strings.TrimSpace(m.filterInput.Value()) != "" {
		return text.TUISkillsNoneShown
	}
	return text.SimilarNone
}
