package testsupport

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// FoldsCase reports whether the volume holding dir, an existing directory of
// the test, finds a name under another letter case. It asks the volume, not
// GOOS: Linux has folding volumes and macOS has case-sensitive ones.
func FoldsCase(tb testing.TB, dir string) bool {
	tb.Helper()
	f, err := os.CreateTemp(dir, "case-probe-*")
	if err != nil {
		tb.Fatalf("probe the volume of %s: %v", dir, err)
	}
	if err := f.Close(); err != nil {
		tb.Fatalf("probe the volume of %s: %v", dir, err)
	}
	defer func() {
		if err := os.Remove(f.Name()); err != nil {
			tb.Errorf("remove the case probe: %v", err)
		}
	}()
	_, err = os.Lstat(filepath.Join(dir, strings.ToUpper(filepath.Base(f.Name()))))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		tb.Fatalf("probe the volume of %s: %v", dir, err)
	}
	return err == nil
}

// RequireCaseSensitive skips a test that needs two names differing only in
// case as two entries of dir: a folding volume holds only one of them.
func RequireCaseSensitive(tb testing.TB, dir string) {
	tb.Helper()
	if FoldsCase(tb, dir) {
		tb.Skip("this volume ignores case: two names differing only in case cannot both exist")
	}
}

// RequireCloneMetadata skips a test that needs the real file adapter to accept
// a git clone. On macOS it refuses every clone by design, because ACLs are not
// in the extended attributes and cannot be ruled out. It depends on the
// adapter's build, so GOOS decides.
func RequireCloneMetadata(tb testing.TB) {
	tb.Helper()
	if runtime.GOOS == "darwin" {
		tb.Skip("macOS cannot read ACLs, so operations on git clones are refused")
	}
}
