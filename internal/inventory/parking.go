package inventory

import (
	"path/filepath"

	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// IsParkingFolder reports whether e, listed in the store, is the parking
// folder: it is named OffDirName, or it has that name in another case, has no
// SKILL.md and SameFile confirms it is OffDirName, as on a volume that ignores
// case. With a SKILL.md it is a skill of that name, as anywhere else. A
// SameFile error, or a file port without it, never merges the two names.
func IsParkingFolder(files any, store string, e ports.DirEntry) bool {
	if e.Name == OffDirName {
		return true
	}
	return !e.HasSkillMD && e.Kind == ports.EntryDir && isOffSpelling(files, store, e.Name)
}

// isOffSpelling reports whether the volume reads name, in the store, as
// OffDirName.
func isOffSpelling(files any, store, name string) bool {
	sf, ok := files.(sameFileChecker)
	if !ok || foldname.Fold(name) != foldname.Fold(OffDirName) {
		return false
	}
	same, err := sf.SameFile(filepath.Join(store, name), filepath.Join(store, OffDirName))
	return err == nil && same
}
