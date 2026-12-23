package tui

import (
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// The keys of the TUI are lower case letters (L79). A capital letter does
// what its lower case does, in case Caps Lock is on, and is never shown.
// Only the keys that act are folded: the text typed in a filter or a
// prompt reaches its input as it was typed.

// keySkillDocument opens the read-only local SKILL.md document view.
const keySkillDocument = "v"

// keyCompareSkills opens the read-only homonym skill comparison view.
const keyCompareSkills = "m"

// keyOf is the key msg names, with a single capital letter folded to its
// lower case.
func keyOf(msg tea.KeyPressMsg) string {
	s := msg.String()
	r, size := utf8.DecodeRuneInString(s)
	if size == len(s) && unicode.IsUpper(r) {
		return string(unicode.ToLower(r))
	}
	return s
}

// listCursor tracks a list's selected row index and page height without
// allocating a table.Model. Half-page keys (d, u) and g/G are intentionally
// left unbound because d disables a skill, u undoes, and g filters by agent.
type listCursor struct {
	cursor int
	len    int
	height int
}

func newListCursor() listCursor {
	return listCursor{height: 12}
}

func (l *listCursor) Cursor() int { return l.cursor }

func (l *listCursor) SetLen(n int) {
	l.len = max(0, n)
	if l.len == 0 {
		l.cursor = 0
		return
	}
	l.cursor = min(max(0, l.cursor), l.len-1)
}

func (l *listCursor) SetCursor(n int) {
	if l.len == 0 {
		l.cursor = 0
		return
	}
	l.cursor = min(max(0, n), l.len-1)
}

func (l *listCursor) SetHeight(h int) {
	l.height = max(1, h)
}

func (l *listCursor) HandleKey(k string) bool {
	if l.len == 0 {
		return false
	}
	page := max(1, l.height)
	switch k {
	case "up":
		l.cursor = max(0, l.cursor-1)
	case "down":
		l.cursor = min(l.len-1, l.cursor+1)
	case "pgup":
		l.cursor = max(0, l.cursor-page)
	case "pgdown":
		l.cursor = min(l.len-1, l.cursor+page)
	case "home":
		l.cursor = 0
	case "end":
		l.cursor = l.len - 1
	default:
		return false
	}
	return true
}

func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m.requestQuit()
	}
	k := keyOf(msg)
	if m.mode == modeRecover {
		if k == "q" {
			return m.requestQuit()
		}
		if (k == "r" || k == "enter") && !m.busy {
			m.beginWrite()
			m.setStatus(statusInfo, text.TUIMsgRecovering)
			return m, recoverCmd(m.app)
		}
		return m, nil
	}

	switch m.mode {
	case modeHelp:
		if k == "?" || k == "esc" || k == "q" {
			m.mode = modeNormal
			return m, nil
		}
		var cmd tea.Cmd
		m.v2.help, cmd = m.v2.help.Update(msg)
		return m, cmd
	case modeFilter:
		return m.handleFilterKey(msg)
	case modeEditInterval:
		return m.handleEditIntervalKey(msg)
	case modeSkillDetail:
		switch k {
		case "esc", "enter", "q":
			m.selectedProj = nil
			m.selectedSk = domain.Skill{}
			m.mode = modeNormal
			return m, nil
		case "up", "down", "pgup", "pgdown":
			var cmd tea.Cmd
			m.detailViewport, cmd = m.detailViewport.Update(msg)
			return m, cmd
		}
		if m.selectedProj != nil {
			return m, nil
		}
		if k == keySkillDocument {
			return m.openSkillDocument(m.selectedSk, modeSkillDetail)
		}
		if k == keyCompareSkills {
			if first, second, ok := m.homonymPair(m.selectedSk.ID); ok {
				return m.openCompareSkills(first, second, modeSkillDetail)
			}
			return m, nil
		}
		return m, nil
	case modeSkillDocument:
		return m.handleDocumentKey(k)
	case modeDiff:
		return m.handleDiffKey(k, msg)
	case modeConfirmApply:
		return m.handleConfirmApplyKey(k, msg)
	case modeConfirmApplyAll:
		return m.handleConfirmApplyAllKey(k, msg)
	case modeConfirmUndo:
		return m.handleConfirmUndoKey(k)
	case modePrompt:
		return m.handlePromptKey(msg)
	case modePlan:
		return m.handlePlanKey(k, msg)
	case modeCatalogSearch:
		return m.handleCatalogSearchKey(msg)
	case modeInstallSource, modeInstallTargets:
		return m.handleInstallInputKey(msg)
	case modeInstallPick:
		return m.handleInstallPickKey(k)
	case modeInstallReview:
		return m.handleInstallReviewKey(k, msg)
	case modeRepairs, modeCanonical:
		return m.handleChooseKey(k)
	case modeAgentFilter:
		return m.handleAgentFilterKey(k)
	case modeCompareAgents:
		return m.handleCompareKey(k)
	case modeCompareSkills:
		return m.handleCompareSkillsKey(k)
	case modeChecks:
		return m.handleChecksKey(k)
	case modeUnignore:
		return m.handleUnignoreKey(k)
	case modeEditThemes:
		return m.handleThemeEditKey(k)
	case modeAIConfirm:
		return m.handleAIConfirmKey(k)
	case modeCopyOrigin:
		return m.handleCopyOriginKey(msg)
	case modeCopy:
		return m.handleCopyKey(msg)
	case modeLockList:
		return m.handleLockListKey(k)
	case modeLockReview:
		return m.handleLockReviewKey(k)
	case modeLockContent:
		return m.handleLockContentKey(k)
	case modeLockTargets:
		return m.handleLockTargetsKey(k)
	}

	switch k {
	case "q":
		return m.requestQuit()
	case "?":
		m.mode = modeHelp
		m.layoutHelp()
		m.v2.help.GotoTop()
		return m, nil
	case "1", "2", "3", "4", "tab", "shift+tab", "h", "c", "z":
		return m, m.handleNavKey(k)
	case "esc":
		if m.cancelInFlightOnEsc() {
			return m, nil
		}
		if m.screen == ScreenHistory || m.screen == ScreenSettings {
			m.screen = m.back
			m.syncActiveScroll()
			return m, m.loadCatalogOnEntry()
		}
	case "r", "ctrl+r", "f5":
		return m, m.handleReloadKey(k)
	}

	if !m.loaded {
		return m, nil
	}

	switch m.screen {
	case ScreenSkills:
		return m.handleSkillsKey(k, msg)
	case ScreenUpdates:
		return m.handleUpdatesKey(k, msg)
	case ScreenHistory:
		return m.handleHistoryKey(k, msg)
	case ScreenSettings:
		return m.handleSettingsKey(k)
	case ScreenInstall:
		return m.handleInstallKey(k)
	case ScreenDoctor:
		return m.handleDoctorKey(k, msg)
	}
	return m, nil
}
