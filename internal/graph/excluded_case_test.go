package graph_test

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

type sameFileWrap struct {
	*fsadapter.FileOps
	fn func(a, b string) (bool, error)
}

func (w sameFileWrap) SameFile(a, b string) (bool, error) { return w.fn(a, b) }

func TestGraphLinkCaseSensitivityUsesSameFile(t *testing.T) {
	// Every case puts two spellings of one name on disk.
	testsupport.RequireCaseSensitive(t, t.TempDir())
	tests := []struct {
		name      string
		second    string
		sameFile  func(a, b string) (bool, error)
		wantLinks int
	}{
		{
			name:      "two names listed in one folder are two entries",
			second:    ".claude/skills/Alpha",
			sameFile:  func(a, b string) (bool, error) { return true, nil }, // one hard-linked inode
			wantLinks: 2,
		},
		{
			name:      "non-folding volume keeps .claude and .Claude separate",
			second:    ".Claude/skills/alpha",
			sameFile:  func(a, b string) (bool, error) { return filepath.Clean(a) == filepath.Clean(b), nil },
			wantLinks: 2,
		},
		{
			name:      "folding volume merges .claude and .Claude",
			second:    ".Claude/skills/alpha",
			sameFile:  func(a, b string) (bool, error) { return foldname.Path(a) == foldname.Path(b), nil },
			wantLinks: 1,
		},
		{
			name:      "SameFile error does not merge .claude and .Claude",
			second:    ".Claude/skills/alpha",
			sameFile:  func(a, b string) (bool, error) { return false, errors.New("stat failed") },
			wantLinks: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := testsupport.NewHome(t)
			h.WriteFile(".agents/skills/alpha/SKILL.md", graphtest.SkillMD("alpha", "alpha"))
			h.Symlink(".claude/skills/alpha", "../../.agents/skills/alpha")
			h.Symlink(tt.second, "../../.agents/skills/alpha")
			guard := h.Paths().Guard()
			harnesses := []data.Harness{
				{ID: "claude-code", GlobalDir: ".claude/skills", LinkDir: ".claude/skills", FollowsLinks: data.Yes, ReadRoots: []data.ReadRoot{{Dir: ".claude/skills", Depth: 1}}},
				{ID: "upper-code", GlobalDir: ".Claude/skills", LinkDir: ".Claude/skills", FollowsLinks: data.Yes, ReadRoots: []data.ReadRoot{{Dir: ".Claude/skills", Depth: 1}}},
			}
			g, err := graph.Build(graph.Deps{
				Paths:     h.Paths(),
				Harnesses: harnesses,
				Dirs:      fsadapter.NewScanner(guard),
				Files:     sameFileWrap{FileOps: fsadapter.NewFileOps(guard), fn: tt.sameFile},
				Links:     fsadapter.NewLinkOps(guard),
			})
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if len(g.Links) != tt.wantLinks {
				t.Fatalf("links = %d (%+v), want %d", len(g.Links), g.Links, tt.wantLinks)
			}
		})
	}
}

func TestGraphDedupesLinksAcrossSharedDirs(t *testing.T) {
	t.Run("gemini symlinked to claude yields one link and both sightings", func(t *testing.T) {
		h := testsupport.NewHome(t)
		h.WriteFile(".agents/skills/alpha/SKILL.md", graphtest.SkillMD("alpha", "alpha skill"))
		h.Symlink(".claude/skills/alpha", "../../.agents/skills/alpha")
		h.Symlink(".gemini/skills", "../.claude/skills")

		g := build(t, h, nil, nil)
		var alphaLinks []graph.Link
		for _, l := range g.Links {
			if l.Final == h.Path(".agents/skills/alpha") {
				alphaLinks = append(alphaLinks, l)
			}
		}
		if len(alphaLinks) != 1 {
			t.Fatalf("alpha links = %d (%+v), want 1", len(alphaLinks), alphaLinks)
		}
		wantPath := h.Path(".claude/skills/alpha")
		if alphaLinks[0].Path != wantPath {
			t.Fatalf("chosen link path = %s, want %s", alphaLinks[0].Path, wantPath)
		}
		s := skillByID(t, g, domain.DirID(".agents/skills/alpha"))
		got := seen(s)
		if !slices.Equal(got["claude-code"], []graph.Kind{graph.ViaLink}) {
			t.Errorf("claude-code sightings = %v, want [link]", got["claude-code"])
		}
		if !slices.Equal(got["gemini-cli"], []graph.Kind{graph.Direct, graph.Indeterminate}) {
			t.Errorf("gemini-cli sightings = %v, want [direct indeterminate]", got["gemini-cli"])
		}
		for _, v := range s.Visibility {
			if v.Harness == "claude-code" || (v.Harness == "gemini-cli" && v.Kind == graph.Indeterminate) {
				if v.Entry != wantPath {
					t.Errorf("sighting %+v has Entry != %s", v, wantPath)
				}
			}
		}
	})

	t.Run("picks non-symlinked dir even when alias sorts earlier", func(t *testing.T) {
		h := testsupport.NewHome(t)
		h.WriteFile(".agents/skills/alpha/SKILL.md", graphtest.SkillMD("alpha", "alpha skill"))
		h.Symlink(".claude/skills/alpha", "../../.agents/skills/alpha")
		h.Symlink(".aaa/skills", "../.claude/skills")

		guard := h.Paths().Guard()
		files := fsadapter.NewFileOps(guard)
		harnesses := []data.Harness{
			{ID: "aaa", GlobalDir: ".aaa/skills", LinkDir: ".aaa/skills", FollowsLinks: data.Yes, ReadRoots: []data.ReadRoot{{Dir: ".aaa/skills", Depth: 1}}},
			{ID: "claude-code", GlobalDir: ".claude/skills", LinkDir: ".claude/skills", FollowsLinks: data.Yes, ReadRoots: []data.ReadRoot{{Dir: ".claude/skills", Depth: 1}}},
		}
		g, err := graph.Build(graph.Deps{
			Paths: h.Paths(), Harnesses: harnesses,
			Dirs: fsadapter.NewScanner(guard), Files: files, Links: fsadapter.NewLinkOps(guard),
		})
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		if len(g.Links) != 1 || g.Links[0].Path != h.Path(".claude/skills/alpha") {
			t.Fatalf("links = %+v, want single link at .claude/skills/alpha", g.Links)
		}
	})

	t.Run("broken link across shared dir appears once", func(t *testing.T) {
		h := testsupport.NewHome(t)
		h.Symlink(".claude/skills/ghost", "../../.agents/skills/ghost")
		h.Symlink(".gemini/skills", "../.claude/skills")

		g := build(t, h, nil, nil)
		var ghost []graph.Link
		for _, l := range g.Links {
			if l.Status == graph.LinkBroken {
				ghost = append(ghost, l)
			}
		}
		if len(ghost) != 1 || ghost[0].Path != h.Path(".claude/skills/ghost") {
			t.Fatalf("broken links = %+v, want 1 at .claude/skills/ghost", ghost)
		}
	})
}

func TestGraphProviderExclusionAndFoldedGit(t *testing.T) {
	t.Run("linux keeps .GIT distinct from .git when not same dir", func(t *testing.T) {
		h := testsupport.NewHome(t)
		testsupport.RequireCaseSensitive(t, h.Root())
		h.WriteFile(".claude/skills/upper-git/.GIT/SKILL.md", graphtest.SkillMD("nested", "distinct dir on linux"))
		if inventory.IsGitName(h.Paths(), h.Path(".claude/skills/upper-git"), ".GIT", fsadapter.NewFileOps(h.Paths().Guard()).SameFile) {
			t.Fatalf("Linux must not fold .GIT to .git when not same dir")
		}
		g := build(t, h, nil, nil)
		if len(skillsNamed(g, "nested")) != 1 {
			t.Fatalf("expected nested skill under distinct .GIT dir on Linux, got %+v", g.Skills)
		}
	})

	t.Run("linux skips .GIT when it is symlink to .git", func(t *testing.T) {
		h := testsupport.NewHome(t)
		// A folding volume has .GIT and .git as one folder, so store it as .GIT.
		folds := testsupport.FoldsCase(t, h.Root())
		gitDir := ".claude/skills/repo/.git"
		if folds {
			gitDir = ".claude/skills/repo/.GIT"
		}
		h.Mkdir(gitDir)
		h.WriteFile(gitDir+"/SKILL.md", graphtest.SkillMD("hidden", "inside git"))
		if !folds {
			h.Symlink(".claude/skills/repo/.GIT", ".git")
		}
		guard := h.Paths().Guard()
		harnesses := []data.Harness{
			{ID: "claude-code", GlobalDir: ".claude/skills", LinkDir: ".claude/skills", FollowsLinks: data.Yes, ReadRoots: []data.ReadRoot{{Dir: ".claude/skills", Depth: 4}}},
		}
		g, err := graph.Build(graph.Deps{
			Paths: h.Paths(), Harnesses: harnesses,
			Dirs: fsadapter.NewScanner(guard), Files: fsadapter.NewFileOps(guard), Links: fsadapter.NewLinkOps(guard),
		})
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		if len(skillsNamed(g, "hidden")) != 0 {
			t.Fatalf("expected .GIT symlink to .git to be skipped, got %+v", g.Skills)
		}
	})
}
