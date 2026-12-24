package updates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

// sourceTypeWellKnown is the sourceType of a lock entry whose skill comes
// from a website's /.well-known/agent-skills/ index.
const sourceTypeWellKnown = "well-known"

// CheckOutcome is what a check found for one target.
type CheckOutcome string

const (
	// CheckUpToDate: upstream matches the lock entry.
	CheckUpToDate CheckOutcome = "up_to_date"
	// CheckUpdateAvailable: a pending candidate waits for the user.
	CheckUpdateAvailable CheckOutcome = "update_available"
	// CheckBlocked: upstream changed but the candidate cannot be applied; see
	// the candidate's block reason.
	CheckBlocked CheckOutcome = "blocked"
	// CheckSkipped: the user skipped exactly this upstream version.
	CheckSkipped CheckOutcome = "skipped"
	// CheckFailed: the target could not be checked; see Err.
	CheckFailed CheckOutcome = "failed"
	// CheckNotChecked: the target is not checked: its folder is missing,
	// disabled, a link outside the store or a git clone the lock names, its
	// source is neither GitHub nor a website, its website entry cannot be
	// compared (ErrNoWebDigest, ErrNoWebSite) or Deps.Web is nil, it is a
	// clone whose HEAD is not on a branch that tracks origin, or it has an
	// interrupted operation.
	CheckNotChecked CheckOutcome = "not_checked"
)

// TargetCheck is the result of checking one lock entry or one clone.
type TargetCheck struct {
	Target  string
	Outcome CheckOutcome
	// CandidateID is the candidate of CheckUpdateAvailable and CheckBlocked.
	CandidateID string
	// RemovedUpstream is true for CheckUpToDate when the skill's folder no
	// longer exists upstream: nothing to update, and not a failure.
	RemovedUpstream bool
	// WebSource is true for CheckNotChecked when the entry's source is a
	// website (sourceType well-known, L84) that could not be compared, which
	// is no failure.
	WebSource bool
	Err       error
}

// CheckReport is the result of a check.
type CheckReport struct {
	// Targets has one result per lock entry, in the lock's order, then one
	// per git clone, in the order Deps.Clones lists them.
	Targets []TargetCheck
	// NewCandidates are the ids of the candidates this check created.
	NewCandidates []string
	// Unread are the directories or entries that could not be read while
	// looking for git clones. They do not fail the check; the rest is checked
	// as usual (docs/design-v3.md, rule R6).
	Unread []ports.Unreadable
}

// Failed reports whether any target failed.
func (r CheckReport) Failed() bool {
	return slices.ContainsFunc(r.Targets, func(t TargetCheck) bool { return t.Outcome == CheckFailed })
}

// Candidates returns the candidates that wait for the user: pending and
// blocked ones.
func (s *Service) Candidates() ([]domain.UpdateCandidate, error) {
	st, err := s.d.State.Load()
	if err != nil {
		return nil, fmt.Errorf("load state: %w", err)
	}
	out := []domain.UpdateCandidate{}
	for _, c := range st.Candidates {
		if isOpen(c) {
			out = append(out, c)
		}
	}
	return out, nil
}

func isOpen(c domain.UpdateCandidate) bool {
	return c.State == domain.CandidatePending || c.State == domain.CandidateBlocked
}

// checkItem is one lock entry to check.
type checkItem struct {
	entry  domain.LockEntry
	folder string
}

// checkGroup is the lock entries of one repository at one ref; they share
// one head lookup and one tree.
type checkGroup struct {
	repo, ref string
	items     []checkItem
}

func (g checkGroup) key() string { return g.repo + "@" + g.ref }

const maxCheckWorkers = 6

// checkAction is the pure Phase 2 result for one target before merging under
// the state lock.
type checkAction struct {
	check        TargetCheck
	supersede    bool
	newCandidate *domain.UpdateCandidate
}

type groupOutcome struct {
	actions []checkAction
	headKey string
	head    headRecord
	hasHead bool
}

type cloneTask struct {
	target string
	clone  Clone
}

// checkRun is the state of one Check during the lock-free network phase.
type checkRun struct {
	s        *Service
	now      time.Time
	snapshot domain.PersistedState
	heads    headsCache

	idMu    sync.Mutex
	usedIDs map[string]bool
}

// LockEntryCheckable reports whether a lock entry's source can be checked for
// updates: it must be a valid owner/name GitHub repository. The second return
// value is true when the entry comes from a website's well-known index.
func LockEntryCheckable(e domain.LockEntry) (checkable bool, webSource bool) {
	if e.SourceType != "github" || !validRepo(e.Source) {
		return false, e.SourceType == sourceTypeWellKnown
	}
	return true, false
}

// CloneCheckable reports whether a git clone's origin remote points at a
// GitHub repository that skillhub can check.
func CloneCheckable(remote string) bool {
	_, ok := githubRepo(remote)
	return ok
}

// Check detects upstream changes of the lock skills and the git clones,
// stages and labels new candidates, and records the check moments. It never
// changes a skills folder, a clone or the lock, and never recovers an
// interrupted operation.
func (s *Service) Check(ctx context.Context) (CheckReport, error) {
	st, op, hasOp, lock, heads, err := s.beginCheck(ctx)
	if err != nil {
		return CheckReport{}, err
	}
	clones, unread, err := s.listClonesPartial(ctx)
	if err != nil {
		return CheckReport{}, err
	}

	preResults := make(map[string]TargetCheck)
	var groups []*checkGroup
	var webGroups []*webGroup
	for _, e := range lock.Entries {
		tgt := domain.LockID(e.Name)
		if hasOp && op.Target == tgt {
			preResults[tgt] = TargetCheck{Target: tgt, Outcome: CheckNotChecked, Err: ErrInterrupted}
			continue
		}
		ok, web := LockEntryCheckable(e)
		if !ok && (!web || s.d.Web == nil) {
			preResults[tgt] = TargetCheck{Target: tgt, Outcome: CheckNotChecked, WebSource: web}
			continue
		}
		if web {
			if err := WebEligible(e); err != nil {
				preResults[tgt] = TargetCheck{Target: tgt, Outcome: CheckNotChecked, WebSource: true, Err: err}
				continue
			}
		}
		folder, err := s.storeFolder(e.Name)
		if err != nil {
			preResults[tgt] = TargetCheck{Target: tgt, Outcome: CheckNotChecked, Err: err}
			continue
		}
		if web {
			webGroups = addWebItem(webGroups, webItem{entry: e, folder: folder})
			continue
		}
		i := slices.IndexFunc(groups, func(g *checkGroup) bool { return g.repo == e.Source && g.ref == e.Ref })
		if i < 0 {
			groups = append(groups, &checkGroup{repo: e.Source, ref: e.Ref})
			i = len(groups) - 1
		}
		groups[i].items = append(groups[i].items, checkItem{entry: e, folder: folder})
	}

	preCloneResults := make([]*TargetCheck, len(clones))
	cloneTaskIdx := make([]int, len(clones))
	var cloneTasks []cloneTask
	for i, cl := range clones {
		cloneTaskIdx[i] = -1
		tgt, err := s.cloneTarget(cl.Root)
		switch {
		case err != nil:
			tc := TargetCheck{Target: domain.GitID(filepath.ToSlash(cl.Root)), Outcome: CheckNotChecked, Err: err}
			preCloneResults[i] = &tc
		case hasOp && op.Target == tgt:
			tc := TargetCheck{Target: tgt, Outcome: CheckNotChecked, Err: ErrInterrupted}
			preCloneResults[i] = &tc
		default:
			cloneTaskIdx[i] = len(cloneTasks)
			cloneTasks = append(cloneTasks, cloneTask{target: tgt, clone: cl})
		}
	}

	usedIDs := make(map[string]bool, len(st.Candidates))
	for _, c := range st.Candidates {
		usedIDs[c.ID] = true
	}
	run := &checkRun{
		s:        s,
		now:      s.d.Clock.Now(),
		snapshot: st,
		heads:    heads,
		usedIDs:  usedIDs,
	}

	// The website groups follow the GitHub ones in groupResults.
	groupResults := make([]groupOutcome, len(groups)+len(webGroups))
	cloneResults := make([]checkAction, len(cloneTasks))
	tasks := make([]checkTask, 0, len(groupResults)+len(cloneTasks))
	for i, g := range groups {
		tasks = append(tasks, checkTask{
			run:  func() { groupResults[i] = run.checkGroup(ctx, g) },
			fail: func(err error) { groupResults[i] = failedGroupOutcome(g, err) },
		})
	}
	for i, g := range webGroups {
		at := len(groups) + i
		tasks = append(tasks, checkTask{
			run:  func() { groupResults[at] = run.checkWebGroup(ctx, g) },
			fail: func(err error) { groupResults[at] = failedTargets(g.targets(), err) },
		})
	}
	for i, ct := range cloneTasks {
		tasks = append(tasks, checkTask{
			run: func() { cloneResults[i] = run.checkClone(ctx, ct.target, ct.clone) },
			fail: func(err error) {
				cloneResults[i] = checkAction{check: TargetCheck{Target: ct.target, Outcome: CheckFailed, Err: err}}
			},
		})
	}
	runTasks(ctx, tasks)

	return s.finishCheck(ctx, run.now, lock.Entries, clones, unread, preResults, preCloneResults, cloneTaskIdx, groupResults, cloneResults)
}

// checkTask is one independent unit of the network phase: run checks it and
// fail records why it did not run.
type checkTask struct {
	run  func()
	fail func(error)
}

// runTasks runs the tasks, at most maxCheckWorkers at a time; a single one
// runs on the caller's goroutine.
func runTasks(ctx context.Context, tasks []checkTask) {
	if len(tasks) == 1 {
		tasks[0].run()
		return
	}
	sem := make(chan struct{}, maxCheckWorkers)
	var wg sync.WaitGroup
	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			task.fail(err)
			continue
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			task.fail(ctx.Err())
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if err := ctx.Err(); err != nil {
				task.fail(err)
				return
			}
			task.run()
		}()
	}
	wg.Wait()
}

// listClonesPartial uses Deps.ClonesPartial when set, falling back to
// listClones so callers without partial scanning keep working unchanged.
func (s *Service) listClonesPartial(ctx context.Context) ([]Clone, []ports.Unreadable, error) {
	if s.d.ClonesPartial == nil {
		clones, err := s.listClones(ctx)
		return clones, nil, err
	}
	clones, unread, err := s.d.ClonesPartial(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list the git clones: %w", err)
	}
	out := []Clone{}
	for _, cl := range clones {
		if !slices.ContainsFunc(out, func(o Clone) bool { return o.Root == cl.Root }) {
			out = append(out, cl)
		}
	}
	return out, slices.Clone(unread), nil
}

func (s *Service) beginCheck(ctx context.Context) (domain.PersistedState, domain.Operation, bool, domain.SkillsLock, headsCache, error) {
	release, err := s.d.State.Lock(ctx)
	if err != nil {
		return domain.PersistedState{}, domain.Operation{}, false, domain.SkillsLock{}, nil, fmt.Errorf("take the state lock: %w", err)
	}
	defer release() //nolint:errcheck // releasing an advisory lock; the process exit releases it too.

	if err := s.GuardV2Operation(); err != nil {
		return domain.PersistedState{}, domain.Operation{}, false, domain.SkillsLock{}, nil, err
	}
	st, err := s.d.State.Load()
	if err != nil {
		return domain.PersistedState{}, domain.Operation{}, false, domain.SkillsLock{}, nil, fmt.Errorf("load state: %w", err)
	}
	op, hasOp, err := s.d.State.Operation()
	if err != nil {
		return domain.PersistedState{}, domain.Operation{}, false, domain.SkillsLock{}, nil, fmt.Errorf("read the operation in progress: %w", err)
	}
	lock, err := s.d.Lock.Read()
	if err != nil {
		return domain.PersistedState{}, domain.Operation{}, false, domain.SkillsLock{}, nil, fmt.Errorf("read the skills lock: %w", err)
	}
	return st, op, hasOp, lock, s.loadHeads(), nil
}

func (s *Service) finishCheck(
	ctx context.Context,
	now time.Time,
	lockEntries []domain.LockEntry,
	clones []Clone,
	unread []ports.Unreadable,
	preResults map[string]TargetCheck,
	preCloneResults []*TargetCheck,
	cloneTaskIdx []int,
	groupResults []groupOutcome,
	cloneResults []checkAction,
) (CheckReport, error) {
	discardNew := func() {
		for _, gr := range groupResults {
			for _, act := range gr.actions {
				if act.newCandidate != nil {
					s.discardStaging(*act.newCandidate)
				}
			}
		}
		for _, act := range cloneResults {
			if act.newCandidate != nil {
				s.discardStaging(*act.newCandidate)
			}
		}
	}

	if err := ctx.Err(); err != nil {
		discardNew()
		return CheckReport{}, err
	}

	release, err := s.d.State.Lock(ctx)
	if err != nil {
		discardNew()
		return CheckReport{}, fmt.Errorf("take the state lock: %w", err)
	}
	defer release() //nolint:errcheck // releasing an advisory lock; the process exit releases it too.

	if err := s.GuardV2Operation(); err != nil {
		discardNew()
		return CheckReport{}, err
	}
	st, err := s.d.State.Load()
	if err != nil {
		discardNew()
		return CheckReport{}, fmt.Errorf("load state: %w", err)
	}
	if st.Checks.LastRun.After(now) {
		discardNew()
		return CheckReport{}, nil
	}
	op, hasOp, err := s.d.State.Operation()
	if err != nil {
		discardNew()
		return CheckReport{}, fmt.Errorf("read the operation in progress: %w", err)
	}

	report := CheckReport{Targets: []TargetCheck{}, Unread: unread}
	applyAction := func(act *checkAction) {
		tgt := act.check.Target
		if hasOp && op.Target == tgt {
			if act.newCandidate != nil {
				s.discardStaging(*act.newCandidate)
				act.newCandidate = nil
			}
			act.check = TargetCheck{Target: tgt, Outcome: CheckNotChecked, Err: ErrInterrupted}
			return
		}
		if act.newCandidate != nil {
			if slices.ContainsFunc(st.Skips, func(sk domain.Skip) bool { return sk.Target == tgt && sk.ToSHA == act.newCandidate.ToSHA }) {
				s.discardStaging(*act.newCandidate)
				act.newCandidate = nil
				s.supersedeCandidates(&st, tgt)
				act.check = TargetCheck{Target: tgt, Outcome: CheckSkipped}
				return
			}
			s.supersedeCandidates(&st, tgt)
			st.Candidates = append(st.Candidates, *act.newCandidate)
			report.NewCandidates = append(report.NewCandidates, act.newCandidate.ID)
			return
		}
		if act.supersede {
			s.supersedeCandidates(&st, tgt)
		}
	}

	lockResults := make(map[string]TargetCheck, len(lockEntries))
	for gi := range groupResults {
		for ai := range groupResults[gi].actions {
			act := &groupResults[gi].actions[ai]
			applyAction(act)
			lockResults[act.check.Target] = act.check
		}
	}
	for ci := range cloneResults {
		applyAction(&cloneResults[ci])
	}

	for _, e := range lockEntries {
		tgt := domain.LockID(e.Name)
		if tc, ok := preResults[tgt]; ok {
			report.Targets = append(report.Targets, tc)
			continue
		}
		report.Targets = append(report.Targets, lockResults[tgt])
	}
	for i := range clones {
		if preCloneResults[i] != nil {
			report.Targets = append(report.Targets, *preCloneResults[i])
			continue
		}
		report.Targets = append(report.Targets, cloneResults[cloneTaskIdx[i]].check)
	}

	st.Results = recordResults(st.Results, report.Targets, now)
	st.Checks.LastRun = now
	st.Checks.LastFailed = report.Failed()
	if !st.Checks.LastFailed {
		st.Checks.LastSuccess = now
	}
	if err := s.d.State.Save(st); err != nil {
		discardNew()
		return CheckReport{}, fmt.Errorf("save state: %w", err)
	}

	heads := s.loadHeads()
	for _, gr := range groupResults {
		if gr.hasHead {
			heads[gr.headKey] = gr.head
		}
	}
	s.saveHeads(heads)
	return report, nil
}

func failedGroupOutcome(g *checkGroup, err error) groupOutcome {
	targets := make([]string, len(g.items))
	for i, it := range g.items {
		targets[i] = domain.LockID(it.entry.Name)
	}
	return failedTargets(targets, err)
}

func failedTargets(targets []string, err error) groupOutcome {
	actions := make([]checkAction, len(targets))
	for i, tgt := range targets {
		actions[i] = checkAction{check: TargetCheck{Target: tgt, Outcome: CheckFailed, Err: err}}
	}
	return groupOutcome{actions: actions}
}

// checkGroup resolves the head of one repository and checks its entries.
func (r *checkRun) checkGroup(ctx context.Context, g *checkGroup) groupOutcome {
	gh := r.s.d.GitHub
	branch := g.ref
	if branch == "" {
		var err error
		if branch, err = gh.DefaultBranch(ctx, g.repo); err != nil {
			return failedGroupOutcome(g, fmt.Errorf("default branch of %s: %w", g.repo, err))
		}
	}
	commit, err := gh.ResolveCommit(ctx, g.repo, branch)
	if err != nil {
		return failedGroupOutcome(g, fmt.Errorf("resolve %s@%s: %w", g.repo, branch, err))
	}

	// The tree is fetched only when the head moved since the last check or
	// when a candidate must be staged (docs/design.md section 7, step 1).
	var root *treehash.Tree
	getRoot := func() (treehash.Tree, error) {
		if root == nil {
			tree, err := gh.Tree(ctx, g.repo, commit, "")
			if err != nil {
				return treehash.Tree{}, fmt.Errorf("tree of %s@%s: %w", g.repo, commit, err)
			}
			root = &tree
		}
		return *root, nil
	}
	recorded := r.heads[g.key()]
	next := headRecord{Commit: commit, Trees: map[string]string{}}
	complete := true
	actions := make([]checkAction, len(g.items))
	for i, it := range g.items {
		tgt := domain.LockID(it.entry.Name)
		dir := skillDir(it.entry.SkillPath)
		upstream, ok := "", false
		if recorded.Commit == commit {
			upstream, ok = recorded.Trees[dir]
		}
		if !ok {
			tree, err := getRoot()
			if err != nil {
				actions[i] = checkAction{check: TargetCheck{Target: tgt, Outcome: CheckFailed, Err: err}}
				complete = false
				continue
			}
			upstream = subtreeSHA(tree, dir)
		}
		next.Trees[dir] = upstream
		if upstream == "" {
			// The folder is gone upstream: nothing can be updated, and
			// failing here would fail every later check too (L27).
			actions[i] = checkAction{check: TargetCheck{Target: tgt, Outcome: CheckUpToDate, RemovedUpstream: true}}
			continue
		}
		actions[i] = r.evaluate(ctx, it, g.repo, commit, dir, upstream, getRoot)
	}
	out := groupOutcome{actions: actions}
	if complete {
		out.headKey = g.key()
		out.head = next
		out.hasHead = true
	}
	return out
}

// evaluate compares one entry with upstream and stages a candidate when
// needed.
func (r *checkRun) evaluate(ctx context.Context, it checkItem, repo, commit, dir, upstream string, getRoot func() (treehash.Tree, error)) checkAction {
	e := it.entry
	tgt := domain.LockID(e.Name)
	if upstream == e.SkillFolderHash {
		return checkAction{check: TargetCheck{Target: tgt, Outcome: CheckUpToDate}, supersede: true}
	}
	if slices.ContainsFunc(r.snapshot.Skips, func(sk domain.Skip) bool { return sk.Target == tgt && sk.ToSHA == upstream }) {
		return checkAction{check: TargetCheck{Target: tgt, Outcome: CheckSkipped}, supersede: true}
	}
	installed, err := r.s.d.HashDir(it.folder)
	if err != nil {
		return checkAction{check: TargetCheck{Target: tgt, Outcome: CheckFailed, Err: fmt.Errorf("hash the installed folder: %w", err)}}
	}
	for _, c := range r.snapshot.Candidates {
		if c.Target != tgt || !isOpen(c) || c.Web != nil || c.ToSHA != upstream || c.FromSHA != e.SkillFolderHash ||
			c.InstalledSHAAtStage != installed.SHA {
			continue
		}
		if act, ok := r.reuseStaged(c, entryMeta(e)); ok {
			return act
		}
	}

	// An open candidate is superseded only once its replacement is staged,
	// so a check that fails here keeps it pending.
	root, err := getRoot()
	if err != nil {
		return checkAction{check: TargetCheck{Target: tgt, Outcome: CheckFailed, Err: err}}
	}
	c := domain.UpdateCandidate{
		ID:                  r.newCandidateID(tgt, upstream, installed.SHA),
		Target:              tgt,
		Skills:              []string{tgt},
		FromSHA:             e.SkillFolderHash,
		InstalledSHAAtStage: installed.SHA,
		ToCommit:            commit,
		ToSHA:               upstream,
		FirstSeenAt:         r.now,
		State:               domain.CandidatePending,
	}
	st := stager{s: r.s, ctx: ctx, repo: repo, folder: it.folder, installed: installed}
	return r.stageLock(st, c, subtree(root, dir), entryMeta(e))
}

// reuseStaged returns the open candidate c as this check's result, unless its
// staging is gone or saw another ref.
func (r *checkRun) reuseStaged(c domain.UpdateCandidate, want stagedMeta) (checkAction, bool) {
	if c.State == domain.CandidateBlocked {
		return checkAction{check: TargetCheck{Target: c.Target, Outcome: CheckBlocked, CandidateID: c.ID}}, true
	}
	if meta, err := r.s.stagedMeta(c); err != nil || meta != want {
		return checkAction{}, false
	}
	if staged, err := r.s.d.HashDir(c.StagedPath); err != nil || staged.SHA != c.ToSHA {
		return checkAction{}, false
	}
	return checkAction{check: TargetCheck{Target: c.Target, Outcome: CheckUpdateAvailable, CandidateID: c.ID}}, true
}

// stageLock stages the new candidate c of a lock entry with the ref ref.
func (r *checkRun) stageLock(st stager, c domain.UpdateCandidate, nodes []treehash.Node, meta stagedMeta) checkAction {
	tgt := c.Target
	if err := st.stage(&c, nodes); err != nil {
		return checkAction{check: TargetCheck{Target: tgt, Outcome: CheckFailed, Err: err}}
	}
	if c.State == domain.CandidatePending {
		if err := r.s.saveStagedMeta(c, meta); err != nil {
			r.s.discardStaging(c)
			return checkAction{check: TargetCheck{Target: tgt, Outcome: CheckFailed, Err: err}}
		}
	}
	tc := TargetCheck{Target: tgt, Outcome: CheckUpdateAvailable, CandidateID: c.ID}
	if c.State == domain.CandidateBlocked {
		tc.Outcome = CheckBlocked
	}
	return checkAction{check: tc, supersede: true, newCandidate: &c}
}

// supersedeCandidates marks every open candidate of tgt as superseded and
// removes its staging. Must be called under the state lock.
func (s *Service) supersedeCandidates(st *domain.PersistedState, tgt string) {
	for i := range st.Candidates {
		c := &st.Candidates[i]
		if c.Target != tgt || !isOpen(*c) {
			continue
		}
		c.State = domain.CandidateSuperseded
		s.discardStaging(*c)
	}
}

// discardStaging removes a candidate's staging folder. Staging is a cache
// that is rebuilt on demand, so a failed removal only leaves disk space used.
func (s *Service) discardStaging(c domain.UpdateCandidate) {
	if c.StagedPath == "" || filepath.Dir(c.StagedPath) != s.d.Paths.StagingDir() {
		return
	}
	_ = s.d.Files.RemoveTree(c.StagedPath)       //nolint:errcheck // see the doc comment.
	_ = s.d.Files.RemoveTree(s.stagedRefFile(c)) //nolint:errcheck // see the doc comment.
}

// stagedRefFile records what the staging saw, next to the staged folder: the
// lock entry's ref, or the clone's head, branch, upstream and origin.
// UpdateCandidate has no field for them, and the staged folder itself must
// hash to to_sha.
func (s *Service) stagedRefFile(c domain.UpdateCandidate) string {
	return filepath.Join(s.d.Paths.StagingDir(), c.ID+".json")
}

// errNoStagedRef reports a candidate whose staging record is missing or
// unreadable.
var errNoStagedRef = errors.New("the staging record is missing")

// stagedMeta is the staging record of a candidate.
type stagedMeta struct {
	// Ref is the lock entry's ref at staging.
	Ref string `json:"ref"`
	// Site is the lock entry's sourceBaseUrl at staging; "" for a skill of
	// GitHub.
	Site string `json:"site,omitempty"`
	// Clone is the clone at staging; zero for a lock skill.
	Clone cloneMeta `json:"clone,omitzero"`
}

// entryMeta is what the staging of a candidate of e records of it.
func entryMeta(e domain.LockEntry) stagedMeta {
	meta := stagedMeta{Ref: e.Ref}
	if e.SourceType == sourceTypeWellKnown {
		meta.Site = e.SourceBaseURL
	}
	return meta
}

func (s *Service) saveStagedMeta(c domain.UpdateCandidate, meta stagedMeta) error {
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	if err := s.d.Files.WriteFileAtomic(s.stagedRefFile(c), data, 0o644); err != nil {
		return fmt.Errorf("record the staging: %w", err)
	}
	return nil
}

// stagedMeta returns what the candidate's staging recorded.
func (s *Service) stagedMeta(c domain.UpdateCandidate) (stagedMeta, error) {
	data, err := s.d.Files.ReadFile(s.stagedRefFile(c))
	if errors.Is(err, fs.ErrNotExist) {
		return stagedMeta{}, errNoStagedRef
	}
	if err != nil {
		return stagedMeta{}, fmt.Errorf("read the staging record: %w", err)
	}
	var meta stagedMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return stagedMeta{}, fmt.Errorf("%w: %w", errNoStagedRef, err)
	}
	return meta, nil
}

// newCandidateID returns an id no candidate in the state has.
func (r *checkRun) newCandidateID(tgt, toSHA, installedSHA string) string {
	r.idMu.Lock()
	defer r.idMu.Unlock()
	for n := 0; ; n++ {
		sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%s\x00%d", tgt, toSHA, installedSHA, r.now.Format(time.RFC3339Nano), n))
		id := hex.EncodeToString(sum[:8])
		if !r.usedIDs[id] {
			r.usedIDs[id] = true
			return id
		}
	}
}

// storeFolder resolves the folder lock entry name installs to: the store
// folder of that name, or the sibling a store alias links to. A folder that
// is missing, parked in OFF/, a link resolving anywhere but a sibling, or a
// git clone is not updatable (docs/design.md section 2).
func (s *Service) storeFolder(name string) (string, error) {
	if !validName(name) {
		return "", fmt.Errorf("%q: %w: not a folder name", name, ErrNotUpdatable)
	}
	entries, err := s.d.Dirs.Scan(s.d.Paths.StoreDir())
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s: %w: the store does not exist", name, ErrNotUpdatable)
	}
	if err != nil {
		return "", fmt.Errorf("scan the store: %w", err)
	}
	i := slices.IndexFunc(entries, func(e ports.DirEntry) bool { return e.Name == name })
	if i < 0 {
		return "", fmt.Errorf("%s: %w: no folder in the store", name, ErrNotUpdatable)
	}
	entry := entries[i]
	switch entry.Kind {
	case ports.EntryDir:
	case ports.EntrySymlink:
		j := slices.IndexFunc(entries, func(e ports.DirEntry) bool {
			return e.Kind == ports.EntryDir && e.ResolvedPath != "" && e.ResolvedPath == entry.ResolvedPath
		})
		if j < 0 || inventory.IsParkingFolder(s.d.Files, s.d.Paths.StoreDir(), entries[j]) {
			return "", fmt.Errorf("%s: %w: the link resolves outside the store", name, ErrNotUpdatable)
		}
		entry = entries[j]
	default:
		return "", fmt.Errorf("%s: %w: not a folder", name, ErrNotUpdatable)
	}
	if inventory.IsParkingFolder(s.d.Files, s.d.Paths.StoreDir(), entry) {
		return "", fmt.Errorf("%s: %w: not a skill folder", name, ErrNotUpdatable)
	}
	hasGit, err := s.d.Files.Exists(filepath.Join(entry.Path, ".git"))
	if err != nil {
		return "", fmt.Errorf("look for .git in %s: %w", entry.Path, err)
	}
	if entry.HasGit || hasGit {
		return "", fmt.Errorf("%s: %w: a git clone", name, ErrNotUpdatable)
	}
	return entry.Path, nil
}

// offDirName is where skills are parked by hand (docs/design.md section 2).
const offDirName = "OFF"

// validRepo accepts owner/name.
func validRepo(source string) bool {
	owner, name, ok := strings.Cut(source, "/")
	return ok && owner != "" && name != "" && !strings.ContainsAny(name, "/\\ ") && validName(owner) && validName(name)
}

// skillDir is the skill folder of a lock skillPath, which points at
// SKILL.md; "" is the repository root.
func skillDir(skillPath string) string {
	dir := path.Dir(strings.TrimPrefix(skillPath, "/"))
	if dir == "." {
		return ""
	}
	return dir
}

// subtreeSHA returns the SHA of the folder dir in root, "" when it is not a
// folder there.
func subtreeSHA(root treehash.Tree, dir string) string {
	if dir == "" {
		return root.SHA
	}
	for _, n := range root.Nodes {
		if n.Path == dir && n.IsTree() {
			return n.SHA
		}
	}
	return ""
}

// subtree returns the nodes below dir, with paths relative to it.
func subtree(root treehash.Tree, dir string) []treehash.Node {
	out := []treehash.Node{}
	for _, n := range root.Nodes {
		rel := n.Path
		if dir != "" {
			var ok bool
			if rel, ok = strings.CutPrefix(n.Path, dir+"/"); !ok {
				continue
			}
		}
		out = append(out, n)
		out[len(out)-1].Path = rel
	}
	return out
}

// headsCache remembers, per repository and ref, the head commit of the last
// check and the tree SHA of every skill folder at it, so an unchanged head
// needs no tree (docs/design.md section 7, step 1). It lives in the cache
// directory: losing it only costs one tree request.
type headsCache map[string]headRecord

type headRecord struct {
	Commit string            `json:"commit"`
	Trees  map[string]string `json:"trees"`
}

func (s *Service) headsFile() string { return filepath.Join(s.d.Paths.CacheDir(), "heads.json") }

// loadHeads reads the cache; a missing or unreadable one is empty.
func (s *Service) loadHeads() headsCache {
	heads := headsCache{}
	data, err := s.d.Files.ReadFile(s.headsFile())
	if err != nil || json.Unmarshal(data, &heads) != nil {
		return headsCache{}
	}
	return heads
}

// saveHeads writes the cache. A failed write only costs a tree request on
// the next check.
func (s *Service) saveHeads(heads headsCache) {
	data, err := json.MarshalIndent(heads, "", "  ")
	if err != nil {
		return
	}
	_ = s.d.Files.WriteFileAtomic(s.headsFile(), append(data, '\n'), 0o644) //nolint:errcheck // see the doc comment.
}
