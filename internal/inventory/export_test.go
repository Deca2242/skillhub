package inventory

import "github.com/Deca2242/skillhub/internal/shared/paths"

// ExcludedFoldForTest exposes excludedCheck so case-insensitive matching can
// be tested on Linux.
func ExcludedFoldForTest(p paths.Paths, path string, fold bool) bool {
	return excludedCheck(p, path, fold, nil)
}

// IsGitEntryForTest exposes isGitEntry so case-insensitive .git matching can
// be tested on Linux.
func IsGitEntryForTest(p paths.Paths, dir, name string, fold bool, sameFile func(a, b string) (bool, error)) bool {
	return isGitEntry(p, dir, name, fold, sameFile)
}
