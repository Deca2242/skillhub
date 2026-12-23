package fs_test

import (
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

// foldFS simulates a macOS volume that resolves names ignoring ASCII case and
// one NFC/NFD pair while keeping EvalSymlinks spelling the caller asked for.
type foldFS struct {
	root      string
	readCount map[string]int
	denyDir   string
	// extraMap maps a queried path basename (within root subtrees) to the
	// real on-disk basename, simulating case or NFC/NFD folding.
	foldBase func(parent, name string) (string, bool)
}

func newFoldFS(t *testing.T, root string) *foldFS {
	t.Helper()
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	return &foldFS{
		root:      realRoot,
		readCount: map[string]int{},
	}
}

func (f *foldFS) mapToDisk(p string) string {
	clean := filepath.Clean(p)
	rel, err := filepath.Rel(f.root, clean)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return clean
	}
	cur := f.root
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		if f.foldBase != nil {
			if real, ok := f.foldBase(cur, seg); ok {
				cur = filepath.Join(cur, real)
				continue
			}
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return filepath.Join(cur, seg)
		}
		matched := seg
		for _, e := range entries {
			if strings.EqualFold(e.Name(), seg) {
				matched = e.Name()
				break
			}
		}
		cur = filepath.Join(cur, matched)
	}
	return cur
}

func (f *foldFS) ops(canonicalize bool) fsadapter.ScannerOps {
	return fsadapter.ScannerOps{
		Canonicalize: canonicalize,
		ReadDir: func(dir string) ([]iofs.DirEntry, error) {
			f.readCount[filepath.Clean(dir)]++
			if f.denyDir != "" && filepath.Clean(dir) == filepath.Clean(f.denyDir) {
				return nil, &iofs.PathError{Op: "readdir", Path: dir, Err: syscall.EACCES}
			}
			return os.ReadDir(f.mapToDisk(dir))
		},
		Lstat: func(p string) (iofs.FileInfo, error) {
			return os.Lstat(f.mapToDisk(p))
		},
		Stat: func(p string) (iofs.FileInfo, error) {
			return os.Stat(f.mapToDisk(p))
		},
		EvalSymlinks: func(p string) (string, error) {
			disk := f.mapToDisk(p)
			// Follow symlinks manually at the final component only if it is one,
			// preserving the caller's spelling of directory components (like APFS).
			info, err := os.Lstat(disk)
			if err != nil {
				return "", err
			}
			if info.Mode()&iofs.ModeSymlink != 0 {
				target, err := os.Readlink(disk)
				if err != nil {
					return "", err
				}
				if !filepath.IsAbs(target) {
					target = filepath.Join(filepath.Dir(p), target)
				}
				return filepath.Clean(target), nil
			}
			return filepath.Clean(p), nil
		},
		SameFile: os.SameFile,
	}
}

func TestScannerCanonicalizesCaseAndNFCNFD(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/alpha/SKILL.md", "---\nname: alpha\n---\n")
	nfc := "caf\u00e9"
	nfd := "cafe\u0301"
	h.WriteFile(".agents/skills/"+nfc+"/SKILL.md", "---\nname: cafe\n---\n")
	h.Symlink(".agents/skills/alias-case", "Alpha")
	h.Symlink(".agents/skills/alias-nfd", nfd)

	realRoot, err := filepath.EvalSymlinks(h.Paths().Home())
	mustNoErr(t, "EvalSymlinks root", err)

	ffs := newFoldFS(t, realRoot)
	ffs.foldBase = func(_ string, name string) (string, bool) {
		if name == nfd {
			return nfc, true
		}
		return "", false
	}

	dirWrongCase := filepath.Join(realRoot, ".Agents", "Skills")
	wantDir := filepath.Join(realRoot, ".agents", "skills")

	got, err := fsadapter.NewScannerWithOps(h.Paths().Guard(), ffs.ops(true)).Scan(dirWrongCase)
	mustNoErr(t, "Scan", err)

	byName := map[string]ports.DirEntry{}
	for _, e := range got {
		byName[e.Name] = e
	}
	for name, wantResolved := range map[string]string{
		"alpha":      filepath.Join(wantDir, "alpha"),
		"alias-case": filepath.Join(wantDir, "alpha"),
		nfc:          filepath.Join(wantDir, nfc),
		"alias-nfd":  filepath.Join(wantDir, nfc),
	} {
		e, ok := byName[name]
		if !ok {
			t.Fatalf("missing entry %q in %+v", name, got)
		}
		if e.ResolvedPath != wantResolved {
			t.Errorf("%s: ResolvedPath = %q, want %q", name, e.ResolvedPath, wantResolved)
		}
		if !e.HasSkillMD {
			t.Errorf("%s: HasSkillMD = false, want true", name)
		}
	}

	// Each ancestor directory should be read at most once during a single Scan
	// (the scanned dir itself is read once for Scan + once for cache).
	if n := ffs.readCount[filepath.Dir(realRoot)]; n > 1 {
		t.Errorf("ancestor %s read %d times, want <= 1", filepath.Dir(realRoot), n)
	}
	if n := ffs.readCount[realRoot]; n > 1 {
		t.Errorf("ancestor %s read %d times, want <= 1", realRoot, n)
	}
}

func TestScannerCanonicalizeFailsClosedOnUnreadableOrUndecidable(t *testing.T) {
	t.Run("unreadable parent directory returns incomplete scan", func(t *testing.T) {
		h := testsupport.NewHome(t)
		h.WriteFile(".agents/skills/alpha/SKILL.md", "---\nname: alpha\n---\n")
		realRoot, err := filepath.EvalSymlinks(h.Paths().Home())
		mustNoErr(t, "EvalSymlinks root", err)
		ffs := newFoldFS(t, realRoot)
		ffs.denyDir = realRoot

		_, err = fsadapter.NewScannerWithOps(h.Paths().Guard(), ffs.ops(true)).Scan(filepath.Join(realRoot, ".agents", "skills"))
		incomplete(t, err)
	})

	t.Run("component matching no entry fails as unresolved", func(t *testing.T) {
		h := testsupport.NewHome(t)
		h.WriteFile(".agents/skills/alpha/SKILL.md", "---\nname: alpha\n---\n")
		h.Symlink(".agents/skills/alias", "Alpha")
		realRoot, err := filepath.EvalSymlinks(h.Paths().Home())
		mustNoErr(t, "EvalSymlinks root", err)

		ffs := newFoldFS(t, realRoot)
		ops := ffs.ops(true)
		ops.SameFile = func(_, _ iofs.FileInfo) bool { return false }

		got, err := fsadapter.NewScannerWithOps(h.Paths().Guard(), ops).Scan(filepath.Join(realRoot, ".agents", "skills"))
		ie := incomplete(t, err)
		if len(ie.Unreadable) != 1 || !errors.Is(ie.Unreadable[0].Err, fsadapter.ErrUnresolvedPath) {
			t.Fatalf("Unreadable = %+v, want ErrUnresolvedPath", ie.Unreadable)
		}
		for _, e := range got {
			if e.Name == "alias" {
				t.Errorf("alias must be omitted as unread, got %+v", e)
			}
		}
	})

	t.Run("component matching multiple entries fails as ambiguous", func(t *testing.T) {
		h := testsupport.NewHome(t)
		h.WriteFile(".agents/skills/alpha/SKILL.md", "---\nname: alpha\n---\n")
		h.WriteFile(".agents/skills/beta/SKILL.md", "---\nname: beta\n---\n")
		h.Symlink(".agents/skills/alias", "Alpha")
		realRoot, err := filepath.EvalSymlinks(h.Paths().Home())
		mustNoErr(t, "EvalSymlinks root", err)

		ffs := newFoldFS(t, realRoot)
		ops := ffs.ops(true)
		ops.SameFile = func(_, _ iofs.FileInfo) bool { return true }

		got, err := fsadapter.NewScannerWithOps(h.Paths().Guard(), ops).Scan(filepath.Join(realRoot, ".agents", "skills"))
		ie := incomplete(t, err)
		if len(ie.Unreadable) != 1 || !errors.Is(ie.Unreadable[0].Err, fsadapter.ErrAmbiguousPath) {
			t.Fatalf("Unreadable = %+v, want ErrAmbiguousPath", ie.Unreadable)
		}
		for _, e := range got {
			if e.Name == "alias" {
				t.Errorf("alias must be omitted as unread, got %+v", e)
			}
		}
	})
}

func TestScannerLinuxKeepsDistinctCaseAndSkipsParentReads(t *testing.T) {
	base := t.TempDir()
	skills := filepath.Join(base, "skills")
	mustNoErr(t, "mkdir Skill", os.MkdirAll(filepath.Join(skills, "Skill"), 0o755))
	mustNoErr(t, "write Skill", os.WriteFile(filepath.Join(skills, "Skill", "SKILL.md"), []byte("x"), 0o644))

	t.Run("keeps two names that differ in case", func(t *testing.T) {
		testsupport.RequireCaseSensitive(t, skills)
		both := filepath.Join(t.TempDir(), "skills")
		for _, name := range []string{"Skill", "skill"} {
			mustNoErr(t, "mkdir "+name, os.MkdirAll(filepath.Join(both, name), 0o755))
			mustNoErr(t, "write "+name, os.WriteFile(filepath.Join(both, name, "SKILL.md"), []byte("x"), 0o644))
		}
		got, err := fsadapter.NewScanner(paths.NewGuard("")).Scan(both)
		mustNoErr(t, "Scan", err)
		if len(got) != 2 || got[0].Name != "Skill" || got[1].Name != "skill" || got[0].ResolvedPath == got[1].ResolvedPath {
			t.Fatalf("got = %+v, want two distinct entries Skill and skill", got)
		}
	})

	var readDirs []string
	ops := fsadapter.ScannerOps{
		Canonicalize: false,
		ReadDir: func(d string) ([]iofs.DirEntry, error) {
			readDirs = append(readDirs, filepath.Clean(d))
			return os.ReadDir(d)
		},
	}
	_, err := fsadapter.NewScannerWithOps(paths.NewGuard(""), ops).Scan(skills)
	mustNoErr(t, "Scan counting reads", err)
	if len(readDirs) != 1 || readDirs[0] != filepath.Clean(skills) {
		t.Errorf("readDirs = %v, want only [%s]", readDirs, filepath.Clean(skills))
	}
}
