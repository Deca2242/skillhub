package fs

import (
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Deca2242/skillhub/internal/shared/paths"
)

// ErrAmbiguousPath reports that a path component did not match any entry name
// byte for byte and matched more than one entry as the same file on disk.
var ErrAmbiguousPath = errors.New("path component matches more than one entry on disk")

// ErrUnresolvedPath reports that a path component did not match any entry name
// byte for byte and no entry in its parent directory matched it as the same
// file on disk.
var ErrUnresolvedPath = errors.New("path component does not match any entry on disk")

// ScannerOps holds the filesystem calls a Scanner uses. Nil fields default to
// the real OS calls. Tests replace them to simulate a volume that ignores case
// or Unicode normalization without needing macOS.
type ScannerOps struct {
	Lstat        func(string) (iofs.FileInfo, error)
	Stat         func(string) (iofs.FileInfo, error)
	ReadDir      func(string) ([]iofs.DirEntry, error)
	EvalSymlinks func(string) (string, error)
	SameFile     func(a, b iofs.FileInfo) bool
	// Canonicalize enables on-disk spelling resolution for every path
	// component. It defaults to true on darwin and false on Linux.
	Canonicalize bool
}

func (o ScannerOps) withDefaults() ScannerOps {
	if o.Lstat == nil {
		o.Lstat = os.Lstat
	}
	if o.Stat == nil {
		o.Stat = os.Stat
	}
	if o.ReadDir == nil {
		o.ReadDir = os.ReadDir
	}
	if o.EvalSymlinks == nil {
		o.EvalSymlinks = filepath.EvalSymlinks
	}
	if o.SameFile == nil {
		o.SameFile = os.SameFile
	}
	return o
}

// NewScannerWithOps builds a Scanner using ops, filling nil fields with the
// real OS calls.
func NewScannerWithOps(guard paths.Guard, ops ScannerOps) *Scanner {
	return &Scanner{guard: guard, ops: ops.withDefaults()}
}

type dirListing struct {
	names []string
	exact map[string]bool
}

// diskCaseCache caches parent directory listings and already-resolved
// component spellings for the duration of a single Scan call.
type diskCaseCache struct {
	ops      ScannerOps
	listings map[string]dirListing
	resolved map[string]string
}

func newDiskCaseCache(ops ScannerOps) *diskCaseCache {
	return &diskCaseCache{
		ops:      ops,
		listings: make(map[string]dirListing),
		resolved: make(map[string]string),
	}
}

func (c *diskCaseCache) list(dir string) (dirListing, error) {
	if l, ok := c.listings[dir]; ok {
		return l, nil
	}
	entries, err := c.ops.ReadDir(dir)
	if err != nil {
		return dirListing{}, err
	}
	names := make([]string, len(entries))
	exact := make(map[string]bool, len(entries))
	for i, e := range entries {
		name := e.Name()
		names[i] = name
		exact[name] = true
	}
	l := dirListing{names: names, exact: exact}
	c.listings[dir] = l
	return l, nil
}

// canonicalize rewrites every component of the absolute path p to the exact
// spelling stored in its parent directory on disk.
func (c *diskCaseCache) canonicalize(p string) (string, error) {
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return "", fmt.Errorf("canonicalize %q: not an absolute path", p)
	}
	sep := string(filepath.Separator)
	if clean == sep {
		return clean, nil
	}
	cur := sep
	for _, comp := range strings.Split(strings.TrimPrefix(clean, sep), sep) {
		if comp == "" {
			continue
		}
		realName, err := c.resolveComponent(cur, comp)
		if err != nil {
			return "", err
		}
		cur = filepath.Join(cur, realName)
	}
	return cur, nil
}

func (c *diskCaseCache) resolveComponent(parent, comp string) (string, error) {
	key := parent + "\x00" + comp
	if got, ok := c.resolved[key]; ok {
		return got, nil
	}
	listing, err := c.list(parent)
	if err != nil {
		return "", err
	}
	if listing.exact[comp] {
		c.resolved[key] = comp
		return comp, nil
	}
	targetInfo, err := c.ops.Lstat(filepath.Join(parent, comp))
	if err != nil {
		return "", err
	}
	var match string
	for _, name := range listing.names {
		candInfo, err := c.ops.Lstat(filepath.Join(parent, name))
		if err != nil {
			if errors.Is(err, iofs.ErrNotExist) {
				continue
			}
			return "", err
		}
		if c.ops.SameFile(targetInfo, candInfo) {
			if match != "" {
				return "", fmt.Errorf("%w: %q in %s matches %q and %q", ErrAmbiguousPath, comp, parent, match, name)
			}
			match = name
		}
	}
	if match == "" {
		return "", fmt.Errorf("%w: %q in %s", ErrUnresolvedPath, comp, parent)
	}
	c.resolved[key] = match
	return match, nil
}
