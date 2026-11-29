package graph_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

var benchGraphSink graph.Graph

func BenchmarkBuild(b *testing.B) {
	h := testsupport.NewHome(b)
	files := fsadapter.NewFileOps(h.Paths().Guard())
	dirs := fsadapter.NewScanner(h.Paths().Guard())
	agents, err := data.LoadAgents(h.Paths(), files)
	if err != nil {
		b.Fatalf("LoadAgents: %v", err)
	}
	harnesses, err := data.LoadHarnesses(h.Paths(), files)
	if err != nil {
		b.Fatalf("LoadHarnesses: %v", err)
	}
	profiles, err := data.DiagnosticProfiles()
	if err != nil {
		b.Fatalf("DiagnosticProfiles: %v", err)
	}
	git := fakes.NewGit()

	var lockEntries []domain.LockEntry
	harnessDirs := []string{".claude/skills", ".codex/skills", ".pi/agent/skills", ".cursor/skills", ".gemini/skills"}

	for i := range 25 {
		name := fmt.Sprintf("skill-%02d", i)
		rel := ".agents/skills/" + name
		h.WriteFile(rel+"/SKILL.md", fmt.Sprintf("---\nname: %s\ndescription: Skill %02d\n---\n# %s\n", name, i, name))
		tree, err := treehash.Dir(h.Path(rel))
		if err != nil {
			b.Fatalf("hash %s: %v", rel, err)
		}
		lockEntries = append(lockEntries, domain.LockEntry{
			Name:            name,
			Source:          fmt.Sprintf("acme/skills-%02d", i%4),
			SourceType:      "github",
			SkillPath:       "skills/" + name + "/SKILL.md",
			SkillFolderHash: tree.SHA,
		})
		for j := range (i % 3) + 1 {
			dir := harnessDirs[(i+j)%len(harnessDirs)]
			up := "../../"
			if dir == ".pi/agent/skills" {
				up = "../../../"
			}
			h.Symlink(dir+"/"+name, up+".agents/skills/"+name)
		}
	}

	// Alias link inside store.
	h.Symlink(".agents/skills/alias-skill-00", "skill-00")
	h.Symlink(".claude/skills/alias-skill-00", "../../.agents/skills/alias-skill-00")

	// Parked OFF/ skills + broken links.
	for i := range 4 {
		name := fmt.Sprintf("off-skill-%02d", i)
		rel := ".agents/skills/OFF/" + name
		h.WriteFile(rel+"/SKILL.md", fmt.Sprintf("---\nname: %s\ndescription: Parked\n---\n", name))
		tree, err := treehash.Dir(h.Path(rel))
		if err != nil {
			b.Fatalf("hash %s: %v", rel, err)
		}
		lockEntries = append(lockEntries, domain.LockEntry{
			Name:            name,
			Source:          "acme/off",
			SourceType:      "github",
			SkillPath:       "skills/" + name + "/SKILL.md",
			SkillFolderHash: tree.SHA,
		})
		h.Symlink(".kiro/skills/"+name, "../../.agents/skills/"+name)
	}

	// Manual skills and duplicates across harnesses.
	for i := range 8 {
		name := fmt.Sprintf("manual-%02d", i)
		dir := harnessDirs[i%len(harnessDirs)]
		h.WriteFile(dir+"/"+name+"/SKILL.md", fmt.Sprintf("---\nname: %s\ndescription: Manual %02d\n---\n", name, i))
	}

	// One plugin clone with nested skill.
	cloneRel := ".claude/skills/plugin-clone"
	h.WriteFile(cloneRel+"/.claude-plugin/plugin.json", `{"name":"plugin-clone"}`)
	h.WriteFile(cloneRel+"/skills/nested-plugin-skill/SKILL.md", "---\nname: nested-plugin-skill\ndescription: Plugin\n---\n")
	h.Mkdir(cloneRel + "/.git/objects")
	realClone, err := filepath.EvalSymlinks(h.Path(cloneRel))
	if err != nil {
		b.Fatalf("EvalSymlinks: %v", err)
	}
	git.AddClone(realClone, ports.CloneStatus{
		Remote:   "https://github.com/acme/plugin-clone.git",
		Branch:   "main",
		Upstream: "origin/main",
		Head:     "1111111111111111111111111111111111111111",
		Clean:    true,
	})

	skills, err := inventory.Scan(context.Background(), inventory.Deps{
		Paths:  h.Paths(),
		Agents: agents,
		Dirs:   dirs,
		Files:  files,
		Lock:   fakes.NewSkillsLockStore(lockEntries...),
		Git:    git,
	}, nil)
	if err != nil {
		b.Fatalf("inventory.Scan: %v", err)
	}

	deps := graph.Deps{
		Paths:     h.Paths(),
		Harnesses: harnesses,
		Profiles:  profiles,
		Inventory: skills,
		Dirs:      dirs,
		Files:     files,
		Links:     osLinks{},
	}

	b.ReportAllocs()
	for b.Loop() {
		g, err := graph.Build(deps)
		if err != nil {
			b.Fatal(err)
		}
		benchGraphSink = g
	}
}
