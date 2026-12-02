package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/projectlock"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
	"github.com/Deca2242/skillhub/internal/shared/contenthash"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// Skills the lock of the project records and the project lacks
// (docs/design-v3.md 6.4): found, reviewed, planned, approved and applied
// through the engine, and undone.

const betaMD = "---\nname: beta\ndescription: Beta skill.\n---\n# Beta\n"

// rw is a project whose lock records "beta" (and "alpha", which is there),
// and the GitHub repository they come from.
type rw struct {
	*machine
	app    *app.App
	proj   string
	commit string
	hash   string
	// blankHash makes the staged copy report no computedHash.
	blankHash bool
}

func (w *rw) path(rel string) string { return filepath.Join(w.proj, filepath.FromSlash(rel)) }

func (w *rw) lockText() string {
	b, err := os.ReadFile(w.path("skills-lock.json"))
	if err != nil {
		return ""
	}
	return string(b)
}

func lockEntry(source, commit, skillPath, hash string) string {
	var b strings.Builder
	b.WriteString("{\n      \"source\": \"" + source + "\",\n")
	if commit != "" {
		b.WriteString("      \"commit\": \"" + commit + "\",\n")
	}
	b.WriteString("      \"sourceType\": \"github\",\n      \"skillPath\": \"" + skillPath + "\",\n      \"computedHash\": \"" + hash + "\"\n    }")
	return b.String()
}

func writeProjectLock(t *testing.T, proj string, entries ...string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("{\n  \"version\": 2,\n  \"skills\": {\n    " + strings.Join(entries, ",\n    ") + "\n  }\n}\n")
	must(t, os.MkdirAll(proj, 0o755))
	must(t, os.WriteFile(filepath.Join(proj, "skills-lock.json"), []byte(b.String()), 0o644))
}

func newRW(t *testing.T) *rw {
	t.Helper()
	mc := newMachine(t)
	mc.gh.AddRepo("acme/tools", "main")
	writeTree(t, filepath.Join(mc.upstream, "skills", "beta"), map[string]string{"SKILL.md": betaMD, "notes.md": "notes\n"})
	commit := mc.gh.Commit(t, "acme/tools", "main", mc.upstream)
	hash, err := contenthash.Dir(filepath.Join(mc.upstream, "skills", "beta"))
	must(t, err)
	proj := filepath.Join(filepath.Dir(mc.h.Root()), "proj-k2")
	w := &rw{machine: mc, proj: proj, commit: commit, hash: hash}
	writeTree(t, proj, map[string]string{".agents/skills/alpha/SKILL.md": "---\nname: alpha\n---\n"})
	writeProjectLock(t, proj,
		"\"alpha\": "+lockEntry("acme/other", commit, "skills/alpha/SKILL.md", "00"),
		"\"beta\": "+lockEntry("acme/tools", commit, "skills/beta/SKILL.md", hash))
	w.app = w.build()
	return w
}

// build is the App of the project, composed as cmd/skillhub composes it.
func (w *rw) build() *app.App {
	w.t.Helper()
	files := fsadapter.NewFileOps(w.p.Guard())
	agents, err := data.LoadAgents(w.p, files)
	must(w.t, err)
	lock := skillslock.New(w.p, files)
	src := fsadapter.NewSourceOps(w.p.Guard())
	a, err := app.New(app.Deps{
		Paths: w.p, Agents: agents, Files: files, Dirs: fsadapter.NewScanner(w.p.Guard()),
		Lock: lock, ManagedLock: lock, Links: fsadapter.NewLinkOps(w.p.Guard()),
		State: w.state, Settings: w.settings, GitHub: w.gh, Git: w.git,
		Notifier: fakes.NewNotifier(), Background: fakes.NewBackgroundService(), Clock: w.clock, ProcDir: w.proc,
		ProjectDir: w.proj, Project: fsadapter.NewProjectOps(w.p.Guard()),
		ProjectLock: projectlock.New(w.p, w.proj, files, files),
		StageSkill: func(from, to string) (projectcopy.Staged, error) {
			got, err := src.StageSkill(from, to)
			if w.blankHash {
				got.ContentHash = ""
			}
			return projectcopy.Staged{TreeSHA: got.TreeSHA, ContentHash: got.ContentHash}, err
		},
	})
	must(w.t, err)
	return a
}

func (w *rw) missing() app.MissingSkill {
	w.t.Helper()
	rep, err := w.app.MissingSkills(bg)
	must(w.t, err)
	if len(rep.Skills) != 1 {
		w.t.Fatalf("missing skills: %+v", rep)
	}
	return rep.Skills[0]
}

// plan reviews and plans bringing beta back from GitHub.
func (w *rw) plan() (app.MissingReview, app.Proposal) {
	w.t.Helper()
	rev, err := w.app.ResolveMissing(bg, "beta")
	must(w.t, err)
	p, err := w.app.PlanRestoreMissing(bg, "beta", rev.Revision)
	must(w.t, err)
	return rev, p
}

func TestAnEntryWithoutAFolderShowsAsMissingInTheProject(t *testing.T) {
	w := newRW(t)
	rep, err := w.app.MissingSkills(bg)
	must(t, err)
	if len(rep.Skills) != 1 {
		t.Fatalf("report %+v", rep)
	}
	m := rep.Skills[0]
	if m.Name != "beta" || m.Folder != "beta" || m.Source != "acme/tools" || m.SkillPath != "skills/beta/SKILL.md" ||
		m.Commit != w.commit || m.ComputedHash != w.hash || !m.Restorable || m.FromGlobal {
		t.Fatalf("missing skill %+v", m)
	}
	if rep.ProjectDir != w.proj {
		t.Fatalf("project %q", rep.ProjectDir)
	}
}

func TestAnEntryWithAFolderRaisesNoWarning(t *testing.T) {
	w := newRW(t)
	writeTree(t, w.proj, map[string]string{".claude/skills/beta/SKILL.md": betaMD})
	rep, err := w.app.MissingSkills(bg)
	must(t, err)
	if len(rep.Skills) != 0 || len(rep.Unread) != 0 {
		t.Fatalf("report %+v", rep)
	}
	findings, err := w.app.Doctor(bg)
	must(t, err)
	for _, f := range findings {
		if f.Kind == "missing_in_project" {
			t.Fatalf("a finding for a skill that is there: %+v", f)
		}
	}
}

func TestNoWarningForAnyOtherReason(t *testing.T) {
	w := newRW(t)
	// A skill the lock does not record, an empty lock and no lock at all.
	writeTree(t, w.proj, map[string]string{".agents/skills/beta/SKILL.md": betaMD, ".agents/skills/manual/SKILL.md": "x"})
	for name, setup := range map[string]func(){
		"a skill with no entry": func() {},
		"an empty lock": func() {
			must(t, os.WriteFile(w.path("skills-lock.json"), []byte("{\n  \"version\": 2,\n  \"skills\": {}\n}\n"), 0o644))
		},
		"no lock": func() { must(t, os.Remove(w.path("skills-lock.json"))) },
	} {
		setup()
		rep, err := w.app.MissingSkills(bg)
		must(t, err)
		if len(rep.Skills) != 0 {
			t.Fatalf("%s: %+v", name, rep)
		}
	}
	findings, err := w.app.Doctor(bg)
	must(t, err)
	if slices.ContainsFunc(findings, func(f app.Finding) bool { return f.Kind == "missing_in_project" }) {
		t.Fatal("Doctor reports a missing skill")
	}
}

func TestAnUnreadablePlaceIsNotReportedAsMissing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	w := newRW(t)
	root := w.path(".agents/skills")
	must(t, os.Chmod(root, 0))
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	rep, err := w.app.MissingSkills(bg)
	must(t, err)
	if len(rep.Skills) != 0 || len(rep.Unread) == 0 {
		t.Fatalf("report %+v", rep)
	}
}

func TestAProjectLockThatCannotBeReadIsSaidAndNothingIsReported(t *testing.T) {
	w := newRW(t)
	must(t, os.WriteFile(w.path("skills-lock.json"), []byte("{\n  \"version\": 3,\n  \"skills\": {}\n}\n"), 0o644))
	rep, err := w.app.MissingSkills(bg)
	must(t, err)
	if len(rep.Skills) != 0 || rep.LockProblem == "" {
		t.Fatalf("report %+v", rep)
	}
}

func TestWithoutAProjectNothingIsMissing(t *testing.T) {
	m := newMachine(t)
	rep, err := m.app.MissingSkills(bg)
	must(t, err)
	if len(rep.Skills) != 0 || rep.ProjectDir != "" {
		t.Fatalf("report %+v", rep)
	}
}

func TestInstallingInTheProjectGoesThroughReviewPlanAndApproval(t *testing.T) {
	w := newRW(t)
	lockBefore := w.lockText()
	homeBefore := homeLines(t, w.machine)

	// Review: the files, at the recorded commit; nothing is written yet.
	rev, err := w.app.ResolveMissing(bg, "beta")
	must(t, err)
	if rev.Revision.Commit != w.commit || rev.Tip || len(rev.Revision.FileChanges) != 2 || rev.Revision.Prepared.StagedPath == "" {
		t.Fatalf("review %+v", rev)
	}
	if w.lockText() != lockBefore || fileExists(w.path(".agents/skills/beta")) {
		t.Fatal("the review wrote in the project")
	}

	// Plan: what is created, with the layout of npx skills and no lock step.
	p, err := w.app.PlanRestoreMissing(bg, "beta", rev.Revision)
	must(t, err)
	if p.PlanID == "" || p.Missing == nil || p.Request.Action != app.ActionRestoreMissing {
		t.Fatalf("plan %+v", p)
	}
	if p.Missing.Name != "beta" || p.Missing.Folder != "beta" || p.Missing.Commit != w.commit || p.Missing.HashMismatch || p.Missing.Tip || p.Missing.NeedsApproval {
		t.Fatalf("preview %+v", p.Missing)
	}
	for _, s := range p.Steps {
		if strings.Contains(strings.ToLower(s.Kind), "lock") {
			t.Fatalf("a restore holds a lock step: %+v", p.Steps)
		}
	}
	if w.lockText() != lockBefore {
		t.Fatal("planning wrote the lock")
	}

	// Approval: only the identifier the user saw runs.
	if _, err := w.app.ApplyPlan(bg, p.Request, "not-the-plan"); !errors.Is(err, app.ErrPlanChanged) {
		t.Fatalf("a wrong identifier: %v", err)
	}
	if w.lockText() != lockBefore || fileExists(w.path(".agents/skills/beta")) {
		t.Fatal("a refused plan wrote something")
	}
	res, err := w.app.ApplyPlan(bg, p.Request, p.PlanID)
	must(t, err)
	if res.SnapshotID == "" {
		t.Fatalf("result %+v", res)
	}

	// Folder, link and lock as K0 leaves them, and no ref.
	if b, _ := os.ReadFile(w.path(".agents/skills/beta/SKILL.md")); string(b) != betaMD {
		t.Fatalf("beta: %q", b)
	}
	if got, _ := os.Readlink(w.path(".claude/skills/beta")); got != "../../.agents/skills/beta" {
		t.Fatalf("link %q", got)
	}
	if w.lockText() != lockBefore || strings.Contains(w.lockText(), "\"ref\"") {
		t.Fatalf("the lock changed:\n%s", w.lockText())
	}
	if got, err := contenthash.Dir(w.path(".agents/skills/beta")); err != nil || got != w.hash {
		t.Fatalf("restored content hash %q, %v", got, err)
	}
	if line := w.lastV2(); line.Target != "v2:restore-missing" {
		t.Fatalf("journal %+v", line)
	}
	if rep, err := w.app.MissingSkills(bg); err != nil || len(rep.Skills) != 0 {
		t.Fatalf("still missing: %+v, %v", rep, err)
	}
	// The home is as it was: staging cleaned, global lock untouched.
	must(t, w.app.DiscardRevision(rev.Revision))
	if d := homeDiff(homeBefore, homeLines(t, w.machine)); d != "" {
		t.Fatalf("the home changed:\n%s", d)
	}
	entries, _ := os.ReadDir(w.p.StagingDir())
	if len(entries) != 0 {
		t.Fatalf("staged copies left: %v", entries)
	}
}

func TestUndoRemovesTheFolderKeepsTheEntryAndNeverTramplesLaterChanges(t *testing.T) {
	w := newRW(t)
	lockBefore := w.lockText()
	_, p := w.plan()
	res, err := w.app.ApplyPlan(bg, p.Request, p.PlanID)
	must(t, err)

	u, err := w.app.PlanUndo(bg, res.SnapshotID)
	must(t, err)
	_, err = w.app.ApplyPlan(bg, u.Request, u.PlanID)
	must(t, err)
	if fileExists(w.path(".agents/skills/beta")) || fileExists(w.path(".claude/skills/beta")) {
		t.Fatal("undo left the restored skill")
	}
	if w.lockText() != lockBefore {
		t.Fatalf("undo changed the lock:\n%s", w.lockText())
	}
	if rep, _ := w.app.MissingSkills(bg); len(rep.Skills) != 1 {
		t.Fatal("after the undo the skill is missing again")
	}

	// Again, but the user edits the restored skill before undoing.
	_, p = w.plan()
	res, err = w.app.ApplyPlan(bg, p.Request, p.PlanID)
	must(t, err)
	edited := w.path(".agents/skills/beta/SKILL.md")
	must(t, os.WriteFile(edited, []byte("mine\n"), 0o644))
	if _, err := w.app.PlanUndo(bg, res.SnapshotID); !errors.Is(err, app.ErrNothingToUndo) {
		t.Fatalf("undo over an edit: %v", err)
	}
	if b, _ := os.ReadFile(edited); string(b) != "mine\n" || w.lockText() != lockBefore {
		t.Fatal("the user's edit or the entry changed")
	}
}

func TestTheDownloadThatDoesNotMatchTheLockedHashNeedsExplicitApproval(t *testing.T) {
	w := newRW(t)
	writeProjectLock(t, w.proj,
		"\"alpha\": "+lockEntry("acme/other", w.commit, "skills/alpha/SKILL.md", "00"),
		"\"beta\": "+lockEntry("acme/tools", w.commit, "skills/beta/SKILL.md", strings.Repeat("0", 64)))
	lockBefore := w.lockText()
	_, p := w.plan()
	if !p.Missing.HashMismatch || !p.Missing.NeedsApproval || p.Missing.WantHash != strings.Repeat("0", 64) || p.Missing.GotHash != w.hash {
		t.Fatalf("preview %+v", p.Missing)
	}
	if _, err := w.app.ApplyPlan(bg, p.Request, p.PlanID); !errors.Is(err, app.ErrNeedsApproval) {
		t.Fatalf("without the explicit approval: %v", err)
	}
	if fileExists(w.path(".agents/skills/beta")) {
		t.Fatal("the plan ran without the explicit approval")
	}
	res, err := w.app.ApplyPlan(bg, p.Request.WithApproval(), p.PlanID)
	must(t, err)
	if res.SnapshotID == "" || !fileExists(w.path(".agents/skills/beta/SKILL.md")) {
		t.Fatalf("result %+v", res)
	}
	if w.lockText() != lockBefore {
		t.Fatal("the entry was rewritten")
	}
}

func TestAnEntryWithoutACommitInstallsTheTipOnlyWithExplicitApproval(t *testing.T) {
	w := newRW(t)
	writeProjectLock(t, w.proj,
		"\"alpha\": "+lockEntry("acme/other", w.commit, "skills/alpha/SKILL.md", "00"),
		"\"beta\": "+lockEntry("acme/tools", "", "skills/beta/SKILL.md", w.hash))
	lockBefore := w.lockText()
	// The repository moved on after the lock was written.
	writeTree(t, filepath.Join(w.upstream, "skills", "beta"), map[string]string{"SKILL.md": betaMD + "newer\n"})
	tip := w.gh.Commit(t, "acme/tools", "main", w.upstream)

	if m := w.missing(); m.Commit != "" || !m.Restorable {
		t.Fatalf("missing %+v", m)
	}
	rev, p := w.plan()
	if !rev.Tip || rev.Revision.Commit != tip {
		t.Fatalf("review %+v, tip %s", rev, tip)
	}
	if !p.Missing.Tip || p.Missing.Commit != tip || p.Missing.Recorded != "" || !p.Missing.NeedsApproval || !p.Missing.HashMismatch {
		t.Fatalf("preview %+v", p.Missing)
	}
	if _, err := w.app.ApplyPlan(bg, p.Request, p.PlanID); !errors.Is(err, app.ErrNeedsApproval) {
		t.Fatalf("without approval: %v", err)
	}
	if fileExists(w.path(".agents/skills/beta")) {
		t.Fatal("the tip was installed without approval")
	}
	_, err := w.app.ApplyPlan(bg, p.Request.WithApproval(), p.PlanID)
	must(t, err)
	if w.lockText() != lockBefore || strings.Contains(w.lockText(), "ref") {
		t.Fatalf("the lock changed or got a ref:\n%s", w.lockText())
	}
	if b, _ := os.ReadFile(w.path(".agents/skills/beta/SKILL.md")); string(b) != betaMD+"newer\n" {
		t.Fatalf("beta: %q", b)
	}
}

func TestAnEntryThatCannotBeRestoredFromGitHubIsReportedWithoutAnAction(t *testing.T) {
	w := newRW(t)
	writeProjectLock(t, w.proj,
		"\"alpha\": "+lockEntry("acme/other", w.commit, "skills/alpha/SKILL.md", "00"),
		"\"beta\": {\n      \"source\": \"../beta\",\n      \"sourceType\": \"local\",\n      \"computedHash\": \""+w.hash+"\"\n    }")
	m := w.missing()
	if m.Restorable || m.FromGlobal || m.Why != "source_type" || m.WhyType != "local" {
		t.Fatalf("missing %+v", m)
	}
	if _, err := w.app.ResolveMissing(bg, "beta"); !errors.Is(err, app.ErrNotRestorable) {
		t.Fatalf("ResolveMissing: %v", err)
	}
	offer, err := w.app.Repairs(bg, "missing_in_project:beta")
	must(t, err)
	if len(offer.Repairs) != 0 || offer.Reason == "" {
		t.Fatalf("offer %+v", offer)
	}
}

func TestOnlyAMissingSkillOfTheLockCanBeBroughtBack(t *testing.T) {
	w := newRW(t)
	if _, err := w.app.ResolveMissing(bg, "alpha"); !errors.Is(err, app.ErrNotMissing) {
		t.Fatalf("a skill that is there: %v", err)
	}
	if _, err := w.app.ResolveMissing(bg, "nobody"); !errors.Is(err, app.ErrNotMissing) {
		t.Fatalf("a skill the lock does not record: %v", err)
	}
	// A request for a skill the lock records, with a copy of another one.
	rev, err := w.app.ResolveMissing(bg, "beta")
	must(t, err)
	forged := rev.Revision
	forged.Repo = "evil/tools"
	if _, err := w.app.PlanRestoreMissing(bg, "beta", forged); err == nil {
		t.Fatal("a review of another repository was planned")
	}
	forged = rev.Revision
	forged.SkillPath = "skills/other/SKILL.md"
	if _, err := w.app.PlanRestoreMissing(bg, "beta", forged); err == nil {
		t.Fatal("a review of another path was planned")
	}
	forged = rev.Revision
	forged.Commit = strings.Repeat("a", 40)
	forged.Prepared.Resolved.Commit = forged.Commit
	if _, err := w.app.PlanRestoreMissing(bg, "beta", forged); err == nil {
		t.Fatal("a review of another commit was planned")
	}
	forged = rev.Revision
	forged.Prepared.StagedPath = w.path(".agents/skills/alpha")
	if _, err := w.app.PlanRestoreMissing(bg, "beta", forged); err == nil {
		t.Fatal("a copy outside the install staging was planned")
	}
}

// A global skill is offered as the source only when its provenance and its
// content are the ones the lock records.
func TestCopyFromGlobalsIsOfferedOnlyWhenProvenanceAndContentMatch(t *testing.T) {
	global := func(t *testing.T, w *rw, source, skillPath, commit, skillMD string) {
		t.Helper()
		writeTree(t, filepath.Join(w.p.Home(), ".agents", "skills", "beta"), map[string]string{"SKILL.md": skillMD, "notes.md": "notes\n"})
		c := ""
		if commit != "" {
			c = ",\n      \"commit\": \"" + commit + "\""
		}
		must(t, os.MkdirAll(filepath.Dir(w.p.SkillsLockFile()), 0o755))
		must(t, os.WriteFile(w.p.SkillsLockFile(), []byte("{\n  \"version\": 3,\n  \"skills\": {\n    \"beta\": {\n      \"source\": \""+source+
			"\",\n      \"sourceType\": \"github\",\n      \"skillPath\": \""+skillPath+"\",\n      \"skillFolderHash\": \"abc\""+c+"\n    }\n  },\n  \"dismissed\": {}\n}\n"), 0o644))
	}
	cases := []struct {
		name  string
		setup func(t *testing.T, w *rw)
		want  bool
	}{
		{"same provenance and content", func(t *testing.T, w *rw) { global(t, w, "acme/tools", "skills/beta/SKILL.md", "", betaMD) }, true},
		{"same provenance, content and commit", func(t *testing.T, w *rw) { global(t, w, "acme/tools", "skills/beta/SKILL.md", w.commit, betaMD) }, true},
		{"edited content", func(t *testing.T, w *rw) { global(t, w, "acme/tools", "skills/beta/SKILL.md", "", betaMD+"mine\n") }, false},
		{"another source", func(t *testing.T, w *rw) { global(t, w, "acme/fork", "skills/beta/SKILL.md", "", betaMD) }, false},
		{"another path", func(t *testing.T, w *rw) { global(t, w, "acme/tools", "other/beta/SKILL.md", "", betaMD) }, false},
		{"another commit", func(t *testing.T, w *rw) {
			global(t, w, "acme/tools", "skills/beta/SKILL.md", strings.Repeat("b", 40), betaMD)
		}, false},
		{"a global without provenance", func(t *testing.T, w *rw) {
			writeTree(t, filepath.Join(w.p.Home(), ".agents", "skills", "beta"), map[string]string{"SKILL.md": betaMD, "notes.md": "notes\n"})
			must(t, os.WriteFile(w.p.SkillsLockFile(), []byte("{\n  \"version\": 3,\n  \"skills\": {},\n  \"dismissed\": {}\n}\n"), 0o644))
		}, false},
		{"no global copy", func(t *testing.T, w *rw) {}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newRW(t)
			c.setup(t, w)
			if got := w.missing().FromGlobal; got != c.want {
				t.Fatalf("FromGlobal = %v, want %v", got, c.want)
			}
			offer, err := w.app.Repairs(bg, "missing_in_project:beta")
			must(t, err)
			if has := slices.Contains(offer.Repairs, app.RepairCopyFromGlobal); has != c.want {
				t.Fatalf("offer %+v", offer)
			}
			if !slices.Contains(offer.Repairs, app.RepairInstallInProject) {
				t.Fatalf("the install is always offered for a GitHub entry: %+v", offer)
			}
		})
	}
}

func TestCopyingFromTheGlobalsLeavesTheEntryAndNeedsNoNetwork(t *testing.T) {
	w := newRW(t)
	writeTree(t, filepath.Join(w.p.Home(), ".agents", "skills", "beta"), map[string]string{"SKILL.md": betaMD, "notes.md": "notes\n"})
	must(t, os.WriteFile(w.p.SkillsLockFile(), []byte("{\n  \"version\": 3,\n  \"skills\": {\n    \"beta\": {\n      \"source\": \"acme/tools\",\n      \"sourceType\": \"github\",\n      \"skillPath\": \"skills/beta/SKILL.md\",\n      \"skillFolderHash\": \"abc\"\n    }\n  },\n  \"dismissed\": {}\n}\n"), 0o644))
	lockBefore := w.lockText()
	globalBefore, _ := os.ReadFile(w.p.SkillsLockFile())
	if !w.missing().FromGlobal {
		t.Fatal("the global copy is not offered")
	}
	callsBefore := len(w.gh.Calls())
	p, err := w.app.PlanCopyMissing(bg, "beta")
	must(t, err)
	if p.Missing == nil || !p.Missing.FromGlobal || p.Missing.HashMismatch || p.Missing.NeedsApproval || p.Request.Action != app.ActionRestoreMissing {
		t.Fatalf("plan %+v", p.Missing)
	}
	res, err := w.app.ApplyPlan(bg, p.Request, p.PlanID)
	must(t, err)
	if res.SnapshotID == "" {
		t.Fatalf("result %+v", res)
	}
	if got, err := contenthash.Dir(w.path(".agents/skills/beta")); err != nil || got != w.hash {
		t.Fatalf("copied content hash %q, %v", got, err)
	}
	if w.lockText() != lockBefore {
		t.Fatal("the project lock changed")
	}
	if len(w.gh.Calls()) != callsBefore {
		t.Fatalf("copying from the globals read GitHub: %v", w.gh.Calls()[callsBefore:])
	}
	if after, _ := os.ReadFile(w.p.SkillsLockFile()); string(after) != string(globalBefore) {
		t.Fatal("the global lock changed")
	}
	if b, _ := os.ReadFile(filepath.Join(w.p.Home(), ".agents", "skills", "beta", "SKILL.md")); string(b) != betaMD {
		t.Fatal("the global skill changed")
	}
}

func TestCopyingFromTheGlobalsIsRefusedWhenTheyDoNotMatch(t *testing.T) {
	w := newRW(t)
	if _, err := w.app.PlanCopyMissing(bg, "beta"); !errors.Is(err, app.ErrNoGlobalCopy) {
		t.Fatalf("PlanCopyMissing without a global copy: %v", err)
	}
}

func TestMissingSkillsAreAFindingOfSaludWithTheirRepairs(t *testing.T) {
	w := newRW(t)
	findings, err := w.app.Doctor(bg)
	must(t, err)
	var got []app.Finding
	for _, f := range findings {
		if f.Kind == "missing_in_project" {
			got = append(got, f)
		}
	}
	if len(got) != 1 || got[0].ID != "missing_in_project:beta" || got[0].Name != "beta" || got[0].Skill != "" {
		t.Fatalf("findings %+v", got)
	}
	offer, err := w.app.Repairs(bg, got[0].ID)
	must(t, err)
	if !slices.Equal(offer.Repairs, []string{app.RepairInstallInProject}) {
		t.Fatalf("offer %+v", offer)
	}
	ov, err := w.app.Overview(bg)
	must(t, err)
	if !ov.Repairable["missing_in_project:beta"] || !slices.ContainsFunc(ov.Findings, func(f app.Finding) bool { return f.ID == "missing_in_project:beta" }) {
		t.Fatalf("overview %+v", ov.Findings)
	}
	// A finding that is no longer true is stale.
	writeTree(t, w.proj, map[string]string{".agents/skills/beta/SKILL.md": betaMD})
	if _, err := w.app.Repairs(bg, "missing_in_project:beta"); !errors.Is(err, app.ErrStale) {
		t.Fatalf("a finding that no longer holds: %v", err)
	}
}

func TestMissingSkillsAppearInTheDashboardSnapshot(t *testing.T) {
	w := newRW(t)
	snap, err := w.app.LoadDashboard(bg)
	must(t, err)
	if len(snap.MissingSkills) != 1 || snap.MissingSkills[0].Name != "beta" {
		t.Fatalf("snapshot %+v", snap.MissingSkills)
	}
}

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// A restore that fails while it runs leaves no staged copy behind: the
// engine rolled it back, so nothing owns the staging any more.
func TestAFailedRestoreLeavesNoStagedCopy(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes everywhere")
	}
	w := newRW(t)
	_, p := w.plan()
	root := w.path(".agents/skills")
	must(t, os.Chmod(root, 0o555))
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	if _, err := w.app.ApplyPlan(bg, p.Request, p.PlanID); err == nil {
		t.Fatal("the restore ran in a folder that cannot be written")
	}
	must(t, os.Chmod(root, 0o755))
	if left, _ := os.ReadDir(w.p.StagingDir()); len(left) != 0 {
		t.Fatalf("a failed restore left staged copies: %v", left)
	}
	if fileExists(w.path(".agents/skills/beta")) || fileExists(w.path(".claude/skills/beta")) {
		t.Fatal("a failed restore left part of the skill")
	}
}

// A lock entry with no computedHash cannot prove what was downloaded: it is a
// warning that needs the explicit approval, as a hash that differs is.
func TestAnEntryWithoutAHashNeedsExplicitApproval(t *testing.T) {
	w := newRW(t)
	writeProjectLock(t, w.proj,
		"\"alpha\": "+lockEntry("acme/other", w.commit, "skills/alpha/SKILL.md", "00"),
		"\"beta\": "+lockEntry("acme/tools", w.commit, "skills/beta/SKILL.md", ""))
	_, p := w.plan()
	if p.Missing == nil || !p.Missing.HashMismatch || !p.Missing.NeedsApproval {
		t.Fatalf("preview %+v", p.Missing)
	}
	if _, err := w.app.ApplyPlan(bg, p.Request, p.PlanID); !errors.Is(err, app.ErrNeedsApproval) {
		t.Fatalf("without the approval: %v", err)
	}
	if fileExists(w.path(".agents/skills/beta")) {
		t.Fatal("a plan with a warning ran without approval")
	}
}

// While an operation is pending it owns the staging: reviewing or planning a
// restore refuses and leaves every byte of it as it was, a staged copy of
// somebody else's included.
func TestWhileAnOperationIsPendingAReviewOrAPlanTouchNothingOfTheStaging(t *testing.T) {
	w := newRW(t)
	rev, err := w.app.ResolveMissing(bg, "beta")
	must(t, err)
	other, err := w.app.PlanDisable(bg, "agent-browser")
	must(t, err)
	crashAfterBegin(t, w.machine, other)
	must(t, os.MkdirAll(filepath.Join(w.p.StagingDir(), "copy-feedface00"), 0o755))
	must(t, os.WriteFile(filepath.Join(w.p.StagingDir(), "copy-feedface00", "keep"), []byte("x"), 0o644))
	before := homeLines(t, w.machine)

	if _, err := w.app.ResolveMissing(bg, "beta"); !errors.Is(err, app.ErrOperationPending) {
		t.Fatalf("ResolveMissing while an operation is pending: %v", err)
	}
	if _, err := w.app.PlanRestoreMissing(bg, "beta", rev.Revision); !errors.Is(err, app.ErrOperationPending) {
		t.Fatalf("PlanRestoreMissing while an operation is pending: %v", err)
	}
	if d := homeDiff(before, homeLines(t, w.machine)); d != "" {
		t.Fatalf("the staging changed while an operation was pending:\n%s", d)
	}
}

// A restore that ran leaves no reviewed copy in the install staging: the app
// tidies it, the caller does not have to.
func TestARestoreThatRanLeavesNoReviewedCopyInTheInstallStaging(t *testing.T) {
	w := newRW(t)
	rev, p := w.plan()
	if !fileExists(rev.Revision.Prepared.StagedPath) {
		t.Fatal("fixture: the reviewed copy is not in the install staging")
	}
	_, err := w.app.ApplyPlan(bg, p.Request, p.PlanID)
	must(t, err)
	if fileExists(rev.Revision.Prepared.StagedPath) || fileExists(w.p.InstallStagingDir()) {
		t.Fatalf("the reviewed copy was left in %s", w.p.InstallStagingDir())
	}
}

// An entry with no computedHash and a copy that tells none either proves
// nothing: two empty hashes are not a match.
func TestTwoEmptyHashesAreNotAMatch(t *testing.T) {
	w := newRW(t)
	w.blankHash = true
	writeProjectLock(t, w.proj,
		"\"alpha\": "+lockEntry("acme/other", w.commit, "skills/alpha/SKILL.md", "00"),
		"\"beta\": "+lockEntry("acme/tools", w.commit, "skills/beta/SKILL.md", ""))
	w.app = w.build()
	_, p := w.plan()
	if p.Missing == nil || !p.Missing.NeedsApproval {
		t.Fatalf("preview %+v", p.Missing)
	}
}

// Rule R6: what the project could not be read in is said by every report that
// would have listed the missing skills, with the same warning the global
// reading uses, and nothing is reported missing over it.
func TestWhatTheProjectCouldNotReadIsSaidByDoctorOverviewAndDashboard(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	hasPath := func(ws []app.ReadWarning, suffix string) bool {
		return slices.ContainsFunc(ws, func(w app.ReadWarning) bool { return strings.HasSuffix(w.Path, suffix) && w.Cause != "" })
	}
	for name, c := range map[string]struct {
		setup func(t *testing.T, w *rw)
		path  string
	}{
		"a lock with a merge conflict": {
			setup: func(t *testing.T, w *rw) {
				must(t, os.WriteFile(w.path("skills-lock.json"), []byte("<<<<<<< HEAD\n{}\n=======\n{}\n>>>>>>> x\n"), 0o644))
			},
			path: "skills-lock.json",
		},
		"a folder that cannot be read": {
			setup: func(t *testing.T, w *rw) {
				writeTree(t, w.proj, map[string]string{".claude/skills/other/SKILL.md": "x"})
				must(t, os.Chmod(w.path(".claude/skills"), 0))
				t.Cleanup(func() { _ = os.Chmod(w.path(".claude/skills"), 0o755) })
			},
			path: ".claude/skills/beta",
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newRW(t)
			c.setup(t, w)
			rep, err := w.app.DoctorReport(bg)
			must(t, err)
			if !hasPath(rep.Unread, c.path) {
				t.Errorf("DoctorReport does not say what could not be read (%s): %+v", c.path, rep.Unread)
			}
			if slices.ContainsFunc(rep.Findings, func(f app.Finding) bool { return f.Kind == "missing_in_project" }) {
				t.Error("a skill is reported missing over what could not be read")
			}
			ov, err := w.app.Overview(bg)
			must(t, err)
			if !hasPath(ov.Unread, c.path) {
				t.Errorf("Overview does not say what could not be read (%s): %+v", c.path, ov.Unread)
			}
			snap, err := w.app.LoadDashboard(bg)
			must(t, err)
			if !hasPath(snap.Unread, c.path) {
				t.Errorf("the dashboard does not say what could not be read (%s): %+v", c.path, snap.Unread)
			}
		})
	}
}
