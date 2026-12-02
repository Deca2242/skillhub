package ports

import "github.com/Deca2242/skillhub/internal/shared/domain"

// ProjectLockStore reads and writes the skills-lock.json at the root of a
// project; an instance is bound to one project. Writes refuse any version
// other than 2 (ErrUnsupportedLockVersion) and a lock that is a symlink, hold
// the mutex only while they read, compare and write, and never touch the
// global lock.
type ProjectLockStore interface {
	// Read returns the lock; a missing file is an empty version 2 lock with
	// an empty revision. Version 1 is read but never written.
	Read() (domain.ProjectLock, error)
	// Add inserts every entry in its sorted position, all or none. It fails
	// with ErrLockMoved when the revision is not expectedRevision, with
	// ErrLockEntryExists when a key is there, with ErrRefNotAllowed when an
	// entry carries a ref, and with ErrProjectLockBusy.
	Add(expectedRevision string, entries []domain.RawEntry) error
	// Remove takes entries out only when each one is exactly its bytes
	// (ErrLockMoved otherwise).
	Remove(expected []domain.RawEntry) error
	// DropEmpty deletes the lock only when it is exactly the empty version 2
	// lock.
	DropEmpty() error
}
