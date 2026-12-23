package fs

import (
	"errors"
	iofs "io/fs"
	"os"
	"strconv"

	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/shared/paths"
)

// The functions of this file and of sys_darwin.go share their contracts.

const renameNoReplaceFlag = unix.RENAME_NOREPLACE

func renameFlagged(oldDirFD int, oldName string, newDirFD int, newName string, flags uint) error {
	return unix.Renameat2(oldDirFD, oldName, newDirFD, newName, flags)
}

// noReplaceUnsupported reports a kernel or file system that cannot rename
// without replacing.
func noReplaceUnsupported(err error) bool {
	return errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS)
}

// fdRealPath is where the kernel says the open descriptor is.
func fdRealPath(fd int) (string, error) {
	return os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
}

// fsyncFD makes what fd holds durable.
func fsyncFD(fd int) error { return unix.Fsync(fd) }

// notRegularOpenError reports an open that failed because the entry is a
// link, a socket or another thing that is not a file.
func notRegularOpenError(err error) bool {
	return errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENXIO)
}

// The file systems skillhub works on here tell names apart byte for byte.
const canonicalizePaths = false

func isGitName(name string) bool { return name == ".git" }

func ambiguousName(string, bool) bool { return false }

func checkLinkAlias(paths.Guard, string, string, string) error { return nil }

// chmodNoFollow changes the mode of path, which the guard already accepted,
// without following a final symlink.
func chmodNoFollow(guard paths.Guard, path string, perm iofs.FileMode) error {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return &iofs.PathError{Op: "chmod", Path: path, Err: err}
	}
	realPath, err := fdRealPath(fd)
	if err == nil {
		err = guard.Check(realPath)
	}
	if err == nil {
		if chErr := os.Chmod("/proc/self/fd/"+strconv.Itoa(fd), perm); chErr != nil {
			var pe *iofs.PathError
			if errors.As(chErr, &pe) {
				err = &iofs.PathError{Op: "chmod", Path: path, Err: pe.Err}
			} else {
				err = &iofs.PathError{Op: "chmod", Path: path, Err: chErr}
			}
		}
	}
	return errors.Join(err, unix.Close(fd))
}
