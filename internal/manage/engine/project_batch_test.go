package engine_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/projectlock"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

var (
	alphaFiles = map[string]string{"SKILL.md": alphaSkillMD, "references/guide.md": alphaGuide}
	betaFiles  = map[string]string{"SKILL.md": betaSkillMD}
	gammaFiles = map[string]string{"SKILL.md": gammaSkillMD}
)

func (w *batchWorld) lockFile() string { return w.e.p.ProjectLockFile(w.dir) }

func (w *batchWorld) readLock() string {
	b, _ := os.ReadFile(w.lockFile())
	return string(b)
}

func TestBatchAppliesWholeAndMatchesTheNpxFixtures(t *testing.T) {
	for name, layoutA := range map[string]bool{"layout B (npx skills add)": false, "layout A (this repo)": true} {
		t.Run(name, func(t *testing.T) {
			w := newBatchWorld(t)
			a, b := w.alpha(), w.beta()
			if a.hash != alphaHash || b.hash != betaHash {
				t.Fatalf("the staged hashes are %s and %s, not the fixtures'", a.hash, b.hash)
			}
			start := w.state()
			out, err := w.clean().Apply(t.Context(), w.mustPlan(layoutA, true, a, b))
			must(t, err)
			if !out.Committed {
				t.Fatalf("not committed: %+v", out)
			}
			lock2 := lockText([2]string{"alpha", entryRaw("example/demo-skills", commitDemo, "skills/alpha/SKILL.md", alphaHash)},
				[2]string{"beta", entryRaw("example/demo-skills", commitDemo, "skills/beta/SKILL.md", betaHash)})
			want := w.expectedProject(layoutA, lock2, map[string]map[string]string{"alpha": alphaFiles, "beta": betaFiles})
			if d := mapDiffs(want, w.state().project); d != "" {
				t.Fatalf("not the fixture of K0 8.2: %s", d)
			}
			if w.state().global != start.global {
				t.Fatal("the global lock changed")
			}
			if recordExists(t, w.e.p) {
				t.Fatal("the record is still there")
			}
			// A second batch, from another origin (K0 8.3): sorted, the rest untouched.
			g := w.gamma()
			if g.hash != gammaHash {
				t.Fatalf("gamma hash %s", g.hash)
			}
			_, err = w.clean().Apply(t.Context(), w.mustPlan(layoutA, true, g))
			must(t, err)
			lock3 := lockText([2]string{"alpha", entryRaw("example/demo-skills", commitDemo, "skills/alpha/SKILL.md", alphaHash)},
				[2]string{"beta", entryRaw("example/demo-skills", commitDemo, "skills/beta/SKILL.md", betaHash)},
				[2]string{"gamma", entryRaw("example/other-skills", commitOther, "gamma/SKILL.md", gammaHash)})
			want = w.expectedProject(layoutA, lock3, map[string]map[string]string{"alpha": alphaFiles, "beta": betaFiles, "gamma": gammaFiles})
			if d := mapDiffs(want, w.state().project); d != "" {
				t.Fatalf("not the fixture of K0 8.3: %s", d)
			}
		})
	}
}

func TestBatchOfManualSkillsWritesNoLockEntry(t *testing.T) {
	w := newBatchWorld(t)
	_, err := w.clean().Apply(t.Context(), w.mustPlan(false, false, w.alpha()))
	must(t, err)
	if _, err := os.Lstat(w.lockFile()); err == nil {
		t.Fatal("a lock was created for a skill without provenance")
	}
	if _, err := os.Lstat(w.slot(rootClaude, "alpha")); err != nil {
		t.Fatal(err)
	}
}

func TestBatchJournalsOneOperationAndUndoIsListed(t *testing.T) {
	w := newBatchWorld(t)
	out, err := w.clean().Apply(t.Context(), w.mustPlan(false, true, w.alpha(), w.beta()))
	must(t, err)
	j, err := w.e.state.Journal()
	must(t, err)
	if len(j) != 1 || j[0].Action != domain.ActionApplied || j[0].Target != "v2:copy" || j[0].SnapshotID != out.SnapshotID {
		t.Fatalf("journal: %+v", j)
	}
}

// ---------------------------------------------------------------------------
// A crash at each write

// crashMatrixStride is 1 under -tags acceptance, which tries every write.
var crashMatrixStride = 5

func (w *batchWorld) referenceWrites(layoutA bool) []string {
	f := &faultFiles{Files: fsadapter.NewFileOps(w.e.p.Guard())}
	eng := w.engineWith(f)
	p, err := w.batchPlan(eng, layoutA, true, w.alpha(), w.beta())
	must(w.t, err)
	_, err = eng.Apply(w.t.Context(), p)
	must(w.t, err)
	return f.writeLog()
}

func crashPoints(total, stride int) []int {
	var out []int
	for n := range total {
		if stride <= 1 || n%stride == 0 || n >= total-6 {
			out = append(out, n)
		}
	}
	return out
}

func TestBatchCrashAtEveryWrite(t *testing.T) {
	ref := newBatchWorld(t)
	total := len(ref.referenceWrites(false))
	if total < 12 {
		t.Fatalf("only %d writes in a batch of two skills", total)
	}
	for _, mode := range []faultMode{crashBefore, crashAfter} {
		for _, n := range crashPoints(total, crashMatrixStride) {
			t.Run(mode.String()+"/"+itoa(n), func(t *testing.T) {
				w := newBatchWorld(t)
				a, b := w.alpha(), w.beta()
				start := w.state()
				plan := w.mustPlan(false, true, a, b)
				applied := w.expectedProject(false, lockText(
					[2]string{"alpha", entryRaw("example/demo-skills", commitDemo, "skills/alpha/SKILL.md", alphaHash)},
					[2]string{"beta", entryRaw("example/demo-skills", commitDemo, "skills/beta/SKILL.md", betaHash)}),
					map[string]map[string]string{"alpha": alphaFiles, "beta": betaFiles})
				f := &faultFiles{Files: fsadapter.NewFileOps(w.e.p.Guard())}
				f.arm(n, mode)
				_, err := w.engineWith(f).Apply(t.Context(), plan)
				if err == nil {
					t.Fatalf("a crash at write %d did not stop the apply", n)
				}
				res, err := w.clean().Recover(t.Context())
				must(t, err)
				got := w.state()
				switch {
				case res.Committed:
					if d := mapDiffs(applied, got.project); d != "" {
						t.Fatalf("committed (%+v) but not applied: %s", res, d)
					}
				case !res.Found:
					// Nothing was recorded yet, or the close had finished.
					if d := mapDiffs(applied, got.project); d != "" {
						w.sameAs("no record", start)
					}
				case !res.RolledBack:
					t.Fatalf("recover did neither: %+v", res)
				default:
					w.sameAs("after recover", start)
				}
				if got.global != start.global {
					t.Fatal("the global lock changed")
				}
				if recordExists(t, w.e.p) {
					t.Fatal("the record is still there")
				}
				// Recovering again is harmless.
				if res2, err := w.clean().Recover(t.Context()); err != nil || res2.Found {
					t.Fatalf("second recover: %+v, %v", res2, err)
				}
			})
		}
	}
}

func itoa(n int) string { return fmt.Sprintf("%03d", n) }

func TestBatchCrashInsideRecover(t *testing.T) {
	ref := newBatchWorld(t)
	log := ref.referenceWrites(false)
	lockAt := slices.IndexFunc(log, func(l string) bool { return strings.HasPrefix(l, "ProjectLockAdd") })
	if lockAt < 0 {
		t.Fatal("no lock write in the reference run")
	}
	for m := 0; m < 40; m += crashMatrixStride {
		t.Run(itoa(m), func(t *testing.T) {
			w := newBatchWorld(t)
			start := w.state()
			plan := w.mustPlan(false, true, w.alpha(), w.beta())
			f := &faultFiles{Files: fsadapter.NewFileOps(w.e.p.Guard())}
			f.arm(lockAt, crashAfter) // everything done, then the process dies before the journal
			if _, err := w.engineWith(f).Apply(t.Context(), plan); err == nil {
				t.Fatal("no crash")
			}
			f2 := &faultFiles{Files: fsadapter.NewFileOps(w.e.p.Guard())}
			f2.arm(m, crashBefore)
			_, rerr := w.engineWith(f2).Recover(t.Context())
			res, err := w.clean().Recover(t.Context())
			if rerr == nil && !res.Found {
				// The first recovery finished by itself.
				w.sameAs("recover", start)
				return
			}
			must(t, err)
			w.sameAs("after the second recover", start)
		})
	}
}

func TestBatchCrashInsideTheMutexWindowLeavesAStaleMutexThatIsBroken(t *testing.T) {
	w := newBatchWorld(t)
	start := w.state()
	plan := w.mustPlan(false, true, w.alpha())
	f := &faultFiles{Files: fsadapter.NewFileOps(w.e.p.Guard())}
	real := fsadapter.NewFileOps(w.e.p.Guard())
	w.plock = projectlock.New(w.e.p, w.dir, &faultOps{FileOps: real, f: f}, real)
	// Find the write of the lock itself: the one after the engine's call.
	log := w.referenceWritesWith(f)
	at := slices.IndexFunc(log, func(l string) bool {
		return strings.HasPrefix(l, "WriteFileAtomic ") && strings.HasSuffix(l, "skills-lock.json")
	})
	if at < 0 {
		t.Fatalf("no lock write in %v", log)
	}
	// Undo that reference run.
	_, err := w.clean().Recover(t.Context())
	must(t, err)
	w2 := newBatchWorld(t)
	f2 := &faultFiles{Files: fsadapter.NewFileOps(w2.e.p.Guard())}
	real2 := fsadapter.NewFileOps(w2.e.p.Guard())
	w2.plock = projectlock.New(w2.e.p, w2.dir, &faultOps{FileOps: real2, f: f2}, real2)
	start = w2.state()
	plan = w2.mustPlan(false, true, w2.alpha())
	f2.arm(at, crashBefore)
	if _, err := w2.engineWith(f2).Apply(t.Context(), plan); err == nil {
		t.Fatal("no crash")
	}
	mutex := w2.e.p.ProjectLockMutexFile(w2.dir)
	if _, err := os.Lstat(mutex); err != nil {
		t.Fatalf("the crash left no mutex: %v", err)
	}
	w2.plock = projectlock.New(w2.e.p, w2.dir, real2, real2)
	res, err := w2.clean().Recover(t.Context())
	must(t, err)
	if !res.RolledBack {
		t.Fatalf("recover: %+v", res)
	}
	got := w2.state()
	delete(got.project, "skills-lock.json.lock")
	if d := mapDiffs(sansEmptyRoots(start.project), sansEmptyRoots(got.project)); d != "" {
		t.Fatal(d)
	}
	// Time passes: a mutex that old is broken, and the same copy applies.
	old := time.Now().Add(-time.Minute)
	must(t, os.Chtimes(mutex, old, old))
	_, err = w2.clean().Apply(t.Context(), w2.mustPlan(false, true, w2.alpha()))
	must(t, err)
	if _, err := os.Lstat(mutex); err == nil {
		t.Fatal("the mutex is still there")
	}
}

type faultOps struct {
	*fsadapter.FileOps
	f *faultFiles
}

func (o *faultOps) WriteFileAtomic(p string, d []byte, perm os.FileMode) error {
	return o.f.write("WriteFileAtomic", p, func() error { return o.FileOps.WriteFileAtomic(p, d, perm) })
}
func (o *faultOps) RemoveTree(p string) error {
	return o.f.write("RemoveTree", p, func() error { return o.FileOps.RemoveTree(p) })
}
func (o *faultOps) Rename(a, b string) error {
	return o.f.write("Rename", a, func() error { return o.FileOps.Rename(a, b) })
}

func (w *batchWorld) referenceWritesWith(f *faultFiles) []string {
	eng := w.engineWith(f)
	p, err := w.batchPlan(eng, false, true, w.alpha())
	must(w.t, err)
	_, err = eng.Apply(w.t.Context(), p)
	must(w.t, err)
	return f.writeLog()
}

// ---------------------------------------------------------------------------
// Undo

func (w *batchWorld) applied(layoutA bool) engine.Outcome {
	w.t.Helper()
	out, err := w.clean().Apply(w.t.Context(), w.mustPlan(layoutA, true, w.alpha(), w.beta()))
	must(w.t, err)
	return out
}

func stepsOf(p engine.Plan, kind engine.StepKind) []engine.Step {
	var out []engine.Step
	for _, s := range p.Steps {
		if s.Kind == kind {
			out = append(out, s)
		}
	}
	return out
}

func TestUndoOfABatchRemovesOnlyWhatWasCopied(t *testing.T) {
	for _, layoutA := range []bool{false, true} {
		w := newBatchWorld(t)
		start := w.state()
		must(t, os.WriteFile(filepath.Join(w.dir, "notes.txt"), []byte("mine\n"), 0o644))
		start = w.state()
		out := w.applied(layoutA)
		eng := w.clean()
		plan, err := eng.UndoPlan(out.SnapshotID)
		must(t, err)
		if plan.Batch == nil || len(plan.Batch.Kept) != 0 || plan.Undoes != out.SnapshotID {
			t.Fatalf("plan: %+v", plan.Meta)
		}
		if len(stepsOf(plan, engine.StepRemoveTree)) != 2 || len(stepsOf(plan, engine.StepUnlink)) != 2 || len(stepsOf(plan, engine.StepProjectLockRemove)) != 1 {
			t.Fatalf("steps: %+v", plan.Steps)
		}
		_, err = eng.Apply(t.Context(), plan)
		must(t, err)
		w.sameAs("after undo", start)
		if _, err := os.Lstat(w.lockFile()); err == nil {
			t.Fatal("the lock this batch created is still there")
		}
	}
}

func TestUndoOfABatchKeepsACopyModifiedAfterwards(t *testing.T) {
	w := newBatchWorld(t)
	out := w.applied(false)
	edited := w.slot(rootAgents, "alpha") + "/SKILL.md"
	must(t, os.WriteFile(edited, []byte("my own edits\n"), 0o644))
	eng := w.clean()
	plan, err := eng.UndoPlan(out.SnapshotID)
	must(t, err)
	if len(plan.Batch.Kept) != 1 || plan.Batch.Kept[0].Folder != "alpha" || plan.Batch.Kept[0].Reason == "" {
		t.Fatalf("kept: %+v", plan.Batch.Kept)
	}
	for _, s := range plan.Steps {
		if strings.Contains(s.Path, "alpha") {
			t.Fatalf("the plan touches the modified copy: %+v", s)
		}
	}
	_, err = eng.Apply(t.Context(), plan)
	must(t, err)
	if b, _ := os.ReadFile(edited); string(b) != "my own edits\n" {
		t.Fatalf("the edit was lost: %q", b)
	}
	if _, err := os.Readlink(w.slot(rootClaude, "alpha")); err != nil {
		t.Fatal("the link of the kept skill went")
	}
	for _, gone := range []string{w.slot(rootAgents, "beta"), w.slot(rootClaude, "beta")} {
		if _, err := os.Lstat(gone); err == nil {
			t.Fatalf("%s is still there", gone)
		}
	}
	want := lockText([2]string{"alpha", entryRaw("example/demo-skills", commitDemo, "skills/alpha/SKILL.md", alphaHash)})
	if w.readLock() != want {
		t.Fatalf("lock:\n%s", w.readLock())
	}
}

func TestUndoOfABatchKeepsASkillWhoseLinkChanged(t *testing.T) {
	w := newBatchWorld(t)
	out := w.applied(false)
	link := w.slot(rootClaude, "beta")
	must(t, os.Remove(link))
	must(t, os.Symlink("../../elsewhere", link))
	plan, err := w.clean().UndoPlan(out.SnapshotID)
	must(t, err)
	if len(plan.Batch.Kept) != 1 || plan.Batch.Kept[0].Folder != "beta" {
		t.Fatalf("kept: %+v", plan.Batch.Kept)
	}
	_, err = w.clean().Apply(t.Context(), plan)
	must(t, err)
	if got, _ := os.Readlink(link); got != "../../elsewhere" {
		t.Fatalf("the link was touched: %q", got)
	}
	if _, err := os.Lstat(w.slot(rootAgents, "beta")); err != nil {
		t.Fatal("the folder of a kept skill went")
	}
}

func TestUndoOfABatchLeavesAChangedLockEntryAndSaysSo(t *testing.T) {
	w := newBatchWorld(t)
	out := w.applied(false)
	l, err := w.plock.Read()
	must(t, err)
	changed := strings.Replace(w.readLock(), "skills/beta/SKILL.md", "skills/beta/OTHER.md", 1)
	must(t, os.WriteFile(w.lockFile(), []byte(changed), 0o644))
	_ = l
	plan, err := w.clean().UndoPlan(out.SnapshotID)
	must(t, err)
	if len(plan.Batch.Notes) == 0 || !strings.Contains(strings.Join(plan.Batch.Notes, " "), "beta") {
		t.Fatalf("notes: %+v", plan.Batch.Notes)
	}
	_, err = w.clean().Apply(t.Context(), plan)
	must(t, err)
	if !strings.Contains(w.readLock(), "OTHER.md") || strings.Contains(w.readLock(), "\"alpha\"") {
		t.Fatalf("lock:\n%s", w.readLock())
	}
	if _, err := os.Lstat(w.slot(rootAgents, "beta")); err == nil {
		t.Fatal("the folder of beta is still there")
	}
}

func TestUndoOfABatchWithNothingLeftToRemove(t *testing.T) {
	w := newBatchWorld(t)
	out := w.applied(false)
	for _, n := range []string{"alpha", "beta"} {
		must(t, os.WriteFile(w.slot(rootAgents, n)+"/extra.md", []byte("x"), 0o644))
	}
	before := w.state()
	_, err := w.clean().UndoPlan(out.SnapshotID)
	if !errors.Is(err, engine.ErrNothingToUndo) {
		t.Fatalf("want ErrNothingToUndo, got %v", err)
	}
	if !strings.Contains(err.Error(), "alpha") || !strings.Contains(err.Error(), "beta") {
		t.Fatalf("the error does not say what was kept: %v", err)
	}
	w.sameAs("after a refused undo", before)
}

// ---------------------------------------------------------------------------
// Never overwrite

func TestBatchNeverOverwritesWhatIsThere(t *testing.T) {
	plant := map[string]func(w *batchWorld){
		"folder": func(w *batchWorld) {
			must(t, os.MkdirAll(w.slot(rootAgents, "alpha"), 0o755))
			must(t, os.WriteFile(w.slot(rootAgents, "alpha")+"/SKILL.md", []byte("mine"), 0o644))
		},
		"file": func(w *batchWorld) {
			must(t, os.MkdirAll(filepath.Dir(w.slot(rootAgents, "alpha")), 0o755))
			must(t, os.WriteFile(w.slot(rootAgents, "alpha"), []byte("x"), 0o644))
		},
		"broken link": func(w *batchWorld) {
			must(t, os.MkdirAll(filepath.Dir(w.slot(rootAgents, "alpha")), 0o755))
			must(t, os.Symlink("nowhere", w.slot(rootAgents, "alpha")))
		},
		"link slot": func(w *batchWorld) {
			must(t, os.MkdirAll(w.slot(rootClaude, "alpha"), 0o755))
			must(t, os.WriteFile(w.slot(rootClaude, "alpha")+"/SKILL.md", []byte("mine"), 0o644))
		},
		"lock entry": func(w *batchWorld) {
			must(t, os.WriteFile(w.lockFile(), []byte(lockText([2]string{"alpha", entryRaw("a/b", commitDemo, "x/SKILL.md", alphaHash)})), 0o644))
		},
	}
	for name, mk := range plant {
		t.Run("at plan time/"+name, func(t *testing.T) {
			w := newBatchWorld(t)
			a := w.alpha()
			mk(w)
			before := w.state()
			if _, err := w.batchPlan(w.clean(), false, true, a); !errors.Is(err, engine.ErrPrecondition) {
				t.Fatalf("want ErrPrecondition, got %v", err)
			}
			w.sameAs("after a refused plan", before)
		})
		t.Run("at apply time/"+name, func(t *testing.T) {
			w := newBatchWorld(t)
			a := w.alpha()
			plan := w.mustPlan(false, true, a)
			mk(w)
			before := w.state()
			if _, err := w.clean().Apply(t.Context(), plan); !errors.Is(err, engine.ErrPrecondition) && !errors.Is(err, engine.ErrPlanChanged) {
				t.Fatalf("want ErrPrecondition or ErrPlanChanged, got %v", err)
			}
			w.sameAs("after a refused apply", before)
		})
	}
}

func TestBatchStopsWhenSomebodyTakesASlotMidWay(t *testing.T) {
	w := newBatchWorld(t)
	plan := w.mustPlan(false, true, w.alpha(), w.beta())
	f := &faultFiles{Files: fsadapter.NewFileOps(w.e.p.Guard())}
	intruder := w.slot(rootAgents, "beta")
	f.afterWrite = func(_ int, line string) {
		if strings.HasPrefix(line, "RestoreSkillFromStaging") && strings.HasSuffix(line, "alpha") {
			must(t, os.MkdirAll(intruder, 0o755))
			must(t, os.WriteFile(intruder+"/SKILL.md", []byte("theirs"), 0o644))
		}
	}
	_, err := w.engineWith(f).Apply(t.Context(), plan)
	if !errors.Is(err, engine.ErrForeignState) {
		t.Fatalf("want ErrForeignState, got %v", err)
	}
	if b, _ := os.ReadFile(intruder + "/SKILL.md"); string(b) != "theirs" {
		t.Fatalf("the intruder's folder was touched: %q", b)
	}
}

// ---------------------------------------------------------------------------
// The lock revision

func TestBatchIsRejectedWhenTheLockChangedAfterThePlan(t *testing.T) {
	w := newBatchWorld(t)
	plan := w.mustPlan(false, true, w.alpha())
	other := lockText([2]string{"zeta", entryRaw("a/b", commitDemo, "zeta/SKILL.md", gammaHash)})
	must(t, os.WriteFile(w.lockFile(), []byte(other), 0o644))
	before := w.state()
	if _, err := w.clean().Apply(t.Context(), plan); !errors.Is(err, engine.ErrPlanChanged) {
		t.Fatalf("want ErrPlanChanged, got %v", err)
	}
	w.sameAs("after the refusal", before)
	if w.readLock() != other {
		t.Fatal("the other process's lock was touched")
	}
}

func TestBatchIsRolledBackWhenTheLockChangesUnderTheMutex(t *testing.T) {
	w := newBatchWorld(t)
	start := w.state()
	plan := w.mustPlan(false, true, w.alpha(), w.beta())
	other := lockText([2]string{"zeta", entryRaw("a/b", commitDemo, "zeta/SKILL.md", gammaHash)})
	w.beforeLockAdd = func() { must(t, os.WriteFile(w.lockFile(), []byte(other), 0o644)) }
	f := &faultFiles{Files: fsadapter.NewFileOps(w.e.p.Guard())}
	_, err := w.engineWith(f).Apply(t.Context(), plan)
	if !errors.Is(err, ports.ErrLockMoved) {
		t.Fatalf("want ErrLockMoved, got %v", err)
	}
	got := w.state()
	delete(got.project, "skills-lock.json")
	delete(start.project, "skills-lock.json")
	if d := mapDiffs(sansEmptyRoots(start.project), sansEmptyRoots(got.project)); d != "" {
		t.Fatalf("not rolled back: %s", d)
	}
	if w.readLock() != other {
		t.Fatal("the other process's lock was touched")
	}
	if recordExists(t, w.e.p) {
		t.Fatal("the record is still there")
	}
}

func TestBatchRefusesALockOfAnotherVersion(t *testing.T) {
	for _, v := range []string{"1", "3"} {
		w := newBatchWorld(t)
		body := "{\n  \"version\": " + v + ",\n  \"skills\": {}\n}\n"
		must(t, os.WriteFile(w.lockFile(), []byte(body), 0o644))
		a := w.alpha()
		if _, err := w.batchPlan(w.clean(), false, true, a); !errors.Is(err, ports.ErrUnsupportedLockVersion) {
			t.Fatalf("version %s: want ErrUnsupportedLockVersion, got %v", v, err)
		}
		if w.readLock() != body {
			t.Fatalf("version %s: the lock was written", v)
		}
	}
}

func TestBatchRefusesAnEntryWithARef(t *testing.T) {
	w := newBatchWorld(t)
	a := w.alpha()
	b := w.clean().NewBuilder(engine.Meta{Action: "copy", Batch: &engine.ProjectBatch{ProjectDir: w.dir}})
	raw := "{\n  \"source\": \"a/b\",\n  \"ref\": \"main\",\n  \"sourceType\": \"github\",\n  \"computedHash\": \"" + a.hash + "\"\n}"
	if err := b.ProjectLockAdd([]domain.RawEntry{{Name: "alpha", Raw: []byte(raw)}}); !errors.Is(err, ports.ErrRefNotAllowed) {
		t.Fatalf("want ErrRefNotAllowed, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// An absence that was not checked

func TestBatchIsRefusedOverAFolderThatCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	setup := func(t *testing.T) (*batchWorld, string) {
		w := newBatchWorld(t)
		root := filepath.Join(w.dir, ".agents", "skills")
		must(t, os.MkdirAll(filepath.Join(root, "zeta"), 0o755))
		must(t, os.WriteFile(filepath.Join(root, "zeta", "SKILL.md"), []byte("z"), 0o644))
		return w, root
	}
	t.Run("at plan time", func(t *testing.T) {
		w, root := setup(t)
		a := w.alpha()
		must(t, os.Chmod(root, 0))
		t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
		if _, err := w.batchPlan(w.clean(), false, true, a); !errors.Is(err, ports.ErrScanIncomplete) {
			t.Fatalf("want ErrScanIncomplete, got %v", err)
		}
	})
	t.Run("at apply time", func(t *testing.T) {
		w, root := setup(t)
		plan := w.mustPlan(false, true, w.alpha())
		must(t, os.Chmod(root, 0))
		t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
		if _, err := w.clean().Apply(t.Context(), plan); !errors.Is(err, ports.ErrScanIncomplete) {
			t.Fatalf("want ErrScanIncomplete, got %v", err)
		}
		must(t, os.Chmod(root, 0o755))
		if _, err := os.Lstat(w.slot(rootClaude, "alpha")); err == nil {
			t.Fatal("something was written over a folder that could not be read")
		}
		if recordExists(t, w.e.p) {
			t.Fatal("a record was left")
		}
	})
}

// ---------------------------------------------------------------------------
// The plan is bound to its project and to its grammar

func TestBatchBelongsToItsProject(t *testing.T) {
	w := newBatchWorld(t)
	plan := w.mustPlan(false, true, w.alpha())
	other := filepath.Join(filepath.Dir(w.dir), "other")
	must(t, os.MkdirAll(other, 0o755))
	f := &faultFiles{Files: fsadapter.NewFileOps(w.e.p.Guard())}
	_, err := w.engineFor(f, other).Apply(t.Context(), plan)
	var wrong *engine.WrongProjectError
	if !errors.As(err, &wrong) || wrong.OpProjectDir != w.dir {
		t.Fatalf("want WrongProjectError, got %v", err)
	}
	if recordExists(t, w.e.p) {
		t.Fatal("a record was left")
	}
}

func TestBatchPlansRefuseWhatTheyMayNotDo(t *testing.T) {
	w := newBatchWorld(t)
	dir := w.dir
	park := engine.Step{Kind: engine.StepLockPark, Name: "x",
		Pre:  []engine.Image{{Entry: "x", State: engine.StateEntry, Raw: []byte("{}")}},
		Post: []engine.Image{{Entry: "x", State: engine.StateAbsent}}}
	a := w.alpha()
	publish := engine.Step{Kind: engine.StepPublishTree, Path: w.slot(rootAgents, "alpha"), Src: a.dir,
		Pre:  []engine.Image{{Path: w.slot(rootAgents, "alpha"), State: engine.StateAbsent}},
		Post: []engine.Image{{Path: w.slot(rootAgents, "alpha"), State: engine.StateTree, TreeSHA: a.tree}}}
	cases := map[string]engine.Plan{
		"global lock step":        {Meta: engine.Meta{Action: "copy", Batch: &engine.ProjectBatch{ProjectDir: dir}}, TouchesLock: true, Steps: []engine.Step{park}},
		"both scopes":             {Meta: engine.Meta{Action: "copy", Batch: &engine.ProjectBatch{ProjectDir: dir}, Project: &engine.ProjectScope{ProjectDir: dir, Root: engine.ProjectRootAgents, SkillName: "alpha"}}, Steps: []engine.Step{publish}},
		"publish without a batch": {Meta: engine.Meta{Action: "copy"}, Steps: []engine.Step{publish}},
		"no steps":                {Meta: engine.Meta{Action: "copy", Batch: &engine.ProjectBatch{ProjectDir: dir}}, Steps: []engine.Step{}},
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			id, err := p.ComputeID()
			must(t, err)
			p.ID = id
			if err := w.clean().Check(p); !errors.Is(err, engine.ErrInvalidStep) {
				t.Fatalf("want ErrInvalidStep, got %v", err)
			}
		})
	}
}

func TestBatchRefusesAStagedFolderThatChanged(t *testing.T) {
	w := newBatchWorld(t)
	a := w.alpha()
	plan := w.mustPlan(false, true, a)
	must(t, os.WriteFile(filepath.Join(a.dir, "SKILL.md"), []byte("swapped\n"), 0o644))
	before := w.state()
	if _, err := w.clean().Apply(t.Context(), plan); !errors.Is(err, engine.ErrSnapshotMismatch) && !errors.Is(err, engine.ErrPlanChanged) {
		t.Fatalf("want a refusal over the changed copy, got %v", err)
	}
	w.sameAs("after the refusal", before)
}

func TestBatchOnlyPublishesFromTheStagingDirectory(t *testing.T) {
	w := newBatchWorld(t)
	a := w.alpha()
	outside := filepath.Join(t.TempDir(), "alpha")
	must(t, os.MkdirAll(filepath.Dir(outside), 0o755))
	if out, err := os.ReadDir(a.dir); err != nil || len(out) == 0 {
		t.Fatal("no staged folder")
	}
	_, err := w.src.StageSkill(a.dir, outside)
	must(t, err)
	b := w.clean().NewBuilder(engine.Meta{Action: "copy", Batch: &engine.ProjectBatch{ProjectDir: w.dir}})
	_ = b.PublishTree(w.slot(rootAgents, "alpha"), outside, a.tree)
	if _, err := b.Build(); !errors.Is(err, engine.ErrInvalidStep) {
		t.Fatalf("want ErrInvalidStep for a source outside the staging directory, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// A lock that is a link

func TestBatchIsRefusedWhenTheProjectLockIsABrokenLink(t *testing.T) {
	const target = "../shared/skills-lock.json"
	t.Run("at plan time", func(t *testing.T) {
		w := newBatchWorld(t)
		a := w.alpha()
		must(t, os.Symlink(target, w.lockFile()))
		before := w.state()
		if _, err := w.batchPlan(w.clean(), false, true, a); !errors.Is(err, projectlock.ErrUnsafeLock) {
			t.Fatalf("want ErrUnsafeLock, got %v", err)
		}
		w.sameAs("after a refused plan", before)
		if got, _ := os.Readlink(w.lockFile()); got != target {
			t.Fatalf("the link changed: %q", got)
		}
	})
	t.Run("at apply time", func(t *testing.T) {
		w := newBatchWorld(t)
		plan := w.mustPlan(false, true, w.alpha(), w.beta())
		must(t, os.Symlink(target, w.lockFile()))
		before := w.state()
		if _, err := w.clean().Apply(t.Context(), plan); !errors.Is(err, projectlock.ErrUnsafeLock) {
			t.Fatalf("want ErrUnsafeLock, got %v", err)
		}
		w.sameAs("after a refused apply", before)
		if got, err := os.Readlink(w.lockFile()); err != nil || got != target {
			t.Fatalf("the link changed: %q, %v", got, err)
		}
		if recordExists(t, w.e.p) {
			t.Fatal("a record was left")
		}
	})
	t.Run("between the checks and the lock step", func(t *testing.T) {
		w := newBatchWorld(t)
		start := w.state()
		plan := w.mustPlan(false, true, w.alpha())
		w.beforeLockAdd = func() { must(t, os.Symlink(target, w.lockFile())) }
		if _, err := w.clean().Apply(t.Context(), plan); !errors.Is(err, projectlock.ErrUnsafeLock) {
			t.Fatalf("want ErrUnsafeLock, got %v", err)
		}
		// The rollback cannot read the lock, so it stops: nothing is deleted
		// and the record stays for a later recover.
		for _, p := range []string{w.slot(rootAgents, "alpha") + "/SKILL.md", w.slot(rootClaude, "alpha")} {
			if _, err := os.Lstat(p); err != nil {
				t.Fatalf("%s was deleted by a rollback that could not read the lock: %v", p, err)
			}
		}
		if got, err := os.Readlink(w.lockFile()); err != nil || got != target {
			t.Fatalf("the link changed: %q, %v", got, err)
		}
		if !recordExists(t, w.e.p) {
			t.Fatal("the record was dropped")
		}
		w.beforeLockAdd = nil
		must(t, os.Remove(w.lockFile()))
		res, err := w.clean().Recover(t.Context())
		must(t, err)
		if !res.RolledBack {
			t.Fatalf("recover: %+v", res)
		}
		w.sameAs("after recover", start)
		if recordExists(t, w.e.p) {
			t.Fatal("the record is still there")
		}
	})
}

// Only the folder of the links cannot be read: the copy roots pass the device
// check, so it is the observation of the absence that has to refuse.
func TestBatchIsRefusedAtApplyWhenOnlyTheLinkRootCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	w := newBatchWorld(t)
	root := filepath.Join(w.dir, ".claude", "skills")
	must(t, os.MkdirAll(filepath.Join(root, "zeta"), 0o755))
	must(t, os.WriteFile(filepath.Join(root, "zeta", "SKILL.md"), []byte("z"), 0o644))
	plan := w.mustPlan(false, true, w.alpha())
	must(t, os.Chmod(root, 0))
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	if _, err := w.clean().Apply(t.Context(), plan); !errors.Is(err, ports.ErrScanIncomplete) {
		t.Fatalf("want ErrScanIncomplete, got %v", err)
	}
	must(t, os.Chmod(root, 0o755))
	if _, err := os.Lstat(w.slot(rootAgents, "alpha")); err == nil {
		t.Fatal("a folder was copied although the links could not be checked")
	}
	if _, err := os.Lstat(w.lockFile()); err == nil {
		t.Fatal("the lock was written")
	}
	if recordExists(t, w.e.p) {
		t.Fatal("a record was left")
	}
}

// A lock that cannot be read during a rollback stops it: the copies are not
// deleted behind entries that stay in the lock (R6, all or nothing).
func TestRecoverStopsWhenTheLockCannotBeReadAndDoesNothing(t *testing.T) {
	ref := newBatchWorld(t)
	lockAt := slices.IndexFunc(ref.referenceWrites(false), func(l string) bool { return strings.HasPrefix(l, "ProjectLockAdd") })
	if lockAt < 0 {
		t.Fatal("no lock write in the reference run")
	}
	spoil := map[string]struct {
		do      func(w *batchWorld, good string)
		restore func(w *batchWorld, good string)
	}{
		"merge markers": {
			do: func(w *batchWorld, good string) {
				must(t, os.WriteFile(w.lockFile(), []byte("<<<<<<< ours\n"+good+"=======\n"+good+">>>>>>> theirs\n"), 0o644))
			},
			restore: func(w *batchWorld, good string) { must(t, os.WriteFile(w.lockFile(), []byte(good), 0o644)) },
		},
		"chmod 000": {
			do: func(w *batchWorld, _ string) {
				if os.Geteuid() == 0 {
					t.Skip("root reads everything")
				}
				must(t, os.Chmod(w.lockFile(), 0))
			},
			restore: func(w *batchWorld, _ string) { must(t, os.Chmod(w.lockFile(), 0o644)) },
		},
		"version 3": {
			do: func(w *batchWorld, good string) {
				must(t, os.WriteFile(w.lockFile(), []byte(strings.Replace(good, "\"version\": 2", "\"version\": 3", 1)), 0o644))
			},
			restore: func(w *batchWorld, good string) { must(t, os.WriteFile(w.lockFile(), []byte(good), 0o644)) },
		},
	}
	for name, sp := range spoil {
		t.Run(name, func(t *testing.T) {
			w := newBatchWorld(t)
			start := w.state()
			plan := w.mustPlan(false, true, w.alpha(), w.beta())
			f := &faultFiles{Files: fsadapter.NewFileOps(w.e.p.Guard())}
			f.arm(lockAt, crashAfter) // the lock is written, the journal is not
			if _, err := w.engineWith(f).Apply(t.Context(), plan); err == nil {
				t.Fatal("no crash")
			}
			good := w.readLock()
			sp.do(w, good)
			t.Cleanup(func() { _ = os.Chmod(w.lockFile(), 0o644) })
			before := w.stateReadable()
			res, err := w.clean().Recover(t.Context())
			if err == nil || res.RolledBack {
				t.Fatalf("recover over an unreadable lock: %+v, %v", res, err)
			}
			if d := mapDiffs(before.project, w.stateReadable().project); d != "" {
				t.Fatalf("the failed recover changed the project: %s", d)
			}
			if !recordExists(t, w.e.p) {
				t.Fatal("the record was dropped")
			}
			// A second recover refuses too, while the lock stays unreadable.
			if res, err := w.clean().Recover(t.Context()); err == nil || res.RolledBack {
				t.Fatalf("second recover: %+v, %v", res, err)
			}
			sp.restore(w, good)
			res, err = w.clean().Recover(t.Context())
			must(t, err)
			if !res.RolledBack {
				t.Fatalf("recover after restoring the lock: %+v", res)
			}
			w.sameAs("after recover", start)
			if recordExists(t, w.e.p) {
				t.Fatal("the record is still there")
			}
		})
	}
}

// stateReadable is state() with the lock readable for the walk, whatever its
// mode, and the mode put back afterwards.
func (w *batchWorld) stateReadable() worldState {
	w.t.Helper()
	if info, err := os.Lstat(w.lockFile()); err == nil && info.Mode().IsRegular() && info.Mode().Perm() == 0 {
		must(w.t, os.Chmod(w.lockFile(), 0o644))
		defer func() { must(w.t, os.Chmod(w.lockFile(), 0)) }()
	}
	return w.state()
}
