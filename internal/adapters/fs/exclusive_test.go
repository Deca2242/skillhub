package fs_test

import (
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

var _ ports.ExclusiveFiles = (*fsadapter.FileOps)(nil)

func TestCreateExclusiveMakesAnEmptyFileWithTheMode(t *testing.T) {
	root := t.TempDir()
	ops := fsadapter.NewFileOps(paths.NewGuard(""))
	p := filepath.Join(root, "x.lock")
	if err := ops.CreateExclusive(p, 0o600); err != nil {
		t.Fatalf("CreateExclusive: %v", err)
	}
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() != 0 || info.Mode().Perm() != 0o600 {
		t.Fatalf("got %v, %v", info, err)
	}
}

func TestCreateExclusiveRefusesAnythingThere(t *testing.T) {
	root := t.TempDir()
	ops := fsadapter.NewFileOps(paths.NewGuard(""))
	secret := filepath.Join(root, "secret")
	if err := os.WriteFile(secret, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	plant := map[string]func(p string){
		"file":      func(p string) { _ = os.WriteFile(p, []byte("a"), 0o600) },
		"dir":       func(p string) { _ = os.Mkdir(p, 0o755) },
		"live link": func(p string) { _ = os.Symlink(secret, p) },
		"dangling":  func(p string) { _ = os.Symlink(filepath.Join(root, "nowhere"), p) },
	}
	for name, mk := range plant {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(root, "t-"+name)
			mk(p)
			err := ops.CreateExclusive(p, 0o600)
			if !errors.Is(err, iofs.ErrExist) {
				t.Fatalf("want ErrExist, got %v", err)
			}
		})
	}
	if b, _ := os.ReadFile(secret); string(b) != "keep" {
		t.Fatalf("a link target was written: %q", b)
	}
}

func TestCreateExclusiveRefusesAForbiddenParent(t *testing.T) {
	base := t.TempDir()
	forbidden := filepath.Join(base, "forbidden")
	if err := os.Mkdir(forbidden, 0o755); err != nil {
		t.Fatal(err)
	}
	ops := fsadapter.NewFileOps(paths.NewGuard(forbidden))
	if err := ops.CreateExclusive(filepath.Join(forbidden, "x"), 0o600); !errors.Is(err, paths.ErrForbidden) {
		t.Fatalf("want ErrForbidden, got %v", err)
	}
	link := filepath.Join(base, "via")
	if err := os.Symlink(forbidden, link); err != nil {
		t.Fatal(err)
	}
	if err := ops.CreateExclusive(filepath.Join(link, "x"), 0o600); !errors.Is(err, paths.ErrForbidden) {
		t.Fatalf("through a parent link: want ErrForbidden, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(forbidden, "x")); err == nil {
		t.Fatal("a file was created in the forbidden folder")
	}
}

func TestCreateExclusiveHasOneWinner(t *testing.T) {
	root := t.TempDir()
	ops := fsadapter.NewFileOps(paths.NewGuard(""))
	p := filepath.Join(root, "race.lock")
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ops.CreateExclusive(p, 0o600) == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d winners", wins)
	}
}

func TestModTimeDoesNotFollowALink(t *testing.T) {
	root := t.TempDir()
	ops := fsadapter.NewFileOps(paths.NewGuard(""))
	target := filepath.Join(root, "t")
	link := filepath.Join(root, "l")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(target, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	got, err := ops.ModTime(link)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(got) > 5*time.Minute {
		t.Fatalf("followed the link: %v", got)
	}
	if _, err := ops.ModTime(filepath.Join(root, "none")); !errors.Is(err, iofs.ErrNotExist) {
		t.Fatalf("want ErrNotExist, got %v", err)
	}
}
