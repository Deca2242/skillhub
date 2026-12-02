package tui_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/projectlock"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

const (
	cpAlphaMD   = "---\nname: alpha\ndescription: Demo skill alpha.\n---\n# Alpha\nHello from alpha.\n"
	cpAlphaHash = "24e7c17c65e30b88fde2b19a53703c417cbb59e46a52644db651e897ff39e1dc"
	cpCommit    = "0123456789abcdef0123456789abcdef01234567"
)

type copyTUI struct {
	t            *testing.T
	mc           *machine
	dest, origin string
	git          *fakes.Git
	app          *app.App
}

func newCopyTUI(t *testing.T) *copyTUI {
	t.Helper()
	mc := newMachine(t)
	base := filepath.Dir(mc.h.Root())
	w := &copyTUI{t: t, mc: mc, dest: filepath.Join(base, "dest"), origin: filepath.Join(base, "origin"), git: fakes.NewGit()}
	karpathy, err := filepath.EvalSymlinks(mc.h.Path(graphtest.KarpathyClone))
	if err != nil {
		t.Fatal(err)
	}
	w.git.AddClone(karpathy, ports.CloneStatus{
		Remote: "https://github.com/multica-ai/andrej-karpathy-skills.git", Branch: "main",
		Upstream: "origin/main", Head: "1111111111111111111111111111111111111111", Clean: true,
	})
	for _, d := range []string{w.dest, w.origin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTUIProjectSkill(t, w.dest, "README.md", "# dest\n")
	if err := os.MkdirAll(filepath.Dir(mc.p.CacheDir()), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"tui-design", "frontend-design", "go-testing"} {
		writeTUIProjectSkill(t, w.origin, ".agents/skills/"+n+"/SKILL.md", "---\nname: "+n+"\ndescription: Skill "+n+".\n---\n")
	}
	writeTUIProjectSkill(t, w.origin, ".agents/skills/alpha/SKILL.md", cpAlphaMD)
	writeTUIProjectSkill(t, w.origin, ".agents/skills/alpha/references/guide.md", "# Guide\nSome detail.\n")
	writeTUIProjectSkill(t, w.origin, "skills-lock.json", "{\n  \"version\": 2,\n  \"skills\": {\n    \"alpha\": {\n      \"source\": \"example/demo-skills\",\n      \"commit\": \""+cpCommit+
		"\",\n      \"sourceType\": \"github\",\n      \"skillPath\": \"skills/alpha/SKILL.md\",\n      \"computedHash\": \""+cpAlphaHash+"\"\n    }\n  }\n}\n")
	w.app = w.build()
	return w
}

func (w *copyTUI) build() *app.App {
	w.t.Helper()
	mc := w.mc
	files := fsadapter.NewFileOps(mc.p.Guard())
	agents, err := data.LoadAgents(mc.p, files)
	if err != nil {
		w.t.Fatal(err)
	}
	lock := skillslock.New(mc.p, files)
	src := fsadapter.NewSourceOps(mc.p.Guard())
	a, err := app.New(app.Deps{
		Paths: mc.p, Agents: agents, Files: files, Dirs: fsadapter.NewScanner(mc.p.Guard()),
		Lock: lock, ManagedLock: lock, Links: fsadapter.NewLinkOps(mc.p.Guard()),
		State: statefile.New(mc.p), Settings: settings.New(mc.p), GitHub: mc.gh, Git: w.git,
		Notifier: fakes.NewNotifier(), Background: fakes.NewBackgroundService(), Clock: mc.clock,
		ProcDir: mc.proc, ProjectDir: w.dest, Project: fsadapter.NewProjectOps(mc.p.Guard()),
		ProjectLock:     projectlock.New(mc.p, w.dest, files, files),
		OpenProjectLock: func(dir string) projectcopy.Lock { return projectlock.New(mc.p, dir, files, files) },
		StageSkill: func(from, to string) (projectcopy.Staged, error) {
			got, err := src.StageSkill(from, to)
			return projectcopy.Staged{TreeSHA: got.TreeSHA, ContentHash: got.ContentHash}, err
		},
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return a
}

func (w *copyTUI) open() *tui.Model {
	w.t.Helper()
	m := openSized(w.t, w.app, goldenWidth, 60)
	pressRun(m, "3")
	return m
}

// openPicker goes to the origin question and answers it with from.
func (w *copyTUI) openPicker(m *tui.Model, from string) {
	w.t.Helper()
	pressRun(m, "p")
	typeText(m, from)
	pressRun(m, "enter")
}

// moveTo moves the cursor of the picker down to the row that has want.
func copyMoveTo(t *testing.T, m *tui.Model, want string) {
	t.Helper()
	for range 40 {
		for _, line := range strings.Split(screen(m), "\n") {
			if strings.Contains(line, "> ") && strings.Contains(line, want) {
				return
			}
		}
		pressRun(m, "down")
	}
	t.Fatalf("the cursor never reached %q:\n%s", want, screen(m))
}

func sumTree(t *testing.T, dir string) string {
	t.Helper()
	sum := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		line := p + " " + info.Mode().String()
		if info.Mode()&fs.ModeSymlink != 0 {
			tgt, _ := os.Readlink(p)
			line += " -> " + tgt
		} else if info.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			s := sha256.Sum256(b)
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

func (w *copyTUI) read(rel string) string {
	b, _ := os.ReadFile(filepath.Join(w.dest, filepath.FromSlash(rel)))
	return string(b)
}

func TestTUICopyFromAnotherProjectGoesThroughReviewPlanAndApproval(t *testing.T) {
	w := newCopyTUI(t)
	destBefore := sumTree(t, w.dest)
	m := w.open()
	pressRun(m, "p")
	if got := screen(m); !strings.Contains(got, "Copiar skills a este proyecto") || !strings.Contains(got, "Ruta del proyecto de origen") {
		t.Fatalf("the origin question:\n%s", got)
	}
	typeText(m, w.origin)
	pressRun(m, "enter")
	got := screen(m)
	for _, want := range []string{"Desde: " + w.origin, text.ThemeLabel("design") + " (2)", "tui-design", "frontend-design", "go-testing", "alpha", "[ ]"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the picker lacks %q:\n%s", want, got)
		}
	}
	// Nothing is marked yet: enter does not plan.
	pressRun(m, "enter")
	if got := screen(m); !strings.Contains(got, text.TUICopyNeedOne) || strings.Contains(got, "Identificador del plan") {
		t.Fatalf("enter with nothing marked:\n%s", got)
	}
	copyMoveTo(t, m, "alpha")
	pressRun(m, "space")
	if got := screen(m); !strings.Contains(got, "[x] alpha") {
		t.Fatalf("alpha is not marked:\n%s", got)
	}
	pressRun(m, "enter")
	summary := screen(m)
	for _, want := range []string{"¿Copiar 1 skills a este proyecto?", "Se copian los archivos desde " + w.origin + " a .agents/skills", "skillhub no ejecuta git"} {
		if !strings.Contains(flat(summary), flat(want)) {
			t.Fatalf("the summary lacks %q:\n%s", want, summary)
		}
	}
	pressRun(m, "v")
	detail := screen(m)
	for _, want := range []string{"Plan: Copiar 1 skills a este proyecto desde " + w.origin, "alpha → alpha (con su entrada en skills-lock.json)", "las carpetas de otros agentes no se enlazan", "copiar a " + filepath.Join(w.dest, ".agents/skills/alpha") + " los archivos revisados"} {
		if !strings.Contains(flat(detail), flat(want)) {
			t.Fatalf("the detail lacks %q:\n%s", want, detail)
		}
	}
	if strings.Contains(summary+detail, "%!") {
		t.Fatalf("a format error in the plan:\n%s", detail)
	}
	// Planning applied nothing.
	if sumTree(t, w.dest) != destBefore {
		t.Fatal("the plan wrote in the project before the user approved it")
	}
	pressRun(m, "s")
	if got := screen(m); !strings.Contains(got, "Listo: 1 skills copiadas a este proyecto.") {
		t.Fatalf("after approving:\n%s", got)
	}
	if got := w.read(".agents/skills/alpha/SKILL.md"); got != cpAlphaMD {
		t.Fatalf("alpha: %q", got)
	}
	if tgt, err := os.Readlink(filepath.Join(w.dest, ".claude/skills/alpha")); err != nil || tgt != "../../.agents/skills/alpha" {
		t.Fatalf("link %q %v", tgt, err)
	}
	if lock := w.read("skills-lock.json"); !strings.Contains(lock, "\"computedHash\": \""+cpAlphaHash+"\"") || strings.Contains(lock, "\"ref\"") {
		t.Fatalf("lock:\n%s", lock)
	}
	if _, err := os.Stat(w.mc.p.StagingDir()); !os.IsNotExist(err) {
		t.Fatalf("the staging was left: %v", err)
	}
	// The TUI reloads its lists after an operation, and that scan describes the
	// clones of the user's global skills; git never runs in a project.
	for _, c := range w.git.Calls() {
		for _, arg := range c.Args {
			if strings.HasPrefix(arg, w.dest) || strings.HasPrefix(arg, w.origin) {
				t.Fatalf("git ran in a project: %+v", c)
			}
		}
	}
}

func TestTUICopyASkillAlreadyInTheProjectCannotBeMarked(t *testing.T) {
	w := newCopyTUI(t)
	writeTUIProjectSkill(t, w.dest, ".claude/skills/alpha/SKILL.md", "---\nname: alpha\n---\nmine\n")
	m := w.open()
	w.openPicker(m, w.origin)
	copyMoveTo(t, m, "alpha")
	got := screen(m)
	if !strings.Contains(got, "alpha  — ya está en este proyecto") {
		t.Fatalf("alpha is not told apart:\n%s", got)
	}
	pressRun(m, "space")
	if got := screen(m); strings.Contains(got, "[x] alpha") {
		t.Fatalf("an existing skill was marked:\n%s", got)
	}
	pressRun(m, "enter")
	if got := screen(m); !strings.Contains(got, text.TUICopyNeedOne) {
		t.Fatalf("enter planned with nothing marked:\n%s", got)
	}
}

func TestTUICopyAThemeRowMarksItsSkills(t *testing.T) {
	w := newCopyTUI(t)
	m := w.open()
	w.openPicker(m, w.origin)
	copyMoveTo(t, m, text.ThemeLabel("design"))
	pressRun(m, "space")
	got := screen(m)
	for _, want := range []string{"[x] tui-design", "[x] frontend-design", "[ ] go-testing", "[ ] alpha"} {
		if !strings.Contains(got, want) {
			t.Fatalf("after marking the theme %q is missing:\n%s", want, got)
		}
	}
	// Single skills can be unmarked afterwards.
	copyMoveTo(t, m, "frontend-design")
	pressRun(m, "space")
	if got := screen(m); !strings.Contains(got, "[ ] frontend-design") || !strings.Contains(got, "[x] tui-design") {
		t.Fatalf("unmarking one:\n%s", got)
	}
}

func TestTUICopyFromTheGlobalSkillsWithTabAndCancellingDiscardsEverything(t *testing.T) {
	w := newCopyTUI(t)
	w.mc.h.WriteFile(".agents/skills/gs/SKILL.md", "---\nname: gs\ndescription: A global skill.\n---\n")
	homeBefore, destBefore := w.mc.hash(), sumTree(t, w.dest)
	m := w.open()
	pressRun(m, "p")
	pressRun(m, "tab")
	got := screen(m)
	if !strings.Contains(got, "Desde: "+text.CopyOrigin(app.CopyFromGlobal)) || !strings.Contains(got, "gs") {
		t.Fatalf("the global picker:\n%s", got)
	}
	copyMoveTo(t, m, "gs")
	pressRun(m, "space")
	pressRun(m, "enter")
	if plan := screen(m); !strings.Contains(plan, "desde tus skills globales") {
		t.Fatalf("the plan:\n%s", plan)
	}
	pressRun(m, "esc")
	if got := screen(m); !strings.Contains(got, "No se confirmó") && !strings.Contains(strings.ToLower(got), "no se") {
		t.Fatalf("after cancelling:\n%s", got)
	}
	if sumTree(t, w.dest) != destBefore || w.mc.hash() != homeBefore {
		t.Fatal("a cancelled copy left something: the project, the staging or the history")
	}
}

func TestTUICopyTabGoesBackToTheOriginAndEscLeaves(t *testing.T) {
	w := newCopyTUI(t)
	m := w.open()
	w.openPicker(m, w.origin)
	pressRun(m, "tab") // global
	if !strings.Contains(screen(m), "Desde: "+text.CopyOrigin(app.CopyFromGlobal)) {
		t.Fatalf("not global:\n%s", screen(m))
	}
	pressRun(m, "tab") // back to asking for a project
	if !strings.Contains(screen(m), "Ruta del proyecto de origen") {
		t.Fatalf("not asking for the origin:\n%s", screen(m))
	}
	pressRun(m, "esc")
	if strings.Contains(screen(m), "Ruta del proyecto de origen") {
		t.Fatalf("esc did not leave:\n%s", screen(m))
	}
}

func TestTUICopyRefusesAnOriginThatIsNotAnotherProject(t *testing.T) {
	w := newCopyTUI(t)
	m := w.open()
	w.openPicker(m, w.dest)
	if got := screen(m); !strings.Contains(got, "no sirve como origen") {
		t.Fatalf("the project itself as origin:\n%s", got)
	}
}

func TestTUICopyKeyDoesNothingOutsideAProject(t *testing.T) {
	mc := newMachine(t)
	m := open(t, newProjectTUIApp(t, mc, ""))
	pressRun(m, "3")
	pressRun(m, "p")
	if got := screen(m); strings.Contains(got, "Ruta del proyecto de origen") {
		t.Fatalf("the copy opened without a project:\n%s", got)
	}
}

func TestTUICopyInEnglish(t *testing.T) {
	w := newCopyTUI(t)
	text.UseLanguage("en")
	t.Cleanup(func() { text.UseLanguage("es") })
	m := w.open()
	pressRun(m, "p")
	if got := screen(m); !strings.Contains(got, "Copy skills into this project") || !strings.Contains(got, "Path of the origin project") {
		t.Fatalf("English question:\n%s", got)
	}
	typeText(m, w.origin)
	pressRun(m, "enter")
	copyMoveTo(t, m, "alpha")
	pressRun(m, "space")
	pressRun(m, "enter")
	plan := screen(m)
	pressRun(m, "v")
	plan += screen(m)
	for _, want := range []string{"Copy 1 skills into this project from " + w.origin, "Copy 1 skills into this project?", "the skills folders of other agents are not linked"} {
		if !strings.Contains(flat(plan), flat(want)) {
			t.Fatalf("English plan lacks %q:\n%s", want, plan)
		}
	}
	if strings.Contains(plan, "Copiar") || strings.Contains(plan, "Distribución") {
		t.Fatalf("Spanish in the English plan:\n%s", plan)
	}
}

func TestTUICopyASkillThatIsThereUnderItsOriginalNameCannotBeMarked(t *testing.T) {
	w := newCopyTUI(t)
	writeTUIProjectSkill(t, w.origin, ".agents/skills/MySkill/SKILL.md", "---\nname: MySkill\n---\n")
	writeTUIProjectSkill(t, w.origin, ".agents/skills/My Tool/SKILL.md", "---\nname: My Tool\n---\n")
	writeTUIProjectSkill(t, w.dest, ".claude/skills/MySkill/SKILL.md", "---\nname: MySkill\n---\nmine\n")
	writeTUIProjectSkill(t, w.dest, ".agents/skills/My Tool/SKILL.md", "---\nname: My Tool\n---\nmine\n")
	m := w.open()
	w.openPicker(m, w.origin)
	for _, n := range []string{"My Tool", "MySkill"} {
		copyMoveTo(t, m, n)
		pressRun(m, "space")
		if got := screen(m); strings.Contains(got, "[x] "+n) || !strings.Contains(got, n+"  — ya está en este proyecto") {
			t.Fatalf("%s:\n%s", n, got)
		}
	}
}

func TestTUICopyQuittingWhileThePlanIsShownDiscardsItsStaging(t *testing.T) {
	for _, key := range []string{"ctrl+c"} { // q does nothing while a plan is shown
		w := newCopyTUI(t)
		homeBefore := w.mc.hash()
		m := w.open()
		w.openPicker(m, w.origin)
		copyMoveTo(t, m, "alpha")
		pressRun(m, "space")
		pressRun(m, "enter")
		if !strings.Contains(screen(m), "¿Copiar 1 skills a este proyecto?") {
			t.Fatalf("%s: no plan:\n%s", key, screen(m))
		}
		if _, err := os.Stat(w.mc.p.StagingDir()); err != nil {
			t.Fatalf("%s: the plan staged nothing: %v", key, err)
		}
		pressRun(m, key)
		if _, err := os.Stat(w.mc.p.StagingDir()); !os.IsNotExist(err) {
			t.Errorf("%s: quitting left the staging: %v", key, err)
		}
		if w.mc.hash() != homeBefore {
			t.Errorf("%s: quitting left something in the home", key)
		}
	}
}
