package inventory_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// partialDirs wraps a real scanner and reports some paths as unreadable: a
// whole directory (no entries) or single entries (left out), the way the fs
// adapter reports them.
type partialDirs struct {
	ports.SkillDirScanner
	// dirs are directories that cannot be listed.
	dirs map[string]bool
	// entries are entries left out of their directory; the value says whether
	// they vanished.
	entries map[string]bool
}

func (p partialDirs) Scan(dir string) ([]ports.DirEntry, error) {
	if p.dirs[dir] {
		return nil, &ports.IncompleteScanError{Dir: dir, Unreadable: []ports.Unreadable{{Path: dir, Err: errors.New("permission denied")}}}
	}
	got, err := p.SkillDirScanner.Scan(dir)
	if err != nil {
		return got, err
	}
	var unread []ports.Unreadable
	kept := got[:0:0]
	for _, e := range got {
		if vanished, ok := p.entries[e.Path]; ok {
			unread = append(unread, ports.Unreadable{Path: e.Path, Vanished: vanished, Err: errors.New("lost")})
			continue
		}
		kept = append(kept, e)
	}
	if len(unread) > 0 {
		return kept, &ports.IncompleteScanError{Dir: dir, Unreadable: unread}
	}
	return kept, nil
}

type partialFixture struct {
	home *testsupport.Home
	lock *fakes.SkillsLockStore
	git  *fakes.Git
}

func newPartialFixture(t *testing.T) *partialFixture {
	t.Helper()
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/stored/SKILL.md", skillMD("stored", "In the store"))
	h.WriteFile(".agents/skills/other/SKILL.md", skillMD("other", "Another one"))
	h.WriteFile(".codex/skills/codex-only/SKILL.md", skillMD("codex-only", "Only in codex"))
	f := &partialFixture{home: h, git: fakes.NewGit()}
	f.lock = fakes.NewSkillsLockStore(
		lockEntry("stored", "owner/stored", zeroSHA),
		lockEntry("ghost", "owner/ghost", zeroSHA),
	)
	return f
}

func (f *partialFixture) deps(dirs ports.SkillDirScanner) inventory.Deps {
	guard := f.home.Paths().Guard()
	return inventory.Deps{
		Paths: f.home.Paths(), Agents: testAgents, Dirs: dirs,
		Files: fsadapter.NewFileOps(guard), Lock: f.lock, Git: f.git,
	}
}

func (f *partialFixture) real() ports.SkillDirScanner {
	return fsadapter.NewScanner(f.home.Paths().Guard())
}

func byName(skills []domain.Skill, name string) (domain.Skill, bool) {
	for _, s := range skills {
		if s.Name == name {
			return s, true
		}
	}
	return domain.Skill{}, false
}

func TestScanPartialKeepsTheOtherSkillsWhenADirectoryIsUnreadable(t *testing.T) {
	f := newPartialFixture(t)
	codex := f.home.Path(".codex/skills")
	res, err := inventory.ScanPartial(context.Background(), f.deps(partialDirs{SkillDirScanner: f.real(), dirs: map[string]bool{codex: true}}), nil)
	if err != nil {
		t.Fatalf("ScanPartial: %v", err)
	}
	if _, ok := byName(res.Skills, "stored"); !ok {
		t.Errorf("the store skill was lost: %+v", res.Skills)
	}
	if _, ok := byName(res.Skills, "other"); !ok {
		t.Errorf("the other store skill was lost: %+v", res.Skills)
	}
	if _, ok := byName(res.Skills, "codex-only"); ok {
		t.Error("a skill of the unreadable directory was listed")
	}
	if len(res.Unread) != 1 || res.Unread[0].Path != codex {
		t.Errorf("Unread = %+v, want the codex directory", res.Unread)
	}
}

func TestScanPartialUnreadableStoreDoesNotMakeALockSkillMissing(t *testing.T) {
	f := newPartialFixture(t)
	store := f.home.Path(".agents/skills")
	res, err := inventory.ScanPartial(context.Background(), f.deps(partialDirs{SkillDirScanner: f.real(), dirs: map[string]bool{store: true}}), nil)
	if err != nil {
		t.Fatalf("ScanPartial: %v", err)
	}
	for _, name := range []string{"stored", "ghost"} {
		s, ok := byName(res.Skills, name)
		if !ok {
			t.Fatalf("lock skill %s dropped", name)
		}
		if s.State == domain.StateMissing {
			t.Errorf("%s is %q although its folder was never checked", name, s.State)
		}
	}
	if s, ok := byName(res.Skills, "codex-only"); !ok || s.State != domain.StateNoOrigin {
		t.Errorf("codex-only = %+v, want it kept", s)
	}
}

func TestScanPartialLockSkillOfAReadableStoreIsStillMissing(t *testing.T) {
	f := newPartialFixture(t)
	res, err := inventory.ScanPartial(context.Background(), f.deps(f.real()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := byName(res.Skills, "ghost"); s.State != domain.StateMissing {
		t.Errorf("ghost = %q, want missing when the store was read", s.State)
	}
	if len(res.Unread) != 0 {
		t.Errorf("Unread = %+v, want none", res.Unread)
	}
}

func TestScanPartialAnEntryThatVanishedDoesNotEmptyItsDirectory(t *testing.T) {
	f := newPartialFixture(t)
	gone := f.home.Path(".agents/skills/stored")
	res, err := inventory.ScanPartial(context.Background(), f.deps(partialDirs{SkillDirScanner: f.real(), entries: map[string]bool{gone: true}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := byName(res.Skills, "other"); !ok {
		t.Errorf("the siblings of a vanished entry were lost: %+v", res.Skills)
	}
	if s, ok := byName(res.Skills, "stored"); !ok || s.State == domain.StateMissing {
		t.Errorf("stored = %+v, want it present and not missing", s)
	}
	if len(res.Unread) != 1 || res.Unread[0].Path != gone || !res.Unread[0].Vanished {
		t.Errorf("Unread = %+v, want stored as vanished", res.Unread)
	}
}

func TestScanPartialUnreadableOffDirectoryKeepsALockSkillUnverified(t *testing.T) {
	f := newPartialFixture(t)
	f.home.WriteFile(".agents/skills/OFF/parked/SKILL.md", skillMD("parked", "Parked"))
	f.lock = fakes.NewSkillsLockStore(lockEntry("parked", "owner/parked", zeroSHA))
	off := f.home.Path(".agents/skills/OFF")
	res, err := inventory.ScanPartial(context.Background(), f.deps(partialDirs{SkillDirScanner: f.real(), dirs: map[string]bool{off: true}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := byName(res.Skills, "parked"); s.State == domain.StateMissing || s.State == domain.StateDisabled {
		t.Errorf("parked = %q, want it unverified", s.State)
	}
}

func TestScanPartialAMissingDirectoryIsCheckedAndSilent(t *testing.T) {
	f := newPartialFixture(t)
	res, err := inventory.ScanPartial(context.Background(), f.deps(f.real()), nil)
	if err != nil || len(res.Unread) != 0 {
		t.Fatalf("err=%v unread=%+v, want a clean scan: .kilo/skills does not exist", err, res.Unread)
	}
}

func TestScanFailsClosedWhenSomethingWasNotRead(t *testing.T) {
	f := newPartialFixture(t)
	codex := f.home.Path(".codex/skills")
	skills, err := inventory.Scan(context.Background(), f.deps(partialDirs{SkillDirScanner: f.real(), dirs: map[string]bool{codex: true}}), nil)
	if err == nil || skills != nil {
		t.Fatalf("Scan = %v, %v; want no skills and an error", skills, err)
	}
	var ie *inventory.IncompleteError
	if !errors.As(err, &ie) || len(ie.Unread) != 1 || ie.Unread[0].Path != codex {
		t.Errorf("err = %v, want *inventory.IncompleteError naming %s", err, codex)
	}
	if !errors.Is(err, ports.ErrScanIncomplete) {
		t.Errorf("err does not match ports.ErrScanIncomplete")
	}
}

func TestScanPartialACloneThatCannotBeDescribedDoesNotFailTheInventory(t *testing.T) {
	f := newPartialFixture(t)
	f.home.WriteFile(".codex/skills/broken-clone/SKILL.md", skillMD("broken-clone", "x"))
	f.home.Mkdir(".codex/skills/broken-clone/.git")
	clone := f.home.Path(".codex/skills/broken-clone")
	real, err := filepath.EvalSymlinks(clone)
	if err != nil {
		t.Fatal(err)
	}
	f.git.Fail = func(c fakes.Call) error {
		if c.Op == "Describe" && slices.Contains(c.Args, real) {
			return fmt.Errorf("git: cannot read the repository")
		}
		return nil
	}
	res, err := inventory.ScanPartial(context.Background(), f.deps(f.real()), nil)
	if err != nil {
		t.Fatalf("ScanPartial: %v", err)
	}
	if _, ok := byName(res.Skills, "stored"); !ok {
		t.Error("the other skills were lost")
	}
	if _, ok := byName(res.Skills, "broken-clone"); ok {
		t.Error("the unreadable clone was listed as if it were read")
	}
	if len(res.Unread) != 1 || res.Unread[0].Path != clone {
		t.Errorf("Unread = %+v, want the clone", res.Unread)
	}
}

func TestUnverified(t *testing.T) {
	unread := []ports.Unreadable{{Path: "/h/.agents/skills"}, {Path: "/h/.codex/skills/x"}}
	for path, want := range map[string]bool{
		"/h/.agents/skills":           true,
		"/h/.agents/skills/foo":       true,
		"/h/.agents/skills/OFF/foo":   true,
		"/h/.agents/skillsX":          false,
		"/h/.codex/skills/x":          true,
		"/h/.codex/skills/y":          false,
		"/h/.codex/skills":            false,
		"/h/.claude/skills/something": false,
	} {
		if got := inventory.Unverified(unread, path); got != want {
			t.Errorf("Unverified(%q) = %v, want %v", path, got, want)
		}
	}
}
