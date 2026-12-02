package cli_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/projectlock"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/entrypoints/cli"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// K0 fixtures (docs/research/project-scope.md 8.1).
const (
	pcAlphaMD   = "---\nname: alpha\ndescription: Demo skill alpha.\n---\n# Alpha\nHello from alpha.\n"
	pcGuide     = "# Guide\nSome detail.\n"
	pcAlphaHash = "24e7c17c65e30b88fde2b19a53703c417cbb59e46a52644db651e897ff39e1dc"
	pcCommit    = "0123456789abcdef0123456789abcdef01234567"
)

func pcEntry(source, commit, skillPath, hash string) string {
	return "{\n      \"source\": \"" + source + "\",\n      \"commit\": \"" + commit + "\",\n      \"sourceType\": \"github\",\n      \"skillPath\": \"" +
		skillPath + "\",\n      \"computedHash\": \"" + hash + "\"\n    }"
}

type pcWorld struct {
	m            *machine
	dest, origin string
}

func newPCWorld(t *testing.T) *pcWorld {
	t.Helper()
	m := newMachine(t)
	base := filepath.Dir(m.h.Root())
	w := &pcWorld{m: m, dest: filepath.Join(base, "dest"), origin: filepath.Join(base, "origin")}
	for _, d := range []string{w.dest, w.origin} {
		must(t, os.MkdirAll(d, 0o755))
	}
	writeProjectSkillFile(t, w.dest, "README.md", "# dest\n")
	// A real home already has the XDG cache folder skillhub's cache lives in.
	must(t, os.MkdirAll(filepath.Dir(m.p.CacheDir()), 0o755))
	writeProjectSkillFile(t, w.origin, ".agents/skills/alpha/SKILL.md", pcAlphaMD)
	writeProjectSkillFile(t, w.origin, ".agents/skills/alpha/references/guide.md", pcGuide)
	must(t, os.MkdirAll(filepath.Join(w.origin, ".claude/skills"), 0o755))
	must(t, os.Symlink("../../.agents/skills/alpha", filepath.Join(w.origin, ".claude/skills/alpha")))
	writeProjectSkillFile(t, w.origin, ".claude/skills/manual/SKILL.md", "---\nname: manual\ndescription: By hand.\n---\n")
	writeProjectSkillFile(t, w.origin, "skills-lock.json", "{\n  \"version\": 2,\n  \"skills\": {\n    \"alpha\": "+pcEntry("example/demo-skills", pcCommit, "skills/alpha/SKILL.md", pcAlphaHash)+"\n  }\n}\n")
	return w
}

// run runs the command line inside the destination project, with the ports a
// copy needs.
func (w *pcWorld) run(stdin string, args ...string) result {
	return w.runIn(w.dest, stdin, args...)
}

func (w *pcWorld) runIn(projectDir, stdin string, args ...string) result {
	w.m.t.Helper()
	m := w.m
	var stdout, stderr bytes.Buffer
	code := cli.Run(args, cli.Env{
		Stdin: strings.NewReader(stdin), Stdout: &stdout, Stderr: &stderr,
		Interactive: m.interactive, Executable: "/opt/skillhub/bin/skillhub",
		NewApp: func() (*app.App, error) {
			files := fsadapter.NewFileOps(m.p.Guard())
			agents, err := data.LoadAgents(m.p, files)
			if err != nil {
				return nil, err
			}
			lock := skillslock.New(m.p, files)
			src := fsadapter.NewSourceOps(m.p.Guard())
			return app.New(app.Deps{
				Paths: m.p, Agents: agents, Files: files, Dirs: fsadapter.NewScanner(m.p.Guard()),
				Lock: lock, ManagedLock: lock, Links: fsadapter.NewLinkOps(m.p.Guard()),
				State: statefile.New(m.p), Settings: settings.New(m.p), GitHub: m.gh, Git: m.git,
				Notifier: fakes.NewNotifier(), Background: fakes.NewBackgroundService(), Clock: m.clock,
				ProcDir: m.proc, ProjectDir: projectDir, Project: fsadapter.NewProjectOps(m.p.Guard()),
				ProjectLock:     projectlock.New(m.p, projectDir, files, files),
				OpenProjectLock: func(dir string) projectcopy.Lock { return projectlock.New(m.p, dir, files, files) },
				StageSkill: func(from, to string) (projectcopy.Staged, error) {
					got, err := src.StageSkill(from, to)
					return projectcopy.Staged{TreeSHA: got.TreeSHA, ContentHash: got.ContentHash}, err
				},
			})
		},
		TUI: func(io.Writer, io.Writer) int { return 0 },
	})
	return result{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

func pcTreeSum(t *testing.T, dir string) string {
	t.Helper()
	sum := sha256.New()
	must(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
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
	}))
	return hex.EncodeToString(sum.Sum(nil))
}

func pcRead(t *testing.T, root, rel string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	return string(b)
}

var planToken = regexp.MustCompile(`--yes --plan ([0-9a-f]+)`)

func TestProjectCopyDryRunShowsThePlanAndWritesNothing(t *testing.T) {
	w := newPCWorld(t)
	destBefore, originBefore, homeBefore := pcTreeSum(t, w.dest), pcTreeSum(t, w.origin), w.m.hash()
	r := w.run("", "project", "copy", "--from", w.origin, "--skill", "alpha", "--dry-run")
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	for _, want := range []string{
		"Plan: Copiar 1 skills a este proyecto desde " + w.origin,
		"alpha → alpha (con su entrada en skills-lock.json)",
		"Distribución: la carpeta real en .agents/skills y el enlace en .claude/skills",
		"Solo se escriben .agents/skills y .claude/skills: las carpetas de otros agentes no se enlazan.",
		"skillhub no ejecuta git en el proyecto",
		"copiar a " + filepath.Join(w.dest, ".agents/skills/alpha") + " los archivos revisados",
		"añadir al skills-lock.json del proyecto las entradas",
		"Identificador del plan: ",
		"--yes --plan ",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("the plan lacks %q:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "%!") {
		t.Errorf("a format error in the plan:\n%s", r.stdout)
	}
	if strings.Contains(r.stdout, "skills folders of other agents") {
		t.Errorf("an English text in the Spanish plan:\n%s", r.stdout)
	}
	if pcTreeSum(t, w.dest) != destBefore || pcTreeSum(t, w.origin) != originBefore {
		t.Fatal("a dry run wrote in a project")
	}
	if w.m.hash() != homeBefore {
		t.Fatal("a dry run left something in the home: staging, state or history")
	}
	if len(w.m.git.Calls()) != 0 {
		t.Fatalf("git was called: %v", w.m.git.Calls())
	}
}

func TestProjectCopyAppliesWithYesAndThePlanIdentifier(t *testing.T) {
	w := newPCWorld(t)
	globalLock := pcRead(t, filepath.Dir(w.m.p.SkillsLockFile()), filepath.Base(w.m.p.SkillsLockFile()))
	shown := w.run("", "project", "copy", "--from", w.origin, "--skill", "alpha", "--skill", "manual", "--dry-run")
	id := planToken.FindStringSubmatch(shown.stdout)
	if shown.code != 0 || id == nil {
		t.Fatalf("exit %d\n%s%s", shown.code, shown.stdout, shown.stderr)
	}
	r := w.run("", "project", "copy", "--from", w.origin, "--skill", "manual", "--skill", "alpha", "--yes", "--plan", id[1])
	if r.code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "Hecho.") || !strings.Contains(r.stdout, "Para deshacerlo: skillhub undo v2:copy --to ") {
		t.Fatalf("stdout:\n%s", r.stdout)
	}
	if got := pcRead(t, w.dest, ".agents/skills/alpha/SKILL.md"); got != pcAlphaMD {
		t.Fatalf("alpha: %q", got)
	}
	if tgt, err := os.Readlink(filepath.Join(w.dest, ".claude/skills/alpha")); err != nil || tgt != "../../.agents/skills/alpha" {
		t.Fatalf("link %q %v", tgt, err)
	}
	want := "{\n  \"version\": 2,\n  \"skills\": {\n    \"alpha\": " + pcEntry("example/demo-skills", pcCommit, "skills/alpha/SKILL.md", pcAlphaHash) + "\n  }\n}\n"
	if got := pcRead(t, w.dest, "skills-lock.json"); got != want {
		t.Fatalf("lock:\n%s\nwant:\n%s", got, want)
	}
	if pcRead(t, filepath.Dir(w.m.p.SkillsLockFile()), filepath.Base(w.m.p.SkillsLockFile())) != globalLock {
		t.Fatal("the global lock changed")
	}
	if _, err := os.Stat(w.m.p.StagingDir()); !os.IsNotExist(err) {
		t.Fatalf("the staging was left: %v", err)
	}
	if len(w.m.git.Calls()) != 0 {
		t.Fatalf("git was called: %v", w.m.git.Calls())
	}
	// Undo takes out what was copied.
	snap := regexp.MustCompile(`--to (\S+)`).FindStringSubmatch(r.stdout)
	if snap == nil {
		t.Fatalf("no snapshot in:\n%s", r.stdout)
	}
	u := w.run("", "undo", "v2:copy", "--to", snap[1], "--dry-run")
	if u.code != 0 {
		t.Fatalf("undo exit %d\n%s%s", u.code, u.stdout, u.stderr)
	}
	id2 := planToken.FindStringSubmatch(u.stdout)
	if id2 == nil {
		t.Fatalf("undo shows no plan identifier:\n%s", u.stdout)
	}
	if u := w.run("", "undo", "v2:copy", "--to", snap[1], "--yes", "--plan", id2[1]); u.code != 0 {
		t.Fatalf("undo exit %d\n%s%s", u.code, u.stdout, u.stderr)
	}
	if _, err := os.Lstat(filepath.Join(w.dest, ".agents/skills/alpha")); !os.IsNotExist(err) {
		t.Fatalf("alpha is still there: %v", err)
	}
}

func TestProjectCopyAsksInATerminalAndDiscardsWhatIsDeclined(t *testing.T) {
	w := newPCWorld(t)
	w.m.interactive = true
	homeBefore, destBefore := w.m.hash(), pcTreeSum(t, w.dest)
	no := w.run("n\n", "project", "copy", "--from", w.origin, "--skill", "alpha")
	if no.code == 0 || !strings.Contains(no.stderr, text.NotConfirmed) {
		t.Fatalf("exit %d\n%s%s", no.code, no.stdout, no.stderr)
	}
	if pcTreeSum(t, w.dest) != destBefore || w.m.hash() != homeBefore {
		t.Fatal("a declined copy left something: the project or the staging")
	}
	yes := w.run("s\n", "project", "copy", "--from", w.origin, "--skill", "alpha")
	if yes.code != 0 || !strings.Contains(yes.stdout, "Hecho.") {
		t.Fatalf("exit %d\n%s%s", yes.code, yes.stdout, yes.stderr)
	}
	if pcRead(t, w.dest, ".agents/skills/alpha/SKILL.md") != pcAlphaMD {
		t.Fatal("alpha was not copied")
	}
}

func TestProjectCopyWithoutNonInteractiveApprovalRefusesAndDiscards(t *testing.T) {
	w := newPCWorld(t)
	homeBefore := w.m.hash()
	r := w.run("", "project", "copy", "--from", w.origin, "--skill", "alpha")
	if r.code == 0 || !strings.Contains(r.stderr, text.NeedsTerminal) {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if w.m.hash() != homeBefore {
		t.Fatal("a refused copy left the staging")
	}
}

func TestProjectCopyWithoutASelectionListsWhatTheOriginOffers(t *testing.T) {
	w := newPCWorld(t)
	writeProjectSkillFile(t, w.dest, ".agents/skills/manual/SKILL.md", "---\nname: manual\n---\n")
	destBefore, homeBefore := pcTreeSum(t, w.dest), w.m.hash()
	r := w.run("", "project", "copy", "--from", w.origin)
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	for _, want := range []string{"Skills que ofrece " + w.origin, "alpha", "manual  — ya está en este proyecto", "--theme <id> o --skill <nombre>"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("the list lacks %q:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "alpha  —") {
		t.Errorf("alpha is marked but it is not in the project:\n%s", r.stdout)
	}
	if pcTreeSum(t, w.dest) != destBefore || w.m.hash() != homeBefore {
		t.Fatal("listing wrote something")
	}
}

func TestProjectCopyFromTheGlobalSkillsAndByTheme(t *testing.T) {
	w := newPCWorld(t)
	w.m.h.WriteFile(".agents/skills/tui-design/SKILL.md", "---\nname: tui-design\ndescription: Terminal UI design.\n---\n")
	w.m.h.WriteFile(".agents/skills/go-testing/SKILL.md", "---\nname: go-testing\ndescription: Go tests.\n---\n")
	tree, err := treehash.Dir(w.m.h.Path(".agents/skills/tui-design"))
	must(t, err)
	w.m.writeLock([]domain.LockEntry{{Name: "tui-design", Source: "example/skills", SourceType: "github", SkillPath: "tui-design/SKILL.md", SkillFolderHash: tree.SHA}})
	theme := app.InsightOfName("tui-design").Themes[0]
	r := w.run("", "project", "copy", "--from", "global", "--theme", theme, "--dry-run")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "desde tus skills globales") || !strings.Contains(r.stdout, "tui-design → tui-design (con su entrada en skills-lock.json)") {
		t.Fatalf("plan:\n%s", r.stdout)
	}
	if app.InsightOfName("go-testing").Themes[0] != theme && strings.Contains(r.stdout, "go-testing") {
		t.Fatalf("a skill of another theme was selected:\n%s", r.stdout)
	}
	// An unknown theme is refused before reading the origin, with the valid ids.
	bad := w.run("", "project", "copy", "--from", "global", "--theme", "no-such-theme", "--dry-run")
	if bad.code == 0 || !strings.Contains(bad.stderr, "no existe") || !strings.Contains(bad.stderr, "design") {
		t.Fatalf("exit %d\n%s%s", bad.code, bad.stdout, bad.stderr)
	}
	// A known theme the origin has no skill of is refused as not offered.
	none := w.run("", "project", "copy", "--from", "global", "--theme", "media", "--dry-run")
	if none.code == 0 || !strings.Contains(none.stderr, "no ofrece") {
		t.Fatalf("exit %d\n%s%s", none.code, none.stdout, none.stderr)
	}
}

func TestProjectCopyRefusesWhatIsAlreadyInTheProject(t *testing.T) {
	w := newPCWorld(t)
	writeProjectSkillFile(t, w.dest, ".claude/skills/alpha/SKILL.md", "---\nname: alpha\n---\nmine\n")
	destBefore, homeBefore := pcTreeSum(t, w.dest), w.m.hash()
	r := w.run("", "project", "copy", "--from", w.origin, "--skill", "alpha", "--dry-run")
	if r.code == 0 || !strings.Contains(r.stderr, "la skill ya está en este proyecto") || r.stdout != "" {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if pcTreeSum(t, w.dest) != destBefore || w.m.hash() != homeBefore {
		t.Fatal("a refused copy wrote something")
	}
}

func TestProjectCopyRefusesAPlanThatChanged(t *testing.T) {
	w := newPCWorld(t)
	shown := w.run("", "project", "copy", "--from", w.origin, "--skill", "alpha", "--dry-run")
	id := planToken.FindStringSubmatch(shown.stdout)
	if id == nil {
		t.Fatal(shown.stdout)
	}
	writeProjectSkillFile(t, w.origin, ".agents/skills/alpha/references/guide.md", "# changed\n")
	destBefore, homeBefore := pcTreeSum(t, w.dest), w.m.hash()
	r := w.run("", "project", "copy", "--from", w.origin, "--skill", "alpha", "--yes", "--plan", id[1])
	if r.code == 0 || !strings.Contains(r.stderr, "el plan cambió") {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if pcTreeSum(t, w.dest) != destBefore || w.m.hash() != homeBefore {
		t.Fatal("a plan that changed wrote something or left its staging")
	}
}

func TestProjectCopyNeedsAProjectAndAUsableOrigin(t *testing.T) {
	w := newPCWorld(t)
	for name, c := range map[string]struct {
		dir  string
		args []string
		want string
	}{
		"no project":    {"", []string{"--from", w.origin, "--skill", "alpha"}, "no hay un proyecto actual válido: ejecuta el comando dentro de la carpeta del proyecto"},
		"the project":   {w.dest, []string{"--from", w.dest, "--skill", "alpha"}, "el origen indicado no sirve"},
		"missing":       {w.dest, []string{"--from", filepath.Join(w.origin, "nope"), "--skill", "alpha"}, "el origen indicado no sirve"},
		"no from":       {w.dest, []string{"--skill", "alpha"}, "from"},
		"unknown skill": {w.dest, []string{"--from", w.origin, "--skill", "nope", "--dry-run"}, "no ofrece esa skill"},
	} {
		t.Run(name, func(t *testing.T) {
			before := w.m.hash()
			r := w.runIn(c.dir, "", append([]string{"project", "copy"}, c.args...)...)
			if r.code == 0 || !strings.Contains(r.stderr, c.want) {
				t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
			}
			if w.m.hash() != before {
				t.Fatal("a refusal wrote something")
			}
		})
	}
}

func TestProjectCopyDoesNotChangeTheOtherCommands(t *testing.T) {
	w := newPCWorld(t)
	// An App without the copy ports still serves every other command, and a
	// copy fails clearly instead of panicking.
	m := w.m
	r := m.run("", "project", "copy", "--from", "global", "--skill", "x", "--dry-run")
	if r.code == 0 || r.stderr == "" || strings.Contains(r.stderr, "panic") {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if s := m.run("", "scan", "--json"); s.code != 0 {
		t.Fatalf("scan exit %d\n%s", s.code, s.stderr)
	}
}

func TestProjectCopyInEnglish(t *testing.T) {
	w := newPCWorld(t)
	text.UseLanguage("en")
	t.Cleanup(func() { text.UseLanguage("es") })
	r := w.run("", "project", "copy", "--from", w.origin, "--skill", "alpha", "--dry-run")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	for _, want := range []string{
		"Plan: Copy 1 skills into this project from " + w.origin,
		"alpha → alpha (with its entry in skills-lock.json)",
		"Only .agents/skills and .claude/skills are written: the skills folders of other agents are not linked.",
		"skillhub does not run git in the project",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("English plan lacks %q:\n%s", want, r.stdout)
		}
	}
	for _, spanish := range []string{"Copiar", "Distribución", "las carpetas de otros agentes"} {
		if strings.Contains(r.stdout, spanish) {
			t.Errorf("a Spanish text in the English plan: %q\n%s", spanish, r.stdout)
		}
	}
	help := w.run("", "project", "copy", "--help")
	for _, want := range []string{"Copies skills into the current project", "--from", "--theme", "--skill", "--dry-run"} {
		if !strings.Contains(help.stdout, want) {
			t.Errorf("English help lacks %q:\n%s", want, help.stdout)
		}
	}
}

func TestProjectCopyHelpIsInSpanishAndListedUnderProject(t *testing.T) {
	w := newPCWorld(t)
	root := w.run("", "--help")
	if !strings.Contains(root.stdout, "project") || !strings.Contains(root.stdout, text.ProjectShort) {
		t.Fatalf("the root help does not list project:\n%s", root.stdout)
	}
	group := w.run("", "project", "--help")
	if group.code != 0 || !strings.Contains(group.stdout, "copy") || !strings.Contains(group.stdout, text.CopyShort) {
		t.Fatalf("project help:\n%s", group.stdout)
	}
	help := w.run("", "project", "copy", "--help")
	for _, want := range []string{"Copia skills al proyecto actual", "--from", "--theme", "--skill", "--dry-run", "--yes", "--plan", "skillhub no ejecuta git", "Temas: ", "design (Diseño e interfaz)", "testing ("} {
		if !strings.Contains(help.stdout, want) {
			t.Errorf("the help lacks %q:\n%s", want, help.stdout)
		}
	}
}

func TestProjectCopyTellsWhenItRewritesTheProjectLockInAnotherFormat(t *testing.T) {
	w := newPCWorld(t)
	writeProjectSkillFile(t, w.dest, "skills-lock.json", "{\r\n    \"version\": 2,\r\n    \"skills\": {}\r\n}\r\n")
	r := w.run("", "project", "copy", "--from", w.origin, "--skill", "alpha", "--dry-run")
	if r.code != 0 || !strings.Contains(r.stdout, "no está escrito como lo escribe «npx skills»") {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	plain := w.run("", "project", "copy", "--from", w.origin, "--skill", "manual", "--dry-run")
	if plain.code != 0 || strings.Contains(plain.stdout, "no está escrito como lo escribe") {
		t.Fatalf("a copy that adds no entry told about the lock:\n%s", plain.stdout)
	}
}

func TestProjectCopyKnowsASkillThatIsThereUnderItsOriginalName(t *testing.T) {
	w := newPCWorld(t)
	writeProjectSkillFile(t, w.origin, ".agents/skills/MySkill/SKILL.md", "---\nname: MySkill\n---\n")
	writeProjectSkillFile(t, w.origin, ".agents/skills/My Tool/SKILL.md", "---\nname: My Tool\n---\n")
	writeProjectSkillFile(t, w.dest, ".claude/skills/MySkill/SKILL.md", "---\nname: MySkill\n---\nmine\n")
	writeProjectSkillFile(t, w.dest, ".agents/skills/My Tool/SKILL.md", "---\nname: My Tool\n---\nmine\n")
	destBefore, homeBefore := pcTreeSum(t, w.dest), w.m.hash()
	for _, name := range []string{"MySkill", "My Tool"} {
		r := w.run("", "project", "copy", "--from", w.origin, "--skill", name, "--dry-run")
		if r.code == 0 || !strings.Contains(r.stderr, "la skill ya está en este proyecto") {
			t.Fatalf("%s: exit %d\n%s%s", name, r.code, r.stdout, r.stderr)
		}
	}
	listed := w.run("", "project", "copy", "--from", w.origin)
	if strings.Count(listed.stdout, "ya está en este proyecto") < 2 {
		t.Fatalf("the offer does not mark them:\n%s", listed.stdout)
	}
	if pcTreeSum(t, w.dest) != destBefore || w.m.hash() != homeBefore {
		t.Fatal("a refused copy wrote something")
	}
}

func TestProjectCopyWithAnUnknownThemeListsTheValidOnes(t *testing.T) {
	w := newPCWorld(t)
	destBefore, homeBefore := pcTreeSum(t, w.dest), w.m.hash()
	r := w.run("", "project", "copy", "--from", w.origin, "--theme", "Otra", "--dry-run")
	if r.code == 0 || r.stdout != "" || !strings.Contains(r.stderr, `El tema "Otra" no existe. Los temas son: `) || !strings.Contains(r.stderr, "design") {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if pcTreeSum(t, w.dest) != destBefore || w.m.hash() != homeBefore {
		t.Fatal("a refused copy wrote something")
	}
}

func TestProjectCopyWithAPendingOperationRefusesAndTouchesNothing(t *testing.T) {
	w := newPCWorld(t)
	// A plan that was shown and not applied, then an interrupted operation.
	first := w.run("", "project", "copy", "--from", w.origin, "--skill", "alpha", "--dry-run")
	if first.code != 0 {
		t.Fatal(first.stderr)
	}
	rec := engine.RecordFile(w.m.p)
	must(t, os.MkdirAll(filepath.Dir(rec), 0o755))
	must(t, os.WriteFile(rec, []byte("{}\n"), 0o600))
	writeProjectSkillFile(t, w.m.p.StagingDir(), "copy-0123456789abcdef/skill/SKILL.md", "x")
	destBefore, homeBefore := pcTreeSum(t, w.dest), w.m.hash()
	r := w.run("", "project", "copy", "--from", w.origin, "--skill", "alpha", "--dry-run")
	if r.code == 0 || r.stdout != "" {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if pcTreeSum(t, w.dest) != destBefore || w.m.hash() != homeBefore {
		t.Fatal("a refused dry run changed the state of skillhub")
	}
}
