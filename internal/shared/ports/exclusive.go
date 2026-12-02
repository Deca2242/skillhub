package ports

import (
	"errors"
	"io/fs"
	"time"
)

// ErrProjectLockBusy reports a project lock mutex that stayed held.
var ErrProjectLockBusy = errors.New("another process holds the project skills lock")

// ExclusiveFiles creates files that must not exist yet. It is a narrow port
// apart from FileOps so the read-only and fake FileOps keep compiling.
type ExclusiveFiles interface {
	// CreateExclusive creates the empty regular file path. It fails with an
	// error matching fs.ErrExist when anything is there, a symlink included.
	// It opens the verified parent without following links, creates with
	// O_CREAT|O_EXCL|O_NOFOLLOW relative to that descriptor and syncs the
	// parent.
	CreateExclusive(path string, perm fs.FileMode) error
	// ModTime returns the modification time of path without following a
	// final symlink.
	ModTime(path string) (time.Time, error)
}
