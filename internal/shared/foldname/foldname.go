// Package foldname reads a file name as a volume that ignores case may read
// it. A check that compares names byte for byte misses those spellings.
package foldname

import (
	"path/filepath"
	"runtime"
	"strings"
)

// VolumesFold reports whether the volumes of this system usually ignore case.
const VolumesFold = runtime.GOOS == "darwin"

// Fold is how a volume that ignores case may read name. HFS+ also skips some
// invisible code points, which is how ".git" was once spelled past a check
// (CVE-2014-9390).
func Fold(name string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		switch {
		case r >= 0x200c && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x206a && r <= 0x206f, r == 0xfeff:
			return -1
		}
		return r
	}, name))
}

// IsGit reports whether such a volume may treat name as ".git".
func IsGit(name string) bool { return Fold(name) == ".git" }

// Path folds every component of p, cleaned.
func Path(p string) string {
	sep := string(filepath.Separator)
	parts := strings.Split(filepath.Clean(p), sep)
	for i := range parts {
		parts[i] = Fold(parts[i])
	}
	return strings.Join(parts, sep)
}
