package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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

func newS9Model(t *testing.T, withCatalog bool) *Model {
	t.Helper()
	h := testsupport.NewHome(t)
	p := h.Paths()
	files := fsadapter.NewFileOps(p.Guard())
	clock := fakes.NewClock(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))

	var cat ports.Catalog
	if withCatalog {
		fc := fakes.NewCatalog()
		entries := make([]ports.CatalogSkill, 0, 30)
		for i := range 30 {
			entries = append(entries, ports.CatalogSkill{
				ID:       fmt.Sprintf("acme/repo/skill-%02d", i),
				Source:   "acme/repo",
				SkillID:  fmt.Sprintf("skill-%02d", i),
				Name:     fmt.Sprintf("skill-%02d", i),
				Installs: 1000 - i,
			})
		}
		fc.Set("", entries...)
		cat = fc
	}

	a, err := app.New(app.Deps{
		Paths: p,
		Agents: []domain.AgentProfile{
			{ID: "claude-code", GlobalDir: ".claude/skills"},
			{ID: "codex", GlobalDir: ".codex/skills", ReadsUniversal: true},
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
		Catalog:    cat,
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	skills := make([]domain.Skill, 0, 30)
	visibility := make(map[string][]string, 30)
	sightings := make(map[string][]app.Sighting, 30)
	cands := make([]domain.UpdateCandidate, 0, 20)
	hist := make([]domain.HistoryEntry, 0, 25)
	findings := make([]app.Finding, 0, 20)
	for i := range 30 {
		id := fmt.Sprintf("lock:skill-%02d", i)
		skills = append(skills, domain.Skill{
			ID:     id,
			Name:   fmt.Sprintf("skill-%02d", i),
			Origin: domain.Origin{Kind: domain.OriginLock, Lock: &domain.LockOrigin{Source: "acme/repo"}},
			State:  domain.StateUpToDate,
		})
		visibility[id] = []string{"claude-code"}
		sightings[id] = []app.Sighting{{Harness: "claude-code", Kind: app.SightingViaLink}}
	}
	for i := range 20 {
		cands = append(cands, domain.UpdateCandidate{
			ID:       fmt.Sprintf("cand-%02d", i),
			Target:   fmt.Sprintf("lock:skill-%02d", i),
			FromSHA:  "1111111111",
			ToCommit: "2222222222",
			ToSHA:    "3333333333",
			State:    domain.CandidatePending,
		})
		findings = append(findings, app.Finding{
			ID:    fmt.Sprintf("finding-%02d", i),
			Kind:  "broken_link",
			Skill: fmt.Sprintf("lock:skill-%02d", i),
			Name:  fmt.Sprintf("skill-%02d", i),
		})
	}
	for i := range 25 {
		hist = append(hist, domain.HistoryEntry{
			SnapshotID: fmt.Sprintf("snap-%02d", i),
			Target:     fmt.Sprintf("lock:skill-%02d", i),
			Action:     domain.ActionApplied,
			At:         clock.Now(),
		})
	}

	m := NewModel(a)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m.loaded = true
	m.skills = skills
	m.visibility = visibility
	m.sightings = sightings
	m.candidates = cands
	m.history = hist
	m.v2.findings = findings
	m.v2.findingsLoaded = true
	m.refreshTables()
	m.refreshFindings()
	return m
}

func TestS9ViewDoesNotMutateScrollOrPagination(t *testing.T) {
	t.Run("docScroll", func(t *testing.T) {
		m := newS9Model(t, false)
		m.mode = modeSkillDocument
		m.docView = app.SkillDocument{
			SkillName: "alpha",
			Content:   strings.Repeat("Linea de documento para probar scroll.\n", 40),
		}
		m.docScroll = 999999
		_ = m.View()
		if m.docScroll != 999999 {
			t.Errorf("View mutated docScroll on long doc: got %d, want 999999", m.docScroll)
		}

		m.docView = app.SkillDocument{SkillName: "short", Content: "Una línea"}
		m.docScroll = 5
		_ = m.View()
		if m.docScroll != 5 {
			t.Errorf("View mutated docScroll on short doc: got %d, want 5", m.docScroll)
		}
	})

	t.Run("compareScroll", func(t *testing.T) {
		m := newS9Model(t, false)
		m.mode = modeCompareAgents
		m.compareA = "claude-code"
		m.compareB = "codex"
		m.compareScroll = 999999
		_ = m.View()
		if m.compareScroll != 999999 {
			t.Errorf("View mutated compareScroll: got %d, want 999999", m.compareScroll)
		}

		m.sightings = nil
		m.compareScroll = 4
		_ = m.View()
		if m.compareScroll != 4 {
			t.Errorf("View mutated compareScroll on short list: got %d, want 4", m.compareScroll)
		}
	})

	t.Run("skillCompScroll", func(t *testing.T) {
		m := newS9Model(t, false)
		m.mode = modeCompareSkills
		m.skillComp = app.SkillComparison{
			Name:  "alpha",
			Diffs: []app.FileDiff{{Path: "SKILL.md", Unified: strings.Repeat("+line\n", 40)}},
		}
		m.skillCompScroll = 999999
		_ = m.View()
		if m.skillCompScroll != 999999 {
			t.Errorf("View mutated skillCompScroll: got %d, want 999999", m.skillCompScroll)
		}

		m.skillComp = app.SkillComparison{Name: "short"}
		m.skillCompScroll = 3
		_ = m.View()
		if m.skillCompScroll != 3 {
			t.Errorf("View mutated skillCompScroll on short diff: got %d, want 3", m.skillCompScroll)
		}
	})

	t.Run("listTop", func(t *testing.T) {
		m := newS9Model(t, false)
		m.screen = ScreenSkills
		m.listTop = 99
		_ = m.View()
		if m.listTop != 99 {
			t.Errorf("View mutated listTop: got %d, want 99", m.listTop)
		}
	})

	t.Run("updatesTop", func(t *testing.T) {
		m := newS9Model(t, false)
		m.screen = ScreenUpdates
		m.updatesTop = 99
		_ = m.View()
		if m.updatesTop != 99 {
			t.Errorf("View mutated updatesTop: got %d, want 99", m.updatesTop)
		}
	})

	t.Run("historyTop", func(t *testing.T) {
		m := newS9Model(t, false)
		m.screen = ScreenHistory
		m.historyTop = 99
		_ = m.View()
		if m.historyTop != 99 {
			t.Errorf("View mutated historyTop: got %d, want 99", m.historyTop)
		}
	})

	t.Run("doctorTop", func(t *testing.T) {
		m := newS9Model(t, false)
		m.screen = ScreenDoctor
		m.v2.doctorTop = 99
		_ = m.View()
		if m.v2.doctorTop != 99 {
			t.Errorf("View mutated v2.doctorTop: got %d, want 99", m.v2.doctorTop)
		}
	})

	t.Run("catalogPage and catalogTop", func(t *testing.T) {
		m := newS9Model(t, true)
		m.screen = ScreenInstall
		entries := make([]app.CatalogEntry, 0, 25)
		for i := range 25 {
			entries = append(entries, app.CatalogEntry{
				Name:          fmt.Sprintf("cat-%02d", i),
				InstallSource: fmt.Sprintf("acme/repo/cat-%02d", i),
				Installable:   true,
			})
		}
		m.catalogLoaded = true
		m.catalogResult = app.CatalogResult{Entries: entries}
		m.catalogPage = 0
		m.catalogTop = 99
		_ = m.View()
		if m.catalogPage != 0 {
			t.Errorf("View mutated catalogPage: got %d, want 0", m.catalogPage)
		}
		if m.catalogTop != 99 {
			t.Errorf("View mutated catalogTop: got %d, want 99", m.catalogTop)
		}
	})
}

func TestS9UpdateClampsScrollAndPagination(t *testing.T) {
	t.Run("document end then up clamps in Update", func(t *testing.T) {
		m := newS9Model(t, false)
		m.mode = modeSkillDocument
		m.docView = app.SkillDocument{
			SkillName: "alpha",
			Content:   strings.Repeat("Linea de documento para probar scroll.\n", 40),
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
		endScroll := m.docScroll
		if endScroll <= 0 || endScroll >= 1_000_000 {
			t.Fatalf("docScroll after end = %d, want clamped positive value", endScroll)
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		if m.docScroll != endScroll-1 {
			t.Errorf("docScroll after up = %d, want %d", m.docScroll, endScroll-1)
		}
	})

	t.Run("compare agents end then up clamps in Update", func(t *testing.T) {
		m := newS9Model(t, false)
		m.mode = modeCompareAgents
		m.compareA = "claude-code"
		m.compareB = "codex"
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
		endScroll := m.compareScroll
		if endScroll <= 0 || endScroll >= 1_000_000 {
			t.Fatalf("compareScroll after end = %d, want clamped positive value", endScroll)
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		if m.compareScroll != endScroll-1 {
			t.Errorf("compareScroll after up = %d, want %d", m.compareScroll, endScroll-1)
		}
	})

	t.Run("compare skills end then up clamps in Update", func(t *testing.T) {
		m := newS9Model(t, false)
		m.mode = modeCompareSkills
		m.skillComp = app.SkillComparison{
			Name:  "alpha",
			Diffs: []app.FileDiff{{Path: "SKILL.md", Unified: strings.Repeat("+line\n", 40)}},
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
		endScroll := m.skillCompScroll
		if endScroll <= 0 || endScroll >= 1_000_000 {
			t.Fatalf("skillCompScroll after end = %d, want clamped positive value", endScroll)
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		if m.skillCompScroll != endScroll-1 {
			t.Errorf("skillCompScroll after up = %d, want %d", m.skillCompScroll, endScroll-1)
		}
	})

	t.Run("catalogPage computed on load and resize", func(t *testing.T) {
		m := newS9Model(t, true)
		m.screen = ScreenInstall
		entries := make([]app.CatalogEntry, 0, 25)
		for i := range 25 {
			entries = append(entries, app.CatalogEntry{Name: fmt.Sprintf("cat-%02d", i), Installable: true})
		}
		m.Update(catalogLoadedMsg{seq: m.catalogSeq, result: app.CatalogResult{Entries: entries}})
		if m.catalogPage <= 1 {
			t.Fatalf("catalogPage after load = %d, want > 1", m.catalogPage)
		}
		prevPage := m.catalogPage
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
		if m.catalogPage <= prevPage {
			t.Errorf("catalogPage after taller resize = %d, want > %d", m.catalogPage, prevPage)
		}
	})
}

func TestS9ClipCompareLineANSIAndUTF8(t *testing.T) {
	cases := []struct {
		name string
		in   string
		maxW int
	}{
		{name: "utf8 accented and inverted", in: "Diseño ágil ñandú ¿listo?", maxW: 12},
		{name: "ansi colored string", in: "\x1b[31mrojo-muy-largo\x1b[0m", maxW: 8},
		{name: "width one", in: "áéí", maxW: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := clipCompareLine(tc.in, tc.maxW)
			if !utf8.ValidString(got) {
				t.Errorf("clipCompareLine(%q, %d) produced invalid UTF-8: %q", tc.in, tc.maxW, got)
			}
			if w := lipgloss.Width(got); w > tc.maxW {
				t.Errorf("clipCompareLine(%q, %d) width = %d, want <= %d (%q)", tc.in, tc.maxW, w, tc.maxW, got)
			}
			if strings.Contains(tc.in, "\x1b[31m") {
				if strings.Contains(got, "\x1b[0") && !strings.Contains(got, "\x1b[0m") {
					t.Errorf("clipCompareLine corrupted ANSI reset sequence: %q", got)
				}
			}
		})
	}
}
