package engine_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/projectlock"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

var (
	_ engine.ProjectLock = (*projectlock.Store)(nil)
	_ engine.ProjectFS   = (*fsadapter.ProjectOps)(nil)
)

// K0 fixtures (docs/research/project-scope.md 8.1 and 8.2).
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

// entryRaw is an entry as npx skills writes it, at depth zero.
func entryRaw(source, commit, skillPath, hash string) string {
	return fmt.Sprintf("{\n  \"source\": %q,\n  \"commit\": %q,\n  \"sourceType\": \"github\",\n  \"skillPath\": %q,\n  \"computedHash\": %q\n}", source, commit, skillPath, hash)
}

func nested(raw string) string { return strings.ReplaceAll(raw, "\n", "\n    ") }

func lockText(entries ...[2]string) string {
	if len(entries) == 0 {
		return "{\n  \"version\": 2,\n  \"skills\": {}\n}\n"
	}
	var parts []string
	for _, e := range entries {
		parts = append(parts, "    \""+e[0]+"\": "+nested(e[1]))
	}
	return "{\n  \"version\": 2,\n  \"skills\": {\n" + strings.Join(parts, ",\n") + "\n  }\n}\n"
}

// forbiddenLock is the global lock of an engine that must never touch it.
type forbiddenLock struct{ t *testing.T }

func (l forbiddenLock) bad(op string) {
	l.t.Errorf("a project operation called the global lock: %s", op)
}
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

// faultProject and faultPLock send the writes of the project ports through
// the same fault plan as the other ports.
type faultProject struct {
	*fsadapter.ProjectOps
	f *faultFiles
}

func (p *faultProject) CreateLink(dir, root, name, target string) error {
	return p.f.write("CreateLink", filepath.Join(dir, root, name), func() error { return p.ProjectOps.CreateLink(dir, root, name, target) })
}

func (p *faultProject) RemoveLink(dir, root, name, target string) error {
	return p.f.write("RemoveLink", filepath.Join(dir, root, name), func() error { return p.ProjectOps.RemoveLink(dir, root, name, target) })
}

func (p *faultProject) RestoreSkillFromStaging(src, dir, root, name string) error {
	return p.f.write("RestoreSkillFromStaging", filepath.Join(dir, root, name), func() error { return p.ProjectOps.RestoreSkillFromStaging(src, dir, root, name) })
}

func (p *faultProject) RemoveSkillToTrash(dir, root, name, trash string) error {
	return p.f.write("RemoveSkillToTrash", filepath.Join(dir, root, name), func() error { return p.ProjectOps.RemoveSkillToTrash(dir, root, name, trash) })
}

type faultPLock struct {
	*projectlock.Store
	f      *faultFiles
	before func()
}

func (l *faultPLock) Add(rev string, e []domain.RawEntry) error {
	if l.before != nil {
		l.before()
	}
	return l.f.write("ProjectLockAdd", names(e), func() error { return l.Store.Add(rev, e) })
}

func (l *faultPLock) Remove(e []domain.RawEntry) error {
	return l.f.write("ProjectLockRemove", names(e), func() error { return l.Store.Remove(e) })
}

func (l *faultPLock) DropEmpty() error {
	return l.f.write("ProjectLockDrop", "lock", l.Store.DropEmpty)
}

func names(e []domain.RawEntry) string {
	var out []string
	for _, x := range e {
		out = append(out, x.Name)
	}
	return strings.Join(out, ",")
}

// batchWorld is a fake home, a project and staged skills, over real adapters.
type batchWorld struct {
	t      *testing.T
	e      *env
	dir    string
	plock  *projectlock.Store
	src    *fsadapter.SourceOps
	staged int
	mu     sync.Mutex
	// beforeLockAdd, when set, runs right before the engine adds to the
	// project lock: another process writing under the plan's feet.
	beforeLockAdd func()
}

func newBatchWorld(t *testing.T) *batchWorld {
	t.Helper()
	e, _ := newEnv(t)
	noOwnLevels(t, e)
	dir := filepath.Join(filepath.Dir(e.home.Root()), "project")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("# project\n"), 0o644))
	real := fsadapter.NewFileOps(e.p.Guard())
	return &batchWorld{t: t, e: e, dir: dir, plock: projectlock.New(e.p, dir, real, real), src: fsadapter.NewSourceOps(e.p.Guard())}
}

// engineWith builds an engine whose every write goes through f.
func (w *batchWorld) engineWith(f *faultFiles) *engine.Engine {
	return w.engineFor(f, w.dir)
}

func (w *batchWorld) engineFor(f *faultFiles, projectDir string) *engine.Engine {
	return engine.New(engine.Deps{
		Paths: w.e.p, Files: f, Links: &faultLinks{LinkOps: fsadapter.NewLinkOps(w.e.p.Guard()), f: f},
		Lock: forbiddenLock{w.t}, State: &faultState{Store: w.e.state, f: f},
		Dirs: fsadapter.NewScanner(w.e.p.Guard()), Clock: w.e.clock,
		ProjectDir: projectDir, ProjectFS: &faultProject{ProjectOps: fsadapter.NewProjectOps(w.e.p.Guard()), f: f},
		ProjectLock: &faultPLock{Store: w.plock, f: f, before: w.beforeLockAdd},
	})
}

// clean is an engine with no fault armed.
func (w *batchWorld) clean() *engine.Engine {
	return w.engineWith(&faultFiles{Files: fsadapter.NewFileOps(w.e.p.Guard())})
}

// stagedSkill is a skill copied to staging, as the planner leaves it.
type stagedSkill struct {
	name, dir, tree, hash string
}

func (w *batchWorld) stage(name string, files map[string]string) stagedSkill {
	w.t.Helper()
	w.mu.Lock()
	w.staged++
	n := w.staged
	w.mu.Unlock()
	srcDir := filepath.Join(w.t.TempDir(), name)
	for rel, content := range files {
		p := filepath.Join(srcDir, filepath.FromSlash(rel))
		must(w.t, os.MkdirAll(filepath.Dir(p), 0o755))
		must(w.t, os.WriteFile(p, []byte(content), 0o644))
	}
	dst := filepath.Join(w.e.p.StagingDir(), fmt.Sprintf("batch-%d", n), name)
	must(w.t, os.MkdirAll(filepath.Dir(dst), 0o755))
	got, err := w.src.StageSkill(srcDir, dst)
	must(w.t, err)
	return stagedSkill{name: name, dir: dst, tree: got.TreeSHA, hash: got.ContentHash}
}

func (w *batchWorld) alpha() stagedSkill {
	return w.stage("alpha", map[string]string{"SKILL.md": alphaSkillMD, "references/guide.md": alphaGuide})
}
func (w *batchWorld) beta() stagedSkill {
	return w.stage("beta", map[string]string{"SKILL.md": betaSkillMD})
}
func (w *batchWorld) gamma() stagedSkill {
	return w.stage("gamma", map[string]string{"SKILL.md": gammaSkillMD})
}

func (w *batchWorld) slot(root, name string) string { return filepath.Join(w.dir, root, name) }

const (
	rootAgents = ".agents/skills"
	rootClaude = ".claude/skills"
)

// entryFor is the npx entry of a staged skill.
func entryFor(s stagedSkill) domain.RawEntry {
	source, commit := "example/demo-skills", commitDemo
	if s.name == "gamma" {
		source, commit = "example/other-skills", commitOther
	}
	path := "skills/" + s.name + "/SKILL.md"
	if s.name == "gamma" {
		path = "gamma/SKILL.md"
	}
	return domain.RawEntry{Name: s.name, Raw: []byte(entryRaw(source, commit, path, s.hash))}
}

// batchPlan is the plan of copying skills the way npx skills add leaves them
// (layout B), or inverted (layout A), with or without lock entries.
func (w *batchWorld) batchPlan(eng *engine.Engine, layoutA, withLock bool, skills ...stagedSkill) (engine.Plan, error) {
	meta := engine.Meta{Action: "copy", Batch: &engine.ProjectBatch{ProjectDir: w.dir}}
	var entries []domain.RawEntry
	for _, s := range skills {
		meta.Batch.Skills = append(meta.Batch.Skills, engine.BatchSkill{Folder: s.name, Entry: s.name})
	}
	b := eng.NewBuilder(meta)
	for _, s := range skills {
		real, linkRoot, target := rootAgents, rootClaude, "../../.agents/skills/"+s.name
		if layoutA {
			real, linkRoot, target = rootClaude, rootAgents, "../../.claude/skills/"+s.name
		}
		if err := b.PublishTree(w.slot(real, s.name), s.dir, s.tree); err != nil {
			return engine.Plan{}, err
		}
		if err := b.Link(w.slot(linkRoot, s.name), target); err != nil {
			return engine.Plan{}, err
		}
		entries = append(entries, entryFor(s))
	}
	if withLock {
		if err := b.ProjectLockAdd(entries); err != nil {
			return engine.Plan{}, err
		}
	}
	return b.Build()
}

func (w *batchWorld) mustPlan(layoutA, withLock bool, skills ...stagedSkill) engine.Plan {
	w.t.Helper()
	p, err := w.batchPlan(w.clean(), layoutA, withLock, skills...)
	must(w.t, err)
	return p
}

// worldState is everything a batch may or must not change.
type worldState struct {
	project map[string]string
	global  string
}

func (w *batchWorld) state() worldState {
	w.t.Helper()
	g, _ := os.ReadFile(w.e.p.SkillsLockFile())
	return worldState{project: tree(w.t, w.dir), global: string(g)}
}

// sansEmptyRoots drops the empty skills roots a publish creates and an undo
// leaves (accepted: they are not skills).
func sansEmptyRoots(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	for _, k := range []string{".agents/skills", ".agents", ".claude/skills", ".claude"} {
		empty := true
		for o := range out {
			if o != k && strings.HasPrefix(o, k+"/") {
				empty = false
			}
		}
		if empty {
			delete(out, k)
		}
	}
	return out
}

func (w *batchWorld) sameAs(when string, want worldState) {
	w.t.Helper()
	got := w.state()
	if got.global != want.global {
		w.t.Errorf("%s: the global lock changed", when)
	}
	if d := mapDiffs(sansEmptyRoots(want.project), sansEmptyRoots(got.project)); d != "" {
		w.t.Errorf("%s: %s", when, d)
	}
	if recordExists(w.t, w.e.p) {
		w.t.Errorf("%s: the operation record is still there", when)
	}
}

func mapDiffs(want, got map[string]string) string {
	var out []string
	for k, v := range want {
		if g, ok := got[k]; !ok {
			out = append(out, "missing "+k)
		} else if g != v {
			out = append(out, "differs "+k+": "+g+" want "+v)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			out = append(out, "unexpected "+k)
		}
	}
	slices.Sort(out)
	return strings.Join(out, "; ")
}

// expectedProject writes, in a fresh directory, the project as npx skills 1.9.1
// leaves it (K0 8.2/8.3) and returns its listing.
func (w *batchWorld) expectedProject(layoutA bool, lock string, skills map[string]map[string]string) map[string]string {
	w.t.Helper()
	root := filepath.Join(w.t.TempDir(), "expected")
	must(w.t, os.MkdirAll(root, 0o755))
	must(w.t, os.WriteFile(filepath.Join(root, "README.md"), []byte("# project\n"), 0o644))
	if lock != "" {
		must(w.t, os.WriteFile(filepath.Join(root, "skills-lock.json"), []byte(lock), 0o644))
	}
	for name, files := range skills {
		real, linkRoot, target := rootAgents, rootClaude, "../../.agents/skills/"+name
		if layoutA {
			real, linkRoot, target = rootClaude, rootAgents, "../../.claude/skills/"+name
		}
		for rel, c := range files {
			p := filepath.Join(root, real, name, filepath.FromSlash(rel))
			must(w.t, os.MkdirAll(filepath.Dir(p), 0o755))
			must(w.t, os.WriteFile(p, []byte(c), 0o644))
		}
		must(w.t, os.MkdirAll(filepath.Join(root, linkRoot), 0o755))
		must(w.t, os.Symlink(target, filepath.Join(root, linkRoot, name)))
	}
	return tree(w.t, root)
}

func treeSHA(t *testing.T, dir string) string {
	t.Helper()
	tr, err := treehash.Dir(dir)
	must(t, err)
	return tr.SHA
}
