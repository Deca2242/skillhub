package engine_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// Another tool (npx skills) writes the global lock whenever it wants, also
// while an operation is interrupted: a rollback, a recovery and an undo take
// out or give back only our entries, keep everything else and always close.

const otherEntry = `{"source":"owner/other","sourceType":"github","skillFolderHash":"cccccccccccccccccccccccccccccccccccccccc"}`

// otherMeta is the empty lock plus a key npx skills writes that is no entry.
const otherMeta = "{\n  \"version\": 3,\n  \"skills\": {},\n  \"dismissed\": {},\n  \"lastSelectedAgents\": [\n    \"claude-code\"\n  ]\n}"

func otherInstalls(t *testing.T, e *env) { must(t, e.lock.Add("x-other", []byte(otherEntry))) }

func otherSelectsAgents(t *testing.T, e *env) {
	data, err := os.ReadFile(e.p.SkillsLockFile())
	must(t, err)
	data = bytes.Replace(data, []byte("\n}"), []byte(",\n  \"lastSelectedAgents\": [\n    \"claude-code\"\n  ]\n}"), 1)
	must(t, os.WriteFile(e.p.SkillsLockFile(), data, 0o644))
}

func otherDeletesLock(t *testing.T, e *env) { writeLock(t, e.p, nil) }

func appliedBatch(t *testing.T, n int, lock []byte) (*env, []batchSkillPaths, string) {
	t.Helper()
	e, skills := globalBatchSetup(t, n, lock)
	out, err := e.clean().Apply(t.Context(), globalBatchPlan(t, e.clean(), skills))
	must(t, err)
	return e, skills, out.SnapshotID
}

func assertInstalled(t *testing.T, e *env, skills []batchSkillPaths, others ...string) {
	t.Helper()
	for _, sk := range skills {
		for _, p := range []string{sk.store, sk.link} {
			if _, err := os.Lstat(p); err != nil {
				t.Errorf("%s is not installed: %v", sk.name, err)
			}
		}
	}
	want := slices.Clone(others)
	for _, sk := range skills {
		want = append(want, sk.name)
	}
	lock, err := e.lock.Read()
	must(t, err)
	var got []string
	for _, en := range lock.Entries {
		got = append(got, en.Name)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("lock keys = %v, want %v", got, want)
	}
}

// interruptedAfter runs run and kills the process right after the write line.
func interruptedAfter(t *testing.T, e *env, line string, run func() error) {
	t.Helper()
	e.files.arm(-1, failOnce)
	e.files.afterWrite = func(_ int, l string) {
		if l == line {
			e.files.crashed = true
		}
	}
	err := run()
	e.files.afterWrite = nil
	if err == nil || !recordExists(t, e.p) {
		t.Fatalf("not interrupted after %q: %v", line, err)
	}
}

func recoverRolledBack(t *testing.T, e *env) {
	t.Helper()
	res, err := e.clean().Recover(t.Context())
	must(t, err)
	if !res.RolledBack || recordExists(t, e.p) {
		t.Fatalf("Recover = %+v, record pending = %t", res, recordExists(t, e.p))
	}
}

func TestRecoverInterruptedUndoAfterAnotherToolWrote(t *testing.T) {
	writes := []struct {
		name   string
		write  func(*testing.T, *env)
		others []string
	}{
		{"recreates the lock with its entry", otherInstalls, []string{"x-other"}},
		{"creates an empty lock with metadata", func(t *testing.T, e *env) { writeLock(t, e.p, []byte(otherMeta)) }, nil},
		{"writes nothing", func(*testing.T, *env) {}, nil},
	}
	for _, n := range []int{1, 2} {
		for _, w := range writes {
			t.Run(fmt.Sprintf("%d/%s", n, w.name), func(t *testing.T) {
				e, skills, id := appliedBatch(t, n, nil)
				interruptedAfter(t, e, "DropEmpty lock", func() error { _, err := e.engine().Undo(t.Context(), id); return err })
				w.write(t, e)
				recoverRolledBack(t, e)
				assertInstalled(t, e, skills, w.others...)
			})
		}
	}
}

func TestRecoverAfterAnotherToolDeletedTheLock(t *testing.T) {
	for _, lock := range [][]byte{nil, []byte(existingFixtureLock)} {
		t.Run(fmt.Sprintf("apply/lock of %d bytes", len(lock)), func(t *testing.T) {
			e, skills := globalBatchSetup(t, 2, lock)
			plan := globalBatchPlan(t, e.engine(), skills)
			interruptedAfter(t, e, "Add g01", func() error { _, err := e.engine().Apply(t.Context(), plan); return err })
			otherDeletesLock(t, e)
			recoverRolledBack(t, e)
			assertBatchUndone(t, skills)
			if _, err := os.Lstat(e.p.SkillsLockFile()); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("recover wrote a lock: %v", err)
			}
		})
		t.Run(fmt.Sprintf("undo/lock of %d bytes", len(lock)), func(t *testing.T) {
			e, skills, id := appliedBatch(t, 2, lock)
			interruptedAfter(t, e, "Remove g00", func() error { _, err := e.engine().Undo(t.Context(), id); return err })
			otherDeletesLock(t, e)
			recoverRolledBack(t, e)
			// Ours come back; the entries the other tool deleted do not.
			assertInstalled(t, e, skills)
		})
	}
}

func TestRecoverParkAfterAnotherToolRemovedItsNeighbours(t *testing.T) {
	for name, write := range map[string]func(*testing.T, *env){
		"neighbours removed": func(t *testing.T, e *env) {
			lockWithOrder(t, e, [][2]string{{"x-other", otherEntry}})
		},
		"lock deleted, entry without ref": otherDeletesLock,
	} {
		t.Run(name, func(t *testing.T) {
			e, fp := newEnv(t)
			if name != "neighbours removed" {
				lockWithOrder(t, e, [][2]string{{"alpha", otherEntry}, {"beta", otherEntry}})
			}
			plan := disablePlan(t, e.engine(), fp)
			interruptedAfter(t, e, "Park alpha", func() error { _, err := e.engine().Apply(t.Context(), plan); return err })
			write(t, e)
			recoverRolledBack(t, e)
			lock, err := e.lock.Read()
			must(t, err)
			if !slices.ContainsFunc(lock.Entries, func(en domain.LockEntry) bool { return en.Name == "alpha" }) {
				t.Errorf("alpha did not come back: %+v", lock.Entries)
			}
		})
	}
}

func TestUndoKeepsWhatAnotherToolWroteToTheLockWeCreated(t *testing.T) {
	writes := []struct {
		name  string
		write func(*testing.T, *env)
		keep  []string
	}{
		{"a key that is no entry", otherSelectsAgents, []string{`"lastSelectedAgents"`}},
		{"an entry", otherInstalls, []string{`"x-other"`, "owner/other"}},
	}
	for _, n := range []int{1, 2} {
		for _, w := range writes {
			check := func(t *testing.T, e *env, skills []batchSkillPaths) {
				t.Helper()
				assertBatchUndoneNoStaging(t, skills)
				data, err := os.ReadFile(e.p.SkillsLockFile())
				must(t, err)
				for _, s := range w.keep {
					if !strings.Contains(string(data), s) {
						t.Errorf("lock lost %s:\n%s", s, data)
					}
				}
				if strings.Contains(string(data), "owner/g0") {
					t.Errorf("our entry is still there:\n%s", data)
				}
				if recordExists(t, e.p) {
					t.Error("undo left its record")
				}
			}
			t.Run(fmt.Sprintf("%d/before the undo/%s", n, w.name), func(t *testing.T) {
				e, skills, id := appliedBatch(t, n, nil)
				w.write(t, e)
				_, err := e.clean().Undo(t.Context(), id)
				must(t, err)
				check(t, e, skills)
			})
			t.Run(fmt.Sprintf("%d/during the undo/%s", n, w.name), func(t *testing.T) {
				e, skills, id := appliedBatch(t, n, nil)
				done := false
				e.files.arm(-1, failOnce)
				e.files.afterWrite = func(_ int, line string) {
					if !done && strings.HasPrefix(line, "Remove g") {
						done = true
						w.write(t, e)
					}
				}
				_, err := e.engine().Undo(t.Context(), id)
				// An entry that appears between two of our removals moves the
				// neighbours of the second one: the undo takes itself back.
				if n == 2 && w.keep[0] == `"x-other"` {
					if !errors.Is(err, ports.ErrLockChanged) || recordExists(t, e.p) {
						t.Fatalf("Undo error = %v, record pending = %t", err, recordExists(t, e.p))
					}
					assertInstalled(t, e, skills, "x-other")
					return
				}
				must(t, err)
				check(t, e, skills)
			})
		}
	}
}

func assertBatchUndoneNoStaging(t *testing.T, skills []batchSkillPaths) {
	t.Helper()
	for _, sk := range skills {
		for _, p := range []string{sk.store, sk.link} {
			if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s is still installed: %v", sk.name, err)
			}
		}
	}
}

// TestRecoverConvergesWhateverAnotherToolWrote crashes an apply and an undo of
// a batch at every write, lets another tool write the lock, then crashes the
// recovery at every write too: the next one always closes.
func TestRecoverConvergesWhateverAnotherToolWrote(t *testing.T) {
	for _, op := range []string{"apply", "undo"} {
		for name, write := range map[string]func(*testing.T, *env){"entry": otherInstalls, "deleted": otherDeletesLock} {
			t.Run(op+"/"+name, func(t *testing.T) {
				setup := func() (*env, []batchSkillPaths, func() error) {
					if op == "undo" {
						e, skills, id := appliedBatch(t, 2, nil)
						return e, skills, func() error { _, err := e.engine().Undo(t.Context(), id); return err }
					}
					e, skills := globalBatchSetup(t, 2, nil)
					plan := globalBatchPlan(t, e.engine(), skills)
					return e, skills, func() error { _, err := e.engine().Apply(t.Context(), plan); return err }
				}
				probe, _, run := setup()
				probe.files.arm(-1, failOnce)
				must(t, run())
				for k := range probe.files.writeLog() {
					for r := 0; ; r++ {
						e, skills, run := setup()
						e.files.arm(k, crashAfter)
						_ = run()
						if !recordExists(t, e.p) {
							break
						}
						if _, err := os.Lstat(e.p.SkillsLockFile()); err != nil && name == "entry" {
							writeLock(t, e.p, []byte("{\n  \"version\": 3,\n  \"skills\": {}\n}"))
						}
						write(t, e)
						e.files.arm(r, crashAfter)
						_, rerr := e.engine().Recover(t.Context())
						res, err := e.clean().Recover(t.Context())
						if err != nil || recordExists(t, e.p) {
							t.Fatalf("crash at %d, recover dies at %d: %v", k, r, err)
						}
						if name == "entry" {
							lock, err := e.lock.Read()
							must(t, err)
							if !slices.ContainsFunc(lock.Entries, func(en domain.LockEntry) bool { return en.Name == "x-other" }) {
								t.Fatalf("crash at %d/%d lost the other tool's entry", k, r)
							}
							if res.RolledBack { // all or nothing
								if op == "apply" {
									assertBatchUndone(t, skills)
								} else {
									assertInstalled(t, e, skills, "x-other")
								}
							}
						}
						if !errors.Is(rerr, errInjected) {
							break
						}
					}
				}
			})
		}
	}
}
