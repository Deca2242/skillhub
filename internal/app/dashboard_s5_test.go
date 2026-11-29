package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

type countingGit struct {
	inner         ports.GitPort
	describeCalls int
	ancestorCalls int
}

func (g *countingGit) Describe(ctx context.Context, dir string) (ports.CloneStatus, error) {
	g.describeCalls++
	return g.inner.Describe(ctx, dir)
}

func (g *countingGit) Fetch(ctx context.Context, root, commit string) error {
	return g.inner.Fetch(ctx, root, commit)
}

func (g *countingGit) IsAncestor(ctx context.Context, dir, ancestor, descendant string) (bool, error) {
	g.ancestorCalls++
	return g.inner.IsAncestor(ctx, dir, ancestor, descendant)
}

func (g *countingGit) FastForward(ctx context.Context, dir, remoteBranch string) error {
	return g.inner.FastForward(ctx, dir, remoteBranch)
}

func (g *countingGit) TreeSHA(ctx context.Context, root, commit string) (string, error) {
	return g.inner.TreeSHA(ctx, root, commit)
}

type countingState struct {
	inner     ports.StateStore
	loadCalls int
}

func (s *countingState) Lock(ctx context.Context) (func() error, error) { return s.inner.Lock(ctx) }
func (s *countingState) Load() (domain.PersistedState, error) {
	s.loadCalls++
	return s.inner.Load()
}
func (s *countingState) Save(st domain.PersistedState) error        { return s.inner.Save(st) }
func (s *countingState) Operation() (domain.Operation, bool, error) { return s.inner.Operation() }
func (s *countingState) RecordOperation(op domain.Operation) error {
	return s.inner.RecordOperation(op)
}
func (s *countingState) ClearOperation() error                     { return s.inner.ClearOperation() }
func (s *countingState) Journal() ([]domain.HistoryEntry, error)   { return s.inner.Journal() }
func (s *countingState) AppendJournal(e domain.HistoryEntry) error { return s.inner.AppendJournal(e) }

type instrumentedApp struct {
	h         *testsupport.Home
	app       *app.App
	scanner   *countingScanner
	git       *countingGit
	state     *countingState
	hashCalls int
}

func newInstrumentedMachine(t *testing.T, withV2 bool) *instrumentedApp {
	t.Helper()
	h := testsupport.NewHome(t)
	entries := graphtest.Machine(h)
	p := h.Paths()
	writeLockEntries(t, p.SkillsLockFile(), entries)

	gitFake := fakes.NewGit()
	clone, err := filepath.EvalSymlinks(h.Path(graphtest.KarpathyClone))
	must(t, err)
	gitFake.AddClone(clone, ports.CloneStatus{
		Remote: "https://github.com/multica-ai/andrej-karpathy-skills.git", Branch: "main",
		Upstream: "origin/main", Head: "1111111111111111111111111111111111111111", Clean: true,
	})

	files := fsadapter.NewFileOps(p.Guard())
	agents, err := data.LoadAgents(p, files)
	must(t, err)

	scanner := &countingScanner{inner: fsadapter.NewScanner(p.Guard()), storeDir: p.StoreDir()}
	cGit := &countingGit{inner: gitFake}
	cState := &countingState{inner: statefile.New(p)}
	lock := skillslock.New(p, files)

	inst := &instrumentedApp{h: h, scanner: scanner, git: cGit, state: cState}
	deps := app.Deps{
		Paths: p, Agents: agents, Files: files, Dirs: scanner,
		Lock: lock, State: cState, Settings: settings.New(p),
		GitHub: fakes.NewGitHub(), Git: cGit, Notifier: fakes.NewNotifier(),
		Background: fakes.NewBackgroundService(),
		Clock:      fakes.NewClock(time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)),
		HashDir: func(dir string) (treehash.Tree, error) {
			inst.hashCalls++
			return treehash.Dir(dir)
		},
	}
	if withV2 {
		deps.ManagedLock = lock
		deps.Links = fsadapter.NewLinkOps(p.Guard())
		deps.ProcDir = t.TempDir()
	}
	a, err := app.New(deps)
	must(t, err)
	inst.app = a
	return inst
}

func writeLockEntries(t *testing.T, lockFile string, entries []domain.LockEntry) {
	t.Helper()
	data := []byte("{\n  \"version\": 3,\n  \"skills\": {\n")
	for i, e := range entries {
		if i > 0 {
			data = append(data, ",\n"...)
		}
		line := `    "` + e.Name + `": {"source":"` + e.Source + `","sourceType":"` + e.SourceType + `","sourceUrl":"` + e.SourceURL + `","skillPath":"` + e.SkillPath + `","skillFolderHash":"` + e.SkillFolderHash + `"}`
		data = append(data, line...)
	}
	data = append(data, "\n  },\n  \"dismissed\": {}\n}\n"...)
	must(t, os.MkdirAll(filepath.Dir(lockFile), 0o755))
	must(t, os.WriteFile(lockFile, data, 0o644))
}

func TestLoadDashboardSingleObservationAndMatchesIndividualCalls(t *testing.T) {
	t.Run("with v2 ports runs single observation and matches individual calls", func(t *testing.T) {
		inst := newInstrumentedMachine(t, true)
		a := inst.app

		// Ignore one skill, disable one skill, and record one check failure result.
		_, err := a.SetSetting(app.KeyIgnore, "grill-with-docs", false)
		must(t, err)
		p, err := a.PlanDisable(bg, "archify")
		must(t, err)
		_, err = a.ApplyPlan(bg, p.Request, p.PlanID)
		must(t, err)

		// Baseline individual calls.
		wantSkills, err := a.Skills(bg)
		must(t, err)
		wantIgnored, err := a.Ignored(bg)
		must(t, err)
		wantParked, err := a.Parked()
		must(t, err)
		wantProject, err := a.ProjectSkills()
		must(t, err)
		wantVis, err := a.Visibility(bg)
		must(t, err)
		wantSightings, err := a.Sightings(bg)
		must(t, err)
		wantAgents, err := a.DetectedAgents(bg)
		must(t, err)
		wantCands, err := a.Candidates()
		must(t, err)
		wantLastCheck, err := a.LastSuccessfulCheck()
		must(t, err)
		wantUnchecked, err := a.UncheckedSkills(bg)
		must(t, err)
		wantHistory, err := a.History()
		must(t, err)
		wantOps := a.Operations(bg, wantHistory)
		wantSettings, err := a.Settings()
		must(t, err)
		wantBG, err := a.BackgroundStatus(bg)
		must(t, err)

		inst.scanner.storeHits = 0
		inst.git.describeCalls = 0
		inst.git.ancestorCalls = 0
		inst.state.loadCalls = 0
		inst.hashCalls = 0

		got, err := a.LoadDashboard(bg)
		must(t, err)

		// 1 observation = 1 inventory.Scan (1 store scan) + 1 graph.Build (1 store scan) = 2 storeHits.
		if inst.scanner.storeHits != 2 {
			t.Errorf("LoadDashboard storeHits = %d, want 2 (1 inventory.Scan + 1 graph.Build)", inst.scanner.storeHits)
		}
		if inst.git.describeCalls != 1 {
			t.Errorf("LoadDashboard git.Describe calls = %d, want 1 (one per clone in single scan)", inst.git.describeCalls)
		}
		if inst.state.loadCalls != 1 {
			t.Errorf("LoadDashboard State.Load calls = %d, want 1", inst.state.loadCalls)
		}

		if !reflect.DeepEqual(got.Skills, wantSkills) {
			t.Errorf("Skills mismatch:\n got: %+v\nwant: %+v", got.Skills, wantSkills)
		}
		if !reflect.DeepEqual(got.Ignored, wantIgnored) {
			t.Errorf("Ignored mismatch:\n got: %+v\nwant: %+v", got.Ignored, wantIgnored)
		}
		if !reflect.DeepEqual(got.Parked, wantParked) {
			t.Errorf("Parked mismatch:\n got: %+v\nwant: %+v", got.Parked, wantParked)
		}
		if !reflect.DeepEqual(got.ProjectSkills, wantProject) {
			t.Errorf("ProjectSkills mismatch")
		}
		if !reflect.DeepEqual(got.Visibility, wantVis) {
			t.Errorf("Visibility mismatch:\n got: %+v\nwant: %+v", got.Visibility, wantVis)
		}
		if !reflect.DeepEqual(got.Sightings, wantSightings) {
			t.Errorf("Sightings mismatch")
		}
		if !reflect.DeepEqual(got.DetectedAgents, wantAgents) {
			t.Errorf("DetectedAgents mismatch:\n got: %+v\nwant: %+v", got.DetectedAgents, wantAgents)
		}
		if !reflect.DeepEqual(got.Candidates, wantCands) {
			t.Errorf("Candidates mismatch")
		}
		if !got.LastCheck.Equal(wantLastCheck) {
			t.Errorf("LastCheck = %v, want %v", got.LastCheck, wantLastCheck)
		}
		if !reflect.DeepEqual(got.Unchecked, wantUnchecked) {
			t.Errorf("Unchecked mismatch:\n got: %+v\nwant: %+v", got.Unchecked, wantUnchecked)
		}
		if !reflect.DeepEqual(got.History, wantHistory) {
			t.Errorf("History mismatch")
		}
		if !reflect.DeepEqual(got.Operations, wantOps) {
			t.Errorf("Operations mismatch:\n got: %+v\nwant: %+v", got.Operations, wantOps)
		}
		if !reflect.DeepEqual(got.Settings, wantSettings) {
			t.Errorf("Settings mismatch")
		}
		if !reflect.DeepEqual(got.BackgroundStatus, wantBG) {
			t.Errorf("BackgroundStatus mismatch")
		}
	})

	t.Run("without v2 ports falls back gracefully with single inventory scan", func(t *testing.T) {
		inst := newInstrumentedMachine(t, false)
		inst.scanner.storeHits = 0

		got, err := inst.app.LoadDashboard(bg)
		must(t, err)

		if inst.scanner.storeHits != 1 {
			t.Errorf("LoadDashboard without v2 ports storeHits = %d, want 1", inst.scanner.storeHits)
		}
		if got.Visibility != nil || got.Sightings != nil {
			t.Errorf("expected nil Visibility/Sightings without v2 ports, got vis=%v sightings=%v", got.Visibility, got.Sightings)
		}
		if len(got.DetectedAgents.Detected) != 0 || len(got.DetectedAgents.Undetected) != 0 {
			t.Errorf("expected zero DetectedAgents without v2 ports, got %+v", got.DetectedAgents)
		}
		if len(got.Skills) == 0 {
			t.Error("expected Skills to be populated without v2 ports")
		}
	})
}

func TestPlanReusesGraphForDecorateAndAlwaysReobservesFresh(t *testing.T) {
	t.Run("PlanDisable reuses its observed graph for decorate reload", func(t *testing.T) {
		inst := newInstrumentedMachine(t, true)
		inst.scanner.storeHits = 0

		p, err := inst.app.PlanDisable(bg, "agent-browser")
		must(t, err)
		if !slices.Contains(p.Reload, "codex") {
			t.Fatalf("Reload = %v, want codex included from store reader check", p.Reload)
		}
		// One observation total: 1 inventory.Scan + 1 graph.Build = 2 storeHits (not 4).
		if inst.scanner.storeHits != 2 {
			t.Errorf("PlanDisable storeHits = %d, want 2 (reuse graph between planRaw and decorate)", inst.scanner.storeHits)
		}
	})

	t.Run("Plan always performs a fresh observation after LoadDashboard and ApplyPlan rejects stale plan", func(t *testing.T) {
		inst := newInstrumentedMachine(t, true)

		// First load dashboard snapshot.
		_, err := inst.app.LoadDashboard(bg)
		must(t, err)

		// Mutate disk after LoadDashboard: add a new symlink to agent-browser in kiro.
		inst.h.Symlink(".kiro/skills/agent-browser", "../../.agents/skills/agent-browser")

		inst.scanner.storeHits = 0
		p, err := inst.app.PlanDisable(bg, "agent-browser")
		must(t, err)
		if inst.scanner.storeHits != 2 {
			t.Errorf("PlanDisable after LoadDashboard storeHits = %d, want 2 (fresh observation)", inst.scanner.storeHits)
		}
		if !hasStep(p, "unlink", inst.h.Path(".kiro/skills/agent-browser")) {
			t.Fatalf("PlanDisable did not observe newly added kiro symlink; steps = %+v", p.Steps)
		}

		// Mutate disk again between Plan and ApplyPlan; ApplyPlan must reject with ErrPlanChanged.
		inst.h.Symlink(".config/devin/skills/agent-browser", "../../../.agents/skills/agent-browser")
		_, err = inst.app.ApplyPlan(bg, p.Request, p.PlanID)
		if !errors.Is(err, app.ErrPlanChanged) {
			t.Fatalf("ApplyPlan after external mutation = %v, want ErrPlanChanged", err)
		}
	})
}
