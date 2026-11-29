package inventory_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

var benchScanSink []domain.Skill

func BenchmarkScan(b *testing.B) {
	h := testsupport.NewHome(b)
	files := fsadapter.NewFileOps(h.Paths().Guard())
	dirs := fsadapter.NewScanner(h.Paths().Guard())
	agents, err := data.LoadAgents(h.Paths(), files)
	if err != nil {
		b.Fatalf("LoadAgents: %v", err)
	}
	git := fakes.NewGit()

	var lockEntries []domain.LockEntry
	agentDirs := []string{".claude/skills", ".codex/skills", ".pi/agent/skills", ".cursor/skills", ".kilo/skills"}

	// 24 active lock skills in store, linked across multiple harnesses.
	for i := range 24 {
		name := fmt.Sprintf("lock-skill-%02d", i)
		rel := ".agents/skills/" + name
		h.WriteFile(rel+"/SKILL.md", skillMD(name, fmt.Sprintf("Lock skill %02d description", i)))
		h.WriteFile(rel+"/docs/guide.md", "Guide content\n")
		tree, err := treehash.Dir(h.Path(rel))
		if err != nil {
			b.Fatalf("hash %s: %v", rel, err)
		}
		hash := tree.SHA
		if i%6 == 0 {
			// Simulate locally modified skill on disk.
			hash = zeroSHA
		}
		lockEntries = append(lockEntries, lockEntry(name, fmt.Sprintf("acme/repo-%02d", i%5), hash))

		// Link from 2-3 harnesses per skill.
		for j := range (i % 3) + 1 {
			agentDir := agentDirs[(i+j)%len(agentDirs)]
			up := "../../"
			if agentDir == ".pi/agent/skills" {
				up = "../../../"
			}
			h.Symlink(agentDir+"/"+name, up+".agents/skills/"+name)
		}
	}

	// 5 parked skills in OFF/ (4 lock-backed + 1 unreferenced).
	for i := range 4 {
		name := fmt.Sprintf("off-skill-%02d", i)
		rel := ".agents/skills/OFF/" + name
		h.WriteFile(rel+"/SKILL.md", skillMD(name, "Parked lock skill"))
		tree, err := treehash.Dir(h.Path(rel))
		if err != nil {
			b.Fatalf("hash %s: %v", rel, err)
		}
		lockEntries = append(lockEntries, lockEntry(name, "acme/off-repo", tree.SHA))
		h.Symlink(".pi/agent/skills/"+name, "../../../.agents/skills/"+name)
	}
	h.WriteFile(".agents/skills/OFF/parked-manual/SKILL.md", skillMD("parked-manual", "Manual parked"))
	h.WriteFile(".agents/skills/OFF/README.md", "# Parked skills\n")

	// 8 manual skills across store and harness directories.
	for i := range 4 {
		name := fmt.Sprintf("manual-store-%02d", i)
		h.WriteFile(".agents/skills/"+name+"/SKILL.md", skillMD(name, "Manual store skill"))
		h.Symlink(".claude/skills/"+name, "../../.agents/skills/"+name)
	}
	for i := range 4 {
		name := fmt.Sprintf("manual-harness-%02d", i)
		dir := agentDirs[i%len(agentDirs)]
		h.WriteFile(dir+"/"+name+"/SKILL.md", skillMD(name, "Manual harness skill"))
	}

	// 2 gentle-ai managed skills.
	h.WriteFile(".gentle-ai/state.json", `{"installed_agents":["claude-code","codex"],"components":["skills"]}`)
	for _, name := range []string{"go-testing", "work-unit-commits"} {
		h.WriteFile(".agents/skills/"+name+"/SKILL.md", gentleSkillMD(name))
		h.WriteFile(".claude/skills/"+name+"/SKILL.md", gentleSkillMD(name))
	}

	// 3 git clones (2 nested skills, 1 root skill).
	for i := range 3 {
		cloneRel := fmt.Sprintf(".claude/skills/clone-repo-%02d", i)
		if i == 2 {
			h.WriteFile(cloneRel+"/SKILL.md", skillMD(fmt.Sprintf("clone-root-%02d", i), "Clone root skill"))
		} else {
			skillName := fmt.Sprintf("clone-nested-%02d", i)
			h.WriteFile(cloneRel+"/skills/"+skillName+"/SKILL.md", skillMD(skillName, "Clone nested skill"))
		}
		h.Mkdir(cloneRel + "/.git/objects")
		realClone, err := filepath.EvalSymlinks(h.Path(cloneRel))
		if err != nil {
			b.Fatalf("EvalSymlinks %s: %v", cloneRel, err)
		}
		git.AddClone(realClone, ports.CloneStatus{
			Remote:   fmt.Sprintf("https://github.com/acme/clone-%02d.git", i),
			Branch:   "main",
			Upstream: "origin/main",
			Head:     fmt.Sprintf("%040d", i+1),
			Clean:    true,
		})
	}

	lock := fakes.NewSkillsLockStore(lockEntries...)
	deps := inventory.Deps{
		Paths:  h.Paths(),
		Agents: agents,
		Dirs:   dirs,
		Files:  files,
		Lock:   lock,
		Git:    git,
	}
	ctx := context.Background()

	// Warm sanity check outside timer.
	initial, err := inventory.Scan(ctx, deps, nil)
	if err != nil {
		b.Fatalf("initial Scan: %v", err)
	}
	if len(initial) < 30 {
		b.Fatalf("initial Scan returned %d skills, want >= 30", len(initial))
	}

	b.ReportAllocs()
	for b.Loop() {
		skills, err := inventory.Scan(ctx, deps, nil)
		if err != nil {
			b.Fatal(err)
		}
		benchScanSink = skills
	}
}
