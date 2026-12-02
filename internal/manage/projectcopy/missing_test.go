package projectcopy_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
)

// A lock entry whose skill is not in the project is the only thing that is
// reported as missing (docs/design-v3.md 6.4).

func (w *world) writeLock(entries ...string) {
	w.t.Helper()
	var b strings.Builder
	b.WriteString("{\n  \"version\": 2,\n  \"skills\": {\n")
	for i, e := range entries {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("    " + e)
	}
	b.WriteString("\n  }\n}\n")
	write(w.t, w.dir, "skills-lock.json", b.String())
}

func (w *world) finder() projectcopy.Finder {
	return projectcopy.Finder{ProjectDir: w.dir, Project: w.pfs, Lock: w.plock}
}

func names(r projectcopy.MissingReport) []string {
	var out []string
	for _, m := range r.Missing {
		out = append(out, m.Name)
	}
	return out
}

func demoEntry(name, hash string) string {
	return "\"" + name + "\": " + entry("example/demo-skills", commitDemo, "skills/"+name+"/SKILL.md", hash)
}

func TestAnEntryWithoutFolderIsMissing(t *testing.T) {
	w := newWorld(t)
	write(t, w.dir, ".agents/skills/alpha/SKILL.md", alphaSkillMD)
	w.writeLock(demoEntry("alpha", alphaHash), demoEntry("beta", betaHash))
	r, err := w.finder().Find()
	must(t, err)
	if got := names(r); len(got) != 1 || got[0] != "beta" {
		t.Fatalf("missing %v, want [beta]", got)
	}
	m := r.Missing[0]
	if m.Folder != "beta" || m.Entry.Source != "example/demo-skills" || m.Entry.SkillPath != "skills/beta/SKILL.md" ||
		m.Entry.Commit != commitDemo || m.Entry.ComputedHash != betaHash {
		t.Fatalf("the report lost what the lock records: %+v", m)
	}
	if len(r.Unread) != 0 {
		t.Fatalf("unread %+v", r.Unread)
	}
}

func TestAnEntryWithAFolderRaisesNoWarning(t *testing.T) {
	cases := map[string]func(w *world){
		"folder in .agents": func(w *world) { write(t, w.dir, ".agents/skills/beta/SKILL.md", betaSkillMD) },
		"folder in .claude": func(w *world) { write(t, w.dir, ".claude/skills/beta/SKILL.md", betaSkillMD) },
		"link and folder (this repo's layout)": func(w *world) {
			write(t, w.dir, ".claude/skills/beta/SKILL.md", betaSkillMD)
			must(t, os.MkdirAll(w.path(".agents/skills"), 0o755))
			must(t, os.Symlink("../../.claude/skills/beta", w.path(".agents/skills/beta")))
		},
		"a folder that was edited":  func(w *world) { write(t, w.dir, ".agents/skills/beta/SKILL.md", "edited\n") },
		"a folder without SKILL.md": func(w *world) { write(t, w.dir, ".agents/skills/beta/notes.md", "notes\n") },
		"the name npx would give it": func(w *world) {
			write(t, w.dir, ".agents/skills/my-skill/SKILL.md", "x")
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			mk(w)
			if name == "the name npx would give it" {
				w.writeLock(demoEntry("My Skill", betaHash))
			} else {
				w.writeLock(demoEntry("beta", betaHash))
			}
			r, err := w.finder().Find()
			must(t, err)
			if len(r.Missing) != 0 || len(r.Unread) != 0 {
				t.Fatalf("report %+v", r)
			}
		})
	}
}

func TestNothingElseIsReportedAsMissing(t *testing.T) {
	t.Run("no lock", func(t *testing.T) {
		w := newWorld(t)
		write(t, w.dir, ".agents/skills/alpha/SKILL.md", alphaSkillMD)
		r, err := w.finder().Find()
		must(t, err)
		if len(r.Missing) != 0 || len(r.Unread) != 0 {
			t.Fatalf("report %+v", r)
		}
	})
	t.Run("a skill with no entry", func(t *testing.T) {
		w := newWorld(t)
		write(t, w.dir, ".agents/skills/manual/SKILL.md", "x")
		w.writeLock(demoEntry("alpha", alphaHash))
		write(t, w.dir, ".agents/skills/alpha/SKILL.md", alphaSkillMD)
		r, err := w.finder().Find()
		must(t, err)
		if len(r.Missing) != 0 {
			t.Fatalf("report %+v", r)
		}
	})
	t.Run("an empty lock", func(t *testing.T) {
		w := newWorld(t)
		write(t, w.dir, "skills-lock.json", "{\n  \"version\": 2,\n  \"skills\": {}\n}\n")
		r, err := w.finder().Find()
		must(t, err)
		if len(r.Missing) != 0 {
			t.Fatalf("report %+v", r)
		}
	})
	t.Run("entries of other kinds are still entries, not other warnings", func(t *testing.T) {
		w := newWorld(t)
		w.writeLock("\"local-one\": {\n      \"source\": \"../x\",\n      \"sourceType\": \"local\",\n      \"computedHash\": \"" + betaHash + "\"\n    }")
		r, err := w.finder().Find()
		must(t, err)
		if got := names(r); len(got) != 1 || got[0] != "local-one" {
			t.Fatalf("missing %v", got)
		}
	})
}

func TestAnUnreadablePlaceIsNotMissing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	w := newWorld(t)
	write(t, w.dir, ".agents/skills/alpha/SKILL.md", alphaSkillMD)
	w.writeLock(demoEntry("alpha", alphaHash), demoEntry("beta", betaHash))
	root := w.path(".agents/skills")
	must(t, os.Chmod(root, 0))
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	r, err := w.finder().Find()
	must(t, err)
	if len(r.Missing) != 0 {
		t.Fatalf("an entry was reported missing over a place that was not read: %+v", r.Missing)
	}
	if len(r.Unread) == 0 {
		t.Fatal("the unread place was not reported")
	}
}

func TestAProjectLockThatCannotBeReadReportsNothingMissing(t *testing.T) {
	w := newWorld(t)
	write(t, w.dir, "skills-lock.json", "{\n  \"version\": 3,\n  \"skills\": {\"beta\": {}}\n}\n")
	r, err := w.finder().Find()
	if !errors.Is(err, projectcopy.ErrLockUnreadable) {
		t.Fatalf("want ErrLockUnreadable for a lock of version 3, got %v", err)
	}
	if len(r.Missing) != 0 {
		t.Fatalf("report %+v", r)
	}
	write(t, w.dir, "skills-lock.json", "not json")
	if _, err := w.finder().Find(); !errors.Is(err, projectcopy.ErrLockUnreadable) {
		t.Fatalf("a lock that is not JSON: %v", err)
	}
}

func TestFindingMissingSkillsWritesNothing(t *testing.T) {
	w := newWorld(t)
	w.writeLock(demoEntry("beta", betaHash))
	before := snapshotTree(t, w.dir)
	_, err := w.finder().Find()
	must(t, err)
	if d := mapDiff(before, snapshotTree(t, w.dir)); d != "" {
		t.Fatal(d)
	}
	if !w.stagingEmpty() {
		t.Fatal("finding wrote in the staging")
	}
}

// Restoring a missing skill is a batch with no lock step: the entry that is
// already in the lock stays exactly as it is.

func (w *world) betaPlain() projectcopy.Source {
	return w.source("beta", map[string]string{"SKILL.md": betaSkillMD}, nil)
}

func TestRestoringLeavesTheLockExactlyAsItWasAndUndoKeepsTheEntry(t *testing.T) {
	w := newWorld(t)
	write(t, w.dir, ".agents/skills/alpha/SKILL.md", alphaSkillMD)
	w.writeLock(demoEntry("alpha", alphaHash), demoEntry("beta", betaHash))
	lockBefore := w.lock()

	p, err := w.planner.PlanKeyedAs("restore-missing", "0123456789ab", []projectcopy.Source{w.betaPlain()})
	must(t, err)
	if p.Action != "restore-missing" {
		t.Fatalf("action %q", p.Action)
	}
	if len(p.Preview.Skills) != 1 || p.Preview.Skills[0].ContentHash != betaHash || p.Preview.Skills[0].LockEntry {
		t.Fatalf("preview %+v", p.Preview)
	}
	for _, s := range p.Steps {
		if s.Kind == engine.StepProjectLockAdd || s.Kind == engine.StepProjectLockRemove {
			t.Fatalf("a restore holds a lock step: %+v", s)
		}
	}
	out := w.apply(p)
	must(t, p.Discard())
	if w.lock() != lockBefore {
		t.Fatalf("the lock changed:\n%s", w.lock())
	}
	if strings.Contains(w.lock(), "\"ref\"") {
		t.Fatal("a ref appeared")
	}
	if b, _ := os.ReadFile(w.path(".agents/skills/beta/SKILL.md")); string(b) != betaSkillMD {
		t.Fatalf("beta: %q", b)
	}
	if got, _ := os.Readlink(w.path(".claude/skills/beta")); got != "../../.agents/skills/beta" {
		t.Fatalf("link %q", got)
	}
	if r, err := w.finder().Find(); err != nil || len(r.Missing) != 0 {
		t.Fatalf("still missing after the restore: %+v, %v", r, err)
	}

	// The user edits the restored skill; undo keeps it, and the entry stays.
	edited := w.path(".agents/skills/beta/SKILL.md")
	must(t, os.WriteFile(edited, []byte("mine\n"), 0o644))
	if _, err := w.eng.UndoPlan(out.SnapshotID); !errors.Is(err, engine.ErrNothingToUndo) || !strings.Contains(err.Error(), "kept beta (modified)") {
		t.Fatalf("undo of a skill the user changed: %v", err)
	}
	if b, _ := os.ReadFile(edited); string(b) != "mine\n" {
		t.Fatal("the user's edit was lost")
	}
	if w.lock() != lockBefore {
		t.Fatal("undo changed the lock")
	}
}

func TestUndoOfARestoreRemovesTheFolderAndKeepsTheEntry(t *testing.T) {
	w := newWorld(t)
	w.writeLock(demoEntry("beta", betaHash))
	lockBefore := w.lock()
	before := snapshotTree(t, w.dir)
	p, err := w.planner.PlanKeyedAs("restore-missing", "0123456789ab", []projectcopy.Source{w.betaPlain()})
	must(t, err)
	out := w.apply(p)
	must(t, p.Discard())
	undo, err := w.eng.UndoPlan(out.SnapshotID)
	must(t, err)
	_, err = w.eng.Apply(t.Context(), undo)
	must(t, err)
	if _, err := os.Lstat(w.path(".agents/skills/beta")); err == nil {
		t.Fatal("the restored folder is still there")
	}
	if _, err := os.Lstat(w.path(".claude/skills/beta")); err == nil {
		t.Fatal("the restored link is still there")
	}
	if w.lock() != lockBefore {
		t.Fatalf("undo changed the lock:\n%s", w.lock())
	}
	for k, v := range before {
		if k != ".agents" && k != ".claude" && snapshotTree(t, w.dir)[k] != v {
			t.Fatalf("%s changed", k)
		}
	}
}

func TestAKeyedRestoreMakesPlanningTwiceGiveTheSamePlan(t *testing.T) {
	w := newWorld(t)
	w.writeLock(demoEntry("beta", betaHash))
	src := w.betaPlain()
	p1, err := w.planner.PlanKeyedAs("restore-missing", "0123456789ab", []projectcopy.Source{src})
	must(t, err)
	p2, err := w.planner.PlanKeyedAs("restore-missing", "0123456789ab", []projectcopy.Source{src})
	must(t, err)
	if p1.ID != p2.ID {
		t.Fatalf("the plan changed between two plannings: %s, %s", p1.ID, p2.ID)
	}
	must(t, p2.Discard())
	if !w.stagingEmpty() {
		t.Fatal("Discard left the staging")
	}
	if _, err := w.planner.PlanKeyedAs("restore-missing", "not hex!", []projectcopy.Source{src}); err == nil {
		t.Fatal("a key that is not hexadecimal was accepted")
	}
}
