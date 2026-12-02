package tui_test

import (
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
	"github.com/Deca2242/skillhub/internal/shared/contenthash"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// A skill the lock of the project records and the project lacks, in the TUI
// (docs/design-v3.md 6.4).

const tuiBetaMD = "---\nname: beta\ndescription: Beta skill.\n---\n# Beta\n"

type missingWorld struct {
	*machine
	proj, commit, contentHash string
}

func (w *missingWorld) path(rel string) string { return filepath.Join(w.proj, filepath.FromSlash(rel)) }

func (w *missingWorld) lock() string {
	b, _ := os.ReadFile(w.path("skills-lock.json"))
	return string(b)
}

func (w *missingWorld) writeLock(commit, hash string) {
	w.t.Helper()
	c := ""
	if commit != "" {
		c = "      \"commit\": \"" + commit + "\",\n"
	}
	body := "{\n  \"version\": 2,\n  \"skills\": {\n    \"beta\": {\n      \"source\": \"acme/tools\",\n" + c +
		"      \"sourceType\": \"github\",\n      \"skillPath\": \"skills/beta/SKILL.md\",\n      \"computedHash\": \"" + hash + "\"\n    }\n  }\n}\n"
	if err := os.WriteFile(w.path("skills-lock.json"), []byte(body), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func newMissingWorld(t *testing.T) *missingWorld {
	t.Helper()
	mc := newMachine(t)
	mc.gh.AddRepo("acme/tools", "main")
	writeTUIProjectSkill(t, mc.upstream, "skills/beta/SKILL.md", tuiBetaMD)
	writeTUIProjectSkill(t, mc.upstream, "skills/beta/notes.md", "notes\n")
	commit := mc.gh.Commit(t, "acme/tools", "main", mc.upstream)
	hash, err := contenthash.Dir(filepath.Join(mc.upstream, "skills", "beta"))
	if err != nil {
		t.Fatal(err)
	}
	w := &missingWorld{machine: mc, proj: realTUITempDir(t), commit: commit, contentHash: hash}
	w.writeLock(commit, hash)
	return w
}

func (w *missingWorld) app() *app.App {
	w.t.Helper()
	files := fsadapter.NewFileOps(w.p.Guard())
	agents, err := data.LoadAgents(w.p, files)
	if err != nil {
		w.t.Fatal(err)
	}
	git := fakes.NewGit()
	clone, err := filepath.EvalSymlinks(w.h.Path(graphtest.KarpathyClone))
	if err != nil {
		w.t.Fatal(err)
	}
	git.AddClone(clone, ports.CloneStatus{
		Remote: "https://github.com/multica-ai/andrej-karpathy-skills.git", Branch: "main",
		Upstream: "origin/main", Head: "1111111111111111111111111111111111111111", Clean: true,
	})
	lock := skillslock.New(w.p, files)
	src := fsadapter.NewSourceOps(w.p.Guard())
	d := app.Deps{
		Paths: w.p, Agents: agents, Files: files, Dirs: fsadapter.NewScanner(w.p.Guard()),
		Lock: lock, ManagedLock: lock, Links: fsadapter.NewLinkOps(w.p.Guard()),
		State: statefile.New(w.p), Insights: statefile.New(w.p), Settings: settings.New(w.p), GitHub: w.gh, Git: git,
		Notifier: fakes.NewNotifier(), Background: fakes.NewBackgroundService(), Clock: w.clock, ProcDir: w.proc,
		ProjectDir: w.proj, Project: fsadapter.NewProjectOps(w.p.Guard()),
		ProjectLock: projectlock.New(w.p, w.proj, files, files),
		StageSkill: func(from, to string) (projectcopy.Staged, error) {
			got, err := src.StageSkill(from, to)
			return projectcopy.Staged{TreeSHA: got.TreeSHA, ContentHash: got.ContentHash}, err
		},
	}
	if w.deps != nil {
		w.deps(&d)
	}
	a, err := app.New(d)
	if err != nil {
		w.t.Fatalf("app.New: %v", err)
	}
	return a
}

func (w *missingWorld) open() *tui.Model {
	w.t.Helper()
	m := openSized(w.t, w.app(), goldenWidth, 40)
	for range 60 {
		if m.SelectedIDForTest() == "missing:beta" {
			return m
		}
		pressRun(m, "down")
	}
	w.t.Fatalf("the missing row was not reached; selected %q\n%s", m.SelectedIDForTest(), screen(m))
	return m
}

func TestTUIAMissingSkillShowsAsMissingFromTheProjectAndOffersTheInstall(t *testing.T) {
	w := newMissingWorld(t)
	m := w.open()
	got := screen(m)
	for _, want := range []string{text.TUIMissingShort, text.TUIActionInstallProject, text.TUIMissingWhy} {
		if !strings.Contains(flat(got), flat(want)) {
			t.Errorf("the screen lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, text.TUIActionCopyProject) {
		t.Errorf("the copy from the globals is offered with no matching global skill:\n%s", got)
	}
	// Enter and e do nothing on a row without a folder.
	before := w.hash()
	pressRun(m, "e")
	pressRun(m, "enter")
	if m.InPlanForTest() || w.hash() != before {
		t.Fatalf("e or enter on a missing row planned or wrote:\n%s", screen(m))
	}
}

func TestTUIAnEntryWithItsFolderIsNotShownAsMissing(t *testing.T) {
	w := newMissingWorld(t)
	writeTUIProjectSkill(t, w.proj, ".agents/skills/beta/SKILL.md", tuiBetaMD)
	m := openSized(t, w.app(), goldenWidth, 40)
	if strings.Contains(screen(m), text.TUIMissingShort) {
		t.Fatalf("an entry with a folder is shown as missing:\n%s", screen(m))
	}
}

func TestTUIInstallingAMissingSkillGoesThroughThePlanAndUndoKeepsTheEntry(t *testing.T) {
	w := newMissingWorld(t)
	lockBefore := w.lock()
	m := w.open()

	pressRun(m, "i")
	if !m.InPlanForTest() {
		t.Fatalf("i did not open the plan; status=%q\n%s", m.StatusForTest(), screen(m))
	}
	plan := flat(screen(m))
	for _, want := range []string{"beta", "acme/tools", w.commit[:7], flat("El skills-lock.json del proyecto no se toca")} {
		if !strings.Contains(plan, flat(want)) {
			t.Errorf("the plan lacks %q:\n%s", want, screen(m))
		}
	}
	// The reviewed copy waits in skillhub's staging, as an install's does; the
	// project is untouched until the user approves.
	if fileExists(w.path(".agents/skills/beta")) || w.lock() != lockBefore {
		t.Fatal("the plan wrote to the project")
	}

	// n cancels: nothing is left behind.
	pressRun(m, "n")
	if m.InPlanForTest() || fileExists(w.path(".agents/skills/beta")) || w.lock() != lockBefore {
		t.Fatalf("n kept the plan or changed the project:\n%s", screen(m))
	}
	if left, _ := os.ReadDir(w.p.InstallStagingDir()); len(left) > 0 {
		t.Fatalf("n left the reviewed copy in staging: %v", left)
	}

	pressRun(m, "i")
	pressRun(m, "s")
	if b, _ := os.ReadFile(w.path(".agents/skills/beta/SKILL.md")); string(b) != tuiBetaMD {
		t.Fatalf("the skill was not installed: %q\n%s", b, screen(m))
	}
	if got, _ := os.Readlink(w.path(".claude/skills/beta")); got != "../../.agents/skills/beta" {
		t.Fatalf("link %q", got)
	}
	if w.lock() != lockBefore {
		t.Fatalf("the lock changed:\n%s", w.lock())
	}

	pressRun(m, "z")
	if !m.InPlanForTest() {
		t.Fatalf("z did not open the undo plan; status=%q", m.StatusForTest())
	}
	pressRun(m, "s")
	if _, err := os.Lstat(w.path(".agents/skills/beta")); !os.IsNotExist(err) {
		t.Fatalf("undo left the folder: %v", err)
	}
	if w.lock() != lockBefore {
		t.Fatal("undo changed the lock")
	}
}

func TestTUIAPlanWithWarningsRunsOnlyWithTheExplicitKey(t *testing.T) {
	w := newMissingWorld(t)
	w.writeLock(w.commit, strings.Repeat("0", 64))
	m := w.open()

	pressRun(m, "i")
	if !m.InPlanForTest() {
		t.Fatalf("i did not open the plan; status=%q", m.StatusForTest())
	}
	if !strings.Contains(flat(screen(m)), flat(text.TUIConfirmFooterWarn)) {
		t.Errorf("the footer does not name the key for the warnings:\n%s", screen(m))
	}
	for _, k := range []string{"s", "y", "enter"} {
		pressRun(m, k)
		if !m.InPlanForTest() || fileExists(w.path(".agents/skills/beta")) {
			t.Fatalf("%s approved a plan with warnings:\n%s", k, screen(m))
		}
	}
	pressRun(m, "a")
	if m.InPlanForTest() || !fileExists(w.path(".agents/skills/beta/SKILL.md")) {
		t.Fatalf("a did not apply the plan:\n%s", screen(m))
	}
}

func TestTUIAMissingSkillOfAnotherOriginOffersNoInstall(t *testing.T) {
	w := newMissingWorld(t)
	body := "{\n  \"version\": 2,\n  \"skills\": {\n    \"beta\": {\n      \"source\": \"../beta\",\n      \"sourceType\": \"local\",\n      \"computedHash\": \"" + w.contentHash + "\"\n    }\n  }\n}\n"
	if err := os.WriteFile(w.path("skills-lock.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	m := w.open()
	if strings.Contains(screen(m), text.TUIActionInstallProject) {
		t.Fatalf("an entry that cannot be restored offers the install:\n%s", screen(m))
	}
	pressRun(m, "i")
	if m.InPlanForTest() || fileExists(w.path(".agents/skills/beta")) {
		t.Fatalf("i planned for an entry that cannot be restored:\n%s", screen(m))
	}
}

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func TestTUISaludListsAMissingSkillInWords(t *testing.T) {
	w := newMissingWorld(t)
	m := openSized(t, w.app(), goldenWidth, 40)
	pressRun(m, "4")
	got := flat(screen(m))
	if !strings.Contains(got, flat("Faltan en el proyecto")) || strings.Contains(got, "missing_in_project") {
		t.Fatalf("Salud does not name the missing skill in plain words:\n%s", screen(m))
	}
}

// A restore that fails while it runs leaves nothing in the staging, neither
// the copy it staged nor the reviewed download.
func TestTUIARestoreThatFailsWhileItRunsLeavesNoStaging(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes everywhere")
	}
	w := newMissingWorld(t)
	writeTUIProjectSkill(t, w.proj, ".agents/skills/alpha/SKILL.md", "---\nname: alpha\n---\n")
	m := w.open()
	pressRun(m, "i")
	if !m.InPlanForTest() {
		t.Fatalf("i did not open the plan; status=%q", m.StatusForTest())
	}
	root := w.path(".agents/skills")
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	pressRun(m, "s")
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if fileExists(w.path(".agents/skills/beta")) {
		t.Fatal("the restore ran in a folder that cannot be written")
	}
	for _, dir := range []string{w.p.StagingDir(), w.p.InstallStagingDir()} {
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s left %v", dir, left)
		}
	}
}

// With a global skill that has the provenance and the content the lock
// records, the row offers copying it, on a key no other part of the screen
// takes, and the key reaches the plan.
func TestTUICopyingAMissingSkillFromMyGlobalsIsReachableFromTheRow(t *testing.T) {
	w := newMissingWorld(t)
	writeTUIProjectSkill(t, w.h.Path(".agents/skills/beta"), "SKILL.md", tuiBetaMD)
	writeTUIProjectSkill(t, w.h.Path(".agents/skills/beta"), "notes.md", "notes\n")
	global := "{\n  \"version\": 3,\n  \"skills\": {\n    \"beta\": {\n      \"source\": \"acme/tools\",\n      \"sourceType\": \"github\",\n      \"skillPath\": \"skills/beta/SKILL.md\",\n      \"skillFolderHash\": \"abc\"\n    }\n  },\n  \"dismissed\": {}\n}\n"
	if err := os.WriteFile(w.p.SkillsLockFile(), []byte(global), 0o644); err != nil {
		t.Fatal(err)
	}
	lockBefore := w.lock()
	m := w.open()
	if !strings.Contains(flat(screen(m)), flat(text.TUIActionCopyProject)) {
		t.Fatalf("the row does not offer the copy:\n%s", screen(m))
	}
	pressRun(m, text.TUICopyKey)
	if !m.InPlanForTest() || m.StatusForTest() != "" && strings.Contains(m.StatusForTest(), "Ajustes") {
		t.Fatalf("the key did not open the plan; status=%q\n%s", m.StatusForTest(), screen(m))
	}
	if !strings.Contains(flat(screen(m)), flat("tus skills globales")) {
		t.Fatalf("the plan is not the copy from the globals:\n%s", screen(m))
	}
	pressRun(m, "s")
	if b, _ := os.ReadFile(w.path(".agents/skills/beta/SKILL.md")); string(b) != tuiBetaMD || w.lock() != lockBefore {
		t.Fatalf("the copy did not run as expected:\n%s", screen(m))
	}
}

// The repair Salud offers for a missing skill is the same flow as the key of
// its row: it opens the restore plan, not a repair the repair package would
// refuse as changed.
func TestTUISaludRepairOfAMissingSkillOpensTheRestorePlan(t *testing.T) {
	w := newMissingWorld(t)
	a := w.app()
	m := openSized(t, a, goldenWidth, 40)
	pressRun(m, "4")
	for range findingIndex(t, a, "missing_in_project:beta") {
		pressRun(m, "down")
	}
	pressRun(m, "enter")
	if !strings.Contains(screen(m), "install_in_project") && !strings.Contains(flat(screen(m)), flat("Instalar")) {
		t.Fatalf("Salud does not list the repair:\n%s", screen(m))
	}
	pressRun(m, "enter")
	if !m.InPlanForTest() {
		t.Fatalf("the repair did not open the plan; status=%q\n%s", m.StatusForTest(), screen(m))
	}
	if !strings.Contains(flat(screen(m)), flat("¿Instalar beta en el proyecto?")) {
		t.Fatalf("the plan is not the restore of beta:\n%s", screen(m))
	}
	pressRun(m, "s")
	if b, _ := os.ReadFile(w.path(".agents/skills/beta/SKILL.md")); string(b) != tuiBetaMD {
		t.Fatalf("the skill was not installed:\n%s", screen(m))
	}
}

// Rule R6: a project lock that cannot be read is said on the Skills screen and
// in Salud, and no skill is shown missing over it.
func TestTUISaysWhatTheProjectCouldNotRead(t *testing.T) {
	w := newMissingWorld(t)
	if err := os.WriteFile(w.path("skills-lock.json"), []byte("<<<<<<< HEAD\n{}\n=======\n{}\n>>>>>>> x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := openSized(t, w.app(), goldenWidth, 40)
	for _, tab := range []string{"1", "4"} {
		pressRun(m, tab)
		got := flat(screen(m))
		if !strings.Contains(got, flat("No se pudo leer")) || !strings.Contains(got, "skills-lock.json") {
			t.Errorf("tab %s does not say the project lock could not be read:\n%s", tab, screen(m))
		}
		if strings.Contains(got, flat(text.TUIMissingShort)) || strings.Contains(got, flat("Faltan en el proyecto")) {
			t.Errorf("tab %s shows a skill missing over a lock it could not read:\n%s", tab, screen(m))
		}
	}
}
