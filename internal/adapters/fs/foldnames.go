package fs

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Deca2242/skillhub/internal/shared/contenthash"
	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/shared/paths"
)

// ambiguousExcluded reports a name that is not excluded from a copy as written
// but would be on a volume that ignores case. Every excluded name is lower case.
func ambiguousExcluded(name string, isDir bool) bool {
	return !contenthash.Excluded(name, isDir) && contenthash.Excluded(foldname.Fold(name), isDir)
}

// aliasedLink refuses a link that reaches skillPath under another spelling: a
// byte comparison misses it on a volume that ignores case or normalizes names,
// and removing the skill would leave the link dangling.
func aliasedLink(guard paths.Guard, rootPath, rawTarget, skillPath string) error {
	target := rawTarget
	if !filepath.IsAbs(target) {
		target = filepath.Join(rootPath, target)
	}
	target = filepath.Clean(target)
	if target == skillPath || guard.Check(target) != nil {
		return nil
	}
	got, err := os.Lstat(target)
	if err != nil {
		return nil // nothing is reachable under that spelling
	}
	want, err := os.Lstat(skillPath)
	if err != nil {
		return &os.PathError{Op: "lstat", Path: skillPath, Err: err}
	}
	if os.SameFile(got, want) {
		return fmt.Errorf("%w: %s reaches %s under another spelling", ErrProjectScopeUnproven, target, skillPath)
	}
	return nil
}
