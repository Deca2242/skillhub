package fs

import (
	"errors"

	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/shared/paths"
)

// SourceHooks changes what SourceOps does, for tests.
type SourceHooks struct {
	// Openat2 replaces unix.Openat2.
	Openat2 func(dirfd int, path string, how *unix.OpenHow) (int, error)
	// MaxFiles and MaxBytes replace the limits of one copy when non-zero.
	MaxFiles int
	MaxBytes int64
}

type sourceSys struct {
	openat2 func(dirfd int, path string, how *unix.OpenHow) (int, error)
}

// NewSourceOpsWithHooks is NewSourceOps with the hooks of tests.
func NewSourceOpsWithHooks(guard paths.Guard, h SourceHooks) *SourceOps {
	s := newSourceOps(guard, h.MaxFiles, h.MaxBytes)
	s.sys.openat2 = unix.Openat2
	if h.Openat2 != nil {
		s.sys.openat2 = h.Openat2
	}
	return s
}

// sourceRoot is the pinned source folder of one copy.
type sourceRoot = int

func openSourceRoot(src string) (sourceRoot, error) {
	return unix.Open(src, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
}

func closeSourceRoot(root sourceRoot) { _ = unix.Close(root) }

func sourceRealPath(root sourceRoot) (string, error) { return fdRealPath(root) }

// open opens rel below the source root, refusing what leaves it.
func (st *stager) open(rel string, flags int) (int, error) {
	how := unix.OpenHow{Flags: uint64(flags | unix.O_CLOEXEC), Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_MAGICLINKS}
	fd, err := st.s.sys.openat2(st.root, rel, &how)
	if errors.Is(err, unix.ENOSYS) {
		return -1, ErrNoOpenat2
	}
	if err != nil {
		return -1, sourceOpenError(rel, err)
	}
	return fd, nil
}
