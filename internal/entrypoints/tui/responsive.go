package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

func (m *Model) boxWidth() int { return max(20, m.width) }

// bodyHeight includes the box or frame, but not the header and footer that
// View puts around it.
func (m *Model) bodyHeight() int {
	return m.height - lipgloss.Height(m.renderHeader()) - lipgloss.Height(m.renderFooter())
}

// boxRoom is how many lines of text a box that fills the body can show.
func (m *Model) boxRoom() int {
	return max(3, m.bodyHeight()-m.styles.box.GetVerticalFrameSize())
}

// limitNotes cuts lines to height and says that there is more.
func (m *Model) limitNotes(lines []string, width, height int) []string {
	if len(lines) <= height {
		return lines
	}
	more := ansi.Truncate(text.TUINotesCut, width, "…")
	return append(slices.Clone(lines[:max(0, height-1)]), m.styles.muted.Render(more))
}

// splitRoom is the single calculation for split-pane vertical height: it
// deducts the rendered header (including any unread banner), footer, prefix
// lines, and optional trailing block height.
func (m *Model) splitRoom(prefix string, extraH int) int {
	return max(8, m.bodyHeight()-strings.Count(prefix, "\n")-extraH)
}

// viewportRangeLine renders the X–Y de Z / X–Y of Z scroll indicator when vp
// holds more lines than it can show at once.
func (m *Model) viewportRangeLine(vp viewport.Model) string {
	total := vp.TotalLineCount()
	h := vp.Height()
	if h <= 0 || total <= h {
		return ""
	}
	from := vp.YOffset() + 1
	to := min(total, vp.YOffset()+h)
	return m.styles.muted.Render(text.TUILockRange(from, to, total))
}

func fitLines(content string, width int) []string {
	if content == "" {
		return nil
	}
	// Wrap on words when possible, and also break long unspaced paths.
	return strings.Split(ansi.Wrap(content, width, ""), "\n")
}

// limitLines marks omitted context rather than wrapping it into the space
// reserved for selectable rows or input controls.
func limitLines(lines []string, width, height int) []string {
	if height <= 0 {
		return nil
	}
	if len(lines) <= height {
		return lines
	}
	out := append([]string(nil), lines[:height]...)
	last := strings.TrimRight(out[height-1], " ")
	out[height-1] = ansi.Truncate(last, width-1, "") + "…"
	return out
}

// renderChoiceBox keeps every visible option on one line so the cursor and
// its window can be measured independently of potentially long names.
func (m *Model) renderChoiceBox(boxW int, title, intro, note string, rows []string, cursor, extraHeight int) string {
	inner := boxW - m.styles.box.GetHorizontalFrameSize()
	room := m.bodyHeight() - m.styles.box.GetVerticalFrameSize() - extraHeight
	heading := limitLines(fitLines(title, inner), inner, 2)
	var context []string
	if intro != "" {
		context = append(fitLines(intro, inner), "")
	} else {
		context = []string{""}
	}
	notes := fitLines(note, inner)
	if len(notes) > 0 {
		notes = append([]string{""}, notes...)
	}
	if len(heading)+len(context)+len(rows)+len(notes) > room {
		// Keep some context on screen, but never let it crowd out the options.
		notes = limitLines(notes, inner, 3)
		left := max(0, room-len(heading)-1-min(len(rows), 2))
		context = limitLines(context, inner, max(0, left-len(notes)))
		notes = limitLines(notes, inner, left-len(context))
	}
	visible := max(1, room-len(heading)-len(context)-len(notes))
	start, end := 0, len(rows)
	if len(rows) > visible {
		visible = max(1, visible-1) // the range takes one row
		cursor = min(max(0, cursor), len(rows)-1)
		start = min(max(0, cursor-visible+1), len(rows)-visible)
		end = start + visible
	}
	lines := append(heading, context...)
	for _, row := range rows[start:end] {
		lines = append(lines, ansi.Truncate(row, inner, "…"))
	}
	if end-start < len(rows) {
		rangeHint := text.TUILockRange(start+1, end, len(rows))
		lines = append(lines, m.styles.muted.Render(rangeHint))
	}
	lines = append(lines, notes...)
	return m.styles.box.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m *Model) openSkillDetail() {
	m.mode = modeSkillDetail
	m.layoutSkillDetail()
	m.detailViewport.GotoTop()
}

func (m *Model) layoutSkillDetail() {
	var detail string
	if m.selectedProj != nil {
		detail = PresentProjectSkillDetail(*m.selectedProj)
	} else {
		skill := m.selectedSk
		skill.Locations = slices.Clone(skill.Locations)
		for i := range skill.Locations {
			skill.Locations[i].Path = m.tilde(skill.Locations[i].Path)
		}
		sightings := slices.Clone(m.sightings[skill.ID])
		for i := range sightings {
			sightings[i].Entry = m.tilde(sightings[i].Entry)
		}
		activity := app.SkillActivity(m.history, m.operations, m.selectedSk)
		detail = presentSkillDetail(skill, sightings, m.app.AgentName, activity, m.app.Now(), m.webSites[skill.ID])
		if sim := m.similarLines(skill.ID, func(s string) []string { return []string{s} }); len(sim) > 0 {
			detail += "\n" + strings.Join(sim, "\n") + "\n"
		}
	}
	inner := m.boxWidth() - m.styles.box.GetHorizontalFrameSize()
	lines := fitLines(detail, inner)
	m.detailScroll = false
	room := m.bodyHeight() - m.styles.box.GetVerticalFrameSize()
	if len(lines) > room {
		m.detailScroll = true
		room = m.bodyHeight() - m.styles.box.GetVerticalFrameSize()
	}
	m.detailViewport.SetWidth(inner)
	m.detailViewport.SetHeight(max(1, min(room, len(lines))))
	m.detailViewport.SetContent(strings.Join(lines, "\n"))
}

// installReviewLayout keeps the question, risk and controls visible. When
// summary text would leave too little room for the files, the complete notes
// move into the review viewport instead of being lost.
func (m *Model) installReviewLayout(boxW int) (head, help, overflow string) {
	rev := m.v2.revision
	sum := text.TUIInstallSummary(rev.Prepared.Resolved.Key, rev.Repo, rev.Site)
	step := m.styles.title.Render(text.TUIInstallStep(2))
	risk := text.TUIInstallRiskLine(rev.Prepared.Labels)
	brings := text.TUIInstallBrings(rev.Prepared.Labels)
	question := m.styles.title.Render(sum.Question)
	frame := m.styles.frame.Width(boxW)
	help = m.styles.muted.Width(boxW).Render(text.TUIInstallReview)
	head = frame.Render(step + "\n" + question + "\n" + strings.Join(sum.Lines, "\n") + "\n" + risk + "\n" + brings)
	room := m.bodyHeight() - lipgloss.Height(help) - m.styles.box.GetVerticalFrameSize()
	if room-lipgloss.Height(head) < 3 {
		inner := boxW - frame.GetHorizontalFrameSize()
		head = frame.Render(step + "\n" + ansi.Truncate(question, inner, "…") + "\n" + ansi.Truncate(risk, inner, "…"))
		overflow = strings.Join(append([]string{sum.Question}, sum.Lines...), "\n") + "\n" + risk + "\n" + brings
	}
	return head, help, overflow
}

func (m *Model) layoutInstallReview() {
	w := m.boxWidth()
	head, help, overflow := m.installReviewLayout(w)
	room := m.bodyHeight() - m.styles.box.GetVerticalFrameSize() - lipgloss.Height(head) - lipgloss.Height(help)
	inner := max(1, w-m.styles.box.GetHorizontalFrameSize())
	var prefix string
	if overflow != "" {
		prefix = strings.Join(fitLines(overflow, inner), "\n") + "\n\n"
	}
	if caps := m.formatInstallCapsBlock(m.v2.reviewCaps, m.v2.reviewCapsErr, m.v2.reviewCapsLoaded, inner); caps != "" {
		prefix += caps + "\n\n"
	}
	m.v2.review.SetWidth(inner)
	content := prefix + m.v2.reviewContent
	h := max(1, min(room, m.height-16))
	m.v2.review.SetHeight(h)
	m.v2.review.SetContent(content)
	if m.v2.review.TotalLineCount() > h && h > 1 {
		m.v2.review.SetHeight(h - 1)
	}
}

func (m *Model) resizeComponents() {
	tableHeight := max(6, m.height-8)

	m.skillsList.SetHeight(tableHeight)
	m.updatesList.SetHeight(tableHeight)
	m.historyList.SetHeight(tableHeight)

	w := m.boxWidth()
	m.layoutDiff()
	if m.mode == modeDiff && m.diffReady {
		m.refreshDiffContent()
	}
	if m.mode == modeConfirmApply {
		m.layoutConfirmApply()
	}
	if m.mode == modeConfirmApplyAll {
		m.layoutApplyAll()
	}
	m.intervalInput.SetWidth(max(1, w-m.styles.box.GetHorizontalFrameSize()-lipgloss.Width(m.intervalInput.Prompt)))
	if m.mode == modeSkillDetail {
		m.layoutSkillDetail()
	}
	m.resizeManage()
	m.layoutHelp()
	m.syncAllScrolls()
}

func (m *Model) syncActiveScroll() {
	switch m.mode {
	case modeSkillDocument:
		m.clampDocScroll()
		return
	case modeCompareAgents:
		m.clampCompareScroll()
		return
	case modeCompareSkills:
		m.clampSkillCompScroll()
		return
	}
	switch m.screen {
	case ScreenSkills:
		m.syncSkillsScroll()
	case ScreenUpdates:
		m.syncUpdatesScroll()
	case ScreenHistory:
		m.syncHistoryScroll()
	case ScreenInstall:
		if m.app != nil && m.app.HasCatalog() {
			m.syncCatalogScroll()
		}
	case ScreenDoctor:
		if m.v2.findingsLoaded {
			m.syncDoctorScroll()
		}
	}
}

func (m *Model) syncAllScrolls() {
	m.syncSkillsScroll()
	m.syncUpdatesScroll()
	m.syncHistoryScroll()
	if m.app != nil && m.app.HasCatalog() {
		m.syncCatalogScroll()
	}
	if m.v2.findingsLoaded {
		m.syncDoctorScroll()
	}
	if m.mode == modeSkillDocument {
		m.clampDocScroll()
	}
	if m.mode == modeCompareAgents {
		m.clampCompareScroll()
	}
	if m.mode == modeCompareSkills {
		m.clampSkillCompScroll()
	}
}
