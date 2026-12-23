package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/updates"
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
	weights        app.ContextWeights
	weightsLoaded  bool
	similar        []app.SimilarPair
	// insightsProblem is why insights.json cannot be used, or nil.
	insightsProblem error
	ignored         []app.IgnoredSkill
	candidates      []domain.UpdateCandidate
	lastCheck       time.Time
	unchecked       []app.UncheckedSkill
	webSites        map[string]string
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
	caps      *app.ReviewCapabilities
	capsErr   error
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
		// The dashboard above already reads the lock; a failure here only
		// leaves website skills worded as the others.
		sites, _ := a.WebSkills() //nolint:errcheck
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
			weights:         snap.Weights,
			weightsLoaded:   true,
			similar:         snap.Similar,
			insightsProblem: a.InsightsProblem(),
			ignored:         snap.Ignored,
			candidates:      snap.Candidates,
			lastCheck:       snap.LastCheck,
			unchecked:       snap.Unchecked,
			webSites:        sites,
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
		if err != nil {
			return diffLoadedMsg{id: id, candidate: c, review: review, err: err}
		}
		caps, capsErr := a.CapabilitiesForReview(context.Background(), c.ID)
		var capsPtr *app.ReviewCapabilities
		if capsErr == nil {
			capsPtr = &caps
		}
		return diffLoadedMsg{id: id, candidate: c, review: review, caps: capsPtr, capsErr: capsErr}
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

func applyAllCmd(ctx context.Context, a *app.App, aps []updates.Approval) tea.Cmd {
	return func() tea.Msg {
		results := a.ApplyAll(ctx, aps)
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

func saveSettingCmd(a *app.App, key, val, okMsg string) tea.Cmd {
	return func() tea.Msg {
		_, err := a.SetSetting(key, val, false)
		return settingsSavedMsg{status: okMsg, err: err}
	}
}
