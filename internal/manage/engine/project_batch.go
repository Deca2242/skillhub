package engine

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// A project batch copies several skills into one project as a single
// operation (docs/design-v3.md 6.2b): the plan is bound to the project, to the
// revision of its skills-lock.json and to staged copies of what was reviewed;
// the steps are publishTree for each skill folder, link for each link, and one
// projectLockAdd for the lock, last, so the lock is written once and the
// mutex of the lock is held for one write at the end.
//
// It uses the machinery of every other plan: Begin, the snapshot, the record
// after each step, the verification, the journal line that commits and
// Recover, which rolls back whatever the journal does not say committed, in
// reverse, after a dry pass that stops on foreign state. Nothing here touches
// the global lock (a batch plan cannot hold a step that does).
//
// The project must be on the same file system as the engine's scratch folder
// (ports.ErrCrossDevice otherwise), as for every project operation of version
// 2. Only the two approved skill roots exist (ProjectRootAgents and
// ProjectRootClaude), so no link is made in the folder of another agent.

// ProjectBatch binds a plan to its startup project and to what it copies.
type ProjectBatch struct {
	ProjectDir string `json:"project_dir"`
	// LockRevision is the revision of the project's skills-lock.json when the
	// plan was built ("" when it did not exist); set by Build on a plan that
	// has a lock step, and checked again under the lock's mutex by Add.
	LockRevision string `json:"lock_revision,omitempty"`
	// Skills are the skills the plan copies or, for an undo, removes.
	Skills []BatchSkill `json:"skills"`
	// Kept are the skills an undo left alone, and why.
	Kept []BatchKept `json:"kept,omitempty"`
	// Notes say what the plan does not do, for the person who approves it.
	Notes []string `json:"notes,omitempty"`
}

// BatchSkill is one skill of a batch.
type BatchSkill struct {
	// Folder is the name of the skill's folder in the project.
	Folder string `json:"folder"`
	// Entry is its key in the project lock; empty when it has no entry.
	Entry string `json:"entry,omitempty"`
}

// BatchKept is a skill an undo did not touch.
type BatchKept struct {
	Folder string `json:"folder"`
	Reason string `json:"reason"`
}

func (b ProjectBatch) clone() ProjectBatch {
	b.Skills = slices.Clone(b.Skills)
	b.Kept = slices.Clone(b.Kept)
	b.Notes = slices.Clone(b.Notes)
	return b
}

func (b ProjectBatch) validate() error {
	if !validProjectDir(b.ProjectDir) {
		return fmt.Errorf("invalid project directory %q", b.ProjectDir)
	}
	for _, s := range b.Skills {
		if !validProjectSkillName(s.Folder) {
			return fmt.Errorf("invalid project skill name %q", s.Folder)
		}
	}
	for _, k := range b.Kept {
		if !validProjectSkillName(k.Folder) || k.Reason == "" {
			return fmt.Errorf("invalid kept skill %q", k.Folder)
		}
	}
	return nil
}

func isBatchStep(k StepKind) bool {
	return k == StepPublishTree || k == StepProjectLockAdd || k == StepProjectLockRemove
}

func batchStepAllowed(k StepKind) bool {
	switch k {
	case StepPublishTree, StepLink, StepUnlink, StepRemoveTree, StepRestoreTree, StepProjectLockAdd, StepProjectLockRemove:
		return true
	}
	return false
}

// HasProjectBatch reports whether p is a project batch.
func (p Plan) HasProjectBatch() bool { return p.Batch != nil }

// ValidateProjectBatch checks the grammar of a batch: only its own steps, every
// path inside the two approved roots of its project, no global lock and no
// state effect. A plan that is not a batch may not hold a batch-only step.
func (p Plan) ValidateProjectBatch() error {
	if p.Batch == nil {
		for _, s := range p.Steps {
			if isBatchStep(s.Kind) {
				return fmt.Errorf("%w: %s belongs to a project batch", ErrInvalidStep, s.Kind)
			}
		}
		return nil
	}
	if p.Project != nil {
		return fmt.Errorf("%w: a plan cannot be both a project skill and a project batch", ErrInvalidStep)
	}
	if err := p.Batch.validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidStep, err)
	}
	if p.TouchesLock || p.LockSHA != "" {
		return fmt.Errorf("%w: a project batch must not touch the global lock", ErrInvalidStep)
	}
	if !p.Effect.IsZero() {
		return fmt.Errorf("%w: a project batch must not mutate global state", ErrInvalidStep)
	}
	if len(p.Steps) < 1 {
		return fmt.Errorf("%w: a project batch needs at least 1 step", ErrInvalidStep)
	}
	for _, s := range p.Steps {
		if !batchStepAllowed(s.Kind) {
			return fmt.Errorf("%w: a project batch cannot hold a %s step", ErrInvalidStep, s.Kind)
		}
		if err := s.shape(); err != nil {
			return err
		}
		if err := s.semantics(); err != nil {
			return err
		}
		if s.Path != "" {
			if _, _, ok := parseProjectSlot(p.Batch.ProjectDir, s.Path); !ok {
				return fmt.Errorf("%w: %s path %q is outside the approved roots of the project", ErrInvalidStep, s.Kind, s.Path)
			}
		}
	}
	return nil
}

func parseBatchSlot(p Plan, path string) (dir string, root ProjectRoot, name string, ok bool) {
	if p.Batch == nil {
		return "", "", "", false
	}
	root, name, ok = parseProjectSlot(p.Batch.ProjectDir, path)
	return p.Batch.ProjectDir, root, name, ok
}

func (e *Engine) requireBatchGate(b ProjectBatch, op string) error {
	if e == nil || e.d.ProjectFS == nil {
		return fmt.Errorf("%w: %s for %s", ErrProjectScopeUnsupported, op, b.ProjectDir)
	}
	cur := ""
	if validProjectDir(e.d.ProjectDir) {
		cur = e.d.ProjectDir
	} else if e.d.ProjectDir != "" {
		if clean := filepath.Clean(e.d.ProjectDir); validProjectDir(clean) {
			cur = clean
		}
	}
	if cur != b.ProjectDir {
		return &WrongProjectError{OpProjectDir: b.ProjectDir, CurrentProjectDir: cur}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Observation

// batchPath observes a slot of the project: a link, a skill folder, nothing
// or something else. A slot that cannot be read is never "absent": the error
// matches ports.ErrScanIncomplete (docs/design-v3.md R6).
func (v *view) batchPath(p string) (Image, error) {
	root, name, ok := parseProjectSlot(v.batch.ProjectDir, p)
	if !ok {
		return Image{}, fmt.Errorf("%w: batch step targets %q, outside %q", ErrInvalidStep, p, v.batch.ProjectDir)
	}
	if v.e == nil || v.e.d.ProjectFS == nil {
		return Image{}, fmt.Errorf("%w: observe %s", ErrProjectScopeUnsupported, p)
	}
	fsys := v.e.d.ProjectFS
	unread := func(err error) error {
		return fmt.Errorf("%w: look at %s: %w", ports.ErrScanIncomplete, p, err)
	}
	exists, isLink, target, err := fsys.ObserveLink(v.batch.ProjectDir, string(root), name)
	if err != nil {
		return Image{}, unread(err)
	}
	if exists && isLink {
		return Image{Path: p, State: StateLink, Target: target}, nil
	}
	exists, foreign, tree, err := fsys.ObserveSkill(v.batch.ProjectDir, string(root), name)
	if err != nil {
		return Image{}, unread(err)
	}
	switch {
	case !exists:
		return Image{Path: p, State: StateAbsent}, nil
	case foreign:
		return Image{Path: p, State: StateOther}, nil
	}
	return Image{Path: p, State: StateTree, TreeSHA: tree.SHA}, nil
}

// loadProjectLock reads the project lock once for this view.
func (v *view) loadProjectLock() error {
	if v.plock != nil {
		return nil
	}
	if v.e.d.ProjectLock == nil {
		return fmt.Errorf("%w: the project skills lock", ErrProjectScopeUnsupported)
	}
	lock, err := v.e.d.ProjectLock.Read()
	if err != nil {
		return fmt.Errorf("read the project skills lock: %w", err)
	}
	if lock.Revision != "" && lock.Version != projectLockVersion {
		return fmt.Errorf("project skills lock version %d: %w", lock.Version, ports.ErrUnsupportedLockVersion)
	}
	v.plock = &lock
	return nil
}

// projectLockVersion is the only version of the project lock a batch writes.
const projectLockVersion = 2

func (v *view) projectLockEntry(name string) (Image, error) {
	if err := v.loadProjectLock(); err != nil {
		return Image{}, err
	}
	if v.plock.Revision == "" {
		return Image{Entry: name, ProjectLock: true, State: StateNoLock}, nil
	}
	for _, e := range v.plock.Entries {
		if e.Name == name {
			return Image{Entry: name, ProjectLock: true, State: StateEntry, Raw: e.Raw}, nil
		}
	}
	return Image{Entry: name, ProjectLock: true, State: StateAbsent, emptyLock: len(v.plock.Entries) == 0}, nil
}

// projectLockSemantics checks the images of a projectLockAdd or a
// projectLockRemove against its entries.
func (s Step) projectLockSemantics() error {
	if len(s.Pre) != len(s.Entries) || len(s.Post) != len(s.Entries) {
		return fmt.Errorf("%d images for %d entries", len(s.Pre), len(s.Entries))
	}
	for i, e := range s.Entries {
		pre, post := s.Pre[i], s.Post[i]
		if !pre.ProjectLock || !post.ProjectLock {
			return fmt.Errorf("the images of %s are not of the project lock", e.Name)
		}
		canon, err := canonicalEntry(e.Raw)
		if err != nil {
			return err
		}
		switch s.Kind {
		case StepProjectLockAdd:
			if hasRef(e.Raw) {
				return fmt.Errorf("%w: %s", ports.ErrRefNotAllowed, e.Name)
			}
			if err := entryPost(post, e.Raw); err != nil {
				return err
			}
			if (pre.State != StateAbsent && pre.State != StateNoLock) || pre.State != s.Pre[0].State {
				return fmt.Errorf("%s: %s does not add an entry", e.Name, pre.describe())
			}
		case StepProjectLockRemove:
			if pre.State != StateEntry || !bytes.Equal(pre.Raw, canon) {
				return fmt.Errorf("%s: %s is not the entry to remove", e.Name, pre.describe())
			}
			if (post.State != StateAbsent && post.State != StateNoLock) || post.State != s.Post[0].State {
				return fmt.Errorf("%s: %s does not take an entry out", e.Name, post.describe())
			}
			if post.State == StateNoLock && hasRef(e.Raw) {
				return errors.New("an entry with a ref cannot leave no lock behind")
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Check

// checkBatch is Check for a batch: its staged copies are the ones that were
// reviewed, the project is on the file system of the scratch folder, and the
// project lock is the revision the plan saw.
func (e *Engine) checkBatch(p Plan) error {
	dir := p.Batch.ProjectDir
	roots := map[ProjectRoot]bool{}
	hasLock := false
	for i, s := range p.Steps {
		switch s.Kind {
		case StepPublishTree:
			if !within(s.Src, e.d.Paths.StagingDir()) {
				return fmt.Errorf("%w: step %d publishes from %s, outside the staging directory", ErrInvalidStep, i, s.Src)
			}
			tree, err := e.hashTree(s.Src)
			if err != nil {
				return fmt.Errorf("step %d: %w", i, err)
			}
			if tree.SHA != s.Post[0].TreeSHA {
				return fmt.Errorf("%w: step %d: the staged copy %s is %s, the plan saw %s",
					ErrSnapshotMismatch, i, s.Src, tree.SHA, s.Post[0].TreeSHA)
			}
		case StepRestoreTree:
			if !within(s.Src, e.d.Paths.SnapshotsDir()) {
				return fmt.Errorf("%w: step %d restores from %s, outside the snapshots", ErrInvalidStep, i, s.Src)
			}
		case StepProjectLockAdd, StepProjectLockRemove:
			hasLock = true
		}
		if s.Kind == StepPublishTree || s.Kind == StepRemoveTree || s.Kind == StepRestoreTree {
			root, _, ok := parseProjectSlot(dir, s.Path)
			if !ok {
				return fmt.Errorf("%w: step %d: %s", ErrInvalidStep, i, s.Path)
			}
			if roots[root] {
				continue
			}
			roots[root] = true
			same, err := e.d.ProjectFS.SameDevice(dir, string(root), filepath.Dir(e.d.Paths.ParkedDir()))
			if errors.Is(err, fs.ErrPermission) {
				return fmt.Errorf("%w: check device for %s: %w", ports.ErrScanIncomplete, s.Path, err)
			}
			if err != nil {
				return fmt.Errorf("check device for %s: %w", s.Path, err)
			}
			if !same {
				return fmt.Errorf("copy %s to %s: %w", s.Path, e.trashRoot(), ports.ErrCrossDevice)
			}
		}
	}
	if hasLock {
		v := e.newPlanViewOf(p)
		if err := v.loadProjectLock(); err != nil {
			return err
		}
		if v.plock.Revision != p.Batch.LockRevision {
			return fmt.Errorf("%w: the project skills lock is %q, the plan saw %q", ErrPlanChanged, v.plock.Revision, p.Batch.LockRevision)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Running and rolling back

func slotScope(p Plan, path string) (ProjectScope, error) {
	dir, root, name, ok := parseBatchSlot(p, path)
	if !ok {
		return ProjectScope{}, fmt.Errorf("%w: %q is outside the approved roots of the project", ErrInvalidStep, path)
	}
	return ProjectScope{ProjectDir: dir, Root: root, SkillName: name}, nil
}

func (e *Engine) projectLockOf() (ProjectLock, error) {
	if e.d.ProjectLock == nil {
		return nil, fmt.Errorf("%w: the project skills lock", ErrProjectScopeUnsupported)
	}
	return e.d.ProjectLock, nil
}

// doBatch runs step i of a batch.
func (e *Engine) doBatch(rec Record, i int) error {
	p, s := rec.Plan, rec.Plan.Steps[i]
	switch s.Kind {
	case StepLink, StepUnlink:
		sc, err := slotScope(p, s.Path)
		if err != nil {
			return err
		}
		if s.Kind == StepLink {
			return e.d.ProjectFS.CreateLink(sc.ProjectDir, string(sc.Root), sc.SkillName, s.Target)
		}
		return e.d.ProjectFS.RemoveLink(sc.ProjectDir, string(sc.Root), sc.SkillName, s.Target)
	case StepRemoveTree:
		sc, err := slotScope(p, s.Path)
		if err != nil {
			return err
		}
		return e.removeProjectTree(sc, e.trash(rec, i))
	case StepRestoreTree, StepPublishTree:
		sc, err := slotScope(p, s.Path)
		if err != nil {
			return err
		}
		from := e.d.Paths.SnapshotsDir()
		if s.Kind == StepPublishTree {
			from = e.d.Paths.StagingDir()
		}
		if !within(s.Src, from) {
			return fmt.Errorf("%w: %s from %s, outside %s", ErrInvalidStep, s.Kind, s.Src, from)
		}
		return e.restoreProjectTree(s.Src, sc, s.Post[0].TreeSHA, e.staging(rec, i))
	case StepProjectLockAdd:
		lock, err := e.projectLockOf()
		if err != nil {
			return err
		}
		return lock.Add(p.Batch.LockRevision, s.Entries)
	case StepProjectLockRemove:
		lock, err := e.projectLockOf()
		if err != nil {
			return err
		}
		if err := lock.Remove(s.Entries); err != nil {
			return err
		}
		if s.Post[0].State == StateNoLock {
			return lock.DropEmpty()
		}
		return nil
	}
	return fmt.Errorf("%w: project batch step %q", ErrInvalidStep, s.Kind)
}

// undoBatchStep brings the objects of step i of a batch back to its preimage.
func (e *Engine) undoBatchStep(rec Record, snap Snapshot, i int, prog Progress) error {
	p, s := rec.Plan, rec.Plan.Steps[i]
	switch s.Kind {
	case StepLink, StepUnlink:
		sc, err := slotScope(p, s.Path)
		if err != nil {
			return err
		}
		if s.Kind == StepLink {
			return e.d.ProjectFS.RemoveLink(sc.ProjectDir, string(sc.Root), sc.SkillName, s.Target)
		}
		return e.d.ProjectFS.CreateLink(sc.ProjectDir, string(sc.Root), sc.SkillName, s.Target)
	case StepRemoveTree:
		sc, err := slotScope(p, s.Path)
		if err != nil {
			return err
		}
		t, ok := snap.treeCopy(s.Path)
		if !ok {
			return fmt.Errorf("%w: no copy of %s", ErrSnapshotNotFound, s.Path)
		}
		copyDir := filepath.Join(e.SnapshotDir(snap.SnapshotID), filepath.FromSlash(t.Copy))
		return e.restoreProjectTree(copyDir, sc, t.TreeSHA, e.staging(rec, i))
	case StepRestoreTree, StepPublishTree:
		sc, err := slotScope(p, s.Path)
		if err != nil {
			return err
		}
		return e.removeProjectTree(sc, e.trash(rec, i))
	case StepProjectLockAdd:
		lock, err := e.projectLockOf()
		if err != nil {
			return err
		}
		if prog == Done {
			out := make([]domain.RawEntry, len(s.Entries))
			for k, en := range s.Entries {
				out[k] = domain.RawEntry{Name: en.Name, Raw: s.Post[k].Raw}
			}
			if err := lock.Remove(out); err != nil {
				return err
			}
		}
		if s.Pre[0].State == StateNoLock {
			// A lock somebody else filled meanwhile is not ours to delete; the
			// check after this undo reports it as foreign state.
			if err := lock.DropEmpty(); err != nil && !errors.Is(err, ports.ErrLockChanged) {
				return err
			}
		}
		return nil
	case StepProjectLockRemove:
		lock, err := e.projectLockOf()
		if err != nil {
			return err
		}
		cur, err := lock.Read()
		if err != nil {
			return err
		}
		out := make([]domain.RawEntry, len(s.Entries))
		for k, en := range s.Entries {
			out[k] = domain.RawEntry{Name: en.Name, Raw: s.Pre[k].Raw}
		}
		return lock.Add(cur.Revision, out)
	}
	return fmt.Errorf("%w: project batch step %q", ErrInvalidStep, s.Kind)
}

// ---------------------------------------------------------------------------
// Building

func (b *Builder) validateBatchStep(s Step) error {
	if !batchStepAllowed(s.Kind) {
		return fmt.Errorf("%w: a project batch cannot hold a %s step", ErrInvalidStep, s.Kind)
	}
	if s.Path != "" {
		if _, _, ok := parseProjectSlot(b.meta.Batch.ProjectDir, s.Path); !ok {
			return fmt.Errorf("%w: %s path %q is outside the approved roots of the project", ErrInvalidStep, s.Kind, s.Path)
		}
	}
	return nil
}

// batchWithLockRevision is the batch of the plan being built, with the
// revision of the project lock its lock step was built on.
func (b *Builder) batchWithLockRevision() (ProjectBatch, error) {
	cp := b.meta.Batch.clone()
	for _, s := range b.steps {
		if s.Kind == StepProjectLockAdd || s.Kind == StepProjectLockRemove {
			if err := b.view.loadProjectLock(); err != nil {
				return ProjectBatch{}, err
			}
			cp.LockRevision = b.view.plock.Revision
			break
		}
	}
	return cp, nil
}

// PublishTree publishes the staged copy srcDir, which must hash to treeSHA and
// lie in the staging directory, at path, a slot of the batch's project that
// must not exist.
func (b *Builder) PublishTree(path, srcDir, treeSHA string) error {
	s := Step{Kind: StepPublishTree, Path: path, Src: srcDir,
		Pre:  []Image{{Path: path}},
		Post: []Image{{Path: path, State: StateTree, TreeSHA: treeSHA}}}
	return b.add(s, func(cur []Image) error {
		if cur[0].State != StateAbsent {
			return preconditionf("%s is %s, not absent", path, cur[0].describe())
		}
		if !within(srcDir, b.e.d.Paths.StagingDir()) {
			return fmt.Errorf("%w: %s is outside the staging directory", ErrInvalidStep, srcDir)
		}
		tree, err := b.e.hashTree(srcDir)
		if err != nil {
			return err
		}
		if tree.SHA != treeSHA {
			return fmt.Errorf("%w: %s is %s, want %s", ErrSnapshotMismatch, srcDir, tree.SHA, treeSHA)
		}
		return nil
	})
}

func (b *Builder) lockStep(kind StepKind, entries []domain.RawEntry, build func(i int, canon []byte) (Image, Image)) (Step, error) {
	s := Step{Kind: kind, Entries: make([]domain.RawEntry, len(entries))}
	for i, en := range entries {
		canon, err := canonicalEntry(en.Raw)
		if err != nil {
			return Step{}, err
		}
		s.Entries[i] = domain.RawEntry{Name: en.Name, Raw: slices.Clone(en.Raw)}
		pre, post := build(i, canon)
		pre.Entry, post.Entry, pre.ProjectLock, post.ProjectLock = en.Name, en.Name, true, true
		s.Pre, s.Post = append(s.Pre, pre), append(s.Post, post)
	}
	return s, nil
}

func (b *Builder) failLock(kind StepKind, err error) error {
	if b.err == nil {
		b.err = fmt.Errorf("plan step %d (%s): %w", len(b.steps), kind, err)
	}
	return b.err
}

// ProjectLockAdd adds entries to the project's skills-lock.json, all or none.
// None may exist or carry a ref.
func (b *Builder) ProjectLockAdd(entries []domain.RawEntry) error {
	if b.err != nil {
		return b.err
	}
	s, err := b.lockStep(StepProjectLockAdd, entries, func(_ int, canon []byte) (Image, Image) {
		return Image{}, Image{State: StateEntry, Raw: canon}
	})
	if err != nil {
		return b.failLock(StepProjectLockAdd, err)
	}
	return b.add(s, func(cur []Image) error {
		for i, c := range cur {
			if hasRef(entries[i].Raw) {
				return fmt.Errorf("%w: %s", ports.ErrRefNotAllowed, entries[i].Name)
			}
			if c.State != StateAbsent && c.State != StateNoLock {
				return preconditionf("%s is already in the project lock", entries[i].Name)
			}
			if c.State != cur[0].State {
				return fmt.Errorf("%w: the project lock changed while the plan was built", ErrPlanChanged)
			}
		}
		return nil
	})
}

// ProjectLockRemove takes entries out of the project's skills-lock.json; each
// must be exactly its bytes. leaveNoLock says the lock did not exist before
// the operation this undoes, so it is deleted when it is left empty.
func (b *Builder) ProjectLockRemove(entries []domain.RawEntry, leaveNoLock bool) error {
	if b.err != nil {
		return b.err
	}
	post := StateAbsent
	if leaveNoLock {
		post = StateNoLock
	}
	s, err := b.lockStep(StepProjectLockRemove, entries, func(_ int, canon []byte) (Image, Image) {
		return Image{State: StateEntry, Raw: canon}, Image{State: post}
	})
	if err != nil {
		return b.failLock(StepProjectLockRemove, err)
	}
	return b.add(s, func(cur []Image) error {
		for i, c := range cur {
			if c.State != StateEntry || !bytes.Equal(c.Raw, s.Pre[i].Raw) {
				return preconditionf("%s is %s in the project lock, not the entry to remove", entries[i].Name, c.describe())
			}
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// Undo

// undoBatchPlan builds the plan that undoes the batch of snapshot id: it
// removes what the batch copied that is still exactly as it left it, and
// keeps, names and does not touch the rest (docs/design-v3.md 6.3). A skill
// whose folder or links changed since is kept whole; a lock entry that changed
// stays, with a note. Nothing left to remove is ErrNothingToUndo.
func (e *Engine) undoBatchPlan(id string, snap Snapshot) (Plan, error) {
	orig := snap.Plan
	v := e.newPlanViewOf(orig)

	type group struct {
		folder  string
		publish Step
		links   []Step
	}
	var groups []*group
	byFolder := map[string]*group{}
	var added []domain.RawEntry
	var addStep Step
	for _, s := range orig.Steps {
		switch s.Kind {
		case StepPublishTree:
			g := &group{folder: filepath.Base(s.Path), publish: s}
			groups = append(groups, g)
			byFolder[g.folder] = g
		case StepProjectLockAdd:
			addStep = s
			added = s.Entries
		}
	}
	for _, s := range orig.Steps {
		if s.Kind == StepLink {
			if g := byFolder[filepath.Base(s.Path)]; g != nil {
				g.links = append(g.links, s)
			}
		}
	}
	entryOf := map[string]string{}
	for _, sk := range orig.Batch.Skills {
		entryOf[sk.Folder] = sk.Entry
	}

	var keep []BatchKept
	var remove []*group
	for _, g := range groups {
		why := ""
		img, err := v.path(g.publish.Path)
		if err != nil {
			return Plan{}, err
		}
		switch {
		case img.State == StateAbsent:
			why = "missing"
		case img.State != StateTree || img.TreeSHA != g.publish.Post[0].TreeSHA:
			why = "modified"
		}
		for _, l := range g.links {
			li, err := v.path(l.Path)
			if err != nil {
				return Plan{}, err
			}
			if li.State != StateAbsent && (li.State != StateLink || li.Target != l.Target) && why == "" {
				why = "link changed"
			}
		}
		if why != "" {
			keep = append(keep, BatchKept{Folder: g.folder, Reason: why})
			continue
		}
		remove = append(remove, g)
	}
	if len(remove) == 0 {
		var parts []string
		for _, k := range keep {
			parts = append(parts, k.Folder+" ("+k.Reason+")")
		}
		return Plan{}, fmt.Errorf("%s: %w: kept %s", id, ErrNothingToUndo, strings.Join(parts, ", "))
	}

	var notes []string
	var drop []domain.RawEntry
	for i, en := range added {
		folder := ""
		for _, g := range remove {
			if entryOf[g.folder] == en.Name {
				folder = g.folder
			}
		}
		if folder == "" {
			continue
		}
		img, err := v.projectLockEntry(en.Name)
		if err != nil {
			return Plan{}, err
		}
		switch {
		case img.State == StateEntry && bytes.Equal(img.Raw, addStep.Post[i].Raw):
			drop = append(drop, domain.RawEntry{Name: en.Name, Raw: addStep.Post[i].Raw})
		case img.State == StateEntry:
			notes = append(notes, "the lock entry of "+en.Name+" changed since the copy; it stays as it is")
		}
	}

	meta := Meta{Action: "undo", Targets: orig.Targets, Batch: &ProjectBatch{ProjectDir: orig.Batch.ProjectDir, Kept: keep, Notes: notes}}
	for _, g := range remove {
		meta.Batch.Skills = append(meta.Batch.Skills, BatchSkill{Folder: g.folder, Entry: entryOf[g.folder]})
	}
	b := e.NewBuilder(meta)
	b.undoes = id
	if len(drop) > 0 {
		if err := v.loadProjectLock(); err != nil {
			return Plan{}, err
		}
		onlyOurs := len(addStep.Pre) > 0 && addStep.Pre[0].State == StateNoLock && len(v.plock.Entries) == len(drop)
		if err := b.ProjectLockRemove(drop, onlyOurs); err != nil {
			return Plan{}, err
		}
	}
	for _, g := range remove {
		for _, l := range g.links {
			if li, err := v.path(l.Path); err == nil && li.State == StateLink {
				if err := b.Unlink(l.Path, l.Target); err != nil {
					return Plan{}, err
				}
			}
		}
		if err := b.RemoveTree(g.publish.Path); err != nil {
			return Plan{}, err
		}
	}
	return b.Build()
}
