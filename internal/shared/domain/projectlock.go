package domain

// ProjectLock is the skills-lock.json of a project as skillhub reads it
// (docs/research/project-scope.md section 4).
type ProjectLock struct {
	// Version is the version found; 2 when the file does not exist.
	Version int
	// Entries are in file order.
	Entries []ProjectLockEntry
	// Revision is the SHA-256 of the file bytes; empty when it does not exist.
	Revision string
}

// ProjectLockEntry decodes the fields skillhub uses; Raw is the whole entry.
type ProjectLockEntry struct {
	Name, Source, SourceType, SourceURL, SkillPath string
	Ref, Commit, ComputedHash, SkillName           string
	Raw                                            []byte
}

// RawEntry is a whole entry to add to or take out of a project lock.
type RawEntry struct {
	Name string
	Raw  []byte
}
