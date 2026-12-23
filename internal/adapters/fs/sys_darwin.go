package fs

import (
	"bytes"
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/shared/paths"
)

// The functions of this file and of sys_linux.go share their contracts.

const renameNoReplaceFlag = uint(unix.RENAME_EXCL)

// maxPathLen is MAXPATHLEN, the buffer size F_GETPATH requires.
const maxPathLen = 1024

var errChmodUnreadable = errors.New("this system cannot change the mode of an entry without read permission")

func renameFlagged(oldDirFD int, oldName string, newDirFD int, newName string, flags uint) error {
	err := unix.RenameatxNp(oldDirFD, oldName, newDirFD, newName, uint32(flags))
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) {
		return fmt.Errorf("%w: %w", errNoReplaceUnsupported, err)
	}
	return err
}

// noReplaceUnsupported reports a file system that cannot rename without
// replacing.
func noReplaceUnsupported(err error) bool {
	return errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) ||
		errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS)
}

// fdRealPath is where the kernel says the open descriptor is, spelled as the
// volume stores it: a different spelling never matches a checked path.
func fdRealPath(fd int) (string, error) {
	buf := new([maxPathLen]byte)
	// The address travels as an int, so the buffer must not move meanwhile.
	var pin runtime.Pinner
	pin.Pin(buf)
	defer pin.Unpin()
	if _, err := unix.FcntlInt(uintptr(fd), unix.F_GETPATH, int(uintptr(unsafe.Pointer(buf)))); err != nil {
		return "", os.NewSyscallError("fcntl F_GETPATH", err)
	}
	n := bytes.IndexByte(buf[:], 0)
	if n < 0 {
		return "", os.NewSyscallError("fcntl F_GETPATH", unix.ENAMETOOLONG)
	}
	return string(buf[:n]), nil
}

// fsyncFD asks the drive to flush, which fsync alone does not do on macOS, and
// falls back to fsync where the file system has no such request.
func fsyncFD(fd int) error {
	_, err := unix.FcntlInt(uintptr(fd), unix.F_FULLFSYNC, 0)
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) ||
		errors.Is(err, unix.ENOTTY) || errors.Is(err, unix.EINVAL) {
		return unix.Fsync(fd)
	}
	return err
}

// notRegularOpenError reports an open that failed because the entry is a
// link, a socket or another thing that is not a file.
func notRegularOpenError(err error) bool {
	return errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENXIO) || errors.Is(err, unix.EOPNOTSUPP)
}

// The volume may ignore case, so every spelling it could accept counts.
const canonicalizePaths = true

func isGitName(name string) bool { return foldname.IsGit(name) }

func ambiguousName(name string, isDir bool) bool { return ambiguousExcluded(name, isDir) }

func checkLinkAlias(guard paths.Guard, rootPath, rawTarget, skillPath string) error {
	return aliasedLink(guard, rootPath, rawTarget, skillPath)
}

// chmodNoFollow changes the mode of path, which the guard already accepted,
// without following a final symlink. There is no O_PATH: the entry is opened
// for reading, without blocking on a FIFO, so one that cannot be read is
// refused rather than changed by path.
func chmodNoFollow(guard paths.Guard, path string, perm iofs.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return &iofs.PathError{Op: "chmod", Path: path, Err: errors.Unwrap(err)}
	}
	// Opening a device can act on it.
	if m := info.Mode(); !m.IsRegular() && !m.IsDir() && m&(iofs.ModeSymlink|iofs.ModeNamedPipe) == 0 {
		return &iofs.PathError{Op: "chmod", Path: path, Err: unix.ENOTSUP}
	}
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if errors.Is(err, unix.EACCES) {
		return &iofs.PathError{Op: "chmod", Path: path, Err: fmt.Errorf("%w: %w", errChmodUnreadable, unix.EACCES)}
	}
	if err != nil {
		return &iofs.PathError{Op: "chmod", Path: path, Err: errors.Unwrap(err)}
	}
	realPath, err := fdRealPath(int(f.Fd()))
	if err == nil {
		err = guard.Check(realPath)
	}
	if err == nil {
		err = f.Chmod(perm)
	}
	return errors.Join(err, f.Close())
}
