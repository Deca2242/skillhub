package tui_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// addWeightSkill writes a global skill into the store with the given SKILL.md
// content and links it into the specified agent directories.
func addWeightSkill(mc *machine, name, description, body string, agentDirs ...string) {
	mc.t.Helper()
	skillMD := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n%s\n", name, description, body)
	storeDir := filepath.Join(".agents/skills", name)
	mc.h.WriteFile(filepath.Join(storeDir, "SKILL.md"), skillMD)
	target := mc.h.Path(storeDir)
	for _, dir := range agentDirs {
		mc.h.Symlink(filepath.Join(dir, name), target)
	}
}

func setupWeightSimilarMachine(t *testing.T) *machine {
	t.Helper()
	mc := newMachine(t)
	// Two overlapping global skills seen by both claude-code and codex (universal).
	addWeightSkill(mc, "pg-audit",
		"Audits PostgreSQL database queries, indexes, schemas, and slow SQL performance bottlenecks",
		strings.Repeat("postgres audit query index schema details ", 12),
		".claude/skills")
	addWeightSkill(mc, "pg-check",
		"Checks PostgreSQL database queries, indexes, schemas, and slow SQL performance issues",
		strings.Repeat("postgres check query index schema details ", 4),
		".claude/skills")
	// A heavy skill with long description and long SKILL.md body.
	addWeightSkill(mc, "heavy-skill",
		"Comprehensive workflow orchestrator for multi-step distributed deployment pipelines across Kubernetes clusters with automated rollback verification, canary analysis, telemetry dashboards, secret rotation, and incident response playbooks.",
		strings.Repeat("heavy deployment workflow details line content ", 200),
		".claude/skills")
	// A light skill with short description and short body.
	addWeightSkill(mc, "light-skill",
		"Tiny helper",
		"Short body.",
		".claude/skills")
	return mc
}

// unreadableFileOps wraps ports.FileOps and fails reads of target's SKILL.md
// so inventory leaves SkillMDRunes at 0 and the skill's weight is unknown.
type unreadableFileOps struct {
	ports.FileOps
	target string
}

func (u unreadableFileOps) matches(path string) bool {
	return filepath.Base(path) == "SKILL.md" && filepath.Base(filepath.Dir(path)) == u.target
}

func (u unreadableFileOps) ReadFile(path string) ([]byte, error) {
	if u.matches(path) {
		return nil, errors.New("permission denied")
	}
	return u.FileOps.ReadFile(path)
}

func (u unreadableFileOps) ReadRegularFile(path string, maxBytes int64) ([]byte, error) {
	if u.matches(path) {
		return nil, errors.New("permission denied")
	}
	return u.FileOps.ReadRegularFile(path, maxBytes)
}

func withUnreadableSkill(mc *machine, target string) {
	prev := mc.deps
	mc.deps = func(d *app.Deps) {
		if prev != nil {
			prev(d)
		}
		d.Files = unreadableFileOps{FileOps: d.Files, target: target}
	}
}

func listOrderOf(t *testing.T, scr string) []string {
	t.Helper()
	var out []string
	for _, l := range strings.Split(scr, "\n") {
		left, _, _ := strings.Cut(l, "││")
		left = strings.TrimSpace(strings.TrimPrefix(left, "│"))
		for _, icon := range []string{"● ", "↑ ", "○ ", "⚠ ", "- "} {
			if rest, ok := strings.CutPrefix(left, icon); ok {
				fields := strings.Fields(rest)
				if len(fields) > 0 {
					out = append(out, fields[0])
				}
				break
			}
		}
	}
	return out
}

func moveToRowContaining(t *testing.T, m *tui.Model, needle string) {
	t.Helper()
	pressRun(m, "home")
	for range m.RowCountForTest() + 10 {
		panel := panelTitleOf(screen(m))
		if strings.Contains(panel, needle) {
			return
		}
		pressRun(m, "down")
	}
	t.Fatalf("could not move cursor to row %q:\n%s", needle, screen(m))
}

func panelTitleOf(scr string) string {
	lines := strings.Split(scr, "\n")
	// On side-by-side layout the panel title is the first line after ││.
	for _, l := range lines {
		if _, right, ok := strings.Cut(l, "││"); ok {
			return strings.TrimSpace(strings.TrimSuffix(right, "│"))
		}
	}
	// On stacked layout the panel is the second framed box.
	boxes := 0
	for _, l := range lines {
		if strings.HasPrefix(l, "╭") {
			boxes++
			continue
		}
		if boxes == 2 && strings.HasPrefix(l, "│ ") {
			return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(l, "│ "), "│"))
		}
	}
	return ""
}

func TestWeightSortTogglesOrderAndShowsEstimates(t *testing.T) {
	mc := setupWeightSimilarMachine(t)
	a := mc.newApp()
	// Disable a skill so there is a parked row with unknown weight in the list.
	mc.approve(a, app.Request{Action: app.ActionDisable, Key: "agent-browser"})
	m := openListSized(t, a, 100, 120)
	beforeOrder := listOrderOf(t, screen(m))
	if len(beforeOrder) == 0 {
		t.Fatalf("empty list:\n%s", screen(m))
	}

	// Move cursor to light-skill without changing the search filter.
	moveToRowContaining(t, m, "light-skill")
	selectedID := m.SelectedIDForTest()

	// Press y to sort by weight.
	pressRun(m, "y")
	sortedScreen := screen(m)
	if !strings.Contains(sortedScreen, "por peso (estimado)") {
		t.Errorf("sorted screen lacks title %q:\n%s", "por peso (estimado)", sortedScreen)
	}
	if !strings.Contains(sortedScreen, "siempre ≈ ") || !strings.Contains(sortedScreen, "completa ≈ ") {
		t.Errorf("sorted rows lack always/full estimates:\n%s", sortedScreen)
	}
	if !strings.Contains(sortedScreen, "siempre desconocido") || !strings.Contains(sortedScreen, "completa desconocido") {
		t.Errorf("unknown weight must be written as desconocido, never 0:\n%s", sortedScreen)
	}
	if strings.Contains(sortedScreen, "siempre ≈ 0 ") || strings.Contains(sortedScreen, "completa ≈ 0\n") {
		t.Errorf("unknown weight rendered as zero:\n%s", sortedScreen)
	}

	afterOrder := listOrderOf(t, sortedScreen)
	heavyIdx := slices.Index(afterOrder, "heavy-skill")
	lightIdx := slices.Index(afterOrder, "light-skill")
	parkedIdx := slices.Index(afterOrder, "agent-browser")
	if heavyIdx < 0 || lightIdx < 0 || parkedIdx < 0 {
		t.Fatalf("missing expected skills in order %v", afterOrder)
	}
	if heavyIdx >= lightIdx {
		t.Errorf("heavy-skill (%d) should appear before light-skill (%d) in %v", heavyIdx, lightIdx, afterOrder)
	}
	if parkedIdx <= lightIdx {
		t.Errorf("unknown-weight agent-browser (%d) should appear after known light-skill (%d) in %v", parkedIdx, lightIdx, afterOrder)
	}

	// Selection preserved after sorting.
	if m.SelectedIDForTest() != selectedID {
		t.Errorf("selection changed on sort: got %q, want %q", m.SelectedIDForTest(), selectedID)
	}

	// Press y again to return to previous order, still keeping selection.
	pressRun(m, "y")
	restoredScreen := screen(m)
	if strings.Contains(restoredScreen, "por peso (estimado)") {
		t.Errorf("second y should remove weight title:\n%s", restoredScreen)
	}
	restoredOrder := listOrderOf(t, restoredScreen)
	if !slices.Equal(restoredOrder, beforeOrder) {
		t.Errorf("order after second y = %v, want %v", restoredOrder, beforeOrder)
	}
	if m.SelectedIDForTest() != selectedID {
		t.Errorf("selection changed when restoring order: got %q, want %q", m.SelectedIDForTest(), selectedID)
	}
}

func TestWeightSortPreservesFiltersSearchFoldedThemesAndView(t *testing.T) {
	mc := setupWeightSimilarMachine(t)
	m := openSized(t, mc.newApp(), 100, 120)

	// Verify themed view starts on themes.
	if !strings.Contains(screen(m), "▾ ") {
		t.Fatalf("expected themed view initially:\n%s", screen(m))
	}

	// Apply state filter (FilterActive = 1 press of f).
	pressRun(m, "f")
	// Apply search for "pg-".
	pressRun(m, "/")
	for _, r := range "pg-" {
		pressRun(m, string(r))
	}
	pressRun(m, "enter")
	// Fold the theme header holding pg-audit/pg-check, then check selection on the header.
	pressRun(m, "home")
	pressRun(m, "space")
	if !strings.Contains(screen(m), "▸ ") {
		t.Fatalf("expected a folded theme header:\n%s", screen(m))
	}
	beforeCount := m.RowCountForTest()
	beforeScr := screen(m)

	// Toggle weight sort on and off while the theme is folded.
	pressRun(m, "y")
	sortedScr := screen(m)
	if !strings.Contains(sortedScr, "por peso (estimado)") {
		t.Errorf("sorted themed screen lacks por peso (estimado):\n%s", sortedScr)
	}
	if !strings.Contains(sortedScr, "activas") {
		t.Errorf("sorted screen lost active filter title:\n%s", sortedScr)
	}
	if !strings.Contains(sortedScr, "▸ ") {
		t.Errorf("sorted screen lost folded theme:\n%s", sortedScr)
	}
	if !strings.Contains(sortedScr, "pg-") {
		t.Errorf("sorted screen lost search query:\n%s", sortedScr)
	}
	if m.RowCountForTest() != beforeCount {
		t.Errorf("row count changed: got %d, want %d", m.RowCountForTest(), beforeCount)
	}

	// Unfold, select pg-check, and verify selection preserved across y toggles.
	pressRun(m, "space")
	moveToRowContaining(t, m, "pg-check")
	selectedID := m.SelectedIDForTest()
	pressRun(m, "y")
	if m.SelectedIDForTest() != selectedID {
		t.Errorf("selected ID changed on restore: got %q, want %q", m.SelectedIDForTest(), selectedID)
	}
	afterScr := screen(m)
	if !strings.Contains(afterScr, "activas") {
		t.Errorf("restored screen lost active filter:\n%s", afterScr)
	}
	if !strings.Contains(afterScr, "▾ ") && !strings.Contains(beforeScr, "▸ ") {
		t.Errorf("view mode changed after y toggle")
	}
}

func TestAgentFilterShowsEstimatedWeightAndWarningsWithoutCrossAgentTotal(t *testing.T) {
	mc := setupWeightSimilarMachine(t)
	// Make one skill unreadable to trigger unmeasured warning.
	withUnreadableSkill(mc, "archify")
	a := mc.newApp()
	snap, err := a.LoadDashboard(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var claudeW app.AgentWeight
	for _, aw := range snap.Weights.Agents {
		if aw.Agent == "claude-code" {
			claudeW = aw
		}
	}

	m := openSized(t, a, 100, 40)
	pressRun(m, "g")
	allScreen := screen(m)
	if strings.Contains(allScreen, "Total de todos") || strings.Contains(allScreen, "total entre agentes") {
		t.Errorf("agent view must never show a cross-agent total:\n%s", allScreen)
	}

	// Highlight Claude Code and check AgentWeightLines output.
	moveTo(t, m, "Claude Code")
	claudeScreen := screen(m)
	wantLines := text.AgentWeightLines("Claude Code", claudeW)
	for _, l := range wantLines {
		if !strings.Contains(claudeScreen, strings.TrimSpace(l)) {
			t.Errorf("agent view for Claude Code lacks AgentWeightLines line %q:\n%s", l, claudeScreen)
		}
	}
	if !strings.Contains(claudeScreen, "estimado") {
		t.Errorf("agent view lacks estimado marker:\n%s", claudeScreen)
	}
	if claudeW.Unmeasured > 0 && !strings.Contains(claudeScreen, "Sin medir") {
		t.Errorf("agent view lacks unmeasured warning:\n%s", claudeScreen)
	}

	// Highlight an unconfirmed agent (e.g. Cursor or Droid) and check unconfirmed rule warning.
	moveTo(t, m, "Droid")
	droidScreen := screen(m)
	if !strings.Contains(droidScreen, "Regla sin confirmar") {
		t.Errorf("agent view for Droid lacks unconfirmed rule warning:\n%s", droidScreen)
	}
}

func TestSkillPanelShowsSimilarLinesInformationalOnly(t *testing.T) {
	mc := setupWeightSimilarMachine(t)
	m := openSized(t, mc.newApp(), 100, 40)
	selectSkill(t, m, "pg-audit")
	got := flat(screen(m))
	if !strings.Contains(got, "Se parece a: pg-check") {
		t.Errorf("panel lacks similar skill line:\n%s", got)
	}
	if !strings.Contains(got, "Motivo: ambas hablan de") {
		t.Errorf("panel lacks similarity reason:\n%s", got)
	}
	for _, forbid := range []string{"quitar", "borrar", "eliminar la parecida", "remove"} {
		if strings.Contains(strings.ToLower(got), "sugiere "+forbid) || strings.Contains(strings.ToLower(got), "propone "+forbid) {
			t.Errorf("similar notice must be informational only, found %q:\n%s", forbid, got)
		}
	}
}

func TestSimilarFilterInFCyclesAndKeepsExistingFilters(t *testing.T) {
	mc := setupWeightSimilarMachine(t)
	mc.ignore(mc.newApp(), "humanizer")
	m := openSized(t, mc.newApp(), 100, 40)
	total := m.RowCountForTest()

	// Existing 5 filters unchanged.
	pressRun(m, "f") // activas
	if !strings.Contains(screen(m), "activas") {
		t.Errorf("1st f should be activas")
	}
	pressRun(m, "f") // desactivadas
	if !strings.Contains(screen(m), "desactivadas") {
		t.Errorf("2nd f should be desactivadas")
	}
	pressRun(m, "f") // con problemas
	if !strings.Contains(screen(m), "con problemas") {
		t.Errorf("3rd f should be con problemas")
	}
	pressRun(m, "f") // con actualización
	if !strings.Contains(screen(m), "con actualización") {
		t.Errorf("4th f should be con actualización")
	}
	pressRun(m, "f") // ignoradas
	if !strings.Contains(screen(m), "ignoradas") || m.RowCountForTest() != 1 {
		t.Errorf("5th f should be ignoradas with 1 row, got %d:\n%s", m.RowCountForTest(), screen(m))
	}

	// 6th press: parecidas.
	pressRun(m, "f")
	simScr := screen(m)
	if !strings.Contains(simScr, "parecidas") {
		t.Errorf("6th f should be parecidas:\n%s", simScr)
	}
	if !strings.Contains(simScr, "pg-audit") || !strings.Contains(simScr, "pg-check") {
		t.Errorf("parecidas filter missing overlapping skills:\n%s", simScr)
	}
	if m.RowCountForTest() != 2 {
		t.Errorf("parecidas filter shows %d rows, want 2:\n%s", m.RowCountForTest(), simScr)
	}

	// 7th press: back to All.
	pressRun(m, "f")
	if m.RowCountForTest() != total {
		t.Errorf("7th f should return to all (%d rows), got %d", total, m.RowCountForTest())
	}
}

func TestMissingOrPendingDataNeverShownAsNoneOrZero(t *testing.T) {
	t.Run("incomplete read does not say no similar skills found", func(t *testing.T) {
		mc := newMachine(t)
		mc.dirs = func(base ports.SkillDirScanner) ports.SkillDirScanner {
			return failingSkillScanner{SkillDirScanner: base, err: errors.New("permission denied")}
		}
		m := openSized(t, mc.newApp(), 100, 30)
		for range 6 {
			pressRun(m, "f")
		}
		scr := screen(m)
		if strings.Contains(scr, text.SimilarNone) {
			t.Errorf("incomplete read must not claim %q:\n%s", text.SimilarNone, scr)
		}
	})

	t.Run("recover screen never claims none or zero weight", func(t *testing.T) {
		mc := newMachine(t)
		a := mc.newApp()
		mc.pendingV2()
		m := openSized(t, a, 100, 30)
		scr := screen(m)
		if strings.Contains(scr, text.SimilarNone) || strings.Contains(scr, "siempre ≈ 0") {
			t.Errorf("recover screen must not claim none or zero weight:\n%s", scr)
		}
	})

	t.Run("clean machine with no similar skills shows SimilarNone on filter", func(t *testing.T) {
		mc := newMachine(t)
		m := openSized(t, mc.newApp(), 100, 30)
		for range 6 {
			pressRun(m, "f")
		}
		scr := screen(m)
		if !strings.Contains(scr, text.SimilarNone) {
			t.Errorf("expected %q on clean machine with no similar skills:\n%s", text.SimilarNone, scr)
		}
	})
}

type failingSkillScanner struct {
	ports.SkillDirScanner
	err error
}

func (f failingSkillScanner) Scan(root string) ([]ports.DirEntry, error) {
	if strings.Contains(root, filepath.FromSlash(graphtest.KarpathyClone)) {
		return nil, f.err
	}
	return f.SkillDirScanner.Scan(root)
}

func TestHelpAndFooterAnnounceWeightKeyAt80Cols(t *testing.T) {
	for _, lang := range []string{"es", "en"} {
		t.Run(lang, func(t *testing.T) {
			if lang == "en" {
				useEnglish(t)
			}
			mc := setupWeightSimilarMachine(t)
			m := openSized(t, mc.newApp(), 80, 24)
			scr := screen(m)
			wantKey := "y peso"
			if lang == "en" {
				wantKey = "y weight"
			}
			if !strings.Contains(scr, wantKey) {
				t.Errorf("footer lacks %q:\n%s", wantKey, scr)
			}
			for _, line := range strings.Split(scr, "\n") {
				if w := ansi.StringWidth(line); w > 80 {
					t.Errorf("line exceeds 80 columns (%d): %q", w, line)
				}
			}

			pressRun(m, "?")
			help := screen(m)
			if !strings.Contains(flat(help), wantKey) {
				t.Errorf("help lacks %q:\n%s", wantKey, help)
			}
			if n := len(strings.Split(strings.TrimRight(help, "\n"), "\n")); n > 24 {
				t.Errorf("help takes %d lines (>24) at 80x24:\n%s", n, help)
			}
			for _, line := range strings.Split(help, "\n") {
				if w := ansi.StringWidth(line); w > 80 {
					t.Errorf("help line exceeds 80 columns (%d): %q", w, line)
				}
			}
		})
	}
}

var codexEstimateRE = regexp.MustCompile(`(Codex \(\d+\) · (?:siempre|always) ≈ )\d+`)

func TestGoldenWeightAndSimilar(t *testing.T) {
	for _, lang := range []string{"es", "en"} {
		for _, width := range []int{80, 100} {
			t.Run(fmt.Sprintf("%s_WeightList%d", lang, width), func(t *testing.T) {
				if lang == "en" {
					useEnglish(t)
				}
				mc := setupWeightSimilarMachine(t)
				a := mc.newApp()
				mc.approve(a, app.Request{Action: app.ActionDisable, Key: "agent-browser"})
				m := openListSized(t, a, width, 30)
				pressRun(m, "y")
				moveToRowContaining(t, m, "pg-audit")
				teatest.RequireEqualOutput(t, stable(mc, screen(m)))
			})
			t.Run(fmt.Sprintf("%s_AgentWeight%d", lang, width), func(t *testing.T) {
				if lang == "en" {
					useEnglish(t)
				}
				mc := setupWeightSimilarMachine(t)
				m := openSized(t, mc.newApp(), width, 30)
				pressRun(m, "g")
				moveTo(t, m, "Claude Code")
				// Codex's always-loaded estimate depends on the length of the
				// temp home path, so mask only its numeric value for determinism.
				got := codexEstimateRE.ReplaceAllString(screen(m), "${1}<CODEX>")
				teatest.RequireEqualOutput(t, stable(mc, got))
			})
			t.Run(fmt.Sprintf("%s_SimilarFilter%d", lang, width), func(t *testing.T) {
				if lang == "en" {
					useEnglish(t)
				}
				mc := setupWeightSimilarMachine(t)
				m := openSized(t, mc.newApp(), width, 30)
				for range 6 {
					pressRun(m, "f")
				}
				moveToRowContaining(t, m, "pg-audit")
				teatest.RequireEqualOutput(t, stable(mc, screen(m)))
			})
		}
	}
	// Clean up unused import check.
	_ = os.DevNull
}
