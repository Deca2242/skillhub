package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/orderedjson"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/staging"
)

// Installing the skills of another machine's global lock (docs/design-v4.md
// section 3): read and classify it, prepare the chosen rows, plan them all as
// one operation. The plan is applied, recovered and undone like any Proposal.

// MaxLockBatch is the most rows one batch prepares.
const MaxLockBatch = install.MaxBatch

// LockRow is one classified entry of the other lock.
type LockRow = install.ForeignRow

// LockStatus and LockReason classify a LockRow.
type (
	LockStatus = install.ForeignStatus
	LockReason = install.ForeignReason
)

// The statuses of a LockRow.
const (
	LockInstallable      = install.ForeignInstallable
	LockWeb              = install.ForeignWeb
	LockAlreadyInstalled = install.ForeignAlreadyInstalled
	LockConflict         = install.ForeignConflict
	LockDisabled         = install.ForeignDisabled
	LockMissingFolder    = install.ForeignMissingFolder
	LockPinnedRef        = install.ForeignPinnedRef
	LockUnsupported      = install.ForeignUnsupported
)

// The refusals of reading the other lock.
var (
	ErrForeignLockNotRegular     = ports.ErrForeignLockNotRegular
	ErrForeignLockTooLarge       = ports.ErrForeignLockTooLarge
	ErrForeignLockVersion        = ports.ErrForeignLockVersion
	ErrForeignLockTooManyEntries = ports.ErrForeignLockTooManyEntries
	ErrForeignLockDuplicateKey   = ports.ErrForeignLockDuplicateKey
	ErrForeignLockMalformed      = ports.ErrForeignLockMalformed
)

// The refusals of a lock install.
var (
	// ErrLockRowNotFound reports a chosen key the other lock does not have.
	ErrLockRowNotFound = errors.New("the other lock has no skill with that key")
	// ErrLockRowNotInstallable is the error every *LockSelectionError matches.
	ErrLockRowNotInstallable = errors.New("the skill of the other lock cannot be installed")
	// ErrLockBatchTooLarge reports more than MaxLockBatch chosen rows.
	ErrLockBatchTooLarge = install.ErrBatchTooLarge
	// ErrNoRecordedCommit reports a row asked at its recorded version that
	// records no commit.
	ErrNoRecordedCommit = errors.New("the other lock records no commit for the skill")
	// ErrLockNothingPrepared reports a plan of a batch with no prepared skill.
	ErrLockNothingPrepared = errors.New("no skill of the batch could be prepared")
	// ErrLockBatchStale reports a batch whose staged copies were replaced by a
	// later preparation or install; it also matches ErrStagingChanged.
	ErrLockBatchStale = errors.New("a later preparation replaced the staged copies of the batch")
	// ErrSkillTooLarge reports a row whose skill exceeds the download limits.
	ErrSkillTooLarge = errors.New("the skill exceeds the download limits")
	// ErrSkillUnsupportedFiles reports a row whose skill holds a symlink, a
	// submodule or a name skillhub will not write.
	ErrSkillUnsupportedFiles = errors.New("the skill holds files skillhub will not write")
)

// LockSelectionError is a chosen row that is not installable.
type LockSelectionError struct{ Row LockRow }

func (e *LockSelectionError) Error() string {
	return ErrLockRowNotInstallable.Error() + ": " + e.Row.Key + " (" + string(e.Row.Status) + ")"
}

// Is makes every LockSelectionError match ErrLockRowNotInstallable.
func (e *LockSelectionError) Is(target error) bool { return target == ErrLockRowNotInstallable }

// LockReading is the other lock, classified against this machine.
type LockReading struct {
	Path string
	// Rows are in the lock's order.
	Rows []LockRow
}

// LockSelection chooses the rows to prepare.
type LockSelection struct {
	Path string
	Keys []string
	// Recorded asks for the commit the other lock records instead of the
	// current version.
	Recorded bool
}

// LockMatch compares a prepared skill with what the other lock records.
type LockMatch string

const (
	LockSame    LockMatch = "same"
	LockChanged LockMatch = "changed"
	LockUnknown LockMatch = "unknown"
)

// LockPrepared is a chosen row ready to plan, reviewed as any revision.
type LockPrepared struct {
	Row      LockRow
	Revision Revision
	Match    LockMatch
}

// LockFailure is a chosen row left out; Err is a *RefusalError when known.
type LockFailure struct {
	Key string
	Err error
}

// LockBatch is what PrepareLockInstall staged. Prepared and Failed are sorted
// by key.
type LockBatch struct {
	Path     string
	Recorded bool
	Token    string
	// At is the time the new lock entries record.
	At       time.Time
	Prepared []LockPrepared
	Failed   []LockFailure
}

// ReadLockInstall reads and classifies the other lock at path, which may
// start with "~/" or be relative to Deps.ProjectDir. It only reads.
func (a *App) ReadLockInstall(ctx context.Context, path string) (LockReading, error) {
	reading, _, err := a.readOtherLock(ctx, path)
	return reading, err
}

// readOtherLock is ReadLockInstall, with the other lock's entries to compare
// with: nothing of them is ever written.
func (a *App) readOtherLock(ctx context.Context, path string) (LockReading, map[string]domain.LockEntry, error) {
	fail := func(err error) (LockReading, map[string]domain.LockEntry, error) {
		return LockReading{}, nil, err
	}
	if a.d.ReadForeignLock == nil {
		return fail(fmt.Errorf("%w: ReadForeignLock", ErrMissingDependency))
	}
	m, err := a.v2(ctx)
	if err != nil {
		return fail(err)
	}
	file := path
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if file, err = a.d.Paths.Join(filepath.FromSlash(rest)); err != nil {
			return fail(fmt.Errorf("expand %s: %w", path, err))
		}
	} else if !filepath.IsAbs(path) && a.d.ProjectDir != "" {
		file = filepath.Join(a.d.ProjectDir, path)
	}
	other, err := a.d.ReadForeignLock(file)
	if err != nil {
		return fail(foreignRefusal(err))
	}
	g, err := m.observe()
	if err != nil {
		return fail(refusal(err))
	}
	mine, err := a.d.ManagedLock.Read()
	if err != nil {
		return fail(refusal(fmt.Errorf("read the skills lock: %w", err)))
	}
	st, err := a.d.State.Load()
	if err != nil {
		return fail(fmt.Errorf("load state: %w", err))
	}
	var parked []domain.ParkedSkill
	for _, key := range slices.Sorted(maps.Keys(st.Parked)) {
		parked = append(parked, st.Parked[key])
	}
	entries := make(map[string]domain.LockEntry, len(other.Entries))
	for _, e := range other.Entries {
		entries[e.Name] = e
	}
	return LockReading{Path: path, Rows: install.ClassifyForeign(other, g, mine, parked)}, entries, nil
}

// foreignRefusal types the errors of reading the other lock; a file that is
// not there stays what it is.
func foreignRefusal(err error) error {
	for _, kind := range []error{
		ErrForeignLockNotRegular, ErrForeignLockTooLarge, ErrForeignLockVersion,
		ErrForeignLockTooManyEntries, ErrForeignLockDuplicateKey, ErrForeignLockMalformed,
	} {
		if errors.Is(err, kind) {
			return &RefusalError{Kind: kind, Err: err}
		}
	}
	return fmt.Errorf("read the other lock: %w", err)
}

// PrepareLockInstall downloads, stages and reviews the chosen rows of the
// other lock. A row that fails is left out with its reason. Asking for a row
// that is not installable, for none or for more than MaxLockBatch is refused
// before anything is written. It empties the install staging once, at the
// start, so the batch replaces whatever an earlier preparation left, and a
// canceled context leaves nothing staged.
func (a *App) PrepareLockInstall(ctx context.Context, sel LockSelection) (LockBatch, error) {
	if err := a.CheckPending(); err != nil {
		return LockBatch{}, err
	}
	keys := slices.Clone(sel.Keys)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	switch {
	case len(keys) == 0:
		return LockBatch{}, fmt.Errorf("%w: no skill of the lock was chosen", ErrInvalidRequest)
	case len(keys) > MaxLockBatch:
		return LockBatch{}, &RefusalError{Kind: ErrLockBatchTooLarge,
			Err: fmt.Errorf("%w: %d > %d", ErrLockBatchTooLarge, len(keys), MaxLockBatch)}
	}
	if err := install.CheckStagingLinks(a.d.Paths, a.d.Files); err != nil {
		return LockBatch{}, refusal(err)
	}
	reading, other, err := a.readOtherLock(ctx, sel.Path)
	if err != nil {
		return LockBatch{}, err
	}
	rows := make([]LockRow, 0, len(keys))
	for _, key := range keys {
		i := slices.IndexFunc(reading.Rows, func(r LockRow) bool { return r.Key == key })
		if i < 0 {
			return LockBatch{}, &RefusalError{Kind: ErrLockRowNotFound, Err: fmt.Errorf("%w: %q", ErrLockRowNotFound, key)}
		}
		if !reading.Rows[i].Installable() {
			return LockBatch{}, &RefusalError{Kind: ErrLockRowNotInstallable, Err: &LockSelectionError{Row: reading.Rows[i]}}
		}
		rows = append(rows, reading.Rows[i])
	}
	batch := LockBatch{Path: sel.Path, Recorded: sel.Recorded, At: a.d.Clock.Now().UTC().Truncate(time.Millisecond)}
	if batch.Token, err = a.startBatchStaging(); err != nil {
		return LockBatch{}, err
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		// The staging may be another process's by now.
		if err := a.CheckPending(); err != nil {
			return LockBatch{}, err
		}
		if !a.batchStaged(batch.Token) {
			return LockBatch{}, staleBatch()
		}
		rev, err := a.prepareRow(ctx, row, sel.Recorded)
		switch {
		case ctx.Err() != nil:
			// The error is the cancellation's; a copy just staged goes too.
			if err == nil {
				batch.Prepared = append(batch.Prepared, LockPrepared{Row: row, Revision: rev})
			}
		case err != nil:
			batch.Failed = append(batch.Failed, LockFailure{Key: row.Key, Err: err})
		default:
			batch.Prepared = append(batch.Prepared, LockPrepared{Row: row, Revision: rev, Match: lockMatch(other[row.Key], rev)})
		}
	}
	if err := ctx.Err(); err != nil {
		return LockBatch{}, errors.Join(err, a.DiscardLockBatch(batch))
	}
	if !a.batchStaged(batch.Token) {
		return LockBatch{}, staleBatch()
	}
	if len(batch.Prepared) == 0 {
		if err := a.DiscardLockBatch(batch); err != nil {
			return LockBatch{}, err
		}
	}
	return batch, nil
}

// prepareRow resolves and prepares one installable row, as an install does,
// without emptying the staging.
func (a *App) prepareRow(ctx context.Context, row LockRow, recorded bool) (Revision, error) {
	noCommit := func() (Revision, error) {
		return Revision{}, &RefusalError{Kind: ErrNoRecordedCommit, Err: fmt.Errorf("%w: %s", ErrNoRecordedCommit, row.Key)}
	}
	var res install.Resolved
	var input string
	if row.OriginKind == install.ForeignOriginWeb {
		if recorded {
			return noCommit()
		}
		if a.d.Web == nil {
			return Revision{}, missingWeb()
		}
		input = row.Site + "@" + row.Key
		src, err := install.Parse(input)
		if err != nil {
			return Revision{}, refusal(err)
		}
		if res, err = a.resolveWeb(ctx, src); err != nil {
			return Revision{}, err
		}
	} else {
		l := install.Locked{Key: row.Key, Source: row.Source, SourceType: "github", SkillPath: row.SkillPath, Ref: row.Ref}
		if recorded {
			if l.Commit = row.Commit; l.Commit == "" {
				return noCommit()
			}
		}
		input = row.Source
		if dir := path.Dir(row.SkillPath); dir != "." {
			input += "/" + dir
		}
		var err error
		if res, err = (install.Resolver{GitHub: a.d.GitHub}).ResolveGlobal(ctx, l); err != nil {
			return Revision{}, rowRefusal(err, ErrGitHubUnavailable)
		}
	}
	if res.Key != row.Key || res.Name != res.Key {
		return Revision{}, &RefusalError{Kind: ErrNameMismatch,
			Err: fmt.Errorf("%w: the lock says %q, the source names it %q", install.ErrNameMismatch, row.Key, res.Name)}
	}
	rev, err := a.prepareRevision(ctx, input, res)
	if err != nil {
		unavailable := ErrGitHubUnavailable
		if res.Site != "" {
			unavailable = ErrSiteUnavailable
		}
		return Revision{}, rowRefusal(err, unavailable)
	}
	return rev, nil
}

// rowRefusal types the failure of one row: a known refusal, the staging
// refusals, a local file error left as it is, and anything else the origin
// that could not be read.
func rowRefusal(err, unavailable error) error {
	if r := refusal(err); isRefusal(r) {
		return r
	}
	switch {
	case errors.Is(err, staging.ErrLimitsExceeded):
		return &RefusalError{Kind: ErrSkillTooLarge, Err: err}
	case errors.Is(err, staging.ErrUnsupportedEntry):
		return &RefusalError{Kind: ErrSkillUnsupportedFiles, Err: err}
	}
	if _, local := errors.AsType[*fs.PathError](err); local {
		return err
	}
	return &RefusalError{Kind: unavailable, Err: err}
}

// lockMatch compares rev with what the other lock records: the folder's tree
// for GitHub, the digest for a website.
func lockMatch(entry domain.LockEntry, rev Revision) LockMatch {
	recorded, got := entry.SkillFolderHash, rev.TreeSHA
	if rev.Site != "" {
		recorded, got = "", rev.Prepared.Resolved.Digest
		if v, err := orderedjson.ParseValue(entry.Raw); err == nil {
			if d, ok := v.Get("wellKnownDigest"); ok {
				recorded, _ = d.Text() // not a text is unknown
			}
		}
	}
	switch {
	case recorded == "" || got == "":
		return LockUnknown
	case recorded == got:
		return LockSame
	}
	return LockChanged
}

// PlanLockInstall plans installing every prepared skill of batch in targets
// as one operation. The same prepared skills give the same plan, in whatever
// order. ApplyPlan runs it, and recover and undo treat it as an install.
func (a *App) PlanLockInstall(ctx context.Context, batch LockBatch, targets []string) (Proposal, error) {
	if len(batch.Prepared) == 0 {
		return Proposal{}, &RefusalError{Kind: ErrLockNothingPrepared, Err: ErrLockNothingPrepared}
	}
	revs := make([]Revision, 0, len(batch.Prepared))
	for _, p := range batch.Prepared {
		revs = append(revs, p.Revision)
	}
	slices.SortFunc(revs, func(a, b Revision) int { return strings.Compare(a.Key, b.Key) })
	return a.Plan(ctx, Request{Action: ActionInstallBatch, Lock: &LockInstallRequest{
		Token: batch.Token, Revisions: revs, Targets: slices.Clone(targets), At: batch.At,
	}})
}

// planLockInstall is the planner of ActionInstallBatch.
func (m *manager) planLockInstall(req Request) (Proposal, error) {
	if req.Lock == nil {
		return Proposal{}, fmt.Errorf("%w: an %s needs its revisions", ErrInvalidRequest, req.Action)
	}
	if !m.a.batchStaged(req.Lock.Token) {
		return Proposal{}, staleBatch()
	}
	reviews := make([]install.Review, 0, len(req.Lock.Revisions))
	for _, r := range req.Lock.Revisions {
		reviews = append(reviews, r.Prepared)
	}
	bp, err := m.installPlanner(req.Lock.At).Batch(reviews, req.Lock.Targets)
	if err != nil {
		return Proposal{}, err
	}
	preview := &LockInstallPreview{}
	for _, pv := range bp.Previews {
		i := slices.IndexFunc(req.Lock.Revisions, func(r Revision) bool { return r.Prepared.Resolved.Key == pv.Key })
		preview.Skills = append(preview.Skills, *installView(pv, req.Lock.Revisions[i]))
	}
	return Proposal{PlanID: bp.Plan.ID, plan: bp.Plan, Batch: preview}, nil
}

// The token of a preparation is a file in the install staging. Whatever
// empties the staging later, another batch or a single install, removes it,
// so an older batch is refused even when the newer one staged the same trees.

const batchMarker = ".batch-"

// batchMarkerFile is the marker of token, or "" when token is not one.
func (a *App) batchMarkerFile(token string) string {
	if b, err := hex.DecodeString(token); err != nil || len(b) != 16 {
		return ""
	}
	return filepath.Join(a.d.Paths.InstallStagingDir(), batchMarker+token)
}

// startBatchStaging empties the orphan staging and marks it as a new batch's.
func (a *App) startBatchStaging() (string, error) {
	if _, err := a.clearOrphanStaging(); err != nil {
		return "", err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("name the batch: %w", err)
	}
	token := hex.EncodeToString(raw)
	mu := a.stagingMu()
	mu.Lock()
	defer mu.Unlock()
	if err := a.d.Files.MkdirAll(a.d.Paths.InstallStagingDir(), 0o755); err != nil {
		return "", stagingFailed("create the install staging: %w", err)
	}
	if err := a.d.Files.WriteFileAtomic(a.batchMarkerFile(token), nil, 0o644); err != nil {
		return "", stagingFailed("mark the batch: %w", err)
	}
	return token, nil
}

func (a *App) batchStaged(token string) bool {
	file := a.batchMarkerFile(token)
	if file == "" {
		return false
	}
	ok, err := a.d.Files.Exists(file)
	return err == nil && ok
}

// staleBatch matches ErrStagingChanged, which the entry points already
// explain, and ErrLockBatchStale.
func staleBatch() error {
	return &RefusalError{Kind: ErrStagingChanged, Err: ErrLockBatchStale}
}

// DiscardLockBatch removes what batch staged. A batch already replaced by a
// later preparation or install is left alone, as is everything while an
// operation is pending.
func (a *App) DiscardLockBatch(batch LockBatch) error {
	mu := a.stagingMu()
	mu.Lock()
	defer mu.Unlock()
	if busy, err := a.ManagedPending(); err != nil || busy {
		return err
	}
	if !a.batchStaged(batch.Token) {
		return nil
	}
	for _, p := range batch.Prepared {
		staged := filepath.Clean(p.Revision.Prepared.StagedPath)
		if filepath.Dir(staged) != a.d.Paths.InstallStagingDir() {
			return fmt.Errorf("%w: %q is not an entry of the install staging", ErrInvalidRequest, staged)
		}
		if err := a.removeStaged(staged); err != nil {
			return err
		}
	}
	if err := a.removeStaged(a.batchMarkerFile(batch.Token)); err != nil {
		return err
	}
	return a.tidyStaging()
}
