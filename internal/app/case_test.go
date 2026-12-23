package app_test

import (
	"context"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

type foldFiles struct {
	ports.FileOps
	mapPath func(string) string
}

func (f foldFiles) ReadFile(p string) ([]byte, error) { return f.FileOps.ReadFile(f.mapPath(p)) }
func (f foldFiles) ReadRegularFile(p string, limit int64) ([]byte, error) {
	return f.FileOps.ReadRegularFile(f.mapPath(p), limit)
}
func (f foldFiles) Mode(p string) (iofs.FileMode, error) { return f.FileOps.Mode(f.mapPath(p)) }
func (f foldFiles) Exists(p string) (bool, error)        { return f.FileOps.Exists(f.mapPath(p)) }

func makeFoldMapper(realRoot string) func(string) string {
	return func(p string) string {
		clean := filepath.Clean(p)
		rel, err := filepath.Rel(realRoot, clean)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			return clean
		}
		cur := realRoot
		for _, seg := range strings.Split(rel, string(filepath.Separator)) {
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
}

// caseInsensitiveScanner wraps a home directory with a simulated volume that
// folds ASCII case while letting EvalSymlinks preserve the caller's spelling,
// reproducing APFS/HFS+ on Linux.
func caseInsensitiveScanner(guard paths.Guard, mapToDisk func(string) string, canonicalize bool) ports.SkillDirScanner {
	return fsadapter.NewScannerWithOps(guard, fsadapter.ScannerOps{
		Canonicalize: canonicalize,
		ReadDir: func(dir string) ([]iofs.DirEntry, error) {
			return os.ReadDir(mapToDisk(dir))
		},
		Lstat: func(p string) (iofs.FileInfo, error) {
			return os.Lstat(mapToDisk(p))
		},
		Stat: func(p string) (iofs.FileInfo, error) {
			return os.Stat(mapToDisk(p))
		},
		EvalSymlinks: func(p string) (string, error) {
			cur := filepath.Clean(p)
			for range 40 {
				disk := mapToDisk(cur)
				info, err := os.Lstat(disk)
				if err != nil {
					return "", err
				}
				if info.Mode()&iofs.ModeSymlink == 0 {
					return cur, nil
				}
				target, err := os.Readlink(disk)
				if err != nil {
					return "", err
				}
				if !filepath.IsAbs(target) {
					target = filepath.Join(filepath.Dir(cur), target)
				}
				cur = filepath.Clean(target)
			}
			return "", os.ErrInvalid
		},
		SameFile: os.SameFile,
	})
}

func buildGraphWith(t *testing.T, ctx context.Context, m *machine, dirs ports.SkillDirScanner, files ports.FileOps, hashDir func(string) (treehash.Tree, error), withInv bool) graph.Graph {
	t.Helper()
	harnesses, err := data.LoadHarnesses(m.p, m.deps.Files)
	must(t, err)
	profiles, err := data.DiagnosticProfiles()
	must(t, err)
	var skills []domain.Skill
	if withInv {
		skills, err = inventory.Scan(ctx, inventory.Deps{
			Paths: m.p, Agents: m.deps.Agents, Dirs: dirs, Files: files,
			Lock: m.deps.Lock, Git: m.git,
		}, nil)
		must(t, err)
	}
	g, err := graph.Build(graph.Deps{
		Paths: m.p, Harnesses: harnesses, Profiles: profiles, Inventory: skills,
		Dirs: dirs, Files: files, Links: m.deps.Links, HashDir: hashDir,
	})
	must(t, err)
	return g
}

func TestCaseInsensitiveFolderIsOneInGraphAndDoctor(t *testing.T) {
	ctx := context.Background()
	m := newMachine(t)
	m.h.WriteFile(".agents/skills/onlyone/SKILL.md", "---\nname: onlyone\n---\nOne.\n")
	// Link using a different spelling of the exact same store folder.
	m.h.Symlink(".claude/skills/onlyone", "../../.agents/skills/OnlyOne")
	realRoot, err := filepath.EvalSymlinks(m.h.Paths().Home())
	must(t, err)

	mapToDisk := makeFoldMapper(realRoot)
	ff := foldFiles{FileOps: m.deps.Files, mapPath: mapToDisk}
	hashDir := func(d string) (treehash.Tree, error) { return treehash.Dir(mapToDisk(d)) }

	// Confirm the bug reproduces without canonicalization (two spellings look
	// like two copies). Inventory is skipped on the "before" pass because
	// treehash.Dir hits Linux directly and cannot open the folded spelling.
	beforeDirs := caseInsensitiveScanner(m.p.Guard(), mapToDisk, false)
	beforeGraph := buildGraphWith(t, ctx, m, beforeDirs, ff, hashDir, false)
	onlyoneBefore := 0
	for _, f := range beforeGraph.Folders {
		if strings.EqualFold(filepath.Base(f.Path), "onlyone") {
			onlyoneBefore++
		}
	}
	if onlyoneBefore < 2 {
		t.Fatalf("expected simulated case-insensitive FS without Layer 1 to split onlyone into 2 folders, got %d", onlyoneBefore)
	}

	// With Layer 1 enabled, both spellings collapse to one folder, Doctor
	// reports no finding for onlyone, and doctor fix has nothing to write.
	afterDirs := caseInsensitiveScanner(m.p.Guard(), mapToDisk, true)
	afterGraph := buildGraphWith(t, ctx, m, afterDirs, ff, hashDir, true)
	onlyoneAfter := 0
	for _, f := range afterGraph.Folders {
		if strings.EqualFold(filepath.Base(f.Path), "onlyone") {
			onlyoneAfter++
		}
	}
	if onlyoneAfter != 1 {
		t.Fatalf("folders matching onlyone = %d, want 1", onlyoneAfter)
	}

	deps := m.deps
	deps.Dirs = afterDirs
	deps.Files = ff
	a, err := app.New(deps)
	must(t, err)

	findings, err := a.Doctor(ctx)
	must(t, err)
	for _, f := range findings {
		if strings.Contains(strings.ToLower(f.ID), "onlyone") || strings.Contains(strings.ToLower(f.Skill), "onlyone") {
			t.Errorf("unexpected doctor finding for onlyone: %+v", f)
		}
	}
	// Attempting doctor fix on a non-existent identical_copies finding refuses
	// without touching anything on disk.
	beforeData, err := os.ReadFile(m.h.Path(".agents/skills/onlyone/SKILL.md"))
	must(t, err)
	_, err = a.Plan(ctx, app.Request{Action: app.ActionRepair, Finding: "identical_copies:onlyone", Repair: "adopt"})
	if err == nil {
		t.Fatalf("Plan unexpectedly succeeded for non-existent finding")
	}
	afterData, err := os.ReadFile(m.h.Path(".agents/skills/onlyone/SKILL.md"))
	must(t, err)
	if string(afterData) != string(beforeData) {
		t.Errorf("SKILL.md changed: %q != %q", afterData, beforeData)
	}
}
