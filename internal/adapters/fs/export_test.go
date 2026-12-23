package fs

import (
	iofs "io/fs"
	"os"

	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/shared/paths"
)

// LinkHooks replaces single kernel calls of a LinkOps in tests. A nil field
// keeps the real call.
type LinkHooks struct {
	Renameat2 func(oldDirFD int, oldName string, newDirFD int, newName string, flags uint) error
	Linkat    func(oldDirFD int, oldName string, newDirFD int, newName string, flags int) error
	Fsync     func(fd int) error
	// Opened runs after the guard accepted a path, before its parent opens.
	Opened func(dir string)
}

// NewLinkOpsWithHooks builds a LinkOps whose kernel calls go through hooks.
func NewLinkOpsWithHooks(guard paths.Guard, hooks LinkHooks) *LinkOps {
	l := NewLinkOps(guard)
	if hooks.Renameat2 != nil {
		l.sys.renameat2 = hooks.Renameat2
	}
	if hooks.Linkat != nil {
		l.sys.linkat = hooks.Linkat
	}
	if hooks.Fsync != nil {
		l.sys.fsync = hooks.Fsync
	}
	l.sys.opened = hooks.Opened
	return l
}

// NewFileOpsWithSync builds a FileOps whose every fsync goes through sync.
func NewFileOpsWithSync(guard paths.Guard, sync func(f *os.File) error) *FileOps {
	f := NewFileOps(guard)
	f.fsync = sync
	return f
}

// CopyFileForTest exposes copyFile for TOCTOU and O_NOFOLLOW testing.
func CopyFileForTest(f *FileOps, src, dst string, srcInfo iofs.FileInfo) error {
	return f.copyFile(src, dst, srcInfo)
}

// NewProjectOpsForTest builds a ProjectOps with a custom rename function for
// testing EXDEV and kernel rename error handling.
func NewProjectOpsForTest(guard paths.Guard, rename func(olddirfd int, oldpath string, newdirfd int, newpath string, flags uint) error) *ProjectOps {
	ops := NewProjectOps(guard)
	if rename != nil {
		ops.rename = rename
	}
	return ops
}

// ProjectCopyHooks replaces fsyncDir, fchmod, and fsyncFile in ProjectOps.CopySkill tests.
type ProjectCopyHooks struct {
	FsyncDir  func(dir string) error
	Fchmod    func(f *os.File, perm iofs.FileMode) error
	FsyncFile func(f *os.File) error
}

// NewProjectOpsWithCopyHooksForTest builds a ProjectOps with CopySkill hooks.
func NewProjectOpsWithCopyHooksForTest(guard paths.Guard, hooks ProjectCopyHooks) *ProjectOps {
	ops := NewProjectOps(guard)
	if hooks.FsyncDir != nil {
		ops.fsyncDir = hooks.FsyncDir
	}
	if hooks.Fchmod != nil {
		ops.fchmod = hooks.Fchmod
	}
	if hooks.FsyncFile != nil {
		ops.fsyncFile = hooks.FsyncFile
	}
	return ops
}

// NewScannerWithLstat builds a Scanner whose per-entry Lstat goes through
// lstat, to make an entry vanish between the listing and its inspection.
func NewScannerWithLstat(guard paths.Guard, lstat func(string) (iofs.FileInfo, error)) *Scanner {
	return NewScannerWithOps(guard, ScannerOps{Lstat: lstat, Canonicalize: canonicalizePaths})
}

// The rules and the confinement macOS uses that are portable.
var (
	FoldsToGitForTest        = foldname.IsGit
	AmbiguousExcludedForTest = ambiguousExcluded
	AliasedLinkForTest       = aliasedLink
	OpenInRootForTest        = openInRoot
	FdRealPathForTest        = fdRealPath
)
