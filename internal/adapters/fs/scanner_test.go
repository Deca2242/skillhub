package fs_test

import (
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

func TestScannerListsEveryEntryKind(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/plain/SKILL.md", "---\nname: plain\n---\n")
	h.Mkdir(".agents/skills/no-skill-md")
	h.WriteFile(".agents/skills/cloned/SKILL.md", "x")
	h.Mkdir(".agents/skills/cloned/.git")
	h.WriteFile(".agents/skills/gitfile/SKILL.md", "x")
	h.WriteFile(".agents/skills/gitfile/.git", "gitdir: elsewhere")
	h.Symlink(".agents/skills/alias", "plain")
	h.Symlink(".agents/skills/chain", "alias")
	h.Symlink(".agents/skills/broken", "OFF/gone")
	h.WriteFile(".agents/skills/README.md", "readme")
	dir := h.Path(".agents/skills")
	before, err := treehash.Dir(dir)
	mustNoErr(t, "hash before", err)

	got, err := fsadapter.NewScanner(h.Paths().Guard()).Scan(dir)
	mustNoErr(t, "Scan", err)

	realDir, err := filepath.EvalSymlinks(dir)
	mustNoErr(t, "EvalSymlinks", err)
	plain := filepath.Join(realDir, "plain")
	want := []ports.DirEntry{
		{Name: "README.md", Path: filepath.Join(dir, "README.md"), Kind: ports.EntryFile, ResolvedPath: filepath.Join(realDir, "README.md")},
		{Name: "alias", Path: filepath.Join(dir, "alias"), Kind: ports.EntrySymlink, ResolvedPath: plain, HasSkillMD: true},
		{Name: "broken", Path: filepath.Join(dir, "broken"), Kind: ports.EntryBrokenLink},
		{Name: "chain", Path: filepath.Join(dir, "chain"), Kind: ports.EntrySymlink, ResolvedPath: plain, HasSkillMD: true},
		{Name: "cloned", Path: filepath.Join(dir, "cloned"), Kind: ports.EntryDir, ResolvedPath: filepath.Join(realDir, "cloned"), HasSkillMD: true, HasGit: true},
		{Name: "gitfile", Path: filepath.Join(dir, "gitfile"), Kind: ports.EntryDir, ResolvedPath: filepath.Join(realDir, "gitfile"), HasSkillMD: true},
		{Name: "no-skill-md", Path: filepath.Join(dir, "no-skill-md"), Kind: ports.EntryDir, ResolvedPath: filepath.Join(realDir, "no-skill-md")},
		{Name: "plain", Path: filepath.Join(dir, "plain"), Kind: ports.EntryDir, ResolvedPath: plain, HasSkillMD: true},
	}
	if len(got) != len(want) {
		t.Fatalf("Scan returned %d entries, want %d:\n%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}

	after, err := treehash.Dir(dir)
	mustNoErr(t, "hash after", err)
	if before.SHA != after.SHA {
		t.Error("Scan changed the skills directory")
	}
}

func TestScannerMissingDirectory(t *testing.T) {
	h := testsupport.NewHome(t)
	_, err := fsadapter.NewScanner(h.Paths().Guard()).Scan(h.Path(".kilo/skills"))
	if !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("Scan of a missing dir = %v, want ErrNotExist", err)
	}
}

func TestScannerRefusesForbiddenPaths(t *testing.T) {
	base := t.TempDir()
	forbidden := filepath.Join(base, "forbidden")
	mustNoErr(t, "mkdir", os.MkdirAll(filepath.Join(forbidden, "skill"), 0o755))
	mustNoErr(t, "write", os.WriteFile(filepath.Join(forbidden, "skill", "SKILL.md"), []byte("x"), 0o644))
	allowed := filepath.Join(base, "skills")
	mustNoErr(t, "mkdir", os.MkdirAll(allowed, 0o755))
	mustNoErr(t, "link", os.Symlink(filepath.Join(forbidden, "skill"), filepath.Join(allowed, "leak")))

	scanner := fsadapter.NewScanner(paths.NewGuard(forbidden))
	if _, err := scanner.Scan(forbidden); !errors.Is(err, paths.ErrForbidden) {
		t.Errorf("Scan of a forbidden dir = %v, want ErrForbidden", err)
	}
	if _, err := scanner.Scan(allowed); !errors.Is(err, paths.ErrForbidden) {
		t.Errorf("Scan of a dir linking into a forbidden one = %v, want ErrForbidden", err)
	}
}

func TestScannerSymlinkedDirResolvesEntriesAndEnforcesGuard(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	mustNoErr(t, "mkdir skill", os.MkdirAll(filepath.Join(realDir, "alpha"), 0o755))
	mustNoErr(t, "write SKILL.md", os.WriteFile(filepath.Join(realDir, "alpha", "SKILL.md"), []byte("---\nname: alpha\n---\n"), 0o644))
	mustNoErr(t, "write note", os.WriteFile(filepath.Join(realDir, "README.md"), []byte("hi"), 0o644))
	mustNoErr(t, "symlink child", os.Symlink("alpha", filepath.Join(realDir, "alias")))

	linkedDir := filepath.Join(base, "linked-skills")
	mustNoErr(t, "symlink dir", os.Symlink(realDir, linkedDir))

	resolvedReal, err := filepath.EvalSymlinks(realDir)
	mustNoErr(t, "EvalSymlinks", err)

	got, err := fsadapter.NewScanner(paths.NewGuard("")).Scan(linkedDir)
	mustNoErr(t, "Scan", err)
	want := []ports.DirEntry{
		{Name: "README.md", Path: filepath.Join(linkedDir, "README.md"), Kind: ports.EntryFile, ResolvedPath: filepath.Join(resolvedReal, "README.md")},
		{Name: "alias", Path: filepath.Join(linkedDir, "alias"), Kind: ports.EntrySymlink, ResolvedPath: filepath.Join(resolvedReal, "alpha"), HasSkillMD: true},
		{Name: "alpha", Path: filepath.Join(linkedDir, "alpha"), Kind: ports.EntryDir, ResolvedPath: filepath.Join(resolvedReal, "alpha"), HasSkillMD: true},
	}
	if len(got) != len(want) {
		t.Fatalf("Scan returned %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}

	// Guard must still forbid a regular subdirectory inside an allowed parent.
	restricted := fsadapter.NewScanner(paths.NewGuard(filepath.Join(resolvedReal, "alpha")))
	if _, err := restricted.Scan(linkedDir); !errors.Is(err, paths.ErrForbidden) {
		t.Errorf("Scan with forbidden child = %v, want ErrForbidden", err)
	}
}
