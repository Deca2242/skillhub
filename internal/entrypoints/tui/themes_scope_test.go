package tui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/insight"
)

// The scopes of the themed view (docs/design-v3.md 5.4, S1 of
// odd/tasks/pre-release-fixes.md): first the scope, global or the current
// project, and inside it its themes.

var scopeHeaderLine = regexp.MustCompile(`^│ ── (.+) \((\d+)\) ──`)

// themeScope is a section of the themed list with the themes listed in it.
type themeScope struct {
	label  string
	count  int
	groups []themeGroup
}

// themeScopesOf reads the sections off a screen tall enough to show the whole
// list.
func themeScopesOf(t *testing.T, scr string) []themeScope {
	t.Helper()
	var out []themeScope
	var lines []string
	flush := func() {
		if len(out) > 0 {
			out[len(out)-1].groups = themeGroupsOf(t, strings.Join(lines, "\n"))
		} else if gs := themeGroupsOf(t, strings.Join(lines, "\n")); len(gs) > 0 {
			t.Fatalf("themes %v are outside every scope:\n%s", labelsOf(gs), scr)
		}
		lines = nil
	}
	for l := range strings.SplitSeq(scr, "\n") {
		if h := scopeHeaderLine.FindStringSubmatch(l); h != nil {
			flush()
			n, _ := strconv.Atoi(h[2])
			out = append(out, themeScope{label: h[1], count: n})
			continue
		}
		lines = append(lines, l)
	}
	flush()
	return out
}

func (s themeScope) group(t *testing.T, theme string) themeGroup {
	t.Helper()
	i := slices.IndexFunc(s.groups, func(g themeGroup) bool { return g.label == text.ThemeLabel(theme) })
	if i < 0 {
		t.Fatalf("%s has no theme %s: %v", s.label, theme, labelsOf(s.groups))
	}
	return s.groups[i]
}

// distinct are the names of the skills of a section, each once.
func (s themeScope) distinct() []string {
	var out []string
	for _, g := range s.groups {
		out = append(out, g.skills...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// openScoped opens the themed view inside a project with three skills:
// web-quality-audit, which has two themes and a global homonym, and two more
// whose themes the globals also have.
func openScoped(t *testing.T, width, height int) (*machine, *tui.Model, string) {
	t.Helper()
	mc := newMachine(t)
	addRealisticSkills(mc)
	proj := realTUITempDir(t)
	for _, name := range []string{"web-quality-audit", "security-audit"} {
		writeTUIProjectSkill(t, proj, ".agents/skills/"+name+"/SKILL.md", graphtest.SkillMD(name, name))
	}
	writeTUIProjectSkill(t, proj, ".claude/skills/go-testing/SKILL.md", goTestingSkillMD)
	return mc, openSized(t, newProjectTUIApp(t, mc, proj), width, height), proj
}

// cursorLine is the highlighted line of the list, or "" when the screen shows
// none.
func cursorLine(m *tui.Model) string {
	for l := range strings.SplitSeq(m.View().Content, "\n") {
		if strings.Contains(l, "\x1b[1;7m") {
			line, _, _ := strings.Cut(ansi.Strip(l), "││")
			return strings.TrimSpace(strings.Trim(line, "│ "))
		}
	}
	return ""
}

// goTo moves the cursor down to the stop that ok accepts.
func goTo(t *testing.T, m *tui.Model, what string, ok func() bool) {
	t.Helper()
	pressRun(m, "home")
	for range 100 {
		if ok() {
			return
		}
		pressRun(m, "down")
	}
	t.Fatalf("no stop of the list is %s:\n%s", what, screen(m))
}

func goToSkill(t *testing.T, m *tui.Model, id string) {
	t.Helper()
	goTo(t, m, id, func() bool { return m.SelectedIDForTest() == id })
}

const (
	scopeGlobal  = "Globales"
	scopeProject = "Proyecto actual"

	themeSecurity = "security"
	themeTesting  = "testing"
)

func TestTheThemesGoInsideTheirScope(t *testing.T) {
	_, m, _ := openScoped(t, 100, 160)
	scr := screen(m)
	scopes := themeScopesOf(t, scr)
	if len(scopes) != 2 || scopes[0].label != scopeGlobal || scopes[1].label != scopeProject {
		t.Fatalf("the sections are %+v, want the globals and then the project:\n%s", scopes, scr)
	}
	project := scopes[1]
	if got, want := project.distinct(), []string{"go-testing", "security-audit", "web-quality-audit"}; !slices.Equal(got, want) {
		t.Errorf("the project section lists %v, want %v", got, want)
	}
	if project.count != 3 || scopes[0].count != m.RowCountForTest()-3 {
		t.Errorf("the sections say %d and %d, want %d and 3: a skill counts once whatever its themes",
			scopes[0].count, project.count, m.RowCountForTest()-3)
	}
	for _, s := range scopes {
		listed := 0
		for _, g := range s.groups {
			listed += g.count
			if g.count != len(g.skills) {
				t.Errorf("%s: %s says %d and lists %v", s.label, g.label, g.count, g.skills)
			}
		}
		if listed <= s.count {
			t.Errorf("%s lists %d rows for %d skills: the fixture needs a skill with two themes", s.label, listed, s.count)
		}
		if i := slices.IndexFunc(s.groups, func(g themeGroup) bool {
			return g.label == text.ThemeLabel(insight.ThemeOther)
		}); i >= 0 && i != len(s.groups)-1 {
			t.Errorf("%s: %s is not last: %v", s.label, s.groups[i].label, labelsOf(s.groups))
		}
	}
	if g := project.group(t, themeSecurity); !slices.Equal(g.skills, []string{"security-audit", "web-quality-audit"}) {
		t.Errorf("the security theme of the project lists %v", g.skills)
	}
	if g := scopes[0].group(t, themeSecurity); !slices.Equal(g.skills, []string{"web-quality-audit"}) {
		t.Errorf("the global security theme lists %v", g.skills)
	}
}

func TestAThemeFoldsOnlyInItsScope(t *testing.T) {
	folded := func(t *testing.T, m *tui.Model) (global, project bool) {
		t.Helper()
		s := themeScopesOf(t, screen(m))
		return s[0].group(t, themeTesting).folded, s[1].group(t, themeTesting).folded
	}
	_, m, _ := openScoped(t, 100, 160)
	label := text.ThemeLabel(themeTesting)

	// ← on a skill of the project folds the theme there, and leaves the cursor
	// on that header, not on the global one of the same theme.
	goToSkill(t, m, "project:.claude/skills/go-testing")
	pressRun(m, "left")
	if g, p := folded(t, m); g || !p {
		t.Fatalf("after ← in the project: folded global=%v project=%v", g, p)
	}
	if s := themeScopesOf(t, screen(m))[1]; s.count != 3 || s.group(t, themeTesting).count != 1 {
		t.Errorf("folding changed the counts of the project: %+v", s)
	}
	if got := cursorLine(m); got != "▸ "+label+" (1)" {
		t.Errorf("the cursor is on %q", got)
	}
	if panel := flatSkillPanel(screen(m)); !strings.HasPrefix(panel, label+" · "+scopeProject+" · 1 skill ") {
		t.Errorf("the panel does not name the scope of the theme: %q", panel)
	}

	// Space on that same header unfolds it: the cursor stayed in the project.
	pressRun(m, "space")
	if g, p := folded(t, m); g || p {
		t.Fatalf("after space: folded global=%v project=%v", g, p)
	}

	// The other way around.
	goTo(t, m, "the global header", func() bool { return strings.HasPrefix(cursorLine(m), "▾ "+label) })
	pressRun(m, "enter")
	if g, p := folded(t, m); !g || p {
		t.Fatalf("after enter in the globals: folded global=%v project=%v", g, p)
	}
	if panel := flatSkillPanel(screen(m)); !strings.HasPrefix(panel, label+" · "+scopeGlobal+" · ") {
		t.Errorf("the panel does not name the scope of the theme: %q", panel)
	}

	// The folds survive a reload and a trip to the plain list.
	pressRun(m, "ctrl+r")
	pressRun(m, "w")
	pressRun(m, "w")
	if g, p := folded(t, m); !g || p {
		t.Errorf("after a reload and w twice: folded global=%v project=%v", g, p)
	}
}

func TestAScopeWithoutSkillsIsNotShown(t *testing.T) {
	labels := func(m *tui.Model) []string {
		var out []string
		for _, s := range themeScopesOf(t, screen(m)) {
			out = append(out, fmt.Sprintf("%s %d", s.label, s.count))
		}
		return out
	}
	mc, m, _ := openScoped(t, 100, 160)
	for _, tt := range []struct {
		query string
		want  []string
	}{
		{"web-quality-audit", []string{"Globales 1", "Proyecto actual 1"}},
		{"agent-browser", []string{"Globales 1"}},
		{"security-audit", []string{"Proyecto actual 1"}},
		{"no-such-skill-xyz", nil},
	} {
		typeQuery(m, tt.query)
		if got := labels(m); !slices.Equal(got, tt.want) {
			t.Errorf("searching %q the sections are %v, want %v:\n%s", tt.query, got, tt.want, screen(m))
		}
		if tt.want != nil && m.SelectedIDForTest() == "" {
			t.Errorf("searching %q does not start on a skill:\n%s", tt.query, screen(m))
		}
		pressRun(m, "/")
		pressRun(m, "esc")
	}
	pressRun(m, "f") // active
	pressRun(m, "f") // disabled: no skill of a project is
	if got := labels(m); !slices.Equal(got, []string{"Globales 4"}) {
		t.Errorf("the disabled ones are in %v", got)
	}

	outside := openSized(t, newProjectTUIApp(t, mc, ""), 100, 160)
	if got := labels(outside); len(got) != 1 || !strings.HasPrefix(got[0], scopeGlobal) {
		t.Errorf("outside a project the sections are %v", got)
	}
}

// The cursor walks themes and skills, never a scope header, and at every stop
// the highlighted line is on screen and is the selected one, also in a small
// terminal and going back up.
func TestTheCursorSkipsTheScopesAndStaysOnScreen(t *testing.T) {
	_, tall, _ := openScoped(t, 100, 160)
	var want []string
	for _, s := range themeScopesOf(t, screen(tall)) {
		for _, g := range s.groups {
			want = append(want, fmt.Sprintf("▾ %s (%d)", g.label, g.count))
			want = append(want, g.skills...)
		}
	}
	for _, size := range [][2]int{{80, 24}, {100, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			_, m, _ := openScoped(t, size[0], size[1])
			check := func(i int) {
				t.Helper()
				line := cursorLine(m)
				got := line
				if !strings.HasPrefix(line, "▾") {
					got = ""
					if f := strings.Fields(line); len(f) > 1 {
						got = f[1]
					}
				}
				if got != want[i] {
					t.Fatalf("stop %d highlights %q, want %q:\n%s", i, line, want[i], screen(m))
				}
				if id := m.SelectedIDForTest(); (id == "") != strings.HasPrefix(want[i], "▾") {
					t.Fatalf("stop %d, %q, selects %q", i, want[i], id)
				}
			}
			pressRun(m, "home")
			for i := range want {
				check(i)
				pressRun(m, "down")
			}
			check(len(want) - 1)
			for i := len(want) - 1; i >= 0; i-- {
				check(i)
				pressRun(m, "up")
			}
			check(0)
			if !strings.Contains(screen(m), "── Globales (") {
				t.Errorf("back on the first stop the header of its scope is hidden:\n%s", screen(m))
			}
		})
	}
}

// Whatever was scrolled before, the first stop of a scope and the first skill a
// filter lands on show the scope they are in.
func TestTheHeaderOfTheScopeShowsAtItsFirstStops(t *testing.T) {
	_, m, _ := openScoped(t, 80, 24)
	pressRun(m, "end")
	if strings.Contains(screen(m), "── Globales (") {
		t.Fatalf("the list does not scroll:\n%s", screen(m))
	}
	for range 5 {
		pressRun(m, "f") // around every state but one, to a list that scrolls
	}
	pressRun(m, "end")
	pressRun(m, "f")
	if scr := screen(m); !strings.Contains(scr, "── Globales (") || m.SelectedIDForTest() == "" {
		t.Errorf("a new filter hides the scope of the first skill:\n%s", scr)
	}

	pressRun(m, "end")
	for range 100 {
		pressRun(m, "up")
		if l := cursorLine(m); strings.HasPrefix(l, "▾ "+text.ThemeLabel(themeSecurity)+" (2)") {
			break
		}
	}
	if scr := screen(m); !strings.Contains(scr, "── Proyecto actual (3) ──") {
		t.Errorf("the first theme of the project hides the header of its scope:\n%s", scr)
	}

	// The plain list, which has the same sections.
	pressRun(m, "w")
	pressRun(m, "end")
	pressRun(m, "home")
	if scr := screen(m); !strings.Contains(scr, "── Globales (") {
		t.Errorf("the first row of the list hides the header of its section:\n%s", scr)
	}
}

// Between two skills with the same name, w and a reload keep the one selected,
// also when the reload brings skills that move it.
func TestTheSelectedSkillIsKeptInItsScope(t *testing.T) {
	const id = "project:.agents/skills/web-quality-audit"
	mc, m, proj := openScoped(t, 100, 160)
	goToSkill(t, m, id)
	pressRun(m, "w")
	if got := m.SelectedIDForTest(); got != id {
		t.Fatalf("w selected %q", got)
	}
	pressRun(m, "w")
	if got := m.SelectedIDForTest(); got != id {
		t.Fatalf("w back selected %q", got)
	}

	// From its second theme, to tell the place is kept and not only the skill.
	pressRun(m, "down")
	for m.SelectedIDForTest() != id {
		pressRun(m, "down")
	}
	theme := func() string {
		label := ""
		for l := range strings.SplitSeq(m.View().Content, "\n") {
			if h := themeHeaderLine.FindStringSubmatch(strings.TrimRight(strings.Split(ansi.Strip(l), "││")[0], " ")); h != nil {
				label = h[2]
			}
			if strings.Contains(l, "\x1b[1;7m") {
				return label
			}
		}
		return ""
	}
	before := theme()
	mc.h.WriteFile(".agents/skills/aaa-extra/SKILL.md", graphtest.SkillMD("aaa-extra", "aaa-extra"))
	writeTUIProjectSkill(t, proj, ".agents/skills/api-security/SKILL.md", graphtest.SkillMD("api-security", "api-security"))
	pressRun(m, "ctrl+r")
	if !strings.Contains(screen(m), "aaa-extra") || !strings.Contains(screen(m), "api-security") {
		t.Fatalf("the reload did not bring the new skills:\n%s", screen(m))
	}
	if got := m.SelectedIDForTest(); got != id {
		t.Errorf("the reload moved the selection to %q", got)
	}
	if got := theme(); got != before {
		t.Errorf("the reload moved the cursor from %q to %q", before, got)
	}

	// Gone the skill, the cursor stays at its place, inside the list.
	if err := os.RemoveAll(filepath.Join(proj, ".agents", "skills", "web-quality-audit")); err != nil {
		t.Fatal(err)
	}
	pressRun(m, "ctrl+r")
	if got := m.SelectedIDForTest(); got == id {
		t.Errorf("the removed skill is still selected")
	}
	if cursorLine(m) == "" {
		t.Errorf("no line is selected:\n%s", screen(m))
	}
}

func TestGoldenThemeScopes(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 60}} {
		t.Run(fmt.Sprintf("Project%dx%d", size[0], size[1]), func(t *testing.T) {
			mc, m, proj := openScoped(t, size[0], size[1])
			goToSkill(t, m, "project:.claude/skills/go-testing")
			pressRun(m, "left")
			got := strings.ReplaceAll(string(mc.normalize(screen(m))), proj, "<project>")
			teatest.RequireEqualOutput(t, []byte(got))
		})
	}
}

// In English the sections and the panel of a theme name the scope too.
func TestTheScopesInEnglish(t *testing.T) {
	useEnglish(t)
	_, m, _ := openScoped(t, 100, 160)
	scr := screen(m)
	if !strings.Contains(scr, "── Global (") || !strings.Contains(scr, "── Current project (3) ──") {
		t.Errorf("the sections are not in English:\n%s", scr)
	}
	goToSkill(t, m, "project:.claude/skills/go-testing")
	pressRun(m, "left")
	if panel := flatSkillPanel(screen(m)); !strings.HasPrefix(panel, "Testing · Current project · 1 skill ") {
		t.Errorf("the panel of the header = %q", panel)
	}
}
