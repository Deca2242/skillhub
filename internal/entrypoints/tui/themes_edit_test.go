package tui_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/insight"
)

// The correction of the themes of a skill in the TUI (docs/design-v3.md 5.5,
// 5.7, S4 of odd/tasks/beta-insights-plan.md): t opens one check box per theme.

// skillsHash is the hash of everything under the home except skillhub's own
// state and cache: skill folders, links and the skills lock.
func skillsHash(t *testing.T, mc *machine) string {
	t.Helper()
	own := []string{mc.p.StateDir(), mc.p.CacheDir()}
	sum := sha256.New()
	err := filepath.WalkDir(mc.h.Root(), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if slices.Contains(own, p) {
			return filepath.SkipDir
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		// A parent of skillhub's own directories appears with them.
		if info.IsDir() && slices.ContainsFunc(own, func(o string) bool { return strings.HasPrefix(o, p+string(filepath.Separator)) }) {
			return nil
		}
		line := p + " " + info.Mode().String()
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			line += " -> " + target
		case info.Mode().IsRegular():
			data, _ := os.ReadFile(p)
			s := sha256.Sum256(data)
			line += " " + hex.EncodeToString(s[:])
		}
		sum.Write([]byte(line + "\n"))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func underThemes(t *testing.T, m *tui.Model, skill string) []string {
	t.Helper()
	var labels []string
	for _, g := range themeGroupsOf(t, screen(m)) {
		if slices.Contains(g.skills, skill) {
			labels = append(labels, g.label)
		}
	}
	return labels
}

func insightsJSON(mc *machine) string {
	data, _ := os.ReadFile(mc.p.InsightsFile())
	return string(data)
}

// openGoTesting is the themed Skills tab on go-testing, whose theme by the rules
// is Pruebas, with t pressed.
func openGoTesting(t *testing.T) (*machine, *tui.Model) {
	t.Helper()
	mc := newMachine(t)
	addRealisticSkills(mc)
	m := openSized(t, mc.newApp(), 140, 120)
	selectSkill(t, m, "go-testing")
	return mc, m
}

// t opens the boxes with the skill's themes marked; space marks, enter saves:
// the skill goes under its new theme, has the mark, and the panel says so.
func TestTOpensTheBoxesAndEnterSavesTheCorrection(t *testing.T) {
	mc, m := openGoTesting(t)
	if got := underThemes(t, m, "go-testing"); len(got) == 0 || !slices.Contains(got, "Pruebas") {
		t.Fatalf("go-testing is under %v before the correction, want Pruebas", got)
	}

	pressRun(m, "t")
	scr := screen(m)
	for _, want := range []string{"go-testing · ¿En qué temas va?", "[x] Pruebas", "[ ] Diseño e interfaz", "[ ] Seguridad"} {
		if !strings.Contains(scr, want) {
			t.Errorf("the boxes lack %q:\n%s", want, scr)
		}
	}
	if !strings.Contains(scr, text.TUIKeysEditThemes) {
		t.Errorf("the footer lacks %q:\n%s", text.TUIKeysEditThemes, scr)
	}

	pressRun(m, "space") // the cursor starts on the first theme, Diseño e interfaz
	if !strings.Contains(screen(m), "> [x] Diseño e interfaz") {
		t.Fatalf("space did not mark the theme under the cursor:\n%s", screen(m))
	}
	pressRun(m, "enter")
	if strings.Contains(screen(m), "¿En qué temas va?") {
		t.Fatalf("enter did not close the boxes:\n%s", screen(m))
	}

	if got := underThemes(t, m, "go-testing"); !slices.Equal(got, []string{"Diseño e interfaz", "Pruebas"}) && !slices.Equal(got, []string{"Pruebas", "Diseño e interfaz"}) {
		t.Errorf("go-testing is under %v after the correction, want Diseño e interfaz and Pruebas", got)
	}
	if !strings.Contains(screen(m), "go-testing "+text.TUICorrectedMark) {
		t.Errorf("the corrected skill has no mark:\n%s", screen(m))
	}
	panel := flatSkillPanel(screen(m))
	if !strings.Contains(panel, "Clasificación: corregida por ti") || strings.Contains(panel, text.TUIStaleNote) {
		t.Errorf("the panel after the correction:\n%s", panel)
	}
	if j := insightsJSON(mc); !strings.Contains(j, `"themes_source": "user"`) || !strings.Contains(j, `"design"`) || !strings.Contains(j, `"testing"`) {
		t.Errorf("insights.json after saving:\n%s", j)
	}
}

// Nothing is saved without a theme: enter with every box empty says so, keeps
// the boxes open and writes nothing.
func TestTheCorrectionCannotBeSavedWithoutThemes(t *testing.T) {
	mc, m := openGoTesting(t)
	pressRun(m, "t")
	// Unmark every box the rules marked, walking the list once.
	for range len(insight.Themes()) {
		for _, l := range strings.Split(screen(m), "\n") {
			if strings.Contains(l, "> [x]") {
				pressRun(m, "space")
				break
			}
		}
		pressRun(m, "down")
	}
	if strings.Contains(screen(m), "[x]") {
		t.Fatalf("a box is still marked:\n%s", screen(m))
	}
	pressRun(m, "enter")
	scr := screen(m)
	if !strings.Contains(scr, "¿En qué temas va?") {
		t.Errorf("enter with no theme closed the boxes:\n%s", scr)
	}
	if !strings.Contains(scr, text.TUIThemesNeedOne) {
		t.Errorf("no explanation:\n%s", scr)
	}
	if _, err := os.Stat(mc.p.InsightsFile()); !os.IsNotExist(err) {
		t.Errorf("insights.json exists after a refused save: %v", err)
	}
}

// esc cancels without writing; a goes back to the automatic themes and removes
// the correction.
func TestEscCancelsAndAGoesBackToAutomatic(t *testing.T) {
	mc, m := openGoTesting(t)
	pressRun(m, "t")
	pressRun(m, "space")
	pressRun(m, "esc")
	if _, err := os.Stat(mc.p.InsightsFile()); !os.IsNotExist(err) {
		t.Fatalf("esc wrote insights.json: %v", err)
	}
	if strings.Contains(screen(m), "¿En qué temas va?") || strings.Contains(screen(m), text.TUICorrectedMark) {
		t.Errorf("esc left something behind:\n%s", screen(m))
	}

	pressRun(m, "t")
	pressRun(m, "space")
	pressRun(m, "enter")
	if !strings.Contains(screen(m), "go-testing "+text.TUICorrectedMark) {
		t.Fatalf("no correction to go back from:\n%s", screen(m))
	}
	pressRun(m, "t")
	pressRun(m, "a")
	scr := screen(m)
	if strings.Contains(scr, text.TUICorrectedMark) || strings.Contains(scr, "¿En qué temas va?") {
		t.Errorf("a did not go back to automatic:\n%s", scr)
	}
	if got := underThemes(t, m, "go-testing"); !slices.Equal(got, []string{"Pruebas"}) {
		t.Errorf("go-testing is under %v, want only the rules' Pruebas", got)
	}
	if strings.Contains(insightsJSON(mc), "go-testing") {
		t.Errorf("the correction is still in insights.json:\n%s", insightsJSON(mc))
	}
}

// The correction outlives a change of the skill's content: it is shown, with
// the note that it may be out of date.
func TestTheCorrectionSurvivesAChangeOfContentAsStale(t *testing.T) {
	mc, m := openGoTesting(t)
	pressRun(m, "t")
	pressRun(m, "space")
	pressRun(m, "enter")

	mc.h.WriteFile(".agents/skills/go-testing/SKILL.md", goTestingSkillMD+"\nMore text.\n")
	pressRun(m, "ctrl+r")
	if got := underThemes(t, m, "go-testing"); !slices.Contains(got, "Diseño e interfaz") {
		t.Errorf("the correction was lost after the change: %v", got)
	}
	if panel := flatSkillPanel(screen(m)); !strings.Contains(panel, "Clasificación: corregida por ti (puede estar desactualizado)") {
		t.Errorf("the panel lacks the stale note:\n%s", panel)
	}
	if !strings.Contains(insightsJSON(mc), `"design"`) {
		t.Errorf("the entry was removed:\n%s", insightsJSON(mc))
	}
}

// A corrupt insights.json is told, the tab shows the automatic themes, and a
// correction is refused without touching the file.
func TestABadInsightsFileIsToldAndTheRulesApply(t *testing.T) {
	for _, tc := range []struct{ name, content, want string }{
		{"corrupt", "{oops", "insights.json está dañado"},
		{"unknown version", `{"version": 9, "items": {}}`, "versión que esta versión no conoce"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mc := newMachine(t)
			addRealisticSkills(mc)
			if err := os.MkdirAll(filepath.Dir(mc.p.InsightsFile()), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(mc.p.InsightsFile(), []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			m := openSized(t, mc.newApp(), 140, 120)
			if !strings.Contains(screen(m), tc.want) {
				t.Errorf("the problem is not told:\n%s", screen(m))
			}
			selectSkill(t, m, "go-testing")
			if got := underThemes(t, m, "go-testing"); !slices.Equal(got, []string{"Pruebas"}) {
				t.Errorf("go-testing is under %v, want the rules' Pruebas", got)
			}
			pressRun(m, "t")
			pressRun(m, "space")
			pressRun(m, "enter")
			if !strings.Contains(screen(m), "No se guardó nada") {
				t.Errorf("the refusal is not told:\n%s", screen(m))
			}
			if data, _ := os.ReadFile(mc.p.InsightsFile()); string(data) != tc.content {
				t.Errorf("the file changed: %q", data)
			}
		})
	}
}

// t does nothing on a theme header; the help lists it.
func TestTOnAHeaderDoesNothingAndTheHelpListsIt(t *testing.T) {
	mc := newMachine(t)
	addRealisticSkills(mc)
	m := openSized(t, mc.newApp(), 220, 60)
	selectSkill(t, m, "go-testing")
	pressRun(m, "up") // from the skill to the header of its theme
	pressRun(m, "t")
	if strings.Contains(screen(m), "¿En qué temas va?") {
		t.Errorf("t opened the boxes on a theme header:\n%s", screen(m))
	}
	if !strings.Contains(text.TUIHelpSkills+text.TUIHelpSkills2, "t temas") {
		t.Error("the help does not list t")
	}
}

// Saving and clearing a correction from the TUI touches no skill folder, link
// or lock: the home, bar skillhub's own state, is the same byte for byte.
func TestTheTUICorrectionNeverTouchesSkillFoldersOrTheLock(t *testing.T) {
	mc, m := openGoTesting(t)
	before := skillsHash(t, mc)
	pressRun(m, "t")
	pressRun(m, "space")
	pressRun(m, "enter")
	pressRun(m, "t")
	pressRun(m, "a")
	pressRun(m, "t")
	pressRun(m, "down")
	pressRun(m, "space")
	pressRun(m, "enter")
	if after := skillsHash(t, mc); after != before {
		t.Error("the home changed: a skill folder, a link or the lock was written")
	}
}

// Updates keeps its own t: it applies everything there.
func TestTStillMeansApplyAllOnTheUpdatesTab(t *testing.T) {
	mc := newMachine(t)
	m := openSized(t, mc.newApp(), 140, 60)
	pressRun(m, "2")
	pressRun(m, "t")
	if strings.Contains(screen(m), "¿En qué temas va?") {
		t.Errorf("t opened the themes on the Updates tab:\n%s", screen(m))
	}
}
