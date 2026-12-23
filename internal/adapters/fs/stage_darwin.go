package fs

import (
	"os"
	"path/filepath"

	"github.com/Deca2242/skillhub/internal/shared/paths"
)

// SourceHooks changes what SourceOps does, for tests.
type SourceHooks struct {
	// MaxFiles and MaxBytes replace the limits of one copy when non-zero.
	MaxFiles int
	MaxBytes int64
}

type sourceSys struct{}

// NewSourceOpsWithHooks is NewSourceOps with the hooks of tests.
func NewSourceOpsWithHooks(guard paths.Guard, h SourceHooks) *SourceOps {
	return newSourceOps(guard, h.MaxFiles, h.MaxBytes)
}

// sourceRoot is the pinned source folder of one copy.
type sourceRoot = *os.Root

// openSourceRoot ends the path in "/." so that anything that is not a folder,
// a FIFO included, fails without being opened.
func openSourceRoot(src string) (sourceRoot, error) {
	return os.OpenRoot(src + string(filepath.Separator) + ".")
}

func closeSourceRoot(root sourceRoot) { _ = root.Close() }

func sourceRealPath(root sourceRoot) (string, error) {
	f, err := root.Open(".")
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read-only handle; a close error loses nothing.
	return fdRealPath(int(f.Fd()))
}

// open opens rel below the source root, refusing what leaves it.
func (st *stager) open(rel string, flags int) (int, error) {
	fd, err := openInRoot(st.root, rel, flags)
	if err != nil {
		return -1, sourceOpenError(rel, err)
	}
	return fd, nil
}
