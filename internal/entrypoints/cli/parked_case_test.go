package cli_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

// foldingFiles answers SameFile as a volume that ignores case does, or fails
// it with err. The paths themselves stay those of the test's volume.
type foldingFiles struct {
	*fsadapter.FileOps
	err error
}

func (f foldingFiles) SameFile(a, b string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	if a != b && foldname.Path(a) == foldname.Path(b) {
		for _, p := range []string{a, b} {
			if _, err := os.Lstat(p); err == nil {
				return true, nil
			} else if !errors.Is(err, fs.ErrNotExist) {
				return false, err
			}
		}
		return false, nil
	}
	return f.FileOps.SameFile(a, b)
}

// storeParent is ~/.agents, made to ask its volume about case.
func storeParent(f *fixture) string {
	f.home.WriteFile(".agents/keep", "")
	return f.home.Path(".agents")
}

// newFoldingFixture is a fixture on a volume that ignores case: the test's
// own when it does, and otherwise a simulated one.
func newFoldingFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	if !testsupport.FoldsCase(t, storeParent(f)) {
		f.deps = func(d *app.Deps) { d.Files = foldingFiles{FileOps: d.Files.(*fsadapter.FileOps)} }
	}
	return f
}

const (
	offSkill    = ".agents/skills/off/SKILL.md"
	parkedSkill = ".agents/skills/off/parked/SKILL.md"
)

// writeParkedAsOff is a parking folder stored as off: it has no SKILL.md.
func writeParkedAsOff(f *fixture) {
	f.home.WriteFile(".agents/skills/off/README.md", "notes\n")
	f.home.WriteFile(parkedSkill, "---\nname: parked\ndescription: parked by hand\n---\n")
}

func exists(f *fixture, rel string) bool {
	_, err := os.Lstat(f.home.Path(rel))
	return err == nil
}

// listed are the names `skills list` shows, one per row.
func listed(f *fixture) []string {
	var names []string
	for i, line := range strings.Split(strings.TrimSpace(f.ok("skills", "list").stdout), "\n") {
		if fields := strings.Fields(line); i > 0 && len(fields) > 0 {
			names = append(names, fields[0])
		}
	}
	return names
}

// undoLast approves the undo that the last applied plan printed.
func undoLast(t *testing.T, f *fixture, applied result) {
	t.Helper()
	m := regexp.MustCompile(`skillhub undo (v2:[a-z-]+) --to (\S+)`).FindStringSubmatch(applied.stdout)
	if m == nil {
		t.Fatalf("no undo line in %s", applied.stdout)
	}
	approveFixture(t, f, "undo", m[1], "--to", strings.TrimRight(m[2], ".»”"))
}

// approveFixture runs args with the plan its dry run shows.
func approveFixture(t *testing.T, f *fixture, args ...string) result {
	t.Helper()
	shown := f.ok(append(append([]string{}, args...), "--dry-run")...)
	return f.ok(append(append([]string{}, args...), "--yes", "--plan", planID(t, shown.stdout))...)
}

func TestTheParkingFolderStoredAsOffIsNeverASkill(t *testing.T) {
	f := newFoldingFixture(t)
	writeParkedAsOff(f)
	linkHarness(t, f, "off")

	// As with OFF/, a parked skill without a lock entry is not in the list.
	if got := listed(f); len(got) != 0 {
		t.Errorf("skills list = %v, want nothing", got)
	}
	for _, args := range [][]string{{"skills", "remove", "off"}, {"skills", "disable", "off"}} {
		r := f.run(nil, append(args, "--dry-run")...)
		if r.code != 2 {
			t.Errorf("%v = %d\n%s%s", args, r.code, r.stdout, r.stderr)
		}
	}
	if !exists(f, parkedSkill) {
		t.Fatal("the parking folder changed")
	}
}

func TestASkillParkedUnderOffIsAdoptedUndoneAndRemoved(t *testing.T) {
	f := newFoldingFixture(t)
	writeParkedAsOff(f)
	disabled := ".agents/.skillhub/disabled/parked/SKILL.md"
	notes := ".agents/skills/off/README.md"

	applied := approveFixture(t, f, "skills", "adopt-off")
	if !exists(f, disabled) || exists(f, parkedSkill) || !exists(f, notes) {
		t.Fatal("adopt-off did not move only the parked skill")
	}
	undoLast(t, f, applied)
	if !exists(f, parkedSkill) || exists(f, disabled) {
		t.Fatal("undo did not put the parked skill back")
	}
	applied = approveFixture(t, f, "skills", "remove", "dir:"+filepath.ToSlash(filepath.Dir(parkedSkill)))
	if exists(f, parkedSkill) || !exists(f, notes) {
		t.Fatal("remove did not delete only the parked skill")
	}
	undoLast(t, f, applied)
	if !exists(f, parkedSkill) {
		t.Fatal("undo did not restore the removed skill")
	}
}

// parkByHand installs parked from the lock and moves it into off/.
func parkByHand(t *testing.T, f *fixture) {
	t.Helper()
	if err := os.MkdirAll(f.home.Path(".agents/skills/off"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(f.home.Path(".agents/skills/parked"), f.home.Path(".agents/skills/off/parked")); err != nil {
		t.Fatal(err)
	}
}

func TestALockSkillParkedUnderOffIsDisabledEverywhere(t *testing.T) {
	f := newFoldingFixture(t)
	f.standard("parked")
	parkByHand(t, f)
	if out := f.ok("skills", "list").stdout; !strings.Contains(out, "desactivada") {
		t.Errorf("skills list = %s, want parked as disabled", out)
	}
	if out := f.ok("doctor").stdout; strings.Contains(out, "lock_entry_without_folder") {
		t.Errorf("doctor = %s, the folder is parked, not missing", out)
	}
}

// A lock entry whose key is off, over the parking folder, must not touch it.
func TestALockEntryOverTheParkingFolderNeverChangesIt(t *testing.T) {
	f := newFoldingFixture(t)
	f.standard("off")
	if err := os.Remove(f.home.Path(offSkill)); err != nil {
		t.Fatal(err)
	}
	f.home.WriteFile(parkedSkill, "---\nname: parked\ndescription: d\n---\n")

	f.run(nil, "check")
	if st := f.persisted(); len(st.Candidates) != 0 {
		t.Errorf("candidates = %v, want none for the parking folder", st.Candidates)
	}
	for _, args := range [][]string{{"skills", "remove", "off"}, {"skills", "disable", "off"}} {
		if r := f.run(nil, append(args, "--dry-run")...); r.code != 2 {
			t.Errorf("%v = %d\n%s%s", args, r.code, r.stdout, r.stderr)
		}
	}
	if !exists(f, parkedSkill) {
		t.Fatal("the parking folder changed")
	}
}

func TestInstallingOffNeverWritesIntoTheParkingFolder(t *testing.T) {
	for _, dir := range []string{"OFF", "off"} {
		f := newFoldingFixture(t)
		// Only a real folding volume writes skills/off into OFF/; there the
		// refusal of an existing destination is what protects it.
		if dir == "OFF" && !testsupport.FoldsCase(t, storeParent(f)) {
			continue
		}
		f.publish("off", skillFiles("off", "v1"))
		f.home.WriteFile(".agents/skills/"+dir+"/parked/SKILL.md", "---\nname: parked\ndescription: d\n---\n")
		r := f.run(nil, "skills", "install", repo+"@off", "--dry-run")
		if r.code != 2 {
			t.Errorf("%s: install = %d\n%s%s", dir, r.code, r.stdout[max(0, len(r.stdout)-900):], r.stderr)
		}
		if exists(f, ".agents/skills/"+dir+"/SKILL.md") || exists(f, ".agents/.skill-lock.json") {
			t.Errorf("%s: a refused install wrote something", dir)
		}
	}
}

// linkHarness links the harness to the store folder of name.
func linkHarness(t *testing.T, f *fixture, name string) {
	t.Helper()
	if err := os.MkdirAll(f.home.Path(".claude/skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../.agents/skills/"+name, f.home.Path(".claude/skills/"+name)); err != nil {
		t.Fatal(err)
	}
}

// A folder stored as off with a SKILL.md is a skill named off, as on Linux.
func TestAnInstalledSkillNamedOffIsAnOrdinarySkill(t *testing.T) {
	f := newFoldingFixture(t)
	f.publish("off", skillFiles("off", "v1"))
	approveFixture(t, f, "skills", "install", repo+"@off")
	if got := listed(f); len(got) != 1 || got[0] != "off" {
		t.Errorf("skills list = %v, want off", got)
	}
	if out := f.ok("skills", "list").stdout; strings.Contains(out, "faltante") {
		t.Errorf("skills list = %s", out)
	}
	if out := f.ok("doctor").stdout; strings.Contains(out, "lock_entry_without_folder") {
		t.Errorf("doctor = %s", out)
	}
	applied := approveFixture(t, f, "skills", "remove", "off")
	if exists(f, offSkill) {
		t.Fatal("remove left the skill")
	}
	undoLast(t, f, applied)
	if !exists(f, offSkill) {
		t.Fatal("undo did not restore the skill")
	}
}

func TestASkillNamedOffLinkedInAHarnessIsDisabledWithItsLockEntry(t *testing.T) {
	f := newFoldingFixture(t)
	f.standard("off")
	linkHarness(t, f, "off")
	applied := approveFixture(t, f, "skills", "disable", "off")
	if strings.Contains(lockText(t, f), `"off"`) || exists(f, offSkill) {
		t.Fatalf("disable left the folder or the lock entry:\n%s", applied.stdout)
	}
	approveFixture(t, f, "skills", "enable", "off")
	if !exists(f, offSkill) || !strings.Contains(lockText(t, f), `"off"`) {
		t.Fatal("enable did not restore the folder and the lock entry")
	}
}

func lockText(t *testing.T, f *fixture) string {
	t.Helper()
	b, err := os.ReadFile(f.home.Path(".agents/.skill-lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// dying stops the process at its at-th write, counting from 1.
type dying struct {
	foldingFiles
	n  *int
	at int
}

type killed struct{}

func (d dying) write() {
	*d.n++
	if *d.n >= d.at {
		panic(killed{})
	}
}

func (d dying) Rename(a, b string) error   { d.write(); return d.foldingFiles.Rename(a, b) }
func (d dying) CopyTree(a, b string) error { d.write(); return d.foldingFiles.CopyTree(a, b) }
func (d dying) RemoveTree(p string) error  { d.write(); return d.foldingFiles.RemoveTree(p) }
func (d dying) MkdirAll(p string, m fs.FileMode) error {
	d.write()
	return d.foldingFiles.MkdirAll(p, m)
}
func (d dying) WriteFileAtomic(p string, b []byte, m fs.FileMode) error {
	d.write()
	return d.foldingFiles.WriteFileAtomic(p, b, m)
}

// killedAt runs args, killing it at write at; it reports whether it died.
func killedAt(t *testing.T, f *fixture, at int, args ...string) (died bool) {
	t.Helper()
	before := f.deps
	defer func() {
		f.deps = before
		if p := recover(); p != nil {
			if _, ok := p.(killed); !ok {
				panic(p)
			}
			died = true
		}
	}()
	n := 0
	f.deps = func(d *app.Deps) {
		if before != nil {
			before(d)
		}
		files, ok := d.Files.(foldingFiles)
		if !ok {
			files = foldingFiles{FileOps: d.Files.(*fsadapter.FileOps)}
		}
		d.Files = dying{files, &n, at}
	}
	f.run(nil, args...)
	return false
}

// asHEAD makes SameFile fail, which is how v0.2.0 behaved: it never asked.
func asHEAD(d *app.Deps) {
	files, ok := d.Files.(foldingFiles)
	if !ok {
		files = foldingFiles{FileOps: d.Files.(*fsadapter.FileOps)}
	}
	files.err = errors.New("never asked")
	d.Files = files
}

// updatedOff is a skill off with a local edit and an update waiting, recorded
// as v0.2.0 did; the caller then runs this version over those records.
func updatedOff(t *testing.T) *fixture {
	t.Helper()
	f := newFoldingFixture(t)
	f.deps = asHEAD
	f.standard("off")
	f.home.WriteFile(".agents/skills/off/mine.md", "my own edit\n")
	f.ok("check")
	return f
}

const mine = ".agents/skills/off/mine.md"

func TestKillingAnUpdateOfOffIsRecovered(t *testing.T) {
	for at := 1; ; at++ {
		f := updatedOff(t)
		died := killedAt(t, f, at, "updates", "apply", "off", "--yes")
		f.deps = newFoldingFixture(t).deps
		if !died {
			if at < 3 {
				t.Fatalf("the update made only %d writes", at-1)
			}
			return
		}
		r := f.run(nil, "recover")
		if !exists(f, offSkill) {
			t.Fatalf("write %d: the skill is gone\n%s%s", at, r.stdout, r.stderr)
		}
		if _, ok, err := f.state().Operation(); ok || err != nil {
			t.Fatalf("write %d: the operation is still pending: %v\n%s%s", at, err, r.stdout, r.stderr)
		}
		if !exists(f, mine) {
			// The update was complete: the edit comes back by undoing it.
			f.ok("undo", "off")
			if !exists(f, mine) {
				t.Fatalf("write %d: the edit is lost", at)
			}
		}
	}
}

func TestAFinishedOrInterruptedUndoOfOffKeepsWorking(t *testing.T) {
	for at := 1; ; at++ {
		f := updatedOff(t)
		f.ok("updates", "apply", "off", "--yes")
		f.deps = newFoldingFixture(t).deps
		if !killedAt(t, f, at, "undo", "off") {
			if !exists(f, mine) {
				t.Fatal("undo did not restore the edit")
			}
			return
		}
		f.run(nil, "recover")
		if _, ok, err := f.state().Operation(); ok || err != nil {
			t.Fatalf("write %d: the undo is still pending: %v", at, err)
		}
		if !exists(f, offSkill) {
			t.Fatalf("write %d: the skill is gone", at)
		}
	}
}

func TestAnUnreadableOffIsNotOfferedForRemoval(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	f := newFoldingFixture(t)
	writeParkedAsOff(f)
	dir := f.home.Path(".agents/skills/off")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755) //nolint:errcheck // for the cleanup of the home
	for _, args := range [][]string{{"skills", "remove", "off"}, {"skills", "disable", "off"}} {
		if r := f.run(nil, append(args, "--dry-run")...); r.code != 2 {
			t.Errorf("%v = %d\n%s%s", args, r.code, r.stdout, r.stderr)
		}
	}
}

// A failing SameFile never merges two folders.
func TestAFailingSameFileNeverMerges(t *testing.T) {
	f := newFixture(t)
	f.deps = func(d *app.Deps) {
		d.Files = foldingFiles{FileOps: d.Files.(*fsadapter.FileOps), err: errors.New("boom")}
	}
	writeParkedAsOff(f)
	if got := listed(f); len(got) != 0 {
		t.Errorf("skills list = %v, want nothing", got)
	}
	if r := f.run(nil, "skills", "adopt-off", "--dry-run"); r.code != 2 {
		t.Errorf("adopt-off = %d\n%s%s", r.code, r.stdout, r.stderr)
	}
}

// Where case is told apart, off is a folder like any other and its key works.
func TestOffIsAnOrdinaryKeyWhereCaseIsToldApart(t *testing.T) {
	f := newFixture(t)
	testsupport.RequireCaseSensitive(t, storeParent(f))
	f.home.WriteFile(".agents/skills/OFF/parked/SKILL.md", "---\nname: parked\ndescription: d\n---\n")
	f.publish("off", skillFiles("off", "v1"))
	approveFixture(t, f, "skills", "install", repo+"@off")
	if !exists(f, ".agents/skills/off/SKILL.md") || !exists(f, ".agents/skills/OFF/parked/SKILL.md") {
		t.Fatal("off was not installed next to OFF/")
	}
	if got := listed(f); len(got) != 1 || got[0] != "off" {
		t.Errorf("skills list = %v, want off", got)
	}
}
