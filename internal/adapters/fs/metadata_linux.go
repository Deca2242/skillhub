package fs

import (
	"errors"
	iofs "io/fs"

	"golang.org/x/sys/unix"
)

// EntryMetadata inspects path without following a final symlink and reports
// its hard-link count and whether any extended attributes or POSIX ACLs are
// present. Inability to inspect any of these returns an error rather than
// treating it as absence.
func (f *FileOps) EntryMetadata(path string) (nlink uint64, hasXattrs, hasACLs bool, err error) {
	if err := f.check("metadata", path); err != nil {
		return 0, false, false, err
	}
	var st unix.Stat_t
	for {
		err = unix.Lstat(path, &st)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err != nil {
		return 0, false, false, &iofs.PathError{Op: "lstat", Path: path, Err: err}
	}
	var sz int
	for {
		sz, err = unix.Llistxattr(path, nil)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err != nil {
		return 0, false, false, &iofs.PathError{Op: "llistxattr", Path: path, Err: err}
	}
	if sz > 0 {
		hasXattrs = true
	}
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFREG, unix.S_IFDIR:
		hasACLs, err = hasPOSIXACL(path, "system.posix_acl_access")
		if err != nil {
			return 0, false, false, err
		}
		if !hasACLs && st.Mode&unix.S_IFMT == unix.S_IFDIR {
			hasACLs, err = hasPOSIXACL(path, "system.posix_acl_default")
			if err != nil {
				return 0, false, false, err
			}
		}
	}
	return uint64(st.Nlink), hasXattrs, hasACLs, nil
}

func hasPOSIXACL(path, attr string) (bool, error) {
	var err error
	for {
		_, err = unix.Lgetxattr(path, attr, nil)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err == nil {
		return true, nil
	}
	if errors.Is(err, unix.ENODATA) {
		return false, nil
	}
	return false, &iofs.PathError{Op: "lgetxattr", Path: path, Err: err}
}
