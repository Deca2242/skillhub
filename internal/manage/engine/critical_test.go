package engine_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/shared/critical"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

type recordingGate struct {
	enters atomic.Int32
	exits  atomic.Int32
	err    error
}

func (g *recordingGate) Enter() (func(), error) {
	g.enters.Add(1)
	if g.err != nil {
		return nil, g.err
	}
	return func() { g.exits.Add(1) }, nil
}

// TestCancelBeforeEveryWriteOfApplyAndRecover exercises cancellation at every
// write of Apply (disable, install with no lock, remove), Undo (disable,
// install with no lock), and Recover. Before the first write nothing changes;
// once the critical section starts, cancellation is ignored and the operation
// finishes with no pending record.
func TestCancelBeforeEveryWriteOfApplyAndRecover(t *testing.T) {
	planCases := []struct {
		name  string
		setup func(t *testing.T) (*env, func(context.Context, *engine.Engine) error)
	}{
		{
			name: "apply disable",
			setup: func(t *testing.T) (*env, func(context.Context, *engine.Engine) error) {
				e, fp := newEnv(t)
				plan := disableEffectPlan(t, e, e.engine(), fp)
				return e, func(ctx context.Context, eng *engine.Engine) error {
					_, err := eng.Apply(ctx, plan)
					return err
				}
			},
		},
		{
			name: "undo disable",
			setup: func(t *testing.T) (*env, func(context.Context, *engine.Engine) error) {
				e, fp := newEnv(t)
				out, err := e.clean().Apply(t.Context(), disableEffectPlan(t, e, e.clean(), fp))
				must(t, err)
				return e, func(ctx context.Context, eng *engine.Engine) error {
					_, err := eng.Undo(ctx, out.SnapshotID)
					return err
				}
			},
		},
		{
			name: "apply install no lock",
			setup: func(t *testing.T) (*env, func(context.Context, *engine.Engine) error) {
				e, gp := installSetup(t)
				plan := installPlan(t, e.engine(), gp)
				return e, func(ctx context.Context, eng *engine.Engine) error {
					_, err := eng.Apply(ctx, plan)
					return err
				}
			},
		},
		{
			name: "undo install no lock",
			setup: func(t *testing.T) (*env, func(context.Context, *engine.Engine) error) {
				e, gp := installSetup(t)
				out, err := e.clean().Apply(t.Context(), installPlan(t, e.clean(), gp))
				must(t, err)
				return e, func(ctx context.Context, eng *engine.Engine) error {
					_, err := eng.Undo(ctx, out.SnapshotID)
					return err
				}
			},
		},
		{
			name: "apply remove",
			setup: func(t *testing.T) (*env, func(context.Context, *engine.Engine) error) {
				e, fp := newEnv(t)
				lock, err := e.lock.Read()
				must(t, err)
				i := slices.IndexFunc(lock.Entries, func(en domain.LockEntry) bool { return en.Name == "beta" })
				b := e.engine().NewBuilder(engine.Meta{Action: "remove", Targets: []string{}})
				must(t, b.RemoveTree(fp.beta))
				must(t, b.LockRemove("beta", lock.Entries[i].Raw))
				plan, err := b.Build()
				must(t, err)
				return e, func(ctx context.Context, eng *engine.Engine) error {
					_, err := eng.Apply(ctx, plan)
					return err
				}
			},
		},
	}

	for _, tc := range planCases {
		t.Run(tc.name, func(t *testing.T) {
			eBase, runBase := tc.setup(t)
			eBase.files.arm(-1, failOnce)
			must(t, runBase(t.Context(), eBase.engine()))
			writes := eBase.files.writeLog()
			after := observeWorld(t, eBase)

			for n := range len(writes) {
				t.Run(fmt.Sprintf("before %d %s", n, writes[n]), func(t *testing.T) {
					e, run := tc.setup(t)
					before := observeWorld(t, e)
					gate := &recordingGate{}
					ctx, cancel := context.WithCancel(critical.With(t.Context(), gate))
					defer cancel()

					if n == 0 {
						cancel()
					} else {
						e.files.afterWrite = func(idx int, _ string) {
							if idx == n-1 {
								cancel()
							}
						}
					}
					err := run(ctx, e.engine())
					if n == 0 {
						if !errors.Is(err, context.Canceled) {
							t.Fatalf("err = %v, want context.Canceled", err)
						}
						if gate.enters.Load() != 0 {
							t.Errorf("gate entered %d times, want 0", gate.enters.Load())
						}
						assertWorld(t, "before first write", observeWorld(t, e), before)
						if recordExists(t, e.p) {
							t.Error("pending record left")
						}
						return
					}
					if err != nil {
						t.Fatalf("err = %v, want completion", err)
					}
					if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
						t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
					}
					assertWorld(t, "completed", observeWorld(t, e), after)
					if recordExists(t, e.p) {
						t.Error("pending record left")
					}
				})
			}
		})
	}

	t.Run("recover", func(t *testing.T) {
		eProbe, fpProbe := newEnv(t)
		planProbe := disableEffectPlan(t, eProbe, eProbe.engine(), fpProbe)
		eProbe.files.arm(-1, failOnce)
		_, err := eProbe.engine().Apply(t.Context(), planProbe)
		must(t, err)
		crashAt := firstStepWrite(eProbe.files.writeLog()) + 1

		setupCrashed := func(t *testing.T) (*env, world) {
			t.Helper()
			e, fp := newEnv(t)
			plan := disableEffectPlan(t, e, e.engine(), fp)
			before := observeWorld(t, e)
			e.files.arm(crashAt, crashBefore)
			if _, err := e.engine().Apply(t.Context(), plan); !errors.Is(err, errInjected) {
				t.Fatalf("expected crash: %v", err)
			}
			if !recordExists(t, e.p) {
				t.Fatal("expected pending record after crash")
			}
			e.files.arm(-1, failOnce)
			return e, before
		}

		eRecProbe, _ := setupCrashed(t)
		_, err = eRecProbe.engine().Recover(t.Context())
		must(t, err)
		recWrites := eRecProbe.files.writeLog()

		for n := range len(recWrites) {
			t.Run(fmt.Sprintf("before %d %s", n, recWrites[n]), func(t *testing.T) {
				e, before := setupCrashed(t)
				gate := &recordingGate{}
				ctx, cancel := context.WithCancel(critical.With(t.Context(), gate))
				defer cancel()

				if n == 0 {
					cancel()
				} else {
					e.files.afterWrite = func(idx int, _ string) {
						if idx == n-1 {
							cancel()
						}
					}
				}
				_, err := e.engine().Recover(ctx)
				if n == 0 {
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("Recover err = %v, want context.Canceled", err)
					}
					if !recordExists(t, e.p) {
						t.Error("canceled Recover dropped pending record")
					}
					if gate.enters.Load() != 0 {
						t.Errorf("gate entered %d times, want 0", gate.enters.Load())
					}
					return
				}
				if err != nil {
					t.Fatalf("Recover err = %v, want completion", err)
				}
				if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
					t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
				}
				assertWorld(t, "after recovered", observeWorld(t, e), before)
				if recordExists(t, e.p) {
					t.Error("pending record left after Recover")
				}
			})
		}
	})
}

func firstStepWrite(writes []string) int {
	for i, w := range writes {
		if strings.HasPrefix(w, "WriteFileAtomic ") && strings.HasSuffix(w, "operation-v2.json") {
			return i + 1
		}
	}
	return 0
}

func TestEngineRefusesWhenGateDenies(t *testing.T) {
	sentinel := errors.New("stop requested")
	e, fp := newEnv(t)
	eng := e.engine()
	plan := disableEffectPlan(t, e, eng, fp)
	before := observeWorld(t, e)
	gate := &recordingGate{err: sentinel}

	_, err := eng.Apply(critical.With(t.Context(), gate), plan)
	if !errors.Is(err, critical.ErrRefused) || !errors.Is(err, sentinel) {
		t.Fatalf("Apply err = %v, want ErrRefused wrapping %v", err, sentinel)
	}
	assertWorld(t, "after refused Apply", observeWorld(t, e), before)
	if recordExists(t, e.p) {
		t.Error("refused Apply left a record")
	}
}

func TestEngineCriticalDeadlineExpiredRollsBackCleanly(t *testing.T) {
	e, fp := newEnv(t)
	eng := e.engine()
	plan := disableEffectPlan(t, e, eng, fp)
	before := observeWorld(t, e)
	gate := &recordingGate{}

	ctx := critical.WithTimeout(critical.With(t.Context(), gate), 30*time.Millisecond)
	var slept atomic.Bool
	e.files.afterWrite = func(_ int, line string) {
		if !slept.Load() && strings.HasPrefix(line, "RemoveLink ") {
			slept.Store(true)
			time.Sleep(60 * time.Millisecond)
		}
	}

	_, err := eng.Apply(ctx, plan)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Apply err = %v, want context.DeadlineExceeded", err)
	}
	if !slept.Load() {
		t.Fatal("test never paused mid-execution")
	}
	if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
		t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
	}
	assertWorld(t, "after critical deadline rollback", observeWorld(t, e), before)
	if recordExists(t, e.p) {
		t.Error("rolled back operation left a pending record")
	}
	j := journal(t, e)
	if len(j) == 0 || j[len(j)-1].Action != domain.ActionFailed {
		t.Errorf("journal = %+v, want failed entry last", j)
	}
}

func TestBeginErrorPathsExitCriticalAndDoubleReleaseIsSafe(t *testing.T) {
	// Populate restore/ so clearRestore performs a write, covering all three
	// error sites after critical.Enter: clearRestore, takeSnapshot, writeRecord.
	setupWithRestore := func(t *testing.T) (*env, engine.Plan) {
		t.Helper()
		e, fp := newEnv(t)
		e.home.WriteFile(".agents/.skillhub/restore/leftover.txt", "x")
		plan := disablePlan(t, e.engine(), fp)
		return e, plan
	}

	probeEnv, probePlan := setupWithRestore(t)
	probeEnv.files.arm(-1, failOnce)
	probeRun, err := probeEnv.engine().Begin(t.Context(), probePlan)
	must(t, err)
	must(t, probeRun.Release())
	beginWriteCount := len(probeEnv.files.writeLog())

	for n := range beginWriteCount {
		t.Run(fmt.Sprintf("fail write %d", n), func(t *testing.T) {
			e, plan := setupWithRestore(t)
			gate := &recordingGate{}
			e.files.arm(n, failOnce)
			run, err := e.engine().Begin(critical.With(t.Context(), gate), plan)
			if !errors.Is(err, errInjected) {
				t.Fatalf("Begin err = %v, want injected failure", err)
			}
			if run != nil {
				t.Fatal("failed Begin returned non-nil run")
			}
			if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
				t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
			}
		})
	}

	t.Run("error before critical does not enter gate", func(t *testing.T) {
		e, fp := newEnv(t)
		e.home.WriteFile(".local/state/skillhub/operation-v2.json", "{}")
		gate := &recordingGate{}
		plan := disablePlan(t, e.engine(), fp)
		_, err := e.engine().Begin(critical.With(t.Context(), gate), plan)
		if !errors.Is(err, engine.ErrOperationPending) {
			t.Fatalf("Begin err = %v, want ErrOperationPending", err)
		}
		if gate.enters.Load() != 0 || gate.exits.Load() != 0 {
			t.Errorf("gate counts = enter:%d exit:%d, want 0:0", gate.enters.Load(), gate.exits.Load())
		}
	})

	t.Run("double release is safe and exits gate once", func(t *testing.T) {
		e, fp := newEnv(t)
		gate := &recordingGate{}
		plan := disablePlan(t, e.engine(), fp)
		run, err := e.engine().Begin(critical.With(t.Context(), gate), plan)
		must(t, err)
		if gate.enters.Load() != 1 || gate.exits.Load() != 0 {
			t.Fatalf("gate counts after Begin = enter:%d exit:%d, want 1:0", gate.enters.Load(), gate.exits.Load())
		}
		must(t, run.Release())
		must(t, run.Release())
		if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
			t.Errorf("gate counts after double Release = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
		}
	})
}
