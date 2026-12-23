package tui

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/updates"
)

func (m *Model) clearActiveDiff() {
	m.activeReview = app.ReviewDiff{}
	m.activeCaps = nil
	m.activeCapsErr = nil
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
	m.checkErrors = map[string]error{}
	for _, t := range msg.res.Report.Targets {
		if t.Err != nil {
			m.checkErrors[t.Target] = t.Err
		}
	}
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

func (m *Model) loadConfirmCaps(c domain.UpdateCandidate) tea.Cmd {
	m.diffSeq++
	m.diffAsked = asked{id: m.diffSeq, screen: m.screen, mode: modeConfirmApply}
	m.clearActiveDiff()
	m.activeCandidate = c
	m.diffLoading = true
	m.diffRequired = false
	return loadConfirmCapsCmd(m.app, c, m.diffSeq)
}

func loadConfirmCapsCmd(a *app.App, c domain.UpdateCandidate, id int) tea.Cmd {
	return func() tea.Msg {
		caps, capsErr := a.CapabilitiesForReview(context.Background(), c.ID)
		var capsPtr *app.ReviewCapabilities
		if capsErr == nil {
			capsPtr = &caps
		}
		return diffLoadedMsg{id: id, candidate: c, caps: capsPtr, capsErr: capsErr}
	}
}

func (m *Model) diffHelpText() string {
	blocked := m.activeCandidate.State != domain.CandidatePending
	split := m.activeReview.Split()
	switch {
	case blocked && split:
		return text.TUIKeysDiffBlockedSplit
	case blocked:
		return text.TUIKeysDiffBlocked
	case split:
		return text.TUIKeysDiffSplit
	default:
		return text.TUIKeysDiff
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
	m.activeCaps = msg.caps
	m.activeCapsErr = msg.capsErr
	m.diffReady = true
	if m.diffAsked.mode == modeConfirmApply {
		m.mode = modeConfirmApply
		m.layoutConfirmApply()
		m.diffViewport.GotoTop()
		return m
	}
	m.activeReview = msg.review
	m.diffView = DiffViewUser
	m.diffRequired = true
	m.mode = modeDiff
	m.layoutDiff()
	m.showDiff()
	return m
}

func (m *Model) layoutDiff() {
	w := m.boxWidth()
	help := m.diffHelpText()
	helpH := lipgloss.Height(m.styles.muted.Width(w).Render(help))
	maxDiffH := max(1, m.bodyHeight()-m.styles.box.GetVerticalFrameSize()-helpH)
	m.diffViewport.SetWidth(max(1, w-m.styles.box.GetHorizontalFrameSize()-2))
	h := min(max(8, m.height-10), maxDiffH)
	m.diffViewport.SetHeight(h)
	if m.diffViewport.TotalLineCount() > h && h > 1 {
		m.diffViewport.SetHeight(h - 1)
	}
}

// showDiff puts the active capability review and diff, in the chosen view, in
// the viewport and scrolls to the top.
func (m *Model) showDiff() {
	m.refreshDiffContent()
	m.diffViewport.GotoTop()
}

func (m *Model) refreshDiffContent() {
	inner := max(1, m.diffViewport.Width())
	caps := m.formatUpdateCapsBlock(m.activeCandidate.Target, m.activeCaps, m.activeCapsErr, inner)
	diff := PresentDiff(m.activeCandidate, m.activeReview, m.diffView)
	if caps != "" {
		m.diffViewport.SetContent(caps + "\n\n" + diff)
		return
	}
	m.diffViewport.SetContent(diff)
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
		m.layoutConfirmApply()
		m.diffViewport.GotoTop()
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

func (m *Model) handleConfirmApplyKey(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k {
	case "v":
		m.details = !m.details
		m.layoutConfirmApply()
		return m, nil
	case "s", "y", "enter":
		if m.diffLoading || (m.diffRequired && !m.diffReady) {
			m.setStatus(statusWarn, text.TUICapabilitiesWait)
			m.layoutConfirmApply()
			return m, nil
		}
		if m.busy {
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
		if m.diffLoading && m.writesInFlight == 0 {
			m.busy = false
		}
		// A late answer must not free the app while it does something else.
		m.diffAsked = asked{}
		m.diffLoading = false
		m.mode = modeNormal
		return m, nil
	}
	var cmd tea.Cmd
	m.diffViewport, cmd = m.diffViewport.Update(msg)
	return m, cmd
}

func (m *Model) handleConfirmApplyAllKey(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k {
	case "v":
		m.details = !m.details
		m.layoutApplyAll()
		return m, nil
	case "s", "y", "enter":
		if m.applyAllCapsLoading {
			m.setStatus(statusWarn, text.TUICapabilitiesWait)
			m.layoutApplyAll()
			return m, nil
		}
		if m.busy {
			return m, nil
		}
		aps := m.applyAllPlan.Approvals()
		m.clearApplyAllCaps()
		m.beginWrite()
		m.mode = modeNormal
		m.status = text.TUIMsgApplyingAll
		return m, applyAllCmd(m.writeContext(), m.app, aps)
	case "n", "esc":
		m.clearApplyAllCaps()
		m.mode = modeNormal
		return m, nil
	}
	var cmd tea.Cmd
	m.applyAllView, cmd = m.applyAllView.Update(msg)
	return m, cmd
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
			m.details = false
			m.mode = modeConfirmApply
			m.busy = true
			cmd := m.loadConfirmCaps(c)
			m.layoutConfirmApply()
			m.diffViewport.GotoTop()
			return m, cmd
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
		cmd := m.loadApplyAllCaps(plan)
		m.layoutApplyAll()
		m.applyAllView.GotoTop()
		return m, cmd
	}
	if m.updatesList.HandleKey(k) {
		m.syncUpdatesScroll()
	}
	return m, nil
}

func (m *Model) renderDiffView(boxW int) string {
	help := m.diffHelpText()
	content := m.diffViewport.View()
	if m.diffLoading {
		content = text.TUIMsgLoadingDiff
	} else if rng := m.viewportRangeLine(m.diffViewport); rng != "" {
		content += "\n" + rng
	}
	return m.styles.box.Width(boxW).Render(content) + "\n" + m.styles.muted.Width(boxW).Render(help)
}

func (m *Model) confirmApplySummary() text.Summary {
	c := m.activeCandidate
	summary := text.TUIUpdateSummary
	if c.Web != nil {
		summary = text.WebUpdateSummary
	}
	sum := summary(targetName(c.Target), len(c.FileChanges), isLocallyModified(c))
	sum.Lines = append(sum.Lines, text.TUIRiskLine(c.Labels))
	return sum
}

func (m *Model) confirmApplyBody(inner int) string {
	c := m.activeCandidate
	var caps string
	if m.diffLoading {
		caps = strings.Join(fitLines(text.TUICapabilitiesLoading, inner), "\n")
	} else {
		caps = m.formatUpdateCapsBlock(c.Target, m.activeCaps, m.activeCapsErr, inner)
	}
	if !m.details {
		return caps
	}
	var b strings.Builder
	fmt.Fprintf(&b, text.TUICandDetailTarget, text.SafeLine(c.Target))
	fmt.Fprintf(&b, text.TUICandDetailID, text.SafeLine(c.ID))
	if c.Web != nil {
		b.WriteString(text.WebTUITree(ShortSHA(c.ToSHA), webHost(c)))
	} else {
		fmt.Fprintf(&b, text.TUICandDetailTree, ShortSHA(c.ToSHA), ShortSHA(c.ToCommit))
	}
	fmt.Fprintf(&b, text.TUICandDetailFiles, len(c.FileChanges))
	fmt.Fprintf(&b, text.TUICandDetailLabels, formatLabels(c.Labels))
	if isLocallyModified(c) {
		warning := text.TUIMsgLocallyModified
		if c.Web != nil {
			warning = text.WebTUIModified()
		}
		b.WriteString("\n" + warning + "\n")
	}
	detail := strings.TrimRight(b.String(), "\n")
	if caps != "" {
		return caps + "\n\n" + detail
	}
	return detail
}

func (m *Model) layoutConfirmApply() {
	w := m.boxWidth()
	inner := max(1, w-m.styles.frame.GetHorizontalFrameSize())
	sumH := lipgloss.Height(m.renderSummary(w, m.confirmApplySummary()))
	room := max(1, m.bodyHeight()-sumH-m.styles.frame.GetVerticalFrameSize())
	content := m.confirmApplyBody(inner)
	lines := strings.Count(content, "\n") + 1
	m.diffViewport.SetWidth(inner)
	h := max(1, min(room, lines))
	m.diffViewport.SetHeight(h)
	m.diffViewport.SetContent(content)
	if m.diffViewport.TotalLineCount() > h && h > 1 {
		m.diffViewport.SetHeight(h - 1)
	}
}

func (m *Model) renderConfirmApply(boxW int) string {
	out := m.renderSummary(boxW, m.confirmApplySummary())
	if !m.diffLoading && !m.details && m.activeCaps == nil && m.activeCapsErr == nil {
		return out
	}
	body := m.diffViewport.View()
	if rng := m.viewportRangeLine(m.diffViewport); rng != "" {
		body += "\n" + rng
	}
	return out + "\n" + m.styles.frame.Width(boxW).Render(body)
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
	if m.mode == modePlan && m.v2.plan.Missing != nil && m.v2.plan.Missing.NeedsApproval {
		keys = text.TUIConfirmKeysApprove
		if m.details {
			keys = text.TUIConfirmKeysApproveHide
		}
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
