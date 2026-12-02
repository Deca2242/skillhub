package fs

import (
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

var _ ports.SkillDirScanner = (*Scanner)(nil)

// Scanner is the real ports.SkillDirScanner. It only reads: it lists, stats
// and resolves links, and never writes.
type Scanner struct {
	guard paths.Guard
	// lstat inspects each listed entry; tests replace it.
	lstat func(string) (iofs.FileInfo, error)
}

// NewScanner builds a Scanner that refuses every path guard refuses: the
// directory itself, and any entry whose link resolves under a forbidden
// prefix.
func NewScanner(guard paths.Guard) *Scanner {
	return &Scanner{guard: guard, lstat: os.Lstat}
}

// Scan implements ports.SkillDirScanner. Only a directory that was reported
// not to exist when it was opened is "missing" (an error matching
// fs.ErrNotExist). Anything else that cannot be read is returned as a
// *ports.IncompleteScanError beside the entries that were read: the
// directory itself, or each entry that vanished or could not be inspected.
// A refusal of the guard is always a plain error.
func (s *Scanner) Scan(dir string) ([]ports.DirEntry, error) {
	if err := s.guard.Check(dir); err != nil {
		return nil, fmt.Errorf("scan: %w", err)
	}
	entries, err := os.ReadDir(dir) // sorted by name
	if err != nil {
		if errors.Is(err, iofs.ErrNotExist) {
			return nil, err
		}
		return nil, unreadableDir(dir, err)
	}
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, unreadableDir(dir, err)
	}
	out := make([]ports.DirEntry, 0, len(entries))
	var unread []ports.Unreadable
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		e, err := s.describe(path, resolvedDir, entry.Name())
		var guard *guardError
		switch {
		case err == nil:
			out = append(out, e)
		case errors.As(err, &guard):
			return nil, guard.err
		default:
			unread = append(unread, ports.Unreadable{
				Path: path, Vanished: errors.Is(err, iofs.ErrNotExist), Err: err,
			})
		}
	}
	if len(unread) > 0 {
		return out, &ports.IncompleteScanError{Dir: dir, Unreadable: unread}
	}
	return out, nil
}

// unreadableDir is the error of a directory that could not be listed. A
// directory that disappears after it was listed is flagged vanished.
func unreadableDir(dir string, cause error) error {
	return &ports.IncompleteScanError{Dir: dir, Unreadable: []ports.Unreadable{{
		Path: dir, Vanished: errors.Is(cause, iofs.ErrNotExist), Err: cause,
	}}}
}

// guardError marks a refusal of the path guard inside describe, which is
// never an unreadable entry.
type guardError struct{ err error }

func (e *guardError) Error() string { return e.err.Error() }

func (s *Scanner) describe(path, resolvedDir, name string) (ports.DirEntry, error) {
	if err := s.guard.CheckLexical(path); err != nil {
		return ports.DirEntry{}, &guardError{fmt.Errorf("scan: %w", err)}
	}
	e := ports.DirEntry{Name: name, Path: path}
	info, err := s.lstat(path)
	if err != nil {
		return ports.DirEntry{}, err
	}

	var entryIsDir bool
	mode := info.Mode()
	if mode&iofs.ModeSymlink != 0 {
		if err := s.guard.Check(path); err != nil {
			return ports.DirEntry{}, &guardError{fmt.Errorf("scan: %w", err)}
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			if !leadsNowhere(path) {
				// The target exists as far as anyone can tell but could not
				// be reached: that is not a broken link.
				return ports.DirEntry{}, err
			}
			e.Kind = ports.EntryBrokenLink
			return e, nil
		}
		target, err := os.Stat(resolved)
		if err != nil {
			return ports.DirEntry{}, err
		}
		e.ResolvedPath = resolved
		e.Kind = ports.EntrySymlink
		entryIsDir = target.IsDir()
	} else {
		resolved := filepath.Join(resolvedDir, name)
		if err := s.guard.CheckLexical(resolved); err != nil {
			return ports.DirEntry{}, &guardError{fmt.Errorf("scan: %w", err)}
		}
		e.ResolvedPath = resolved
		switch {
		case mode.IsDir():
			e.Kind = ports.EntryDir
			entryIsDir = true
		case mode.IsRegular():
			e.Kind = ports.EntryFile
		default:
			e.Kind = ports.EntryOther
		}
	}

	if entryIsDir {
		if e.HasSkillMD, err = isRegularFile(filepath.Join(e.ResolvedPath, "SKILL.md")); err != nil {
			return ports.DirEntry{}, err
		}
		if e.HasGit, err = isDir(filepath.Join(e.ResolvedPath, ".git")); err != nil {
			return ports.DirEntry{}, err
		}
	}
	return e, nil
}

// leadsNowhere reports whether the link at path is broken: stat follows it
// and finds a missing target, a loop or a component that is not a directory.
// A permission error, or a stat that works after all, proves nothing.
func leadsNowhere(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, iofs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP)
}

func isRegularFile(path string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, iofs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular(), nil
}

// isDir reports whether path is a directory itself, not a link to one: a
// clone is recognized by a .git directory (docs/design.md section 2).
func isDir(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, iofs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}
