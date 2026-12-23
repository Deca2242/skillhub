package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/updates"
)

// The navigation of UX3 (S13, L85): four tabs with counters that tab goes
// through, Historial (h) and Ajustes (c) opened from any tab and closed
// with esc, z that undoes the last operation of the session, and the
// filters of the Skills list by state (f) and by agent (g).

// tabs are the four tabs, in the order of their numbers and of tab.
var tabs = []Screen{ScreenSkills, ScreenUpdates, ScreenInstall, ScreenDoctor}

// lastOp is the operation z undoes: a version 2 operation by its snapshot,
// or a version 1 update. With neither, why tells z what to say.
type lastOp struct {
	snapshot string
	update   updates.UndoRequest
	why      string
}

// handleNavKey handles the keys every tab shares.
func (m *Model) handleNavKey(k string) tea.Cmd {
	switch k {
	case "1", "2", "3", "4":
		target := tabs[k[0]-'1']
		if target == ScreenDoctor {
			if !m.loaded {
				m.screen = ScreenDoctor
				return nil
			}
			return m.openDoctor()
		}
		m.screen = target
		m.syncActiveScroll()
	case "tab":
		i := slices.Index(tabs, m.screen)
		next := tabs[(i+1)%len(tabs)]
		if i < 0 {
			next = ScreenSkills
		}
		if next == ScreenDoctor && m.loaded {
			return m.openDoctor()
		}
		m.screen = next
		m.syncActiveScroll()
	case "shift+tab":
		i := slices.Index(tabs, m.screen)
		prev := tabs[(i-1+len(tabs))%len(tabs)]
		if i < 0 {
			prev = ScreenSkills
		}
		if prev == ScreenDoctor && m.loaded {
			return m.openDoctor()
		}
		m.screen = prev
		m.syncActiveScroll()
	case "h", "c":
		if slices.Contains(tabs, m.screen) {
			m.back = m.screen
		}
		m.screen = ScreenHistory
		if k == "c" {
			m.screen = ScreenSettings
		}
		m.syncActiveScroll()
	case "z":
		return m.undoLast()
	}
	return m.loadCatalogOnEntry()
}

// undoLast opens the undo of the last operation of the session, with its
// summary and confirmation, as u does in Historial; or tells why there is
// none.
func (m *Model) undoLast() tea.Cmd {
	if m.busy || !m.loaded {
		return nil
	}
	switch l := m.last; {
	case l.snapshot != "":
		return m.startPlan(app.Request{Action: app.ActionUndo, Snapshot: l.snapshot})
	case l.update.Target != "":
		m.pendingUndoReq = l.update
		m.pendingUndoSaved = ""
		m.details = false
		m.mode = modeConfirmUndo
	case l.why != "":
		m.status = l.why
	default:
		m.status = text.TUIZNothing
	}
	return nil
}

func (m *Model) headerLine() string {
	var rendered []string
	for _, t := range tabs {
		label := text.TUITab(m.tabLabel(t))
		if t == m.screen {
			rendered = append(rendered, m.styles.tabActive.Render(label))
		} else {
			rendered = append(rendered, m.styles.tabInactive.Render(label))
		}
	}
	switch m.screen {
	case ScreenHistory:
		rendered = append(rendered, m.styles.tabActive.Render(text.TUITitleHistory))
	case ScreenSettings:
		rendered = append(rendered, m.styles.tabActive.Render(text.TUITitleSettings))
	}
	return m.styles.header.Render(text.TUIAppTitle) + "  " + lipgloss.JoinHorizontal(lipgloss.Top, rendered...)
}

func (m *Model) headerFitsCompactShortcuts() bool {
	header := m.headerLine()
	if lipgloss.Width(header+"  "+m.styles.muted.Render(text.TUIHeaderShortcuts)) <= m.boxWidth() {
		return true
	}
	return lipgloss.Width(header+"  "+m.styles.muted.Render(text.TUIHeaderShortcutsCompact)) <= m.boxWidth()
}

// renderHeader names the four tabs with their counters and, when the
// terminal has room, the shortcuts; an open shortcut is named after them.
func (m *Model) renderHeader() string {
	line := m.renderHeaderLine()
	if banner := m.unreadBanner(); banner != "" {
		return line + "\n" + banner
	}
	return line
}

// hasUnread reports whether the last reading left something unread.
func (m *Model) hasUnread() bool { return len(m.unreadData) > 0 || len(m.unreadActions) > 0 }

// unreadBanner names what the last reading could not read, so the user sees
// why no action is offered (docs/design-v3.md, rule R6). It is empty when
// everything was read.
func (m *Model) unreadBanner() string {
	if !m.loaded {
		return ""
	}
	var all []app.ReadWarning
	for _, w := range append(slices.Clone(m.unreadData), m.unreadActions...) {
		if !slices.ContainsFunc(all, func(x app.ReadWarning) bool { return x.Path == w.Path }) {
			all = append(all, w)
		}
	}
	if len(all) == 0 {
		return ""
	}
	const shown = 3
	var lines []string
	for i, w := range all {
		if i == shown {
			lines = append(lines, text.TUIUnreadMore(len(all)-shown))
			break
		}
		lines = append(lines, text.UnreadWarning(w))
	}
	lines = append(lines, text.UnreadNote)
	var out []string
	for _, l := range lines {
		for _, wrapped := range fitLines(l, m.boxWidth()) {
			out = append(out, m.styles.warnText.Render(wrapped))
		}
	}
	return strings.Join(out, "\n")
}

func (m *Model) renderHeaderLine() string {
	header := m.headerLine()
	if more := header + "  " + m.styles.muted.Render(text.TUIHeaderShortcuts); lipgloss.Width(more) <= m.boxWidth() {
		return more
	}
	if compact := header + "  " + m.styles.muted.Render(text.TUIHeaderShortcutsCompact); lipgloss.Width(compact) <= m.boxWidth() {
		return compact
	}
	if lipgloss.Width(header) <= m.boxWidth() {
		return header
	}
	// On narrow terminals keep the active tab visible instead of showing
	// only the first tabs.
	active := text.TUITab(m.tabLabel(m.screen))
	switch m.screen {
	case ScreenHistory:
		active = text.TUITitleHistory
	case ScreenSettings:
		active = text.TUITitleSettings
	}
	return ansi.Truncate(m.styles.header.Render(text.TUIAppTitle)+"  "+m.styles.tabActive.Render(active), m.boxWidth(), "…")
}

// tabLabel is a tab's label and its counter, -1 for none: Skills counts
// its skills, Actualizar the pending updates and Salud what it can repair.
// A counter of what needs attention is shown only when it is not zero.
func (m *Model) tabLabel(t Screen) (string, int) {
	switch t {
	case ScreenSkills:
		if !m.loaded {
			return text.TUITabSkills, -1
		}
		return text.TUITabSkills, len(m.allRows)
	case ScreenUpdates:
		n := 0
		for _, c := range m.candidates {
			if c.State == domain.CandidatePending {
				n++
			}
		}
		return text.TUITabUpdates, nonZero(n)
	case ScreenInstall:
		return text.TUITabInstall, -1
	}
	return text.TUITabHealth, nonZero(m.health)
}

func nonZero(n int) int {
	if n <= 0 {
		return -1
	}
	return n
}

// The filters of the Skills list.

// disabledRow reports a disabled skill's row.
func (m *Model) disabledRow(r SkillRow) bool {
	if r.ParkedKey != "" {
		return true
	}
	s, _ := m.skillByID(r.ID)
	return s.State == domain.StateDisabled
}

// problemRow reports a row with something to fix: a warning state, a
// broken link, or a skill in OFF/ that agents still see.
func (m *Model) problemRow(r SkillRow) bool {
	if r.Kind == RowWarn {
		return true
	}
	acts := m.actions[r.ID]
	return len(acts.BrokenLinks) > 0 || acts.Off
}

// updateRow reports a skill with an update available.
func (m *Model) updateRow(r SkillRow) bool {
	s, ok := m.skillByID(r.ID)
	return ok && s.State == domain.StateUpdateAvailable
}

// keeps reports whether the state filter f keeps r.
func (m *Model) keeps(f text.SkillFilter, r SkillRow) bool {
	// Only the «ignoradas» filter shows the ignored skills, and only them.
	if r.Ignored != (f == text.FilterIgnored) {
		return false
	}
	if m.similarFilter {
		return m.hasSimilar(r.ID)
	}
	switch f {
	case text.FilterActive:
		return !m.disabledRow(r)
	case text.FilterDisabled:
		return m.disabledRow(r)
	case text.FilterProblems:
		return m.problemRow(r)
	case text.FilterUpdates:
		return m.updateRow(r)
	}
	return true
}

// seenBy are the agents that see the row's skill: none for a disabled one.
func (m *Model) seenBy(r SkillRow) []string {
	if r.ParkedKey != "" || r.Project != nil {
		return nil
	}
	if ids, ok := m.visibility[r.ID]; ok || m.visibility != nil {
		return ids
	}
	s, _ := m.skillByID(r.ID)
	var ids []string
	for _, l := range s.Locations {
		if l.AgentID != domain.StoreAgentID {
			ids = append(ids, l.AgentID)
		}
	}
	return ids
}

// counts are the numbers of the summary line, over every row.
func (m *Model) counts() text.SkillCounts {
	c := text.SkillCounts{Total: len(m.allRows), Ignored: len(m.ignored)}
	for _, r := range m.allRows {
		if m.disabledRow(r) {
			c.Disabled++
		} else {
			c.Active++
		}
		if m.updateRow(r) {
			c.Updates++
		}
		if m.problemRow(r) {
			c.Problems++
		}
	}
	return c
}

// nextFilter moves f to the next state filter, including the similar-skills
// filter after FilterIgnored so every existing filter keeps its position.
func (m *Model) nextFilter() {
	switch {
	case m.similarFilter:
		m.similarFilter = false
		m.stateFilter = text.FilterAll
	case m.stateFilter == text.FilterIgnored:
		m.stateFilter = text.FilterAll
		m.similarFilter = true
	default:
		m.stateFilter = m.stateFilter.Next()
	}
	m.skillsList.SetCursor(0)
	m.refreshSkillsTable()
}

// agentDisplayName returns the human-readable name for a harness ID.
func (m *Model) agentDisplayName(id string) string {
	if m.app != nil {
		return m.app.AgentName(id)
	}
	return id
}

// agentSkillCounts returns, by harness ID, how many rows in m.allRows each
// agent sees.
func (m *Model) agentSkillCounts() map[string]int {
	counts := map[string]int{}
	for _, r := range m.allRows {
		var rowSeen []string
		for _, id := range m.seenBy(r) {
			if slices.Contains(rowSeen, id) {
				continue
			}
			rowSeen = append(rowSeen, id)
			counts[id]++
		}
	}
	return counts
}

// filterAgentsData returns the selectable agent IDs ("" for all, followed by
// detected agents sorted by display name) and the count of known agents that
// were not detected on this machine.
func (m *Model) filterAgentsData() (ids []string, undetected int) {
	var seen []string
	for _, r := range m.allRows {
		for _, id := range m.seenBy(r) {
			if !slices.Contains(seen, id) {
				seen = append(seen, id)
			}
		}
	}
	for _, id := range m.detectedAgents.Detected {
		if !slices.Contains(seen, id) {
			seen = append(seen, id)
		}
	}
	undetected = len(m.detectedAgents.Undetected)
	slices.SortFunc(seen, func(a, b string) int {
		return strings.Compare(m.agentDisplayName(a), m.agentDisplayName(b))
	})
	return append([]string{""}, seen...), undetected
}

// filterAgents are the agents the filter offers: every detected agent (and
// any agent that sees a skill), by readable name. The first choice, "", is
// every agent.
func (m *Model) filterAgents() []string {
	ids, _ := m.filterAgentsData()
	return ids
}

func (m *Model) clampAgentCursor(n int) {
	if n <= 0 {
		m.agentCursor = 0
		return
	}
	m.agentCursor = min(max(0, m.agentCursor), n-1)
}

// openAgentFilter shows the list of agents, with the cursor on the one
// shown now.
func (m *Model) openAgentFilter() {
	m.compareFirst = ""
	m.agentCursor = max(0, slices.Index(m.filterAgents(), m.agentFilter))
	m.mode = modeAgentFilter
}

func (m *Model) handleAgentFilterKey(k string) (tea.Model, tea.Cmd) {
	agents := m.filterAgents()
	m.clampAgentCursor(len(agents))
	switch k {
	case "up", "k":
		m.agentCursor = max(0, m.agentCursor-1)
	case "down", "j":
		m.agentCursor = min(len(agents)-1, m.agentCursor+1)
	case "esc", "q":
		m.compareFirst = ""
		m.mode = modeNormal
	case "m":
		if len(agents) == 0 {
			return m, nil
		}
		chosen := agents[m.agentCursor]
		if chosen == "" {
			return m, nil
		}
		detectedCount := len(agents) - 1
		if detectedCount <= 1 {
			m.compareFirst = ""
			m.openCompareAgents(chosen, chosen, true)
			return m, nil
		}
		if m.compareFirst == "" {
			m.compareFirst = chosen
			return m, nil
		}
		first := m.compareFirst
		m.compareFirst = ""
		m.openCompareAgents(first, chosen, false)
	case "enter":
		if len(agents) == 0 {
			m.mode = modeNormal
			return m, nil
		}
		m.compareFirst = ""
		m.agentFilter = agents[m.agentCursor]
		m.mode = modeNormal
		m.skillsList.SetCursor(0)
		m.refreshSkillsTable()
	}
	return m, nil
}

func (m *Model) renderAgentFilter(boxW int) string {
	agents, undetected := m.filterAgentsData()
	cursor := m.agentCursor
	if len(agents) == 0 {
		cursor = 0
	} else {
		cursor = min(max(0, cursor), len(agents)-1)
	}
	counts := m.agentSkillCounts()
	items := make([]string, 0, len(agents))
	for _, id := range agents {
		if id == "" {
			items = append(items, text.TUIAgentFilterAll)
			continue
		}
		aw, ok := m.agentWeightOf(id)
		items = append(items, text.TUIAgentFilterItem(m.agentDisplayName(id), counts[id])+text.TUIAgentFilterWeightSuffix(aw, ok))
	}
	intro := text.TUIAgentFilterHint
	if m.compareFirst != "" {
		intro += "\n" + m.styles.selected.Render(text.TUICompareFirstMarked(m.agentDisplayName(m.compareFirst)))
	}
	selectedID := ""
	if cursor >= 0 && cursor < len(agents) {
		selectedID = agents[cursor]
	}
	inner := max(10, boxW-m.styles.frame.GetHorizontalFrameSize())
	var weightLines []string
	for _, l := range m.agentWeightLines(selectedID) {
		weightLines = append(weightLines, fitLines(l, inner)...)
	}
	weightFrame := m.styles.frame.Width(boxW).Render(strings.Join(weightLines, "\n"))
	rows := strings.Split(strings.TrimSuffix(PresentChoices(items, cursor), "\n"), "\n")
	choices := m.renderChoiceBox(boxW, m.styles.title.Render(text.TUIAgentFilterQuestion), intro,
		m.styles.muted.Render(text.TUIAgentFilterUndetected(undetected)), rows, cursor, lipgloss.Height(weightFrame))
	return lipgloss.JoinVertical(lipgloss.Left, choices, weightFrame)
}

// helpLines are the lines of the help: one per screen, so that a letter
// means one thing in each.
func (m *Model) helpLines() []string {
	install := text.TUIHelpInstall
	if m.app.HasCatalog() {
		install = text.TUIHelpInstallCatalog
	}
	if m.inProject() {
		install += " " + text.TUIHelpCopy
	}
	lines := []string{
		text.TUIMsgHelpTitle,
		"",
		text.TUIHelpGlobal,
		text.TUIHelpLists,
		text.TUIHelpSkills,
		text.TUIHelpSkills2,
		text.TUISkillsExclusions,
		text.TUIHelpUpdates,
		text.TUIHelpDiff,
		install,
		text.TUIHelpDoctor,
		text.TUIHelpHistory,
		text.TUIHelpSetting,
		text.TUIHelpPlan,
		text.TUIMsgHelpClose,
	}
	if m.aiOn {
		// The AI summary is listed only while it is configured (ai.go).
		i := slices.Index(lines, text.TUIHelpSkills2) + 1
		lines = slices.Insert(lines, i, text.TUIHelpAI)
	}
	return lines
}

// layoutHelp fits the help to the terminal: when it does not fit, it goes
// in a viewport the arrows scroll, with a line that says so.
func (m *Model) layoutHelp() {
	boxW := max(20, m.width)
	inner := max(10, boxW-4) // the frame's border and padding
	wrapped := m.styles.plain.Width(inner).Render(strings.Join(m.helpLines(), "\n"))
	// header (including any unread banner), frame border, and the footer
	room := m.bodyHeight() - 2
	m.v2.helpScroll = lipgloss.Height(wrapped) > room
	if !m.v2.helpScroll {
		return
	}
	m.v2.help.SetWidth(inner)
	m.v2.help.SetHeight(max(3, room-1)) // the scroll hint takes a line
	m.v2.help.SetContent(wrapped)
}

func (m *Model) renderHelp(boxW int) string {
	if m.v2.helpScroll {
		return m.styles.frame.Width(boxW).Render(m.v2.help.View()) + "\n" +
			m.styles.muted.Width(boxW).Render(text.TUIHelpScroll)
	}
	return m.styles.frame.Width(boxW).Render(strings.Join(m.helpLines(), "\n"))
}

func (m *Model) renderFooter() string {
	w := max(20, m.width)
	var keys string
	switch m.mode {
	case modePlan:
		// A confirmation shows its own keys, whatever the screen; a plan's
		// detail scrolls.
		keys = text.TUIConfirmFooter
		if m.v2.plan.Missing != nil && m.v2.plan.Missing.NeedsApproval {
			keys = text.TUIConfirmFooterWarn
		}
	case modeConfirmApply, modeConfirmUndo, modeAIConfirm:
		keys = text.TUIConfirmFooterShort
	case modeConfirmApplyAll:
		keys = text.TUIScrollConfirmFooter
	case modeNormal, modeFilter, modeEditInterval:
		keys = m.screenKeys()
	case modeCatalogSearch:
		keys = text.TUICatalogSearchKeys
	case modeSkillDetail:
		keys = text.TUIKeysSkillDetail
		if m.selectedProj != nil {
			keys = text.TUIKeysSkillDetailBack
		} else if _, _, ok := m.homonymPair(m.selectedSk.ID); ok {
			keys = text.TUIKeysSkillDetailCompare
		}
		if m.detailScroll {
			keys += text.TUIKeyScrollHint
		}
	case modeSkillDocument:
		keys = text.TUIKeysDocument
	case modeAgentFilter:
		keys = text.TUIKeysAgentFilter
	case modeCompareAgents:
		keys = text.TUIKeysCompareAgents
	case modeCompareSkills:
		keys = text.TUIKeysCompareSkills
	case modeChecks, modeInstallTargets, modeUnignore:
		keys = text.TUIKeysChecks
	case modeEditThemes:
		keys = text.TUIKeysEditThemes
	case modeInstallPick:
		keys = text.TUIKeysInstallPick
	case modeCopyOrigin:
		keys = text.TUICopyKeys(true)
	case modeCopy:
		keys = text.TUICopyKeys(false)
	case modeLockList:
		keys = text.TUILockListKeys()
	case modeLockReview:
		keys = text.TUILockReviewKeys()
	case modeLockContent:
		keys = text.TUILockContentKeys()
	case modeLockTargets:
		keys = text.TUIKeysChecks
	}
	var parts []string
	if m.isSpinning() {
		label := m.status
		if label == "" && m.catalogLoading {
			label = text.TUICatalogLoading
		}
		line := m.spinner.View()
		if label != "" {
			line += " " + label
		}
		parts = append(parts, m.styles.statusBar.Inherit(m.styles.infoText).Width(w).Render(line))
	} else if m.status != "" {
		parts = append(parts, m.renderSemanticStatus(w))
	}
	if m.mode == modeNormal && m.screen != ScreenHistory && m.screen != ScreenSettings && !m.headerFitsCompactShortcuts() {
		if keys != "" {
			keys += " • " + text.TUIHeaderShortcutsCompact
		} else {
			keys = text.TUIHeaderShortcutsCompact
		}
	}
	if keys != "" {
		parts = append(parts, m.styles.muted.Width(w).Render(keys))
	}
	return strings.Join(parts, "\n")
}

func (m *Model) renderSemanticStatus(w int) string {
	switch m.statusKind {
	case statusError:
		return m.styles.errorText.Padding(0, 1).Width(w).Render("✗ " + m.status)
	case statusWarn:
		return m.styles.warnText.Padding(0, 1).Width(w).Render("! " + m.status)
	case statusSuccess:
		return m.styles.successText.Padding(0, 1).Width(w).Render("✓ " + m.status)
	default:
		return m.styles.statusBar.Width(w).Render(m.status)
	}
}

// screenKeys are the keys of the active screen, and of its selected row.
func (m *Model) screenKeys() string {
	if !m.loaded && m.screen != ScreenSettings {
		return text.TUIHelpGlobal
	}
	switch m.screen {
	case ScreenSkills:
		return m.skillsKeys()
	case ScreenUpdates:
		return m.updatesKeys()
	case ScreenHistory:
		return m.historyKeys()
	case ScreenSettings:
		return m.settingsKeys()
	case ScreenInstall:
		if m.app.HasCatalog() {
			if entry, ok := m.selectedCatalogEntry(); ok && entry.Installable && !entry.Installed {
				return m.withCopyKey(text.TUICatalogFooterInstall)
			}
			return m.withCopyKey(text.TUICatalogFooter)
		}
		return m.withCopyKey(text.TUIKeysInstallStart)
	case ScreenDoctor:
		return m.doctorKeys()
	}
	return text.TUIHelpGlobal
}
