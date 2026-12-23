package fs_test

import (
	"errors"
	"os"
	"testing"

	"golang.org/x/sys/unix"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/shared/paths"
)

func TestStageFailsClosedWithoutOpenat2(t *testing.T) {
	w := newSrcWorld(t)
	w.ops = fsadapter.NewSourceOpsWithHooks(paths.NewGuard(""), fsadapter.SourceHooks{Openat2: func(int, string, *unix.OpenHow) (int, error) { return -1, unix.ENOSYS }})
	if _, err := w.stage(); !errors.Is(err, fsadapter.ErrNoOpenat2) {
		t.Fatalf("got %v", err)
	}
}

// macOS confines the copy with os.Root instead of openat2. The confinement is
// portable, so the staging tests run again through it here.
func TestStageThroughOSRoot(t *testing.T) {
	old := newSourceOps
	t.Cleanup(func() { newSourceOps = old })
	calls := 0
	newSourceOps = func(guard paths.Guard) *fsadapter.SourceOps {
		return fsadapter.NewSourceOpsWithHooks(guard, fsadapter.SourceHooks{Openat2: func(dirfd int, rel string, how *unix.OpenHow) (int, error) {
			calls++
			dir, err := os.Readlink(fdPath(dirfd))
			if err != nil {
				return -1, err
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				return -1, err
			}
			defer root.Close() //nolint:errcheck // the returned descriptor is independent.
			return fsadapter.OpenInRootForTest(root, rel, int(how.Flags))
		}})
	}
	for name, test := range stageSharedTests {
		t.Run(name, test)
	}
	if calls == 0 {
		t.Fatal("os.Root was never used")
	}
}
