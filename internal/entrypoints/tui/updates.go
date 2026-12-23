package tui

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/updates"
)

func (m *Model) clearActiveDiff() {
	m.activeReview = app.ReviewDiff{}
	m.diffView = DiffViewUser
	m.diffLoading = false
	m.diffReady = false
	m.diffViewport.SetContent("")
	m.diffViewport.GotoTop()
}

func (m *Model) loadDiff(c domain.UpdateCandidate) tea.Cmd {
	m.diffSeq++
	m.diffAsked = asked{id: m.diffSeq, screen: m.screen, mode: m.mode}
	m.clearActiveDiff()
	m.activeCandidate = c
	m.diffLoading = true
	m.diffRequired = true
	return loadDiffCmd(m.app, c, m.diffSeq)
}

func (m *Model) freshDiff(id int) bool {
	return id == m.diffAsked.id && m.screen == m.diffAsked.screen && m.mode == m.diffAsked.mode
}

func (m *Model) handleCheckFinished(msg checkFinishedMsg) (tea.Model, tea.Cmd) {
	if msg.seq != m.checkSeq {
		return m, nil
	}
	m.cancelCheck()
	m.busy = false
	if errors.Is(msg.err, context.Canceled) {
		return m, nil
	}
	if msg.err != nil {
		m.setStatus(statusError, ExplainError(msg.err))
		return m, m.loadData()
	}
	m.unreadCheck = msg.res.Unread
	kind, status := checkDoneStatus(msg.res)
	if (m.mode == modeDiff || m.mode == modeConfirmApply) && m.activeCandidate.ID != "" {
		foundSame := slices.ContainsFunc(msg.candidates, func(c domain.UpdateCandidate) bool {
			return c.ID == m.activeCandidate.ID && c.ToSHA == m.activeCandidate.ToSHA && c.State == domain.CandidatePending
		})
		if !foundSame {
			m.setStatus(statusWarn, text.TUIMsgErrCandidateReplaced)
			var newer *domain.UpdateCandidate
			for i := range msg.candidates {
				if msg.candidates[i].Target == m.activeCandidate.Target && msg.candidates[i].State == domain.CandidatePending {
					newer = &msg.candidates[i]
					break
				}
			}
			if newer != nil {
				m.busy = true
				m.mode = modeDiff
				return m, tea.Batch(m.loadData(), m.loadDiff(*newer))
			}
			m.clearActiveDiff()
			m.diffRequired = false
			m.mode = modeNormal
			return m, m.loadData()
		}
	}
	m.setStatus(kind, status)
	return m, m.loadData()
}

func checkDoneStatus(res app.CheckResult) (statusKind, string) {
	switch {
	case res.Failed && len(res.Unread) > 0:
		return statusWarn, text.TUIStatusCheckDoneWithErrorsAndUnread
	case res.Failed:
		return statusWarn, text.TUIStatusCheckDoneWithErrors
	case len(res.Unread) > 0:
		return statusWarn, text.TUIStatusCheckDoneWithUnread
	default:
		return statusSuccess, text.TUIStatusCheckDone
	}
}

func (m *Model) handleDiffLoaded(msg diffLoadedMsg) *Model {
	if msg.id == m.diffAsked.id {
		m.busy = false
		m.diffLoading = false
	}
	if !m.freshDiff(msg.id) {
		if !m.busy {
			m.dropStale()
		}
		return m
	}
	if msg.err != nil {
		m.clearActiveDiff()
		m.diffRequired = true
		m.setStatus(statusError, ExplainError(msg.err))
		return m
	}
	if m.status == text.TUIMsgLoadingDiff {
		m.clearStatus()
	}
	m.activeCandidate = msg.candidate
	m.activeReview = msg.review
	m.diffView = DiffViewUser
	m.diffReady = true
	m.diffRequired = true
	m.mode = modeDiff
	m.showDiff()
	return m
}

// showDiff puts the active review, in the chosen view, in the viewport.
func (m *Model) showDiff() {
	m.diffViewport.SetContent(PresentDiff(m.activeCandidate, m.activeReview, m.diffView))
	m.diffViewport.GotoTop()
}

func (m *Model) handleApplyFinished(msg applyFinishedMsg) (tea.Model, tea.Cmd) {
	m.finishWrite()
	isReplaced := errors.Is(msg.err, updates.ErrCandidateNotFound) ||
		errors.Is(msg.err, updates.ErrNotPending) ||
		errors.Is(msg.err, updates.ErrApprovalMismatch)
	if isReplaced && msg.newCandidate != nil {
		m.setStatus(statusError, ExplainError(msg.err))
		m.clearActiveDiff()
		if m.mode == modeNormal || m.mode == modeConfirmApply || m.mode == modeDiff {
			m.busy = true
			m.mode = modeDiff
			return m, tea.Batch(m.loadData(), m.loadDiff(*msg.newCandidate))
		}
		return m, m.loadData()
	}
	if isReplaced {
		m.clearActiveDiff()
	}
	if m.mode == modeConfirmApply {
		m.mode = modeNormal
	}
	switch {
	case msg.err != nil:
		m.setStatus(statusError, ExplainError(msg.err))
	case msg.result.Outcome == updates.OutcomeRejected:
		m.setStatus(statusError, text.TUIMsgErrRejected)
	default:
		m.setStatus(statusSuccess, text.TUIWithUndo(text.TUIUpdated(targetName(msg.result.Target))))
		m.last = lastOp{update: updates.UndoRequest{Target: msg.result.Target, SnapshotID: msg.result.SnapshotID}}
	}
	return m, m.loadData()
}

func (m *Model) handleUndoFinished(msg undoFinishedMsg) (tea.Model, tea.Cmd) {
	m.finishWrite()
	if errors.Is(msg.err, updates.ErrUndoNeedsConfirmation) && !m.fresh(msg.id) {
		// The user left Historial: the confirmation is not asked, so that
		// a key typed for another screen never undoes anything.
		m.dropStale()
		return m, m.loadData()
	}
	if errors.Is(msg.err, updates.ErrUndoNeedsConfirmation) {
		m.pendingUndoReq = updates.UndoRequest{
			Target:     msg.req.Target,
			SnapshotID: msg.result.SnapshotID,
			Confirm:    true,
		}
		m.pendingUndoSaved = msg.result.SavedSnapshotID
		m.details = false
		m.mode = modeConfirmUndo
		return m, nil
	}
	if msg.err != nil {
		m.setStatus(statusError, ExplainError(msg.err))
		return m, m.loadData()
	}
	m.setStatus(statusSuccess, text.TUIUpdateUndone(targetName(msg.req.Target)))
	m.last = lastOp{why: text.TUIZUndone}
	return m, m.loadData()
}

func (m *Model) handleDiffKey(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k {
	case "esc":
		m.mode = modeNormal
		m.clearActiveDiff()
		m.diffRequired = false
		return m, nil
	case "v":
		if m.diffReady && m.activeReview.Split() {
			m.diffView = m.diffView.Toggle()
			m.showDiff()
		}
		return m, nil
	case "a":
		if m.busy || m.diffLoading || !m.diffReady {
			return m, nil
		}
		if m.activeCandidate.State != domain.CandidatePending {
			m.status = fmt.Sprintf(text.TUIMsgBlockedNoApply, text.SafeLine(m.activeCandidate.ID), text.BlockReason(m.activeCandidate.BlockReason))
			return m, nil
		}
		m.details = false
		m.mode = modeConfirmApply
		return m, nil
	case "o":
		if !m.busy && !m.diffLoading && m.diffReady && m.activeCandidate.State == domain.CandidatePending {
			m.beginWrite()
			m.status = text.TUIMsgSkipping
			return m, skipCmd(m.app, updates.Approval{
				CandidateID: m.activeCandidate.ID,
				ToSHA:       m.activeCandidate.ToSHA,
			})
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.diffViewport, cmd = m.diffViewport.Update(msg)
	return m, cmd
}

func (m *Model) handleConfirmApplyKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "v":
		m.details = !m.details
		return m, nil
	case "s", "y", "enter":
		if m.busy || m.diffLoading || (m.diffRequired && !m.diffReady) {
			return m, nil
		}
		if m.activeCandidate.ID == "" || m.activeCandidate.State != domain.CandidatePending {
			return m, nil
		}
		m.beginWrite()
		m.mode = modeNormal
		m.status = text.TUIMsgApplying
		return m, applyOneCmd(m.app, updates.Approval{
			CandidateID: m.activeCandidate.ID,
			ToSHA:       m.activeCandidate.ToSHA,
		})
	case "n", "esc":
		m.mode = modeNormal
		return m, nil
	}
	return m, nil
}

func (m *Model) handleConfirmApplyAllKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "v":
		m.details = !m.details
		return m, nil
	case "s", "y", "enter":
		if m.busy {
			return m, nil
		}
		aps := m.applyAllPlan.Approvals()
		m.beginWrite()
		m.mode = modeNormal
		m.status = text.TUIMsgApplyingAll
		return m, applyAllCmd(m.app, aps)
	case "n", "esc":
		m.mode = modeNormal
		return m, nil
	}
	return m, nil
}

func (m *Model) handleConfirmUndoKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "v":
		m.details = !m.details
		return m, nil
	case "s", "y", "enter":
		if m.busy {
			return m, nil
		}
		m.beginWrite()
		m.mode = modeNormal
		m.status = text.TUIMsgUndoing
		return m, undoCmd(m.app, m.pendingUndoReq, m.ask())
	case "n", "esc":
		m.mode = modeNormal
		return m, nil
	}
	return m, nil
}

func (m *Model) handleUpdatesKey(k string, _ tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k {
	case "enter":
		if c, ok := m.selectedCandidate(); ok && !m.busy {
			m.busy = true
			m.status = text.TUIMsgLoadingDiff
			return m, m.loadDiff(c)
		}
		return m, nil
	case "a":
		if m.busy || m.diffLoading {
			return m, nil
		}
		if c, ok := m.selectedCandidate(); ok {
			if c.State != domain.CandidatePending {
				m.status = fmt.Sprintf(text.TUIMsgBlockedNoApply, text.SafeLine(c.ID), text.BlockReason(c.BlockReason))
				return m, nil
			}
			m.clearActiveDiff()
			m.diffRequired = false
			m.activeCandidate = c
			m.details = false
			m.mode = modeConfirmApply
		}
		return m, nil
	case "o":
		if c, ok := m.selectedCandidate(); ok && c.State == domain.CandidatePending && !m.busy {
			m.beginWrite()
			m.status = text.TUIMsgSkipping
			return m, skipCmd(m.app, updates.Approval{CandidateID: c.ID, ToSHA: c.ToSHA})
		}
		return m, nil
	case "t":
		if m.busy || len(m.candidates) == 0 {
			return m, nil
		}
		plan := BuildApplyAllPlan(m.candidates)
		if len(plan.Included) == 0 {
			m.status = text.TUINoEligibleForAll
			return m, nil
		}
		m.applyAllPlan = plan
		m.details = false
		m.mode = modeConfirmApplyAll
		return m, nil
	}
	if m.updatesList.HandleKey(k) {
		m.syncUpdatesScroll()
	}
	return m, nil
}

func (m *Model) renderDiffView(boxW int) string {
	help := text.TUIKeysDiff
	if m.activeReview.Split() {
		help = text.TUIKeysDiffSplit
	}
	content := m.diffViewport.View()
	if m.diffLoading {
		content = text.TUIMsgLoadingDiff
	}
	return m.styles.box.Width(boxW).Render(content) + "\n" + m.styles.muted.Width(boxW).Render(help)
}

func (m *Model) renderConfirmApply(boxW int) string {
	c := m.activeCandidate
	sum := text.TUIUpdateSummary(targetName(c.Target), len(c.FileChanges), isLocallyModified(c))
	if !m.details {
		return m.renderSummary(boxW, sum)
	}
	var b strings.Builder
	fmt.Fprintf(&b, text.TUICandDetailTarget, text.SafeLine(c.Target))
	fmt.Fprintf(&b, text.TUICandDetailID, text.SafeLine(c.ID))
	fmt.Fprintf(&b, text.TUICandDetailTree, ShortSHA(c.ToSHA), ShortSHA(c.ToCommit))
	fmt.Fprintf(&b, text.TUICandDetailFiles, len(c.FileChanges))
	fmt.Fprintf(&b, text.TUICandDetailLabels, formatLabels(c.Labels))
	if isLocallyModified(c) {
		b.WriteString("\n" + text.TUIMsgLocallyModified + "\n")
	}
	return m.renderSummary(boxW, sum) + "\n" + m.styles.frame.Width(boxW).Render(strings.TrimRight(b.String(), "\n"))
}

// renderConfirmUndo is the confirmation of undoing an update whose folder
// changed after it was applied.
func (m *Model) renderConfirmUndo(boxW int) string {
	sum := text.TUIUndoUpdateSummary(targetName(m.pendingUndoReq.Target), m.pendingUndoSaved)
	if !m.pendingUndoReq.Confirm {
		// z asks before undoing an update (UX3).
		sum = text.TUIUndoUpdateAsk(text.SafeLine(targetName(m.pendingUndoReq.Target)))
	}
	if !m.details {
		return m.renderSummary(boxW, sum)
	}
	detail := fmt.Sprintf(text.TUIMsgConfirmUndoPrompt, text.SafeLine(m.pendingUndoSaved)) + "\n" +
		fmt.Sprintf(text.TUIUndoPromptTargetSnapshot, text.SafeLine(m.pendingUndoReq.Target), text.SafeLine(m.pendingUndoReq.SnapshotID))
	return m.renderSummary(boxW, sum) + "\n" + m.styles.frame.Width(boxW).Render(detail)
}

// renderSummary is the box every confirmation starts with: its question,
// its plain lines and its keys.
func (m *Model) renderSummary(boxW int, s text.Summary) string {
	inner := max(10, boxW-4)
	keys := text.TUIConfirmKeys
	if m.details {
		keys = text.TUIConfirmKeysHide
	}
	var b strings.Builder
	b.WriteString(m.styles.title.Render(s.Question) + "\n")
	for _, l := range s.Lines {
		b.WriteString(l + "\n")
	}
	b.WriteString(m.styles.right.Width(inner).Render(m.styles.keys.Render(keys)))
	return m.styles.frame.Width(boxW).Render(b.String())
}

// targetName is the skill a version 1 target names: lock:alpha is alpha,
// git:.agents/skills/myclone is myclone.
func targetName(target string) string {
	_, rest, found := strings.Cut(target, ":")
	if !found {
		rest = target
	}
	return path.Base(rest)
}

func (m *Model) selectedCandidate() (domain.UpdateCandidate, bool) {
	idx := m.updatesList.Cursor()
	if idx < 0 || idx >= len(m.candidates) {
		return domain.UpdateCandidate{}, false
	}
	return m.candidates[idx], true
}
