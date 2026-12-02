package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/doctor"
	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
	"github.com/Deca2242/skillhub/internal/manage/repair"
	"github.com/Deca2242/skillhub/internal/shared/contenthash"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// Skills the skills-lock.json of the startup project records and the project
// lacks (docs/design-v3.md 6.4). They are found by reading, shown in the
// themed list and in Salud, and brought back only by a plan the user
// approves: from GitHub at the recorded commit, or from the user's global
// copy when it has the same provenance and the same content. Bringing one
// back never writes the lock: the entry that is there stays exactly as it is.

// The repairs Doctor offers for a missing skill, and the reason it offers
// none.
const (
	RepairInstallInProject = "install_in_project"
	RepairCopyFromGlobal   = "copy_from_global"
	// ReasonMissingNotRestorable is the Offer.Reason of a missing skill that
	// can be restored neither from GitHub nor from a global copy.
	ReasonMissingNotRestorable = "missing_not_restorable"
)

// MissingSkill is a lock entry of the project whose skill is not there.
type MissingSkill struct {
	// Name is the entry's key; Folder, the folder npx skills gives it.
	Name   string
	Folder string
	// Source, SourceType, SkillPath, Commit and ComputedHash are what the
	// entry records; Commit is "" when it pins none.
	Source       string
	SourceType   string
	SkillPath    string
	Commit       string
	ComputedHash string
	// Restorable is true when it can be installed from GitHub. When not, Why
	// says why ("source_type": WhyType is the origin type; "incomplete") and
	// there is no install action.
	Restorable bool
	Why        string
	WhyType    string
	// FromGlobal is true when a global skill has the same provenance and the
	// same content, so it can be copied without the network.
	FromGlobal bool
}

// MissingReport is what reading the project found.
type MissingReport struct {
	// ProjectDir is the startup project; "" when there is none.
	ProjectDir string
	Skills     []MissingSkill
	// Unread are places that could not be read; nothing is reported missing
	// over them (rule R6).
	Unread []string
	// LockProblem is why the project lock could not be read, "" when it
	// could (or there is none).
	LockProblem string
	// Warnings say, as the global reading does (ReadWarning), what could not
	// be read: the lock of the project, or a place where a skill may be. A
	// skill is never reported missing over one.
	Warnings []ReadWarning
}

// MissingReview is a missing skill resolved from GitHub and prepared for
// review, like an install: its files and labels are in Revision.
type MissingReview struct {
	Revision Revision
	Skill    MissingSkill
	// Tip is true when the lock records no commit: what the review shows is
	// the head of the repository, at Revision.Commit, not what was locked.
	Tip bool
}

// MissingPreview is a restore plan as the user reads it.
type MissingPreview struct {
	Name, Folder, Source, SkillPath string
	// Commit is the commit that is restored ("" for a global copy);
	// Recorded is the commit the lock records, "" when it records none.
	Commit   string
	Recorded string
	// Tip is true when the lock records no commit and the plan installs the
	// head of the repository, resolved to Commit.
	Tip bool
	// FromGlobal is true for a copy of the user's global skill.
	FromGlobal bool
	// HashMismatch is true when the copy does not produce the computedHash
	// the lock records (WantHash, GotHash): its content is no longer what was
	// locked.
	HashMismatch bool
	WantHash     string
	GotHash      string
	// NeedsApproval is true when the plan has a warning (Tip or
	// HashMismatch): it runs only with the explicit approval of the user.
	NeedsApproval bool
	// Layout is "npx" or "inverted".
	Layout string
	// Files and Labels are the review of a copy from GitHub.
	Files  []domain.FileChange
	Labels []domain.Label
}

const missingFindingPrefix = string(doctor.MissingInProject) + ":"

// MissingSkills reads the project and lists the lock entries whose skill is
// not there. It only reads. Without a project, or without the ports to read
// it, there is nothing to report.
func (a *App) MissingSkills(ctx context.Context) (MissingReport, error) {
	if a.projectDir == "" || a.d.Project == nil || a.d.ProjectLock == nil {
		return MissingReport{ProjectDir: a.projectDir}, nil
	}
	rep := MissingReport{ProjectDir: a.projectDir}
	found, err := projectcopy.Finder{ProjectDir: a.projectDir, Project: a.d.Project, Lock: a.d.ProjectLock}.Find()
	if errors.Is(err, projectcopy.ErrLockUnreadable) {
		rep.LockProblem = err.Error()
		rep.Warnings = []ReadWarning{{Path: filepath.Join(a.projectDir, "skills-lock.json"), Cause: cause(err)}}
		return rep, nil
	}
	if err != nil {
		return MissingReport{}, err
	}
	for _, u := range found.Unread {
		rep.Unread = append(rep.Unread, u.Path)
		rep.Warnings = append(rep.Warnings, ReadWarning{Path: filepath.Join(a.projectDir, filepath.FromSlash(u.Path)), Cause: cause(errors.New(u.Reason))})
	}
	var globals *globalSkills
	for _, m := range found.Missing {
		sk := missingView(m)
		if m.Entry.ComputedHash != "" && m.Entry.Source != "" && m.Entry.SkillPath != "" {
			if globals == nil {
				g, err := a.loadGlobalSkills(ctx)
				if err != nil {
					return MissingReport{}, err
				}
				globals = &g
			}
			sk.FromGlobal = globals.copyOf(m.Entry) != ""
		}
		rep.Skills = append(rep.Skills, sk)
	}
	return rep, nil
}

func lockedOf(e domain.ProjectLockEntry) install.Locked {
	return install.Locked{Key: e.Name, Source: e.Source, SourceType: e.SourceType, SkillPath: e.SkillPath, Commit: e.Commit, Ref: e.Ref}
}

func missingView(m projectcopy.Missing) MissingSkill {
	e := m.Entry
	sk := MissingSkill{
		Name: m.Name, Folder: m.Folder, Source: e.Source, SourceType: e.SourceType, SkillPath: e.SkillPath,
		Commit: e.Commit, ComputedHash: e.ComputedHash, Restorable: true,
	}
	if err := lockedOf(e).Check(); err != nil {
		sk.Restorable = false
		if ne, ok := errors.AsType[*install.NotRestorableError](err); ok {
			sk.Why, sk.WhyType = string(ne.Reason), ne.SourceType
		}
	}
	return sk
}

// globalSkills are the global skills and the global lock, read once.
type globalSkills struct {
	skills  []domain.Skill
	entries []domain.LockEntry
}

func (a *App) loadGlobalSkills(ctx context.Context) (globalSkills, error) {
	skills, err := a.scan(ctx)
	if err != nil {
		return globalSkills{}, fmt.Errorf("scan the skills: %w", err)
	}
	lock, err := a.d.Lock.Read()
	if err != nil {
		return globalSkills{}, fmt.Errorf("read the skills lock: %w", err)
	}
	return globalSkills{skills: skills, entries: lock.Entries}, nil
}

// copyOf is the folder of a global skill with the provenance and the content
// e records: the same source, skill path and, when both have one, commit,
// and a folder whose computedHash is the one in the project lock. It reads
// no network and writes nothing. "" when there is none.
func (g globalSkills) copyOf(e domain.ProjectLockEntry) string {
	for _, s := range g.skills {
		if s.Origin.Kind != domain.OriginLock || s.Origin.Lock == nil ||
			s.Origin.Lock.Source != e.Source || s.Origin.Lock.SkillPath != e.SkillPath {
			continue
		}
		if !slices.ContainsFunc(g.entries, func(le domain.LockEntry) bool {
			return le.Name == s.Name && le.Source == e.Source && le.SkillPath == e.SkillPath && le.SourceType == e.SourceType &&
				(le.Commit == "" || e.Commit == "" || le.Commit == e.Commit)
		}) {
			continue
		}
		for _, loc := range s.Locations {
			if loc.Kind != domain.LocationReal {
				continue
			}
			if h, err := contenthash.Dir(loc.Path); err == nil && h == e.ComputedHash {
				return loc.Path
			}
		}
	}
	return ""
}

// missingNamed finds the missing skill name, or refuses with ErrNotMissing.
func (a *App) missingNamed(ctx context.Context, name string) (MissingSkill, domain.ProjectLockEntry, error) {
	if a.projectDir == "" {
		return MissingSkill{}, domain.ProjectLockEntry{}, refusal(fmt.Errorf("%w: skillhub was not started in a project", ErrNoProject))
	}
	if a.d.Project == nil || a.d.ProjectLock == nil || a.d.StageSkill == nil {
		return MissingSkill{}, domain.ProjectLockEntry{}, fmt.Errorf("%w: ProjectLock, StageSkill", ErrMissingDependency)
	}
	found, err := projectcopy.Finder{ProjectDir: a.projectDir, Project: a.d.Project, Lock: a.d.ProjectLock}.Find()
	if err != nil {
		return MissingSkill{}, domain.ProjectLockEntry{}, refusal(err)
	}
	for _, m := range found.Missing {
		if m.Name == name {
			return missingView(m), m.Entry, nil
		}
	}
	return MissingSkill{}, domain.ProjectLockEntry{}, &RefusalError{Kind: ErrNotMissing, Err: fmt.Errorf("%w: %q", ErrNotMissing, name)}
}

// ResolveMissing resolves the skill the lock records under name to GitHub, at
// the recorded commit and exactly the recorded path, and prepares it for
// review as an install is prepared: it writes only the install staging and
// refuses with nothing written while an operation is pending. Without a
// recorded commit it resolves the head of the repository and says so
// (MissingReview.Tip). Only an entry whose skill is missing and that GitHub
// can restore is resolved.
func (a *App) ResolveMissing(ctx context.Context, name string) (MissingReview, error) {
	if err := a.CheckPending(); err != nil {
		return MissingReview{}, err
	}
	sk, entry, err := a.missingNamed(ctx, name)
	if err != nil {
		return MissingReview{}, err
	}
	locked := lockedOf(entry)
	if err := locked.Check(); err != nil {
		return MissingReview{}, refusal(err)
	}
	if _, err := a.clearOrphanStaging(); err != nil {
		return MissingReview{}, err
	}
	res, err := install.Resolver{GitHub: a.d.GitHub}.ResolveLocked(ctx, locked)
	if err != nil {
		if r := refusal(err); isRefusal(r) {
			return MissingReview{}, r
		}
		return MissingReview{}, &RefusalError{Kind: ErrGitHubUnavailable, Err: err}
	}
	rev, err := a.prepareRevision(ctx, entry.Source, res)
	if err != nil {
		return MissingReview{}, err
	}
	rev.FollowsDefaultBranch = locked.Commit == ""
	return MissingReview{Revision: rev, Skill: sk, Tip: locked.Commit == ""}, nil
}

// PlanRestoreMissing plans bringing the missing skill name back from the
// reviewed rev (ResolveMissing). It only reads.
func (a *App) PlanRestoreMissing(ctx context.Context, name string, rev Revision) (Proposal, error) {
	return a.Plan(ctx, Request{Action: ActionRestoreMissing, Missing: &MissingRequest{Name: name, Revision: rev}})
}

// PlanCopyMissing plans bringing the missing skill name back by copying the
// global skill with the same provenance and content. It uses no network and
// only reads.
func (a *App) PlanCopyMissing(ctx context.Context, name string) (Proposal, error) {
	return a.Plan(ctx, Request{Action: ActionRestoreMissing, Missing: &MissingRequest{Name: name, FromGlobal: true}})
}

// planMissing plans a restore. The staged copies it makes are the Proposal's
// discard.
func (m *manager) planMissing(req Request) (Proposal, error) {
	a := m.a
	mr := req.Missing
	if mr == nil || mr.Name == "" {
		return Proposal{}, fmt.Errorf("%w: a %s needs the name of the missing skill", ErrInvalidRequest, req.Action)
	}
	if err := a.CheckPending(); err != nil {
		return Proposal{}, err
	}
	sk, entry, err := a.missingNamed(m.ctx, mr.Name)
	if err != nil {
		return Proposal{}, err
	}
	src := projectcopy.Source{Name: entry.Name}
	view := &MissingPreview{
		Name: entry.Name, Folder: sk.Folder, Source: entry.Source, SkillPath: entry.SkillPath,
		Recorded: entry.Commit, FromGlobal: mr.FromGlobal, WantHash: entry.ComputedHash,
	}
	if mr.FromGlobal {
		g, err := a.loadGlobalSkills(m.ctx)
		if err != nil {
			return Proposal{}, err
		}
		if src.Dir = g.copyOf(entry); src.Dir == "" {
			return Proposal{}, &RefusalError{Kind: ErrNoGlobalCopy, Err: fmt.Errorf("%w: %q", ErrNoGlobalCopy, entry.Name)}
		}
	} else {
		if src.Dir, err = a.checkRestoreRevision(mr.Revision, entry); err != nil {
			return Proposal{}, err
		}
		view.Commit = mr.Revision.Commit
		view.Tip = entry.Commit == ""
		view.Files, view.Labels = mr.Revision.FileChanges, mr.Revision.Labels
	}
	// No operation is pending, so no staged copy is in use: start from none.
	if _, err := a.clearCopyStaging(); err != nil {
		return Proposal{}, err
	}
	pl := projectcopy.New(projectcopy.Deps{
		Paths: a.d.Paths, Engine: m.engine, Stage: a.d.StageSkill, Project: a.d.Project, Lock: a.d.ProjectLock,
		Files: a.d.Files, ProjectDir: a.projectDir,
	})
	key := a.stageKey([]string{string(ActionRestoreMissing), entry.Name, src.Dir, fmt.Sprint(mr.FromGlobal)})
	plan, err := pl.PlanKeyedAs(string(ActionRestoreMissing), key, []projectcopy.Source{src})
	if err != nil {
		if terr := a.tidyCopyStaging(); terr != nil {
			err = errors.Join(err, terr)
		}
		return Proposal{}, err
	}
	view.Layout = string(plan.Preview.Layout)
	view.setHash(plan.Preview.Skills[0].ContentHash)
	return Proposal{PlanID: plan.ID, plan: plan.Plan, Missing: view, discard: a.stagedDiscard(plan)}, nil
}

// setHash records the hash of the copy and what follows from it.
func (v *MissingPreview) setHash(got string) {
	v.GotHash = got
	v.HashMismatch = v.WantHash == "" || got != v.WantHash
	v.NeedsApproval = v.Tip || v.HashMismatch
}

// checkRestoreRevision checks that rev is a prepared copy of exactly what the
// lock entry records, still as it was reviewed, and returns its staged
// folder.
func (a *App) checkRestoreRevision(rev Revision, e domain.ProjectLockEntry) (string, error) {
	r := rev.Prepared.Resolved
	staged := filepath.Clean(rev.Prepared.StagedPath)
	bad := func(format string, args ...any) error {
		return &RefusalError{Kind: ErrInvalidReview, Err: fmt.Errorf("%w: %s", ErrInvalidReview, fmt.Sprintf(format, args...))}
	}
	switch {
	case rev.Prepared.StagedPath == "" || filepath.Dir(staged) != a.d.Paths.InstallStagingDir():
		return "", bad("%q is not an entry of the install staging", rev.Prepared.StagedPath)
	case rev.Prepared.TreeSHA == "" || r.FolderSHA != rev.Prepared.TreeSHA || filepath.Base(staged) != r.Key+"-"+rev.Prepared.TreeSHA:
		return "", bad("the review does not belong to its staged copy")
	case rev.Repo != e.Source || r.Repo != e.Source || rev.SkillPath != e.SkillPath || r.SkillPath != e.SkillPath:
		return "", &RefusalError{Kind: ErrLockedMismatch, Err: fmt.Errorf("%w: the review is of %s %s, the lock records %s %s",
			install.ErrLockedMismatch, rev.Repo, rev.SkillPath, e.Source, e.SkillPath)}
	case rev.Commit == "" || rev.Commit != r.Commit || (e.Commit != "" && rev.Commit != e.Commit):
		return "", &RefusalError{Kind: ErrLockedMismatch, Err: fmt.Errorf("%w: the review is of commit %s, the lock records %q",
			install.ErrLockedMismatch, rev.Commit, e.Commit)}
	}
	tree, err := a.hashDir(staged)
	if err != nil {
		return "", fmt.Errorf("read the prepared copy: %w", err)
	}
	if tree.SHA != rev.Prepared.TreeSHA {
		return "", &RefusalError{Kind: ErrStagingChanged, Err: fmt.Errorf("%w: %s is %s, reviewed as %s", install.ErrStagingChanged, staged, tree.SHA, rev.Prepared.TreeSHA)}
	}
	return staged, nil
}

// missingOffer is what Doctor can do with the finding of a missing skill.
func (a *App) missingOffer(ctx context.Context, finding string) (Offer, error) {
	name := strings.TrimPrefix(finding, missingFindingPrefix)
	rep, err := a.MissingSkills(ctx)
	if err != nil {
		return Offer{}, err
	}
	i := slices.IndexFunc(rep.Skills, func(s MissingSkill) bool { return s.Name == name })
	if i < 0 {
		return Offer{}, refusal(&repair.StaleError{ID: finding})
	}
	return offerOf(rep.Skills[i]), nil
}

func offerOf(s MissingSkill) Offer {
	var o Offer
	if s.Restorable {
		o.Repairs = append(o.Repairs, RepairInstallInProject)
	}
	if s.FromGlobal {
		o.Repairs = append(o.Repairs, RepairCopyFromGlobal)
	}
	if len(o.Repairs) == 0 {
		o.Reason = ReasonMissingNotRestorable
	}
	return o
}

// projectFindings are the Doctor findings about the project, and which of
// them offer a repair.
func (a *App) projectFindings(ctx context.Context) ([]doctor.Finding, map[string]bool, []ReadWarning, error) {
	rep, err := a.MissingSkills(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	names := make([]string, len(rep.Skills))
	repairable := map[string]bool{}
	for i, s := range rep.Skills {
		names[i] = s.Name
		repairable[missingFindingPrefix+s.Name] = len(offerOf(s).Repairs) > 0
	}
	return doctor.DetectProject(names), repairable, rep.Warnings, nil
}
