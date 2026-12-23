package engine_test

import (
	"errors"
	"os"
	"slices"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

type sameFileOverride struct {
	*faultFiles
	fn func(a, b string) (bool, error)
}

func (s sameFileOverride) SameFile(a, b string) (bool, error) { return s.fn(a, b) }

// hidingDirs leaves one name out of every listing: a volume that ignores case
// lists an entry once, whatever spelling opened it.
type hidingDirs struct {
	engine.Dirs
	hidden string
}

func (h hidingDirs) Scan(dir string) ([]ports.DirEntry, error) {
	entries, err := h.Dirs.Scan(dir)
	return slices.DeleteFunc(entries, func(e ports.DirEntry) bool { return e.Name == h.hidden }), err
}

// hardLinkSymlink gives a symbolic link a second name, or skips where link(2)
// follows the link, as on macOS, and refuses the folder it leads to.
func hardLinkSymlink(t *testing.T, oldPath, newPath string) {
	t.Helper()
	err := os.Link(oldPath, newPath)
	if errors.Is(err, os.ErrPermission) {
		t.Skipf("this system cannot hard-link a symbolic link: %v", err)
	}
	must(t, err)
}

func TestEngineRefusesDuplicateEntrySteps(t *testing.T) {
	t.Run("two unlink steps for the same link through symlinked parent", func(t *testing.T) {
		e, fp := newEnv(t)
		must(t, os.RemoveAll(e.home.Path(".gemini/skills")))
		e.home.Symlink(".gemini/skills", "../.claude/skills")
		aliasLink := e.home.Path(".gemini/skills/alpha")
		before := observeWorld(t, e)

		b := e.engine().NewBuilder(engine.Meta{Action: "remove", Targets: []string{"claude-code", "gemini-cli"}})
		_ = b.Unlink(fp.link, "../../.agents/skills/alpha")
		_ = b.Unlink(aliasLink, "../../.agents/skills/alpha")
		_, err := b.Build()
		if !errors.Is(err, engine.ErrSameFile) {
			t.Fatalf("Build error = %v, want ErrSameFile", err)
		}
		assertWorld(t, "after refused duplicate unlink", observeWorld(t, e), before)
	})

	t.Run("two link steps for the same new entry through symlinked parent", func(t *testing.T) {
		e, fp := newEnv(t)
		must(t, os.Remove(fp.link))
		must(t, os.RemoveAll(e.home.Path(".gemini/skills")))
		e.home.Symlink(".gemini/skills", "../.claude/skills")
		aliasLink := e.home.Path(".gemini/skills/alpha")
		before := observeWorld(t, e)

		b := e.engine().NewBuilder(engine.Meta{Action: "install", Targets: []string{"claude-code", "gemini-cli"}})
		_ = b.Link(fp.link, "../../.agents/skills/alpha")
		_ = b.Link(aliasLink, "../../.agents/skills/alpha")
		_, err := b.Build()
		if !errors.Is(err, engine.ErrSameFile) {
			t.Fatalf("Build error = %v, want ErrSameFile", err)
		}
		assertWorld(t, "after refused duplicate link", observeWorld(t, e), before)
	})

	t.Run("two removeTree steps on same folder through symlinked parent", func(t *testing.T) {
		e, _ := newEnv(t)
		e.home.WriteFile(".claude/skills/beta-copy/SKILL.md", "---\nname: beta-copy\n---\n")
		must(t, os.RemoveAll(e.home.Path(".gemini/skills")))
		e.home.Symlink(".gemini/skills", "../.claude/skills")
		realCopy := e.home.Path(".claude/skills/beta-copy")
		aliasCopy := e.home.Path(".gemini/skills/beta-copy")

		b := e.engine().NewBuilder(engine.Meta{Action: "remove", Targets: []string{"claude-code"}})
		_ = b.RemoveTree(realCopy)
		_ = b.RemoveTree(aliasCopy)
		_, err := b.Build()
		if !errors.Is(err, engine.ErrSameFile) {
			t.Fatalf("Build error = %v, want ErrSameFile", err)
		}
	})

	t.Run("link and move to same destination through symlinked parent", func(t *testing.T) {
		e, fp := newEnv(t)
		must(t, os.Remove(fp.link))
		must(t, os.RemoveAll(e.home.Path(".gemini/skills")))
		e.home.Symlink(".gemini/skills", "../.claude/skills")
		src := e.home.Path(".agents/skills/beta")
		aliasDst := e.home.Path(".gemini/skills/alpha")

		b := e.engine().NewBuilder(engine.Meta{Action: "adopt", Targets: []string{"claude-code"}})
		_ = b.Link(fp.link, "../../.agents/skills/alpha")
		_ = b.Move(src, aliasDst)
		_, err := b.Build()
		if !errors.Is(err, engine.ErrSameFile) {
			t.Fatalf("Build error = %v, want ErrSameFile", err)
		}
	})

	t.Run("two link steps through symlinked grandparent (stow)", func(t *testing.T) {
		e, fp := newEnv(t)
		must(t, os.Remove(fp.link))
		must(t, os.RemoveAll(e.home.Path(".gemini")))
		e.home.Symlink(".gemini", ".claude")
		aliasLink := e.home.Path(".gemini/skills/alpha")

		b := e.engine().NewBuilder(engine.Meta{Action: "install", Targets: []string{"claude-code", "gemini-cli"}})
		_ = b.Link(fp.link, "../../.agents/skills/alpha")
		_ = b.Link(aliasLink, "../../.agents/skills/alpha")
		_, err := b.Build()
		if !errors.Is(err, engine.ErrSameFile) {
			t.Fatalf("Build error = %v, want ErrSameFile", err)
		}
	})

	t.Run("unlink then link on the same path (repoint) still succeeds", func(t *testing.T) {
		e, fp := newEnv(t)
		b := e.engine().NewBuilder(engine.Meta{Action: "repair-repoint-link", Targets: []string{"claude-code"}})
		_ = b.Unlink(fp.link, "../../.agents/skills/alpha")
		_ = b.Link(fp.link, "../../.agents/skills/alpha")
		if _, err := b.Build(); err != nil {
			t.Fatalf("valid repoint refused: %v", err)
		}
	})

	t.Run("distinct case spellings on Linux are not confused", func(t *testing.T) {
		e, fp := newEnv(t)
		testsupport.RequireCaseSensitive(t, e.home.Root())
		e.home.Symlink(".Claude/skills/alpha", "../../.agents/skills/alpha")
		b := e.engine().NewBuilder(engine.Meta{Action: "remove", Targets: []string{"claude-code"}})
		_ = b.Unlink(fp.link, "../../.agents/skills/alpha")
		_ = b.Unlink(e.home.Path(".Claude/skills/alpha"), "../../.agents/skills/alpha")
		if _, err := b.Build(); err != nil {
			t.Fatalf("distinct case dirs on Linux refused: %v", err)
		}
	})

	t.Run("undo plan is never blocked by duplicate entry check", func(t *testing.T) {
		e, fp := newEnv(t)
		// Apply a legitimate single-unlink plan first so UndoPlan has a valid snapshot.
		b := e.engine().NewBuilder(engine.Meta{Action: "unlink", Targets: []string{"claude-code"}})
		_ = b.Unlink(fp.link, "../../.agents/skills/alpha")
		plan, err := b.Build()
		must(t, err)
		out, err := e.engine().Apply(t.Context(), plan)
		must(t, err)
		undoPlan, err := e.engine().UndoPlan(out.SnapshotID)
		must(t, err)
		if len(undoPlan.Steps) != 1 {
			t.Fatalf("undo steps = %d, want 1", len(undoPlan.Steps))
		}
	})

	t.Run("case-folding volume rejects folded duplicate via SameFile", func(t *testing.T) {
		e, fp := newEnv(t)
		testsupport.RequireCaseSensitive(t, e.home.Root())
		upper := e.home.Path(".claude/skills/Alpha")
		e.home.Symlink(".claude/skills/Alpha", "../../.agents/skills/alpha")
		guard := e.p.Guard()
		files := sameFileOverride{faultFiles: e.files, fn: func(a, b string) (bool, error) {
			return foldname.Path(a) == foldname.Path(b), nil
		}}
		eng := engine.New(engine.Deps{
			Paths: e.p, Files: files, Links: fsadapter.NewLinkOps(guard), Lock: e.lock,
			DropLock: e.lock, State: e.state, Dirs: hidingDirs{Dirs: fsadapter.NewScanner(guard), hidden: "Alpha"}, Clock: e.clock,
		})
		b := eng.NewBuilder(engine.Meta{Action: "remove", Targets: []string{"claude-code"}})
		_ = b.Unlink(fp.link, "../../.agents/skills/alpha")
		_ = b.Unlink(upper, "../../.agents/skills/alpha")
		if _, err := b.Build(); !errors.Is(err, engine.ErrSameFile) {
			t.Fatalf("Build error = %v, want ErrSameFile", err)
		}
	})

	t.Run("SameFile error does not merge folded names in engine", func(t *testing.T) {
		e, fp := newEnv(t)
		testsupport.RequireCaseSensitive(t, e.home.Root())
		upper := e.home.Path(".claude/skills/Alpha")
		e.home.Symlink(".claude/skills/Alpha", "../../.agents/skills/alpha")
		guard := e.p.Guard()
		files := sameFileOverride{faultFiles: e.files, fn: func(a, b string) (bool, error) {
			return false, errors.New("stat failed")
		}}
		eng := engine.New(engine.Deps{
			Paths: e.p, Files: files, Links: fsadapter.NewLinkOps(guard), Lock: e.lock,
			DropLock: e.lock, State: e.state, Dirs: fsadapter.NewScanner(guard), Clock: e.clock,
		})
		b := eng.NewBuilder(engine.Meta{Action: "remove", Targets: []string{"claude-code"}})
		_ = b.Unlink(fp.link, "../../.agents/skills/alpha")
		_ = b.Unlink(upper, "../../.agents/skills/alpha")
		if _, err := b.Build(); err != nil {
			t.Fatalf("Build error = %v, want nil when SameFile cannot confirm", err)
		}
	})

	// A home copied with hard links (cp -al) has one symlink inode in two
	// folders: they are still two entries, and each one is removed.
	t.Run("one hard-linked symlink in two folders is two entries", func(t *testing.T) {
		e, fp := newEnv(t)
		e.home.Mkdir(".kiro/skills")
		other := e.home.Path(".kiro/skills/alpha")
		hardLinkSymlink(t, fp.link, other)
		if same, err := fsadapter.NewFileOps(e.p.Guard()).SameFile(fp.link, other); err != nil || !same {
			t.Fatalf("SameFile = %v, %v; the case needs one inode", same, err)
		}

		b := e.engine().NewBuilder(engine.Meta{Action: "remove", Targets: []string{"claude-code", "kiro-cli"}})
		_ = b.Unlink(fp.link, fp.linkTarget)
		_ = b.Unlink(other, fp.linkTarget)
		if _, err := b.Build(); err != nil {
			t.Fatalf("Build error = %v, want nil", err)
		}
	})

	t.Run("two hard-linked names listed in one folder are two entries", func(t *testing.T) {
		e, fp := newEnv(t)
		testsupport.RequireCaseSensitive(t, e.home.Root())
		upper := e.home.Path(".claude/skills/ALPHA")
		hardLinkSymlink(t, fp.link, upper)

		b := e.engine().NewBuilder(engine.Meta{Action: "remove", Targets: []string{"claude-code"}})
		_ = b.Unlink(fp.link, fp.linkTarget)
		_ = b.Unlink(upper, fp.linkTarget)
		plan, err := b.Build()
		if err != nil {
			t.Fatalf("Build error = %v, want nil", err)
		}
		out, err := e.engine().Apply(t.Context(), plan)
		must(t, err)
		for _, p := range []string{fp.link, upper} {
			if _, err := os.Lstat(p); !os.IsNotExist(err) {
				t.Errorf("%s still exists: %v", p, err)
			}
		}
		_, err = e.engine().Undo(t.Context(), out.SnapshotID)
		must(t, err)
		if target, err := os.Readlink(upper); err != nil || target != fp.linkTarget {
			t.Errorf("undo left %s = %q, %v", upper, target, err)
		}
	})
}
