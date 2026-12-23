package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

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
	// The steps of installing another machine's lock (lockinstall.go).
	modeLockList
	modeLockReview
	modeLockContent
	modeLockTargets
)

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
	// unreadData, unreadActions and unreadCheck are what the last data load,
	// the last observation and the last update check could not read (R6).
	unreadData, unreadActions, unreadCheck []app.ReadWarning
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
	// are the themes the user folded, each in its scope, and themeEntries the
	// stops of the themed list. filterSig is what the filters last kept, to start
	// a new view on its first skill.
	insights         map[string]app.SkillInsight
	weights          app.ContextWeights
	weightsLoaded    bool
	similar          []app.SimilarPair
	similarByID      map[string][]app.SimilarPair
	sortByWeight     bool
	similarFilter    bool
	skillsAsList     bool
	foldedThemes     map[themeSection]bool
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

	candidates []domain.UpdateCandidate
	lastCheck  time.Time
	unchecked  []app.UncheckedSkill
	// webSites are the hosts of the website skills, by id; checkErrors are
	// what the last check run here failed with, by target.
	webSites    map[string]string
	checkErrors map[string]error
	updateRows  []UpdateRow
	updatesList listCursor
	updatesTop  int

	activeCandidate domain.UpdateCandidate
	activeReview    app.ReviewDiff
	activeCaps      *app.ReviewCapabilities
	activeCapsErr   error
	diffView        DiffView
	diffViewport    viewport.Model
	detailViewport  viewport.Model
	detailScroll    bool
	diffLoading     bool
	diffReady       bool
	diffRequired    bool

	applyAllPlan        ApplyAllPlan
	applyAllView        viewport.Model
	applyAllSeq         int
	applyAllAsked       asked
	applyAllCapsLoading bool
	applyAllCaps        []applyAllCapEntry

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

	// stop is set while a run handles signals (signal.go).
	stop *stopper

	v2 manage
	// lock is the install of another machine's lock (lockinstall.go).
	lock lockFlow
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
		applyAllView:   viewport.New(viewport.WithWidth(94), viewport.WithHeight(16)),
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
	m.abandonLock()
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
		if m.lock.preparing && m.screen == ScreenInstall {
			// Back to the list, as it was marked.
			m.mode = modeLockList
		}
		m.lock.preparing = false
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

// handleReloadKey checks for updates (r) or reads the local data again
// (ctrl+r, f5), never while a write runs. After a failed first load there
// is nothing to check yet: any of them reads it again.
func (m *Model) handleReloadKey(k string) tea.Cmd {
	if m.busy || m.writesInFlight > 0 || (!m.loaded && !m.loadFailed) {
		return nil
	}
	m.busy = true
	if k == "r" && m.loaded {
		m.setStatus(statusInfo, text.TUIMsgChecking)
		check := m.checkNow()
		// A stale finding tells to press r: Salud looks again too.
		if m.v2.findingsLoaded || m.screen == ScreenDoctor {
			return tea.Batch(check, findingsCmd(m.app))
		}
		return check
	}
	m.loadFailed = false
	m.reloading = true
	m.setStatus(statusInfo, text.TUIMsgReloading)
	return m.loadData()
}

// Update handles Bubble Tea messages and user input.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.stop != nil {
		return m.stop.update(m, msg)
	}
	return m.updateUI(msg)
}

func (m *Model) updateUI(msg tea.Msg) (tea.Model, tea.Cmd) {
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
		if previousMode == modeDiff && m.mode == modeDiff && previousStatus != m.status {
			m.layoutDiff()
		}
		if previousMode == modeConfirmApplyAll && m.mode == modeConfirmApplyAll && previousStatus != m.status {
			m.layoutApplyAll()
		}
		if previousMode == modePlan && m.mode == modePlan && previousStatus != m.status {
			m.layoutPlan()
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
		if m.sortByWeight {
			m.refreshSkillsDisplay()
		}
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

	case applyAllCapsLoadedMsg:
		m.handleApplyAllCapsLoaded(msg)
		return m, nil

	case applyFinishedMsg:
		return m.handleApplyFinished(msg)

	case applyAllFinishedMsg:
		m.finishWrite()
		m.clearApplyAllCaps()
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
	m.weights = msg.weights
	m.weightsLoaded = msg.weightsLoaded
	m.similar = msg.similar
	m.similarByID = indexSimilarPairs(msg.similar)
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
	m.webSites = msg.webSites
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
	case modeLockList:
		body = m.renderLockList(boxW)
	case modeLockReview:
		body = m.renderLockReview(boxW)
	case modeLockContent:
		body = m.renderLockContent(boxW)
	case modeLockTargets:
		body = m.renderLockTargets(boxW)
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
			return text.TUIMsgLoadFailed + "\n" + text.TUILoadRetry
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

// projectDir is the project the app started in, "" without an app or a project.
func (m *Model) projectDir() string {
	if m.app == nil {
		return ""
	}
	return m.app.ProjectDir()
}
