package projectcopy

import (
	"errors"
	"fmt"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

// ErrLockUnreadable means the project's skills-lock.json cannot be read, or
// is of a version skillhub does not read, so nothing can be said about what
// it records (docs/design-v3.md, rule R6).
var ErrLockUnreadable = errors.New("the project skills lock cannot be read")

// Observer is the read-only part of the project port the search uses.
type Observer interface {
	ObserveSkill(projectDir, root, name string) (exists bool, foreign bool, tree treehash.Tree, err error)
	ObserveLink(projectDir, root, name string) (exists bool, isLink bool, target string, err error)
}

// Missing is a lock entry whose skill is not in the project.
type Missing struct {
	// Name is the entry's key in the lock.
	Name string
	// Folder is the folder npx skills gives it (SanitizeName of Name).
	Folder string
	Entry  domain.ProjectLockEntry
}

// Unread is a place the search could not read. An entry whose place is
// unread is not reported missing: nothing is decided over what was not read.
type Unread struct {
	Path   string
	Reason string
}

// MissingReport is what Find found.
type MissingReport struct {
	Missing []Missing
	Unread  []Unread
}

// Finder looks for the lock entries of a project whose skill is not there.
// It only reads (docs/design-v3.md 6.4).
type Finder struct {
	ProjectDir string
	Project    Observer
	Lock       Lock
}

// Find reads the project lock and, for each entry, both approved skill roots.
// An entry is missing only when neither root holds a folder or a link of its
// name, which both were read; a folder without a SKILL.md or with edited
// files still counts as there, because a restore would never write over it.
// A lock that cannot be read is ErrLockUnreadable.
func (f Finder) Find() (MissingReport, error) {
	lock, err := f.Lock.Read()
	if err != nil {
		return MissingReport{}, fmt.Errorf("%w: %w", ErrLockUnreadable, err)
	}
	if lock.Version != 1 && lock.Version != 2 {
		return MissingReport{}, fmt.Errorf("%w: version %d", ErrLockUnreadable, lock.Version)
	}
	var out MissingReport
	for _, e := range lock.Entries {
		folder := SanitizeName(e.Name)
		present, unread := false, false
		for _, root := range []string{rootAgents, rootClaude} {
			here, why := f.look(root, folder)
			present = present || here
			if why != "" {
				unread = true
				out.Unread = append(out.Unread, Unread{Path: root + "/" + folder, Reason: why})
			}
		}
		if !present && !unread {
			out.Missing = append(out.Missing, Missing{Name: e.Name, Folder: folder, Entry: e})
		}
	}
	return out, nil
}

// look says whether root/name is a folder or a link, or why it could not be
// told.
func (f Finder) look(root, name string) (present bool, unread string) {
	exists, _, _, err := f.Project.ObserveLink(f.ProjectDir, root, name)
	if err != nil {
		return false, err.Error()
	}
	if exists {
		return true, ""
	}
	exists, _, _, err = f.Project.ObserveSkill(f.ProjectDir, root, name)
	if err != nil {
		return false, err.Error()
	}
	return exists, ""
}
