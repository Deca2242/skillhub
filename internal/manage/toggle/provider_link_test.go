package toggle_test

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/manage/toggle"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// TestLinkingNeverCreatesALinkInAProviderZone: a store skill named like a
// provider folder of the link directory is not linked there, even when the
// provider folder is not on disk yet.
func TestLinkingNeverCreatesALinkInAProviderZone(t *testing.T) {
	m := newMachine(t)
	must(t, os.RemoveAll(m.h.Path(".claude/skills/synced")))
	m.h.WriteFile(".agents/skills/synced/SKILL.md", graphtest.SkillMD("synced", "a skill with a provider's name"))
	world, st := m.world(), m.state()

	pr, err := m.planner().Link(m.graph(), "synced", "claude-code")

	if !errors.Is(err, toggle.ErrForeignZone) {
		t.Errorf("Link(synced) = %+v, %v, want ErrForeignZone", pr.Preview.Skills, err)
	}
	noWrite(t, m, world, st)
}

// TestEnablingDoesNotCreateARecordedLinkInAProviderZone: a disabled skill
// whose record holds a link in a provider zone is still enabled; that link
// alone is left out, and the preview says so.
func TestEnablingDoesNotCreateARecordedLinkInAProviderZone(t *testing.T) {
	for _, onDisk := range []bool{false, true} {
		name := "without the provider folder"
		if onDisk {
			name = "with the provider folder"
		}
		t.Run(name, func(t *testing.T) {
			const key = "find-skills"
			m := newMachine(t)
			dis, err := m.planner().Disable(m.graph(), key)
			must(t, err)
			m.apply(dis)

			zone := m.h.Path(".claude/skills/synced")
			if !onDisk {
				must(t, os.RemoveAll(zone))
			}
			// The record an earlier link in the zone left.
			bad := domain.LinkRecord{Path: zone, Target: "../../.agents/skills/" + key}
			if onDisk {
				bad.Path = zone + "/" + key
				bad.Target = "../../../.agents/skills/" + key
			}
			st := m.state()
			parked := st.Parked[key]
			good := slices.Clone(parked.Links)
			if len(good) == 0 {
				t.Fatal("the fixture skill has no link to restore")
			}
			parked.Links = append(parked.Links, bad)
			st.Parked[key] = parked
			must(t, statefile.New(m.p).Save(st))

			pr, err := m.planner().Enable(key)
			must(t, err)
			if !slices.Equal(pr.Preview.Kept, []string{bad.Path}) {
				t.Errorf("Kept = %v, want %s", pr.Preview.Kept, bad.Path)
			}
			var created []string
			for _, l := range pr.Preview.Skills[0].CreatedLinks {
				created = append(created, l.Path)
			}
			if len(created) != len(good) || slices.Contains(created, bad.Path) {
				t.Errorf("CreatedLinks = %v, want only %v", created, good)
			}
			m.apply(pr)

			if exists(t, bad.Path) {
				t.Error("the link in the provider zone was created")
			}
			if !exists(t, m.h.Path(".agents/skills/"+key+"/SKILL.md")) {
				t.Error("the skill was not enabled")
			}
			for _, l := range good {
				if got := readlink(t, l.Path); got != l.Target {
					t.Errorf("link %s = %q, want %q", l.Path, got, l.Target)
				}
			}
			if _, ok := m.state().Parked[key]; ok {
				t.Error("the skill is still parked")
			}
		})
	}
}
