package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// The version 2 operations in the TUI (docs/design-v2.md sections 9, 10
// and 11 point 8): every action plans first, shows the plan with the same
// preview the CLI prints, and runs only the plan whose identifier the user
// confirmed. A plan that changed meanwhile is shown again and needs its own
// confirmation; it never runs by itself. While a plan is made or runs, m.busy
// keeps every other write key inert, as in version 1.

// manage is the state of the version 2 flows.
type manage struct {
	// prompt asks the key of the skill to enable when no disabled row is
	// selected.
	prompt       textinput.Model
	promptAction app.Action
	promptKey    string

	// plan is the plan waiting for confirmation, shown in planView.
	plan           app.Proposal
	planView       viewport.Model
	planCaps       []app.SkillProfile
	planCapsErr    error
	planCapsLoaded bool

	source      textinput.Model
	pickChoices []app.InstallChoice
	revision    app.Revision
	// checks are the agent check boxes on screen (checks.go), of a skill or
	// of an install's step 3; chain is the rest of a choice of agents.
	checks           checks
	chain            chain
	review           viewport.Model
	reviewContent    string
	reviewCaps       []app.SkillProfile
	reviewCapsErr    error
	reviewCapsLoaded bool

	findings       []app.Finding
	findingsLoaded bool
	// health is the row of the Salud list the cursor is on, kept by its
	// finding (healthSel); findingsList moves it through the rows
	// healthList gives (grouped by skill, INV10), and doctorTop is the
	// first line the list shows.
	health       healthSel
	doctorTop    int
	healthGroups []*healthGroup
	healthRows   []healthRow
	healthGentle int
	healthCached bool
	// searching is set while Doctor's findings are looked for.
	searching    bool
	findingsList listCursor
	finding      app.Finding
	offer        app.Offer
	repair       string
	cursor       int

	// asked is the asynchronous request whose result the screen waits for,
	// and seq numbers them (B1 and B2 of W8's verifier).
	asked asked
	seq   int

	// resolving and discarding count in-flight ResolveInstall and DiscardRevision
	// commands; while either > 0, a new install waits in pendingResolve rather
	// than racing on staging.
	resolving      int
	discarding     int
	pendingResolve *pendingResolve

	// help scrolls the help when it does not fit the terminal.
	help       viewport.Model
	helpScroll bool
}

type pendingResolve struct {
	ctx    context.Context
	source string
	id     int
	// run, when set, is what waits instead of resolving source.
	run tea.Cmd
}

// asked is a request in flight: its number, screen, and mode.
type asked struct {
	id     int
	screen Screen
	mode   viewMode
}

func newManage() manage {
	pr := textinput.New()
	pr.CharLimit = 200
	src := textinput.New()
	src.Prompt = text.TUIPromptSource
	src.CharLimit = 300
	// Plans and reviews hold long paths: they wrap instead of being cut.
	pv := viewport.New(viewport.WithWidth(94), viewport.WithHeight(16))
	pv.SoftWrap = true
	rv := viewport.New(viewport.WithWidth(94), viewport.WithHeight(16))
	rv.SoftWrap = true
	return manage{
		prompt:       pr,
		source:       src,
		planView:     pv,
		review:       rv,
		findingsList: newListCursor(),
		help:         viewport.New(viewport.WithWidth(94), viewport.WithHeight(16)),
	}
}

type plannedMsg struct {
	id  int
	req app.Request
	p   app.Proposal
	err error
	// rev is the prepared copy a restore of a missing skill holds.
	rev        app.Revision
	caps       []app.SkillProfile
	capsErr    error
	capsLoaded bool
}

type appliedMsg struct {
	id  int
	req app.Request
	res app.Result
	err error
}

type resolvedMsg struct {
	id         int
	rev        app.Revision
	review     string
	caps       []app.SkillProfile
	capsErr    error
	capsLoaded bool
	targets    []string
	readers    []string
	err        error
}

type findingsMsg struct {
	findings []app.Finding
	err      error
}

type repairsMsg struct {
	id      int
	finding app.Finding
	offer   app.Offer
	err     error
}

type revisionDiscardedMsg struct {
	id  int
	err error
}

// updateManage handles the messages of the version 2 flows; ok is false
// for any other message.
func (m *Model) updateManage(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case plannedMsg:
		return m, m.handlePlanned(msg), true
	case appliedMsg:
		return m, m.handleApplied(msg), true
	case resolvedMsg:
		return m, m.handleResolved(msg), true
	case lockReadMsg:
		m.handleLockRead(msg)
		return m, nil, true
	case lockPreparedMsg:
		return m, m.handleLockPrepared(msg), true
	case findingsMsg:
		m.handleFindings(msg)
		return m, nil, true
	case repairsMsg:
		m.handleRepairs(msg)
		return m, nil, true
	case choicesMsg:
		m.handleChoices(msg)
		return m, nil, true
	case copyListedMsg:
		return m, m.handleCopyListed(msg), true
	case proposalDiscardedMsg:
		if msg.err != nil {
			m.setStatus(statusWarn, strings.TrimSpace(m.status+"\n"+text.TUIDiscardFailed))
		}
		return m, nil, true
	case revisionDiscardedMsg:
		if m.v2.discarding > 0 {
			m.v2.discarding--
		}
		if msg.err != nil {
			m.setStatus(statusWarn, strings.TrimSpace(m.status+"\n"+text.TUIDiscardFailed))
		}
		return m, m.startPendingResolve(), true
	}
	return m, nil, false
}

// ask numbers a new asynchronous request from the active screen and mode. Its
// result may change the mode only while fresh holds.
func (m *Model) ask() int {
	m.v2.seq++
	m.v2.asked = asked{id: m.v2.seq, screen: m.screen, mode: m.mode}
	return m.v2.seq
}

// fresh reports whether the result of request id may still change the
// mode: it is the request in flight, and the user is on the screen and mode
// that asked. A key typed meanwhile for another mode, such as the filter,
// never confirms what arrives late.
func (m *Model) fresh(id int) bool {
	return id == m.v2.asked.id && m.screen == m.v2.asked.screen && m.mode == m.v2.asked.mode
}

// dropStale tells the user a result arrived too late and was dropped.
func (m *Model) dropStale() {
	m.setStatus(statusWarn, text.TUIStaleResult)
}

func discardRevisionCmd(a *app.App, rev app.Revision, id int) tea.Cmd {
	return func() tea.Msg {
		return revisionDiscardedMsg{id: id, err: a.DiscardRevision(rev)}
	}
}

func (m *Model) startDiscard(rev app.Revision, id int) tea.Cmd {
	if rev.Prepared.StagedPath == "" {
		return nil
	}
	m.v2.discarding++
	return discardRevisionCmd(m.app, rev, id)
}

func (m *Model) startPendingResolve() tea.Cmd {
	if m.v2.resolving > 0 || m.v2.discarding > 0 || m.v2.pendingResolve == nil {
		return nil
	}
	req := *m.v2.pendingResolve
	m.v2.pendingResolve = nil
	if !m.fresh(req.id) {
		m.cancelResolve()
		m.busy = false
		m.dropStale()
		return nil
	}
	m.v2.resolving++
	run := req.run
	if run == nil {
		run = resolveCmd(req.ctx, m.app, req.source, req.id)
	}
	return tea.Batch(run, m.spinner.Tick)
}

func (m *Model) startResolve(source string) tea.Cmd {
	m.cancelResolve()
	m.busy = true
	m.setStatus(statusInfo, text.TUIResolving)
	id := m.ask()
	ctx, cancel := context.WithCancel(context.Background())
	m.resolveCancel = cancel
	if m.v2.resolving > 0 || m.v2.discarding > 0 {
		m.v2.pendingResolve = &pendingResolve{ctx: ctx, source: source, id: id}
		return nil
	}
	m.v2.resolving++
	return resolveCmd(ctx, m.app, source, id)
}

// discardRevision clears the prepared copy of the install in progress and
// returns a command that removes it from staging off the event loop.
func (m *Model) discardRevision() tea.Cmd {
	rev := m.v2.revision
	m.v2.revision = app.Revision{}
	m.v2.reviewContent = ""
	m.v2.reviewCaps = nil
	m.v2.reviewCapsErr = nil
	m.v2.reviewCapsLoaded = false
	return m.startDiscard(rev, m.v2.seq)
}

// startPlan plans req in the background.
func (m *Model) startPlan(req app.Request) tea.Cmd {
	m.busy = true
	m.status = text.TUIPlanning
	return planCmd(m.app, req, m.ask())
}

func (m *Model) handlePlanned(msg plannedMsg) tea.Cmd {
	m.busy = false
	if msg.rev.Prepared.StagedPath != "" {
		m.v2.revision = msg.rev
	}
	if !m.fresh(msg.id) {
		m.dropStale()
		m.v2.chain = chain{}
		if holdsRevision(msg.req.Action) {
			return m.discardRevision()
		}
		if msg.req.Action == app.ActionCopy {
			return discardProposalCmd(msg.p)
		}
		if msg.req.Action == app.ActionInstallBatch {
			m.dropLockBatch()
		}
		return nil
	}
	if msg.err != nil || msg.p.PlanID == "" {
		defer m.stopChain()
	}
	if msg.err != nil {
		var cmd tea.Cmd
		if msg.req.Action == app.ActionInstall {
			cmd = m.discardRevision()
		}
		if errors.Is(msg.err, app.ErrNeedsCanonical) && msg.req.Action == app.ActionRepair && len(m.v2.finding.Paths) > 0 {
			m.v2.cursor = 0
			m.mode = modeCanonical
			m.status = ""
			return cmd
		}
		m.status = explainManage(msg.err, msg.req)
		if msg.req.Action == app.ActionInstallBatch {
			m.backToLockList()
		}
		return cmd
	}
	p := msg.p
	if p.PlanID == "" {
		if p.Repair != nil && p.Repair.Reinstall != nil {
			m.status = strings.TrimSpace(text.Reinstall(p.Repair.Reinstall))
		} else {
			m.status = sentence(text.NoPlanToApply)
		}
		return nil
	}
	m.status = ""
	m.details = false
	m.v2.planCaps = msg.caps
	m.v2.planCapsErr = msg.capsErr
	m.v2.planCapsLoaded = msg.capsLoaded
	m.showPlan(p)
	return nil
}

// showPlan puts p in the confirmation.
func (m *Model) showPlan(p app.Proposal) {
	m.v2.plan = p
	m.mode = modePlan
	m.layoutPlan()
	m.v2.planView.GotoTop()
}

// planSummary is the plain summary of the plan waiting for confirmation.
func (m *Model) planSummary() text.Summary {
	return text.TUIPlanSummary(m.v2.plan, m.app.AgentName)
}

func (m *Model) clearPlanCaps() {
	m.v2.planCaps = nil
	m.v2.planCapsErr = nil
	m.v2.planCapsLoaded = false
}

func (m *Model) planViewContent(inner int) string {
	var caps string
	if m.v2.plan.Request.Action == app.ActionInstallBatch {
		caps = m.lockBatchCapsBlock(inner)
	} else {
		caps = m.formatInstallCapsBlock(m.v2.planCaps, m.v2.planCapsErr, m.v2.planCapsLoaded, inner)
	}
	if !m.details {
		return caps
	}
	detail := text.Proposal(m.v2.plan) + "\n" + text.TUIPlanID(m.v2.plan.PlanID)
	if caps != "" {
		return caps + "\n\n" + detail
	}
	return detail
}

// layoutPlan gives the technical detail (and restore or batch capabilities when
// present) the room the summary, the header and the footer leave.
func (m *Model) layoutPlan() {
	w := m.boxWidth()
	inner := max(1, w-m.styles.frame.GetHorizontalFrameSize())
	summary := lipgloss.Height(m.renderSummary(w, m.planSummary()))
	hasCaps := m.v2.planCapsLoaded || m.hasLockBatchSummary()
	// renderFooter already shows the scroll footer when details are hidden.
	help := 0
	if m.details {
		help = lipgloss.Height(m.styles.muted.Width(w).Render(text.TUIDetailsHelp))
	}
	room := m.bodyHeight() - summary - m.styles.frame.GetVerticalFrameSize() - help
	if a := m.v2.plan.Request.Action; a == app.ActionInstall || a == app.ActionInstallBatch || m.v2.chain.total > 1 {
		room-- // step label
	}
	content := m.planViewContent(inner)
	m.v2.planView.SetWidth(inner)
	var h int
	if !m.details && hasCaps {
		lines := strings.Count(content, "\n") + 1
		h = max(1, min(room, lines))
	} else {
		h = max(1, room)
	}
	m.v2.planView.SetHeight(h)
	m.v2.planView.SetContent(content)
	if m.v2.planView.TotalLineCount() > h && h > 1 {
		m.v2.planView.SetHeight(h - 1)
	}
}

func (m *Model) handlePlanKey(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k {
	case "v":
		m.details = !m.details
		m.layoutPlan()
		return m, nil
	case "s", "y", "enter", "a":
		if m.busy {
			return m, nil
		}
		if mp := m.v2.plan.Missing; mp != nil && mp.NeedsApproval != (k == "a") {
			// A plan with warnings runs only with the explicit key; a plan
			// without them has no use for it.
			if k != "a" {
				m.status = text.TUIMissingNeedsApproval
			}
			return m, nil
		}
		if k == "a" && m.v2.plan.Missing == nil {
			return m, nil
		}
		m.beginWrite()
		m.mode = modeNormal
		m.clearPlanCaps()
		m.status = text.TUIApplying
		p := m.v2.plan
		if k == "a" {
			p.Request = p.Request.WithApproval()
		}
		return m, applyPlanCmd(m.app, p, m.ask())
	case "n", "esc":
		m.mode = modeNormal
		m.clearPlanCaps()
		m.status = sentence(text.NotConfirmed)
		m.stopChain()
		if holdsRevision(m.v2.plan.Request.Action) {
			return m, m.discardRevision()
		}
		if m.v2.plan.Request.Action == app.ActionInstallBatch {
			m.backToLockList()
		}
		if m.v2.plan.Request.Action == app.ActionCopy {
			// The staged files of a plan that is not applied are discarded.
			return m, discardProposalCmd(m.v2.plan)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.v2.planView, cmd = m.v2.planView.Update(msg)
	return m, cmd
}

func (m *Model) handleApplied(msg appliedMsg) tea.Cmd {
	m.finishWrite()
	res := msg.res
	var cmds []tea.Cmd
	batch := msg.req.Action == app.ActionInstallBatch
	// A batch that did not run goes back to the list, with the reason.
	listAgain := batch && res.SnapshotID == "" && !res.ClosePending && m.fresh(msg.id) &&
		!(errors.Is(msg.err, app.ErrPlanChanged) && res.Proposal.PlanID != "")
	switch {
	case res.ClosePending:
		m.managedPending = true
		m.status = sentence(text.ClosePending(res.Committed, res.SnapshotID, msg.err))
		if holdsRevision(msg.req.Action) {
			cmds = append(cmds, m.discardRevision())
		}
	case res.SnapshotID != "":
		// The operation ran: an error after it is only a warning (A4 of L51).
		// The mode is left as the user has it now.
		m.status = text.TUIDone(res, m.app.AgentName)
		m.last = lastOp{why: text.TUIZUndone}
		if msg.req.Action != app.ActionUndo {
			m.status = text.TUIWithUndo(m.status)
			m.last = lastOp{snapshot: res.SnapshotID}
		}
		if msg.err != nil {
			m.status += "\n" + strings.TrimSpace(text.SupersedeWarning(msg.err))
		}
		if holdsRevision(msg.req.Action) {
			m.v2.revision = app.Revision{}
		}
	case errors.Is(msg.err, app.ErrPlanChanged) && res.Proposal.PlanID != "" && m.fresh(msg.id):
		m.showPlan(res.Proposal)
		m.status = sentence(text.PlanChanged(res.Proposal.PlanID))
		return nil
	case errors.Is(msg.err, app.ErrPlanChanged) && res.Proposal.PlanID != "":
		// Nothing ran, and the user left: the new plan is not shown.
		m.dropStale()
		if holdsRevision(msg.req.Action) {
			cmds = append(cmds, m.discardRevision())
		}
	default:
		m.status = explainManage(msg.err, msg.req)
		if holdsRevision(msg.req.Action) {
			cmds = append(cmds, m.discardRevision())
		}
	}
	if batch {
		// Applied or not, nothing of the batch stays staged (the new plan of
		// a changed one was returned above).
		m.dropLockBatch()
		if listAgain {
			m.mode = modeLockList
			m.statusKind = statusError
		}
	}
	cmds = append(cmds, m.loadData())
	if m.v2.findingsLoaded {
		cmds = append(cmds, findingsCmd(m.app))
	}
	if res.SnapshotID != "" && !res.ClosePending {
		cmds = append(cmds, m.nextInChain(msg.id))
	} else {
		m.stopChain()
	}
	return tea.Batch(cmds...)
}

// explainManage tells a refusal of a version 2 operation, or any other
// error, in Spanish.
func explainManage(err error, req app.Request) string {
	if msg, ok := text.TUIRefusal(err, req); ok {
		return sentence(msg)
	}
	return ExplainError(err)
}

// handleManageSkillsKey handles the write keys of the Skills screen; ok is
// false for any other key. A key runs only when the selected row's panel
// offers it: any other is told why in plain words, never planned to fail
// (L83).
func (m *Model) handleManageSkillsKey(k string) (tea.Cmd, bool) {
	switch k {
	case "d", "e", "a", "o", "p", "l", "i", text.TUICopyKey:
	default:
		return nil, false
	}
	if m.busy {
		return nil, true
	}
	if k == "a" {
		// A disabled skill's row names the key; any other row asks for it.
		if key := m.selectedParked(); key != "" {
			return m.startPlan(app.Request{Action: app.ActionEnable, Key: key}), true
		}
		m.openPrompt()
		return nil, true
	}
	row, ok := m.selectedRow()
	if !ok {
		return nil, true
	}
	if row.ParkedKey != "" {
		if k == "e" {
			return m.startPlan(app.Request{Action: app.ActionRemove, Key: parkedIDPrefix + row.ParkedKey}), true
		}
		return nil, true
	}
	if row.Missing != nil {
		return m.startMissing(row, k), true
	}
	if row.Project != nil {
		if k == "e" {
			if row.Project.Removable {
				return m.startPlan(app.Request{Action: app.ActionRemove, Key: row.Project.ID}), true
			}
			m.status = projectNonRemovableReason(*row.Project)
			return nil, true
		}
		m.status = text.TUIProjectRemoveOnlyReal
		return nil, true
	}
	if row.Ignored && k != "e" {
		m.status = text.TUIIgnoredRow(text.SafeLine(row.RawName))
		return nil, true
	}
	if m.actions == nil && m.actionsPending {
		m.status = text.TUIReadingActions
		return nil, true
	}
	acts := m.actions[row.ID]
	if !m.offers(row, k) {
		if row.Ignored {
			m.status = text.TUIIgnoredRow(text.SafeLine(row.RawName))
		} else if m.hasUnread() {
			m.status = text.TUIUnreadNoActions
		} else {
			m.status = notOffered(k, acts, m.actions != nil)
		}
		return nil, true
	}
	switch k {
	case "d":
		return m.startPlan(app.Request{Action: app.ActionDisable, Key: acts.Key}), true
	case "e":
		allowProvider := acts.Provider != ""
		if acts.RemoveGroup && acts.RemoveGroupID != "" {
			return m.startPlan(app.Request{Action: app.ActionRemove, Key: acts.RemoveGroupID, Group: true, AllowProvider: allowProvider}), true
		}
		return m.startPlan(app.Request{Action: app.ActionRemove, Key: removeTarget(acts), AllowProvider: allowProvider}), true
	case "o":
		return m.startPlan(app.Request{Action: app.ActionAdoptOff}), true
	case "p":
		fix, _ := rowFix(acts)
		return m.startPlan(app.Request{Action: app.ActionRepair, Finding: fix.Finding.ID, Repair: fix.Repair}), true
	case "l":
		return m.openChecks(acts.Key), true
	}
	return nil, true
}

func removeTarget(acts app.SkillActions) string {
	if acts.RemoveKey != "" {
		return acts.RemoveKey
	}
	return acts.Key
}

// keyActions are the store actions of the Skills screen's keys.
var keyActions = map[string]app.Action{
	"d": app.ActionDisable, "e": app.ActionRemove, "l": app.ActionLink,
}

// notOffered tells why the key does nothing on a skill with acts; known is
// false when the app could not tell what the skill admits.
func notOffered(k string, acts app.SkillActions, known bool) string {
	switch k {
	case "o":
		return text.TUINotOff
	case "p":
		switch {
		case len(acts.BrokenLinks) == 0:
			return text.TUINoBrokenLink
		case fixedByAdoptOff(acts):
			return text.TUIFixWithOff
		}
		return text.TUIFixInDoctor
	}
	action := keyActions[k]
	switch {
	case k == "e" && acts.RemoveNeedsACLs:
		return sentence(text.CloneRemoveUnsupported)
	case k == "e":
		return text.TUICannotNow(action)
	case acts.Off:
		return text.TUIOffOnly(action)
	case known && acts.Key == "":
		return text.TUIOutsideStore(action)
	}
	return text.TUICannotNow(action)
}

// selectedParked is the key of the disabled skill on the selected row, or
// "" when the row is no disabled skill.
func (m *Model) selectedParked() string {
	idx, ok := m.cursorRow()
	if !ok {
		return ""
	}
	return m.skillRows[idx].ParkedKey
}

// openPrompt asks the key of the disabled skill to enable.
func (m *Model) openPrompt() {
	m.v2.promptAction = app.ActionEnable
	m.v2.promptKey = ""
	m.v2.prompt.Prompt = text.TUIPromptEnable
	m.v2.prompt.SetValue("")
	m.v2.prompt.Focus()
	m.mode = modePrompt
}

func (m *Model) handlePromptKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		val := strings.TrimSpace(m.v2.prompt.Value())
		if m.busy || val == "" {
			return m, nil
		}
		m.v2.prompt.Blur()
		m.mode = modeNormal
		return m, m.startPlan(app.Request{Action: app.ActionEnable, Key: val})
	case "esc":
		m.v2.prompt.Blur()
		m.mode = modeNormal
		return m, nil
	}
	var cmd tea.Cmd
	m.v2.prompt, cmd = m.v2.prompt.Update(msg)
	return m, cmd
}

// undoManaged plans the undo of a version 2 journal line.
func (m *Model) undoManaged(row HistoryRow) tea.Cmd {
	return m.startPlan(app.Request{Action: app.ActionUndo, Snapshot: row.SnapshotID})
}

// handleInstallKey handles the Install screen outside its prompts.
func (m *Model) handleInstallKey(k string) (tea.Model, tea.Cmd) {
	if k == keyCopy {
		return m.openCopy()
	}
	if m.app.HasCatalog() {
		if k == "enter" && m.v2.discarding > 0 && !m.busy && !m.catalogLoading {
			if entry, ok := m.selectedCatalogEntry(); ok && !entry.Installed && entry.Installable {
				return m, m.startResolve(entry.InstallSource)
			}
		}
		return m, m.handleCatalogKey(k)
	}
	if k == "enter" && !m.busy {
		m.openInstallSource()
	}
	return m, nil
}

func (m *Model) openInstallSource() {
	m.v2.source.SetValue("")
	m.v2.source.Focus()
	m.mode = modeInstallSource
}

func (m *Model) handleInstallInputKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.mode == modeInstallTargets {
		return m.handleInstallChecksKey(keyOf(msg))
	}
	input := &m.v2.source
	switch msg.String() {
	case "enter":
		if m.busy {
			return m, nil
		}
		src := strings.TrimSpace(input.Value())
		if src == "" {
			return m, nil
		}
		input.Blur()
		m.mode = modeNormal
		if isLockPath(src) {
			return m, m.startLockRead(src)
		}
		return m, m.startResolve(src)
	case "esc":
		input.Blur()
		m.mode = modeNormal
		return m, m.discardRevision()
	}
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	return m, cmd
}

// handleInstallChecksKey handles step 3 of an install: the agent check
// boxes, then the plan of the marked agents.
func (m *Model) handleInstallChecksKey(k string) (tea.Model, tea.Cmd) {
	if m.v2.checks.moveOrMark(k) {
		return m, nil
	}
	switch k {
	case "enter":
		if m.busy {
			return m, nil
		}
		return m, m.startPlanInstall(m.v2.checks.chosen())
	case "esc":
		m.mode = modeNormal
		return m, m.discardRevision()
	}
	return m, nil
}

func (m *Model) startPlanInstall(targets []string) tea.Cmd {
	m.busy = true
	m.mode = modeNormal
	m.status = text.TUIPlanning
	return planInstallCmd(m.app, m.v2.revision, targets, m.ask())
}

func (m *Model) handleResolved(msg resolvedMsg) tea.Cmd {
	if m.v2.resolving > 0 {
		m.v2.resolving--
	}
	if msg.id == m.v2.asked.id {
		m.cancelResolve()
		m.busy = false
	}
	if !m.fresh(msg.id) {
		if !errors.Is(msg.err, context.Canceled) && m.v2.pendingResolve == nil {
			m.dropStale()
		}
		if msg.err == nil && msg.rev.Prepared.StagedPath != "" {
			return m.startDiscard(msg.rev, msg.id)
		}
		return m.startPendingResolve()
	}
	if errors.Is(msg.err, context.Canceled) {
		return m.startPendingResolve()
	}
	if msg.err != nil {
		if errors.Is(msg.err, app.ErrAmbiguousSkill) {
			if choices := app.InstallChoices(msg.err); len(choices) > 0 {
				m.v2.pickChoices = choices
				m.v2.cursor = 0
				m.mode = modeInstallPick
				m.clearStatus()
				return nil
			}
		}
		m.setStatus(statusError, explainManage(msg.err, app.Request{Action: app.ActionInstall}))
		return nil
	}
	m.clearStatus()
	m.v2.revision = msg.rev
	m.v2.reviewContent = msg.review
	m.v2.reviewCaps = msg.caps
	m.v2.reviewCapsErr = msg.capsErr
	m.v2.reviewCapsLoaded = msg.capsLoaded
	m.v2.checks = installChecks(msg.targets, msg.readers)
	m.mode = modeInstallReview
	m.layoutInstallReview()
	m.v2.review.GotoTop()
	return nil
}

func (m *Model) handleInstallPickKey(k string) (tea.Model, tea.Cmd) {
	n := len(m.v2.pickChoices)
	switch k {
	case "up", "k":
		if m.v2.cursor > 0 {
			m.v2.cursor--
		}
	case "down", "j":
		if m.v2.cursor < n-1 {
			m.v2.cursor++
		}
	case "home":
		m.v2.cursor = 0
	case "end":
		if n > 0 {
			m.v2.cursor = n - 1
		}
	case "esc":
		m.mode = modeNormal
		m.v2.pickChoices = nil
		m.v2.cursor = 0
	case "enter":
		if m.busy || m.v2.cursor < 0 || m.v2.cursor >= n {
			return m, nil
		}
		choice := m.v2.pickChoices[m.v2.cursor]
		m.v2.pickChoices = nil
		m.v2.cursor = 0
		m.mode = modeNormal
		return m, m.startResolve(choice.Source)
	}
	return m, nil
}

func (m *Model) handleInstallReviewKey(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k {
	case "enter":
		m.mode = modeInstallTargets
		return m, nil
	case "esc":
		m.mode = modeNormal
		return m, m.discardRevision()
	}
	var cmd tea.Cmd
	m.v2.review, cmd = m.v2.review.Update(msg)
	return m, cmd
}

// openDoctor shows the Doctor screen and looks for findings, unless an
// operation runs: they are looked for again when it ends.
func (m *Model) openDoctor() tea.Cmd {
	m.screen = ScreenDoctor
	if m.busy {
		return nil
	}
	return m.search()
}

// search looks for Doctor's findings.
func (m *Model) search() tea.Cmd {
	m.v2.searching = true
	m.status = text.TUISearching
	return findingsCmd(m.app)
}

// searchIfWaiting looks for the findings when Doctor waits for them: it was
// opened before the data load, which it needs, and nothing looks for them
// yet. It starts nothing while recover is offered or an operation runs.
func (m *Model) searchIfWaiting() tea.Cmd {
	if m.screen != ScreenDoctor || !m.loaded || m.mode == modeRecover || m.busy ||
		m.v2.findingsLoaded || m.v2.searching {
		return nil
	}
	return m.search()
}

func (m *Model) handleFindings(msg findingsMsg) {
	m.v2.searching = false
	if m.status == text.TUISearching {
		m.status = ""
	}
	if msg.err != nil {
		m.status = explainManage(msg.err, app.Request{Action: app.ActionRepair})
		return
	}
	m.v2.findings = msg.findings
	m.v2.findingsLoaded = true
	m.refreshFindings()
}

// handleDoctorKey moves through the rows of the Salud list, and enter reads
// the repairs of the finding under the cursor: the same finding, and so the
// same plan, from any skill that lists it.
func (m *Model) handleDoctorKey(k string, _ tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// The rows may have changed since the last key: the skills of the broken
	// links arrive after the findings. The cursor is still on its finding.
	if !m.v2.healthCached {
		m.refreshHealth()
	}
	groups, rows, _ := m.healthList()
	switch k {
	case "enter":
		idx := m.v2.findingsList.Cursor()
		if m.busy || idx < 0 || idx >= len(rows) {
			return m, nil
		}
		if m.actions == nil && m.actionsPending {
			// Until the load tells the skill of each broken link, the list
			// still moves under the cursor.
			m.status = text.TUIReadingActions
			return m, nil
		}
		m.busy = true
		m.status = text.TUIReadRepairs
		return m, repairsCmd(m.app, rows[idx].finding, m.ask())
	case keyCompareSkills:
		idx := m.v2.findingsList.Cursor()
		if m.busy || idx < 0 || idx >= len(rows) {
			return m, nil
		}
		f := rows[idx].finding
		if f.Kind != "homonyms" || len(f.Skills) < 2 {
			return m, nil
		}
		return m.openCompareSkills(f.Skills[0], f.Skills[1], modeNormal)
	}
	if m.v2.findingsList.HandleKey(k) {
		m.v2.health = healthAt(groups, rows, m.v2.findingsList.Cursor())
		m.syncDoctorScroll()
	}
	return m, nil
}

// syncHealth gives the cursor of the Salud list the rows healthList gives
// now, and puts it on its finding wherever they list it, or in the list when
// they no longer do.
func (m *Model) syncHealth(groups []*healthGroup, rows []healthRow) {
	m.v2.findingsList.SetLen(len(rows))
	i := m.v2.health.at(groups, rows)
	m.v2.findingsList.SetCursor(max(0, i))
	m.v2.health = healthAt(groups, rows, i)
}

func (m *Model) handleRepairs(msg repairsMsg) {
	m.busy = false
	if !m.fresh(msg.id) {
		m.dropStale()
		return
	}
	m.status = ""
	if msg.err != nil {
		m.status = explainManage(msg.err, app.Request{Action: app.ActionRepair, Finding: msg.finding.ID})
		return
	}
	if len(msg.offer.Repairs) == 0 {
		m.status = sentence(text.NoRepair(msg.offer))
		return
	}
	m.v2.finding = msg.finding
	m.v2.offer = msg.offer
	m.v2.cursor = 0
	m.mode = modeRepairs
}

// handleChooseKey moves through the repairs, or the canonical folders, and
// plans the one chosen.
func (m *Model) handleChooseKey(k string) (tea.Model, tea.Cmd) {
	items := m.v2.offer.Repairs
	if m.mode == modeCanonical {
		items = m.v2.finding.Paths
	}
	switch k {
	case "up", "k":
		if m.v2.cursor > 0 {
			m.v2.cursor--
		}
	case "down", "j":
		if m.v2.cursor < len(items)-1 {
			m.v2.cursor++
		}
	case "esc":
		m.mode = modeNormal
	case "enter":
		if m.busy || m.v2.cursor >= len(items) {
			return m, nil
		}
		if name, ok := strings.CutPrefix(m.v2.finding.ID, missingFindingPrefix); ok && m.mode != modeCanonical {
			// A skill the project lock records and the project lacks has no
			// repair in the repair package: its repairs are the restore flow.
			m.v2.repair = items[m.v2.cursor]
			m.mode = modeNormal
			return m, m.startRestore(name, m.v2.repair == app.RepairCopyFromGlobal)
		}
		req := app.Request{Action: app.ActionRepair, Finding: m.v2.finding.ID}
		if m.mode == modeCanonical {
			req.Repair, req.Canonical = m.v2.repair, items[m.v2.cursor]
		} else {
			m.v2.repair = items[m.v2.cursor]
			req.Repair = m.v2.repair
		}
		m.mode = modeNormal
		return m, m.startPlan(req)
	}
	return m, nil
}

// refreshFindings gives the cursor of the Salud list its rows: one per row
// it stops at, so a finding listed under two skills has two.
func (m *Model) refreshFindings() {
	m.refreshHealth()
}

func (m *Model) resizeManage() {
	m.v2.findingsList.SetHeight(max(6, m.height-9))
	if m.mode == modeInstallReview {
		m.layoutInstallReview()
	}
	if m.mode == modePlan {
		m.layoutPlan()
	}
	m.syncDoctorScroll()
}

// PresentChoices renders a list with the cursor at cursor.
func PresentChoices(items []string, cursor int) string {
	var b strings.Builder
	for i, it := range items {
		mark := "  "
		if i == cursor {
			mark = "> "
		}
		fmt.Fprintf(&b, "%s%s\n", mark, text.SafeLine(it))
	}
	return b.String()
}

// renderPlan is the confirmation of a plan: its plain summary and, on
// request, the technical detail the CLI prints, with the identifier the
// approval binds.
func (m *Model) renderPlan(boxW int) string {
	out := m.renderSummary(boxW, m.planSummary())
	switch {
	case m.v2.plan.Request.Action == app.ActionInstall, m.v2.plan.Request.Action == app.ActionInstallBatch:
		// The plan of an install is its last step.
		out = m.styles.title.Render(text.TUIInstallStep(4)) + "\n" + out
	case m.v2.chain.total > 1:
		out = m.styles.title.Render(text.TUIChainStep(m.v2.chain.step(), m.v2.chain.total)) + "\n" + out
	}
	hasCaps := m.v2.planCapsLoaded || m.hasLockBatchSummary()
	if !m.details && !hasCaps {
		return out
	}
	body := m.v2.planView.View()
	if rng := m.viewportRangeLine(m.v2.planView); rng != "" {
		body += "\n" + rng
	}
	out += "\n" + m.styles.frame.Width(boxW).Render(body)
	if m.details {
		out += "\n" + m.styles.muted.Width(boxW).Render(text.TUIDetailsHelp)
	}
	return out
}

func (m *Model) renderPrompt(boxW int) string {
	title := strings.TrimSpace(text.Title(app.Proposal{Request: app.Request{Action: m.v2.promptAction, Key: m.v2.promptKey, Harness: "…"}}))
	body := title + "\n\n" + m.v2.prompt.View() + "\n\n" + text.TUIPromptHint
	return m.styles.box.Width(boxW).Render(body)
}

func planCmd(a *app.App, req app.Request, id int) tea.Cmd {
	return func() tea.Msg {
		p, err := a.Plan(context.Background(), req)
		return plannedMsg{id: id, req: req, p: p, err: err}
	}
}

func planInstallCmd(a *app.App, rev app.Revision, targets []string, id int) tea.Cmd {
	return func() tea.Msg {
		p, err := a.PlanInstall(context.Background(), rev, targets)
		req := p.Request
		if err != nil {
			req = app.Request{Action: app.ActionInstall, Install: &app.InstallRequest{Revision: rev, Targets: targets}}
		}
		return plannedMsg{id: id, req: req, p: p, err: err}
	}
}

// applyPlanCmd runs p only if planning its request again gives the
// identifier shown.
func applyPlanCmd(a *app.App, p app.Proposal, id int) tea.Cmd {
	return func() tea.Msg {
		res, err := a.ApplyPlan(context.Background(), p.Request, p.PlanID)
		return appliedMsg{id: id, req: p.Request, res: res, err: err}
	}
}

// resolveCmd resolves and prepares source, then reads its review. A
// prepared copy whose review cannot be read is discarded at once.
func resolveCmd(ctx context.Context, a *app.App, source string, id int) tea.Cmd {
	return func() tea.Msg {
		rev, err := a.ResolveInstall(ctx, source)
		if err != nil {
			return resolvedMsg{id: id, err: err}
		}
		fail := func(err error) tea.Msg {
			return resolvedMsg{id: id, err: errors.Join(err, a.DiscardRevision(rev))}
		}
		diffs, err := a.RevisionDiff(ctx, rev)
		if err != nil {
			return fail(err)
		}
		profiles, capsErr := a.RevisionCapabilities(ctx, rev)
		if errors.Is(capsErr, context.Canceled) {
			return fail(capsErr)
		}
		targets, err := a.ProposeTargets(ctx)
		if err != nil {
			return fail(err)
		}
		ch, err := a.AgentChoices(ctx, "")
		if err != nil {
			return fail(err)
		}
		return resolvedMsg{
			id:         id,
			rev:        rev,
			review:     text.InstallReview(rev, diffs),
			caps:       profiles,
			capsErr:    capsErr,
			capsLoaded: true,
			targets:    targets,
			readers:    ch.ReadStore,
		}
	}
}

func findingsCmd(a *app.App) tea.Cmd {
	return func() tea.Msg {
		findings, err := a.Doctor(context.Background())
		return findingsMsg{findings: findings, err: err}
	}
}

func repairsCmd(a *app.App, f app.Finding, id int) tea.Cmd {
	return func() tea.Msg {
		o, err := a.Repairs(context.Background(), f.ID)
		return repairsMsg{id: id, finding: f, offer: o, err: err}
	}
}

// holdsRevision is true for the actions whose plan holds a prepared copy of
// a download, which the app discards only when it runs.
func holdsRevision(a app.Action) bool {
	return a == app.ActionInstall || a == app.ActionRestoreMissing
}

// startMissing handles the keys of a skill the project lock records and the
// project lacks: i installs it from GitHub after its review, c copies the
// global skill that has its provenance and content. The row offers only what
// the app found possible.
func (m *Model) startMissing(row SkillRow, k string) tea.Cmd {
	if !m.offers(row, k) {
		m.status = text.TUIMissingKeyNotOffered
		return nil
	}
	return m.startRestore(row.Missing.Name, k == text.TUICopyKey)
}

// startRestore reviews and plans bringing the missing skill name back: from
// GitHub, after its review, or from the global copy that matches the lock.
// The key of its row and the repair Salud offers both come here.
func (m *Model) startRestore(name string, fromGlobal bool) tea.Cmd {
	m.busy = true
	m.status = text.TUIPlanning
	id := m.ask()
	a := m.app
	if fromGlobal {
		return func() tea.Msg {
			p, err := a.PlanCopyMissing(context.Background(), name)
			return plannedMsg{id: id, req: app.Request{Action: app.ActionRestoreMissing, Missing: &app.MissingRequest{Name: name, FromGlobal: true}}, p: p, err: err}
		}
	}
	return func() tea.Msg {
		req := app.Request{Action: app.ActionRestoreMissing, Missing: &app.MissingRequest{Name: name}}
		rev, err := a.ResolveMissing(context.Background(), name)
		if err != nil {
			return plannedMsg{id: id, req: req, err: err}
		}
		profiles, capsErr := a.RevisionCapabilities(context.Background(), rev.Revision)
		p, err := a.PlanRestoreMissing(context.Background(), name, rev.Revision)
		if err != nil {
			return plannedMsg{id: id, req: req, err: errors.Join(err, a.DiscardRevision(rev.Revision))}
		}
		return plannedMsg{
			id:         id,
			req:        p.Request,
			p:          p,
			rev:        rev.Revision,
			caps:       profiles,
			capsErr:    capsErr,
			capsLoaded: true,
		}
	}
}

// missingFindingPrefix starts the Doctor finding of a skill the project lock
// records and the project lacks.
const missingFindingPrefix = "missing_in_project:"
