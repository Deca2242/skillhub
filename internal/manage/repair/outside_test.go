package repair_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/doctor"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/manage/repair"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

const (
	linkedKey     = "linked-skill"
	linkedFinding = "lock_entry_without_folder:lock:" + linkedKey
)

// lockLinked adds the lock entry of linkedKey to the lock.
func (m *machine) lockLinked() {
	m.t.Helper()
	m.writeLock(append(slices.Clone(m.entries), domain.LockEntry{Name: linkedKey, Source: "owner/linked", SourceType: "github",
		SourceURL: "https://github.com/owner/linked.git", SkillPath: "skills/linked-skill/SKILL.md",
		SkillFolderHash: "2222222222222222222222222222222222222222"}))
}

// TestALockEntryLinkedOutsideTheRootsIsNeverParked: the store entry of a lock
// skill is a link that leaves the known roots, which skillhub does not follow.
// Whatever is or is not at its end was not checked (docs/design-v3.md, rule
// R6), so only the link is reported, and neither parking the entry nor
// installing over the link is offered or planned, even when asked directly.
func TestALockEntryLinkedOutsideTheRootsIsNeverParked(t *testing.T) {
	const entry = ".agents/skills/" + linkedKey
	tests := []struct {
		name  string
		setup func(m *machine)
		link  string // the reported link, home-relative
	}{
		{"to a working skill", func(m *machine) {
			m.h.WriteFile("dotfiles/linked/SKILL.md", graphtest.SkillMD(linkedKey, "kept in dotfiles"))
			m.h.Symlink(entry, "../../dotfiles/linked")
		}, entry},
		{"to a working skill out of the home", func(m *machine) {
			dir := m.t.TempDir()
			must(m.t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(graphtest.SkillMD(linkedKey, "elsewhere")), 0o644))
			m.h.Symlink(entry, dir)
		}, entry},
		{"through a link of a harness", func(m *machine) {
			m.h.WriteFile("dotfiles/linked/SKILL.md", graphtest.SkillMD(linkedKey, "kept in dotfiles"))
			m.h.Symlink(".claude/skills/"+linkedKey, "../../dotfiles/linked")
			m.h.Symlink(entry, "../../.claude/skills/"+linkedKey)
		}, entry},
		{"to a target that does not exist", func(m *machine) {
			m.h.Symlink(entry, "../../dotfiles/not-mounted")
		}, entry},
		{"to a folder without SKILL.md", func(m *machine) {
			m.h.WriteFile("dotfiles/linked/README.md", "empty")
			m.h.Symlink(entry, "../../dotfiles/linked")
		}, entry},
		{"from OFF", func(m *machine) {
			m.h.WriteFile("dotfiles/linked/SKILL.md", graphtest.SkillMD(linkedKey, "kept in dotfiles"))
			m.h.Symlink(".agents/skills/OFF/"+linkedKey, "../../../dotfiles/linked")
		}, ".agents/skills/OFF/" + linkedKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMachine(t)
			m.lockLinked()
			// What a user could have seen before the link was there.
			ghost := m.finding(linkedFinding)
			tt.setup(m)
			before := m.snap()

			if m.reports(linkedFinding) {
				t.Errorf("Doctor reports %s", linkedFinding)
			}
			outside := m.finding("link_outside_roots:" + tt.link)
			for _, f := range []doctor.Finding{outside, ghost} {
				offer, err := m.planner().Repairs(m.graph(), f)
				must(t, err)
				if len(offer.Repairs) != 0 || offer.Reason != repair.ReasonLinkOutsideRoots {
					t.Errorf("Repairs(%s) = %+v, want none because the link leaves the roots", f.ID, offer)
				}
			}
			for _, k := range []repair.Kind{repair.ParkEntry, repair.Reinstall} {
				if pr, err := m.planner().Plan(ghost, k, repair.Options{}); !errors.Is(err, repair.ErrStale) || len(pr.Plan.Steps) != 0 || pr.Reinstall != nil {
					t.Errorf("Plan(%s, %s) = %+v, %v, want ErrStale and no plan", ghost.ID, k, pr, err)
				}
				if pr, err := m.planner().Plan(outside, k, repair.Options{}); !errors.Is(err, repair.ErrNotOffered) || len(pr.Plan.Steps) != 0 || pr.Reinstall != nil {
					t.Errorf("Plan(%s, %s) = %+v, %v, want ErrNotOffered and no plan", outside.ID, k, pr, err)
				}
			}
			m.noWrite(before)
		})
	}
}

// TestALockEntryWithoutAFolderIsStillParked: where the absence was checked,
// the entry gets both repairs, whatever else is in the store.
func TestALockEntryWithoutAFolderIsStillParked(t *testing.T) {
	const entry = ".agents/skills/" + linkedKey
	tests := []struct {
		name  string
		setup func(m *machine)
	}{
		{"nothing at its path", func(*machine) {}},
		{"a broken link inside the known roots", func(m *machine) { m.h.Symlink(entry, "../../.claude/skills/nowhere") }},
		{"a folder without SKILL.md", func(m *machine) { m.h.WriteFile(entry+"/README.md", "empty") }},
		{"a gentle-ai copy in a harness only", func(m *machine) {
			m.h.WriteFile(".claude/skills/linked-skill/SKILL.md", "---\nname: linked-skill\nmetadata:\n  author: gentleman-programming\n---\n")
		}},
		{"a loose file", func(m *machine) { m.h.WriteFile(entry, "text") }},
		{"another entry linked outside", func(m *machine) { m.h.Symlink(entry+"-2", "../../dotfiles/linked") }},
		{"a harness link that leaves the roots", func(m *machine) {
			m.h.Symlink(".claude/skills/"+linkedKey, "../../dotfiles/linked")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMachine(t)
			m.lockLinked()
			tt.setup(m)
			f := m.finding(linkedFinding)
			offer, err := m.planner().Repairs(m.graph(), f)
			must(t, err)
			if !slices.Equal(offer.Repairs, []repair.Kind{repair.ParkEntry, repair.Reinstall}) || offer.Reason != repair.ReasonNone {
				t.Errorf("Repairs() = %+v, want park_entry and reinstall", offer)
			}
			before := m.snap()
			re, err := m.planner().Plan(f, repair.Reinstall, repair.Options{})
			if err != nil || re.Reinstall == nil || re.Reinstall.Key != linkedKey {
				t.Errorf("Plan(reinstall) = %+v, %v, want the origin of the entry", re, err)
			}
			pr, err := m.planner().Plan(f, repair.ParkEntry, repair.Options{})
			must(t, err)
			if got := kinds(pr.Plan); !slices.Equal(got, []engine.StepKind{engine.StepLockPark}) {
				t.Errorf("steps = %v, want only parking the entry", got)
			}
			m.roundTrip(pr, linkedFinding, before)
		})
	}
}

// TestALockEntryOfAForeignFolderIsNeverParked: the folder of the lock entry is
// there, and another tool manages it. Doctor does not call it missing, and
// neither repair is offered or planned, even over a finding seen before.
func TestALockEntryOfAForeignFolderIsNeverParked(t *testing.T) {
	const entry = ".agents/skills/" + linkedKey
	gentle := "---\nname: linked-skill\nmetadata:\n  author: gentleman-programming\n---\n"
	plugin := func(m *machine, dir string) {
		m.h.WriteFile(dir+"/SKILL.md", graphtest.SkillMD(linkedKey, "of a plugin"))
		m.h.WriteFile(dir+"/.claude-plugin/plugin.json", "{}")
	}
	tests := []struct {
		name   string
		setup  func(m *machine)
		reason repair.Reason
	}{
		{"gentle-ai", func(m *machine) { m.h.WriteFile(entry+"/SKILL.md", gentle) }, repair.ReasonManagedByGentleAI},
		{"gentle-ai through a link", func(m *machine) {
			m.h.WriteFile(".claude/skills/linked-skill/SKILL.md", gentle)
			m.h.Symlink(entry, "../../.claude/skills/linked-skill")
		}, repair.ReasonManagedByGentleAI},
		{"a plugin", func(m *machine) { plugin(m, entry) }, repair.ReasonForeignZone},
		{"a plugin in OFF", func(m *machine) { plugin(m, ".agents/skills/OFF/"+linkedKey) }, repair.ReasonForeignZone},
		{"a provider folder through a link", func(m *machine) {
			m.h.WriteFile(".claude/skills/synced/linked-skill/SKILL.md", graphtest.SkillMD(linkedKey, "synced"))
			m.h.Symlink(entry, "../../.claude/skills/synced/linked-skill")
		}, repair.ReasonForeignZone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMachine(t)
			m.lockLinked()
			ghost := m.finding(linkedFinding)
			tt.setup(m)
			before := m.snap()

			if m.reports(linkedFinding) {
				t.Errorf("Doctor reports %s", linkedFinding)
			}
			offer, err := m.planner().Repairs(m.graph(), ghost)
			must(t, err)
			if len(offer.Repairs) != 0 || offer.Reason != tt.reason {
				t.Errorf("Repairs() = %+v, want none because of %s", offer, tt.reason)
			}
			for _, k := range []repair.Kind{repair.ParkEntry, repair.Reinstall} {
				if pr, err := m.planner().Plan(ghost, k, repair.Options{}); !errors.Is(err, repair.ErrStale) || len(pr.Plan.Steps) != 0 || pr.Reinstall != nil {
					t.Errorf("Plan(%s) = %+v, %v, want ErrStale and no plan", k, pr.Plan.Steps, err)
				}
			}
			m.noWrite(before)
		})
	}
}
