package skillslock_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// A lock that is a symlink, on a real file system: the link stays, the file
// it leads to is the one rewritten, and a link that leads to no file is
// refused.

const lockRel = ".agents/.skill-lock.json"

// linkedLayouts plant a lock that is reached through links. plant writes data
// with mode perm and returns the regular file that holds it.
var linkedLayouts = []struct {
	name  string
	plant func(h *testsupport.Home, data string, perm fs.FileMode) string
}{
	{name: "an absolute link", plant: func(h *testsupport.Home, data string, perm fs.FileMode) string {
		target := h.WriteFileMode("dotfiles/lock.json", data, perm)
		h.Symlink(lockRel, target)
		return target
	}},
	{name: "a relative link", plant: func(h *testsupport.Home, data string, perm fs.FileMode) string {
		target := h.WriteFileMode("dotfiles/lock.json", data, perm)
		h.Symlink(lockRel, "../dotfiles/lock.json")
		return target
	}},
	{name: "a chain of links", plant: func(h *testsupport.Home, data string, perm fs.FileMode) string {
		target := h.WriteFileMode("dotfiles/real/lock.json", data, perm)
		h.Symlink("dotfiles/second.json", "real/lock.json")
		h.Symlink("links/first.json", h.Path("dotfiles/second.json"))
		h.Symlink(lockRel, "../links/first.json")
		return target
	}},
	{name: "a relative link inside a linked directory", plant: func(h *testsupport.Home, data string, perm fs.FileMode) string {
		// The link counts from data/deep/agents, not from ~/.agents: read
		// lexically it would be ~/lock.json.
		target := h.WriteFileMode("data/deep/lock.json", data, perm)
		h.Symlink("data/deep/agents/.skill-lock.json", "../lock.json")
		h.Symlink(".agents", "data/deep/agents")
		return target
	}},
	{name: "a regular lock inside a linked directory", plant: func(h *testsupport.Home, data string, perm fs.FileMode) string {
		target := h.WriteFileMode("data/agents/.skill-lock.json", data, perm)
		h.Symlink(".agents", "data/agents")
		return target
	}},
}

// lockWrites is every write of the store, over lock-v3.json.
var lockWrites = []struct {
	name string
	run  func(t *testing.T, s *skillslock.Store, orig []byte) error
}{
	{"update", func(_ *testing.T, s *skillslock.Store, _ []byte) error {
		return s.UpdateEntry("orca-cli", ports.LockEntryUpdate{
			FolderHash: "5555555555555555555555555555555555555555",
			UpdatedAt:  time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC),
		})
	}},
	{"restore", func(t *testing.T, s *skillslock.Store, orig []byte) error {
		raw := replaceOnce(t, string(entryRaw(t, orig, "orca-cli")), `"installedAt": "`, `"installedAt": "restored `)
		return s.RestoreEntry("orca-cli", []byte(raw))
	}},
	{"park", func(_ *testing.T, s *skillslock.Store, _ []byte) error {
		_, err := s.Park("orca-cli")
		return err
	}},
	{"park and unpark", func(_ *testing.T, s *skillslock.Store, _ []byte) error {
		parked, err := s.Park("orca-cli")
		if err != nil {
			return err
		}
		return s.Unpark(parked)
	}},
	{"remove", func(t *testing.T, s *skillslock.Store, orig []byte) error {
		_, err := s.Remove("orca-cli", entryRaw(t, orig, "orca-cli"))
		return err
	}},
	{"add", func(_ *testing.T, s *skillslock.Store, _ []byte) error {
		return s.Add("new-skill", []byte(newEntry))
	}},
}

// diskTree describes every entry below root without following links: its
// mode, and the content of a file or of a link.
func diskTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		var content string
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			content, err = os.Readlink(path)
		case info.Mode().IsRegular():
			var data []byte
			data, err = os.ReadFile(path)
			content = string(data)
		}
		out[strings.TrimPrefix(path, root)] = info.Mode().String() + " " + content
		return err
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

// diskStore is a store over the real adapter in the fake home.
func diskStore(h *testsupport.Home) *skillslock.Store {
	return skillslock.New(h.Paths(), fsadapter.NewFileOps(h.Paths().Guard()))
}

func readDisk(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWritesThroughALinkKeepItAndRewriteItsFile(t *testing.T) {
	orig := fixtureBytes(t, "lock-v3.json")
	for _, op := range lockWrites {
		// What the same write leaves in a lock that is a regular file.
		plain := testsupport.NewHome(t)
		plainLock := plain.WriteFileMode(lockRel, string(orig), 0o600)
		if err := op.run(t, diskStore(plain), orig); err != nil {
			t.Fatalf("%s on a regular lock: %v", op.name, err)
		}
		want := readDisk(t, plainLock)

		for _, layout := range linkedLayouts {
			t.Run(op.name+"/"+layout.name, func(t *testing.T) {
				h := testsupport.NewHome(t)
				target := layout.plant(h, string(orig), 0o600)
				wantTree := diskTree(t, h.Root())
				wantTree[strings.TrimPrefix(target, h.Root())] = "-rw------- " + want

				if err := op.run(t, diskStore(h), orig); err != nil {
					t.Fatalf("%s: %v", op.name, err)
				}
				// The whole home: the links are as they were, only the file
				// changed, its mode stayed and no temporary file is left.
				if got := diskTree(t, h.Root()); !reflect.DeepEqual(got, wantTree) {
					t.Errorf("home after %s:\n%v\nwant\n%v", op.name, got, wantTree)
				}
			})
		}
	}
}

func TestReadsFollowALink(t *testing.T) {
	orig := fixtureBytes(t, "lock-v3.json")
	for _, layout := range linkedLayouts {
		t.Run(layout.name, func(t *testing.T) {
			h := testsupport.NewHome(t)
			layout.plant(h, string(orig), 0o644)
			lock, err := diskStore(h).Read()
			if err != nil || len(lock.Entries) != 4 || lock.Version != 3 {
				t.Errorf("Read = version %d, %d entries, %v; want version 3, 4 entries", lock.Version, len(lock.Entries), err)
			}
			hash, err := diskStore(h).Hash()
			if err != nil || hash != sha(orig) || hash != lock.Revision {
				t.Errorf("Hash = %q, %v; want %q, the revision %q", hash, err, sha(orig), lock.Revision)
			}
		})
	}
}

// brokenLinks plant a lock link that leads to no regular file.
var brokenLinks = []struct {
	name  string
	plant func(h *testsupport.Home)
}{
	{"a dangling absolute link", func(h *testsupport.Home) { h.Symlink(lockRel, h.Path("gone/lock.json")) }},
	{"a dangling relative link", func(h *testsupport.Home) { h.Symlink(lockRel, "lock.json") }},
	{"a chain that ends dangling", func(h *testsupport.Home) {
		h.Symlink("dotfiles/lock.json", "gone.json")
		h.Symlink(lockRel, "../dotfiles/lock.json")
	}},
	{"a link to itself", func(h *testsupport.Home) { h.Symlink(lockRel, ".skill-lock.json") }},
	{"a cycle of two links", func(h *testsupport.Home) {
		h.Symlink("dotfiles/lock.json", "../"+lockRel)
		h.Symlink(lockRel, "../dotfiles/lock.json")
	}},
	{"a link to a directory", func(h *testsupport.Home) {
		h.Mkdir("dotfiles/lock.json")
		h.Symlink(lockRel, "../dotfiles/lock.json")
	}},
}

func TestALinkThatLeadsToNoFileIsRefusedAndNothingChanges(t *testing.T) {
	orig := fixtureBytes(t, "lock-v3.json")
	calls := []struct {
		name string
		run  func(t *testing.T, s *skillslock.Store) error
	}{
		{"read", func(_ *testing.T, s *skillslock.Store) error { _, err := s.Read(); return err }},
		{"hash", func(_ *testing.T, s *skillslock.Store) error { _, err := s.Hash(); return err }},
		{"drop empty", func(_ *testing.T, s *skillslock.Store) error { return s.DropEmpty() }},
	}
	for _, op := range lockWrites {
		calls = append(calls, struct {
			name string
			run  func(t *testing.T, s *skillslock.Store) error
		}{op.name, func(t *testing.T, s *skillslock.Store) error { return op.run(t, s, orig) }})
	}
	for _, broken := range brokenLinks {
		for _, call := range calls {
			t.Run(broken.name+"/"+call.name, func(t *testing.T) {
				h := testsupport.NewHome(t)
				broken.plant(h)
				before := diskTree(t, h.Root())

				err := call.run(t, diskStore(h))
				if !errors.Is(err, ports.ErrMalformedLock) {
					t.Errorf("error = %v, want ErrMalformedLock", err)
				}
				if errors.Is(err, fs.ErrNotExist) {
					t.Errorf("error = %v reads as a missing lock", err)
				}
				if got := diskTree(t, h.Root()); !reflect.DeepEqual(got, before) {
					t.Errorf("home changed:\n%v\nwant\n%v", got, before)
				}
			})
		}
	}
}

func TestAddInADanglingLinkedDirectoryIsRefused(t *testing.T) {
	h := testsupport.NewHome(t)
	h.Symlink(".agents", "gone")
	before := diskTree(t, h.Root())

	if err := diskStore(h).Add("new-skill", []byte(newEntry)); err == nil {
		t.Error("Add succeeded")
	}
	if got := diskTree(t, h.Root()); !reflect.DeepEqual(got, before) {
		t.Errorf("home changed:\n%v\nwant\n%v", got, before)
	}
}

func TestALinkIntoAForbiddenPlaceIsRefused(t *testing.T) {
	orig := fixtureBytes(t, "lock-v3.json")
	h := testsupport.NewHome(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "lock.json"), orig, 0o644); err != nil {
		t.Fatal(err)
	}
	h.Symlink("dotfiles/lock.json", filepath.Join(outside, "lock.json"))
	h.Symlink(lockRel, "../dotfiles/lock.json")
	files := fsadapter.NewFileOps(paths.NewGuard(outside))
	before, beforeOutside := diskTree(t, h.Root()), diskTree(t, outside)

	for _, op := range lockWrites {
		if err := op.run(t, skillslock.New(h.Paths(), files), orig); !errors.Is(err, paths.ErrForbidden) {
			t.Errorf("%s error = %v, want ErrForbidden", op.name, err)
		}
	}
	if got := diskTree(t, h.Root()); !reflect.DeepEqual(got, before) {
		t.Errorf("home changed:\n%v\nwant\n%v", got, before)
	}
	if got := diskTree(t, outside); !reflect.DeepEqual(got, beforeOutside) {
		t.Errorf("the forbidden place changed:\n%v", got)
	}
}

// hookedFiles is the real adapter with a hook before each ReadFile, numbered
// from 1: the store reads once, and once more right before writing.
type hookedFiles struct {
	*fsadapter.FileOps
	reads  int
	onRead func(n int)
}

func (f *hookedFiles) ReadFile(path string) ([]byte, error) {
	f.reads++
	f.onRead(f.reads)
	return f.FileOps.ReadFile(path)
}

func TestALinkedLockThatChangesWhileWriting(t *testing.T) {
	orig := string(fixtureBytes(t, "lock-v3.json"))
	setup := func(t *testing.T) (h *testsupport.Home, target string) {
		h = testsupport.NewHome(t)
		target = h.WriteFileMode("dotfiles/lock.json", orig, 0o600)
		h.Symlink(lockRel, "../dotfiles/lock.json")
		return h, target
	}
	relink := func(t *testing.T, h *testsupport.Home, target string) {
		t.Helper()
		if err := os.Remove(h.Path(lockRel)); err != nil {
			t.Fatal(err)
		}
		h.Symlink(lockRel, target)
	}
	park := func(h *testsupport.Home, onRead func(n int)) error {
		files := &hookedFiles{FileOps: fsadapter.NewFileOps(h.Paths().Guard()), onRead: onRead}
		_, err := skillslock.New(h.Paths(), files).Park("orca-cli")
		return err
	}

	t.Run("its content once: the change is kept", func(t *testing.T) {
		h, target := setup(t)
		changed := replaceOnce(t, orig, agentBrowserUpdatedAt, "2026-12-02T00:00:00.000Z")
		err := park(h, func(n int) {
			if n == 2 {
				h.WriteFileMode("dotfiles/lock.json", changed, 0o600)
			}
		})
		if err != nil {
			t.Fatalf("Park: %v", err)
		}
		got := readDisk(t, target)
		if !strings.Contains(got, "2026-12-02T00:00:00.000Z") || strings.Contains(got, `"orca-cli"`) {
			t.Errorf("lock:\n%s\nwant the change and no orca-cli", got)
		}
	})

	t.Run("its content every time: refused", func(t *testing.T) {
		h, target := setup(t)
		last := orig
		err := park(h, func(n int) {
			if n%2 == 0 {
				last += "\n"
				h.WriteFileMode("dotfiles/lock.json", last, 0o600)
			}
		})
		if !errors.Is(err, ports.ErrLockChanged) {
			t.Errorf("error = %v, want ErrLockChanged", err)
		}
		if got := readDisk(t, target); got != last {
			t.Errorf("a refused write changed the lock:\n%s", got)
		}
	})

	t.Run("the link leads to an equal file: that one is written", func(t *testing.T) {
		h, target := setup(t)
		other := h.WriteFileMode("other/lock.json", orig, 0o640)
		err := park(h, func(n int) {
			if n == 1 {
				relink(t, h, "../other/lock.json")
			}
		})
		if err != nil {
			t.Fatalf("Park: %v", err)
		}
		if got := readDisk(t, target); got != orig {
			t.Errorf("the file the link left was written:\n%s", got)
		}
		if got := readDisk(t, other); strings.Contains(got, `"orca-cli"`) {
			t.Errorf("the file the link leads to was not written:\n%s", got)
		}
		if info, err := os.Lstat(other); err != nil || info.Mode() != 0o640 {
			t.Errorf("mode = %v, %v; want 0640", info.Mode(), err)
		}
		if got, err := os.Readlink(h.Path(lockRel)); err != nil || got != "../other/lock.json" {
			t.Errorf("link = %q, %v", got, err)
		}
	})

	t.Run("the link breaks: refused", func(t *testing.T) {
		h, target := setup(t)
		var broken map[string]string
		err := park(h, func(n int) {
			if n == 1 {
				relink(t, h, "../gone.json")
				broken = diskTree(t, h.Root())
			}
		})
		if !errors.Is(err, ports.ErrMalformedLock) {
			t.Errorf("error = %v, want ErrMalformedLock", err)
		}
		if got := diskTree(t, h.Root()); !reflect.DeepEqual(got, broken) {
			t.Errorf("home changed:\n%v\nwant\n%v", got, broken)
		}
		if got := readDisk(t, target); got != orig {
			t.Errorf("the file the link left was written:\n%s", got)
		}
	})
}

func TestAFailedWriteThroughALinkChangesNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes in a read-only directory")
	}
	orig := fixtureBytes(t, "lock-v3.json")
	h := testsupport.NewHome(t)
	h.WriteFileMode("dotfiles/lock.json", string(orig), 0o644)
	h.Symlink(lockRel, "../dotfiles/lock.json")
	dir := h.Path("dotfiles")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	before := diskTree(t, h.Root())

	// The temporary file goes next to the real file, so a directory that
	// takes no new file refuses the write.
	if err := diskStore(h).Add("new-skill", []byte(newEntry)); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("error = %v, want ErrPermission", err)
	}
	if got := diskTree(t, h.Root()); !reflect.DeepEqual(got, before) {
		t.Errorf("home changed:\n%v\nwant\n%v", got, before)
	}
}

func TestALinkIntoAnUnreadableDirectoryIsNotCalledMalformed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reaches every directory")
	}
	h := testsupport.NewHome(t)
	h.WriteFile("dotfiles/lock.json", string(fixtureBytes(t, "lock-v3.json")))
	h.Symlink(lockRel, "../dotfiles/lock.json")
	dir := h.Path("dotfiles")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	if _, err := diskStore(h).Read(); !errors.Is(err, fs.ErrPermission) || errors.Is(err, ports.ErrMalformedLock) {
		t.Errorf("error = %v, want ErrPermission and not ErrMalformedLock", err)
	}
}

func TestDropEmptyNeverDeletesALink(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile("dotfiles/lock.json", emptyAfterAddRemove)
	h.Symlink(lockRel, "../dotfiles/lock.json")
	before := diskTree(t, h.Root())

	if err := diskStore(h).DropEmpty(); !errors.Is(err, ports.ErrLockChanged) {
		t.Errorf("error = %v, want ErrLockChanged", err)
	}
	if got := diskTree(t, h.Root()); !reflect.DeepEqual(got, before) {
		t.Errorf("home changed:\n%v\nwant\n%v", got, before)
	}
}

func TestALinkIsRefusedWhenTheFilesCannotResolveIt(t *testing.T) {
	h := testsupport.NewHome(t)
	files := fakes.NewFileOps(h.Paths().Guard())
	orig := fixtureBytes(t, "lock-v3.json")
	files.AddFile(h.Path("dotfiles/lock.json"), string(orig), 0o644)
	files.AddSymlink(h.Paths().SkillsLockFile(), "../dotfiles/lock.json")
	before := files.Tree(h.Root())

	if _, err := skillslock.New(h.Paths(), files).Park("orca-cli"); !errors.Is(err, ports.ErrMalformedLock) {
		t.Errorf("error = %v, want ErrMalformedLock", err)
	}
	if got := files.Tree(h.Root()); !reflect.DeepEqual(got, before) {
		t.Errorf("files changed:\n%v\nwant\n%v", got, before)
	}
}
