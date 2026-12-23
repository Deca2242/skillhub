package updates_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/critical"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/updates"
)

type recordingGate struct {
	enters atomic.Int32
	exits  atomic.Int32
	denyAt int32 // 0 = never; N = refuse Nth Enter call
	err    error
}

func (g *recordingGate) Enter() (func(), error) {
	n := g.enters.Add(1)
	if g.denyAt > 0 && n >= g.denyAt {
		return nil, g.err
	}
	return func() { g.exits.Add(1) }, nil
}

func TestUpdatesLockSkillCancelAtEveryWriteAndDeadline(t *testing.T) {
	t.Run("apply cancel matrix", func(t *testing.T) {
		probe := newFixture(t)
		probe.standard()
		cp := probe.staged()
		probe.trip.arm(-1, false)
		if _, err := probe.svc.Apply(t.Context(), approval(cp)); err != nil {
			t.Fatalf("probe apply: %v", err)
		}
		ops := slices.Clone(probe.trip.ops)
		firstWrite := slices.Index(ops, "State.RecordOperation")
		if firstWrite < 0 {
			t.Fatalf("RecordOperation not found in %v", ops)
		}

		for n := range len(ops) {
			t.Run(fmt.Sprintf("before %d %s", n+1, ops[n]), func(t *testing.T) {
				f := newFixture(t)
				f.standard()
				c := f.staged()
				before := f.agentsTree()
				lockBefore := f.lockBytes()
				gate := &recordingGate{}
				ctx, cancel := context.WithCancel(critical.With(t.Context(), gate))
				defer cancel()

				f.trip.arm(0, false)
				f.trip.onStep = func(step int, _ string) {
					if step == n+1 {
						cancel()
					}
				}
				res, err := f.svc.Apply(ctx, approval(c))
				if n < firstWrite {
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("before %s: err = %v, want context.Canceled", ops[n], err)
					}
					if gate.enters.Load() != 0 {
						t.Errorf("gate entered %d times before first write, want 0", gate.enters.Load())
					}
					f.assertAgentsTree(before, "canceled before "+ops[n])
					if got := f.lockBytes(); got != lockBefore {
						t.Error("lock changed before first write")
					}
					if _, ok := f.operation(); ok {
						t.Error("record left before first write")
					}
					return
				}
				if err != nil || res.Outcome != updates.OutcomeApplied {
					t.Fatalf("after critical (at %s): res=%+v err=%v, want applied", ops[n], res, err)
				}
				if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
					t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
				}
				if _, ok := f.operation(); ok {
					t.Error("pending record left after applied")
				}
			})
		}
	})

	t.Run("undo cancel matrix", func(t *testing.T) {
		probe := newFixture(t)
		_, appliedProbe, _ := probe.applied()
		probe.trip.arm(-1, false)
		if _, err := probe.svc.Undo(t.Context(), updates.UndoRequest{Target: target, SnapshotID: appliedProbe.SnapshotID}); err != nil {
			t.Fatalf("probe undo: %v", err)
		}
		ops := slices.Clone(probe.trip.ops)
		firstWrite := slices.Index(ops, "State.RecordOperation")
		if firstWrite < 0 {
			t.Fatalf("RecordOperation not found in %v", ops)
		}

		for n := firstWrite; n < len(ops); n++ {
			t.Run(fmt.Sprintf("at %d %s", n+1, ops[n]), func(t *testing.T) {
				f := newFixture(t)
				_, applied, beforeApply := f.applied()
				gate := &recordingGate{}
				ctx, cancel := context.WithCancel(critical.With(t.Context(), gate))
				defer cancel()

				f.trip.arm(0, false)
				f.trip.onStep = func(step int, _ string) {
					if step == n+1 {
						cancel()
					}
				}
				if _, err := f.svc.Undo(ctx, updates.UndoRequest{Target: target, SnapshotID: applied.SnapshotID}); err != nil {
					t.Fatalf("Undo canceled at %s: %v", ops[n], err)
				}
				f.assertAgentsTree(beforeApply, "undo completed despite cancel at "+ops[n])
				if _, ok := f.operation(); ok {
					t.Error("pending record left after undo")
				}
				if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
					t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
				}
			})
		}
	})

	t.Run("recover cancel matrix", func(t *testing.T) {
		setupInterrupted := func(t *testing.T) (*fixture, map[string]string) {
			t.Helper()
			f := newFixture(t)
			f.standard()
			c := f.staged()
			before := f.agentsTree()
			f.trip.armAfter("State.RecordOperation", true)
			_ = interrupted(func() { _, _ = f.svc.Apply(t.Context(), approval(c)) })
			f.reopen()
			if _, ok := f.operation(); !ok {
				t.Fatal("expected pending operation")
			}
			f.trip.arm(-1, false)
			return f, before
		}
		probe, _ := setupInterrupted(t)
		if _, err := probe.svc.Recover(t.Context()); err != nil {
			t.Fatalf("probe recover: %v", err)
		}
		ops := slices.Clone(probe.trip.ops)

		for n := range len(ops) {
			t.Run(fmt.Sprintf("at %d %s", n+1, ops[n]), func(t *testing.T) {
				f, before := setupInterrupted(t)
				gate := &recordingGate{}
				ctx, cancel := context.WithCancel(critical.With(t.Context(), gate))
				defer cancel()

				f.trip.onStep = func(step int, _ string) {
					if step == n+1 {
						cancel()
					}
				}
				_, err := f.svc.Recover(ctx)
				if errors.Is(err, context.Canceled) {
					if _, ok := f.operation(); !ok {
						t.Errorf("canceled Recover at %s dropped record", ops[n])
					}
					if gate.enters.Load() != 0 {
						t.Errorf("gate entered %d times when canceled", gate.enters.Load())
					}
					return
				}
				if err != nil {
					t.Fatalf("Recover at %s: %v", ops[n], err)
				}
				f.assertAgentsTree(before, "recovered despite cancel at "+ops[n])
				if _, ok := f.operation(); ok {
					t.Error("pending record left after recover")
				}
				if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
					t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
				}
			})
		}
	})

	t.Run("apply deadline expires mid-write and reverts", func(t *testing.T) {
		f := newFixture(t)
		f.standard()
		c := f.staged()
		before := f.agentsTree()
		lockBefore := f.lockBytes()
		gate := &recordingGate{}
		ctx := critical.WithTimeout(critical.With(t.Context(), gate), 25*time.Millisecond)

		var paused atomic.Bool
		startReads := f.lock.reads
		f.lock.beforeRead = func(n int) {
			// The second Lock.Read inside Apply happens in lockStable (inside replace, inside critical section).
			if n == startReads+2 && paused.CompareAndSwap(false, true) {
				time.Sleep(60 * time.Millisecond)
			}
		}

		res, err := f.svc.Apply(ctx, approval(c))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Apply(deadline) = %+v, %v; want context.DeadlineExceeded", res, err)
		}
		if !paused.Load() {
			t.Fatal("test never hit lockStable pause")
		}
		if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
			t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
		}
		f.assertAgentsTree(before, "reverted after critical deadline")
		if got := f.lockBytes(); got != lockBefore {
			t.Error("lock not reverted after critical deadline")
		}
		if _, ok := f.operation(); ok {
			t.Error("operation record left after critical deadline revert")
		}
	})

	t.Run("skip refuses when gate denies", func(t *testing.T) {
		f := newFixture(t)
		f.standard()
		c := f.staged()
		gate := &recordingGate{denyAt: 1, err: errors.New("stopping")}
		err := f.svc.Skip(critical.With(t.Context(), gate), approval(c))
		if !errors.Is(err, critical.ErrRefused) {
			t.Fatalf("Skip(gate denied) = %v, want ErrRefused", err)
		}
		if got := f.candidate(c.ID).State; got != domain.CandidatePending {
			t.Fatalf("candidate state = %s, want pending", got)
		}
	})
}

func TestApplyAllEntersCriticalOncePerSkillAndStopsWhenGateDenies(t *testing.T) {
	f := newFixture(t)
	f.standard()
	c1 := f.staged()

	betaV1 := f.installSkill("beta", map[string]string{"SKILL.md": "---\nname: beta\n---\nv1\n"})
	gammaV1 := f.installSkill("gamma", map[string]string{"SKILL.md": "---\nname: gamma\n---\nv1\n"})
	f.publishSkill("main", "beta", map[string]string{"SKILL.md": "---\nname: beta\n---\nv2\n"})
	f.publishSkill("main", "gamma", map[string]string{"SKILL.md": "---\nname: gamma\n---\nv2\n"})
	f.writeLock(
		lockEntry{name: skillName, source: repo, skillPath: skillPath, hash: f.persisted().Candidates[0].FromSHA},
		lockEntry{name: "beta", source: repo, skillPath: "skills/beta/SKILL.md", hash: betaV1},
		lockEntry{name: "gamma", source: repo, skillPath: "skills/gamma/SKILL.md", hash: gammaV1},
	)
	f.check()
	c2 := candidateFor(t, f, "lock:beta")
	c3 := candidateFor(t, f, "lock:gamma")
	c1 = candidateFor(t, f, target)

	sentinel := errors.New("stop after first")
	gate := &recordingGate{denyAt: 2, err: sentinel}
	ctx := critical.With(t.Context(), gate)

	results := f.svc.ApplyAll(ctx, []updates.Approval{approval(c1), approval(c2), approval(c3)})
	if len(results) != 2 {
		t.Fatalf("ApplyAll returned %d results, want 2 (stop before third): %+v", len(results), results)
	}
	if results[0].Outcome != updates.OutcomeApplied {
		t.Errorf("result[0] = %+v, want applied", results[0])
	}
	if results[1].Outcome != updates.OutcomeRejected || !errors.Is(results[1].Err, sentinel) || !errors.Is(results[1].Err, critical.ErrRefused) {
		t.Errorf("result[1] = %+v, want rejected with %v", results[1], sentinel)
	}
	if gate.enters.Load() != 2 || gate.exits.Load() != 1 {
		t.Errorf("gate counts = enter:%d exit:%d, want 2:1", gate.enters.Load(), gate.exits.Load())
	}
	if got := f.candidate(c3.ID).State; got != domain.CandidatePending {
		t.Errorf("third candidate state = %s, want pending", got)
	}
}

func TestUpdatesCloneUsesCriticalContextAndRevertsOnDeadline(t *testing.T) {
	t.Run("cancel during fetch is ignored inside critical section", func(t *testing.T) {
		cf := newCloneFixture(t)
		c, v2 := cf.stagedClone()
		gate := &recordingGate{}
		ctx, cancel := context.WithCancel(critical.With(t.Context(), gate))
		defer cancel()

		cf.git.afterFetch = func() {
			cancel()
		}
		res, err := cf.svc.Apply(ctx, approval(c))
		if err != nil || res.Outcome != updates.OutcomeApplied {
			t.Fatalf("Apply(clone) = %+v, %v; want applied", res, err)
		}
		if st := cf.status(); st.Head != v2 {
			t.Errorf("clone HEAD = %s, want %s", st.Head, v2)
		}
		if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
			t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
		}
		if _, ok := cf.operation(); ok {
			t.Error("operation record left after clone apply")
		}
	})

	t.Run("deadline during fetch reverts clone byte for byte", func(t *testing.T) {
		cf := newCloneFixture(t)
		before := cf.claudeTree()
		c, _ := cf.stagedClone()
		gate := &recordingGate{}
		ctx := critical.WithTimeout(critical.With(t.Context(), gate), 30*time.Millisecond)

		cf.git.afterFetch = func() {
			time.Sleep(60 * time.Millisecond)
		}
		res, err := cf.svc.Apply(ctx, approval(c))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Apply(clone deadline) = %+v, %v; want context.DeadlineExceeded", res, err)
		}
		cf.assertClaudeTree(before, "clone reverted after critical deadline")
		if _, ok := cf.operation(); ok {
			t.Error("operation record left after clone deadline revert")
		}
		if gate.enters.Load() != 1 || gate.exits.Load() != 1 {
			t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate.enters.Load(), gate.exits.Load())
		}
	})

	t.Run("cancel during clone revalidate cancels immediately", func(t *testing.T) {
		cf := newCloneFixture(t)
		before := cf.claudeTree()
		c, _ := cf.stagedClone()
		gate := &recordingGate{}
		ctx, cancel := context.WithCancel(critical.With(t.Context(), gate))
		defer cancel()

		cf.trip.onStep = func(step int, op string) {
			if op == "Git.Describe" {
				cancel()
			}
		}
		res, err := cf.svc.Apply(ctx, approval(c))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Apply(clone canceled in revalidate) = %+v, %v; want context.Canceled", res, err)
		}
		if gate.enters.Load() != 0 {
			t.Errorf("gate entered %d times, want 0", gate.enters.Load())
		}
		cf.assertClaudeTree(before, "clone untouched on canceled revalidate")
	})

	t.Run("clone undo and recover respect critical section", func(t *testing.T) {
		cf := newCloneFixture(t)
		c, _ := cf.stagedClone()
		res, err := cf.svc.Apply(t.Context(), approval(c))
		if err != nil {
			t.Fatalf("setup apply clone: %v", err)
		}
		afterApply := cf.claudeTree()
		gate := &recordingGate{}
		ctx, cancel := context.WithCancel(critical.With(t.Context(), gate))
		cancel()

		_, err = cf.svc.Undo(ctx, updates.UndoRequest{Target: cloneTarget, SnapshotID: res.SnapshotID})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Undo(clone canceled) = %v, want context.Canceled", err)
		}
		if gate.enters.Load() != 0 {
			t.Errorf("gate entered %d times, want 0", gate.enters.Load())
		}
		cf.assertClaudeTree(afterApply, "clone untouched on canceled Undo")

		// Apply interrupted after record, then recover ignores cancel mid-recovery.
		cf2 := newCloneFixture(t)
		c2, _ := cf2.stagedClone()
		before2 := cf2.claudeTree()
		cf2.trip.armAfter("State.RecordOperation", true)
		_ = interrupted(func() { _, _ = cf2.svc.Apply(t.Context(), approval(c2)) })
		cf2.reopen()
		if _, ok := cf2.operation(); !ok {
			t.Fatal("expected pending clone operation")
		}
		gate2 := &recordingGate{}
		ctx2, cancel2 := context.WithCancel(critical.With(t.Context(), gate2))
		defer cancel2()
		cf2.trip.arm(0, false)
		cf2.trip.onStep = func(_ int, op string) {
			if strings.HasPrefix(op, "State.AppendJournal") {
				cancel2()
			}
		}
		if _, err := cf2.svc.Recover(ctx2); err != nil {
			t.Fatalf("Recover(clone canceled mid-recovery): %v", err)
		}
		cf2.assertClaudeTree(before2, "clone recovered despite cancel")
		if _, ok := cf2.operation(); ok {
			t.Error("pending record left after clone recover")
		}
		if gate2.enters.Load() != 1 || gate2.exits.Load() != 1 {
			t.Errorf("gate counts = enter:%d exit:%d, want 1:1", gate2.enters.Load(), gate2.exits.Load())
		}
	})
}

func candidateFor(t *testing.T, f *fixture, tgt string) domain.UpdateCandidate {
	t.Helper()
	for _, c := range f.persisted().Candidates {
		if c.Target == tgt && c.State == domain.CandidatePending {
			return c
		}
	}
	t.Fatalf("no pending candidate for %s", tgt)
	return domain.UpdateCandidate{}
}

var _ = maps.Equal[map[string]string, map[string]string]
