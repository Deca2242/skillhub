package engine_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/engine"
)

func TestEngineRefusesReplacingCanonicalFolderViaLinkedParent(t *testing.T) {
	t.Run("remove and link over same folder through linked parent", func(t *testing.T) {
		e, fp := newEnv(t)
		// Point ~/.claude/skills at ~/.agents/skills so both paths reach the
		// exact same alpha folder on disk.
		must(t, os.RemoveAll(e.home.Path(".claude/skills")))
		e.home.Symlink(".claude/skills", "../.agents/skills")
		aliasAlpha := e.home.Path(".claude/skills/alpha")
		before := observeWorld(t, e)

		b := e.engine().NewBuilder(engine.Meta{
			Action:    "adopt",
			Targets:   []string{"claude-code"},
			Canonical: fp.alpha,
		})
		_ = b.Require(engine.Image{Path: fp.alpha, State: engine.StateTree, TreeSHA: treeSHA(t, fp.alpha)})
		_ = b.RemoveTree(aliasAlpha)
		_ = b.Link(aliasAlpha, "../../.agents/skills/alpha")
		_, err := b.Build()
		if !errors.Is(err, engine.ErrSameFile) {
			t.Fatalf("Build error = %v, want ErrSameFile", err)
		}
		assertWorld(t, "after refused build", observeWorld(t, e), before)
	})

	t.Run("adopt replacing store folder that is same file as canonical", func(t *testing.T) {
		e, fp := newEnv(t)
		must(t, os.RemoveAll(e.home.Path(".claude/skills")))
		e.home.Symlink(".claude/skills", "../.agents/skills")
		aliasAlpha := e.home.Path(".claude/skills/alpha")
		before := observeWorld(t, e)

		b := e.engine().NewBuilder(engine.Meta{
			Action:    "adopt",
			Targets:   []string{"claude-code"},
			Canonical: aliasAlpha,
		})
		_ = b.RemoveTree(fp.alpha)
		_ = b.Move(aliasAlpha, fp.alpha)
		_ = b.Link(aliasAlpha, "../../.agents/skills/alpha")
		_, err := b.Build()
		if !errors.Is(err, engine.ErrSameFile) {
			t.Fatalf("Build error = %v, want ErrSameFile", err)
		}
		assertWorld(t, "after refused adopt build", observeWorld(t, e), before)
	})

	t.Run("execute refuses when parent symlink is swapped after build", func(t *testing.T) {
		e, fp := newEnv(t)
		// Build a valid plan while ~/.claude/skills/alpha is an identical copy.
		must(t, os.Remove(fp.link))
		must(t, e.files.CopyTree(fp.alpha, e.home.Path(".claude/skills/alpha")))

		b := e.engine().NewBuilder(engine.Meta{
			Action:    "adopt",
			Targets:   []string{"claude-code"},
			Canonical: fp.alpha,
		})
		_ = b.Require(engine.Image{Path: fp.alpha, State: engine.StateTree, TreeSHA: treeSHA(t, fp.alpha)})
		_ = b.RemoveTree(e.home.Path(".claude/skills/alpha"))
		_ = b.Link(e.home.Path(".claude/skills/alpha"), "../../.agents/skills/alpha")
		plan, err := b.Build()
		must(t, err)

		// Now replace ~/.claude/skills with a link to ~/.agents/skills.
		must(t, os.RemoveAll(e.home.Path(".claude/skills")))
		e.home.Symlink(".claude/skills", "../.agents/skills")
		before := observeWorld(t, e)

		_, err = e.engine().Apply(t.Context(), plan)
		if !errors.Is(err, engine.ErrSameFile) {
			t.Fatalf("Apply error = %v, want ErrSameFile", err)
		}
		assertWorld(t, "after refused apply", observeWorld(t, e), before)
	})

	t.Run("legitimate stow copy replaced by link still succeeds", func(t *testing.T) {
		e, _ := newEnv(t)
		// ~/.claude is a symlink to ~/dotfiles/claude (stow), holding a
		// distinct copy of beta, while ~/.agents/skills/beta is canonical.
		e.home.WriteFile("dotfiles/claude/skills/beta/SKILL.md", "---\nname: beta\n---\nBeta.\n")
		must(t, os.RemoveAll(e.home.Path(".claude")))
		e.home.Symlink(".claude", "dotfiles/claude")
		copyBeta := e.home.Path(".claude/skills/beta")
		canonBeta := e.home.Path(".agents/skills/beta")

		b := e.engine().NewBuilder(engine.Meta{
			Action:    "adopt",
			Targets:   []string{"claude-code"},
			Canonical: canonBeta,
		})
		_ = b.Require(engine.Image{Path: canonBeta, State: engine.StateTree, TreeSHA: treeSHA(t, canonBeta)})
		_ = b.RemoveTree(copyBeta)
		_ = b.Link(copyBeta, "../../.agents/skills/beta")
		plan, err := b.Build()
		must(t, err)

		out, err := e.engine().Apply(t.Context(), plan)
		must(t, err)
		if target, err := os.Readlink(copyBeta); err != nil || target != "../../.agents/skills/beta" {
			t.Fatalf("link = %q, %v; want ../../.agents/skills/beta", target, err)
		}
		if _, err := os.Stat(filepath.Join(canonBeta, "SKILL.md")); err != nil {
			t.Fatalf("canonical SKILL.md missing: %v", err)
		}
		_, err = e.engine().Undo(t.Context(), out.SnapshotID)
		must(t, err)
	})
}

func TestCloneWalkRejectsFoldedNestedGit(t *testing.T) {
	for _, name := range []string{".GIT", ".Git", ".g\u200cit", "\ufeff.git"} {
		t.Run(name, func(t *testing.T) {
			e, _ := newEnv(t)
			cloneDir := e.home.Path(".agents/skills/myclone")
			e.home.Mkdir(".agents/skills/myclone/.git/objects")
			e.home.WriteFile(".agents/skills/myclone/SKILL.md", "---\nname: myclone\n---\n")
			e.home.Mkdir(".agents/skills/myclone/sub/" + name)

			b := e.engine().NewBuilder(engine.Meta{Action: "remove", Targets: []string{}})
			err := b.RemoveClone(cloneDir)
			if !errors.Is(err, engine.ErrUnsupportedTree) {
				t.Fatalf("RemoveClone with nested %q = %v, want ErrUnsupportedTree", name, err)
			}
		})
	}
}
