package projectcopy_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/clock"
	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/projectlock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

func TestMain(m *testing.M) { testsupport.Main(m) }

// K0 fixtures (docs/research/project-scope.md 8.1, 8.2 and 8.3).
const (
	alphaSkillMD = "---\nname: alpha\ndescription: Demo skill alpha.\n---\n# Alpha\nHello from alpha.\n"
	alphaGuide   = "# Guide\nSome detail.\n"
	betaSkillMD  = "---\nname: beta\ndescription: Demo skill beta.\n---\n# Beta\nHello from beta.\n"
	gammaSkillMD = "---\nname: gamma\ndescription: Demo skill gamma.\n---\n# Gamma\n"
	alphaHash    = "24e7c17c65e30b88fde2b19a53703c417cbb59e46a52644db651e897ff39e1dc"
	betaHash     = "32a228cb064f51ec6f406bbfbb3dd75874e9a6a867f674ae537acecca7724b2e"
	gammaHash    = "4bfd78539b8b3a950c1e65e93c32c80cc28c2d4d007bd8beea7880b5a61f0acf"
	commitDemo   = "0123456789abcdef0123456789abcdef01234567"
	commitOther  = "89abcdef0123456789abcdef0123456789abcdef"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(t, os.WriteFile(p, []byte(content), 0o644))
}

func entry(source, commit, skillPath, hash string) string {
	return fmt.Sprintf("{\n      \"source\": %q,\n      \"commit\": %q,\n      \"sourceType\": \"github\",\n      \"skillPath\": %q,\n      \"computedHash\": %q\n    }", source, commit, skillPath, hash)
}

// forbiddenLock is the global lock of an engine that must never touch it.
type forbiddenLock struct{ t *testing.T }

func (l forbiddenLock) bad(op string) { l.t.Errorf("the global lock was called: %s", op) }
func (l forbiddenLock) Read() (domain.SkillsLock, error) {
	l.bad("Read")
	return domain.SkillsLock{}, nil
}
func (l forbiddenLock) Hash() (string, error) { l.bad("Hash"); return "", nil }
func (l forbiddenLock) Park(string) (domain.ParkedEntry, error) {
	l.bad("Park")
	return domain.ParkedEntry{}, nil
}
func (l forbiddenLock) Unpark(domain.ParkedEntry) error { l.bad("Unpark"); return nil }
func (l forbiddenLock) Add(string, []byte) error        { l.bad("Add"); return nil }
func (l forbiddenLock) Remove(string, []byte) (domain.ParkedEntry, error) {
	l.bad("Remove")
	return domain.ParkedEntry{}, nil
}
func (l forbiddenLock) RestoreEntry(string, []byte) error { l.bad("RestoreEntry"); return nil }

type world struct {
	t       *testing.T
	h       *testsupport.Home
	dir     string
	srcRoot string
	eng     *engine.Engine
	planner *projectcopy.Planner
	pfs     *fsadapter.ProjectOps
	plock   *projectlock.Store
	stage   func(from, to string) (projectcopy.Staged, error)
}

func newWorld(t *testing.T) *world {
	t.Helper()
	h := testsupport.NewHome(t)
	p := h.Paths()
	dir := filepath.Join(filepath.Dir(h.Root()), "project")
	must(t, os.MkdirAll(dir, 0o755))
	write(t, dir, "README.md", "# project\n")
	files := fsadapter.NewFileOps(p.Guard())
	plock := projectlock.New(p, dir, files, files)
	pfs := fsadapter.NewProjectOps(p.Guard())
	eng := engine.New(engine.Deps{
		Paths: p, Files: files, Links: fsadapter.NewLinkOps(p.Guard()), Lock: forbiddenLock{t},
		State: statefile.New(p), Dirs: fsadapter.NewScanner(p.Guard()), Clock: clock.System{},
		ProjectDir: dir, ProjectFS: pfs, ProjectLock: plock,
	})
	w := &world{t: t, h: h, dir: dir, srcRoot: filepath.Join(filepath.Dir(h.Root()), "origin"), eng: eng, pfs: pfs, plock: plock}
	must(t, os.MkdirAll(w.srcRoot, 0o755))
	src := fsadapter.NewSourceOps(p.Guard())
	stage := func(from, to string) (projectcopy.Staged, error) {
		got, err := src.StageSkill(from, to)
		return projectcopy.Staged{TreeSHA: got.TreeSHA, ContentHash: got.ContentHash}, err
	}
	w.stage = stage
	w.planner = projectcopy.New(projectcopy.Deps{
		Paths: p, Engine: eng, Stage: stage, Project: pfs, Lock: plock, Files: files, ProjectDir: dir,
	})
	return w
}

// source writes a skill in the origin folder and returns its Source.
func (w *world) source(name string, files map[string]string, lock *projectcopy.LockSpec) projectcopy.Source {
	for rel, c := range files {
		write(w.t, filepath.Join(w.srcRoot, name), rel, c)
	}
	return projectcopy.Source{Dir: filepath.Join(w.srcRoot, name), Name: name, Lock: lock}
}

func (w *world) alpha() projectcopy.Source {
	return w.source("alpha", map[string]string{"SKILL.md": alphaSkillMD, "references/guide.md": alphaGuide},
		&projectcopy.LockSpec{Source: "example/demo-skills", SourceType: "github", Commit: commitDemo, SkillPath: "skills/alpha/SKILL.md"})
}

func (w *world) beta() projectcopy.Source {
	return w.source("beta", map[string]string{"SKILL.md": betaSkillMD},
		&projectcopy.LockSpec{Source: "example/demo-skills", SourceType: "github", Commit: commitDemo, SkillPath: "skills/beta/SKILL.md"})
}

func (w *world) gamma() projectcopy.Source {
	return w.source("gamma", map[string]string{"SKILL.md": gammaSkillMD},
		&projectcopy.LockSpec{Source: "example/other-skills", SourceType: "github", Commit: commitOther, SkillPath: "gamma/SKILL.md"})
}

func (w *world) apply(p projectcopy.Plan) engine.Outcome {
	w.t.Helper()
	out, err := w.eng.Apply(w.t.Context(), p.Plan)
	must(w.t, err)
	return out
}

func (w *world) path(rel string) string { return filepath.Join(w.dir, filepath.FromSlash(rel)) }

func (w *world) lock() string {
	b, _ := os.ReadFile(w.path("skills-lock.json"))
	return string(b)
}

func (w *world) stagingEmpty() bool {
	entries, err := os.ReadDir(w.h.Paths().StagingDir())
	return errors.Is(err, iofs.ErrNotExist) || (err == nil && len(entries) == 0)
}

func sum(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	must(t, err)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestPlanOfAnEmptyProjectLeavesWhatNpxSkillsAddLeaves(t *testing.T) {
	w := newWorld(t)
	p, err := w.planner.Plan([]projectcopy.Source{w.alpha(), w.beta()})
	must(t, err)
	if p.Preview.Layout != projectcopy.LayoutNpx {
		t.Fatalf("layout %v", p.Preview.Layout)
	}
	w.apply(p)
	wantLock := "{\n  \"version\": 2,\n  \"skills\": {\n    \"alpha\": " + entry("example/demo-skills", commitDemo, "skills/alpha/SKILL.md", alphaHash) +
		",\n    \"beta\": " + entry("example/demo-skills", commitDemo, "skills/beta/SKILL.md", betaHash) + "\n  }\n}\n"
	if w.lock() != wantLock {
		t.Fatalf("lock:\n%s\nwant:\n%s", w.lock(), wantLock)
	}
	for rel, want := range map[string]string{".agents/skills/alpha/SKILL.md": alphaSkillMD, ".agents/skills/alpha/references/guide.md": alphaGuide, ".agents/skills/beta/SKILL.md": betaSkillMD} {
		if b, _ := os.ReadFile(w.path(rel)); string(b) != want {
			t.Fatalf("%s: %q", rel, b)
		}
	}
	for _, n := range []string{"alpha", "beta"} {
		if got, err := os.Readlink(w.path(".claude/skills/" + n)); err != nil || got != "../../.agents/skills/"+n {
			t.Fatalf("link %s: %q, %v", n, got, err)
		}
	}
	if !w.stagingEmpty() {
		// The staged copies stay until the caller discards the plan (K1b).
		must(t, p.Discard())
		if !w.stagingEmpty() {
			t.Fatal("Discard left the staging directory")
		}
	}
}

func TestSecondBatchKeepsTheFirstAndSortsTheLock(t *testing.T) {
	w := newWorld(t)
	p, err := w.planner.Plan([]projectcopy.Source{w.alpha(), w.beta()})
	must(t, err)
	w.apply(p)
	before := sum(t, w.path(".agents/skills/alpha/SKILL.md"))
	p2, err := w.planner.Plan([]projectcopy.Source{w.gamma()})
	must(t, err)
	w.apply(p2)
	if sum(t, w.path(".agents/skills/alpha/SKILL.md")) != before {
		t.Fatal("an existing skill changed")
	}
	if !strings.Contains(w.lock(), "\"beta\": {") || strings.Index(w.lock(), "\"beta\"") > strings.Index(w.lock(), "\"gamma\"") {
		t.Fatalf("lock:\n%s", w.lock())
	}
}

func TestLayoutFollowsTheDestinationOnlyWhenItIsUnambiguous(t *testing.T) {
	linkA := func(w *world, name string) { // this repo's layout: real in .claude, link in .agents
		write(t, w.dir, ".claude/skills/"+name+"/SKILL.md", "x")
		must(t, os.MkdirAll(w.path(".agents/skills"), 0o755))
		must(t, os.Symlink("../../.claude/skills/"+name, w.path(".agents/skills/"+name)))
	}
	cases := map[string]struct {
		setup func(w *world)
		want  projectcopy.Layout
	}{
		"empty":            {func(w *world) {}, projectcopy.LayoutNpx},
		"only A":           {func(w *world) { linkA(w, "old1"); linkA(w, "old2") }, projectcopy.LayoutInverted},
		"A and B":          {func(w *world) { linkA(w, "old1"); write(t, w.dir, ".agents/skills/old2/SKILL.md", "x") }, projectcopy.LayoutNpx},
		"only B":           {func(w *world) { write(t, w.dir, ".agents/skills/old/SKILL.md", "x") }, projectcopy.LayoutNpx},
		"only in .claude":  {func(w *world) { write(t, w.dir, ".claude/skills/old/SKILL.md", "x") }, projectcopy.LayoutNpx},
		"A and a stranger": {func(w *world) { linkA(w, "old1"); write(t, w.dir, ".claude/skills/odd/SKILL.md", "x") }, projectcopy.LayoutNpx},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			c.setup(w)
			before := snapshotTree(t, w.dir)
			p, err := w.planner.Plan([]projectcopy.Source{w.gamma()})
			must(t, err)
			if p.Preview.Layout != c.want {
				t.Fatalf("layout %v, want %v", p.Preview.Layout, c.want)
			}
			w.apply(p)
			real, link := ".agents/skills/gamma", ".claude/skills/gamma"
			target := "../../.agents/skills/gamma"
			if c.want == projectcopy.LayoutInverted {
				real, link, target = link, real, "../../.claude/skills/gamma"
			}
			if _, err := os.Stat(w.path(real + "/SKILL.md")); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.Readlink(w.path(link)); got != target {
				t.Fatalf("link %q, want %q", got, target)
			}
			// What was there is exactly as it was.
			after := snapshotTree(t, w.dir)
			for k, v := range before {
				if after[k] != v {
					t.Fatalf("%s changed: %s -> %s", k, v, after[k])
				}
			}
		})
	}
}

func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	must(t, filepath.WalkDir(root, func(p string, d iofs.DirEntry, err error) error {
		if err != nil || p == root {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		info, _ := os.Lstat(p)
		switch {
		case info.Mode()&iofs.ModeSymlink != 0:
			l, _ := os.Readlink(p)
			out[rel] = "link " + l
		case info.IsDir():
			out[rel] = "dir"
		default:
			out[rel] = "file " + sum(t, p)
		}
		return nil
	}))
	return out
}

func TestPlanRefusesWhatIsAlreadyThereAndWritesNothing(t *testing.T) {
	plant := map[string]func(w *world){
		"folder":     func(w *world) { write(t, w.dir, ".agents/skills/alpha/SKILL.md", "mine") },
		"claude dir": func(w *world) { write(t, w.dir, ".claude/skills/alpha/SKILL.md", "mine") },
		"link": func(w *world) {
			must(t, os.MkdirAll(w.path(".claude/skills"), 0o755))
			must(t, os.Symlink("nowhere", w.path(".claude/skills/alpha")))
		},
		"entry only": func(w *world) {
			write(t, w.dir, "skills-lock.json", "{\n  \"version\": 2,\n  \"skills\": {\n    \"alpha\": "+entry("a/b", commitDemo, "x/SKILL.md", alphaHash)+"\n  }\n}\n")
		},
	}
	for name, mk := range plant {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			src := w.alpha()
			mk(w)
			before := snapshotTree(t, w.dir)
			_, err := w.planner.Plan([]projectcopy.Source{src})
			if !errors.Is(err, projectcopy.ErrAlreadyThere) {
				t.Fatalf("want ErrAlreadyThere, got %v", err)
			}
			if d := mapDiff(before, snapshotTree(t, w.dir)); d != "" {
				t.Fatal(d)
			}
			if !w.stagingEmpty() {
				t.Fatal("a failed plan left staged copies")
			}
		})
	}
}

func mapDiff(a, b map[string]string) string {
	for k, v := range a {
		if b[k] != v {
			return "changed " + k
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			return "new " + k
		}
	}
	return ""
}

func TestPlanRefusesALinkThatLeavesTheSkill(t *testing.T) {
	w := newWorld(t)
	src := w.alpha()
	secret := filepath.Join(w.srcRoot, "secret.txt")
	must(t, os.WriteFile(secret, []byte("secret"), 0o600))
	must(t, os.Symlink("../secret.txt", filepath.Join(src.Dir, "leak.md")))
	_, err := w.planner.Plan([]projectcopy.Source{src})
	if !errors.Is(err, fsadapter.ErrSourceLinkEscapes) {
		t.Fatalf("want ErrSourceLinkEscapes, got %v", err)
	}
	if !w.stagingEmpty() {
		t.Fatal("a failed plan left staged copies")
	}
	if _, err := os.Lstat(w.path(".agents")); err == nil {
		t.Fatal("something was written in the project")
	}
}

func TestInternalLinksOfTheSourceBecomeRealFiles(t *testing.T) {
	w := newWorld(t)
	src := w.alpha()
	must(t, os.Symlink("references/guide.md", filepath.Join(src.Dir, "alias.md")))
	p, err := w.planner.Plan([]projectcopy.Source{src})
	must(t, err)
	w.apply(p)
	info, err := os.Lstat(w.path(".agents/skills/alpha/alias.md"))
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("alias.md: %v, %v", info, err)
	}
}

func TestPlanBlocksOnAnUnreadablePlace(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	t.Run("destination root", func(t *testing.T) {
		w := newWorld(t)
		write(t, w.dir, ".agents/skills/zeta/SKILL.md", "z")
		root := w.path(".agents/skills")
		src := w.alpha()
		must(t, os.Chmod(root, 0))
		t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
		_, err := w.planner.Plan([]projectcopy.Source{src})
		if !errors.Is(err, ports.ErrScanIncomplete) {
			t.Fatalf("want ErrScanIncomplete, got %v", err)
		}
		if !w.stagingEmpty() {
			t.Fatal("staged copies left")
		}
	})
	t.Run("destination folder", func(t *testing.T) {
		w := newWorld(t)
		write(t, w.dir, ".claude/skills/zeta/SKILL.md", "z")
		dir := w.path(".claude/skills/zeta")
		src := w.alpha()
		must(t, os.Chmod(dir, 0))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		_, err := w.planner.Plan([]projectcopy.Source{src})
		if !errors.Is(err, ports.ErrScanIncomplete) {
			t.Fatalf("want ErrScanIncomplete, got %v", err)
		}
	})
	t.Run("source", func(t *testing.T) {
		w := newWorld(t)
		src := w.alpha()
		hidden := filepath.Join(src.Dir, "references")
		must(t, os.Chmod(hidden, 0))
		t.Cleanup(func() { _ = os.Chmod(hidden, 0o755) })
		if _, err := w.planner.Plan([]projectcopy.Source{src}); err == nil {
			t.Fatal("a source that cannot be read was planned")
		}
		if !w.stagingEmpty() {
			t.Fatal("staged copies left")
		}
	})
}

func TestPlanRefusesADestinationRootThatIsALink(t *testing.T) {
	w := newWorld(t)
	outside := filepath.Join(filepath.Dir(w.dir), "outside")
	must(t, os.MkdirAll(outside, 0o755))
	must(t, os.MkdirAll(w.path(".agents"), 0o755))
	must(t, os.Symlink(outside, w.path(".agents/skills")))
	_, err := w.planner.Plan([]projectcopy.Source{w.alpha()})
	if !errors.Is(err, projectcopy.ErrDestinationUnusable) {
		t.Fatalf("want ErrDestinationUnusable, got %v", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatal("something was written through the link")
	}
}

func TestProvenanceBecomesAnEntryOnlyWhenThereIsOne(t *testing.T) {
	w := newWorld(t)
	manual := w.source("manual", map[string]string{"SKILL.md": "---\nname: manual\n---\n"}, nil)
	git := w.source("viagit", map[string]string{"SKILL.md": "---\nname: viagit\n---\n"},
		&projectcopy.LockSpec{Source: "https://git.example.com/t/s.git", SourceType: "git", SourceURL: "https://git.example.com/t/s.git", SkillPath: "viagit/SKILL.md"})
	p, err := w.planner.Plan([]projectcopy.Source{manual, git})
	must(t, err)
	w.apply(p)
	l := w.lock()
	if strings.Contains(l, "\"manual\"") {
		t.Fatalf("an entry was invented:\n%s", l)
	}
	if !strings.Contains(l, "\"sourceUrl\": \"https://git.example.com/t/s.git\"") || strings.Contains(l, "\"ref\"") || strings.Contains(l, "\"commit\"") {
		t.Fatalf("lock:\n%s", l)
	}
	// github entries never carry a sourceUrl.
	w2 := newWorld(t)
	p2, err := w2.planner.Plan([]projectcopy.Source{w2.alpha()})
	must(t, err)
	w2.apply(p2)
	if strings.Contains(w2.lock(), "sourceUrl") {
		t.Fatal("a github entry carries sourceUrl")
	}
}

func TestPlanRefusesProvenanceItCannotWrite(t *testing.T) {
	bad := map[string]*projectcopy.LockSpec{
		"local":      {Source: "../x", SourceType: "local", SkillPath: "x/SKILL.md"},
		"well-known": {Source: "example.com", SourceType: "well-known", SkillPath: "x/SKILL.md"},
		"no source":  {SourceType: "github", SkillPath: "x/SKILL.md"},
		"short sha":  {Source: "a/b", SourceType: "github", Commit: "abc", SkillPath: "x/SKILL.md"},
		"no path":    {Source: "a/b", SourceType: "github"},
	}
	for name, spec := range bad {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			s := w.source("x", map[string]string{"SKILL.md": "x"}, spec)
			if _, err := w.planner.Plan([]projectcopy.Source{s}); !errors.Is(err, projectcopy.ErrUnsupportedProvenance) {
				t.Fatalf("want ErrUnsupportedProvenance, got %v", err)
			}
			if !w.stagingEmpty() {
				t.Fatal("staged copies left")
			}
		})
	}
}

func TestFolderNamesFollowSanitizeNameOfNpx(t *testing.T) {
	for in, want := range map[string]string{
		"alpha": "alpha", "My Skill!": "my-skill", "  ": "unnamed-skill", ".hidden": "hidden",
		"a/b": "a-b", "Foo_Bar.v2": "foo_bar.v2", "--x--": "x", "": "unnamed-skill", "é": "unnamed-skill",
		strings.Repeat("a", 300): strings.Repeat("a", 255),
	} {
		if got := projectcopy.SanitizeName(in); got != want {
			t.Errorf("SanitizeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlanRefusesTwoSkillsWithTheSameFolder(t *testing.T) {
	w := newWorld(t)
	a := w.source("x", map[string]string{"SKILL.md": "x"}, nil)
	b := w.source("y", map[string]string{"SKILL.md": "y"}, nil)
	b.Name = "X"
	if _, err := w.planner.Plan([]projectcopy.Source{a, b}); !errors.Is(err, projectcopy.ErrDuplicate) {
		t.Fatalf("want ErrDuplicate, got %v", err)
	}
	if _, err := w.planner.Plan(nil); err == nil {
		t.Fatal("an empty plan was accepted")
	}
}

func TestPlanSaysWhichAgentFoldersItDoesNotWrite(t *testing.T) {
	w := newWorld(t)
	p, err := w.planner.Plan([]projectcopy.Source{w.alpha()})
	must(t, err)
	if p.Batch == nil || len(p.Batch.Notes) == 0 || !strings.Contains(p.Batch.Notes[0], ".agents/skills") {
		t.Fatalf("notes: %+v", p.Batch)
	}
}

func TestACopyIsUndoneByTheEngineLeavingTheRestAlone(t *testing.T) {
	w := newWorld(t)
	write(t, w.dir, "notes.txt", "mine\n")
	before := snapshotTree(t, w.dir)
	p, err := w.planner.Plan([]projectcopy.Source{w.alpha(), w.beta()})
	must(t, err)
	out := w.apply(p)
	must(t, p.Discard())
	edited := w.path(".agents/skills/alpha/SKILL.md")
	must(t, os.WriteFile(edited, []byte("edited\n"), 0o644))
	undo, err := w.eng.UndoPlan(out.SnapshotID)
	must(t, err)
	if len(undo.Batch.Kept) != 1 || undo.Batch.Kept[0].Folder != "alpha" {
		t.Fatalf("kept: %+v", undo.Batch.Kept)
	}
	_, err = w.eng.Apply(t.Context(), undo)
	must(t, err)
	if b, _ := os.ReadFile(edited); string(b) != "edited\n" {
		t.Fatal("the edit was lost")
	}
	if _, err := os.Lstat(w.path(".agents/skills/beta")); err == nil {
		t.Fatal("beta is still there")
	}
	after := snapshotTree(t, w.dir)
	if after["notes.txt"] != before["notes.txt"] || after["README.md"] != before["README.md"] {
		t.Fatal("a file of the project changed")
	}
}

func TestTheGlobalLockIsNeverTouched(t *testing.T) {
	w := newWorld(t)
	global := w.h.Paths().SkillsLockFile()
	must(t, os.MkdirAll(filepath.Dir(global), 0o755))
	must(t, os.WriteFile(global, []byte("{\"version\":3,\"skills\":{}}"), 0o644))
	p, err := w.planner.Plan([]projectcopy.Source{w.alpha()})
	must(t, err)
	w.apply(p)
	if b, _ := os.ReadFile(global); string(b) != "{\"version\":3,\"skills\":{}}" {
		t.Fatal("the global lock changed")
	}
}

func TestNoCommandOfGitRuns(t *testing.T) {
	w := newWorld(t)
	p, err := w.planner.Plan([]projectcopy.Source{w.alpha()})
	must(t, err)
	w.apply(p)
	if _, err := os.Lstat(w.path(".git")); err == nil {
		t.Fatal("a .git appeared")
	}
}
