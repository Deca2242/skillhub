package engine_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

// These tests cover the store, ~/.agents/.skillhub and the parking zone kept
// behind a link of the user (S18 of odd/tasks/pre-release-fixes.md). The
// matrices of execute_test.go cover the failures and the crashes.

// retarget points the link at rel to a new folder, which holds one file, and
// returns that folder.
func retarget(t *testing.T, e *env, rel string) string {
	t.Helper()
	e.home.WriteFile("another/mine.txt", "not skillhub's\n")
	path := e.home.Path(rel)
	must(t, os.Remove(path))
	must(t, os.Symlink(e.home.Path("another"), path))
	return e.home.Path("another")
}

// disableAlphaPlan unlinks, parks alpha and removes beta: it uses the store,
// the parking zone and the trash.
func disableAlphaPlan(t *testing.T, e *env, fp fixturePaths) engine.Plan {
	t.Helper()
	return disablePlan(t, e.engine(), fp)
}

// TestALinkThatChangesIsNeverWrittenThrough: an own folder's link leads
// elsewhere, or the folder became a link, between an operation and its
// rollback, its recover or its undo. Nothing is written where it leads now,
// the record of an interrupted operation stays, and putting the folder back
// as it was lets the operation finish.
func TestALinkThatChangesIsNeverWrittenThrough(t *testing.T) {
	for _, rel := range ownFolders {
		for _, wasLink := range []bool{true, false} {
			// swap changes the folder and returns how to put it back.
			swap := func(t *testing.T, e *env) (string, func()) {
				path, aside := e.home.Path(rel), e.home.Path("aside")
				if wasLink {
					target, err := os.Readlink(path)
					must(t, err)
					return retarget(t, e, rel), func() {
						must(t, os.Remove(path))
						must(t, os.Symlink(target, path))
					}
				}
				must(t, os.Rename(path, aside))
				e.home.WriteFile("another/mine.txt", "not skillhub's\n")
				must(t, os.Symlink(e.home.Path("another"), path))
				return e.home.Path("another"), func() {
					must(t, os.Remove(path))
					must(t, os.Rename(aside, path))
				}
			}
			start := func(t *testing.T) (*env, fixturePaths) {
				e, fp := newEnv(t)
				if wasLink {
					linkFolders(rel)(t, e)
				}
				return e, fp
			}
			name := rel + map[bool]string{true: " was another link", false: " was a folder"}[wasLink]

			for _, crashAt := range []string{"Park ", "AppendJournal "} {
				t.Run(name+", recover after "+strings.TrimSpace(crashAt), func(t *testing.T) {
					e, fp := start(t)
					before := observeWorld(t, e)
					plan := disableAlphaPlan(t, e, fp)
					e.files.afterWrite = func(_ int, line string) {
						if strings.HasPrefix(line, crashAt) {
							e.files.afterWrite = nil
							e.files.arm(0, crashBefore) // arm restarts the count
						}
					}
					if _, err := e.engine().Apply(t.Context(), plan); !errors.Is(err, errInjected) {
						t.Fatalf("Apply() = %v, want the injected crash", err)
					}
					another, back := swap(t, e)
					there, claude := tree(t, another), tree(t, e.home.Path(".claude"))

					if _, err := e.clean().Recover(t.Context()); !errors.Is(err, engine.ErrForeignState) {
						t.Errorf("Recover() = %v, want ErrForeignState", err)
					}
					if d := diffKeys(there, tree(t, another)); len(d) != 0 {
						t.Errorf("the recover wrote where the link leads now: %q", d)
					}
					if d := diffKeys(claude, tree(t, e.home.Path(".claude"))); len(d) != 0 {
						t.Errorf("the recover changed ~/.claude before refusing: %q", d)
					}
					if !recordExists(t, e.p) {
						t.Fatal("the record is gone")
					}
					if got := pendingRecord(t, e).Diagnostic; !strings.Contains(got, e.home.Path(rel)+" is a link to") {
						t.Errorf("diagnostic = %q, want the link that changed", got)
					}

					back()
					res, err := e.clean().Recover(t.Context())
					must(t, err)
					if recordExists(t, e.p) {
						t.Error("the record is left")
					}
					if crashAt == "Park " {
						if !res.RolledBack {
							t.Errorf("Recover() = %+v, want a rollback", res)
						}
						assertWorld(t, "recover with the folder back", observeWorld(t, e), before)
					} else if !res.Committed {
						t.Errorf("Recover() = %+v, want a committed operation", res)
					}
				})
			}

			t.Run(name+", changed in the middle of an operation", func(t *testing.T) {
				e, fp := start(t)
				before := observeWorld(t, e)
				plan := disableAlphaPlan(t, e, fp)
				var another string
				var back func()
				e.files.afterWrite = func(_ int, line string) {
					if strings.HasPrefix(line, "RenameNoReplace "+fp.alpha) {
						e.files.afterWrite = nil
						another, back = swap(t, e)
					}
				}
				if _, err := e.engine().Apply(t.Context(), plan); !errors.Is(err, engine.ErrForeignState) {
					t.Errorf("Apply() = %v, want ErrForeignState", err)
				}
				if got := tree(t, another); len(got) != 2 {
					t.Errorf("the operation wrote where the link leads now: %v", got)
				}
				if !recordExists(t, e.p) {
					t.Fatal("no record is left to recover")
				}
				back()
				_, err := e.clean().Recover(t.Context())
				must(t, err)
				assertWorld(t, "recover with the folder back", observeWorld(t, e), before)
			})

			t.Run(name+", changed after the plan", func(t *testing.T) {
				e, fp := start(t)
				plan := disableAlphaPlan(t, e, fp)
				swap(t, e)
				before := tree(t, e.home.Root())
				if _, err := e.clean().Apply(t.Context(), plan); !errors.Is(err, engine.ErrPrecondition) {
					t.Errorf("Apply() = %v, want ErrPrecondition", err)
				}
				after := tree(t, e.home.Root())
				for rel := range after {
					if strings.HasPrefix(rel, ".local") {
						delete(after, rel) // the state lock file
					}
				}
				if !reflect.DeepEqual(before, after) {
					t.Errorf("a refused plan changed %q", diffKeys(before, after))
				}
			})
		}

		t.Run(rel+", undo after the link changed", func(t *testing.T) {
			e, fp := newEnv(t)
			linkFolders(rel)(t, e)
			out, err := e.clean().Apply(t.Context(), disableAlphaPlan(t, e, fp))
			must(t, err)
			retarget(t, e, rel)
			before := tree(t, e.home.Root())
			if _, err := e.clean().Undo(t.Context(), out.SnapshotID); !errors.Is(err, engine.ErrChangedSince) {
				t.Errorf("Undo() = %v, want ErrChangedSince", err)
			}
			if after := tree(t, e.home.Root()); !reflect.DeepEqual(before, after) {
				t.Errorf("a refused undo changed %q", diffKeys(before, after))
			}
		})
	}
}

// TestAnUndoWorksAfterAFolderMovedBehindALink: the user moved the store to a
// dotfiles folder after the operation, contents included. The undo worked
// before S18 for an install and still does.
func TestAnUndoWorksAfterAFolderMovedBehindALink(t *testing.T) {
	e, gp := installSetup(t)
	out, err := e.clean().Apply(t.Context(), installPlan(t, e.clean(), gp))
	must(t, err)
	linkFolders(".agents/skills")(t, e)
	_, err = e.clean().Undo(t.Context(), out.SnapshotID)
	must(t, err)
	if absent(t, filepath.Join(gp.staged, "SKILL.md")) || !absent(t, gp.store) {
		t.Error("the undo did not move gamma back")
	}
}

// TestALinkedFolderThatLeadsNowhereIsRefused: over a link of an own folder
// that is broken, a cycle or a file, an operation, an undo and a recover are
// refused before anything is written.
func TestALinkedFolderThatLeadsNowhereIsRefused(t *testing.T) {
	bad := map[string]func(t *testing.T, e *env, path string){
		"broken": func(t *testing.T, e *env, path string) { must(t, os.Symlink("nowhere", path)) },
		"cycle":  func(t *testing.T, e *env, path string) { must(t, os.Symlink(filepath.Base(path), path)) },
		"file": func(t *testing.T, e *env, path string) {
			must(t, os.Symlink(e.home.WriteFile("a-file", "not a folder\n"), path))
		},
	}
	for _, rel := range ownFolders[1:] {
		for name, breakIt := range bad {
			t.Run(rel+" "+name, func(t *testing.T) {
				e, fp := newEnv(t)
				path := e.home.Path(rel)
				linkFolders(rel)(t, e)
				out, err := e.clean().Apply(t.Context(), removeBeta(t, e, fp))
				must(t, err)
				must(t, os.MkdirAll(e.p.ParkedDir(), 0o755))
				plan := func() engine.Plan {
					b := e.engine().NewBuilder(engine.Meta{Action: "unlink"})
					must(t, b.Unlink(fp.link, fp.linkTarget))
					must(t, b.Move(fp.alpha, fp.parked))
					p, err := b.Build()
					must(t, err)
					return p
				}()
				refused := func(what string, action func() error) {
					t.Helper()
					target, err := os.Readlink(path)
					must(t, err)
					must(t, os.Remove(path))
					breakIt(t, e, path)
					before := tree(t, e.home.Root())
					if err := action(); !errors.Is(err, engine.ErrAgentsLink) {
						t.Errorf("%s = %v, want ErrAgentsLink", what, err)
					}
					if after := tree(t, e.home.Root()); !reflect.DeepEqual(before, after) {
						t.Errorf("a refused %s changed %q", what, diffKeys(before, after))
					}
					must(t, os.Remove(path))
					must(t, os.Symlink(target, path))
				}
				refused("apply", func() error { _, err := e.clean().Apply(t.Context(), plan); return err })
				refused("undo", func() error { _, err := e.clean().Undo(t.Context(), out.SnapshotID); return err })

				world := observeWorld(t, e)
				e.files.afterWrite = func(_ int, line string) {
					if strings.HasPrefix(line, "RenameNoReplace "+fp.alpha) {
						e.files.afterWrite = nil
						e.files.arm(0, crashBefore)
					}
				}
				if _, err := e.engine().Apply(t.Context(), plan); !errors.Is(err, errInjected) {
					t.Fatalf("Apply() = %v, want the injected crash", err)
				}
				refused("recover", func() error { _, err := e.clean().Recover(t.Context()); return err })
				_, err = e.clean().Recover(t.Context())
				must(t, err)
				assertWorld(t, "recover with the link back", observeWorld(t, e), world)
			})
		}
	}
}

// TestALinkBelowAnOwnFolderIsStillRefused: only the fixed folders may be
// links; a level below one may not, or an operation could leave its roots.
func TestALinkBelowAnOwnFolderIsStillRefused(t *testing.T) {
	for _, linked := range [][]string{nil, ownFolders} {
		t.Run(strings.Join(linked, " "), func(t *testing.T) {
			e, fp := newEnv(t)
			linkFolders(linked...)(t, e)
			outside := e.home.Mkdir("outside")
			must(t, os.Symlink(outside, filepath.Join(e.p.ParkedDir(), "nested")))
			b := e.clean().NewBuilder(engine.Meta{Action: "move"})
			must(t, b.Move(fp.alpha, filepath.Join(e.p.ParkedDir(), "nested", "alpha")))
			plan, err := b.Build()
			must(t, err)
			before := observeWorld(t, e)
			if _, err := e.clean().Apply(t.Context(), plan); err == nil {
				t.Error("a move through a linked level worked")
			}
			assertWorld(t, "a refused move", observeWorld(t, e), before)
			if got := tree(t, outside); len(got) != 1 {
				t.Errorf("the move wrote outside: %v", got)
			}
			// The folder of a skill is never taken for the link's target.
			must(t, os.Rename(fp.alpha, e.home.Path("outside/alpha")))
			must(t, os.Symlink(e.home.Path("outside/alpha"), fp.alpha))
			b = e.clean().NewBuilder(engine.Meta{Action: "move"})
			if err := b.Move(fp.alpha, fp.parked); !errors.Is(err, engine.ErrPrecondition) {
				t.Errorf("Move(a linked skill) = %v, want ErrPrecondition", err)
			}
		})
	}
}

// TestACloneInALinkedStoreIsRemovedAndRestored: the clone is inside the
// folder the plan requires to be the same link, whether the engine adds that
// step or a composed plan brings it first; it is never there twice.
func TestACloneInALinkedStoreIsRemovedAndRestored(t *testing.T) {
	testsupport.RequireCloneMetadata(t)
	for _, composed := range []bool{false, true} {
		t.Run(map[bool]string{false: "added by Build", true: "already in the plan"}[composed], func(t *testing.T) {
			e, _ := newEnv(t)
			noOwnLevels(t, e)
			cloneFixture(t, e, ".agents/skills/pack")
			linkFolders(".agents/skills")(t, e)
			before := observeWorld(t, e)
			target, err := os.Readlink(e.p.StoreDir())
			must(t, err)
			link := engine.Image{Path: e.p.StoreDir(), State: engine.StateLink, Target: target}
			b := e.clean().NewBuilder(engine.Meta{Action: "remove"})
			want := []engine.StepKind{engine.StepRemoveClone, engine.StepRequire}
			if composed {
				must(t, b.Require(link))
				want = []engine.StepKind{engine.StepRequire, engine.StepRemoveClone}
			}
			must(t, b.RemoveClone(e.home.Path(".agents/skills/pack")))
			plan, err := b.Build()
			must(t, err)
			var kinds []engine.StepKind
			for _, s := range plan.Steps {
				kinds = append(kinds, s.Kind)
				if s.Kind == engine.StepRequire && !reflect.DeepEqual(s.Pre[0], link) {
					t.Errorf("the plan requires %+v, want %+v", s.Pre[0], link)
				}
			}
			if !reflect.DeepEqual(kinds, want) {
				t.Errorf("steps = %v, want %v", kinds, want)
			}
			out, err := e.clean().Apply(t.Context(), plan)
			must(t, err)
			_, err = e.clean().Undo(t.Context(), out.SnapshotID)
			must(t, err)
			assertWorld(t, "remove a clone, then undo", observeWorld(t, e), before)
		})
	}
}

// deviceLinks refuses, as the kernel does, a rename between two places when
// exactly one of them is under far.
type deviceLinks struct {
	*fsadapter.LinkOps
	far string
}

func (l deviceLinks) RenameNoReplace(oldPath, newPath string) error {
	onFar := func(path string) bool {
		real, err := filepath.EvalSymlinks(filepath.Dir(path))
		return err == nil && (real == l.far || strings.HasPrefix(real, l.far+"/"))
	}
	if onFar(oldPath) != onFar(newPath) {
		return ports.ErrCrossDevice
	}
	return l.LinkOps.RenameNoReplace(oldPath, newPath)
}

// TestALinkedFolderOnAnotherFileSystemLosesNothing: with an own folder on
// another file system, the operation either ends as asked or is refused with
// ErrCrossDevice and everything back, and never leaves a record.
func TestALinkedFolderOnAnotherFileSystemLosesNothing(t *testing.T) {
	for _, rel := range ownFolders {
		for _, op := range []struct {
			name string
			plan func(t *testing.T, e *env, fp fixturePaths) engine.Plan
			// crosses are the folders whose link splits the operation.
			crosses []string
		}{
			{"disable", disableAlphaPlan, []string{".agents/skills", ".agents/.skillhub", ".agents/.skillhub/disabled"}},
			{"remove", removeBeta, []string{".agents/skills", ".agents/.skillhub"}},
		} {
			t.Run(rel+" "+op.name, func(t *testing.T) {
				e, fp := newEnv(t)
				linkFolders(rel)(t, e)
				far, err := filepath.EvalSymlinks(e.home.Path(rel))
				must(t, err)
				real := fsadapter.NewFileOps(e.p.Guard())
				lock := skillslock.New(e.p, real)
				eng := engine.New(engine.Deps{
					Paths: e.p, Files: real, Links: deviceLinks{fsadapter.NewLinkOps(e.p.Guard()), far},
					Lock: lock, DropLock: lock, State: statefile.New(e.p),
					Dirs: fsadapter.NewScanner(e.p.Guard()), Clock: e.clock,
				})
				plan := op.plan(t, e, fp)
				before := observeWorld(t, e)
				crosses := false
				for _, c := range op.crosses {
					crosses = crosses || c == rel
				}
				_, err = eng.Apply(t.Context(), plan)
				if crosses != errors.Is(err, ports.ErrCrossDevice) || !crosses && err != nil {
					t.Errorf("Apply() = %v, crosses file systems: %t", err, crosses)
				}
				if crosses {
					assertWorld(t, "a refused move across file systems", observeWorld(t, e), before)
				}
				if recordExists(t, e.p) {
					t.Error("the operation left its record")
				}
			})
		}
	}
}
