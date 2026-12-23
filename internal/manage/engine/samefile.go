package engine

import (
	"errors"
	"fmt"
	iofs "io/fs"
	"path/filepath"
	"slices"

	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// linkResolver resolves symlinks in a path while enforcing the path guard.
// fs.FileOps implements it.
type linkResolver interface {
	ResolveLink(path string) (string, error)
}

func (e *Engine) checkSameFile(a, b, why string) error {
	if a == "" || b == "" {
		return nil
	}
	cleanA, cleanB := filepath.Clean(a), filepath.Clean(b)
	if cleanA == cleanB {
		return nil
	}
	checker, ok := e.d.Files.(SameFileChecker)
	if !ok {
		return nil
	}
	same, err := checker.SameFile(cleanA, cleanB)
	if err != nil {
		return fmt.Errorf("%w: %s (%s and %s): %w", ErrSameFile, why, cleanA, cleanB, err)
	}
	if same {
		return fmt.Errorf("%w: %s (%s and %s)", ErrSameFile, why, cleanA, cleanB)
	}
	return nil
}

// linkTargetPaths returns the path a StepLink target resolves to. When the
// link's parent passes through a symlink (as with stow), it resolves that
// parent first so ".." steps match the kernel instead of collapsing lexically.
func (e *Engine) linkTargetPaths(linkPath, target string) []string {
	if target == "" {
		return nil
	}
	if filepath.IsAbs(target) {
		clean := filepath.Clean(target)
		if e.d.Paths.Check(clean) != nil {
			return nil
		}
		return []string{clean}
	}
	var out []string
	parent := filepath.Dir(linkPath)
	if lr, ok := e.d.Files.(linkResolver); ok && e.d.Paths.Check(parent) == nil {
		if realParent, err := lr.ResolveLink(parent); err == nil {
			cand := filepath.Join(realParent, target)
			if filepath.IsAbs(cand) && e.d.Paths.Check(cand) == nil {
				out = append(out, filepath.Clean(cand))
			}
		} else if !errors.Is(err, iofs.ErrNotExist) {
			// Fall back to lexical join below only when the parent does not exist.
			out = append(out, filepath.Clean(filepath.Join(parent, target)))
		}
	}
	if len(out) == 0 {
		cand := filepath.Clean(filepath.Join(parent, target))
		if filepath.IsAbs(cand) && e.d.Paths.Check(cand) == nil {
			out = append(out, cand)
		}
	}
	return out
}

// checkSameFileStep refuses a RemoveTree, RemoveClone or Move step when its
// path is the same directory entry on disk as the canonical folder or another
// path the plan preserves or links to.
func (e *Engine) checkSameFileStep(p Plan, i int) error {
	s := p.Steps[i]
	switch s.Kind {
	case StepMove:
		if err := e.checkSameFile(s.Src, s.Dst, "move destination is the same folder as source"); err != nil {
			return err
		}
		if p.Meta.Canonical != "" {
			if err := e.checkSameFile(s.Src, p.Meta.Canonical, "move source is the same folder as canonical"); err != nil {
				return err
			}
		}
	case StepRemoveTree, StepRemoveClone:
		if p.Meta.Canonical != "" {
			if err := e.checkSameFile(s.Path, p.Meta.Canonical, "cannot remove the canonical folder"); err != nil {
				return err
			}
		}
		for j, other := range p.Steps {
			if j == i {
				continue
			}
			switch other.Kind {
			case StepRequire:
				if len(other.Pre) > 0 && (other.Pre[0].State == StateTree || other.Pre[0].State == StateClone) {
					if err := e.checkSameFile(s.Path, other.Path, "cannot remove a required folder"); err != nil {
						return err
					}
				}
			case StepMove:
				if err := e.checkSameFile(s.Path, other.Src, "cannot remove the folder being moved"); err != nil {
					return err
				}
				if err := e.checkSameFile(s.Path, other.Dst, "cannot remove the move destination"); err != nil {
					return err
				}
			case StepLink:
				for _, target := range e.linkTargetPaths(other.Path, other.Target) {
					if err := e.checkSameFile(s.Path, target, "cannot remove the folder the new link targets"); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func (e *Engine) checkSameFilePlan(p Plan) error {
	for i := range p.Steps {
		if err := e.checkSameFileStep(p, i); err != nil {
			return err
		}
	}
	if p.Undoes == "" {
		if err := e.checkDuplicateEntries(p); err != nil {
			return err
		}
	}
	return nil
}

func stepRemovedPath(s Step) string {
	switch s.Kind {
	case StepUnlink, StepRemoveTree, StepRemoveClone:
		return s.Path
	case StepMove:
		return s.Src
	}
	return ""
}

func stepCreatedPath(s Step) string {
	switch s.Kind {
	case StepLink, StepRestoreTree, StepRestoreClone, StepPublishTree:
		return s.Path
	case StepMove:
		return s.Dst
	}
	return ""
}

func (e *Engine) resolveParent(dir string) (string, bool, error) {
	clean := filepath.Clean(dir)
	lr, ok := e.d.Files.(linkResolver)
	if !ok {
		return clean, false, nil
	}
	if e.d.Paths.Check(clean) != nil {
		return clean, false, nil
	}
	realDir, err := lr.ResolveLink(clean)
	if errors.Is(err, iofs.ErrNotExist) {
		return clean, false, nil
	}
	if err != nil {
		return "", false, err
	}
	return filepath.Clean(realDir), true, nil
}

type resolvedParent struct {
	dir string
	ok  bool
}

func (e *Engine) resolveParentCached(dir string, cache map[string]resolvedParent) (resolvedParent, error) {
	clean := filepath.Clean(dir)
	if rp, ok := cache[clean]; ok {
		return rp, nil
	}
	realDir, ok, err := e.resolveParent(clean)
	if err != nil {
		return resolvedParent{}, err
	}
	rp := resolvedParent{dir: realDir, ok: ok}
	cache[clean] = rp
	return rp, nil
}

// checkDuplicateEntries refuses a forward plan in which two steps remove or
// two steps create the same directory entry on disk. It is skipped for undo
// plans so an undo can never be blocked.
func (e *Engine) checkDuplicateEntries(p Plan) error {
	var removes, creates []string
	for _, s := range p.Steps {
		if r := stepRemovedPath(s); r != "" {
			removes = append(removes, r)
		}
		if c := stepCreatedPath(s); c != "" {
			creates = append(creates, c)
		}
	}
	if len(removes) < 2 && len(creates) < 2 {
		return nil
	}
	cache := make(map[string]resolvedParent)
	if len(removes) >= 2 {
		if err := e.checkUniqueEntries(removes, "two steps remove the same entry on disk", cache); err != nil {
			return err
		}
	}
	if len(creates) >= 2 {
		if err := e.checkUniqueEntries(creates, "two steps create the same entry on disk", cache); err != nil {
			return err
		}
	}
	return nil
}

// listsBoth reports whether dir lists a and b as two names. They are then two
// entries, even when they are hard links to one inode. A folder that cannot be
// listed proves nothing.
func (e *Engine) listsBoth(dir, a, b string) bool {
	if a == b || e.d.Dirs == nil {
		return false
	}
	entries, err := e.d.Dirs.Scan(dir)
	if err != nil {
		return false
	}
	has := func(name string) bool {
		return slices.ContainsFunc(entries, func(e ports.DirEntry) bool { return e.Name == name })
	}
	return has(a) && has(b)
}

func (e *Engine) checkUniqueEntries(paths []string, why string, cache map[string]resolvedParent) error {
	seenKey := make(map[string]string, len(paths))
	type entry struct{ dir, path string }
	byFoldBase := make(map[string][]entry, len(paths))
	checker, hasSameFile := e.d.Files.(SameFileChecker)
	for _, raw := range paths {
		clean := filepath.Clean(raw)
		parent := filepath.Dir(clean)
		rp, err := e.resolveParentCached(parent, cache)
		if err != nil {
			return fmt.Errorf("%w: %s (%s): %w", ErrSameFile, why, clean, err)
		}
		base := filepath.Base(clean)
		keyDir := parent
		if rp.ok {
			keyDir = rp.dir
		}
		key := filepath.Join(keyDir, base)
		if prev, ok := seenKey[key]; ok {
			return fmt.Errorf("%w: %s (%s and %s)", ErrSameFile, why, prev, clean)
		}
		seenKey[key] = clean

		// Folded-name collisions merge only when SameFile confirms both the
		// folder and the entry: one symlink inode can be hard linked in two
		// folders. On error or mismatch they stay distinct.
		fb := foldname.Fold(base)
		if hasSameFile {
			same := func(a, b string) bool {
				ok, err := checker.SameFile(a, b)
				return err == nil && ok
			}
			for _, prev := range byFoldBase[fb] {
				if (prev.dir == keyDir || same(prev.dir, keyDir)) && same(prev.path, clean) &&
					!e.listsBoth(keyDir, filepath.Base(prev.path), base) {
					return fmt.Errorf("%w: %s (%s and %s)", ErrSameFile, why, prev.path, clean)
				}
			}
		}
		byFoldBase[fb] = append(byFoldBase[fb], entry{dir: keyDir, path: clean})
	}
	return nil
}
