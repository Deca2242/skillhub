package graph_test

import (
	"context"
	iofs "io/fs"
	"path/filepath"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

type countingFileReader struct {
	inner     ports.FileOps
	skillRead map[string]int
}

func (c *countingFileReader) ReadRegularFile(path string, limit int64) ([]byte, error) {
	return c.inner.ReadRegularFile(path, limit)
}

func (c *countingFileReader) ReadFile(path string) ([]byte, error) {
	if filepath.Base(path) == "SKILL.md" {
		c.skillRead[filepath.Clean(path)]++
	}
	return c.inner.ReadFile(path)
}

func (c *countingFileReader) Mode(path string) (iofs.FileMode, error) {
	return c.inner.Mode(path)
}

func (c *countingFileReader) Exists(path string) (bool, error) {
	return c.inner.Exists(path)
}

func TestBuildReusesInventoryHashesAndCachesFrontmatter(t *testing.T) {
	h := testsupport.NewHome(t)
	entries := graphtest.Machine(h)
	// Enable gentle-ai skill management and add a gentle-ai managed folder so
	// zone() and observe() both inspect frontmatter for folders.
	h.WriteFile(".gentle-ai/state.json", `{"components":["skills"]}`)
	h.WriteFile(".claude/skills/gentle-one/SKILL.md", "---\nname: gentle-one\nmetadata:\n  author: gentleman-programming\n---\n")

	git := fakes.NewGit()
	clone, err := filepath.EvalSymlinks(h.Path(graphtest.KarpathyClone))
	if err != nil {
		t.Fatal(err)
	}
	git.AddClone(clone, ports.CloneStatus{
		Remote: "https://github.com/multica-ai/andrej-karpathy-skills.git", Branch: "main",
		Upstream: "origin/main", Head: "1111111111111111111111111111111111111111", Clean: true,
	})

	files := fsadapter.NewFileOps(h.Paths().Guard())
	dirs := fsadapter.NewScanner(h.Paths().Guard())
	agents, err := data.LoadAgents(h.Paths(), files)
	if err != nil {
		t.Fatal(err)
	}
	harnesses, err := data.LoadHarnesses(h.Paths(), files)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := data.DiagnosticProfiles()
	if err != nil {
		t.Fatal(err)
	}

	skills, err := inventory.Scan(context.Background(), inventory.Deps{
		Paths: h.Paths(), Agents: agents, Dirs: dirs, Files: files,
		Lock: fakes.NewSkillsLockStore(entries...), Git: git,
	}, nil)
	if err != nil {
		t.Fatalf("inventory.Scan: %v", err)
	}

	// Reference build with HashDir active.
	want, err := graph.Build(graph.Deps{
		Paths: h.Paths(), Harnesses: harnesses, Profiles: profiles, Inventory: skills,
		Dirs: dirs, Files: files, Links: osLinks{},
	})
	if err != nil {
		t.Fatalf("reference graph.Build: %v", err)
	}

	var hashedDirs []string
	countingFiles := &countingFileReader{
		inner:     files,
		skillRead: map[string]int{},
	}
	got, err := graph.Build(graph.Deps{
		Paths:     h.Paths(),
		Harnesses: harnesses,
		Profiles:  profiles,
		Inventory: skills,
		Dirs:      dirs,
		Files:     countingFiles,
		Links:     osLinks{},
		HashDir: func(dir string) (treehash.Tree, error) {
			hashedDirs = append(hashedDirs, dir)
			return treehash.Dir(dir)
		},
	})
	if err != nil {
		t.Fatalf("graph.Build: %v", err)
	}

	// Only folders absent from Inventory (such as diagnostic profile roots like
	// .claude-omni/skills/) should call HashDir; every inventory skill's folder
	// must reuse its ContentTreeSHA without calling HashDir.
	omniPrefix := h.Path(".claude-omni/skills")
	realOmniPrefix, err := filepath.EvalSymlinks(omniPrefix)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range hashedDirs {
		if !strings.HasPrefix(dir, omniPrefix) && !strings.HasPrefix(dir, realOmniPrefix) {
			t.Errorf("HashDir called for inventory-scanned dir %s; want reuse of ContentTreeSHA", dir)
		}
	}
	for p, count := range countingFiles.skillRead {
		if count > 1 {
			t.Errorf("SKILL.md at %s read %d times in one graph.Build; want <= 1", p, count)
		}
	}

	if len(got.Skills) != len(want.Skills) || len(got.Folders) != len(want.Folders) {
		t.Fatalf("cached graph differs in size: got (%d skills, %d folders), want (%d, %d)",
			len(got.Skills), len(got.Folders), len(want.Skills), len(want.Folders))
	}
	for i := range want.Folders {
		if got.Folders[i].Path != want.Folders[i].Path ||
			got.Folders[i].TreeSHA != want.Folders[i].TreeSHA ||
			got.Folders[i].Name != want.Folders[i].Name {
			t.Errorf("folder[%d] mismatch:\n got: %+v\nwant: %+v", i, got.Folders[i], want.Folders[i])
		}
	}
	for i := range want.Skills {
		if got.Skills[i].ID != want.Skills[i].ID ||
			got.Skills[i].Name != want.Skills[i].Name ||
			got.Skills[i].Canonical != want.Skills[i].Canonical ||
			!slicesEqualStrings(got.Skills[i].Folders, want.Skills[i].Folders) {
			t.Errorf("skill[%d] mismatch:\n got: %+v\nwant: %+v", i, got.Skills[i], want.Skills[i])
		}
	}

	// Ensure a skill outside Inventory (e.g. an unlisted folder or empty Inventory) still hashes on demand.
	var uncachedHashCalls int
	_, err = graph.Build(graph.Deps{
		Paths:     h.Paths(),
		Harnesses: harnesses,
		Profiles:  profiles,
		Inventory: []domain.Skill{},
		Dirs:      dirs,
		Files:     files,
		Links:     osLinks{},
		HashDir: func(dir string) (treehash.Tree, error) {
			uncachedHashCalls++
			return treehash.Dir(dir)
		},
	})
	if err != nil {
		t.Fatalf("uncached graph.Build: %v", err)
	}
	if uncachedHashCalls == 0 {
		t.Error("expected HashDir to be called when Inventory is empty")
	}
	_ = strings.TrimSpace("")
}

func slicesEqualStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
