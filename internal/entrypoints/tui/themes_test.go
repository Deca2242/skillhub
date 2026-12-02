package tui_test

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/insight"
)

// The Skills tab by theme (docs/design-v3.md 5.4, S2 and S3 of
// odd/tasks/beta-insights-plan.md): the default view groups the skills under
// their themes, the themes with more skills first.

var (
	themeHeaderLine = regexp.MustCompile(`^│ ([▾▸]) (.+) \((\d+)\)`)
	themeSkillLine  = regexp.MustCompile(`^│   (\S) (\S+)`)
)

// themeGroup is a header of the themed list as the screen shows it, with the
// skills listed under it.
type themeGroup struct {
	label  string
	folded bool
	count  int
	skills []string
}

// themeGroupsOf reads the groups off a screen tall enough to show the whole
// list.
func themeGroupsOf(t *testing.T, scr string) []themeGroup {
	t.Helper()
	var out []themeGroup
	for _, l := range strings.Split(scr, "\n") {
		l, _, _ = strings.Cut(l, "││")
		if h := themeHeaderLine.FindStringSubmatch(strings.TrimRight(l, " ")); h != nil {
			n, _ := strconv.Atoi(h[3])
			out = append(out, themeGroup{label: h[2], folded: h[1] == "▸", count: n})
			continue
		}
		if s := themeSkillLine.FindStringSubmatch(l); s != nil && len(out) > 0 {
			out[len(out)-1].skills = append(out[len(out)-1].skills, s[2])
		}
	}
	return out
}

func labelsOf(gs []themeGroup) []string {
	out := make([]string, len(gs))
	for i, g := range gs {
		out[i] = g.label
	}
	return out
}

// S2: the Skills tab opens by theme; the themes with more skills come first,
// a tie goes by label, and Otra is last; a header says how many skills it
// holds and lists exactly them.
func TestSkillsOpenByThemeWithTheBiggestThemesFirst(t *testing.T) {
	mc := newMachine(t)
	m := openSized(t, mc.newApp(), 100, 120)
	scr := screen(m)
	if strings.Contains(scr, "── Globales") {
		t.Errorf("the default view is the plain list:\n%s", scr)
	}
	groups := themeGroupsOf(t, scr)
	if len(groups) < 3 {
		t.Fatalf("the themed view shows %d groups:\n%s", len(groups), scr)
	}
	for i, g := range groups {
		if g.count != len(g.skills) {
			t.Errorf("%s says %d skills and lists %d: %v", g.label, g.count, len(g.skills), g.skills)
		}
		if i == 0 {
			continue
		}
		prev := groups[i-1]
		switch {
		case g.label == text.ThemeLabel(insight.ThemeOther):
			if i != len(groups)-1 {
				t.Errorf("%s is not last: %v", g.label, labelsOf(groups))
			}
		case prev.count < g.count, prev.count == g.count && strings.ToLower(prev.label) > strings.ToLower(g.label):
			t.Errorf("%s (%d) comes before %s (%d): themes go by size, then by label", prev.label, prev.count, g.label, g.count)
		}
	}
	// Inside a theme the skills go by name.
	for _, g := range groups {
		for i := 1; i < len(g.skills); i++ {
			if g.skills[i-1] > g.skills[i] {
				t.Errorf("%s lists %v out of order", g.label, g.skills)
			}
		}
	}
}

// A theme folds and unfolds; its header keeps counting its skills.
func TestAThemeFoldsAndUnfolds(t *testing.T) {
	mc := newMachine(t)
	m := openSized(t, mc.newApp(), 100, 120)
	before := themeGroupsOf(t, screen(m))
	first := before[0]

	pressRun(m, "up") // from the first skill to the header of the first theme
	pressRun(m, "space")
	folded := themeGroupsOf(t, screen(m))
	if !folded[0].folded || folded[0].count != first.count || len(folded[0].skills) != 0 {
		t.Errorf("after space the first theme is %+v, want folded with %d skills hidden", folded[0], first.count)
	}
	if !strings.Contains(flatSkillPanel(screen(m)), flat(text.TUIPanelThemeFolded)) {
		t.Errorf("the panel of a folded theme does not say so:\n%s", screen(m))
	}
	for _, other := range folded[1:] {
		if other.folded {
			t.Errorf("folding one theme folded %s", other.label)
		}
	}

	pressRun(m, "space")
	again := themeGroupsOf(t, screen(m))
	if again[0].folded || len(again[0].skills) != first.count {
		t.Errorf("a second space left the first theme as %+v", again[0])
	}

	// ← folds the theme of the skill under the cursor and → unfolds it; enter on a header does as space.
	pressRun(m, "down")
	pressRun(m, "left")
	if g := themeGroupsOf(t, screen(m))[0]; !g.folded {
		t.Errorf("← did not fold the theme: %+v", g)
	}
	pressRun(m, "right")
	if g := themeGroupsOf(t, screen(m))[0]; g.folded {
		t.Errorf("→ did not unfold the theme: %+v", g)
	}
	pressRun(m, "enter")
	if g := themeGroupsOf(t, screen(m))[0]; !g.folded {
		t.Errorf("enter on a header did not fold it: %+v", g)
	}
}

// Keys that act on a skill do nothing on a header, and the footer says how to
// fold it.
func TestAThemeHeaderOffersOnlyToFold(t *testing.T) {
	mc := newMachine(t)
	m := openSized(t, mc.newApp(), 200, 60)
	pressRun(m, "up")
	if cmd := press(m, "d"); cmd != nil {
		t.Fatal("d on a theme header ran something")
	}
	scr := screen(m)
	lines := strings.Split(strings.TrimRight(scr, "\n"), "\n")
	footer := strings.TrimSpace(lines[len(lines)-1])
	if !strings.Contains(footer, text.TUIKeyFoldTheme) || strings.Contains(footer, "d desactivar") {
		t.Errorf("footer on a header = %q", footer)
	}
	if strings.Contains(scr, "¿Desactivar") {
		t.Errorf("d on a header asked to disable something:\n%s", scr)
	}
	if !strings.Contains(flatSkillPanel(scr), flat(text.TUIPanelThemeHint)) {
		t.Errorf("the panel of a header lacks its hint:\n%s", scr)
	}
}

// The filters work inside each theme and hide the themes left empty.
func TestAFilterEmptiesThemes(t *testing.T) {
	mc := newMachine(t)
	m := openSized(t, mc.newApp(), 100, 120)
	all := themeGroupsOf(t, screen(m))

	pressRun(m, "/")
	typeText(m, "grill")
	pressRun(m, "enter")
	got := themeGroupsOf(t, screen(m))
	if len(got) == 0 || len(got) >= len(all) {
		t.Fatalf("the filter left %d of %d themes: %v", len(got), len(all), labelsOf(got))
	}
	for _, g := range got {
		if g.count == 0 || g.count != len(g.skills) {
			t.Errorf("%s shows %d skills, header says %d", g.label, len(g.skills), g.count)
		}
		for _, s := range g.skills {
			if !strings.Contains(s, "grill") {
				t.Errorf("%s keeps %s, which the search does not match", g.label, s)
			}
		}
	}
	if !strings.Contains(screen(m), "Skills (2)") {
		t.Errorf("the title does not count the skills kept:\n%s", screen(m))
	}
}

// A skill with two themes is listed under both; one action done from either
// place is seen in both, because it is the same skill.
func TestASkillWithTwoThemesAppearsUnderBothAndActsOnBoth(t *testing.T) {
	mc := newMachine(t)
	const name = "web-quality-audit"
	if r := insight.Classify(name, name, []string{name}); len(r.Themes) != 2 {
		t.Fatalf("the fixture skill %s has themes %v, want two", name, r.Themes)
	}
	a := mc.newApp()
	m := openSized(t, a, 100, 120)
	var under []string
	for _, g := range themeGroupsOf(t, screen(m)) {
		if slices.Contains(g.skills, name) {
			under = append(under, g.label)
		}
	}
	if len(under) != 2 {
		t.Fatalf("%s is under %v, want two themes", name, under)
	}

	// Ignoring it from the first place takes it out of both.
	selectSkill(t, m, name)
	if got := themeGroupsOf(t, screen(m)); len(got) != 2 {
		t.Fatalf("filtered to %s the list shows %v", name, labelsOf(got))
	}
	pressRun(m, "x")
	pressRun(m, "ctrl+r")
	if got := themeGroupsOf(t, screen(m)); len(got) != 0 {
		t.Errorf("after x the skill is still under %v", labelsOf(got))
	}
}

// S2: eliminar or desactivar from the themes plans exactly what the plain list
// plans: the same confirmation, with the same detail.
func TestActionsFromTheThemesPlanWhatTheListPlans(t *testing.T) {
	for _, key := range []string{"d", "e"} {
		t.Run(key, func(t *testing.T) {
			mc := newMachine(t)
			var confirmations [2]string
			themes := openSized(t, mc.newApp(), 140, 60)
			selectSkill(t, themes, "agent-browser")
			pressRun(themes, key)
			pressRun(themes, "v")
			confirmations[0] = string(mc.normalize(screen(themes)))

			list := openListSized(t, mc.newApp(), 140, 60)
			selectSkill(t, list, "agent-browser")
			pressRun(list, key)
			pressRun(list, "v")
			confirmations[1] = string(mc.normalize(screen(list)))

			if !strings.Contains(confirmations[0], "Pasos:") {
				t.Fatalf("no plan from the themes:\n%s", confirmations[0])
			}
			if confirmations[0] != confirmations[1] {
				t.Errorf("the themes plan\n%s\nand the list plans\n%s", confirmations[0], confirmations[1])
			}
		})
	}
}

// S3: the panel starts with what the skill is for, then its theme and
// technologies; then today's information; the original description is last.
func TestThePanelStartsWithWhatTheSkillIsFor(t *testing.T) {
	mc := newMachine(t)
	addRealisticSkills(mc)
	m := openSized(t, mc.newApp(), 140, 60)
	selectSkill(t, m, "go-testing")
	scr := flatSkillPanel(screen(m))
	var order []int
	for _, want := range []string{
		"Para qué sirve: Go tests, go test coverage, Bubbletea teatest, golden files.",
		"Tema: Pruebas",
		"Tecnologías: go",
		"En skillhub:",
		"Disponible en:",
		"Descripción original: Trigger: Go tests, go test coverage, Bubbletea teatest, golden files. Apply focused Go testing patterns.",
	} {
		i := strings.Index(scr, flat(want))
		if i < 0 {
			t.Fatalf("the panel lacks %q:\n%s", want, scr)
		}
		order = append(order, i)
	}
	for i := 1; i < len(order); i++ {
		if order[i] < order[i-1] {
			t.Errorf("the panel is out of order at item %d:\n%s", i, scr)
		}
	}
	if strings.Contains(scr, "Clasificación:") {
		t.Errorf("an automatic classification is marked as if it were not:\n%s", scr)
	}
}

// realisticSkills are skills with the kind of description real skills have
// (the first sentences of the ones this repository ships): a purpose to show,
// a theme and technologies to detect.
var realisticSkills = map[string]string{
	"tui-design":            "Use this skill when designing terminal user interfaces, creating TUI layouts, choosing TUI color schemes, implementing keyboard navigation, or working with any TUI framework.",
	"bubbletea-code-review": "Reviews BubbleTea TUI code for proper Elm architecture, model/update/view patterns, and Lipgloss styling. Use when reviewing terminal UI code using charmbracelet/bubbletea.",
	"codebase-design":       "Shared vocabulary for designing deep modules. Use when the user wants to design or improve a module's interface, decide where a seam goes, or make code more testable.",
}

// addRealisticSkills puts realisticSkills and go-testing in the fixture's store.
func addRealisticSkills(mc *machine) {
	for name, desc := range realisticSkills {
		mc.h.WriteFile(".agents/skills/"+name+"/SKILL.md", fmt.Sprintf("---\nname: %s\ndescription: %q\n---\n\n# %s\n", name, desc, name))
	}
	mc.h.WriteFile(".agents/skills/go-testing/SKILL.md", goTestingSkillMD)
}

const goTestingSkillMD = "---\nname: go-testing\ndescription: \"Trigger: Go tests, go test coverage, Bubbletea teatest, golden files. Apply focused Go testing patterns.\"\n---\n\n# Go testing\n\n## Table tests\n"

// A disabled skill keeps its row under a theme, with its icon and its state.
func TestADisabledSkillStaysUnderItsTheme(t *testing.T) {
	mc := newMachine(t)
	a := mc.newApp()
	mc.approve(a, app.Request{Action: app.ActionDisable, Key: "agent-browser"})
	m := openSized(t, a, 100, 120)
	if scr := screen(m); !regexp.MustCompile(`○ agent-browser`).MatchString(scr) {
		t.Errorf("the disabled skill has no ○ row:\n%s", scr)
	}
}

// w goes to the plain list and back, keeping the skill selected; v still opens
// the SKILL.md.
func TestWSwitchesBetweenThemesAndList(t *testing.T) {
	mc := newMachine(t)
	m := openSized(t, mc.newApp(), 200, 60)
	selectSkill(t, m, "agent-browser")
	footer := func() string {
		lines := strings.Split(strings.TrimRight(screen(m), "\n"), "\n")
		return strings.TrimSpace(lines[len(lines)-1])
	}
	if f := footer(); !strings.Contains(f, text.TUIKeyViewAsList) || !strings.Contains(f, text.TUIKeySkillDocument) {
		t.Errorf("themed footer = %q", f)
	}
	pressRun(m, "w")
	scr := screen(m)
	if !strings.Contains(scr, "── Globales (") || !strings.Contains(scr, "agent-browser") || strings.Contains(scr, "▾ ") {
		t.Errorf("w did not show the plain list:\n%s", scr)
	}
	if f := footer(); !strings.Contains(f, text.TUIKeyViewByTheme) {
		t.Errorf("list footer = %q", f)
	}
	if !strings.Contains(scr, "Disponible en:") {
		t.Errorf("the skill was not kept selected across w:\n%s", scr)
	}
	pressRun(m, "w")
	if scr := screen(m); !strings.Contains(scr, "▾ ") || strings.Contains(scr, "── Globales (") {
		t.Errorf("a second w did not go back to the themes:\n%s", scr)
	}
	pressRun(m, "v")
	if !strings.Contains(screen(m), "SKILL.md") {
		t.Errorf("v no longer opens the SKILL.md:\n%s", screen(m))
	}
}

func TestGoldenThemes80(t *testing.T)  { goldenThemes(t, 80) }
func TestGoldenThemes100(t *testing.T) { goldenThemes(t, 100) }

// goldenThemes pins the themed view: the grouped list, a folded theme, a skill
// in two themes, a filter that empties themes, and the panel of a skill with
// technologies.
func goldenThemes(t *testing.T, width int) {
	mc := newMachine(t)
	addRealisticSkills(mc)
	a := mc.newApp()
	t.Run(fmt.Sprintf("Grouped%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 30)
		teatest.RequireEqualOutput(t, mc.normalize(screen(m)))
	})
	t.Run(fmt.Sprintf("Folded%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 30)
		pressRun(m, "up")
		pressRun(m, "space")
		teatest.RequireEqualOutput(t, mc.normalize(screen(m)))
	})
	t.Run(fmt.Sprintf("TwoThemes%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 30)
		selectSkill(t, m, "web-quality-audit")
		teatest.RequireEqualOutput(t, mc.normalize(screen(m)))
	})
	t.Run(fmt.Sprintf("FilterEmptiesThemes%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 30)
		pressRun(m, "/")
		typeText(m, "grill")
		pressRun(m, "enter")
		teatest.RequireEqualOutput(t, mc.normalize(screen(m)))
	})
	t.Run(fmt.Sprintf("Detail%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 30)
		selectSkill(t, m, "go-testing")
		teatest.RequireEqualOutput(t, mc.normalize(screen(m)))
	})
}
