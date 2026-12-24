package fs

import (
	iofs "io/fs"

	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// EntryMetadata always refuses on macOS after the guard: reporting "no ACLs"
// without looking would let a clone be changed and lose them: macOS keeps ACLs
// out of the extended attributes, so they cannot be ruled out.
func (f *FileOps) EntryMetadata(path string) (nlink uint64, hasXattrs, hasACLs bool, err error) {
	if err := f.check("metadata", path); err != nil {
		return 0, false, false, err
	}
	return 0, false, false, &iofs.PathError{Op: "metadata", Path: path, Err: ports.ErrACLsUnreadable}
}
