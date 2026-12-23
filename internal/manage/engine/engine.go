// Package engine is the version 2 operation engine (docs/design-v2.md
// sections 4, 11, 14 and 15). It owns the typed plan, the durable operation
// record and the multi-object snapshot. This first half (W2a) builds a plan,
// checks every step's preconditions against the disk, takes and verifies the
// snapshot and writes and reads the record, all under the same state lock as
// version 1. The second half (W2b) runs the steps, verifies the result,
// closes the operation, rolls it back on failure, and adds Recover and Undo.
//
// The engine declares the small interfaces it consumes; the existing adapters
// (fs.FileOps, fs.LinkOps, fs.Scanner, skillslock.Store, statefile.Store and
// clock.System) satisfy them unchanged.
package engine

import (
	"errors"
	"io/fs"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

// Files is what the engine reads and writes on disk: the record, the
// snapshot and the observation of skill folders. Every method is confined by
// the forbidden-prefix guard of the adapter.
// MkdirAll and Chmod serve only the engine's own roots: creating a missing
// level and making a folder in the trash deletable.
type Files interface {
	ports.FileContent
	ports.FileTree
	ports.FileMetadata
}

// DirReader is an optional capability on Files that lists direct directory
// entries sorted by name without following a final symlink. Whole-clone
// snapshot verification fails closed when Files does not implement it.
type DirReader interface {
	ReadDir(dir string) ([]fs.DirEntry, error)
}

// EntryMetadataReader is an optional capability on Files that inspects an
// entry's hard-link count, extended attributes, and ACLs without following a
// final symlink. Whole-clone snapshot verification fails closed when Files
// does not implement it.
type EntryMetadataReader interface {
	EntryMetadata(path string) (nlink uint64, hasXattrs, hasACLs bool, err error)
}

// SameFileChecker is an optional capability on Files that reports whether two
// paths refer to the same directory entry on disk without following a final
// symlink. fs.FileOps implements it.
type SameFileChecker interface {
	SameFile(a, b string) (bool, error)
}

// Links reads, creates and removes symlinks and moves folders, never
// replacing an existing path (ports.LinkOps).
type Links interface {
	Readlink(path string) (string, error)
	Symlink(target, path string) error
	RenameNoReplace(oldPath, newPath string) error
	RemoveLink(path, target string) error
}

// Lock reads the npx skills global lock and moves whole entries in and out
// of it (ports.LockEntries), under the exception the user approved in L32.
type Lock interface {
	Read() (domain.SkillsLock, error)
	Hash() (string, error)
	Park(name string) (domain.ParkedEntry, error)
	Unpark(entry domain.ParkedEntry) error
	Add(name string, raw []byte) error
	Remove(name string, expectedRaw []byte) (domain.ParkedEntry, error)
	// RestoreEntry replaces entry name in its place with exactly raw, which
	// must carry the same ref as the entry now; nothing else in the lock
	// changes (ports.SkillsLockStore). A lockReplace step uses it.
	RestoreEntry(name string, raw []byte) error
}

// LockDropper deletes the lock file when it holds no entry and is exactly the
// empty lock Lock.Add creates when there is none, and fails with
// ports.ErrLockChanged otherwise. Rolling back or undoing an operation whose
// preimage is "the lock did not exist" needs it (L35).
type LockDropper interface {
	DropEmpty() error
}

// ProjectLock is the skills-lock.json of the startup project
// (ports.ProjectLockStore). Only project batches use it; the global lock is
// never reached through it.
type ProjectLock interface {
	Read() (domain.ProjectLock, error)
	Add(expectedRevision string, entries []domain.RawEntry) error
	Remove(expected []domain.RawEntry) error
	DropEmpty() error
}

// State is the part of the state store the engine needs: the shared state
// lock, the version 1 operation in progress, the journal and the persisted
// state the plan's effect changes.
type State interface {
	ports.StateLocker
	ports.OperationReader
	ports.HistoryJournal
	ports.StateData
}

// Dirs lists a directory.
type Dirs interface {
	Scan(dir string) ([]ports.DirEntry, error)
}

// ProjectFS inspects, copies, removes to trash, and restores from staging an
// exact project-scoped skill directory or direct symlink without following symlinks.
type ProjectFS interface {
	ObserveSkill(projectDir, root, name string) (exists bool, foreign bool, tree treehash.Tree, err error)
	ObserveLink(projectDir, root, name string) (exists bool, isLink bool, target string, err error)
	SameDevice(projectDir, root, otherDir string) (bool, error)
	CopySkill(projectDir, root, name, dstDir string) (treehash.Tree, error)
	RemoveSkillToTrash(projectDir, root, name, trashDest string) error
	RestoreSkillFromStaging(stagingSrc, projectDir, root, name string) error
	RemoveLink(projectDir, root, name, expectedTarget string) error
	CreateLink(projectDir, root, name, target string) error
}

// Clock tells the time.
type Clock interface {
	Now() time.Time
}

// Deps are the engine's dependencies.
type Deps struct {
	Paths paths.Paths
	Files Files
	Links Links
	Lock  Lock
	// DropLock deletes an empty lock; nil makes every step that must leave
	// no lock fail with ErrLockDropUnsupported.
	DropLock LockDropper
	State    State
	Dirs     Dirs
	Clock    Clock
	// HashDir hashes a folder on disk; nil means treehash.Dir.
	HashDir func(dir string) (treehash.Tree, error)
	// ProjectDir and ProjectFS enable project-scoped plans when ProjectFS is non-nil.
	ProjectDir string
	ProjectFS  ProjectFS
	// ProjectLock is the lock of ProjectDir, for project batches (nil makes a
	// plan that touches it fail with ErrProjectScopeUnsupported).
	ProjectLock ProjectLock
}

// Engine plans, records and snapshots version 2 operations.
type Engine struct {
	d Deps
}

// New builds an Engine. It panics if Files, Links, Lock, State, Dirs,
// or Clock is nil.
func New(d Deps) *Engine {
	const constructor = "engine.New"
	ports.RequireDependency(constructor, "Files", d.Files)
	ports.RequireDependency(constructor, "Links", d.Links)
	ports.RequireDependency(constructor, "Lock", d.Lock)
	ports.RequireDependency(constructor, "State", d.State)
	ports.RequireDependency(constructor, "Dirs", d.Dirs)
	ports.RequireDependency(constructor, "Clock", d.Clock)

	if d.HashDir == nil {
		d.HashDir = treehash.Dir
	}
	return &Engine{d: d}
}

var (
	// ErrInvalidStep reports a step whose arguments are not usable: a path
	// that is not absolute and clean, an empty name or target, or an entry
	// that is not the one named.
	ErrInvalidStep = errors.New("invalid plan step")
	// ErrPrecondition reports a step whose objects are not in the state the
	// step needs, or no longer in the state the plan saw.
	ErrPrecondition = errors.New("plan precondition does not hold")
	// ErrPlanChanged reports a plan whose identifier is not the hash of its
	// content, or a lock that changed since the plan was built.
	ErrPlanChanged = errors.New("plan changed since it was shown")
	// ErrSameFile reports that a plan would remove or move a folder that is
	// the same directory entry on disk as the canonical folder or another path
	// the plan keeps or links to.
	ErrSameFile = errors.New("two paths refer to the same folder on disk")
	// ErrUnsupportedTree reports a folder the snapshot cannot keep exactly: it
	// holds a special file, it is a clone or a symlink stands where a folder
	// was expected.
	ErrUnsupportedTree = errors.New("folder cannot be kept in a snapshot")
	// ErrSnapshotMismatch reports a snapshot copy that is not the folder it
	// copies: a different tree hash or different mode bits.
	ErrSnapshotMismatch = errors.New("snapshot copy does not match its folder")
	// ErrSnapshotNotFound reports a snapshot that does not exist or is
	// incomplete.
	ErrSnapshotNotFound = errors.New("snapshot not found")
	// ErrAgentsLink reports that ~/.agents, or one of its fixed folders (the
	// store, .skillhub, the parking zone), is a symbolic link that leads to no
	// folder: it is broken, a cycle or a link to a file. Nothing runs, rolls
	// back or recovers until it leads to one again.
	ErrAgentsLink = errors.New("the link does not lead to a folder")
	// ErrV1OperationPending reports a version 1 operation that was not
	// recovered; the engine refuses to start until it is.
	ErrV1OperationPending = errors.New("a version 1 operation is pending")
	// ErrOperationPending reports a version 2 operation record that was not
	// closed or recovered.
	ErrOperationPending = errors.New("a version 2 operation is pending")
	// ErrUnsupportedRecord reports an operation record or a snapshot whose
	// format or version this binary does not know, or whose content does
	// not match its own identifiers.
	ErrUnsupportedRecord = errors.New("unsupported operation record")
	// ErrProgress reports a progress update that is not the next step.
	ErrProgress = errors.New("operation progress out of order")
	// ErrForeignState reports an object that is neither as a step needs it
	// nor as the step leaves it: somebody else changed it. The engine stops
	// without touching it and keeps the record with a diagnostic.
	ErrForeignState = errors.New("foreign state: an object changed outside the operation")
	// ErrVerify reports an operation whose final state is not the one its
	// plan promised.
	ErrVerify = errors.New("the operation did not leave the expected state")
	// ErrChangedSince reports an operation that cannot be undone because
	// something it left changed afterwards.
	ErrChangedSince = errors.New("changed since the operation")
	// ErrNothingToUndo reports a snapshot that names no version 2 operation
	// that is still undoable.
	ErrNothingToUndo = errors.New("nothing to undo")
	// ErrLockDropUnsupported reports a step that must leave no lock file
	// while the engine has no LockDropper.
	ErrLockDropUnsupported = errors.New("cannot delete the skills lock")
)
