package tui

import (
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

var (
	benchViewSink string
	benchRowsSink int
)

func newBenchModel(b *testing.B) *Model {
	b.Helper()
	h := testsupport.NewHome(b)
	p := h.Paths()
	files := fsadapter.NewFileOps(p.Guard())
	clock := fakes.NewClock(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))

	a, err := app.New(app.Deps{
		Paths: p,
		Agents: []domain.AgentProfile{
			{ID: "claude-code", GlobalDir: ".claude/skills"},
			{ID: "codex", GlobalDir: ".codex/skills", ReadsUniversal: true},
			{ID: "pi", GlobalDir: ".pi/agent/skills"},
			{ID: "cursor", GlobalDir: ".cursor/skills", ReadsUniversal: true},
		},
		Files:      files,
		Dirs:       fsadapter.NewScanner(p.Guard()),
		Lock:       skillslock.New(p, files),
		State:      statefile.New(p),
		Settings:   settings.New(p),
		GitHub:     fakes.NewGitHub(),
		Git:        fakes.NewGit(),
		Notifier:   fakes.NewNotifier(),
		Background: fakes.NewBackgroundService(),
		Clock:      clock,
	})
	if err != nil {
		b.Fatalf("app.New: %v", err)
	}

	const totalSkills = 72
	skills := make([]domain.Skill, 0, totalSkills)
	visibility := make(map[string][]string, totalSkills)
	sightings := make(map[string][]app.Sighting, totalSkills)
	actions := make(map[string]app.SkillActions, totalSkills)

	for i := range totalSkills {
		name := fmt.Sprintf("skill-%02d", i)
		id := "lock:" + name
		state := domain.StateUpToDate
		var issues []domain.Issue
		if i%9 == 0 {
			state = domain.StateUpdateAvailable
		} else if i%11 == 0 {
			issues = []domain.Issue{domain.IssueLocallyModified}
		} else if i%13 == 0 {
			issues = []domain.Issue{domain.IssueBrokenLink}
		}
		skills = append(skills, domain.Skill{
			ID:          id,
			Name:        name,
			Aliases:     []string{"alias-" + name},
			Description: fmt.Sprintf("Synthetic benchmark skill %02d for TUI rendering", i),
			Origin: domain.Origin{
				Kind: domain.OriginLock,
				Lock: &domain.LockOrigin{
					Source:     fmt.Sprintf("acme/repo-%02d", i%6),
					SkillPath:  fmt.Sprintf("skills/%s/SKILL.md", name),
					FolderHash: fmt.Sprintf("%040x", i+1),
				},
			},
			Locations: []domain.Location{
				{AgentID: domain.StoreAgentID, Kind: domain.LocationReal, Path: ".agents/skills/" + name},
				{AgentID: "claude-code", Kind: domain.LocationSymlink, Path: ".claude/skills/" + name},
				{AgentID: "codex", Kind: domain.LocationSymlink, Path: ".codex/skills/" + name},
			},
			State:  state,
			Issues: issues,
		})
		visibility[id] = []string{"claude-code", "codex"}
		sightings[id] = []app.Sighting{
			{Harness: "claude-code", Kind: "link", Entry: ".claude/skills/" + name},
			{Harness: "codex", Kind: "direct", Entry: ".agents/skills/" + name},
		}
		actions[id] = app.SkillActions{Key: name, RemoveKey: name, Disable: true, Remove: true}
	}

	parked := make([]app.ParkedSkill, 0, 6)
	for i := range 6 {
		parked = append(parked, app.ParkedSkill{
			Key:       fmt.Sprintf("parked-%02d", i),
			Since:     clock.Now().Add(-time.Duration(i+1) * 24 * time.Hour),
			Harnesses: []string{"claude-code", "pi"},
			LockEntry: true,
		})
	}

	history := make([]domain.HistoryEntry, 0, 40)
	for i := range 40 {
		history = append(history, domain.HistoryEntry{
			SnapshotID: fmt.Sprintf("snap-%03d", i),
			Target:     fmt.Sprintf("lock:skill-%02d", i%totalSkills),
			Action:     domain.ActionApplied,
			At:         clock.Now().Add(-time.Duration(i+1) * time.Hour),
			FromSHA:    fmt.Sprintf("%040x", i+10),
			ToSHA:      fmt.Sprintf("%040x", i+20),
		})
	}

	candidates := make([]domain.UpdateCandidate, 0, 8)
	for i := range 8 {
		candidates = append(candidates, domain.UpdateCandidate{
			ID:       fmt.Sprintf("cand-%02d", i),
			Target:   fmt.Sprintf("lock:skill-%02d", i*9),
			FromSHA:  fmt.Sprintf("%040x", i+1),
			ToCommit: fmt.Sprintf("%040x", i+100),
			ToSHA:    fmt.Sprintf("%040x", i+200),
			State:    domain.CandidatePending,
		})
	}

	m := NewModel(a)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m.loaded = true
	m.skills = skills
	m.parked = parked
	m.visibility = visibility
	m.sightings = sightings
	m.actions = actions
	m.history = history
	m.candidates = candidates
	m.health = 2
	m.detectedAgents = app.AgentPresence{
		Detected: []string{"claude-code", "codex", "pi", "cursor"},
	}
	m.bgStatus = ports.BackgroundStatus{Installed: true, Enabled: false}
	m.refreshTables()
	return m
}

func BenchmarkRenderSkillsAndRefresh(b *testing.B) {
	b.Run("view_skills", func(b *testing.B) {
		m := newBenchModel(b)

		b.ReportAllocs()
		for b.Loop() {
			v := m.View()
			benchViewSink = v.Content
		}
	})

	b.Run("refresh_tables", func(b *testing.B) {
		m := newBenchModel(b)

		b.ReportAllocs()
		for b.Loop() {
			m.refreshTables()
			benchRowsSink = len(m.skillRows)
		}
	})

	b.Run("filter_and_view", func(b *testing.B) {
		m := newBenchModel(b)
		m.filterInput.SetValue("skill-0")

		b.ReportAllocs()
		for b.Loop() {
			m.refreshTables()
			v := m.View()
			benchRowsSink = len(m.skillRows)
			benchViewSink = v.Content
		}
	})
}
