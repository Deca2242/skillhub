package ports

import (
	"errors"
	"fmt"
	"strings"
)

// ErrScanIncomplete matches, through errors.Is, any *IncompleteScanError.
var ErrScanIncomplete = errors.New("the directory could not be read completely")

// Unreadable is one path a scan could not read.
type Unreadable struct {
	// Path is the directory or entry that could not be read.
	Path string
	// Vanished is true when the path was listed and then reported as not
	// existing before it could be read: its absence was never checked.
	Vanished bool
	// Err is the cause, kept for messages only.
	Err error
}

// IncompleteScanError is returned by SkillDirScanner.Scan together with the
// entries it did read. A caller that does not handle it treats it as a failure
// like any other error. It deliberately has no Unwrap and its Is only matches
// ErrScanIncomplete, so errors.Is(err, fs.ErrNotExist) is false even when a
// cause was ENOENT: an absence that was not checked is not "does not exist".
type IncompleteScanError struct {
	// Dir is the directory that was scanned.
	Dir        string
	Unreadable []Unreadable
}

func (e *IncompleteScanError) Error() string {
	paths := make([]string, len(e.Unreadable))
	for i, u := range e.Unreadable {
		paths[i] = u.Path
	}
	return fmt.Sprintf("scan %s: could not read %s", e.Dir, strings.Join(paths, ", "))
}

// Is lets errors.Is match ErrScanIncomplete.
func (e *IncompleteScanError) Is(target error) bool { return target == ErrScanIncomplete }
