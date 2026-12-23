package skillslock_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/shared/orderedjson"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

func foreignFileOps() ports.FileOps {
	return fsadapter.NewFileOps(paths.Guard{})
}

func readForeignWithDeadline(t *testing.T, path string, d time.Duration) (err error) {
	t.Helper()
	files := foreignFileOps()
	done := make(chan error, 1)
	go func() {
		_, callErr := skillslock.ReadForeign(files, path)
		done <- callErr
	}()
	select {
	case err = <-done:
		return err
	case <-time.After(d):
		t.Fatalf("ReadForeign(%q) blocked longer than %s", path, d)
		return nil
	}
}

func writeForeignTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func makeForeignLockJSON(entries int, pad int) []byte {
	var b strings.Builder
	b.WriteString(`{"version":3,"skills":{`)
	for i := range entries {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"s-%03d":{"source":"o/r","sourceType":"github","skillPath":"SKILL.md"}`, i)
	}
	b.WriteString("}}")
	if pad > 0 {
		b.WriteString(strings.Repeat(" ", pad))
	}
	return []byte(b.String())
}

func TestReadForeignValidAndSymlink(t *testing.T) {
	src := filepath.Join("testdata", "foreign-valid.json")
	link := filepath.Join(t.TempDir(), "linked-lock.json")
	abs, err := filepath.Abs(src)
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	if err := os.Symlink(abs, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	for _, tc := range []struct {
		name string
		path string
	}{
		{name: "regular file", path: abs},
		{name: "symlink to regular file", path: link},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lock, err := skillslock.ReadForeign(foreignFileOps(), tc.path)
			if err != nil {
				t.Fatalf("ReadForeign: %v", err)
			}
			if lock.Version != 3 {
				t.Errorf("Version = %d, want 3", lock.Version)
			}
			if lock.Revision == "" {
				t.Error("Revision is empty")
			}
			names := make([]string, 0, len(lock.Entries))
			for _, e := range lock.Entries {
				names = append(names, e.Name)
			}
			want := []string{"go-testing", "ui-taste", "pinned"}
			if !slices.Equal(names, want) {
				t.Errorf("entries = %v, want %v", names, want)
			}
			if got := lock.Entries[0].Commit; got != "0123456789abcdef0123456789abcdef01234567" {
				t.Errorf("go-testing commit = %q", got)
			}
			if got := lock.Entries[1].SourceBaseURL; got != "https://uizze.sh" {
				t.Errorf("ui-taste sourceBaseUrl = %q", got)
			}
			if got := lock.Entries[1].WellKnownDigest; !strings.HasPrefix(got, "sha256:") {
				t.Errorf("ui-taste wellKnownDigest = %q", got)
			}
			if got := lock.Entries[2].Ref; got != "v2" {
				t.Errorf("pinned ref = %q, want v2", got)
			}
		})
	}
}

func TestReadForeignRejectsNonRegularWithoutBlocking(t *testing.T) {
	dir := t.TempDir()

	fifo := filepath.Join(dir, "lock.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	fifoLink := filepath.Join(dir, "fifo-link")
	if err := os.Symlink(fifo, fifoLink); err != nil {
		t.Fatalf("symlink fifo: %v", err)
	}

	// Unix domain socket paths are capped around 108 bytes on Linux, so use a
	// short temp directory instead of t.TempDir() inside testsupport's root.
	sockDir, err := os.MkdirTemp("/var/tmp", "skh-s.")
	if err != nil {
		t.Fatalf("mkdirtemp for socket: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "l.sock")
	sfd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatalf("unix socket: %v", err)
	}
	defer unix.Close(sfd)
	if err := unix.Bind(sfd, &unix.SockaddrUnix{Name: sock}); err != nil {
		t.Fatalf("bind unix socket %q: %v", sock, err)
	}
	sockLink := filepath.Join(dir, "sock-link")
	if err := os.Symlink(sock, sockLink); err != nil {
		t.Fatalf("symlink socket: %v", err)
	}

	subDir := filepath.Join(dir, "subdir")
	if err := os.Mkdir(subDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	dirLink := filepath.Join(dir, "dir-link")
	if err := os.Symlink(subDir, dirLink); err != nil {
		t.Fatalf("symlink dir: %v", err)
	}

	loopA := filepath.Join(dir, "loop-a")
	loopB := filepath.Join(dir, "loop-b")
	if err := os.Symlink(loopB, loopA); err != nil {
		t.Fatalf("symlink loopA: %v", err)
	}
	if err := os.Symlink(loopA, loopB); err != nil {
		t.Fatalf("symlink loopB: %v", err)
	}

	for _, tc := range []struct {
		name string
		path string
	}{
		{name: "fifo", path: fifo},
		{name: "symlink to fifo", path: fifoLink},
		{name: "unix socket", path: sock},
		{name: "symlink to unix socket", path: sockLink},
		{name: "directory", path: subDir},
		{name: "symlink to directory", path: dirLink},
		{name: "device /dev/null", path: "/dev/null"},
		{name: "symlink loop", path: loopA},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := readForeignWithDeadline(t, tc.path, 2*time.Second)
			if !errors.Is(err, skillslock.ErrForeignNotRegular) {
				t.Errorf("ReadForeign(%s) error = %v, want ErrForeignNotRegular", tc.name, err)
			}
			if tc.name != "symlink loop" && !errors.Is(err, ports.ErrNotRegular) {
				t.Errorf("ReadForeign(%s) error = %v, want ports.ErrNotRegular", tc.name, err)
			}
		})
	}
}

func TestReadForeignMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist.json")
	_, err := skillslock.ReadForeign(foreignFileOps(), path)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadForeign missing error = %v, want fs.ErrNotExist", err)
	}
}

func TestReadForeignSizeLimits(t *testing.T) {
	files := foreignFileOps()
	base := makeForeignLockJSON(1, 0)
	exact := makeForeignLockJSON(1, int(skillslock.MaxForeignBytes)-len(base))
	if int64(len(exact)) != skillslock.MaxForeignBytes {
		t.Fatalf("exact length = %d, want %d", len(exact), skillslock.MaxForeignBytes)
	}
	over := append(bytes.Clone(exact), ' ')

	exactPath := writeForeignTemp(t, "exact.json", exact)
	if _, err := skillslock.ReadForeign(files, exactPath); err != nil {
		t.Fatalf("exact MaxForeignBytes failed: %v", err)
	}

	overPath := writeForeignTemp(t, "over.json", over)
	if _, err := skillslock.ReadForeign(files, overPath); !errors.Is(err, skillslock.ErrForeignTooLarge) || !errors.Is(err, ports.ErrFileTooLarge) {
		t.Errorf("MaxForeignBytes+1 error = %v, want ErrForeignTooLarge and ports.ErrFileTooLarge", err)
	}

	overLink := filepath.Join(t.TempDir(), "over-link.json")
	if err := os.Symlink(overPath, overLink); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := skillslock.ReadForeign(files, overLink); !errors.Is(err, skillslock.ErrForeignTooLarge) || !errors.Is(err, ports.ErrFileTooLarge) {
		t.Errorf("symlink to MaxForeignBytes+1 error = %v, want ErrForeignTooLarge and ports.ErrFileTooLarge", err)
	}
}

func TestReadForeignEntryLimits(t *testing.T) {
	files := foreignFileOps()
	okPath := writeForeignTemp(t, "200.json", makeForeignLockJSON(200, 0))
	lock, err := skillslock.ReadForeign(files, okPath)
	if err != nil {
		t.Fatalf("200 entries failed: %v", err)
	}
	if len(lock.Entries) != 200 {
		t.Errorf("got %d entries, want 200", len(lock.Entries))
	}

	tooManyPath := writeForeignTemp(t, "201.json", makeForeignLockJSON(201, 0))
	if _, err := skillslock.ReadForeign(files, tooManyPath); !errors.Is(err, skillslock.ErrForeignTooManyEntries) {
		t.Errorf("201 entries error = %v, want ErrForeignTooManyEntries", err)
	}
}

func TestReadForeignVersion(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{name: "version 2", data: `{"version":2,"skills":{}}`},
		{name: "version 4", data: `{"version":4,"skills":{}}`},
		{name: "version string", data: `{"version":"3","skills":{}}`},
		{name: "version float", data: `{"version":3.0,"skills":{}}`},
		{name: "version missing", data: `{"skills":{}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := writeForeignTemp(t, "v.json", []byte(tc.data))
			_, err := skillslock.ReadForeign(foreignFileOps(), p)
			if !errors.Is(err, skillslock.ErrForeignVersion) {
				t.Errorf("error = %v, want ErrForeignVersion", err)
			}
			if !errors.Is(err, ports.ErrUnsupportedLockVersion) {
				t.Errorf("error = %v, want ports.ErrUnsupportedLockVersion", err)
			}
		})
	}
}

func TestReadForeignDuplicateKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{name: "duplicate top-level key", data: `{"version":3,"version":3,"skills":{}}`},
		{name: "duplicate skill key", data: `{"version":3,"skills":{"a":{"source":"o/r"},"a":{"source":"o/r"}}}`},
		{name: "duplicate nested key", data: `{"version":3,"skills":{"a":{"source":"o/r","source":"evil/r"}}}`},
		{name: "escaped duplicate key", data: `{"version":3,"skills":{"a":{"source":"o/r"},"\u0061":{"source":"evil/r"}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := writeForeignTemp(t, "dup.json", []byte(tc.data))
			_, err := skillslock.ReadForeign(foreignFileOps(), p)
			if !errors.Is(err, skillslock.ErrForeignDuplicateKey) {
				t.Errorf("error = %v, want ErrForeignDuplicateKey", err)
			}
			if !errors.Is(err, orderedjson.ErrDuplicateKey) {
				t.Errorf("error = %v, want orderedjson.ErrDuplicateKey", err)
			}
		})
	}
}

func TestReadForeignMalformed(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{name: "invalid json", data: `{`},
		{name: "trailing garbage", data: `{"version":3,"skills":{}} extra`},
		{name: "root array", data: `[]`},
		{name: "skills array", data: `{"version":3,"skills":[]}`},
		{name: "entry string", data: `{"version":3,"skills":{"a":"bad"}}`},
		{name: "field non-string", data: `{"version":3,"skills":{"a":{"source":123}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := writeForeignTemp(t, "bad.json", []byte(tc.data))
			_, err := skillslock.ReadForeign(foreignFileOps(), p)
			if !errors.Is(err, skillslock.ErrForeignMalformed) {
				t.Errorf("error = %v, want ErrForeignMalformed", err)
			}
			if !errors.Is(err, skillslock.ErrMalformedLock) {
				t.Errorf("error = %v, want ErrMalformedLock", err)
			}
		})
	}
}

func TestReadForeignSentinelsAreDistinct(t *testing.T) {
	sentinels := []error{
		skillslock.ErrForeignNotRegular,
		skillslock.ErrForeignTooLarge,
		skillslock.ErrForeignVersion,
		skillslock.ErrForeignTooManyEntries,
		skillslock.ErrForeignDuplicateKey,
		skillslock.ErrForeignMalformed,
	}
	for i, a := range sentinels {
		for j, b := range sentinels {
			if i != j && errors.Is(a, b) {
				t.Errorf("sentinel %d (%v) matches sentinel %d (%v)", i, a, j, b)
			}
		}
	}
}
