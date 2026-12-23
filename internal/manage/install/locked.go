package install

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// Bringing back a skill a project lock records (docs/design-v3.md 6.4,
// docs/research/project-scope.md 9.3). The downloader here reads GitHub and
// websites; only GitHub entries can be restored, because only they name a
// repository, a path and a commit that Resolve reads exactly. The planner of
// this package is not used: it refuses a pinned commit and writes a global
// lock entry, and the project is restored by the batch of K1a.

var (
	// ErrNotRestorable matches every *NotRestorableError: an entry this
	// downloader cannot bring back.
	ErrNotRestorable = errors.New("the lock entry cannot be restored from here")
	// ErrLockedMismatch reports that what GitHub holds is not what the lock
	// records: another path, or another commit than the recorded one.
	ErrLockedMismatch = errors.New("GitHub does not hold what the lock records")
)

// Reason says why an entry cannot be restored.
type Reason string

const (
	// ReasonSourceType is an origin other than GitHub: local, well-known,
	// download, node_modules, git or gitlab.
	ReasonSourceType Reason = "source_type"
	// ReasonIncomplete is a GitHub entry without what a restore needs: the
	// repository, the path of a SKILL.md, or a valid commit.
	ReasonIncomplete Reason = "incomplete"
)

// NotRestorableError is the refusal of an entry.
type NotRestorableError struct {
	Reason Reason
	// SourceType is the entry's origin type, set for ReasonSourceType.
	SourceType string
	Detail     string
}

func (e *NotRestorableError) Error() string {
	if e.Reason == ReasonSourceType {
		return fmt.Sprintf("%s: origin type %q", ErrNotRestorable, e.SourceType)
	}
	return fmt.Sprintf("%s: %s", ErrNotRestorable, e.Detail)
}

// Is makes every NotRestorableError match ErrNotRestorable.
func (e *NotRestorableError) Is(target error) bool { return target == ErrNotRestorable }

// Locked is what a project lock entry records of a skill to bring back.
type Locked struct {
	// Key is the entry's key in the lock.
	Key        string
	Source     string
	SourceType string
	SkillPath  string
	// Commit is the recorded commit; "" when the entry has none.
	Commit string
	// Ref is the recorded ref, read only to know where to look when there is
	// no commit. A restore never writes one.
	Ref string
}

var lockedCommitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Check says whether the entry can be restored from GitHub: nil, or a
// *NotRestorableError that says why not.
func (l Locked) Check() error {
	if l.SourceType != "github" {
		return &NotRestorableError{Reason: ReasonSourceType, SourceType: l.SourceType}
	}
	incomplete := func(format string, args ...any) error {
		return &NotRestorableError{Reason: ReasonIncomplete, Detail: fmt.Sprintf(format, args...)}
	}
	switch {
	case l.Source == "" || l.SkillPath == "":
		return incomplete("the entry has no source or no skill path")
	case !validRepo(l.Source):
		return incomplete("source %q is not a GitHub repository", l.Source)
	case path.Clean(l.SkillPath) != l.SkillPath:
		// An exact path is one that Clean leaves as it is: no "..", ".", doubled
		// or leading slash, so that what is offered is what Resolve will find.
		return incomplete("skill path %q is not a plain path", l.SkillPath)
	case path.Base(l.SkillPath) != skillFile:
		return incomplete("skill path %q is not a SKILL.md", l.SkillPath)
	case l.Commit != "" && !lockedCommitRE.MatchString(l.Commit):
		return incomplete("commit %q is not a 40 character hash", l.Commit)
	}
	if dir := path.Dir(l.SkillPath); dir != "." && !validPath(dir) {
		return incomplete("skill path %q is not a plain path", l.SkillPath)
	}
	return nil
}

// ResolveLocked resolves the skill the entry records: its repository at the
// recorded commit, or at the head of the recorded ref or of the default
// branch when there is no commit (Resolved.Commit then says which commit that
// is), and only the folder whose SKILL.md is exactly SkillPath. Resolve reads
// GitHub only. The result never carries a ref.
func (r Resolver) ResolveLocked(ctx context.Context, l Locked) (Resolved, error) {
	if err := l.Check(); err != nil {
		return Resolved{}, err
	}
	src := Source{Repo: l.Source, Ref: l.Commit}
	if src.Ref == "" {
		src.Ref = l.Ref
	}
	if dir := path.Dir(l.SkillPath); dir != "." {
		src.Subpath = dir
	}
	res, err := r.resolve(ctx, src)
	if err != nil {
		return Resolved{}, err
	}
	res.Ref = ""
	if res.SkillPath != l.SkillPath {
		return Resolved{}, fmt.Errorf("%w: %s has its skill at %s, the lock says %s", ErrLockedMismatch, l.Source, res.SkillPath, l.SkillPath)
	}
	if l.Commit != "" && !strings.EqualFold(res.Commit, l.Commit) {
		return Resolved{}, fmt.Errorf("%w: %s answered commit %s for %s", ErrLockedMismatch, l.Source, res.Commit, l.Commit)
	}
	return res, nil
}

// ResolveGlobal is ResolveLocked for an entry to install in the global store.
// It adds what ResolveLocked leaves out because a project needs neither: an
// entry with a ref is refused, since an install never writes one, and so is a
// reserved key. Both are checked before anything is staged.
func (r Resolver) ResolveGlobal(ctx context.Context, l Locked) (Resolved, error) {
	if l.Ref != "" {
		return Resolved{}, fmt.Errorf("%w: %s@%s", ErrPinnedRef, l.Source, l.Ref)
	}
	res, err := r.ResolveLocked(ctx, l)
	if err != nil {
		return Resolved{}, err
	}
	if err := checkManageable(res.Key); err != nil {
		return Resolved{}, err
	}
	return res, nil
}
