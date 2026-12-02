package fs_test

import (
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

// lockDir removes every permission of dir until the test ends. It skips when
// permissions do not restrict the process (root).
func lockDir(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

func incomplete(t *testing.T, err error) *ports.IncompleteScanError {
	t.Helper()
	var ie *ports.IncompleteScanError
	if !errors.As(err, &ie) {
		t.Fatalf("err = %v, want *ports.IncompleteScanError", err)
	}
	if errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("an incomplete scan must not match fs.ErrNotExist: %v", err)
	}
	if !errors.Is(err, ports.ErrScanIncomplete) {
		t.Errorf("err does not match ports.ErrScanIncomplete: %v", err)
	}
	return ie
}

func TestScannerUnreadableDirIsIncompleteNotMissing(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/a/SKILL.md", "x")
	dir := h.Path(".agents/skills")
	lockDir(t, dir)

	got, err := fsadapter.NewScanner(h.Paths().Guard()).Scan(dir)
	ie := incomplete(t, err)
	if len(got) != 0 {
		t.Errorf("entries = %+v, want none", got)
	}
	if len(ie.Unreadable) != 1 || ie.Unreadable[0].Path != dir || ie.Unreadable[0].Vanished {
		t.Errorf("Unreadable = %+v, want the directory itself", ie.Unreadable)
	}
}

func TestScannerKeepsTheOtherEntriesWhenOneIsUnreadable(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/good/SKILL.md", "x")
	h.WriteFile(".agents/skills/locked/SKILL.md", "x")
	dir := h.Path(".agents/skills")
	lockDir(t, filepath.Join(dir, "locked"))

	got, err := fsadapter.NewScanner(h.Paths().Guard()).Scan(dir)
	ie := incomplete(t, err)
	if len(got) != 1 || got[0].Name != "good" || !got[0].HasSkillMD {
		t.Fatalf("entries = %+v, want only good", got)
	}
	if len(ie.Unreadable) != 1 || ie.Unreadable[0].Path != filepath.Join(dir, "locked") {
		t.Errorf("Unreadable = %+v, want the locked entry", ie.Unreadable)
	}
}

func TestScannerEntryThatVanishesDoesNotEmptyTheDirectory(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/gone/SKILL.md", "x")
	h.WriteFile(".agents/skills/kept/SKILL.md", "x")
	dir := h.Path(".agents/skills")
	gone := filepath.Join(dir, "gone")
	s := fsadapter.NewScannerWithLstat(h.Paths().Guard(), func(p string) (iofs.FileInfo, error) {
		if p == gone {
			return nil, &iofs.PathError{Op: "lstat", Path: p, Err: iofs.ErrNotExist}
		}
		return os.Lstat(p)
	})

	got, err := s.Scan(dir)
	ie := incomplete(t, err)
	if len(got) != 1 || got[0].Name != "kept" {
		t.Fatalf("entries = %+v, want only kept", got)
	}
	if len(ie.Unreadable) != 1 || ie.Unreadable[0].Path != gone || !ie.Unreadable[0].Vanished {
		t.Errorf("Unreadable = %+v, want gone as vanished", ie.Unreadable)
	}
}

func TestScannerLinkToUnreadableTargetIsNotBroken(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/store/real/SKILL.md", "x")
	h.WriteFile(".agents/skills/other/SKILL.md", "x")
	h.Symlink(".agents/skills/alias", "store/real")
	dir := h.Path(".agents/skills")
	lockDir(t, filepath.Join(dir, "store"))

	got, err := fsadapter.NewScanner(h.Paths().Guard()).Scan(dir)
	ie := incomplete(t, err)
	for _, e := range got {
		if e.Name == "alias" {
			t.Errorf("alias listed as %v, want it left out as unreadable", e.Kind)
		}
	}
	found := false
	for _, u := range ie.Unreadable {
		if u.Path == filepath.Join(dir, "alias") || u.Path == filepath.Join(dir, "store") {
			found = true
		}
	}
	if !found {
		t.Errorf("Unreadable = %+v, want the link or the store", ie.Unreadable)
	}
}

func TestScannerStillTakesAMissingDirAsChecked(t *testing.T) {
	h := testsupport.NewHome(t)
	_, err := fsadapter.NewScanner(h.Paths().Guard()).Scan(h.Path(".nope/skills"))
	if !errors.Is(err, iofs.ErrNotExist) || errors.Is(err, ports.ErrScanIncomplete) {
		t.Errorf("err = %v, want a plain not-exist", err)
	}
}

func TestScannerClassifiesLinksThatLeadNowhereAsBroken(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/plainfile", "x")
	h.Symlink(".agents/skills/missing", "nowhere")
	h.Symlink(".agents/skills/loopa", "loopb")
	h.Symlink(".agents/skills/loopb", "loopa")
	h.Symlink(".agents/skills/self", "self")
	h.Symlink(".agents/skills/notdir", "plainfile/inside")
	got, err := fsadapter.NewScanner(h.Paths().Guard()).Scan(h.Path(".agents/skills"))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	broken := map[string]bool{}
	for _, e := range got {
		if e.Kind == ports.EntryBrokenLink {
			broken[e.Name] = true
		}
	}
	for _, name := range []string{"missing", "loopa", "loopb", "self", "notdir"} {
		if !broken[name] {
			t.Errorf("%s is not reported broken; entries: %+v", name, got)
		}
	}
}
