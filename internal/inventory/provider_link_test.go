package inventory_test

import (
	"context"
	"slices"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// scanHome scans h with the lock entries given and returns every skill as
// "<id> <state>", sorted, next to the skills themselves.
func scanHome(t *testing.T, h *testsupport.Home, git *fakes.Git, entries ...domain.LockEntry) ([]string, []domain.Skill) {
	t.Helper()
	guard := h.Paths().Guard()
	skills, err := inventory.Scan(context.Background(), inventory.Deps{
		Paths: h.Paths(), Agents: testAgents, Dirs: fsadapter.NewScanner(guard),
		Files: fsadapter.NewFileOps(guard), Lock: fakes.NewSkillsLockStore(entries...), Git: git,
	}, nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	got := []string{}
	for _, s := range skills {
		got = append(got, s.ID+" "+string(s.State))
	}
	slices.Sort(got)
	return got, skills
}

// A link into a provider folder shows the provider's skill, so it is left out
// like the folder itself, whichever directory holds the link (S10,
// docs/design-v2.md section 11: the exclusions cover aliases).
func TestScanLeavesOutLinksIntoProviderFolders(t *testing.T) {
	tests := []struct {
		name, link, target, folder string
	}{
		{"codex system skill from the store", ".agents/skills/linked", "../../.codex/skills/.system/linked", ".codex/skills/.system/linked"},
		{"codex system skill from another harness", ".claude/skills/linked", "../../.codex/skills/.system/linked", ".codex/skills/.system/linked"},
		{"under another name", ".claude/skills/renamed", "../../.cursor/skills-cursor/linked", ".cursor/skills-cursor/linked"},
		{"claude plugin", ".pi/agent/skills/linked", "../../../.claude/plugins/cache/m/linked", ".claude/plugins/cache/m/linked"},
		{"claude.ai skill", ".codex/skills/linked", "../../.claude/skills/synced/ab12/linked", ".claude/skills/synced/ab12/linked"},
		{"antigravity scratch", ".codex/skills/linked", "../../.gemini/antigravity-cli/brain/abc/scratch/linked", ".gemini/antigravity-cli/brain/abc/scratch/linked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := testsupport.NewHome(t)
			h.WriteFile(tt.folder+"/SKILL.md", skillMD("linked", "Provider"))
			h.Symlink(tt.link, tt.target)
			h.WriteFile(".agents/skills/mine/SKILL.md", skillMD("mine", "Mine"))
			h.Symlink(".claude/skills/mine", "../../.agents/skills/mine")

			got, skills := scanHome(t, h, fakes.NewGit())
			if want := []string{"dir:.agents/skills/mine no_origin"}; !slices.Equal(got, want) {
				t.Fatalf("skills = %v, want %v", got, want)
			}
			if n := len(skills[0].Locations); n != 2 {
				t.Errorf("mine has %d locations, want its folder and its link: %+v", n, skills[0].Locations)
			}
		})
	}
}

// A chain of links counts by where it ends.
func TestScanLeavesOutAChainOfLinksIntoAProviderFolder(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".codex/skills/.system/linked/SKILL.md", skillMD("linked", "Provider"))
	h.Symlink(".agents/skills/linked", "../../.codex/skills/.system/linked")
	h.Symlink(".claude/skills/linked", "../../.agents/skills/linked")

	if got, _ := scanHome(t, h, fakes.NewGit()); len(got) != 0 {
		t.Errorf("skills = %v, want none", got)
	}
}

// A clone inside a provider folder does not become a skill through a link.
func TestScanLeavesOutALinkToACloneInAProviderFolder(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".claude/plugins/market/SKILL.md", skillMD("market", "Plugin"))
	h.Mkdir(".claude/plugins/market/.git")
	h.Symlink(".codex/skills/market", "../../.claude/plugins/market")
	f := &fixture{home: h, git: fakes.NewGit()}
	f.git.AddClone(f.realPath(t, ".claude/plugins/market"), ports.CloneStatus{
		Remote: "https://github.com/owner/market.git", Branch: "main", Upstream: "origin/main", Head: zeroSHA, Clean: true,
	})

	if got, _ := scanHome(t, h, f.git); len(got) != 0 {
		t.Errorf("skills = %v, want none", got)
	}
}

// The exclusion never hides a lock entry, nor takes its folder for missing
// (docs/design.md section 2: a lock skill whose store entry resolves outside
// the store is listed).
func TestScanKeepsALockSkillLinkedIntoAProviderFolder(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".codex/skills/.system/linked/SKILL.md", skillMD("linked", "Provider"))
	h.Symlink(".agents/skills/linked", "../../.codex/skills/.system/linked")

	got, skills := scanHome(t, h, fakes.NewGit(), lockEntry("linked", "owner/linked", zeroSHA))
	if want := []string{"lock:linked unchecked"}; !slices.Equal(got, want) {
		t.Fatalf("skills = %v, want %v", got, want)
	}
	if l := skills[0].Locations; len(l) != 1 || l[0].Path != h.Path(".agents/skills/linked") || l[0].Kind != domain.LocationSymlink {
		t.Errorf("locations = %+v, want only the store link", l)
	}
}
