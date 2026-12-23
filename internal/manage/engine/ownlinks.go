package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"syscall"
)

// The user may keep some folders elsewhere behind a symbolic link, as a
// dotfiles manager does: ~/.agents, the store, ~/.agents/.skillhub and the
// parking zone. The engine works through such a link, never creates, replaces
// or removes it, and must come back through the same one: a plan carries a
// require step for every one of those links it relies on, so its record tells
// which link the operation used, and nothing is written while that link is
// another. No other level may be a link: one there could take an operation
// outside its roots.

// agentsDir is ~/.agents: the folder that holds the store and every root of
// the engine. The engine never replaces or removes it.
func (e *Engine) agentsDir() string { return filepath.Dir(e.d.Paths.StoreDir()) }

// ownRoot is ~/.agents/.skillhub.
func (e *Engine) ownRoot() string { return filepath.Dir(e.d.Paths.ParkedDir()) }

// linkable are the folders that may be a link, each after the ones above it.
func (e *Engine) linkable() []string {
	return []string{e.agentsDir(), e.d.Paths.StoreDir(), e.ownRoot(), e.d.Paths.ParkedDir()}
}

// linkableOf are the linkable folders an operation of p may write in:
// ~/.agents and ~/.agents/.skillhub always, which every close tidies, and the
// store and the parking zone when a step has a path in them.
func (e *Engine) linkableOf(p Plan) []string {
	return slices.DeleteFunc(e.linkable(), func(dir string) bool {
		if dir == e.agentsDir() || dir == e.ownRoot() {
			return false
		}
		return !slices.ContainsFunc(p.Steps, func(s Step) bool {
			return within(s.Src, dir) || within(s.Dst, dir) || within(s.Path, dir)
		})
	})
}

// folderMode returns the mode of dir. When dir is linkable and a link that
// leads to a folder, it counts as that folder; a link that leads to none
// (broken, a cycle, a file) is ErrAgentsLink.
func (e *Engine) folderMode(dir string) (fs.FileMode, error) {
	mode, err := e.d.Files.Mode(dir)
	if err != nil {
		return 0, fmt.Errorf("look at %s: %w", dir, err)
	}
	if mode&fs.ModeSymlink == 0 || !slices.Contains(e.linkable(), dir) {
		return mode, nil
	}
	// Mode never follows the last component; with "." as the last one, the
	// kernel resolves the link before it, and fails when it is no folder.
	// filepath.Join would drop the ".".
	mode, err = e.d.Files.Mode(dir + string(filepath.Separator) + ".")
	switch {
	case err == nil && mode.IsDir():
		return mode, nil
	case err == nil:
		return 0, fmt.Errorf("%w: %s", ErrAgentsLink, dir)
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.ELOOP):
		// %v: a broken link must not read as a missing file further up.
		return 0, fmt.Errorf("%w: %s: %v", ErrAgentsLink, dir, err)
	default:
		return 0, fmt.Errorf("follow the link %s: %w", dir, err)
	}
}

// refuseBadLinks fails when a linkable folder is a link that leads to no
// folder. It runs before an operation, a rollback or a recover writes
// anything: over such a link every skill reads as absent. Anything else is
// left to the steps, a missing folder included. A project plan never touches
// the store nor the parking zone, so it does not look at them.
func (e *Engine) refuseBadLinks(p Plan) error {
	dirs := e.linkable()
	if p.HasProjectScope() || p.HasProjectBatch() {
		dirs = []string{e.agentsDir(), e.ownRoot()}
	}
	for _, dir := range dirs {
		_, err := e.folderMode(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return err
		}
	}
	return nil
}

// linkAt returns the content of dir when it is a link now.
func (e *Engine) linkAt(dir string) (target string, linked bool, err error) {
	mode, err := e.d.Files.Mode(dir)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("look at %s: %w", dir, err)
	}
	if mode&fs.ModeSymlink == 0 {
		return "", false, nil
	}
	target, err = e.d.Links.Readlink(dir)
	if err != nil {
		return "", false, fmt.Errorf("read link %s: %w", dir, err)
	}
	return target, true, nil
}

// requiredLink finds the require step of p for the link at dir.
func requiredLink(p Plan, dir string) (int, bool) {
	i := slices.IndexFunc(p.Steps, func(s Step) bool {
		return s.Kind == StepRequire && s.Path == dir && s.Pre[0].State == StateLink
	})
	return i, i >= 0
}

// requireLinks adds to the plan a require step for every linkable folder it
// relies on that is a link. They go last, so no other step changes its place.
// A project plan has none: its steps never leave the project, and it only
// prepares and discards copies under ~/.agents/.skillhub.
func (b *Builder) requireLinks() error {
	if b.meta.Project != nil || b.meta.Batch != nil || len(b.steps) == 0 {
		return nil
	}
	p := Plan{Meta: b.meta, Steps: b.steps}
	for _, dir := range b.e.linkableOf(p) {
		if _, ok := requiredLink(p, dir); ok {
			continue
		}
		target, linked, err := b.e.linkAt(dir)
		if err != nil {
			return err
		}
		if !linked {
			continue
		}
		if err := b.Require(Image{Path: dir, State: StateLink, Target: target}); err != nil {
			return err
		}
	}
	return nil
}

// changedLink compares every linkable folder p relies on with what p knew,
// and returns a *ForeignStateError for the first link that is not the one of
// its require step. With strict, a folder that is a link and has no require
// step fails too: it was no link when the plan was built.
func (e *Engine) changedLink(p Plan, strict bool) error {
	if p.HasProjectScope() || p.HasProjectBatch() {
		return nil
	}
	for _, dir := range e.linkableOf(p) {
		target, linked, err := e.linkAt(dir)
		if err != nil {
			return err
		}
		i, required := requiredLink(p, dir)
		switch {
		case required && !linked:
			return &ForeignStateError{Step: i, Kind: StepRequire,
				Detail: fmt.Sprintf("%s is no longer the link to %q the operation used", dir, p.Steps[i].Pre[0].Target)}
		case required && target != p.Steps[i].Pre[0].Target:
			return &ForeignStateError{Step: i, Kind: StepRequire,
				Detail: fmt.Sprintf("%s is a link to %q; the operation used it as a link to %q", dir, target, p.Steps[i].Pre[0].Target)}
		case !required && linked && strict:
			return &ForeignStateError{Kind: StepRequire,
				Detail: fmt.Sprintf("%s is a link to %q; it was no link for the operation", dir, target)}
		}
	}
	return nil
}
