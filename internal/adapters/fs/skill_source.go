package fs

import (
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/shared/contenthash"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

var (
	// ErrSourceLinkEscapes reports a link inside a skill folder that leaves
	// the folder, by a relative path or by an absolute one.
	ErrSourceLinkEscapes = errors.New("a link in the skill leaves its folder")
	// ErrSourceBrokenLink reports a link that points nowhere or loops.
	ErrSourceBrokenLink = errors.New("a link in the skill is broken or loops")
	// ErrSourceCycle reports a link that makes a folder contain itself.
	ErrSourceCycle = errors.New("a link in the skill makes a folder contain itself")
	// ErrSourceUnsupported reports an entry that is neither a file nor a folder.
	ErrSourceUnsupported = errors.New("the skill holds an entry that is not a file or a folder")
	// ErrSourceTooLarge reports a skill over the limits of one copy.
	ErrSourceTooLarge = errors.New("the skill is too large to copy")
	// ErrSourceNoSkillMD reports a source folder without a regular SKILL.md.
	ErrSourceNoSkillMD = errors.New("the folder has no SKILL.md")
	// ErrNoOpenat2 reports a kernel without openat2 (Linux 5.6): the copy
	// fails closed rather than follow links without the kernel's confinement.
	ErrNoOpenat2 = errors.New("this kernel has no openat2, needed to copy skills safely")
)

const (
	defaultMaxFiles       = 5000
	defaultMaxBytes int64 = 64 << 20
	maxSourceDepth        = 64
)

// StagedSkill is a skill folder copied to a staging directory.
type StagedSkill struct {
	// TreeSHA is the git tree SHA of the copy (treehash.Dir).
	TreeSHA string
	// ContentHash is the computedHash of the copy (contenthash.Dir).
	ContentHash string
	// Files is the number of files copied.
	Files int
}

// SourceHooks changes what SourceOps does, for tests.
type SourceHooks struct {
	// Openat2 replaces unix.Openat2.
	Openat2 func(dirfd int, path string, how *unix.OpenHow) (int, error)
	// MaxFiles and MaxBytes replace the limits of one copy when non-zero.
	MaxFiles int
	MaxBytes int64
}

// SourceOps copies a skill folder that may belong to another project or to
// the global store, which skillhub must not trust, into a staging directory.
type SourceOps struct {
	guard    paths.Guard
	openat2  func(dirfd int, path string, how *unix.OpenHow) (int, error)
	maxFiles int
	maxBytes int64
}

// NewSourceOps builds a SourceOps that refuses every path guard refuses.
func NewSourceOps(guard paths.Guard) *SourceOps { return NewSourceOpsWithHooks(guard, SourceHooks{}) }

// NewSourceOpsWithHooks is NewSourceOps with the hooks of tests.
func NewSourceOpsWithHooks(guard paths.Guard, h SourceHooks) *SourceOps {
	s := &SourceOps{guard: guard, openat2: unix.Openat2, maxFiles: defaultMaxFiles, maxBytes: defaultMaxBytes}
	if h.Openat2 != nil {
		s.openat2 = h.Openat2
	}
	if h.MaxFiles > 0 {
		s.maxFiles = h.MaxFiles
	}
	if h.MaxBytes > 0 {
		s.maxBytes = h.MaxBytes
	}
	return s
}

// stager is the state of one copy.
type stager struct {
	s     *SourceOps
	root  int
	dst   string
	files int
	bytes int64
	stack []unix.Stat_t
}

// StageSkill copies the folder srcDir to dstDir, which must not exist, with
// what npx skills copies (docs/research/project-scope.md 3.4): no
// metadata.json, .git, __pycache__ or __pypackages__, real files even where
// the source holds an internal link, permission bits of the file only. Every
// path below srcDir is opened with openat2(RESOLVE_BENEATH), so the kernel
// refuses a link that leaves the folder (ErrSourceLinkEscapes). A failed copy
// leaves nothing behind. srcDir itself may be a link.
func (s *SourceOps) StageSkill(srcDir, dstDir string) (out StagedSkill, err error) {
	src, dst := filepath.Clean(srcDir), filepath.Clean(dstDir)
	if !filepath.IsAbs(src) || !filepath.IsAbs(dst) {
		return StagedSkill{}, fmt.Errorf("stage skill: %w: paths must be absolute", paths.ErrInvalidPath)
	}
	if err := errors.Join(s.guard.Check(src), s.guard.Check(dst), s.guard.Check(filepath.Dir(dst))); err != nil {
		return StagedSkill{}, fmt.Errorf("stage skill: %w", err)
	}
	if _, err := os.Lstat(dst); err == nil {
		return StagedSkill{}, &iofs.PathError{Op: "stage", Path: dst, Err: iofs.ErrExist}
	} else if !errors.Is(err, iofs.ErrNotExist) {
		return StagedSkill{}, err
	}
	root, err := unix.Open(src, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return StagedSkill{}, &iofs.PathError{Op: "stage", Path: src, Err: err}
	}
	defer unix.Close(root)
	if real, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(root)); err != nil {
		return StagedSkill{}, err
	} else if err := s.guard.Check(real); err != nil {
		return StagedSkill{}, fmt.Errorf("stage skill: %w", err)
	}
	if err := os.Mkdir(dst, 0o755); err != nil {
		return StagedSkill{}, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, removeTreeWritable(dst))
		}
	}()
	st := &stager{s: s, root: root, dst: dst}
	if err := st.dir("."); err != nil {
		return StagedSkill{}, err
	}
	if info, err := os.Lstat(filepath.Join(dst, "SKILL.md")); err != nil || !info.Mode().IsRegular() {
		return StagedSkill{}, fmt.Errorf("%w: %s", ErrSourceNoSkillMD, src)
	}
	tree, err := treehash.Dir(dst)
	if err != nil {
		return StagedSkill{}, err
	}
	hash, err := contenthash.Dir(dst)
	if err != nil {
		return StagedSkill{}, err
	}
	return StagedSkill{TreeSHA: tree.SHA, ContentHash: hash, Files: st.files}, nil
}

// open opens rel below the source root, refusing what leaves it.
func (st *stager) open(rel string, flags int) (int, error) {
	how := unix.OpenHow{Flags: uint64(flags | unix.O_CLOEXEC), Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_MAGICLINKS}
	fd, err := st.s.openat2(st.root, rel, &how)
	switch {
	case err == nil:
		return fd, nil
	case errors.Is(err, unix.ENOSYS):
		return -1, ErrNoOpenat2
	case errors.Is(err, unix.EXDEV):
		return -1, fmt.Errorf("%w: %s", ErrSourceLinkEscapes, rel)
	case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ELOOP):
		return -1, fmt.Errorf("%w: %s", ErrSourceBrokenLink, rel)
	}
	return -1, &iofs.PathError{Op: "open", Path: rel, Err: err}
}

func (st *stager) dir(rel string) error {
	fd, err := st.open(rel, unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), rel)
	defer f.Close()
	var self unix.Stat_t
	if err := unix.Fstat(fd, &self); err != nil {
		return err
	}
	for _, up := range st.stack {
		if up.Dev == self.Dev && up.Ino == self.Ino {
			return fmt.Errorf("%w: %s", ErrSourceCycle, rel)
		}
	}
	if len(st.stack) >= maxSourceDepth {
		return fmt.Errorf("%w: deeper than %d folders", ErrSourceTooLarge, maxSourceDepth)
	}
	st.stack = append(st.stack, self)
	defer func() { st.stack = st.stack[:len(st.stack)-1] }()

	entries, err := f.ReadDir(-1)
	if err != nil {
		return &iofs.PathError{Op: "readdir", Path: rel, Err: err}
	}
	slices.SortFunc(entries, func(a, b iofs.DirEntry) int { return compareNames(a.Name(), b.Name()) })
	for _, e := range entries {
		child := e.Name()
		if rel != "." {
			child = rel + "/" + e.Name()
		}
		isDir := e.Type().IsDir()
		if e.Type()&iofs.ModeSymlink != 0 {
			// An excluded name is skipped without opening what it points at.
			if contenthash.Excluded(e.Name(), true) || contenthash.Excluded(e.Name(), false) {
				continue
			}
		} else if contenthash.Excluded(e.Name(), isDir) {
			continue
		}
		if err := st.entry(child); err != nil {
			return err
		}
	}
	return nil
}

func (st *stager) entry(rel string) error {
	fd, err := st.open(rel, unix.O_RDONLY|unix.O_NONBLOCK)
	if err != nil {
		return err
	}
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil {
		unix.Close(fd)
		return err
	}
	switch info.Mode & unix.S_IFMT {
	case unix.S_IFDIR:
		unix.Close(fd)
		return st.dir(rel)
	case unix.S_IFREG:
		f := os.NewFile(uintptr(fd), rel)
		defer f.Close()
		return st.file(rel, f, iofs.FileMode(info.Mode&0o777))
	}
	unix.Close(fd)
	return fmt.Errorf("%w: %s", ErrSourceUnsupported, rel)
}

func (st *stager) file(rel string, in *os.File, perm iofs.FileMode) error {
	if st.files++; st.files > st.s.maxFiles {
		return fmt.Errorf("%w: more than %d files", ErrSourceTooLarge, st.s.maxFiles)
	}
	target := filepath.Join(st.dst, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, st.s.maxBytes-st.bytes+1))
	if st.bytes += n; err == nil && st.bytes > st.s.maxBytes {
		err = fmt.Errorf("%w: more than %d bytes", ErrSourceTooLarge, st.s.maxBytes)
	}
	if err == nil {
		err = out.Chmod(perm)
	}
	return errors.Join(err, out.Close())
}

func compareNames(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
