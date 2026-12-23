package app_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
	"github.com/Deca2242/skillhub/internal/updates"
)

// macOS: RefuseCloneWrites. A clone is reviewed and shown, never written.

func refuseClones(d *app.Deps) { d.RefuseCloneWrites = true }

// checksOut makes the fake fast-forward write the commit's files, as git would.
func (f *fixture) checksOut() {
	f.git.Fail = func(call fakes.Call) error {
		if call.Op == "FastForward" {
			writeTree(f.t, f.home.Path(".claude/skills/clone"), cloneV2)
		}
		return nil
	}
}

// refusing builds the machine's app again with clone writes refused.
func (m *machine) refusing() {
	m.t.Helper()
	d := m.deps
	d.RefuseCloneWrites = true
	a, err := app.New(d)
	must(m.t, err)
	m.app = a
}

func TestRefusingClonesStillReviewsButNeverApplies(t *testing.T) {
	f := newFixture(t, refuseClones)
	f.cloneSetup()
	f.checksOut()

	res, err := f.app.Check(ctx, app.CheckOptions{})
	if err != nil || res.Failed {
		t.Fatalf("Check = %+v, %v", res, err)
	}
	c, err := f.app.CandidateFor(cloneAlpha)
	if err != nil {
		t.Fatal(err)
	}
	if diff, err := f.app.Diff(ctx, c); err != nil || len(diff) == 0 {
		t.Fatalf("Diff = %v, %v; want the change shown", diff, err)
	}
	before := f.homeTree()

	ap := updates.Approval{CandidateID: c.ID, ToSHA: c.ToSHA}
	got, err := f.app.Apply(ctx, ap)
	if !errors.Is(err, app.ErrCloneUnsupported) || got.Outcome != updates.OutcomeRejected {
		t.Errorf("Apply = %+v, %v; want rejected with ErrCloneUnsupported", got, err)
	}
	all := f.app.ApplyAll(ctx, []updates.Approval{ap})
	for _, r := range all {
		if r.Outcome == updates.OutcomeApplied {
			t.Errorf("ApplyAll applied a clone: %+v", r)
		}
	}
	if !mapsEqual(before, f.homeTree()) {
		t.Error("a refused change wrote something")
	}
}

func TestRefusingClonesNeverUndoesAnApply(t *testing.T) {
	f := newFixture(t)
	f.cloneSetup()
	f.checksOut()
	if _, err := f.app.Check(ctx, app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	c, err := f.app.CandidateFor(cloneAlpha)
	must(t, err)
	_, err = f.app.Apply(ctx, updates.Approval{CandidateID: c.ID, ToSHA: c.ToSHA})
	must(t, err)

	// The same state, now on a system that does not write clones.
	g := f.rebuild(refuseClones)
	before := f.homeTree()
	for _, id := range []string{cloneTarget, cloneAlpha} {
		if _, err := g.Undo(ctx, updates.UndoRequest{Target: id}); !errors.Is(err, app.ErrCloneUnsupported) {
			t.Errorf("Undo(%s) = %v, want ErrCloneUnsupported", id, err)
		}
	}
	if !mapsEqual(before, f.homeTree()) {
		t.Error("a refused change wrote something")
	}
}

func TestRefusingClonesNeverRemovesOrRestoresOne(t *testing.T) {
	testsupport.RequireCloneMetadata(t)
	m := newMachine(t)
	target := "git:" + graphtest.KarpathySkill
	req := app.Request{Action: app.ActionRemove, Key: target, AllowProvider: true}
	p, err := m.app.Plan(bg, req)
	must(t, err)
	res := m.apply(p)

	m.refusing()
	line := m.lastV2()
	before := m.hash()
	if _, err := m.app.PlanUndo(bg, res.SnapshotID); !errors.Is(err, app.ErrCloneUnsupported) {
		t.Errorf("PlanUndo = %v, want ErrCloneUnsupported", err)
	}
	if _, err := m.app.UndoOperation(bg, app.UndoLine{Target: line.Target, SnapshotID: res.SnapshotID}); !errors.Is(err, app.ErrCloneUnsupported) {
		t.Errorf("UndoOperation = %v, want ErrCloneUnsupported", err)
	}
	if m.hash() != before {
		t.Error("a refused undo wrote something")
	}
}

func TestRefusingClonesNeverRemovesTheProviderClone(t *testing.T) {
	m := newMachine(t)
	m.refusing()
	before := m.hash()
	target := "git:" + graphtest.KarpathySkill
	for _, allow := range []bool{true, false} {
		_, err := m.app.Plan(bg, app.Request{Action: app.ActionRemove, Key: target, AllowProvider: allow})
		var re *app.RefusalError
		if !errors.As(err, &re) || !errors.Is(re.Kind, app.ErrCloneUnsupported) {
			t.Errorf("Plan(remove, allow %v) = %v, want a refusal of kind ErrCloneUnsupported", allow, err)
		}
	}
	if m.hash() != before {
		t.Error("a refused plan wrote something")
	}
}

func TestRefusingClonesNeverDisablesOrEnablesOne(t *testing.T) {
	m := newMachine(t)
	m.h.WriteFile(".agents/skills/cloned/SKILL.md", graphtest.SkillMD("cloned", "a clone in the store"))
	m.h.Mkdir(".agents/skills/cloned/.git/objects")
	root, err := filepath.EvalSymlinks(m.h.Path(".agents/skills/cloned"))
	must(t, err)
	m.git.AddClone(root, ports.CloneStatus{
		Remote: "https://github.com/org/cloned.git", Branch: "main",
		Head: "1111111111111111111111111111111111111111", Clean: true,
	})
	// A parked folder that is a clone, as state copied from elsewhere.
	m.h.WriteFile(".agents/.skillhub/disabled/parkedclone/SKILL.md", graphtest.SkillMD("parkedclone", "x"))
	m.h.Mkdir(".agents/.skillhub/disabled/parkedclone/.git")
	st := m.persisted()
	if st.Parked == nil {
		st.Parked = map[string]domain.ParkedSkill{}
	}
	st.Parked["parkedclone"] = domain.ParkedSkill{Key: "parkedclone", Folder: m.h.Path(".agents/.skillhub/disabled/parkedclone"), Links: []domain.LinkRecord{}}
	must(t, m.state.Save(st))
	m.refusing()
	before := m.hash()
	for _, req := range []app.Request{
		{Action: app.ActionDisable, Key: "cloned"},
		{Action: app.ActionRemove, Key: "cloned"},
		{Action: app.ActionEnable, Key: "parkedclone"},
	} {
		if _, err := m.app.Plan(bg, req); !errors.Is(err, app.ErrCloneUnsupported) {
			t.Errorf("Plan(%s %s) = %v, want ErrCloneUnsupported", req.Action, req.Key, err)
		}
	}
	if m.hash() != before {
		t.Error("a refused plan wrote something")
	}
}

func TestRefusingClonesLeavesOtherSkillsAlone(t *testing.T) {
	m := newMachine(t)
	m.refusing()
	// Every plan the rule does not cover is the plan without it.
	normal, err := app.New(m.deps)
	must(t, err)
	acts, err := m.app.SkillActions(bg)
	must(t, err)
	checked := 0
	for _, a := range acts {
		if !a.Off {
			continue
		}
		want, werr := normal.Plan(bg, app.Request{Action: app.ActionDisable, Key: a.OffKey})
		got, gerr := m.app.Plan(bg, app.Request{Action: app.ActionDisable, Key: a.OffKey})
		if errors.Is(gerr, app.ErrCloneUnsupported) {
			continue
		}
		if got.PlanID != want.PlanID || (gerr == nil) != (werr == nil) {
			t.Errorf("disable %s: %q, %v; want %q, %v", a.OffKey, got.PlanID, gerr, want.PlanID, werr)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no skill to compare")
	}
}

// A skills folder that is itself a clone: its members are part of it.
func TestRefusingClonesNeverMovesAMemberOfAClone(t *testing.T) {
	m := newMachine(t)
	m.h.WriteFile(".agents/skills/member/SKILL.md", graphtest.SkillMD("member", "in a clone"))
	m.h.Mkdir(".agents/skills/.git/objects")
	root, err := filepath.EvalSymlinks(m.h.Path(".agents/skills"))
	must(t, err)
	m.git.AddClone(root, ports.CloneStatus{
		Remote: "https://github.com/org/store.git", Branch: "main",
		Head: "1111111111111111111111111111111111111111", Clean: true,
	})
	req := app.Request{Action: app.ActionDisable, Key: "member"}
	if _, err := m.app.Plan(bg, req); err != nil {
		t.Fatalf("Plan(disable member) where clones are written = %v, want a plan", err)
	}
	m.refusing()
	before := m.hash()
	if _, err := m.app.Plan(bg, req); !errors.Is(err, app.ErrCloneUnsupported) {
		t.Errorf("Plan(disable member) = %v, want ErrCloneUnsupported", err)
	}
	if m.hash() != before {
		t.Error("a refused plan wrote something")
	}
}

func TestBackgroundDirIsTheOneGivenOrSystemds(t *testing.T) {
	f := newFixture(t)
	if got, want := f.app.BackgroundDir(), f.home.Paths().SystemdUserDir(); got != want {
		t.Errorf("BackgroundDir() = %q, want %q", got, want)
	}
	dir := f.home.Paths().LaunchAgentsDir()
	if got := f.rebuild(func(d *app.Deps) { d.BackgroundDir = dir }).BackgroundDir(); got != dir {
		t.Errorf("BackgroundDir() = %q, want %q", got, dir)
	}
}
