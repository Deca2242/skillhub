package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

var s7Sizes = []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 30, Height: 20}}

func s7Frame(t *testing.T, m *Model, size tea.WindowSizeMsg) string {
	t.Helper()
	view := m.View()
	if !view.AltScreen {
		t.Error("responsive view must activate AltScreen")
	}
	out := ansi.Strip(view.Content)
	lines := strings.Split(out, "\n")
	if len(lines) > size.Height {
		t.Errorf("rendered %d lines, want at most %d", len(lines), size.Height)
	}
	for _, line := range lines {
		if width := ansi.StringWidth(line); width > size.Width {
			t.Errorf("rendered line of width %d, want at most %d: %q", width, size.Width, line)
			break
		}
	}
	return out
}

func TestS7ModalChoicesKeepCursorVisible(t *testing.T) {
	ids := make([]string, 32)
	agents := make([]app.AgentChoice, 32)
	paths := make([]string, 32)
	for i := range ids {
		ids[i] = fmt.Sprintf("item-%02d", i)
		agents[i] = app.AgentChoice{Harness: ids[i], Changeable: true}
		paths[i] = "/tmp/" + ids[i] + "/" + strings.Repeat("árbol", 24)
	}
	cases := []struct {
		name string
		open func(*Model)
		last string
		prev string
	}{
		{"agent filter", func(m *Model) {
			m.detectedAgents.Detected = ids
			m.detectedAgents.Undetected = []string{"missing"}
			m.Update(tea.KeyPressMsg{Code: 'g'})
		}, "> Item 31", "> Item 30"},
		{"agent checks", func(m *Model) {
			m.Update(choicesMsg{id: m.ask(), ch: app.AgentChoices{Key: "skill", Agents: agents, ReadStore: ids}})
		}, "> [ ] Item 31", "> [ ] Item 30"},
		{"ignored checks", func(m *Model) {
			m.settings.Ignore = ids
			m.screen = ScreenSettings
			m.settingsCursor = settingIgnored
			m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		}, "> [x] item-31", "> [x] item-30"},
		{"repair choice", func(m *Model) {
			m.screen = ScreenDoctor
			m.Update(repairsMsg{id: m.ask(), finding: app.Finding{Kind: "broken_link", Paths: paths},
				offer: app.Offer{Repairs: append(slices.Repeat([]string{"first-repair"}, 31), "last-repair")}})
		}, "> last-repair", "> first-repair"},
		{"canonical choice", func(m *Model) {
			m.screen = ScreenDoctor
			m.v2.finding = app.Finding{Kind: "homonyms", Paths: paths}
			m.Update(plannedMsg{id: m.ask(), req: app.Request{Action: app.ActionRepair}, err: app.ErrNeedsCanonical})
		}, "> /tmp/item-31", "> /tmp/item-30"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newS9Model(t, false)
			m.Update(s7Sizes[0])
			tc.open(m)
			if out := s7Frame(t, m, s7Sizes[0]); strings.Contains(out, tc.last) {
				t.Error("last choice was already selected before moving")
			}
			for range 34 {
				m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			}
			for _, size := range s7Sizes {
				m.Update(size)
				out := s7Frame(t, m, size)
				total := 32
				if tc.name == "agent filter" {
					total += 2 // the unfiltered choice and an agent that sees a fixture skill
				}
				if !strings.Contains(out, tc.last) || !strings.Contains(out, fmt.Sprintf(" de %d", total)) {
					t.Errorf("selected last choice or range is missing (width %d):\n%s", size.Width, out)
				}
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			if out := s7Frame(t, m, s7Sizes[1]); !strings.Contains(out, tc.prev) {
				t.Errorf("moving back did not show the previous selection:\n%s", out)
			}
		})
	}
}

func TestS7SkillDetailScrollsWithoutChangingDuringView(t *testing.T) {
	for _, size := range s7Sizes {
		t.Run(fmt.Sprint(size.Width), func(t *testing.T) {
			m := newS9Model(t, false)
			target := m.selectedSk.ID
			if row, ok := m.selectedRow(); ok {
				target = row.ID
			}
			m.sightings[target] = nil
			for i := range 40 {
				m.sightings[target] = append(m.sightings[target], app.Sighting{Harness: fmt.Sprintf("agent-%02d", i), Entry: strings.Repeat("árbol/", 15)})
			}
			m.Update(size)
			m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			first := s7Frame(t, m, size)
			if !strings.Contains(first, "Skill: skill-") || strings.Contains(first, "agent-39") {
				t.Error("detail did not open at the first page")
			}
			if got := m.View().Content; got != m.View().Content {
				t.Error("repeated rendering changed without Update")
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			down := s7Frame(t, m, size)
			if down == first || strings.Contains(down, "Skill: skill-") {
				t.Error("down did not scroll by one line")
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			if got := s7Frame(t, m, size); got != first {
				t.Error("up did not restore the first page")
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
			if got := s7Frame(t, m, size); got == first || got == down {
				t.Error("pgdown did not advance to the next page")
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
			if got := s7Frame(t, m, size); got != first {
				t.Error("pgup did not restore the first page")
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
			m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			if got := s7Frame(t, m, size); got != first {
				t.Error("reopening the detail did not reset scrolling")
			}
		})
	}
}

func TestS7IntervalEditKeepsInputAndHelpVisible(t *testing.T) {
	m := newS9Model(t, false)
	m.screen = ScreenSettings
	m.settings.Ignore = slices.Repeat([]string{"long-ignored-skill"}, 80)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(tea.KeyPressMsg{Code: '5', Text: "5"})
	for _, size := range s7Sizes {
		m.Update(size)
		if out := s7Frame(t, m, size); !strings.Contains(out, "Nuevo intervalo: 5") || !strings.Contains(out, "enter para guardar") {
			t.Errorf("interval input or its control hint is missing:\n%s", out)
		}
	}
}

func TestS7InstallReviewKeepsSummaryFilesAndControlsReachable(t *testing.T) {
	m := newS9Model(t, false)
	m.screen = ScreenInstall
	rev := app.Revision{Repo: "acme/" + strings.Repeat("repositorio", 18)}
	rev.Prepared.Resolved.Key = "s7-demo"
	rev.Prepared.Labels = []domain.Label{domain.LabelNewPermissions}
	files := make([]string, 40)
	for i := range files {
		files[i] = fmt.Sprintf("file-%02d.txt", i)
	}
	m.Update(s7Sizes[0])
	m.Update(resolvedMsg{id: m.ask(), rev: rev, review: strings.Join(files, "\n")})
	for _, size := range s7Sizes {
		m.Update(size)
		out := s7Frame(t, m, size)
		if !strings.Contains(out, "¿Instalar s7-demo?") || !strings.Contains(out, "enter") {
			t.Error("install summary or its control hint is missing")
		}
		for range 40 {
			m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
		}
		if out := s7Frame(t, m, size); !strings.Contains(out, files[len(files)-1]) {
			t.Error("could not scroll to the last installation file")
		}
		for range 40 {
			m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
		}
	}
}

func TestS7TechnicalPlanUsesTheSameNarrowWidth(t *testing.T) {
	m := newS9Model(t, false)
	m.Update(s7Sizes[1])
	m.showPlan(app.Proposal{PlanID: "plan-s7"})
	m.Update(tea.KeyPressMsg{Code: 'v'})
	firstWord, _, _ := strings.Cut(text.TUIDetailsHelp, " ")
	if out := s7Frame(t, m, s7Sizes[1]); !strings.Contains(out, firstWord) {
		t.Error("technical plan lost its scrolling controls")
	}
}
