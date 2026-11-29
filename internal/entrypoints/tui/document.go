package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

type skillDocumentLoadedMsg struct {
	id         int
	doc        app.SkillDocument
	returnMode viewMode
	err        error
}

func skillDocumentCmd(a *app.App, sk domain.Skill, returnMode viewMode, id int) tea.Cmd {
	return func() tea.Msg {
		doc, err := a.SkillDocument(sk)
		return skillDocumentLoadedMsg{id: id, doc: doc, returnMode: returnMode, err: err}
	}
}

func (m *Model) openSkillDocument(sk domain.Skill, returnMode viewMode) (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}
	m.busy = true
	return m, skillDocumentCmd(m.app, sk, returnMode, m.ask())
}

func (m *Model) handleSkillDocumentLoaded(msg skillDocumentLoadedMsg) {
	if msg.id == m.v2.asked.id {
		m.busy = false
	}
	if !m.fresh(msg.id) {
		if !m.busy {
			m.dropStale()
		}
		return
	}
	if msg.err != nil {
		m.status = text.SafeLine(msg.err.Error())
		return
	}
	m.docView = msg.doc
	m.docScroll = 0
	m.docReturnMode = msg.returnMode
	m.mode = modeSkillDocument
}

func (m *Model) handleDocumentKey(k string) (tea.Model, tea.Cmd) {
	maxScroll := m.docMaxScroll()
	switch k {
	case "esc", "q":
		m.mode = m.docReturnMode
	case "up", "k":
		m.docScroll = max(0, min(m.docScroll, maxScroll)-1)
	case "down", "j":
		m.docScroll = min(maxScroll, m.docScroll+1)
	case "pgup":
		m.docScroll = max(0, min(m.docScroll, maxScroll)-10)
	case "pgdown":
		m.docScroll = min(maxScroll, m.docScroll+10)
	case "home":
		m.docScroll = 0
	case "end":
		m.docScroll = maxScroll
	}
	return m, nil
}

func (m *Model) docWrappedLines(boxW int) []string {
	innerW := max(20, boxW-6)
	formatted := strings.TrimRight(text.TUIDocumentFormat(m.docView), "\n")
	wrapped := m.styles.plain.Width(innerW).Render(formatted)
	return strings.Split(wrapped, "\n")
}

func (m *Model) docMaxScroll() int {
	lines := m.docWrappedLines(max(20, m.width))
	maxH := max(6, m.height-6)
	if len(lines) <= maxH {
		return 0
	}
	viewH := max(1, maxH-1)
	return len(lines) - viewH
}

func (m *Model) clampDocScroll() {
	m.docScroll = min(max(0, m.docScroll), m.docMaxScroll())
}

func (m *Model) renderSkillDocument(boxW int) string {
	innerW := max(20, boxW-6)
	lines := m.docWrappedLines(boxW)

	maxH := max(6, m.height-6)
	if len(lines) <= maxH {
		return m.styles.box.Width(boxW).Render(strings.Join(lines, "\n"))
	}

	viewH := max(1, maxH-1)
	scroll := min(max(0, m.docScroll), len(lines)-viewH)
	end := min(len(lines), scroll+viewH)
	hint := ansi.Truncate(text.TUIDocumentScrollHint(scroll+1, end, len(lines)), innerW, "…")
	visible := append(slices.Clone(lines[scroll:end]), m.styles.muted.Render(hint))
	return m.styles.box.Width(boxW).Render(strings.Join(visible, "\n"))
}
