package tui

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/updates"
)

type viewMode int

type statusKind int

const (
	statusInfo statusKind = iota
	statusSuccess
	statusWarn
	statusError
)

const (
	modeNormal viewMode = iota
	modeRecover
	modeFilter
	modeSkillDetail
	modeSkillDocument
	modeDiff
	modeConfirmApply
	modeConfirmApplyAll
	modeConfirmUndo
	modeEditInterval
	modeHelp
	// The version 2 modes (manage.go).
	modePrompt
	modePlan
	modeCatalogSearch
	modeInstallSource
	modeInstallPick
	modeInstallReview
	modeInstallTargets
	modeRepairs
	modeCanonical
	// The UX3 modes (nav.go, checks.go).
	modeAgentFilter
	modeCompareAgents
	modeCompareSkills
	modeChecks
	// modeUnignore shows the check boxes of the ignored skills (UX4).
	modeUnignore
	// modeEditThemes shows the check boxes of the themes of a skill (themes_edit.go).
	modeEditThemes
	// modeCopyOrigin asks for the project to copy skills from, and modeCopy
	// shows what it offers by theme (copy.go).
	modeCopyOrigin
	modeCopy
	// modeAIConfirm shows the notice of the AI summary, the size of a batch,
	// or both, before anything is sent (ai.go).
	modeAIConfirm
)

type dataLoadedMsg struct {
	seq   int
	hasOp bool
	op    domain.Operation
	// managedPending reports a version 2 operation record pending: the TUI
	// offers recover, as for an interrupted operation of version 1.
	managedPending bool
	parked         []app.ParkedSkill
	projectSkills  []app.ProjectSkillView
	missingSkills  []app.MissingSkill
	visibility     map[string][]string
	sightings      map[string][]app.Sighting
	detectedAgents app.AgentPresence
	skills         []domain.Skill
	unread         []app.ReadWarning
	insights       map[string]app.SkillInsight
	// insightsProblem is why insights.json cannot be used, or nil.
	insightsProblem error
	ignored         []app.IgnoredSkill
	candidates      []domain.UpdateCandidate
	lastCheck       time.Time
	unchecked       []app.UncheckedSkill
	history         []domain.HistoryEntry
	operations      map[string]app.OperationView
	settings        domain.Settings
	bgStatus        ports.BackgroundStatus
	// aiOn is whether the AI summary is configured (ai.go).
	aiOn bool
	err  error
}

type checkFinishedMsg struct {
	seq        int
	res        app.CheckResult
	candidates []domain.UpdateCandidate
	err        error
}

type diffLoadedMsg struct {
	id        int
	candidate domain.UpdateCandidate
	review    app.ReviewDiff
	err       error
}

type applyFinishedMsg struct {
	result       updates.ApplyResult
	newCandidate *domain.UpdateCandidate
	err          error
}

type applyAllFinishedMsg struct {
	results []updates.ApplyResult
}

type skipFinishedMsg struct {
	err error
}

type undoFinishedMsg struct {
	id     int
	req    updates.UndoRequest
	result updates.UndoResult
	err    error
}

type recoverFinishedMsg struct {
	rec app.Recovery
	err error
}

type settingsSavedMsg struct {
	status string
	err    error
}

// Model is the Bubble Tea v2 model for skillhub's terminal UI.
type Model struct {
	app    *app.App
	styles styles

	width  int
	height int

	screen viewModeScreen
	mode   viewMode
	loaded bool
	// loadFailed reports that the initial data could not be read.
	loadFailed bool
	busy       bool
	// Reads can clear busy independently of a write result.
	writesInFlight int
	spinner        spinner.Model
	status         string
	statusKind     statusKind

	checkCancel   context.CancelFunc
	resolveCancel context.CancelFunc
	catalogCancel context.CancelFunc

	interruptedOp domain.Operation
	// managedPending is set while the recover screen offers to resolve a
	// version 2 operation rather than interruptedOp.
	managedPending bool

	skills []domain.Skill
	// unreadData and unreadActions are what the last data load and the last
	// observation could not read; the header names both (R6).
	unreadData, unreadActions []app.ReadWarning
	// parked are the disabled skills, listed after skills on the Skills
	// screen so that A enables one from its row.
	parked        []app.ParkedSkill
	projectSkills []app.ProjectSkillView
	missingSkills []app.MissingSkill
	skillRows     []SkillRow
	ignoredRows   []SkillRow
	skillsByID    map[string]domain.Skill
	skillsList    listCursor
	// insights are the themes and the purpose line of each skill by id; the
	// Skills screen shows them by theme unless skillsAsList (w). foldedThemes
	// are the themes the user folded and themeEntries the stops of the themed
	// list. filterSig is what the filters last kept, to start a new view on its
	// first skill.
	insights         map[string]app.SkillInsight
	skillsAsList     bool
	foldedThemes     map[string]bool
	themeEntries     []themeEntry
	filterSig        string
	selection        cachedSelection
	displayItems     []listItem
	displayGlobalLen int
	countsValid      bool
	cachedCounts     text.SkillCounts
	cachedVisCounts  text.SkillVisibilityCounts
	// visibility names, per skill ID, the harnesses that see it; nil when
	// the app could not tell, and the panel falls back to the locations.
	visibility     map[string][]string
	sightings      map[string][]app.Sighting
	detectedAgents app.AgentPresence
	// actions are, per skill ID, what the app can plan for it now: the
	// panel offers only those (L83). nil when the app could not tell, and
	// then no write action is offered.
	actions map[string]app.SkillActions
	// health counts the problems Salud can repair, gentle-ai's left out;
	// -1 until the overview of the load arrives.
	health int
	// actionsSeq numbers the loads of actions: only the latest is kept.
	// actionsPending is set while one is read.
	actionsSeq     int
	actionsPending bool
	dataSeq        int
	checkSeq       int
	diffSeq        int
	diffAsked      asked
	// listTop is the first row the Skills list shows.
	listTop int
	// details shows the technical detail of the confirmation on screen,
	// under its plain summary (S13).
	details       bool
	filterInput   textinput.Model
	selectedSk    domain.Skill
	selectedProj  *app.ProjectSkillView
	docView       app.SkillDocument
	docScroll     int
	docReturnMode viewMode
	// allRows are the Skills rows before the filters; skillRows are the
	// ones shown. stateFilter (f) and agentFilter (g, a harness id) keep
	// only some of them.
	allRows     []SkillRow
	stateFilter text.SkillFilter
	agentFilter string
	// agentCursor is the cursor of the agent filter's list.
	agentCursor         int
	compareFirst        string
	compareA            string
	compareB            string
	compareSingle       bool
	compareScroll       int
	skillComp           app.SkillComparison
	skillCompScroll     int
	skillCompReturnMode viewMode
	overviewFindings    []app.Finding
	// back is the tab Historial or Ajustes return to with esc.
	back Screen
	// last is the operation z undoes.
	last lastOp

	candidates  []domain.UpdateCandidate
	lastCheck   time.Time
	unchecked   []app.UncheckedSkill
	updateRows  []UpdateRow
	updatesList listCursor
	updatesTop  int

	activeCandidate domain.UpdateCandidate
	activeReview    app.ReviewDiff
	diffView        DiffView
	diffViewport    viewport.Model
	detailViewport  viewport.Model
	detailScroll    bool
	diffLoading     bool
	diffReady       bool
	diffRequired    bool

	applyAllPlan ApplyAllPlan

	history     []domain.HistoryEntry
	historyRows []HistoryRow
	historyList listCursor
	historyTop  int
	// operations tells, by snapshot, what each version 2 journal line did.
	operations map[string]app.OperationView

	pendingUndoReq   updates.UndoRequest
	pendingUndoSaved string

	settings       domain.Settings
	bgStatus       ports.BackgroundStatus
	settingsCursor int
	intervalInput  textinput.Model
	// ignored are the skills the ignore setting hides, and unignore the
	// check boxes Ajustes shows of them (UX4).
	ignored        []app.IgnoredSkill
	unignore       checks
	unignoreReload bool
	unignoreFocus  string
	reloading      bool
	// aiRequest is what modeAIConfirm asks about, and aiOn whether the AI
	// summary is configured, read with the data (ai.go).
	aiRequest aiRequest
	aiOn      bool
	// aiCancel stops the summary running, if any (ai.go).
	aiCancel context.CancelFunc
	// themeEdit is the correction of themes open in modeEditThemes; themeFocus
	// is the skill the cursor returns to after it is saved and the data reloads.
	themeEdit  themeEdit
	themeFocus string
	// copying is the copy of skills into the project (copy.go).
	copying copyState
	// insightsNotified tells the problem of insights.json was already told.
	insightsNotified bool
	insightsProblem  error

	// Catalog reads have their own lifetime, separate from install and plan requests.
	catalogInput   textinput.Model
	catalogQuery   string
	catalogTheme   string // theme of the popular view; empty is every theme
	catalogResult  app.CatalogResult
	catalogErr     error
	catalogSeq     int
	catalogLoaded  bool
	catalogLoading bool
	catalogCursor  int
	catalogTop     int
	catalogPage    int

	v2 manage
}

type viewModeScreen = Screen

// NewModel constructs the TUI model over the application facade.
func NewModel(a *app.App) *Model {
	fi := textinput.New()
	fi.Prompt = text.TUIMsgFilterPrompt
	fi.CharLimit = 100

	ii := textinput.New()
	ii.Prompt = text.TUIIntervalPrompt
	ii.Placeholder = "1h"
	ii.CharLimit = 20

	vp := viewport.New(viewport.WithWidth(94), viewport.WithHeight(16))
	sp := spinner.New(spinner.WithSpinner(spinner.Dot))

	m := &Model{
		app:            a,
		styles:         defaultStyles(),
		width:          100,
		height:         30,
		screen:         ScreenSkills,
		mode:           modeNormal,
		spinner:        sp,
		skillsList:     newListCursor(),
		updatesList:    newListCursor(),
		historyList:    newListCursor(),
		filterInput:    fi,
		intervalInput:  ii,
		catalogInput:   newCatalogInput(),
		diffViewport:   vp,
		detailViewport: viewport.New(),
		v2:             newManage(),
		health:         -1,
		copying:        copyState{input: newCopyInput(), marked: map[string]bool{}},
	}
	m.resizeComponents()
	m.refreshTables()
	return m
}

// ActiveScreen returns the currently active screen.
func (m *Model) ActiveScreen() Screen { return m.screen }

// Init loads the initial state from the facade.
func (m *Model) Init() tea.Cmd {
	return m.loadData()
}

func (m *Model) loadData() tea.Cmd {
	m.dataSeq++
	return loadDataCmd(m.app, m.dataSeq)
}

func (m *Model) isSpinning() bool {
	return m.busy || m.catalogLoading || m.v2.searching
}

func (m *Model) setStatus(kind statusKind, msg string) {
	m.status = msg
	m.statusKind = kind
}

func (m *Model) clearStatus() {
	m.status = ""
	m.statusKind = statusInfo
}

func (m *Model) cancelCheck() {
	if m.checkCancel != nil {
		m.checkCancel()
		m.checkCancel = nil
	}
}

func (m *Model) cancelResolve() {
	if m.resolveCancel != nil {
		m.resolveCancel()
		m.resolveCancel = nil
	}
}

func (m *Model) cancelCatalog() {
	if m.catalogCancel != nil {
		m.catalogCancel()
		m.catalogCancel = nil
	}
}

func (m *Model) beginWrite() {
	m.writesInFlight++
	m.busy = true
}

func (m *Model) finishWrite() {
	m.writesInFlight = max(0, m.writesInFlight-1)
	m.busy = false
}

func (m *Model) requestQuit() (tea.Model, tea.Cmd) {
	if m.writesInFlight > 0 {
		m.setStatus(statusWarn, text.TUIWaitToQuit)
		return m, nil
	}
	m.cancelAllInFlight()
	if m.mode == modePlan && m.v2.plan.Request.Action == app.ActionCopy {
		// The staged files of a copy plan nobody approved go with the program;
		// there is no later moment to remove them, and a failure here is only
		// left for recover.
		_ = m.v2.plan.Discard()
	}
	return m, tea.Quit
}

func (m *Model) cancelAllInFlight() {
	if m.checkCancel != nil {
		m.cancelCheck()
		m.checkSeq++
	}
	if m.resolveCancel != nil {
		m.cancelResolve()
		m.v2.pendingResolve = nil
		m.ask()
	}
	if m.catalogCancel != nil {
		m.cancelCatalog()
		m.catalogSeq++
	}
	m.busy = false
	m.catalogLoading = false
	m.v2.searching = false
}

func (m *Model) cancelInFlightOnEsc() bool {
	if m.cancelAI() {
		// Its end says how far it got (handleAISummary).
		return true
	}
	cancelled := false
	if m.checkCancel != nil {
		m.cancelCheck()
		m.checkSeq++
		m.busy = false
		cancelled = true
	}
	if m.resolveCancel != nil {
		m.cancelResolve()
		m.v2.pendingResolve = nil
		m.ask()
		m.busy = false
		cancelled = true
	}
	if m.catalogCancel != nil {
		m.cancelCatalog()
		m.catalogSeq++
		m.catalogLoading = false
		cancelled = true
	}
	if cancelled {
		m.setStatus(statusWarn, text.TUICancelled)
	}
	return cancelled
}

func (m *Model) checkNow() tea.Cmd {
	m.cancelCheck()
	m.checkSeq++
	ctx, cancel := context.WithCancel(context.Background())
	m.checkCancel = cancel
	return checkNowCmd(ctx, m.app, m.checkSeq)
}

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

// Update handles Bubble Tea messages and user input.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	previousMode, previousStatus := m.mode, m.status
	wasSpinning := m.isSpinning()
	defer func() {
		// A child modal may have been resized before returning to the detail.
		returning := previousMode == modeSkillDocument || previousMode == modeCompareSkills
		if m.mode == modeSkillDetail && (returning || previousStatus != m.status) {
			m.layoutSkillDetail()
		}
		if previousMode == modeInstallReview && m.mode == modeInstallReview && previousStatus != m.status {
			m.layoutInstallReview()
		}
	}()
	if tick, ok := msg.(spinner.TickMsg); ok {
		if !m.isSpinning() {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(tick)
		return m, cmd
	}
	next, cmd := m.update(msg)
	if !wasSpinning && m.isSpinning() && m.v2.pendingResolve == nil {
		return next, tea.Batch(cmd, m.spinner.Tick)
	}
	return next, cmd
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if next, cmd, ok := m.updateManage(msg); ok {
		return next, cmd
	}
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.styles = newStyles(msg.IsDark())
		m.refreshSkillsDisplay()
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.resizeComponents()
		return m, nil

	case dataLoadedMsg:
		if msg.seq != m.dataSeq {
			return m, nil
		}
		m.handleDataLoaded(msg)
		cmd := m.searchIfWaiting()
		if msg.err == nil && !msg.managedPending && !msg.hasOp {
			// What each skill admits is read after the list is shown: it
			// asks every planner, and the list need not wait for it.
			m.actionsSeq++
			m.actionsPending = true
			cmd = tea.Batch(cmd, actionsCmd(m.app, m.actionsSeq), m.catalogAfterDataLoad())
		}
		return m, cmd

	case skillDocumentLoadedMsg:
		m.handleSkillDocumentLoaded(msg)
		return m, nil

	case compareSkillsLoadedMsg:
		m.handleCompareSkillsLoaded(msg)
		return m, nil

	case catalogLoadedMsg:
		m.handleCatalogLoaded(msg)
		return m, nil

	case actionsLoadedMsg:
		if msg.seq == m.actionsSeq {
			m.actions = msg.actions
			m.unreadActions = msg.unread
			m.health = msg.health
			m.overviewFindings = msg.findings
			m.actionsPending = false
			// The problems filter and the summary count broken links.
			m.refreshSkillsCounts()
			m.refreshSkillsTable()
			if m.v2.findingsLoaded {
				m.refreshHealth()
			}
		}
		return m, nil

	case checkFinishedMsg:
		return m.handleCheckFinished(msg)

	case diffLoadedMsg:
		return m.handleDiffLoaded(msg), nil

	case applyFinishedMsg:
		return m.handleApplyFinished(msg)

	case applyAllFinishedMsg:
		m.finishWrite()
		if m.mode == modeConfirmApplyAll {
			m.mode = modeNormal
		}
		m.setStatus(statusSuccess, PresentApplyAllResults(msg.results))
		m.last = lastOp{why: text.TUIZApplyAll}
		return m, m.loadData()

	case skipFinishedMsg:
		m.finishWrite()
		if m.mode == modeDiff {
			m.mode = modeNormal
		}
		if msg.err != nil {
			m.setStatus(statusError, ExplainError(msg.err))
		} else {
			m.setStatus(statusSuccess, text.TUIStatusUpdateSkipped)
		}
		return m, m.loadData()

	case undoFinishedMsg:
		return m.handleUndoFinished(msg)

	case recoverFinishedMsg:
		m.finishWrite()
		if msg.err != nil && !msg.rec.V2.Resolved {
			m.setStatus(statusError, explainRecover(msg.rec, msg.err))
			return m, nil
		}
		m.mode = modeNormal
		m.managedPending = false
		recovered := strings.TrimSpace(text.Recovered(msg.rec))
		if msg.err != nil {
			m.setStatus(statusWarn, recovered+"\n"+strings.TrimSpace(text.RecoverCleanupWarning(msg.err)))
		} else {
			m.setStatus(statusSuccess, recovered)
		}
		return m, m.loadData()

	case themesSavedMsg:
		return m.handleThemesSaved(msg)

	case aiSummaryMsg:
		return m.handleAISummary(msg)

	case settingsSavedMsg:
		m.busy = false
		if msg.err != nil {
			m.unignoreReload = false
			m.unignoreFocus = ""
			m.setStatus(statusError, ExplainError(msg.err))
			return m, nil
		}
		if m.mode == modeEditInterval {
			m.intervalInput.Blur()
			m.mode = modeNormal
		}
		m.setStatus(statusSuccess, msg.status)
		return m, m.loadData()

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	if input := m.activeTextInput(); input != nil {
		prev := input.Value()
		var cmd tea.Cmd
		*input, cmd = input.Update(msg)
		if m.mode == modeFilter && input.Value() != prev {
			m.refreshSkillsTable()
		}
		return m, cmd
	}
	return m, nil
}

func (m *Model) activeTextInput() *textinput.Model {
	switch m.mode {
	case modeFilter:
		return &m.filterInput
	case modeEditInterval:
		return &m.intervalInput
	case modePrompt:
		return &m.v2.prompt
	case modeCatalogSearch:
		return &m.catalogInput
	case modeInstallSource:
		return &m.v2.source
	case modeCopyOrigin:
		return &m.copying.input
	default:
		return nil
	}
}

func (m *Model) handleDataLoaded(msg dataLoadedMsg) *Model {
	if msg.err != nil {
		m.busy = false
		m.reloading = false
		m.unignoreReload = false
		m.unignoreFocus = ""
		m.setStatus(statusError, ExplainError(msg.err))
		m.loadFailed = true
		return m
	}
	m.loaded = true
	m.loadFailed = false
	m.managedPending = msg.managedPending
	if msg.managedPending || msg.hasOp {
		m.busy = false
		m.reloading = false
		m.unignoreReload = false
		m.unignoreFocus = ""
		m.interruptedOp = msg.op
		m.mode = modeRecover
		return m
	}
	if m.mode == modeRecover {
		m.mode = modeNormal
	}
	m.skills = msg.skills
	m.insights = msg.insights
	m.insightsProblem = msg.insightsProblem
	m.unreadData = msg.unread
	m.ignored = msg.ignored
	m.parked = msg.parked
	m.projectSkills = msg.projectSkills
	m.missingSkills = msg.missingSkills
	m.visibility = msg.visibility
	m.sightings = msg.sightings
	m.detectedAgents = msg.detectedAgents
	m.candidates = msg.candidates
	m.lastCheck = msg.lastCheck
	m.unchecked = msg.unchecked
	m.history = msg.history
	m.operations = msg.operations
	m.settings = msg.settings
	m.bgStatus = msg.bgStatus
	m.aiOn = msg.aiOn
	m.refreshTables()
	if m.unignoreReload {
		focus := m.unignoreFocus
		m.unignoreReload = false
		m.unignoreFocus = ""
		if m.stateFilter == text.FilterIgnored && len(m.ignored) == 0 {
			m.stateFilter = text.FilterAll
			m.refreshSkillsTable()
			cursor := 0
			if focus != "" {
				if idx := slices.IndexFunc(m.skillRows, func(r SkillRow) bool {
					return r.RawName == focus || r.ID == focus
				}); idx >= 0 {
					cursor = idx
				}
			}
			m.cursorOnRow(cursor)
			m.syncSkillsScroll()
			m.refreshSelectionCache()
		}
	}
	if m.themeFocus != "" {
		focus := m.themeFocus
		m.themeFocus = ""
		if idx := slices.IndexFunc(m.skillRows, func(r SkillRow) bool { return r.ID == focus }); idx >= 0 {
			m.cursorOnRow(idx)
			m.syncSkillsScroll()
			m.refreshSelectionCache()
		}
	}
	if msg.insightsProblem != nil && !m.insightsNotified {
		m.insightsNotified = true
		m.setStatus(statusWarn, text.TUIInsightsProblem(msg.insightsProblem))
	}
	if m.reloading {
		m.reloading = false
		m.busy = false
		m.setStatus(statusSuccess, text.TUIMsgReloaded)
	}
	return m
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
		m.setStatus(statusSuccess, text.TUIStatusCheckDone)
	} else if msg.res.Failed {
		m.setStatus(statusWarn, text.TUIStatusCheckDoneWithErrors)
	} else {
		m.setStatus(statusSuccess, text.TUIStatusCheckDone)
	}
	return m, m.loadData()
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
		return m.handleConfirmApplyKey(k)
	case modeConfirmApplyAll:
		return m.handleConfirmApplyAllKey(k)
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
	case "r":
		if m.loaded && !m.busy {
			m.busy = true
			m.setStatus(statusInfo, text.TUIMsgChecking)
			return m, m.checkNow()
		}
		return m, nil
	case "ctrl+r", "f5":
		if m.loaded && !m.busy {
			m.busy = true
			m.reloading = true
			m.setStatus(statusInfo, text.TUIMsgReloading)
			return m, m.loadData()
		}
		return m, nil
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

func (m *Model) handleFilterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		m.filterInput.Blur()
		m.mode = modeNormal
		return m, nil
	case "esc":
		m.filterInput.SetValue("")
		m.filterInput.Blur()
		m.mode = modeNormal
		m.refreshSkillsTable()
		return m, nil
	}
	var cmd tea.Cmd
	m.filterInput, cmd = m.filterInput.Update(msg)
	m.refreshSkillsTable()
	return m, cmd
}

func (m *Model) handleEditIntervalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		if m.busy {
			return m, nil
		}
		val := strings.TrimSpace(m.intervalInput.Value())
		m.busy = true
		return m, saveSettingCmd(m.app, app.KeyCheckInterval, val, text.TUIMsgSettingsSaved)
	case "esc":
		m.intervalInput.Blur()
		m.mode = modeNormal
		return m, nil
	}
	var cmd tea.Cmd
	m.intervalInput, cmd = m.intervalInput.Update(msg)
	return m, cmd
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

func (m *Model) handleSkillsKey(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if cmd, ok := m.handleManageSkillsKey(k); ok {
		return m, cmd
	}
	switch k {
	case "/":
		m.mode = modeFilter
		m.filterInput.Focus()
		return m, nil
	case "f":
		m.nextFilter()
		return m, nil
	case "g":
		m.openAgentFilter()
		return m, nil
	case "enter":
		if m.handleThemeKey(k) {
			return m, nil
		}
		if row, ok := m.selectedRow(); ok && row.Missing != nil {
			return m, nil
		}
		if row, ok := m.selectedRow(); ok && row.Project != nil {
			cp := *row.Project
			m.selectedProj = &cp
			m.selectedSk = domain.Skill{}
			m.openSkillDetail()
			return m, nil
		}
		if sk, ok := m.selectedSkill(); ok {
			m.selectedProj = nil
			m.selectedSk = sk
			m.openSkillDetail()
		}
		return m, nil
	case keyToggleView:
		m.toggleSkillsView()
		return m, nil
	case keyEditThemes:
		return m.openThemeEdit()
	case keyAISummary:
		return m.startAISummary(false)
	case keyAISummaryAll:
		return m.startAISummary(true)
	case keySkillDocument:
		if row, ok := m.selectedRow(); ok && row.Project != nil {
			return m, nil
		}
		if sk, ok := m.selectedSkill(); ok {
			m.selectedSk = sk
			return m.openSkillDocument(sk, modeNormal)
		}
		return m, nil
	case "x":
		if row, ok := m.selectedRow(); ok && row.Project != nil {
			return m, nil
		}
		if row, ok := m.selectedRow(); ok && row.Ignored && !m.busy {
			return m, m.unignoreSkill(row.ID)
		}
		if sk, ok := m.selectedSkill(); ok && !m.busy {
			if strings.Contains(sk.Name, ",") {
				m.status = text.TUIMsgIgnoreComma
				return m, nil
			}
			m.busy = true
			return m, ignoreSkillCmd(m.app, m.settings.Ignore, sk.Name)
		}
		return m, nil
	}
	if m.handleThemeKey(k) {
		return m, nil
	}
	if m.skillsList.HandleKey(k) {
		m.syncSkillsScroll()
		m.refreshSelectionCache()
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

func (m *Model) handleHistoryKey(k string, _ tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if k == "u" && !m.busy {
		idx := m.historyList.Cursor()
		if idx >= 0 && idx < len(m.historyRows) {
			row := m.historyRows[idx]
			if row.CanUndo && strings.HasPrefix(row.Target, "v2:") {
				return m, m.undoManaged(row)
			}
			if row.CanUndo {
				m.beginWrite()
				m.status = text.TUIMsgUndoing
				return m, undoCmd(m.app, updates.UndoRequest{
					Target:     row.Target,
					SnapshotID: row.SnapshotID,
				}, m.ask())
			}
		}
		return m, nil
	}
	if m.historyList.HandleKey(k) {
		m.syncHistoryScroll()
	}
	return m, nil
}

func (m *Model) handleSettingsKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "up", "k":
		if m.settingsCursor > 0 {
			m.settingsCursor--
		}
		return m, nil
	case "down", "j":
		if m.settingsCursor < settingIgnored {
			m.settingsCursor++
		}
		return m, nil
	case "enter", "space", " ":
		switch m.settingsCursor {
		case 0:
			m.intervalInput.SetValue("")
			m.intervalInput.Focus()
			m.mode = modeEditInterval
			return m, nil
		case settingIgnored:
			m.openUnignore()
			return m, nil
		}
		if !m.busy {
			m.busy = true
			nextVal := strconv.FormatBool(!m.settings.Notifications)
			return m, saveSettingCmd(m.app, app.KeyNotifications, nextVal, text.TUIMsgSettingsSaved)
		}
		return m, nil
	}
	return m, nil
}

// View renders the current screen or modal.
func (m *Model) View() tea.View {
	boxW := m.boxWidth()
	if m.mode == modeRecover {
		screen := PresentInterrupted(m.interruptedOp)
		if m.managedPending {
			screen = PresentManagedPending()
		}
		content := m.styles.warnBox.Width(boxW).Render(screen)
		if m.status != "" {
			content += "\n" + m.status
		}
		v := tea.NewView(content)
		v.AltScreen = true
		return v
	}

	var body string
	switch m.mode {
	case modeHelp:
		body = m.renderHelp(boxW)
	case modeSkillDetail:
		body = m.styles.box.Width(boxW).Render(m.detailViewport.View())
	case modeSkillDocument:
		body = m.renderSkillDocument(boxW)
	case modeDiff:
		body = m.renderDiffView(boxW)
	case modeConfirmApply:
		body = m.renderConfirmApply(boxW)
	case modeConfirmApplyAll:
		body = m.renderApplyAll(boxW)
	case modeConfirmUndo:
		body = m.renderConfirmUndo(boxW)
	case modePrompt:
		body = m.renderPrompt(boxW)
	case modePlan:
		body = m.renderPlan(boxW)
	case modeRepairs, modeCanonical:
		body = m.renderChoose(boxW)
	case modeAgentFilter:
		body = m.renderAgentFilter(boxW)
	case modeCompareAgents:
		body = m.renderCompareAgents(boxW)
	case modeCompareSkills:
		body = m.renderCompareSkills(boxW)
	case modeChecks:
		body = m.renderChecks(boxW)
	case modeUnignore:
		body = m.renderUnignore(boxW)
	case modeEditThemes:
		body = m.renderEditThemes(boxW)
	case modeAIConfirm:
		body = m.renderAIConfirm(boxW)
	case modeCopyOrigin:
		body = m.renderCopyOrigin(boxW)
	case modeCopy:
		body = m.renderCopy(boxW)
	default:
		body = m.renderActiveScreen()
	}

	parts := []string{m.renderHeader(), body, m.renderFooter()}
	v := tea.NewView(strings.Join(parts, "\n"))
	v.AltScreen = true
	return v
}

func (m *Model) renderActiveScreen() string {
	if !m.loaded && m.screen != ScreenSettings {
		if m.loadFailed {
			return text.TUIMsgLoadFailed
		}
		return text.TUIMsgLoadingData
	}
	switch m.screen {
	case ScreenSkills:
		return m.renderSkills()
	case ScreenUpdates:
		return m.renderUpdates()
	case ScreenHistory:
		return m.renderHistory()
	case ScreenSettings:
		return m.renderSettings()
	case ScreenInstall:
		return m.renderInstall(max(20, m.width))
	case ScreenDoctor:
		return m.renderDoctor(max(20, m.width))
	default:
		return ""
	}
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
	footer := lipgloss.Height(m.renderFooter())
	// header, frame border, and the footer
	room := m.height - 1 - 2 - footer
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
	case modeConfirmApply, modeConfirmApplyAll, modeConfirmUndo, modeAIConfirm:
		keys = text.TUIConfirmFooterShort
	case modeNormal, modeFilter, modeEditInterval:
		keys = m.screenKeys()
	case modeCatalogSearch:
		keys = text.TUICatalogSearchKeys
	case modeSkillDetail:
		keys = text.TUIKeysSkillDetail
		if m.selectedProj != nil {
			keys = "enter/esc volver"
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

func (m *Model) resizeComponents() {
	tableHeight := max(6, m.height-8)

	m.skillsList.SetHeight(tableHeight)
	m.updatesList.SetHeight(tableHeight)
	m.historyList.SetHeight(tableHeight)

	w := m.boxWidth()
	m.diffViewport.SetWidth(w - 8)
	m.diffViewport.SetHeight(max(8, m.height-10))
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

func (m *Model) refreshTables() {
	m.skillsByID = make(map[string]domain.Skill, len(m.skills))
	for _, s := range m.skills {
		m.skillsByID[s.ID] = s
	}

	m.allRows = slices.Concat(
		PresentSkills(m.skills, ""),
		PresentParked(m.parked, ""),
		PresentProjectSkills(m.projectSkills, ""),
		PresentMissing(m.missingSkills, m.projectDir(), ""),
	)
	m.ignoredRows = m.presentIgnored("")
	m.refreshSkillsCounts()
	m.refreshSkillsTable()

	m.updateRows = PresentUpdates(m.candidates)
	m.updatesList.SetLen(len(m.candidates))
	m.syncUpdatesScroll()

	m.historyRows = PresentHistory(m.history)
	m.historyList.SetLen(len(m.historyRows))
	m.syncHistoryScroll()

	if m.v2.findingsLoaded {
		m.refreshHealth()
	}
}

func (m *Model) refreshSkillsTable() {
	q := strings.ToLower(strings.TrimSpace(m.filterInput.Value()))
	source := m.allRows
	if m.stateFilter == text.FilterIgnored {
		source = m.ignoredRows
	}
	filtered := make([]SkillRow, 0, len(source))
	for _, r := range source {
		if !m.keeps(m.stateFilter, r) {
			continue
		}
		if m.agentFilter != "" && !slices.Contains(m.seenBy(r), m.agentFilter) {
			continue
		}
		if q != "" {
			if r.ParkedKey != "" || r.Project != nil {
				if !matchesSkillQuery(r, q) {
					continue
				}
			} else {
				matched, hidden := skillQueryMatches(r, q)
				if !matched {
					continue
				}
				r.MatchFields = hidden
			}
		}
		filtered = append(filtered, r)
	}
	m.skillRows = filtered
	m.rebuildThemeEntries()
	m.skillsList.SetLen(m.skillsListLen())
	if sig := m.skillsFilterSignature(q); m.themed() && len(m.themeEntries) > 0 && sig != m.filterSig {
		// What the filters keep changed: the list starts on its first skill.
		m.filterSig = sig
		m.landOnFirstSkill()
	}
	m.refreshSkillsDisplay()
	m.syncSkillsScroll()
	m.refreshSelectionCache()
}

func (m *Model) selectedSkill() (domain.Skill, bool) {
	idx, ok := m.cursorRow()
	if !ok {
		return domain.Skill{}, false
	}
	id := m.skillRows[idx].ID
	if s, ok := m.skillByID(id); ok {
		return s, true
	}
	return m.ignoredByID(id)
}

func (m *Model) selectedCandidate() (domain.UpdateCandidate, bool) {
	idx := m.updatesList.Cursor()
	if idx < 0 || idx >= len(m.candidates) {
		return domain.UpdateCandidate{}, false
	}
	return m.candidates[idx], true
}

func loadDataCmd(a *app.App, seq int) tea.Cmd {
	return func() tea.Msg {
		snap, err := a.LoadDashboard(context.Background())
		if err != nil {
			return dataLoadedMsg{seq: seq, err: err}
		}
		if snap.ManagedPending {
			return dataLoadedMsg{seq: seq, managedPending: true}
		}
		if snap.HasOp {
			return dataLoadedMsg{seq: seq, hasOp: true, op: snap.Op}
		}
		return dataLoadedMsg{
			seq:             seq,
			operations:      snap.Operations,
			visibility:      snap.Visibility,
			sightings:       snap.Sightings,
			detectedAgents:  snap.DetectedAgents,
			parked:          snap.Parked,
			projectSkills:   snap.ProjectSkills,
			missingSkills:   snap.MissingSkills,
			skills:          snap.Skills,
			unread:          snap.Unread,
			insights:        snap.Insights,
			insightsProblem: a.InsightsProblem(),
			ignored:         snap.Ignored,
			candidates:      snap.Candidates,
			lastCheck:       snap.LastCheck,
			unchecked:       snap.Unchecked,
			history:         snap.History,
			settings:        snap.Settings,
			bgStatus:        snap.BackgroundStatus,
			aiOn:            aiConfigured(a),
		}
	}
}

// actionsLoadedMsg carries what each skill admits and the Salud counter,
// from the load seq.
type actionsLoadedMsg struct {
	seq      int
	actions  map[string]app.SkillActions
	findings []app.Finding
	health   int
	unread   []app.ReadWarning
}

// actionsCmd reads, on one observation, what each skill admits and what
// Salud can repair: once per load, never per key (UX3). When it cannot be
// told, no write action is offered rather than one that would fail (L83),
// and Salud shows no counter.
func actionsCmd(a *app.App, seq int) tea.Cmd {
	return func() tea.Msg {
		ov, err := a.Overview(context.Background())
		if err != nil {
			return actionsLoadedMsg{seq: seq, health: -1}
		}
		n := 0
		for _, f := range ov.Findings {
			if f.Kind != text.TUIGentleKind && ov.Repairable[f.ID] {
				n++
			}
		}
		return actionsLoadedMsg{seq: seq, actions: ov.Actions, findings: ov.Findings, health: n, unread: ov.Unread}
	}
}

func checkNowCmd(ctx context.Context, a *app.App, seq int) tea.Cmd {
	return func() tea.Msg {
		res, err := a.Check(ctx, app.CheckOptions{})
		if err != nil && ctx.Err() != nil {
			return checkFinishedMsg{seq: seq, err: err}
		}
		cands, _ := a.Candidates()
		return checkFinishedMsg{seq: seq, res: res, candidates: cands, err: err}
	}
}

func loadDiffCmd(a *app.App, c domain.UpdateCandidate, id int) tea.Cmd {
	return func() tea.Msg {
		review, err := a.DiffForReview(context.Background(), c)
		return diffLoadedMsg{id: id, candidate: c, review: review, err: err}
	}
}

func applyOneCmd(a *app.App, ap updates.Approval) tea.Cmd {
	return func() tea.Msg {
		res, err := a.Apply(context.Background(), ap)
		var newer *domain.UpdateCandidate
		if errors.Is(err, updates.ErrRejected) && res.Target != "" {
			if c, cerr := a.CandidateFor(res.Target); cerr == nil {
				newer = &c
			}
		}
		return applyFinishedMsg{result: res, newCandidate: newer, err: err}
	}
}

func applyAllCmd(a *app.App, aps []updates.Approval) tea.Cmd {
	return func() tea.Msg {
		results := a.ApplyAll(context.Background(), aps)
		return applyAllFinishedMsg{results: results}
	}
}

func skipCmd(a *app.App, ap updates.Approval) tea.Cmd {
	return func() tea.Msg {
		err := a.Skip(context.Background(), ap)
		return skipFinishedMsg{err: err}
	}
}

func undoCmd(a *app.App, req updates.UndoRequest, id int) tea.Cmd {
	return func() tea.Msg {
		res, err := a.Undo(context.Background(), req)
		return undoFinishedMsg{id: id, req: req, result: res, err: err}
	}
}

// recoverCmd resolves the pending operation, of version 2 or 1, as
// «skillhub recover» does. Only the user's R or enter starts it.
func recoverCmd(a *app.App) tea.Cmd {
	return func() tea.Msg {
		rec, err := a.RecoverOperation(context.Background())
		return recoverFinishedMsg{rec: rec, err: err}
	}
}

// explainRecover tells, in the CLI's words, why recover did not resolve
// the operation.
func explainRecover(rec app.Recovery, err error) string {
	switch {
	case errors.Is(err, updates.ErrNoOperation):
		return strings.TrimSpace(text.RecoverNoOp)
	case rec.Version == 2:
		if msg, ok := text.Refusal(err, app.Request{}); ok {
			return sentence(msg)
		}
		return sentence(text.RecoverFailed(err))
	}
	return explainManage(err, app.Request{})
}

func ignoreSkillCmd(a *app.App, existing []string, name string) tea.Cmd {
	return func() tea.Msg {
		items := append(slices.Clone(existing), name)
		_, err := a.SetSetting(app.KeyIgnore, strings.Join(items, ","), false)
		return settingsSavedMsg{status: fmt.Sprintf(text.TUIMsgIgnoredAdded, name), err: err}
	}
}

func saveSettingCmd(a *app.App, key, val, okMsg string) tea.Cmd {
	return func() tea.Msg {
		_, err := a.SetSetting(key, val, false)
		return settingsSavedMsg{status: okMsg, err: err}
	}
}

// projectDir is the project the app started in, "" without an app or a project.
func (m *Model) projectDir() string {
	if m.app == nil {
		return ""
	}
	return m.app.ProjectDir()
}
