// Package projectlock is the real ports.ProjectLockStore: it reads and
// rewrites the skills-lock.json at the root of a project the way npx skills
// 1.9.x does (docs/research/project-scope.md sections 4 and 5).
//
//   - The path comes from paths.Paths, never from HOME. The global lock is
//     never opened.
//   - Only a lock whose version is exactly the number 2 is written. Version 1
//     is read and never written; any other version is refused with
//     ports.ErrUnsupportedLockVersion, never upgraded.
//   - The file goes through an orderedjson.Document: the entries that are
//     already there keep their bytes, their key order and their unknown keys.
//     A new entry is placed before the first existing key that sorts after it
//     (UTF-16 code unit order, like Object.keys().sort()), without reordering
//     anything, and never carries a ref. An entry that exists is never
//     replaced.
//   - The mutex skills-lock.json.lock is created exclusively and held only
//     while a write reads the file, compares its revision and writes it
//     atomically; a mutex older than the stale time is broken, like npx does.
//
// Every file access goes through ports.FileOps and ports.ExclusiveFiles.
package projectlock

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"slices"
	"time"
	"unicode/utf16"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/orderedjson"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

var (
	// ErrMalformedLock reports a lock that is not the JSON shape npx writes.
	ErrMalformedLock = ports.ErrMalformedLock
	// ErrUnsafeLock reports a lock that is a symlink or not a regular file.
	ErrUnsafeLock = errors.New("the project skills lock is not a regular file")
)

const (
	supportedVersion             = 2
	emptyLock                    = "{\n  \"version\": 2,\n  \"skills\": {}\n}\n"
	defaultPerm      fs.FileMode = 0o644

	keyVersion = "version"
	keySkills  = "skills"
	keyRef     = "ref"

	acquireTimeout = 10 * time.Second // LOCK_ACQUIRE_TIMEOUT_MS of npx skills
	staleAfter     = 5 * time.Second  // STALE_LOCK_MS of npx skills
	pollEvery      = 10 * time.Millisecond
)

// Store is the skills-lock.json of one project.
type Store struct {
	path, mutex string
	files       ports.FileOps
	excl        ports.ExclusiveFiles

	acquire, stale, poll time.Duration
}

var _ ports.ProjectLockStore = (*Store)(nil)

// New builds the store of the project projectDir.
func New(p paths.Paths, projectDir string, files ports.FileOps, excl ports.ExclusiveFiles) *Store {
	ports.RequireDependency("projectlock.New", "files", files)
	ports.RequireDependency("projectlock.New", "excl", excl)
	return &Store{
		path: p.ProjectLockFile(projectDir), mutex: p.ProjectLockMutexFile(projectDir),
		files: files, excl: excl, acquire: acquireTimeout, stale: staleAfter, poll: pollEvery,
	}
}

// Read implements ports.ProjectLockStore. It takes no mutex, like npx.
func (s *Store) Read() (domain.ProjectLock, error) {
	data, exists, err := s.readFile()
	if err != nil {
		return domain.ProjectLock{}, fmt.Errorf("read project skills lock: %w", err)
	}
	if !exists {
		return domain.ProjectLock{Version: supportedVersion, Entries: []domain.ProjectLockEntry{}}, nil
	}
	p, err := parse(data)
	if err != nil {
		return domain.ProjectLock{}, err
	}
	lock := domain.ProjectLock{Entries: p.entries, Revision: revision(data)}
	if v, ok := p.doc.Root().Get(keyVersion); ok {
		if n, err := v.Int(); err == nil && n >= 0 && n <= math.MaxInt32 {
			lock.Version = int(n)
		}
	}
	return lock, nil
}

// Add implements ports.ProjectLockStore.
func (s *Store) Add(expectedRevision string, entries []domain.RawEntry) error {
	vals := make(map[string]*orderedjson.Value, len(entries))
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		v, err := entryValue(e.Name, e.Raw)
		if err != nil {
			return err
		}
		if _, ok := v.Get(keyRef); ok {
			return fmt.Errorf("add %s: %w", e.Name, ports.ErrRefNotAllowed)
		}
		if _, dup := vals[e.Name]; dup {
			return fmt.Errorf("%s: %w", e.Name, ports.ErrLockEntryExists)
		}
		vals[e.Name] = v
		names = append(names, e.Name)
	}
	slices.SortFunc(names, compareUTF16)
	return s.write(func(data []byte, exists bool) ([]byte, error) {
		if rev := revisionOf(data, exists); rev != expectedRevision {
			return nil, fmt.Errorf("%w: the lock is %q, the plan saw %q", ports.ErrLockMoved, rev, expectedRevision)
		}
		if !exists {
			data = []byte(emptyLock)
		}
		p, err := writable(data)
		if err != nil {
			return nil, err
		}
		if p.skills == nil {
			return nil, fmt.Errorf("%w: the lock has no skills object", ErrMalformedLock)
		}
		for _, n := range names {
			if _, ok := p.skills.Get(n); ok {
				return nil, fmt.Errorf("%s: %w", n, ports.ErrLockEntryExists)
			}
		}
		for _, n := range names {
			if err := insertSorted(p.skills, n, vals[n]); err != nil {
				return nil, fmt.Errorf("add %s: %w", n, err)
			}
		}
		return p.doc.Bytes(), nil
	})
}

// Remove implements ports.ProjectLockStore.
func (s *Store) Remove(expected []domain.RawEntry) error {
	return s.write(func(data []byte, exists bool) ([]byte, error) {
		if !exists {
			return nil, fmt.Errorf("%w: the lock does not exist", ports.ErrLockMoved)
		}
		p, err := writable(data)
		if err != nil {
			return nil, err
		}
		for _, e := range expected {
			var cur *orderedjson.Value
			if p.skills != nil {
				cur, _ = p.skills.Get(e.Name)
			}
			if cur == nil || !bytes.Equal(cur.Bytes(), e.Raw) {
				return nil, fmt.Errorf("%s: %w", e.Name, ports.ErrLockMoved)
			}
		}
		for _, e := range expected {
			p.skills.Delete(e.Name)
		}
		return p.doc.Bytes(), nil
	})
}

// DropEmpty implements ports.ProjectLockStore.
func (s *Store) DropEmpty() error {
	release, err := s.lockMutex()
	if err != nil {
		return err
	}
	data, exists, err := s.readFile()
	if err == nil && exists {
		if string(data) != emptyLock {
			err = fmt.Errorf("drop the project skills lock: it is not the empty lock: %w", ports.ErrLockChanged)
		}
		if err == nil {
			err = s.files.RemoveTree(s.path)
		}
	}
	return errors.Join(err, release())
}

// write reads the lock under the mutex, builds its next content and writes it
// atomically, keeping its mode. Nothing is written when build fails.
func (s *Store) write(build func(data []byte, exists bool) ([]byte, error)) error {
	release, err := s.lockMutex()
	if err != nil {
		return err
	}
	err = func() error {
		data, exists, err := s.readFile()
		if err != nil {
			return fmt.Errorf("read project skills lock: %w", err)
		}
		next, err := build(data, exists)
		if err != nil {
			return err
		}
		perm := defaultPerm
		if mode, err := s.files.Mode(s.path); err == nil {
			perm = mode.Perm()
		}
		if err := s.files.WriteFileAtomic(s.path, next, perm); err != nil {
			return fmt.Errorf("write project skills lock: %w", err)
		}
		return nil
	}()
	return errors.Join(err, release())
}

// refuseLink looks at the lock path without following a link and refuses
// anything that is not a regular file: a link, live or broken, is never read
// as the lock, written through or replaced. A path that is not there is
// absent only when Lstat itself says so.
func (s *Store) refuseLink() (exists bool, err error) {
	mode, err := s.files.Mode(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look at %s: %w", s.path, err)
	}
	if !mode.IsRegular() {
		return false, fmt.Errorf("%w: %s", ErrUnsafeLock, s.path)
	}
	return true, nil
}

func (s *Store) readFile() (data []byte, exists bool, err error) {
	exists, err = s.refuseLink()
	if err != nil || !exists {
		return nil, false, err
	}
	data, err = s.files.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// lockMutex takes skills-lock.json.lock and returns its release.
func (s *Store) lockMutex() (func() error, error) {
	deadline := time.Now().Add(s.acquire)
	for {
		err := s.excl.CreateExclusive(s.mutex, 0o644)
		if err == nil {
			return func() error { return s.files.RemoveTree(s.mutex) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("take the project skills lock mutex: %w", err)
		}
		if mt, err := s.excl.ModTime(s.mutex); err == nil && time.Since(mt) > s.stale {
			// Break it: the rename has one winner, the others see it gone.
			if err := s.breakStale(); err != nil {
				return nil, err
			}
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%w: %s", ports.ErrProjectLockBusy, s.mutex)
		}
		time.Sleep(s.poll)
	}
}

func (s *Store) breakStale() error {
	dead := s.mutex + "." + rand.Text()[:12] + ".stale"
	if err := s.files.Rename(s.mutex, dead); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("break the stale project skills lock mutex: %w", err)
	}
	// Like npx, look again at what the rename took: another writer may have
	// broken the stale mutex and taken a new one in between. That one is not
	// ours to delete; put it back (when nobody took the place meanwhile).
	if mt, err := s.excl.ModTime(dead); err == nil && time.Since(mt) <= s.stale {
		if _, err := s.excl.ModTime(s.mutex); errors.Is(err, fs.ErrNotExist) {
			if err := s.files.Rename(dead, s.mutex); err == nil {
				return nil
			}
		}
	}
	return s.files.RemoveTree(dead)
}

type parsed struct {
	doc     *orderedjson.Document
	skills  *orderedjson.Value
	entries []domain.ProjectLockEntry
}

func parse(data []byte) (parsed, error) {
	doc, err := orderedjson.Parse(data)
	if err != nil {
		return parsed{}, fmt.Errorf("%w: %w", ErrMalformedLock, err)
	}
	if doc.Root().Kind() != orderedjson.KindObject {
		return parsed{}, fmt.Errorf("%w: the lock is a %s", ErrMalformedLock, doc.Root().Kind())
	}
	p := parsed{doc: doc, entries: []domain.ProjectLockEntry{}}
	skills, ok := doc.Root().Get(keySkills)
	if !ok {
		return p, nil
	}
	if skills.Kind() != orderedjson.KindObject {
		return parsed{}, fmt.Errorf("%w: skills is a %s", ErrMalformedLock, skills.Kind())
	}
	p.skills = skills
	for _, name := range skills.Keys() {
		v, _ := skills.Get(name)
		e, err := decodeEntry(name, v)
		if err != nil {
			return parsed{}, err
		}
		p.entries = append(p.entries, e)
	}
	return p, nil
}

// writable parses a lock a write may change: well formed and version 2.
func writable(data []byte) (parsed, error) {
	p, err := parse(data)
	if err != nil {
		return parsed{}, err
	}
	v, ok := p.doc.Root().Get(keyVersion)
	if !ok {
		return parsed{}, fmt.Errorf("no version: %w", ports.ErrUnsupportedLockVersion)
	}
	literal, _ := v.Literal()
	if v.Kind() != orderedjson.KindNumber || literal != "2" {
		return parsed{}, fmt.Errorf("version %s: %w", v.Kind(), ports.ErrUnsupportedLockVersion)
	}
	return p, nil
}

func entryValue(name string, raw []byte) (*orderedjson.Value, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: an entry needs a name", ErrMalformedLock)
	}
	v, err := orderedjson.ParseValue(raw)
	if err != nil {
		return nil, fmt.Errorf("entry %s: %w: %w", name, ErrMalformedLock, err)
	}
	if _, err := decodeEntry(name, v); err != nil {
		return nil, err
	}
	return v, nil
}

func decodeEntry(name string, v *orderedjson.Value) (domain.ProjectLockEntry, error) {
	if v.Kind() != orderedjson.KindObject {
		return domain.ProjectLockEntry{}, fmt.Errorf("entry %s: %w: not an object", name, ErrMalformedLock)
	}
	e := domain.ProjectLockEntry{Name: name, Raw: v.Bytes()}
	fields := []struct {
		key string
		dst *string
	}{
		{"source", &e.Source}, {"sourceType", &e.SourceType}, {"sourceUrl", &e.SourceURL},
		{"skillPath", &e.SkillPath}, {"computedHash", &e.ComputedHash}, {keyRef, &e.Ref},
		{"commit", &e.Commit}, {"skillName", &e.SkillName},
	}
	for _, f := range fields {
		fv, ok := v.Get(f.key)
		if !ok {
			continue
		}
		text, err := fv.Text()
		if err != nil {
			return domain.ProjectLockEntry{}, fmt.Errorf("entry %s, %s: %w: %w", name, f.key, ErrMalformedLock, err)
		}
		*f.dst = text
	}
	return e, nil
}

// insertSorted places key before the first member that sorts after it, or
// last; the members already there keep their order.
func insertSorted(skills *orderedjson.Value, key string, val *orderedjson.Value) error {
	prev := ""
	for _, k := range skills.Keys() {
		if compareUTF16(k, key) > 0 {
			return skills.InsertAfter(prev, key, val)
		}
		prev = k
	}
	return skills.Set(key, val)
}

// compareUTF16 orders strings by UTF-16 code units, like JavaScript's sort.
func compareUTF16(a, b string) int {
	return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
}

func revisionOf(data []byte, exists bool) string {
	if !exists {
		return ""
	}
	return revision(data)
}

func revision(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
