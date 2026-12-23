package fs

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// rootEscapes is the text of the unexported os error for a path that leaves
// its Root; the staging tests through os.Root fail if Go changes it.
const rootEscapes = "path escapes from parent"

// openInRoot opens rel below root and returns a descriptor the caller owns.
// It is the confinement of systems without openat2: os.Root follows the links
// that stay inside and refuses absolute ones and those that leave, reported as
// EXDEV like openat2 does. O_NONBLOCK keeps a FIFO from blocking the open.
func openInRoot(root *os.Root, rel string, flags int) (int, error) {
	f, err := root.OpenFile(rel, flags|unix.O_NONBLOCK, 0)
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			if pe.Err.Error() == rootEscapes {
				return -1, unix.EXDEV
			}
			return -1, pe.Err
		}
		return -1, err
	}
	defer f.Close() //nolint:errcheck // read-only handle; the duplicate stays open.
	return unix.FcntlInt(f.Fd(), unix.F_DUPFD_CLOEXEC, 0)
}
