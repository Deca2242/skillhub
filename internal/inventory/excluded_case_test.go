package inventory_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// A provider clone whose on-disk spelling differs in case from the hardcoded
// excluded list (e.g. .Claude/plugins/marketplaces/mk on macOS) must still be
// excluded when the volume folds case.
func TestExcludedProviderCaseInsensitiveVolume(t *testing.T) {
	t.Run("darwin folds provider dir name", func(t *testing.T) {
		h := testsupport.NewHome(t)
		p := h.Paths()
		cand := h.Path(".Claude/plugins/marketplaces/mk")
		if !inventory.ExcludedFoldForTest(p, cand, true) {
			t.Fatalf("expected %s to be excluded with fold=true", cand)
		}
	})

	t.Run("darwin folds HOME spelling", func(t *testing.T) {
		h := testsupport.NewHome(t)
		p := h.Paths()
		upperHome := filepath.Join(filepath.Dir(p.Home()), "HOME")
		if p.Home() == upperHome {
			t.Fatalf("unexpected home name %s", p.Home())
		}
		// Build a path whose home prefix differs in case from p.Home().
		base := filepath.Base(p.Home())
		altHome := filepath.Join(filepath.Dir(p.Home()), swapFirstLetterCase(base))
		cand := filepath.Join(altHome, ".Claude", "plugins", "marketplaces", "mk")
		if !inventory.ExcludedFoldForTest(p, cand, true) {
			t.Fatalf("expected %s to be excluded when home is %s with fold=true", cand, p.Home())
		}
	})

	t.Run("linux keeps .Claude and .claude distinct when not same dir", func(t *testing.T) {
		h := testsupport.NewHome(t)
		testsupport.RequireCaseSensitive(t, h.Root())
		h.WriteFile(".Claude/plugins/marketplaces/mk/SKILL.md", skillMD("mk", "distinct dir"))
		h.WriteFile(".claude/plugins/marketplaces/real/SKILL.md", skillMD("real", "provider"))
		got, _ := scanHome(t, h, fakes.NewGit())
		// .claude/plugins is excluded; .Claude is a distinct directory on Linux
		// (not even scanned as a default agent dir unless symlinked).
		if slices.Contains(got, "dir:.claude/plugins/marketplaces/real no_origin") {
			t.Fatalf("real provider dir leaked: %v", got)
		}
		if inventory.Excluded(h.Paths(), h.Path(".Claude/plugins/marketplaces/mk")) {
			t.Fatalf("Linux must not fold .Claude to .claude when not same dir")
		}
	})

	t.Run("linux excludes .Claude/plugins when .Claude is symlink to .claude", func(t *testing.T) {
		h := testsupport.NewHome(t)
		h.WriteFile(".claude/plugins/marketplaces/mk/SKILL.md", skillMD("mk", "provider clone"))
		h.Mkdir(".claude/plugins/marketplaces/mk/.git")
		// A folding volume already finds .claude as .Claude.
		if !testsupport.FoldsCase(t, h.Root()) {
			h.Symlink(".Claude", ".claude")
		}
		// Link from a scanned agent dir to the provider clone via .Claude.
		h.Symlink(".codex/skills/mk", "../../.Claude/plugins/marketplaces/mk")

		f := &fixture{home: h, git: fakes.NewGit()}
		f.git.AddClone(f.realPath(t, ".claude/plugins/marketplaces/mk"), ports.CloneStatus{
			Remote: "https://github.com/owner/mk.git", Branch: "main", Upstream: "origin/main", Head: zeroSHA, Clean: true,
		})
		skills, err := inventory.Scan(context.Background(), inventory.Deps{
			Paths: h.Paths(), Agents: testAgents,
			Dirs:  fsadapter.NewScanner(h.Paths().Guard()),
			Files: fsadapter.NewFileOps(h.Paths().Guard()),
			Lock:  fakes.NewSkillsLockStore(), Git: f.git,
		}, nil)
		if err != nil {
			t.Fatalf("Scan: %v", err)
		}
		if len(skills) != 0 {
			t.Fatalf("expected symlink to .Claude/plugins (same dir as .claude/plugins) to be excluded, got %+v", skills)
		}
		// Direct check with ExcludedOn using FileOps.SameFile.
		files := fsadapter.NewFileOps(h.Paths().Guard())
		if !inventory.ExcludedOn(h.Paths(), h.Path(".Claude/plugins/marketplaces/mk"), files.SameFile) {
			t.Fatalf("expected ExcludedOn to exclude .Claude/plugins when .Claude -> .claude")
		}
	})

	t.Run("linux fails closed when SameFile returns error", func(t *testing.T) {
		h := testsupport.NewHome(t)
		boom := func(a, b string) (bool, error) { return false, context.DeadlineExceeded }
		if !inventory.ExcludedOn(h.Paths(), h.Path(".Claude/plugins/marketplaces/mk"), boom) {
			t.Fatalf("expected ExcludedOn to fail closed (exclude) on SameFile error")
		}
	})
}

func swapFirstLetterCase(s string) string {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			return s[:i] + string(c-'a'+'A') + s[i+1:]
		}
		if c >= 'A' && c <= 'Z' {
			return s[:i] + string(c-'A'+'a') + s[i+1:]
		}
	}
	return s
}
