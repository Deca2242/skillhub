package cli_test

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
	"github.com/Deca2242/skillhub/internal/shared/contenthash"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// Bringing back a skill the lock of the project records and the project lacks
// (docs/design-v3.md 6.4), through «skillhub doctor» and «doctor fix».

const cliBetaMD = "---\nname: beta\ndescription: Beta skill.\n---\n# Beta\n"

type mw struct {
	*machine
	proj        string
	commit      string
	contentHash string
}

func (w *mw) path(rel string) string { return filepath.Join(w.proj, filepath.FromSlash(rel)) }

func (w *mw) lock() string {
	b, _ := os.ReadFile(w.path("skills-lock.json"))
	return string(b)
}

func (w *mw) writeProjectLock(commit, hash string) {
	w.t.Helper()
	c := ""
	if commit != "" {
		c = "      \"commit\": \"" + commit + "\",\n"
	}
	must(w.t, os.WriteFile(w.path("skills-lock.json"), []byte("{\n  \"version\": 2,\n  \"skills\": {\n    \"beta\": {\n      \"source\": \"acme/tools\",\n"+c+
		"      \"sourceType\": \"github\",\n      \"skillPath\": \"skills/beta/SKILL.md\",\n      \"computedHash\": \""+hash+"\"\n    }\n  }\n}\n"), 0o644))
}

func newMW(t *testing.T) *mw {
	t.Helper()
	m := newMachine(t)
	m.gh.AddRepo("acme/tools", "main")
	writeProjectSkillFile(t, m.upstream, "skills/beta/SKILL.md", cliBetaMD)
	writeProjectSkillFile(t, m.upstream, "skills/beta/notes.md", "notes\n")
	commit := m.gh.Commit(t, "acme/tools", "main", m.upstream)
	hash, err := contenthash.Dir(filepath.Join(m.upstream, "skills", "beta"))
	must(t, err)
	w := &mw{machine: m, proj: filepath.Join(filepath.Dir(m.h.Root()), "proj-cli-k2"), commit: commit, contentHash: hash}
	must(t, os.MkdirAll(w.proj, 0o755))
	w.writeProjectLock(commit, hash)
	return w
}

func (w *mw) run(stdin string, args ...string) result {
	w.t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.Run(args, cli.Env{
		Stdin: strings.NewReader(stdin), Stdout: &stdout, Stderr: &stderr,
		Interactive: w.interactive, Executable: "/opt/skillhub/bin/skillhub",
		NewApp: func() (*app.App, error) {
			files := fsadapter.NewFileOps(w.p.Guard())
			lock := skillslock.New(w.p, files)
			agents, err := data.LoadAgents(w.p, files)
			if err != nil {
				return nil, err
			}
			src := fsadapter.NewSourceOps(w.p.Guard())
			return app.New(app.Deps{
				Paths: w.p, Agents: agents, Files: files, Dirs: fsadapter.NewScanner(w.p.Guard()),
				Lock: lock, ManagedLock: lock, Links: fsadapter.NewLinkOps(w.p.Guard()),
				State: statefile.New(w.p), Settings: settings.New(w.p), GitHub: w.gh, Git: w.git,
				Notifier: fakes.NewNotifier(), Background: fakes.NewBackgroundService(), Clock: w.clock, ProcDir: w.proc,
				ProjectDir: w.proj, Project: fsadapter.NewProjectOps(w.p.Guard()),
				ProjectLock: projectlock.New(w.p, w.proj, files, files),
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

func (w *mw) ok(args ...string) result {
	w.t.Helper()
	r := w.run("", args...)
	if r.code != 0 {
		w.t.Fatalf("skillhub %v: exit %d\nstdout: %s\nstderr: %s", args, r.code, r.stdout, r.stderr)
	}
	return r
}

func TestDoctorListsAMissingSkillOfTheProjectAndNothingElse(t *testing.T) {
	w := newMW(t)
	got := w.ok("doctor")
	if !strings.Contains(got.stdout, "missing_in_project:beta") || !strings.Contains(got.stdout, "falta en el proyecto") {
		t.Fatalf("doctor:\n%s", got.stdout)
	}
	js := w.ok("doctor", "--json")
	if !strings.Contains(js.stdout, `"id": "missing_in_project:beta"`) && !strings.Contains(js.stdout, `"id":"missing_in_project:beta"`) {
		t.Fatalf("doctor --json:\n%s", js.stdout)
	}
	// With the folder there, there is no warning.
	writeProjectSkillFile(t, w.proj, ".agents/skills/beta/SKILL.md", cliBetaMD)
	if got := w.ok("doctor"); strings.Contains(got.stdout, "missing_in_project") {
		t.Fatalf("doctor with the folder there:\n%s", got.stdout)
	}
}

func TestFixInstallsTheMissingSkillAfterReviewAndPlanAndUndoKeepsTheEntry(t *testing.T) {
	w := newMW(t)
	lockBefore := w.lock()

	// Review and plan: nothing is written.
	home := listTree(t, w.h.Root())
	shown := w.ok("doctor", "fix", "missing_in_project:beta", "--dry-run")
	for _, want := range []string{
		"Revisión de beta", "notes.md", "SKILL.md",
		"Plan: Instalar beta en el proyecto desde GitHub", "commit " + w.commit[:7], "El lock no se escribe",
		"copiar a " + w.path(".agents/skills/beta") + " los archivos revisados", "crear el enlace " + w.path(".claude/skills/beta"),
		"--plan ",
	} {
		if !strings.Contains(shown.stdout, want) {
			t.Errorf("the preview lacks %q:\n%s", want, shown.stdout)
		}
	}
	if after := listTree(t, w.h.Root()); !slices.Equal(after, home) || w.lock() != lockBefore {
		t.Fatalf("the dry run wrote something:\n%s", lineDiff(home, after))
	}

	// A wrong identifier is refused and nothing changes.
	bad := w.run("", "doctor", "fix", "missing_in_project:beta", "--yes", "--plan", strings.Repeat("0", 64))
	if bad.code == 0 || fileExists(w.path(".agents/skills/beta")) {
		t.Fatalf("a wrong identifier: exit %d\n%s", bad.code, bad.stderr)
	}

	// Approved: the folder and the link appear, the lock is as it was.
	id := planID(t, shown.stdout)
	done := w.ok("doctor", "fix", "missing_in_project:beta", "--yes", "--plan", id)
	if !strings.Contains(done.stdout, "Hecho.") || !strings.Contains(done.stdout, "skillhub undo v2:restore-missing --to ") {
		t.Fatalf("result:\n%s", done.stdout)
	}
	if b, _ := os.ReadFile(w.path(".agents/skills/beta/SKILL.md")); string(b) != cliBetaMD {
		t.Fatalf("beta: %q", b)
	}
	if got, _ := os.Readlink(w.path(".claude/skills/beta")); got != "../../.agents/skills/beta" {
		t.Fatalf("link %q", got)
	}
	if w.lock() != lockBefore {
		t.Fatalf("the lock changed:\n%s", w.lock())
	}
	if w.lastV2().Target != "v2:restore-missing" {
		t.Fatalf("journal %+v", w.lastV2())
	}
	if got := w.ok("doctor"); strings.Contains(got.stdout, "missing_in_project") {
		t.Fatalf("doctor after the install:\n%s", got.stdout)
	}

	// Undo: the folder and the link go, the entry stays.
	preview := w.ok("undo", "v2:restore-missing", "--dry-run")
	w.ok("undo", "v2:restore-missing", "--yes", "--plan", planID(t, preview.stdout))
	if fileExists(w.path(".agents/skills/beta")) || fileExists(w.path(".claude/skills/beta")) {
		t.Fatal("undo left the restored skill")
	}
	if w.lock() != lockBefore {
		t.Fatal("undo changed the lock")
	}
}

func TestFixNeedsTheExplicitApprovalOfTheWarnings(t *testing.T) {
	w := newMW(t)
	w.writeProjectLock(w.commit, strings.Repeat("0", 64))
	lockBefore := w.lock()
	shown := w.ok("doctor", "fix", "missing_in_project:beta", "--dry-run")
	if !strings.Contains(shown.stdout, "AVISO: el contenido ya no coincide con lo bloqueado") || !strings.Contains(shown.stdout, w.contentHash) {
		t.Fatalf("the preview does not warn:\n%s", shown.stdout)
	}
	id := planID(t, shown.stdout)

	refused := w.run("", "doctor", "fix", "missing_in_project:beta", "--yes", "--plan", id)
	if refused.code == 0 || !strings.Contains(refused.stderr, "--approve-warnings") || fileExists(w.path(".agents/skills/beta")) {
		t.Fatalf("without the approval: exit %d\nstdout: %s\nstderr: %s", refused.code, refused.stdout, refused.stderr)
	}
	w.ok("doctor", "fix", "missing_in_project:beta", "--yes", "--plan", id, "--approve-warnings")
	if !fileExists(w.path(".agents/skills/beta/SKILL.md")) || w.lock() != lockBefore {
		t.Fatal("the approved plan did not run as expected")
	}
}

func TestFixOfAnEntryWithoutACommitSaysItInstallsTheTip(t *testing.T) {
	w := newMW(t)
	w.writeProjectLock("", w.contentHash)
	lockBefore := w.lock()
	shown := w.ok("doctor", "fix", "missing_in_project:beta", "--dry-run")
	if !strings.Contains(shown.stdout, "el lock no registra un commit fijado") || !strings.Contains(shown.stdout, "commit "+w.commit[:7]) {
		t.Fatalf("the preview does not say it installs the tip:\n%s", shown.stdout)
	}
	refused := w.run("", "doctor", "fix", "missing_in_project:beta", "--yes", "--plan", planID(t, shown.stdout))
	if refused.code == 0 || fileExists(w.path(".agents/skills/beta")) {
		t.Fatalf("the tip was installed without approval: exit %d", refused.code)
	}
	w.ok("doctor", "fix", "missing_in_project:beta", "--yes", "--plan", planID(t, shown.stdout), "--approve-warnings")
	if w.lock() != lockBefore || strings.Contains(w.lock(), "ref") {
		t.Fatalf("the lock changed or got a ref:\n%s", w.lock())
	}
}

func TestFixCopiesFromTheGlobalsOnlyWhenTheyMatch(t *testing.T) {
	w := newMW(t)
	// Without a matching global copy only the install is offered.
	got := w.run("", "doctor", "fix", "missing_in_project:beta", "--repair", "copy_from_global", "--dry-run")
	if got.code == 0 || fileExists(w.path(".agents/skills/beta")) {
		t.Fatalf("copy_from_global without a global copy: exit %d\n%s", got.code, got.stdout)
	}
	// A global copy with the same provenance and content.
	writeProjectSkillFile(t, w.h.Path(".agents/skills/beta"), "SKILL.md", cliBetaMD)
	writeProjectSkillFile(t, w.h.Path(".agents/skills/beta"), "notes.md", "notes\n")
	must(t, os.WriteFile(w.p.SkillsLockFile(), []byte("{\n  \"version\": 3,\n  \"skills\": {\n    \"beta\": {\n      \"source\": \"acme/tools\",\n      \"sourceType\": \"github\",\n      \"skillPath\": \"skills/beta/SKILL.md\",\n      \"skillFolderHash\": \"abc\"\n    }\n  },\n  \"dismissed\": {}\n}\n"), 0o644))
	lockBefore := w.lock()

	// Two repairs are offered, so one must be chosen.
	if both := w.run("", "doctor", "fix", "missing_in_project:beta", "--dry-run"); both.code == 0 || !strings.Contains(both.stderr, "copy_from_global") {
		t.Fatalf("two repairs without --repair: exit %d\n%s", both.code, both.stderr)
	}
	callsBefore := len(w.gh.Calls())
	shown := w.ok("doctor", "fix", "missing_in_project:beta", "--repair", "copy_from_global", "--dry-run")
	if !strings.Contains(shown.stdout, "Plan: Copiar beta al proyecto desde tus skills globales") {
		t.Fatalf("preview:\n%s", shown.stdout)
	}
	w.ok("doctor", "fix", "missing_in_project:beta", "--repair", "copy_from_global", "--yes", "--plan", planID(t, shown.stdout))
	if !fileExists(w.path(".agents/skills/beta/SKILL.md")) || w.lock() != lockBefore {
		t.Fatal("the copy did not run as expected")
	}
	if len(w.gh.Calls()) != callsBefore {
		t.Fatal("copying from the globals used the network")
	}
}

func TestFixOfAnEntryThatCannotBeRestoredSaysWhy(t *testing.T) {
	w := newMW(t)
	must(t, os.WriteFile(w.path("skills-lock.json"), []byte("{\n  \"version\": 2,\n  \"skills\": {\n    \"beta\": {\n      \"source\": \"../beta\",\n      \"sourceType\": \"local\",\n      \"computedHash\": \""+w.contentHash+"\"\n    }\n  }\n}\n"), 0o644))
	got := w.run("", "doctor", "fix", "missing_in_project:beta")
	if got.code == 0 || !strings.Contains(got.stderr, "no permite restaurarla desde GitHub") {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", got.code, got.stdout, got.stderr)
	}
}

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// listTree lists every path under root, with its kind, so that two listings
// tell what a command left behind, empty folders included.
func listTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	must(t, filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if p == filepath.Join(root, ".cache") {
			return nil // the XDG level above skillhub's own cache folder
		}
		line := p + " " + info.Mode().String()
		if info.Mode().IsRegular() {
			line += " " + strings.Repeat("x", int(info.Size()%7))
		}
		out = append(out, line)
		return nil
	}))
	return out
}

// --to and --canonical belong to other repairs: with a missing skill they are
// refused, as with any finding, and nothing changes.
func TestFixOfAMissingSkillRefusesToAndCanonical(t *testing.T) {
	w := newMW(t)
	lockBefore := w.lock()
	shown := w.ok("doctor", "fix", "missing_in_project:beta", "--dry-run")
	id := planID(t, shown.stdout)
	for _, opt := range [][]string{{"--to", "cursor"}, {"--canonical", "/tmp/x"}} {
		args := append([]string{"doctor", "fix", "missing_in_project:beta", "--yes", "--plan", id}, opt...)
		got := w.run("", args...)
		if got.code == 0 || strings.Contains(got.stdout, "Hecho.") || !strings.Contains(got.stderr, opt[0]) {
			t.Errorf("%v: exit %d\nstdout: %s\nstderr: %s", opt, got.code, got.stdout, got.stderr)
		}
		if fileExists(w.path(".agents/skills/beta")) || w.lock() != lockBefore {
			t.Fatalf("%v changed the project", opt)
		}
	}
}

// A restore that fails while it runs leaves nothing in the staging: neither
// the copy it staged nor the reviewed download.
func TestFixThatFailsWhileItRunsLeavesNoStaging(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes everywhere")
	}
	w := newMW(t)
	writeProjectSkillFile(t, w.proj, ".agents/skills/alpha/SKILL.md", "---\nname: alpha\n---\n")
	shown := w.ok("doctor", "fix", "missing_in_project:beta", "--dry-run")
	id := planID(t, shown.stdout)
	root := w.path(".agents/skills")
	must(t, os.Chmod(root, 0o555))
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	got := w.run("", "doctor", "fix", "missing_in_project:beta", "--yes", "--plan", id)
	must(t, os.Chmod(root, 0o755))
	if got.code == 0 {
		t.Fatalf("the restore ran in a folder that cannot be written:\n%s", got.stdout)
	}
	for _, dir := range []string{w.p.StagingDir(), w.p.InstallStagingDir()} {
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s left %v", dir, left)
		}
	}
	if fileExists(w.path(".agents/skills/beta")) || fileExists(w.path(".claude/skills/beta")) {
		t.Fatal("a failed restore left part of the skill")
	}
}

// Rule R6: when the project cannot be read, doctor says what, on the error
// output as for the global reading, and reports no skill missing over it.
func TestDoctorSaysWhatTheProjectCouldNotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	for name, c := range map[string]struct {
		setup func(t *testing.T, w *mw)
		path  string
	}{
		"a lock with a merge conflict": {
			setup: func(t *testing.T, w *mw) {
				must(t, os.WriteFile(w.path("skills-lock.json"), []byte("<<<<<<< HEAD\n{}\n=======\n{}\n>>>>>>> x\n"), 0o644))
			},
			path: "skills-lock.json",
		},
		"a folder that cannot be read": {
			setup: func(t *testing.T, w *mw) {
				writeProjectSkillFile(t, w.proj, ".claude/skills/other/SKILL.md", "x")
				must(t, os.Chmod(w.path(".claude/skills"), 0))
				t.Cleanup(func() { _ = os.Chmod(w.path(".claude/skills"), 0o755) })
			},
			path: ".claude/skills/beta",
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newMW(t)
			c.setup(t, w)
			for _, args := range [][]string{{"doctor"}, {"doctor", "--json"}} {
				got := w.run("", args...)
				want := "No se pudo leer " + w.path(c.path)
				if !strings.Contains(got.stderr, want) || !strings.Contains(got.stderr, text.UnreadNote) {
					t.Errorf("%v: stderr lacks %q:\n%s", args, want, got.stderr)
				}
				if strings.Contains(got.stdout, "missing_in_project") {
					t.Errorf("%v reports a skill missing over what it could not read:\n%s", args, got.stdout)
				}
			}
		})
	}
}
