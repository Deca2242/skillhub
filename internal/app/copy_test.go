package app_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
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
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
	"github.com/Deca2242/skillhub/internal/shared/contenthash"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// K0 fixtures (docs/research/project-scope.md 8.1).
const (
	cpAlphaMD    = "---\nname: alpha\ndescription: Demo skill alpha.\n---\n# Alpha\nHello from alpha.\n"
	cpAlphaGuide = "# Guide\nSome detail.\n"
	cpBetaMD     = "---\nname: beta\ndescription: Demo skill beta.\n---\n# Beta\nHello from beta.\n"
	cpAlphaHash  = "24e7c17c65e30b88fde2b19a53703c417cbb59e46a52644db651e897ff39e1dc"
	cpCommit     = "0123456789abcdef0123456789abcdef01234567"
)

func cpEntry(source, commit, skillPath, hash string) string {
	return "{\n      \"source\": \"" + source + "\",\n      \"commit\": \"" + commit + "\",\n      \"sourceType\": \"github\",\n      \"skillPath\": \"" +
		skillPath + "\",\n      \"computedHash\": \"" + hash + "\"\n    }"
}

// copyWorld is a machine with a destination project, an origin project and an
// App that can copy into the destination.
type copyWorld struct {
	*machine
	dest, origin string
	app          *app.App
}

func newCopyWorld(t *testing.T) *copyWorld {
	t.Helper()
	m := newMachine(t)
	base := filepath.Dir(m.h.Root())
	w := &copyWorld{machine: m, dest: filepath.Join(base, "dest"), origin: filepath.Join(base, "origin")}
	for _, d := range []string{w.dest, w.origin} {
		must(t, os.MkdirAll(d, 0o755))
	}
	cpWrite(t, w.dest, "README.md", "# dest\n")
	// A real home already has the XDG cache folder skillhub's cache lives in.
	must(t, os.MkdirAll(filepath.Dir(m.p.CacheDir()), 0o755))
	w.app = w.build(w.dest)
	return w
}

func (w *copyWorld) build(projectDir string) *app.App {
	w.t.Helper()
	p := w.p
	files := fsadapter.NewFileOps(p.Guard())
	agents, err := data.LoadAgents(p, files)
	must(w.t, err)
	lock := skillslock.New(p, files)
	src := fsadapter.NewSourceOps(p.Guard())
	a, err := app.New(app.Deps{
		Paths: p, Agents: agents, Files: files, Dirs: fsadapter.NewScanner(p.Guard()),
		Lock: lock, ManagedLock: lock, Links: fsadapter.NewLinkOps(p.Guard()),
		State: w.state, Settings: settings.New(p), GitHub: w.gh, Git: w.git,
		Notifier: fakes.NewNotifier(), Background: fakes.NewBackgroundService(), Clock: w.clock,
		ProcDir: w.proc, ProjectDir: projectDir, Project: fsadapter.NewProjectOps(p.Guard()),
		ProjectLock:     projectlock.New(p, projectDir, files, files),
		OpenProjectLock: func(dir string) projectcopy.Lock { return projectlock.New(p, dir, files, files) },
		StageSkill: func(from, to string) (projectcopy.Staged, error) {
			got, err := src.StageSkill(from, to)
			return projectcopy.Staged{TreeSHA: got.TreeSHA, ContentHash: got.ContentHash}, err
		},
	})
	must(w.t, err)
	return a
}

func cpWrite(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(t, os.WriteFile(p, []byte(content), 0o644))
}

// originAlpha puts alpha, with its lock entry, and a manual skill in the origin
// project, laid out as npx skills add leaves them.
func (w *copyWorld) originAlpha() {
	cpWrite(w.t, w.origin, ".agents/skills/alpha/SKILL.md", cpAlphaMD)
	cpWrite(w.t, w.origin, ".agents/skills/alpha/references/guide.md", cpAlphaGuide)
	must(w.t, os.MkdirAll(filepath.Join(w.origin, ".claude/skills"), 0o755))
	must(w.t, os.Symlink("../../.agents/skills/alpha", filepath.Join(w.origin, ".claude/skills/alpha")))
	cpWrite(w.t, w.origin, ".claude/skills/manual/SKILL.md", "---\nname: manual\ndescription: By hand.\n---\n")
	cpWrite(w.t, w.origin, "skills-lock.json", "{\n  \"version\": 2,\n  \"skills\": {\n    \"alpha\": "+cpEntry("example/demo-skills", cpCommit, "skills/alpha/SKILL.md", cpAlphaHash)+"\n  }\n}\n")
}

func (w *copyWorld) read(root, rel string) string {
	b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	return string(b)
}

// treeSum hashes every path, mode and content under dir.
func treeSum(t *testing.T, dir string) string {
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
	must(t, err)
	return hex.EncodeToString(sum.Sum(nil))
}

func (w *copyWorld) planAndApply(a *app.App, from string, names ...string) app.Result {
	w.t.Helper()
	p, err := a.PlanCopy(context.Background(), from, names)
	must(w.t, err)
	res, err := a.ApplyPlan(context.Background(), p.Request, p.PlanID)
	must(w.t, err)
	return res
}

func TestCopyFromAnotherProjectLeavesWhatK1aLeaves(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	globalLock := w.read(filepath.Dir(w.p.SkillsLockFile()), filepath.Base(w.p.SkillsLockFile()))
	originBefore := treeSum(t, w.origin)

	listing, err := w.app.CopyCandidates(context.Background(), w.origin)
	must(t, err)
	var names []string
	for _, c := range listing.Candidates {
		names = append(names, c.Name)
		if !c.Selectable() {
			t.Errorf("%s cannot be marked in an empty project", c.Name)
		}
	}
	if !slices.Equal(names, []string{"alpha", "manual"}) {
		t.Fatalf("candidates %v", names)
	}
	res := w.planAndApply(w.app, w.origin, "alpha", "manual")
	if res.SnapshotID == "" || res.Proposal.Copy == nil || len(res.Proposal.Copy.Skills) != 2 {
		t.Fatalf("result %+v", res)
	}
	if got := w.read(w.dest, ".agents/skills/alpha/SKILL.md"); got != cpAlphaMD {
		t.Fatalf("alpha: %q", got)
	}
	if got := w.read(w.dest, ".agents/skills/alpha/references/guide.md"); got != cpAlphaGuide {
		t.Fatalf("guide: %q", got)
	}
	if tgt, err := os.Readlink(filepath.Join(w.dest, ".claude/skills/alpha")); err != nil || tgt != "../../.agents/skills/alpha" {
		t.Fatalf("link %q, %v", tgt, err)
	}
	wantLock := "{\n  \"version\": 2,\n  \"skills\": {\n    \"alpha\": " + cpEntry("example/demo-skills", cpCommit, "skills/alpha/SKILL.md", cpAlphaHash) + "\n  }\n}\n"
	if got := w.read(w.dest, "skills-lock.json"); got != wantLock {
		t.Fatalf("lock:\n%s\nwant:\n%s", got, wantLock)
	}
	if got := w.read(w.dest, ".agents/skills/manual/SKILL.md"); !strings.Contains(got, "name: manual") {
		t.Fatalf("manual: %q", got)
	}
	if got := w.read(filepath.Dir(w.p.SkillsLockFile()), filepath.Base(w.p.SkillsLockFile())); got != globalLock {
		t.Fatal("the global lock changed")
	}
	if treeSum(t, w.origin) != originBefore {
		t.Fatal("the origin project changed")
	}
	if e := w.lastV2(); e.Target != "v2:copy" {
		t.Fatalf("journal %+v", e)
	}
	if _, err := os.Stat(w.p.StagingDir()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the staging was left: %v", err)
	}
}

func TestCopyFromTheGlobalSkillsMapsTheLockEntry(t *testing.T) {
	w := newCopyWorld(t)
	w.h.WriteFile(".agents/skills/gs/SKILL.md", "---\nname: gs\ndescription: A global skill.\n---\n# G\n")
	tree, err := treehash.Dir(w.h.Path(".agents/skills/gs"))
	must(t, err)
	w.writeLock([]domain.LockEntry{{Name: "gs", Source: "example/global-skills", SourceType: "github", SkillPath: "skills/gs/SKILL.md", SkillFolderHash: tree.SHA}})
	globalBefore := treeSum(t, w.h.Path(".agents"))

	listing, err := w.app.CopyCandidates(context.Background(), app.CopyFromGlobal)
	must(t, err)
	i := slices.IndexFunc(listing.Candidates, func(c app.CopyCandidate) bool { return c.Name == "gs" })
	if i < 0 || !listing.Candidates[i].LockEntry || len(listing.Candidates[i].Themes) == 0 {
		t.Fatalf("listing %+v", listing.Candidates)
	}
	w.planAndApply(w.app, app.CopyFromGlobal, "gs")
	lock := w.read(w.dest, "skills-lock.json")
	for _, want := range []string{"\"source\": \"example/global-skills\"", "\"sourceType\": \"github\"", "\"skillPath\": \"skills/gs/SKILL.md\"", "\"computedHash\": \""} {
		if !strings.Contains(lock, want) {
			t.Errorf("lock lacks %s:\n%s", want, lock)
		}
	}
	for _, not := range []string{"skillFolderHash", "installedAt", "\"ref\"", "sourceUrl"} {
		if strings.Contains(lock, not) {
			t.Errorf("lock has %s:\n%s", not, lock)
		}
	}
	if w.read(w.dest, ".agents/skills/gs/SKILL.md") == "" {
		t.Fatal("the skill was not copied")
	}
	if treeSum(t, w.h.Path(".agents")) != globalBefore {
		t.Fatal("the global store changed")
	}
}

func TestACopyOfAGlobalSkillChangedAfterItsInstallGetsNoEntry(t *testing.T) {
	w := newCopyWorld(t)
	w.h.WriteFile(".agents/skills/gs/SKILL.md", "---\nname: gs\n---\n# edited by hand\n")
	w.writeLock([]domain.LockEntry{{Name: "gs", Source: "example/global-skills", SourceType: "github", SkillPath: "skills/gs/SKILL.md", SkillFolderHash: "0000000000000000000000000000000000000000"}})
	res := w.planAndApply(w.app, app.CopyFromGlobal, "gs")
	if strings.Contains(w.read(w.dest, "skills-lock.json"), "gs") {
		t.Fatalf("lock:\n%s", w.read(w.dest, "skills-lock.json"))
	}
	if w.read(w.dest, ".agents/skills/gs/SKILL.md") == "" {
		t.Fatal("the skill was not copied")
	}
	if w := res.Proposal.Copy.Warnings; len(w) != 1 || w[0].Skill != "gs" || w[0].Code != projectcopy.WarnOriginModified {
		t.Fatalf("warnings %+v", w)
	}
}

func TestSpecialEntriesOfAnOriginProjectAreCopiedAsDecided(t *testing.T) {
	w := newCopyWorld(t)
	for _, n := range []string{"loc", "nm", "wk", "dl", "wkref"} {
		cpWrite(t, w.origin, ".agents/skills/"+n+"/SKILL.md", "---\nname: "+n+"\n---\n")
	}
	h := func(n string) string {
		hash, err := contenthash.Dir(filepath.Join(w.origin, ".agents/skills", n))
		must(t, err)
		return hash
	}
	lock := "{\n  \"version\": 2,\n  \"skills\": {\n" +
		"    \"dl\": {\"source\":\"https://x.example/s.zip\",\"sourceUrl\":\"https://x.example/s.zip\",\"sourceType\":\"download\",\"skillPath\":\"s/SKILL.md\",\"computedHash\":\"" + h("dl") + "\"},\n" +
		"    \"loc\": {\"source\":\"../x\",\"sourceType\":\"local\",\"computedHash\":\"" + h("loc") + "\"},\n" +
		"    \"nm\": {\"source\":\"pkg\",\"sourceType\":\"node_modules\",\"skillPath\":\"x/SKILL.md\",\"computedHash\":\"" + h("nm") + "\"},\n" +
		"    \"wk\": {\"source\":\"example.com\",\"sourceUrl\":\"https://example.com\",\"sourceType\":\"well-known\",\"computedHash\":\"" + h("wk") + "\",\"wellKnownDigest\":\"dg\"},\n" +
		"    \"wkref\": {\"source\":\"example.com\",\"sourceUrl\":\"https://example.com\",\"ref\":\"v1\",\"sourceType\":\"well-known\",\"computedHash\":\"" + h("wkref") + "\",\"wellKnownDigest\":\"dg\"}\n" +
		"  }\n}\n"
	cpWrite(t, w.origin, "skills-lock.json", lock)
	res := w.planAndApply(w.app, w.origin, "dl", "loc", "nm", "wk", "wkref")
	got := w.read(w.dest, "skills-lock.json")
	for _, name := range []string{"dl", "wk"} {
		if !strings.Contains(got, "\""+name+"\": {") {
			t.Errorf("%s has no entry:\n%s", name, got)
		}
	}
	for _, name := range []string{"loc", "nm", "wkref"} {
		if strings.Contains(got, "\""+name+"\"") {
			t.Errorf("%s got an entry:\n%s", name, got)
		}
		if w.read(w.dest, ".agents/skills/"+name+"/SKILL.md") == "" {
			t.Errorf("%s was not copied", name)
		}
	}
	codes := map[string]string{}
	for _, wn := range res.Proposal.Copy.Warnings {
		codes[wn.Skill] = wn.Code
	}
	want := map[string]string{"loc": projectcopy.WarnOriginLocal, "nm": projectcopy.WarnOriginLocal, "wkref": projectcopy.WarnOriginIncomplete}
	if len(codes) != len(want) {
		t.Fatalf("warnings %v", codes)
	}
	for k, v := range want {
		if codes[k] != v {
			t.Errorf("warning of %s is %q, want %q", k, codes[k], v)
		}
	}
}

func TestACopyChangedAfterItWasRecordedIsCopiedWithoutEntryAndTheUserIsWarned(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	cpWrite(t, w.origin, ".agents/skills/alpha/SKILL.md", cpAlphaMD+"edited later\n")
	res := w.planAndApply(w.app, w.origin, "alpha")
	if got := w.read(w.dest, "skills-lock.json"); got != "" {
		t.Fatalf("an entry was written:\n%s", got)
	}
	if got := w.read(w.dest, ".agents/skills/alpha/SKILL.md"); got != cpAlphaMD+"edited later\n" {
		t.Fatalf("alpha: %q", got)
	}
	if w := res.Proposal.Copy.Warnings; len(w) != 1 || w[0].Code != projectcopy.WarnOriginModified {
		t.Fatalf("warnings %+v", w)
	}
}

func TestALinkInTheOriginIsCopiedAsRealFiles(t *testing.T) {
	w := newCopyWorld(t)
	store := filepath.Join(filepath.Dir(w.h.Root()), "store", "outer")
	cpWrite(t, store, "SKILL.md", "---\nname: outer\ndescription: Lives outside.\n---\n")
	cpWrite(t, store, "references/notes.md", "notes\n")
	must(t, os.MkdirAll(filepath.Join(w.origin, ".claude/skills"), 0o755))
	must(t, os.Symlink(store, filepath.Join(w.origin, ".claude/skills/outer")))
	listing, err := w.app.CopyCandidates(context.Background(), w.origin)
	must(t, err)
	if len(listing.Candidates) != 1 || !listing.Candidates[0].Linked {
		t.Fatalf("listing %+v", listing)
	}
	w.planAndApply(w.app, w.origin, "outer")
	for _, rel := range []string{".agents/skills/outer", ".agents/skills/outer/SKILL.md", ".agents/skills/outer/references/notes.md"} {
		info, err := os.Lstat(filepath.Join(w.dest, rel))
		if err != nil || info.Mode()&fs.ModeSymlink != 0 {
			t.Fatalf("%s: %v, %v", rel, info, err)
		}
	}
	if got := w.read(w.dest, ".agents/skills/outer/references/notes.md"); got != "notes\n" {
		t.Fatalf("notes %q", got)
	}
	// The only link is the one npx skills adds, inside the project.
	if tgt, _ := os.Readlink(filepath.Join(w.dest, ".claude/skills/outer")); tgt != "../../.agents/skills/outer" {
		t.Fatalf("link %q", tgt)
	}
	// The global case: a store skill reached through a link in the global agents folder.
	w2 := newCopyWorld(t)
	w2.h.WriteFile(".agents/skills/real/SKILL.md", "---\nname: real\ndescription: In the store.\n---\n")
	listing2, err := w2.app.CopyCandidates(context.Background(), app.CopyFromGlobal)
	must(t, err)
	if !slices.ContainsFunc(listing2.Candidates, func(c app.CopyCandidate) bool { return c.Name == "real" }) {
		t.Fatalf("global listing %+v", listing2.Candidates)
	}
	w2.planAndApply(w2.app, app.CopyFromGlobal, "real")
	if info, err := os.Lstat(filepath.Join(w2.dest, ".agents/skills/real/SKILL.md")); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("%v %v", info, err)
	}
}

func TestASkillAlreadyInTheProjectCannotBeMarked(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	cpWrite(t, w.dest, ".claude/skills/alpha/SKILL.md", "---\nname: alpha\n---\nmine\n")
	cpWrite(t, w.dest, "skills-lock.json", "{\n  \"version\": 2,\n  \"skills\": {\n    \"manual\": "+cpEntry("a/b", cpCommit, "x/SKILL.md", cpAlphaHash)+"\n  }\n}\n")
	before := treeSum(t, w.dest)
	homeBefore := w.hash()

	listing, err := w.app.CopyCandidates(context.Background(), w.origin)
	must(t, err)
	for _, c := range listing.Candidates {
		if !c.Present || c.Selectable() {
			t.Errorf("%s: present %v selectable %v (it is in the folders, or in the lock)", c.Name, c.Present, c.Selectable())
		}
	}
	for _, name := range []string{"alpha", "manual"} {
		if _, err := listing.Select(nil, []string{name}); !errors.Is(err, app.ErrAlreadyInProject) {
			t.Errorf("Select(%s) = %v", name, err)
		}
		if _, err := w.app.PlanCopy(context.Background(), w.origin, []string{name}); !errors.Is(err, app.ErrAlreadyInProject) {
			t.Errorf("PlanCopy(%s) = %v", name, err)
		}
	}
	if treeSum(t, w.dest) != before || w.hash() != homeBefore {
		t.Fatal("a refused copy wrote something")
	}
}

func TestADryRunWritesNothing(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	destBefore, originBefore, homeBefore := treeSum(t, w.dest), treeSum(t, w.origin), w.hash()
	p, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha", "manual"})
	must(t, err)
	if p.PlanID == "" || p.Copy == nil || len(p.Steps) == 0 {
		t.Fatalf("plan %+v", p)
	}
	req := p.Request
	req.DryRun = true
	res, err := w.app.ApplyPlan(context.Background(), req, p.PlanID)
	must(t, err)
	if !res.DryRun || res.SnapshotID != "" {
		t.Fatalf("result %+v", res)
	}
	if treeSum(t, w.dest) != destBefore || treeSum(t, w.origin) != originBefore {
		t.Fatal("a dry run wrote in a project")
	}
	if got := w.hash(); got != homeBefore {
		// Planning staged the copies; the dry run takes them away.
		t.Fatal("a dry run left something in the home: the state, the history or the staging")
	}
	if len(w.git.Calls()) != 0 {
		t.Fatalf("git was called: %v", w.git.Calls())
	}
}

func TestAPlanThatIsNotAppliedIsDiscardedAndLeavesTheHomeAsItWas(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	homeBefore := w.hash()
	p, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	if w.hash() == homeBefore {
		t.Fatal("planning staged nothing: the test proves nothing")
	}
	must(t, p.Discard())
	must(t, p.Discard())
	if w.hash() != homeBefore {
		t.Fatal("Discard left the staging")
	}
}

func TestNoGitCommandRunsWhileCopying(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	w.h.WriteFile(".agents/skills/gs/SKILL.md", "---\nname: gs\n---\n")
	for _, from := range []string{w.origin, app.CopyFromGlobal} {
		listing, err := w.app.CopyCandidates(context.Background(), from)
		must(t, err)
		name := "alpha"
		if from == app.CopyFromGlobal {
			name = "gs"
		}
		if !slices.ContainsFunc(listing.Candidates, func(c app.CopyCandidate) bool { return c.Name == name }) {
			t.Fatalf("%s: %+v", from, listing.Candidates)
		}
		w.planAndApply(w.app, from, name)
	}
	if calls := w.git.Calls(); len(calls) != 0 {
		t.Fatalf("git was called: %v", calls)
	}
	// A repository of the destination is never touched: there is none to look at.
	if _, err := os.Stat(filepath.Join(w.dest, ".git")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf(".git appeared: %v", err)
	}
}

func TestTheOriginMustBeAnotherProjectThatExists(t *testing.T) {
	w := newCopyWorld(t)
	for in, why := range map[string]string{
		"":                         "empty",
		w.dest:                     "the project itself",
		".":                        "the project itself",
		filepath.Join(w.dest, "x"): "does not exist",
		"/definitely/not/there":    "does not exist",
		w.h.Root():                 "the home",
	} {
		if _, err := w.app.CopyOrigin(in); !errors.Is(err, app.ErrCopyOrigin) {
			t.Errorf("CopyOrigin(%q) (%s) = %v", in, why, err)
		}
	}
	if got, err := w.app.CopyOrigin(" Global "); err != nil || got != app.CopyFromGlobal {
		t.Fatalf("global: %q, %v", got, err)
	}
	got, err := w.app.CopyOrigin(w.origin)
	must(t, err)
	if got != w.origin {
		t.Fatalf("origin %q", got)
	}
	rel, err := filepath.Rel(w.dest, w.origin)
	must(t, err)
	if got, err := w.app.CopyOrigin(rel); err != nil || got != w.origin {
		t.Fatalf("relative: %q, %v", got, err)
	}
	if _, err := w.app.CopyCandidates(context.Background(), w.dest); !errors.Is(err, app.ErrCopyOrigin) {
		t.Fatalf("listing the project itself: %v", err)
	}
}

func TestAppWithoutTheCopyPortsRefusesAndNothingElseChanges(t *testing.T) {
	w := newCopyWorld(t)
	if _, err := w.machine.app.CopyCandidates(context.Background(), app.CopyFromGlobal); !errors.Is(err, app.ErrMissingDependency) {
		t.Fatalf("got %v", err)
	}
	if _, err := w.machine.app.PlanCopy(context.Background(), app.CopyFromGlobal, []string{"x"}); !errors.Is(err, app.ErrMissingDependency) {
		t.Fatalf("got %v", err)
	}
}

func TestSelectTakesThemesAndNamesAndRefusesWhatIsNotThere(t *testing.T) {
	l := app.CopyListing{Candidates: []app.CopyCandidate{
		{Name: "a", Themes: []string{"design"}},
		{Name: "b", Themes: []string{"design", "testing"}},
		{Name: "c", Themes: []string{"testing"}, Present: true},
		{Name: "d", Themes: []string{"other"}},
	}}
	got, err := l.Select([]string{"design", "testing"}, []string{"d", "a"})
	must(t, err)
	if !slices.Equal(got, []string{"a", "b", "d"}) {
		t.Fatalf("got %v (c is already there, a was named twice)", got)
	}
	for name, call := range map[string]func() error{
		"unknown name":  func() error { _, err := l.Select(nil, []string{"zz"}); return err },
		"unknown theme": func() error { _, err := l.Select([]string{"video"}, nil); return err },
		"empty":         func() error { _, err := l.Select(nil, nil); return err },
	} {
		if call() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestACopyWhoseOriginChangedAfterItWasShownIsNotApplied(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	homeBefore, destBefore := w.hash(), treeSum(t, w.dest)
	p, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	cpWrite(t, w.origin, ".agents/skills/alpha/references/guide.md", "# changed after the review\n")
	res, err := w.app.ApplyPlan(context.Background(), p.Request, p.PlanID)
	if !errors.Is(err, app.ErrPlanChanged) || res.Proposal.PlanID == "" || res.Proposal.PlanID == p.PlanID {
		t.Fatalf("err %v, plan %q (was %q)", err, res.Proposal.PlanID, p.PlanID)
	}
	if treeSum(t, w.dest) != destBefore {
		t.Fatal("the destination changed")
	}
	// The regenerated plan was staged to be compared and shown: nothing is left of it.
	if w.hash() != homeBefore {
		t.Fatal("the staging of the plan that did not run was left")
	}
}

func TestACopyIsUndoneThroughTheAppLeavingTheRestAlone(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	cpWrite(t, w.dest, "notes.txt", "mine\n")
	res := w.planAndApply(w.app, w.origin, "alpha", "manual")
	up, err := w.app.PlanUndo(context.Background(), res.SnapshotID)
	must(t, err)
	if _, err := w.app.ApplyPlan(context.Background(), up.Request, up.PlanID); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".agents/skills/alpha", ".agents/skills/manual", ".claude/skills/alpha", "skills-lock.json"} {
		if _, err := os.Lstat(filepath.Join(w.dest, rel)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still there: %v", rel, err)
		}
	}
	if w.read(w.dest, "notes.txt") != "mine\n" || w.read(w.dest, "README.md") != "# dest\n" {
		t.Fatal("undo touched what it did not copy")
	}
}

func TestAProjectLockInAnotherFormatIsToldBeforeItIsRewritten(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	// Four-space indent and CRLF: valid, but not what npx skills writes.
	crlf := "{\r\n    \"version\": 2,\r\n    \"skills\": {\r\n        \"kept\": {\r\n            \"source\": \"a/b\",\r\n            \"sourceType\": \"github\",\r\n            \"skillPath\": \"x/SKILL.md\",\r\n            \"computedHash\": \"" + cpAlphaHash + "\"\r\n        }\r\n    }\r\n}\r\n"
	cpWrite(t, w.dest, "skills-lock.json", crlf)
	p, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	if p.Copy == nil || !p.Copy.LockReformatted {
		t.Fatalf("the reformatting was not told: %+v", p.Copy)
	}
	must(t, p.Discard())
	// A manual skill adds no entry, so the lock is not rewritten and nothing is told.
	p, err = w.app.PlanCopy(context.Background(), w.origin, []string{"manual"})
	must(t, err)
	if p.Copy.LockReformatted {
		t.Fatal("told about a rewrite that does not happen")
	}
	must(t, p.Discard())
	// A lock written as npx skills writes it is not told either.
	cpWrite(t, w.dest, "skills-lock.json", "{\n  \"version\": 2,\n  \"skills\": {}\n}\n")
	p, err = w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	if p.Copy.LockReformatted {
		t.Fatal("told about a lock in the format npx skills writes")
	}
	must(t, p.Discard())
}

func TestTwoSkillsWhoseNamesGiveTheSameFolderAreRefusedTogether(t *testing.T) {
	w := newCopyWorld(t)
	cpWrite(t, w.origin, ".agents/skills/foo/SKILL.md", "---\nname: foo\n---\n")
	cpWrite(t, w.origin, ".claude/skills/Foo/SKILL.md", "---\nname: Foo\n---\n")
	homeBefore := w.hash()
	if _, err := w.app.PlanCopy(context.Background(), w.origin, []string{"foo", "Foo"}); !errors.Is(err, app.ErrCopyDuplicate) {
		t.Fatalf("got %v", err)
	}
	if w.hash() != homeBefore {
		t.Fatal("a refused copy left the staging")
	}
	// Each one alone is fine.
	w.planAndApply(w.app, w.origin, "foo")
}
