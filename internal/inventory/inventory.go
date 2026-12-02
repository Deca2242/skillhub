// Package inventory builds the list of skills the user installed
// (docs/design.md sections 2 and 4): it scans the store and the global
// directory of every harness, groups folders into skills with a stable id,
// and reports each skill's origin, state and issues. It only reads; it never
// writes to a skills folder.
package inventory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

// ErrMissingDependency reports Deps without a port Scan needs.
var ErrMissingDependency = errors.New("inventory: missing dependency")

// Deps are what Scan reads through.
type Deps struct {
	Paths paths.Paths
	// Agents is the agents table: the embedded one plus the user's overlay.
	Agents []domain.AgentProfile
	Dirs   ports.SkillDirScanner
	// Files reads SKILL.md files and gentle-ai's state; Scan never writes.
	Files ports.FileOps
	Lock  ports.SkillsLockStore
	// Git describes the clones found in skills directories.
	Git ports.GitPort
	// HashDir hashes a folder on disk; nil means treehash.Dir.
	HashDir func(dir string) (treehash.Tree, error)
}

func (d Deps) validate() error {
	var missing []string
	if d.Paths.Home() == "" {
		missing = append(missing, "Paths")
	}
	if d.Dirs == nil {
		missing = append(missing, "Dirs")
	}
	if d.Files == nil {
		missing = append(missing, "Files")
	}
	if d.Lock == nil {
		missing = append(missing, "Lock")
	}
	if d.Git == nil {
		missing = append(missing, "Git")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %v", ErrMissingDependency, missing)
	}
	return nil
}

// Result is what ScanPartial read: the skills, and every path that could not
// be read, so what the skills leave out is never taken for absent.
type Result struct {
	Skills []domain.Skill
	// Unread are the directories and entries that could not be read, sorted
	// by path. A skill whose folder is among them was not decided.
	Unread []ports.Unreadable
}

// IncompleteError is what Scan returns when something could not be read: a
// caller that did not choose ScanPartial fails closed instead of acting on a
// partial inventory.
type IncompleteError struct {
	Unread []ports.Unreadable
}

func (e *IncompleteError) Error() string {
	paths := make([]string, len(e.Unread))
	for i, u := range e.Unread {
		paths[i] = u.Path
	}
	return "scan the skills: could not read " + strings.Join(paths, ", ")
}

// Is lets errors.Is match ports.ErrScanIncomplete.
func (e *IncompleteError) Is(target error) bool { return target == ports.ErrScanIncomplete }

// Unverified reports whether path is, or is inside, a path of unread: whether
// its absence was never checked.
func Unverified(unread []ports.Unreadable, path string) bool {
	path = filepath.Clean(path)
	for _, u := range unread {
		p := filepath.Clean(u.Path)
		if path == p || strings.HasPrefix(path, p+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// Scan lists every skill the user installed, sorted by name and then id.
// A skill whose id, name or alias is in ignore is left out (the ignore list
// of the settings). When anything could not be read it fails with an
// *IncompleteError; ScanPartial keeps what it did read.
func Scan(ctx context.Context, d Deps, ignore []string) ([]domain.Skill, error) {
	res, err := ScanPartial(ctx, d, ignore)
	if err != nil {
		return nil, err
	}
	if len(res.Unread) > 0 {
		return nil, &IncompleteError{Unread: res.Unread}
	}
	return res.Skills, nil
}

// ScanPartial is Scan that survives a directory, an entry or a clone that
// cannot be read (docs/design-v3.md section 4): it keeps the skills it did
// read and lists what it did not in Result.Unread. A lock skill whose folder
// could have been in an unread place is unchecked, never missing. A directory
// that was checked not to exist is not an unread path.
func ScanPartial(ctx context.Context, d Deps, ignore []string) (Result, error) {
	if err := d.validate(); err != nil {
		return Result{}, err
	}
	if d.HashDir == nil {
		d.HashDir = treehash.Dir
	}
	lock, err := d.Lock.Read()
	if err != nil {
		return Result{}, fmt.Errorf("read the skills lock: %w", err)
	}
	s := &scan{deps: d, ctx: ctx, hashes: map[string]string{}}
	if s.gentleManagesSkills, err = gentleManagesSkills(d.Files, d.Paths.GentleAIStateFile()); err != nil {
		return Result{}, err
	}
	if err := s.collect(); err != nil {
		return Result{}, err
	}
	s.buildLockSkills(lock.Entries)
	if err := s.attachOriginless(); err != nil {
		return Result{}, err
	}

	ignored := map[string]bool{}
	for _, name := range ignore {
		ignored[name] = true
	}
	out := []domain.Skill{}
	for _, b := range s.skills {
		skill, err := s.finish(b)
		if ur, ok := errors.AsType[*unreadError](err); ok {
			s.warn(ports.Unreadable{Path: ur.path, Err: ur.err})
			continue
		}
		if err != nil {
			return Result{}, err
		}
		if ignored[skill.ID] || ignored[skill.Name] || slices.ContainsFunc(skill.Aliases, func(a string) bool { return ignored[a] }) {
			continue
		}
		out = append(out, skill)
	}
	slices.SortFunc(out, func(a, b domain.Skill) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return Result{Skills: out, Unread: s.unreadSorted()}, nil
}
