package app_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// lockDir removes every permission of the directory until the test ends.
func lockDir(t *testing.T, dir string) (unlock func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	unlock = func() { _ = os.Chmod(dir, 0o755) }
	t.Cleanup(unlock)
	return unlock
}

func unreadPaths(w []app.ReadWarning) []string {
	var out []string
	for _, x := range w {
		out = append(out, x.Path)
	}
	return out
}

func TestInventoryKeepsTheOtherSkillsWhenADirectoryIsUnreadable(t *testing.T) {
	m := newMachine(t)
	codex := m.h.Path(".codex/skills")
	lockDir(t, codex)

	inv, err := m.app.Inventory(context.Background())
	if err != nil {
		t.Fatalf("Inventory: %v", err)
	}
	var names []string
	for _, s := range inv.Skills {
		names = append(names, s.Name)
	}
	if !slices.Contains(names, "archify") {
		t.Errorf("a skill of a readable directory was lost: %v", names)
	}
	if slices.Contains(names, "brainstorming") {
		t.Error("a skill of the unreadable directory was listed")
	}
	if !slices.Contains(unreadPaths(inv.Unread), codex) {
		t.Errorf("Unread = %v, want %s", unreadPaths(inv.Unread), codex)
	}
	skills, err := m.app.Skills(context.Background())
	if err != nil || len(skills) != len(inv.Skills) {
		t.Errorf("Skills = %d, %v; want the same %d skills and no error", len(skills), err, len(inv.Skills))
	}
}

func TestInventoryOfAReadableMachineHasNoWarnings(t *testing.T) {
	m := newMachine(t)
	inv, err := m.app.Inventory(context.Background())
	if err != nil || len(inv.Unread) != 0 {
		t.Errorf("Inventory = %v, %v; want no warnings", unreadPaths(inv.Unread), err)
	}
}

func TestOverviewOffersNothingAndNamesTheUnreadDirectory(t *testing.T) {
	m := newMachine(t)
	codex := m.h.Path(".codex/skills")
	before, err := m.app.Overview(bg)
	must(t, err)
	if len(before.Unread) != 0 {
		t.Fatalf("a readable machine has warnings: %v", unreadPaths(before.Unread))
	}
	lockDir(t, codex)

	ov, err := m.app.Overview(bg)
	if err != nil {
		t.Fatalf("an unreadable directory must not fail Overview: %v", err)
	}
	if !slices.Contains(unreadPaths(ov.Unread), codex) {
		t.Errorf("Unread = %v, want %s", unreadPaths(ov.Unread), codex)
	}
	for id, a := range ov.Actions {
		if a.Remove || a.Disable || a.RemoveGroup || len(a.Unlink) > 0 || a.LinkIn != "" {
			t.Errorf("%s offers an action over an incomplete observation: %+v", id, a)
		}
	}
	if len(ov.Repairable) != 0 {
		t.Errorf("Repairable = %v, want none", ov.Repairable)
	}
	if len(ov.Actions) == 0 {
		t.Error("the skills that were read have no row")
	}
}

func TestPlanningRefusesWhenADirectoryIsUnreadable(t *testing.T) {
	m := newMachine(t)
	before := m.hash()
	unlock := lockDir(t, m.h.Path(".codex/skills"))
	for name, plan := range map[string]func() error{
		"disable":   func() error { _, err := m.app.PlanDisable(bg, "archify"); return err },
		"remove":    func() error { _, err := m.app.PlanRemove(bg, "archify"); return err },
		"unlink":    func() error { _, err := m.app.PlanUnlink(bg, "archify", "claude-code"); return err },
		"link":      func() error { _, err := m.app.PlanLink(bg, "archify", "pi"); return err },
		"adopt-off": func() error { _, err := m.app.PlanAdoptOff(bg); return err },
	} {
		err := plan()
		var re *app.RefusalError
		if !errors.Is(err, app.ErrUnreadable) || !errors.As(err, &re) || len(re.Related) == 0 {
			t.Errorf("%s = %v, want an ErrUnreadable refusal naming what was not read", name, err)
		}
		if errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: an unread directory looks like a missing one: %v", name, err)
		}
	}
	unlock()
	if m.hash() != before {
		t.Error("planning changed the machine")
	}
}

func TestApplyingRefusesWhenADirectoryBecameUnreadable(t *testing.T) {
	m := newMachine(t)
	p, err := m.app.PlanDisable(bg, "archify")
	must(t, err)
	if p.PlanID == "" {
		t.Fatal("the plan has no id")
	}
	before := m.hash()
	unlock := lockDir(t, m.h.Path(".codex/skills"))

	_, err = m.app.ApplyPlan(bg, p.Request, p.PlanID)
	if !errors.Is(err, app.ErrUnreadable) {
		t.Fatalf("ApplyPlan = %v, want an ErrUnreadable refusal", err)
	}
	unlock()
	if m.hash() != before {
		t.Error("a refused apply changed the machine")
	}
	if got := m.persisted(); len(got.Parked) != 0 {
		t.Errorf("a refused apply recorded %v", got.Parked)
	}
}

// A plan that does not observe the whole machine but reads one directory
// (enable reads the store) fails closed on that directory.
func TestEnablingDoesNotActOnAnUnreadableStore(t *testing.T) {
	m := newMachine(t)
	p, err := m.app.PlanDisable(bg, "archify")
	must(t, err)
	m.apply(p)
	lockDir(t, m.h.Path(".agents/skills"))
	before := m.persisted()

	_, err = m.app.PlanEnable(bg, "archify")
	if err == nil {
		t.Fatal("PlanEnable over an unreadable store succeeded")
	}
	if !errors.Is(err, app.ErrUnreadable) && !errors.Is(err, fs.ErrPermission) {
		t.Errorf("PlanEnable = %v, want a refusal or a permission error", err)
	}
	if got := m.persisted(); len(got.Parked) != len(before.Parked) {
		t.Error("a refused enable changed the state")
	}
}

func TestDoctorReportNamesWhatItCouldNotRead(t *testing.T) {
	m := newMachine(t)
	codex := m.h.Path(".codex/skills")
	lockDir(t, codex)
	rep, err := m.app.DoctorReport(bg)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(unreadPaths(rep.Unread), codex) {
		t.Errorf("Unread = %v, want %s", unreadPaths(rep.Unread), codex)
	}
	findings, err := m.app.Doctor(bg)
	if err != nil || len(findings) != len(rep.Findings) {
		t.Errorf("Doctor = %d findings, %v; want %d", len(findings), err, len(rep.Findings))
	}
}

func TestDashboardCarriesTheWarnings(t *testing.T) {
	m := newMachine(t)
	codex := m.h.Path(".codex/skills")
	lockDir(t, codex)
	snap, err := m.app.LoadDashboard(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(unreadPaths(snap.Unread), codex) {
		t.Errorf("Unread = %v, want %s", unreadPaths(snap.Unread), codex)
	}
	if !slices.ContainsFunc(snap.Skills, func(s domain.Skill) bool { return s.Name == "archify" }) {
		t.Error("the readable skills are missing from the dashboard")
	}
}

type incompleteScanner struct{ calls int }

func (s *incompleteScanner) Scan(dir string) ([]ports.DirEntry, error) {
	s.calls++
	return []ports.DirEntry{{Name: "kept", Path: dir + "/kept"}}, &ports.IncompleteScanError{
		Dir: dir, Unreadable: []ports.Unreadable{{Path: dir + "/lost", Vanished: true}},
	}
}

// The memo answers a repeated listing with the same entries and the same
// warning, so a planner sees what it would see without the memo.
func TestScanMemoKeepsTheWarningOfAnIncompleteListing(t *testing.T) {
	inner := &incompleteScanner{}
	memo := app.NewScanMemoForTest(inner)
	for i := range 2 {
		entries, err := memo.Scan("/d")
		ie := &ports.IncompleteScanError{}
		if !errors.As(err, &ie) || len(ie.Unreadable) != 1 || ie.Unreadable[0].Path != "/d/lost" || !ie.Unreadable[0].Vanished {
			t.Fatalf("listing %d: err = %v, want the warning of the scanner", i, err)
		}
		if errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("listing %d: the warning looks like a missing directory", i)
		}
		if len(entries) != 1 || entries[0].Name != "kept" {
			t.Fatalf("listing %d: entries = %+v", i, entries)
		}
	}
	if inner.calls != 1 {
		t.Errorf("the scanner was called %d times, want 1", inner.calls)
	}
}

// lockFile removes every permission of the file until the test ends.
func lockFile(t *testing.T, file string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(file, 0o644) })
}

func TestAnUnreadableFileInASkillFolderKeepsTheOverview(t *testing.T) {
	m := newMachine(t)
	p := m.h.Path(".claude/skills/humanizer/ref.md")
	must(t, os.WriteFile(p, []byte("x"), 0o644))
	lockFile(t, p)
	folder := m.h.Path(".claude/skills/humanizer")

	ov, err := m.app.Overview(bg)
	if err != nil {
		t.Fatalf("Overview: %v", err)
	}
	if !slices.Contains(unreadPaths(ov.Unread), folder) {
		t.Errorf("Unread = %v, want %s", unreadPaths(ov.Unread), folder)
	}
	if len(ov.Actions) == 0 {
		t.Error("the skills that were read have no row")
	}
	if _, err := m.app.PlanDisable(bg, "archify"); !errors.Is(err, app.ErrUnreadable) {
		t.Errorf("PlanDisable = %v, want an ErrUnreadable refusal", err)
	}
	rep, err := m.app.DoctorReport(bg)
	if err != nil || !slices.Contains(unreadPaths(rep.Unread), folder) {
		t.Errorf("DoctorReport = %v, %v; want %s unread", unreadPaths(rep.Unread), err, folder)
	}
}

func TestAnUnreadableSkillMDKeepsTheOtherSkills(t *testing.T) {
	for name, gentle := range map[string]bool{"without gentle-ai state": false, "with gentle-ai state": true} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			if gentle {
				m.h.WriteFile(".gentle-ai/state.json", `{"components":["skills"]}`)
			}
			lockFile(t, m.h.Path(".claude/skills/humanizer/SKILL.md"))
			inv, err := m.app.Inventory(bg)
			if err != nil {
				t.Fatalf("Inventory: %v", err)
			}
			if !slices.ContainsFunc(inv.Skills, func(s domain.Skill) bool { return s.Name == "archify" }) {
				t.Error("the other skills were lost")
			}
			if !slices.Contains(unreadPaths(inv.Unread), m.h.Path(".claude/skills/humanizer")) {
				t.Errorf("Unread = %v, want the humanizer folder", unreadPaths(inv.Unread))
			}
			if _, err := m.app.Overview(bg); err != nil {
				t.Errorf("Overview: %v", err)
			}
		})
	}
}
