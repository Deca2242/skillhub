package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/manage/engine"
)

// copyStaged lists the folders of the copies the staging holds.
func (w *copyWorld) copyStaged() []string {
	w.t.Helper()
	entries, err := os.ReadDir(w.p.StagingDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	must(w.t, err)
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func (w *copyWorld) pend() {
	w.t.Helper()
	rec := engine.RecordFile(w.p)
	must(w.t, os.MkdirAll(filepath.Dir(rec), 0o755))
	must(w.t, os.WriteFile(rec, []byte("{}\n"), 0o600))
}

// B3: Execute fails (the skills folder cannot be written) and the staged copy
// does not stay.
func TestACopyThatFailsWhenItRunsLeavesNoStaging(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	cpWrite(t, w.dest, ".agents/skills/other/SKILL.md", "---\nname: other\n---\n")
	must(t, os.Chmod(filepath.Join(w.dest, ".agents/skills"), 0o555))
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(w.dest, ".agents/skills"), 0o755) })
	p, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	if len(w.copyStaged()) == 0 {
		t.Fatal("planning staged nothing")
	}
	if _, err := w.app.ApplyPlan(context.Background(), p.Request, p.PlanID); err == nil {
		t.Skip("the folder could be written (running as root?)")
	}
	if got := w.copyStaged(); len(got) != 0 {
		t.Fatalf("the failed copy left its staging: %v", got)
	}
	if pending, err := w.app.ManagedPending(); err != nil || pending {
		t.Fatalf("pending %v, %v", pending, err)
	}
	if _, err := os.Stat(filepath.Join(w.dest, ".agents/skills/alpha")); err == nil {
		t.Fatal("the failed copy left files")
	}
}

// B3: the staging of a process that died is an orphan, and recover removes all
// of it, not only the one of the current request.
func TestRecoverRemovesTheStagingOfCopiesThatNobodyOwns(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	_, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	cpWrite(t, w.p.StagingDir(), "copy-0123456789abcdef/skill/SKILL.md", "x")
	cpWrite(t, w.p.StagingDir(), "keep-me/x", "x") // not a copy's
	if n := len(w.copyStaged()); n != 3 {
		t.Fatalf("setup: %v", w.copyStaged())
	}
	rec, err := w.app.RecoverOperation(context.Background())
	must(t, err)
	if !rec.Leftovers {
		t.Errorf("recover did not say it removed leftovers: %+v", rec)
	}
	if got := w.copyStaged(); len(got) != 1 || got[0] != "keep-me" {
		t.Fatalf("after recover: %v", got)
	}
}

// B3: while an operation is pending the staging may belong to it: nothing is
// removed, neither by recover's cleanup nor by discarding a plan (M11).
func TestNothingOfTheCopyStagingIsRemovedWhileAnOperationIsPending(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	p, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	staged := w.copyStaged()
	w.pend()
	must(t, p.Discard())
	// The folder of the copy is the plan's own and goes; the levels above it
	// stay, as the empty levels belong to the pending operation too.
	if _, err := os.Stat(w.p.StagingDir()); err != nil {
		t.Fatalf("the staging level was removed while an operation is pending (had %v): %v", staged, err)
	}
	cpWrite(t, w.p.StagingDir(), "copy-aaaaaaaaaaaaaaaa/x", "x")
	_ = os.Remove(engine.RecordFile(w.p))
	w.pend()
	if _, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"}); !errors.Is(err, app.ErrOperationPending) {
		t.Fatalf("PlanCopy = %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.p.StagingDir(), "copy-aaaaaaaaaaaaaaaa/x")); err != nil {
		t.Fatalf("a refused plan removed a staged copy: %v", err)
	}
}

// B4: a pending operation refuses the plan before anything is touched.
func TestAPendingOperationRefusesACopyPlanBeforeTouchingTheStaging(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	first, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	_ = first
	w.pend()
	before := w.hash()
	_, err = w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	if !errors.Is(err, app.ErrOperationPending) {
		t.Fatalf("got %v", err)
	}
	if w.hash() != before {
		t.Fatal("a refused plan changed the state of skillhub")
	}
}

// A new plan starts with no staged copy of an earlier one that nobody applied.
func TestANewCopyPlanClearsTheStagingOfEarlierOnes(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	cpWrite(t, w.p.StagingDir(), "copy-0123456789abcdef/skill/SKILL.md", "x")
	_, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	for _, n := range w.copyStaged() {
		if n == "copy-0123456789abcdef" {
			t.Fatalf("an old staged copy stayed: %v", w.copyStaged())
		}
	}
}

// M14: two projects asking the same thing never share a staging folder.
func TestTwoProjectsWithTheSameRequestStageInDifferentFolders(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	other := filepath.Join(filepath.Dir(w.dest), "dest2")
	must(t, os.MkdirAll(other, 0o755))
	cpWrite(t, other, "README.md", "# 2\n")
	_, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	a := strings.Join(w.copyStaged(), ",")
	_, err = w.build(other).PlanCopy(context.Background(), w.origin, []string{"alpha"})
	must(t, err)
	if b := strings.Join(w.copyStaged(), ","); a == "" || a == b {
		t.Fatalf("same staging folder for two projects: %q and %q", a, b)
	}
}

// B4: the failure of one skill among several says which one.
func TestARefusedSourceNamesTheSkillThatFailed(t *testing.T) {
	w := newCopyWorld(t)
	w.originAlpha()
	// A skill folder with a file the copy rejects: a link out of the origin.
	cpWrite(t, w.origin, ".agents/skills/bad/SKILL.md", "---\nname: bad\n---\n")
	must(t, os.Symlink("/etc/hostname", filepath.Join(w.origin, ".agents/skills/bad/escape")))
	_, err := w.app.PlanCopy(context.Background(), w.origin, []string{"alpha", "bad"})
	if !errors.Is(err, app.ErrCopySource) {
		t.Fatalf("got %v", err)
	}
	var re *app.RefusalError
	if !errors.As(err, &re) || len(re.Related) != 1 || re.Related[0] != "bad" {
		t.Fatalf("the refusal does not name the skill that failed: %#v", err)
	}
}
