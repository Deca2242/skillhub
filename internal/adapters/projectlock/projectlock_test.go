package projectlock_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/projectlock"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

func TestMain(m *testing.M) { testsupport.Main(m) }

var _ ports.ProjectLockStore = (*projectlock.Store)(nil)

// Entries as npx skills 1.9.1 writes them (docs/research/project-scope.md 8.2).
const (
	alphaRaw = "{\n  \"source\": \"example/demo-skills\",\n  \"commit\": \"0123456789abcdef0123456789abcdef01234567\",\n  \"sourceType\": \"github\",\n  \"skillPath\": \"skills/alpha/SKILL.md\",\n  \"computedHash\": \"24e7c17c65e30b88fde2b19a53703c417cbb59e46a52644db651e897ff39e1dc\"\n}"
	betaRaw  = "{\n  \"source\": \"example/demo-skills\",\n  \"commit\": \"0123456789abcdef0123456789abcdef01234567\",\n  \"sourceType\": \"github\",\n  \"skillPath\": \"skills/beta/SKILL.md\",\n  \"computedHash\": \"32a228cb064f51ec6f406bbfbb3dd75874e9a6a867f674ae537acecca7724b2e\"\n}"
	gammaRaw = "{\n  \"source\": \"example/other-skills\",\n  \"commit\": \"89abcdef0123456789abcdef0123456789abcdef\",\n  \"sourceType\": \"github\",\n  \"skillPath\": \"gamma/SKILL.md\",\n  \"computedHash\": \"4bfd78539b8b3a950c1e65e93c32c80cc28c2d4d007bd8beea7880b5a61f0acf\"\n}"
	emptyLk  = "{\n  \"version\": 2,\n  \"skills\": {}\n}\n"
)

// indent nests an entry at depth 2 (the skills object is at depth 1) as JSON.stringify(…, null, 2) does.
func indent(raw string) string {
	out := ""
	for _, r := range raw {
		out += string(r)
		if r == '\n' {
			out += "    "
		}
	}
	return out
}

func lockOf(version string, entries ...[2]string) string {
	s := "{\n  \"version\": " + version + ",\n  \"skills\": "
	if len(entries) == 0 {
		return s + "{}\n}\n"
	}
	s += "{\n"
	for i, e := range entries {
		s += "    \"" + e[0] + "\": " + indent(e[1])
		if i < len(entries)-1 {
			s += ","
		}
		s += "\n"
	}
	return s + "  }\n}\n"
}

type world struct {
	t      *testing.T
	dir    string
	p      paths.Paths
	files  ports.FileOps
	store  *projectlock.Store
	lock   string
	mutex  string
	wrap   func(ports.FileOps) ports.FileOps
	fsOps  *fsadapter.FileOps
	global string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	h := testsupport.NewHome(t)
	dir := h.Mkdir("proj")
	return build(t, h.Paths(), dir, nil)
}

func build(t *testing.T, p paths.Paths, dir string, wrap func(ports.FileOps) ports.FileOps) *world {
	ops := fsadapter.NewFileOps(p.Guard())
	var files ports.FileOps = ops
	if wrap != nil {
		files = wrap(ops)
	}
	s := projectlock.New(p, dir, files, ops)
	s.SetTiming(300*time.Millisecond, 5*time.Second, 5*time.Millisecond)
	return &world{t: t, dir: dir, p: p, files: files, store: s, lock: p.ProjectLockFile(dir), mutex: p.ProjectLockMutexFile(dir), fsOps: ops}
}

func (w *world) write(content string) {
	w.t.Helper()
	if err := os.WriteFile(w.lock, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) read() string {
	w.t.Helper()
	b, err := os.ReadFile(w.lock)
	if err != nil {
		w.t.Fatal(err)
	}
	return string(b)
}

func (w *world) noMutex() {
	w.t.Helper()
	if _, err := os.Lstat(w.mutex); !errors.Is(err, iofs.ErrNotExist) {
		w.t.Fatalf("the mutex is still there: %v", err)
	}
}

func raw(name, r string) domain.RawEntry { return domain.RawEntry{Name: name, Raw: []byte(r)} }

func TestReadOfAMissingLockIsAnEmptyVersion2(t *testing.T) {
	w := newWorld(t)
	l, err := w.store.Read()
	if err != nil || l.Version != 2 || len(l.Entries) != 0 || l.Revision != "" {
		t.Fatalf("got %+v, %v", l, err)
	}
}

func TestReadDecodesTheEntriesAndKeepsTheirBytes(t *testing.T) {
	w := newWorld(t)
	w.write(lockOf("2", [2]string{"alpha", alphaRaw}, [2]string{"gamma", gammaRaw}))
	l, err := w.store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if l.Version != 2 || len(l.Entries) != 2 || l.Revision == "" {
		t.Fatalf("got %+v", l)
	}
	a := l.Entries[0]
	if a.Name != "alpha" || a.Source != "example/demo-skills" || a.SourceType != "github" || a.SkillPath != "skills/alpha/SKILL.md" ||
		a.Commit != "0123456789abcdef0123456789abcdef01234567" || a.ComputedHash != "24e7c17c65e30b88fde2b19a53703c417cbb59e46a52644db651e897ff39e1dc" || string(a.Raw) != alphaRaw {
		t.Fatalf("alpha decoded as %+v", a)
	}
}

func TestVersion1IsReadButNeverWritten(t *testing.T) {
	w := newWorld(t)
	v1 := lockOf("1", [2]string{"alpha", alphaRaw})
	w.write(v1)
	l, err := w.store.Read()
	if err != nil || l.Version != 1 || len(l.Entries) != 1 {
		t.Fatalf("got %+v, %v", l, err)
	}
	if err := w.store.Add(l.Revision, []domain.RawEntry{raw("beta", betaRaw)}); !errors.Is(err, ports.ErrUnsupportedLockVersion) {
		t.Fatalf("want ErrUnsupportedLockVersion, got %v", err)
	}
	if w.read() != v1 {
		t.Fatal("the lock was written")
	}
	w.noMutex()
}

func TestOtherVersionsAreRefusedWithoutWriting(t *testing.T) {
	for _, v := range []string{"3", "0", "2.0", "\"2\"", "null"} {
		t.Run(v, func(t *testing.T) {
			w := newWorld(t)
			body := lockOf(v, [2]string{"alpha", alphaRaw})
			w.write(body)
			l, _ := w.store.Read()
			err := w.store.Add(l.Revision, []domain.RawEntry{raw("beta", betaRaw)})
			if !errors.Is(err, ports.ErrUnsupportedLockVersion) {
				t.Fatalf("want ErrUnsupportedLockVersion, got %v", err)
			}
			if err := w.store.Remove([]domain.RawEntry{raw("alpha", alphaRaw)}); !errors.Is(err, ports.ErrUnsupportedLockVersion) {
				t.Fatalf("remove: want ErrUnsupportedLockVersion, got %v", err)
			}
			if w.read() != body {
				t.Fatal("the lock was written")
			}
			w.noMutex()
		})
	}
}

func TestAMalformedLockIsRefused(t *testing.T) {
	for name, body := range map[string]string{"not json": "nope", "array": "[]\n", "skills not object": "{\"version\": 2, \"skills\": []}\n", "entry not object": "{\"version\": 2, \"skills\": {\"a\": 1}}\n"} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.write(body)
			if _, err := w.store.Read(); !errors.Is(err, ports.ErrMalformedLock) {
				t.Fatalf("read: want ErrMalformedLock, got %v", err)
			}
			if err := w.store.Add("x", []domain.RawEntry{raw("beta", betaRaw)}); err == nil {
				t.Fatal("add succeeded")
			}
			if w.read() != body {
				t.Fatal("the lock was written")
			}
		})
	}
}

func TestAddCreatesAMissingLikeNpxDoes(t *testing.T) {
	w := newWorld(t)
	if err := w.store.Add("", []domain.RawEntry{raw("beta", betaRaw), raw("alpha", alphaRaw)}); err != nil {
		t.Fatal(err)
	}
	if got, want := w.read(), lockOf("2", [2]string{"alpha", alphaRaw}, [2]string{"beta", betaRaw}); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	w.noMutex()
}

func TestAddInsertsInSortedPositionAndKeepsTheRest(t *testing.T) {
	w := newWorld(t)
	w.write(lockOf("2", [2]string{"alpha", alphaRaw}, [2]string{"beta", betaRaw}))
	l, _ := w.store.Read()
	if err := w.store.Add(l.Revision, []domain.RawEntry{raw("gamma", gammaRaw)}); err != nil {
		t.Fatal(err)
	}
	if got, want := w.read(), lockOf("2", [2]string{"alpha", alphaRaw}, [2]string{"beta", betaRaw}, [2]string{"gamma", gammaRaw}); got != want {
		t.Fatalf("got\n%s", got)
	}
	// A key between two existing ones goes between them (go-release < golang-x).
	w.write(lockOf("2", [2]string{"alpha", alphaRaw}, [2]string{"gamma", gammaRaw}))
	l, _ = w.store.Read()
	if err := w.store.Add(l.Revision, []domain.RawEntry{raw("beta", betaRaw)}); err != nil {
		t.Fatal(err)
	}
	if got, want := w.read(), lockOf("2", [2]string{"alpha", alphaRaw}, [2]string{"beta", betaRaw}, [2]string{"gamma", gammaRaw}); got != want {
		t.Fatalf("got\n%s", got)
	}
}

func TestAddDoesNotReorderWhatIsThere(t *testing.T) {
	w := newWorld(t)
	w.write(lockOf("2", [2]string{"gamma", gammaRaw}, [2]string{"alpha", alphaRaw}))
	l, _ := w.store.Read()
	if err := w.store.Add(l.Revision, []domain.RawEntry{raw("beta", betaRaw)}); err != nil {
		t.Fatal(err)
	}
	if got, want := w.read(), lockOf("2", [2]string{"beta", betaRaw}, [2]string{"gamma", gammaRaw}, [2]string{"alpha", alphaRaw}); got != want {
		t.Fatalf("got\n%s", got)
	}
}

func TestAddKeepsExistingEntriesByteForByteWithTheirOddKeys(t *testing.T) {
	odd := "{\n  \"source\": \"example/demo-skills\",\n  \"ref\": \"v1.2.0\",\n  \"commit\": \"0123456789abcdef0123456789abcdef01234567\",\n  \"sourceType\": \"github\",\n  \"skillPath\": \"skills/delta/SKILL.md\",\n  \"computedHash\": \"24e7c17c65e30b88fde2b19a53703c417cbb59e46a52644db651e897ff39e1dc\",\n  \"via\": \"x\",\n  \"weird\": [1, 2.50, \"\\u00e9\"]\n}"
	w := newWorld(t)
	w.write(lockOf("2", [2]string{"delta", odd}))
	l, _ := w.store.Read()
	if err := w.store.Add(l.Revision, []domain.RawEntry{raw("zeta", gammaRaw)}); err != nil {
		t.Fatal(err)
	}
	got, _ := w.store.Read()
	if len(got.Entries) != 2 || string(got.Entries[0].Raw) != "{\n  \"source\": \"example/demo-skills\",\n  \"ref\": \"v1.2.0\",\n  \"commit\": \"0123456789abcdef0123456789abcdef01234567\",\n  \"sourceType\": \"github\",\n  \"skillPath\": \"skills/delta/SKILL.md\",\n  \"computedHash\": \"24e7c17c65e30b88fde2b19a53703c417cbb59e46a52644db651e897ff39e1dc\",\n  \"via\": \"x\",\n  \"weird\": [\n    1,\n    2.50,\n    \"\\u00e9\"\n  ]\n}" {
		// orderedjson writes arrays one item per line like JSON.stringify; the
		// scalars keep their exact bytes (2.50, \u00e9).
		t.Fatalf("the existing entry changed: %q", got.Entries[0].Raw)
	}
	if got.Entries[0].Ref != "v1.2.0" {
		t.Fatal("ref lost")
	}
}

func TestAddRefusesWhatItMust(t *testing.T) {
	withRef := "{\n  \"source\": \"a/b\",\n  \"ref\": \"main\",\n  \"sourceType\": \"github\",\n  \"computedHash\": \"x\"\n}"
	cases := map[string]struct {
		entries []domain.RawEntry
		want    error
	}{
		"ref":         {[]domain.RawEntry{raw("zeta", withRef)}, ports.ErrRefNotAllowed},
		"exists":      {[]domain.RawEntry{raw("alpha", alphaRaw)}, ports.ErrLockEntryExists},
		"all or none": {[]domain.RawEntry{raw("beta", betaRaw), raw("alpha", alphaRaw)}, ports.ErrLockEntryExists},
		"malformed":   {[]domain.RawEntry{raw("zeta", "{")}, ports.ErrMalformedLock},
		"duplicate":   {[]domain.RawEntry{raw("zeta", gammaRaw), raw("zeta", gammaRaw)}, ports.ErrLockEntryExists},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			body := lockOf("2", [2]string{"alpha", alphaRaw})
			w.write(body)
			l, _ := w.store.Read()
			if err := w.store.Add(l.Revision, c.entries); !errors.Is(err, c.want) {
				t.Fatalf("want %v, got %v", c.want, err)
			}
			if w.read() != body {
				t.Fatal("the lock was written")
			}
			w.noMutex()
		})
	}
}

func TestAddRefusesAnotherRevisionUnderTheMutex(t *testing.T) {
	w := newWorld(t)
	w.write(lockOf("2", [2]string{"alpha", alphaRaw}))
	l, _ := w.store.Read()
	other := lockOf("2", [2]string{"alpha", alphaRaw}, [2]string{"gamma", gammaRaw})
	w.write(other) // somebody wrote after the plan was made
	if err := w.store.Add(l.Revision, []domain.RawEntry{raw("beta", betaRaw)}); !errors.Is(err, ports.ErrLockMoved) {
		t.Fatalf("want ErrLockMoved, got %v", err)
	}
	if w.read() != other {
		t.Fatal("the lock was written")
	}
	w.noMutex()
	// A lock that appeared where none was seen is another revision too.
	w2 := newWorld(t)
	w2.write(emptyLk)
	if err := w2.store.Add("", []domain.RawEntry{raw("beta", betaRaw)}); !errors.Is(err, ports.ErrLockMoved) {
		t.Fatalf("want ErrLockMoved, got %v", err)
	}
}

type spyFiles struct {
	ports.FileOps
	mutex   string
	atWrite []bool
}

func (s *spyFiles) WriteFileAtomic(p string, d []byte, perm iofs.FileMode) error {
	_, err := os.Lstat(s.mutex)
	s.atWrite = append(s.atWrite, err == nil)
	return s.FileOps.WriteFileAtomic(p, d, perm)
}

func TestTheMutexIsHeldOnlyWhileItWrites(t *testing.T) {
	h := testsupport.NewHome(t)
	dir := h.Mkdir("proj")
	var spy *spyFiles
	w := build(t, h.Paths(), dir, func(f ports.FileOps) ports.FileOps {
		spy = &spyFiles{FileOps: f, mutex: h.Paths().ProjectLockMutexFile(dir)}
		return spy
	})
	if err := w.store.Add("", []domain.RawEntry{raw("alpha", alphaRaw)}); err != nil {
		t.Fatal(err)
	}
	if len(spy.atWrite) != 1 || !spy.atWrite[0] {
		t.Fatalf("the mutex was not held during the write: %v", spy.atWrite)
	}
	w.noMutex()
	// Reading never takes it.
	if _, err := w.store.Read(); err != nil {
		t.Fatal(err)
	}
	w.noMutex()
}

func TestABusyMutexIsReportedAndLeftAlone(t *testing.T) {
	w := newWorld(t)
	if err := w.fsOps.CreateExclusive(w.mutex, 0o644); err != nil {
		t.Fatal(err)
	}
	err := w.store.Add("", []domain.RawEntry{raw("alpha", alphaRaw)})
	if !errors.Is(err, ports.ErrProjectLockBusy) {
		t.Fatalf("want ErrProjectLockBusy, got %v", err)
	}
	if _, err := os.Lstat(w.mutex); err != nil {
		t.Fatal("a mutex that is not ours was removed")
	}
	if _, err := os.Lstat(w.lock); err == nil {
		t.Fatal("the lock was written")
	}
}

func TestAStaleMutexIsBroken(t *testing.T) {
	w := newWorld(t)
	if err := w.fsOps.CreateExclusive(w.mutex, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(w.mutex, old, old); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Add("", []domain.RawEntry{raw("alpha", alphaRaw)}); err != nil {
		t.Fatal(err)
	}
	w.noMutex()
	entries, _ := os.ReadDir(w.dir)
	for _, e := range entries {
		if e.Name() != "skills-lock.json" {
			t.Fatalf("left behind: %s", e.Name())
		}
	}
}

func TestASymlinkedLockIsNeverWrittenThrough(t *testing.T) {
	w := newWorld(t)
	target := filepath.Join(w.dir, "elsewhere.json")
	body := lockOf("2")
	if err := os.WriteFile(target, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, w.lock); err != nil {
		t.Fatal(err)
	}
	// The revision is the one the lock really has, so only the link check can say no.
	sum := sha256.Sum256([]byte(body))
	l := domain.ProjectLock{Revision: hex.EncodeToString(sum[:])}
	if err := w.store.Add(l.Revision, []domain.RawEntry{raw("alpha", alphaRaw)}); !errors.Is(err, projectlock.ErrUnsafeLock) {
		t.Fatalf("want ErrUnsafeLock, got %v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != body {
		t.Fatal("the link target was written")
	}
	w.noMutex()
}

func TestRemoveTakesOutOnlyTheExactBytesAndGivesBackTheOldFile(t *testing.T) {
	w := newWorld(t)
	before := lockOf("2", [2]string{"alpha", alphaRaw}, [2]string{"gamma", gammaRaw})
	w.write(before)
	l, _ := w.store.Read()
	if err := w.store.Add(l.Revision, []domain.RawEntry{raw("beta", betaRaw)}); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Remove([]domain.RawEntry{raw("beta", "{}")}); !errors.Is(err, ports.ErrLockMoved) {
		t.Fatalf("different bytes: want ErrLockMoved, got %v", err)
	}
	if err := w.store.Remove([]domain.RawEntry{raw("nope", betaRaw)}); !errors.Is(err, ports.ErrLockMoved) {
		t.Fatalf("missing entry: want ErrLockMoved, got %v", err)
	}
	if err := w.store.Remove([]domain.RawEntry{raw("beta", betaRaw)}); err != nil {
		t.Fatal(err)
	}
	if w.read() != before {
		t.Fatalf("not the file before:\n%s", w.read())
	}
	w.noMutex()
}

func TestRemoveIsAllOrNone(t *testing.T) {
	w := newWorld(t)
	body := lockOf("2", [2]string{"alpha", alphaRaw}, [2]string{"beta", betaRaw})
	w.write(body)
	if err := w.store.Remove([]domain.RawEntry{raw("alpha", alphaRaw), raw("beta", "{}")}); !errors.Is(err, ports.ErrLockMoved) {
		t.Fatalf("got %v", err)
	}
	if w.read() != body {
		t.Fatal("the lock was written")
	}
}

func TestDropEmptyDeletesOnlyTheExactEmptyLock(t *testing.T) {
	w := newWorld(t)
	if err := w.store.DropEmpty(); err != nil { // missing stays missing
		t.Fatal(err)
	}
	w.write(emptyLk)
	if err := w.store.DropEmpty(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(w.lock); err == nil {
		t.Fatal("the empty lock is still there")
	}
	body := lockOf("2", [2]string{"alpha", alphaRaw})
	w.write(body)
	if err := w.store.DropEmpty(); !errors.Is(err, ports.ErrLockChanged) {
		t.Fatalf("want ErrLockChanged, got %v", err)
	}
	if w.read() != body {
		t.Fatal("the lock was changed")
	}
	w.noMutex()
}

func TestTheGlobalLockIsNeverOpened(t *testing.T) {
	h := testsupport.NewHome(t)
	dir := h.Mkdir("proj")
	global := h.Paths().SkillsLockFile()
	if err := os.MkdirAll(filepath.Dir(global), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(global, []byte("{\"version\":3}"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := build(t, h.Paths(), dir, nil)
	if err := w.store.Add("", []domain.RawEntry{raw("alpha", alphaRaw)}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(global); string(b) != "{\"version\":3}" {
		t.Fatal("the global lock changed")
	}
}

func TestABrokenSymlinkAsTheLockIsNeverAbsentNorReplaced(t *testing.T) {
	setup := func(t *testing.T) *world {
		w := newWorld(t)
		if err := os.Symlink("../shared/skills-lock.json", w.lock); err != nil {
			t.Fatal(err)
		}
		return w
	}
	same := func(t *testing.T, w *world) {
		t.Helper()
		if got, err := os.Readlink(w.lock); err != nil || got != "../shared/skills-lock.json" {
			t.Fatalf("the link changed: %q, %v", got, err)
		}
		w.noMutex()
	}
	one := []domain.RawEntry{raw("alpha", alphaRaw)}
	for name, op := range map[string]func(w *world) error{
		"Read":      func(w *world) error { _, err := w.store.Read(); return err },
		"Add":       func(w *world) error { return w.store.Add("", one) },
		"Remove":    func(w *world) error { return w.store.Remove(one) },
		"DropEmpty": func(w *world) error { return w.store.DropEmpty() },
	} {
		t.Run(name, func(t *testing.T) {
			w := setup(t)
			if err := op(w); !errors.Is(err, projectlock.ErrUnsafeLock) {
				t.Fatalf("want ErrUnsafeLock, got %v", err)
			}
			same(t, w)
		})
	}
}

// swapOnRename replaces the mutex with a fresh one right before the first
// rename of it: another writer broke the stale mutex and took a new one
// between this writer's look and its rename.
type swapOnRename struct {
	ports.FileOps
	mutex string
	ops   *fsadapter.FileOps
	done  bool
}

func (f *swapOnRename) Rename(from, to string) error {
	if !f.done && from == f.mutex {
		f.done = true
		if err := f.FileOps.RemoveTree(f.mutex); err != nil {
			return err
		}
		if err := f.ops.CreateExclusive(f.mutex, 0o644); err != nil {
			return err
		}
	}
	return f.FileOps.Rename(from, to)
}

func TestAMutexAnotherWriterTookAfterTheStaleOneIsPutBack(t *testing.T) {
	h := testsupport.NewHome(t)
	p := h.Paths()
	dir := h.Mkdir("proj")
	var swap *swapOnRename
	w := build(t, p, dir, func(ops ports.FileOps) ports.FileOps {
		swap = &swapOnRename{FileOps: ops, mutex: p.ProjectLockMutexFile(dir), ops: ops.(*fsadapter.FileOps)}
		return swap
	})
	if err := w.fsOps.CreateExclusive(w.mutex, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(w.mutex, old, old); err != nil {
		t.Fatal(err)
	}
	err := w.store.Add("", []domain.RawEntry{raw("alpha", alphaRaw)})
	if !errors.Is(err, ports.ErrProjectLockBusy) {
		t.Fatalf("want ErrProjectLockBusy (the other writer holds the mutex), got %v", err)
	}
	if !swap.done {
		t.Fatal("the swap never happened")
	}
	info, statErr := os.Lstat(w.mutex)
	if statErr != nil {
		t.Fatal("the fresh mutex of the other writer was deleted")
	}
	if time.Since(info.ModTime()) > time.Minute {
		t.Fatal("the mutex is the old one")
	}
	if _, err := os.Lstat(w.lock); err == nil {
		t.Fatal("the lock was written without the mutex")
	}
	entries, _ := os.ReadDir(w.dir)
	for _, e := range entries {
		if e.Name() != filepath.Base(w.mutex) {
			t.Fatalf("left behind: %s", e.Name())
		}
	}
}
