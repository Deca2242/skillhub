package fs_test

import (
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func TestReadRegularFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	link := filepath.Join(dir, "link")
	mustNoErr(t, "write", os.WriteFile(file, []byte("12345"), 0o600))
	mustNoErr(t, "link", os.Symlink(file, link))
	mustNoErr(t, "mkdir", os.Mkdir(filepath.Join(dir, "folder"), 0o755))

	mem := fakes.NewFileOps(paths.Guard{})
	mem.AddFile(file, "12345", 0o600)
	mem.AddSymlink(link, file)
	mustNoErr(t, "fake mkdir", mem.MkdirAll(filepath.Join(dir, "folder"), 0o755))

	for name, ops := range map[string]ports.FileOps{"real": fs.NewFileOps(paths.Guard{}), "fake": mem} {
		t.Run(name, func(t *testing.T) {
			got, err := ops.ReadRegularFile(file, 5)
			mustNoErr(t, "read at the limit", err)
			if string(got) != "12345" {
				t.Errorf("content = %q", got)
			}
			for _, c := range []struct {
				path  string
				limit int64
				want  error
			}{
				{file, 4, ports.ErrFileTooLarge},
				{link, 5, ports.ErrNotRegular},
				{filepath.Join(dir, "folder"), 5, ports.ErrNotRegular},
				{filepath.Join(dir, "missing"), 5, iofs.ErrNotExist},
			} {
				if _, err := ops.ReadRegularFile(c.path, c.limit); !errors.Is(err, c.want) {
					t.Errorf("%s with limit %d: error = %v, want %v", filepath.Base(c.path), c.limit, err, c.want)
				}
			}
		})
	}
}

func TestReadRegularFileNeverWaitsOnAPipe(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "pipe")
	mustNoErr(t, "mkfifo", unix.Mkfifo(pipe, 0o600))
	done := make(chan error, 1)
	go func() {
		_, err := fs.NewFileOps(paths.Guard{}).ReadRegularFile(pipe, 10)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ports.ErrNotRegular) {
			t.Errorf("error = %v, want %v", err, ports.ErrNotRegular)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading a pipe without a writer waits")
	}
}
