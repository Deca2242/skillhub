package fs

import (
	"errors"
	iofs "io/fs"
)

// errACLsUnreadable is why operations on git clones are refused here: macOS
// keeps ACLs out of the extended attributes, so they cannot be ruled out.
var errACLsUnreadable = errors.New("this system cannot read ACLs, so operations on git clones are not supported")

// EntryMetadata always refuses on macOS after the guard: reporting "no ACLs"
// without looking would let a clone be changed and lose them.
func (f *FileOps) EntryMetadata(path string) (nlink uint64, hasXattrs, hasACLs bool, err error) {
	if err := f.check("metadata", path); err != nil {
		return 0, false, false, err
	}
	return 0, false, false, &iofs.PathError{Op: "metadata", Path: path, Err: errACLsUnreadable}
}
