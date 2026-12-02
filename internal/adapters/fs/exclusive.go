package fs

import (
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/shared/paths"
)

// CreateExclusive implements ports.ExclusiveFiles. The parent is opened, and
// the place it really is checked against the guard, before the file is created
// relative to that descriptor with O_EXCL and O_NOFOLLOW, so nothing that is
// already there is followed or replaced.
func (f *FileOps) CreateExclusive(path string, perm iofs.FileMode) (err error) {
	clean := filepath.Clean(path)
	if clean == string(filepath.Separator) {
		return fmt.Errorf("create: %w: the root has no parent", paths.ErrInvalidPath)
	}
	dir, name := filepath.Dir(clean), filepath.Base(clean)
	if err := f.check("create", clean, dir); err != nil {
		return err
	}
	dfd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return &iofs.PathError{Op: "create", Path: dir, Err: err}
	}
	defer func() { err = errors.Join(err, unix.Close(dfd)) }()
	real, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(dfd))
	if err == nil {
		err = f.guard.Check(real)
	}
	if err != nil {
		return fmt.Errorf("create: %s: %w", dir, err)
	}
	fd, err := unix.Openat(dfd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, uint32(perm.Perm()))
	if err != nil {
		return &iofs.PathError{Op: "create", Path: clean, Err: err}
	}
	err = unix.Close(fd)
	if err == nil {
		err = unix.Fsync(dfd)
	}
	if err != nil {
		return &iofs.PathError{Op: "create", Path: clean, Err: err}
	}
	return nil
}

// ModTime implements ports.ExclusiveFiles; it does not follow a final symlink.
func (f *FileOps) ModTime(path string) (time.Time, error) {
	if err := f.check("stat", path); err != nil {
		return time.Time{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime(), nil
}
