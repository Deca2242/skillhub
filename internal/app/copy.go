package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
	"github.com/Deca2242/skillhub/internal/manage/remove"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/orderedjson"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// Copy skills into the current project (docs/design-v3.md 6.3): from another
// project or from the user's global skills. The listing only reads. A copy is
// an ordinary version 2 operation: it is planned, shown, approved by its plan
// identifier and applied by the engine as one batch (6.2b).

// CopyFromGlobal is the origin that names the user's global skills.
const CopyFromGlobal = "global"

var (
	// ErrCopyOrigin means the origin of a copy cannot be used: it is not a
	// project folder that exists, or it is the destination itself.
	ErrCopyOrigin = errors.New("the origin of the copy cannot be used")
	// ErrCopyNotOffered means a name the user asked to copy is not among the
	// skills the origin offers.
	ErrCopyNotOffered = errors.New("the origin does not offer that skill")
	// ErrAlreadyInProject means a skill to copy is already in the project; a
	// copy never overwrites anything.
	ErrAlreadyInProject = errors.New("the skill is already in this project")
	// ErrProjectFolderUnusable means a skills folder of the project is not a
	// plain folder.
	ErrProjectFolderUnusable = errors.New("a skills folder of the project cannot be used")
	// ErrCopyProvenance means the origin of a skill cannot be written in the
	// project lock.
	ErrCopyProvenance = errors.New("the origin of the skill cannot be written in the project lock")
	// ErrCopyDuplicate means two skills of the copy would share a folder.
	ErrCopyDuplicate = errors.New("two skills of the copy share a folder")
	// ErrCopySource means a skill cannot be copied safely (a link that leaves
	// the folder, an entry that is not a file, a size over the limit).
	ErrCopySource = errors.New("a skill cannot be copied safely")
	// ErrNothingToCopy means the selection is empty.
	ErrNothingToCopy = errors.New("no skill selected to copy")
)

// CopyRequest is a copy as the user asked for it: the origin and the names of
// the skills, sorted so that the same selection is always the same request.
type CopyRequest struct {
	From  string   `json:"from"`
	Names []string `json:"names"`
}

// CopyCandidate is a skill the origin offers.
type CopyCandidate struct {
	Name string
	// Themes are the themes of the skill, the main one first.
	Themes []string
	// Linked is true when the origin holds a link: the files are copied.
	Linked bool
	// LockEntry is true when the copy records the origin in the project lock.
	LockEntry bool
	// Warnings are projectcopy.Warn* codes read from the origin.
	Warnings []string
	// Present is true when the skill is already in this project: it cannot be
	// marked.
	Present bool
	// Unreadable is why the destination could not be read for this name; the
	// skill cannot be marked either.
	Unreadable string
}

// Selectable reports whether the skill can be marked.
func (c CopyCandidate) Selectable() bool { return !c.Present && c.Unreadable == "" }

// CopyListing is what an origin offers.
type CopyListing struct {
	// From is CopyFromGlobal or the absolute path of the origin project.
	From       string
	Candidates []CopyCandidate
	// Unread are the places of the origin that could not be read.
	Unread []string
}

// Select returns the names to copy: those of the themes, those named, and
// nothing else; the result is sorted and without repeats. A skill that cannot
// be marked is refused with its reason; a name or a theme with no skill is
// refused too.
func (l CopyListing) Select(themes, names []string) ([]string, error) {
	var out []string
	for _, th := range themes {
		n := 0
		for _, c := range l.Candidates {
			if slices.Contains(c.Themes, th) {
				n++
				if c.Selectable() {
					out = append(out, c.Name)
				}
			}
		}
		if n == 0 {
			return nil, refusal(fmt.Errorf("%w: no skill of the theme %q", ErrCopyNotOffered, th))
		}
	}
	for _, name := range names {
		i := slices.IndexFunc(l.Candidates, func(c CopyCandidate) bool { return c.Name == name })
		switch {
		case i < 0:
			return nil, refusal(fmt.Errorf("%w: %q", ErrCopyNotOffered, name))
		case l.Candidates[i].Present:
			return nil, refusal(fmt.Errorf("%w: %q", ErrAlreadyInProject, name))
		case l.Candidates[i].Unreadable != "":
			return nil, refusal(fmt.Errorf("%w: %q: %s", ports.ErrScanIncomplete, name, l.Candidates[i].Unreadable))
		}
		out = append(out, name)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) == 0 {
		return nil, refusal(ErrNothingToCopy)
	}
	return out, nil
}

// copyDeps reports what a copy needs and the App lacks.
func (a *App) copyDeps() error {
	var missing []string
	if a.d.ProjectLock == nil {
		missing = append(missing, "ProjectLock")
	}
	if a.d.OpenProjectLock == nil {
		missing = append(missing, "OpenProjectLock")
	}
	if a.d.StageSkill == nil {
		missing = append(missing, "StageSkill")
	}
	if a.d.Project == nil {
		missing = append(missing, "Project")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s", ErrMissingDependency, strings.Join(missing, ", "))
	}
	if a.projectDir == "" {
		return refusal(remove.ErrNoProject)
	}
	return nil
}

// CopyOrigin resolves what the user typed as the origin to CopyFromGlobal or
// the absolute path of a project: "~/" is the home, a relative path is relative
// to the current project. The origin must exist and not be the project itself.
func (a *App) CopyOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if strings.EqualFold(raw, CopyFromGlobal) {
		return CopyFromGlobal, nil
	}
	if raw == "" {
		return "", refusal(fmt.Errorf("%w: it is empty", ErrCopyOrigin))
	}
	if a.projectDir == "" {
		return "", refusal(remove.ErrNoProject)
	}
	switch {
	case raw == "~":
		raw = a.d.Paths.Home()
	case strings.HasPrefix(raw, "~/"):
		raw = filepath.Join(a.d.Paths.Home(), raw[2:])
	case !filepath.IsAbs(raw):
		raw = filepath.Join(a.projectDir, raw)
	}
	dir := normalizeProjectDir(a.d.Paths, raw)
	if dir == "" {
		return "", refusal(fmt.Errorf("%w: %s is not a project folder", ErrCopyOrigin, raw))
	}
	if dir == a.projectDir {
		return "", refusal(fmt.Errorf("%w: it is the project itself", ErrCopyOrigin))
	}
	mode, err := a.d.Files.Mode(dir)
	if err != nil || !mode.IsDir() {
		return "", refusal(fmt.Errorf("%w: %s is not a folder", ErrCopyOrigin, dir))
	}
	return dir, nil
}

// CopyCandidates lists what from offers: a project (as CopyOrigin gives it) or
// CopyFromGlobal. It only reads.
func (a *App) CopyCandidates(ctx context.Context, from string) (CopyListing, error) {
	if err := a.copyDeps(); err != nil {
		return CopyListing{}, err
	}
	m, err := a.v2(ctx)
	if err != nil {
		return CopyListing{}, err
	}
	origin, themes, err := a.readOrigin(ctx, from)
	if err != nil {
		return CopyListing{}, err
	}
	planner := a.copyPlanner(m)
	out := CopyListing{From: from, Unread: origin.Unread}
	for _, c := range origin.Candidates {
		row := CopyCandidate{Name: c.Name, Themes: themes[c.Name], Linked: c.Linked, LockEntry: c.Lock != nil, Warnings: slices.Clone(c.Warnings)}
		present, err := planner.Present(c.Name)
		switch {
		case err != nil:
			row.Unreadable = cause(err)
		default:
			row.Present = present
		}
		out.Candidates = append(out.Candidates, row)
	}
	return out, nil
}

// readOrigin reads the skills of from, and the themes of each by name.
func (a *App) readOrigin(ctx context.Context, from string) (projectcopy.Origin, map[string][]string, error) {
	themes := map[string][]string{}
	if from == CopyFromGlobal {
		o, err := a.readGlobalOrigin(ctx, themes)
		return o, themes, err
	}
	dir := normalizeProjectDir(a.d.Paths, from)
	if dir == "" || dir != filepath.Clean(from) || dir == a.projectDir {
		return projectcopy.Origin{}, nil, refusal(fmt.Errorf("%w: %s", ErrCopyOrigin, from))
	}
	o, err := projectcopy.ReadProjectOrigin(a.d.Project, a.d.OpenProjectLock(dir), dir)
	if err != nil {
		return projectcopy.Origin{}, nil, refusal(err)
	}
	for _, c := range o.Candidates {
		themes[c.Name] = InsightOfName(c.Name).Themes
	}
	return o, themes, nil
}

// readGlobalOrigin lists the user's global skills with a folder to copy. The
// lock entry of each one gives its provenance (docs/research/project-scope.md
// 4.4); a skill with none is copied as files.
func (a *App) readGlobalOrigin(ctx context.Context, themes map[string][]string) (projectcopy.Origin, error) {
	// skillhub never runs git for a copy: a clone cannot be described, so it is
	// left out and reported as unread (R6), never taken for a plain folder.
	res, err := inventory.ScanPartial(ctx, inventory.Deps{
		Paths: a.d.Paths, Agents: a.d.Agents, Dirs: a.d.Dirs, Files: a.d.Files,
		Lock: a.d.Lock, Git: noGit{}, HashDir: a.d.HashDir,
	}, nil)
	if err != nil {
		return projectcopy.Origin{}, fmt.Errorf("scan the skills: %w", err)
	}
	lock, err := a.d.Lock.Read()
	if err != nil {
		return projectcopy.Origin{}, refusal(fmt.Errorf("read the global lock: %w", err))
	}
	entries := map[string]domain.LockEntry{}
	for _, e := range lock.Entries {
		entries[e.Name] = e
	}
	user := a.userInsights()
	var out projectcopy.Origin
	for _, u := range res.Unread {
		out.Unread = append(out.Unread, u.Path)
	}
	seen := map[string]bool{}
	for _, s := range res.Skills {
		dir := skillDocumentDir(s)
		if dir == "" || seen[s.Name] {
			continue
		}
		seen[s.Name] = true
		c := projectcopy.Candidate{Name: s.Name, Dir: dir}
		if e, ok := entries[s.Name]; ok && s.Origin.Kind == domain.OriginLock {
			spec, code, extra := projectcopy.SpecFromEntry(e.Raw)
			c.Lock = spec
			if code != "" {
				c.Warnings = append(c.Warnings, code)
			}
			c.Warnings = append(c.Warnings, extra...)
		}
		out.Candidates = append(out.Candidates, c)
		themes[s.Name] = a.insightWith(s, user).Themes
	}
	slices.SortFunc(out.Candidates, func(x, y projectcopy.Candidate) int { return strings.Compare(x.Name, y.Name) })
	slices.Sort(out.Unread)
	return out, nil
}

// PlanCopy plans copying the named skills of from into the project.
func (a *App) PlanCopy(ctx context.Context, from string, names []string) (Proposal, error) {
	names = slices.Clone(names)
	slices.Sort(names)
	return a.Plan(ctx, Request{Action: ActionCopy, Copy: &CopyRequest{From: from, Names: slices.Compact(names)}})
}

// copyPlanner is the planner of copies into the project.
func (a *App) copyPlanner(m *manager) *projectcopy.Planner {
	return projectcopy.New(projectcopy.Deps{
		Paths: a.d.Paths, Engine: m.engine, Stage: a.d.StageSkill, Project: a.d.Project,
		Lock: a.d.ProjectLock, Files: a.d.Files, ProjectDir: a.projectDir,
	})
}

// stageKey is the name of the staging folder of a plan that stages copies
// (a copy, a restore of a missing skill): the same request in the same project
// is the same folder, so that planning it again gives the same plan identifier.
func (a *App) stageKey(request any) string {
	b, _ := json.Marshal(request)
	sum := sha256.Sum256(append([]byte(a.projectDir+"\x00"), b...))
	return hex.EncodeToString(sum[:])[:24]
}

// planCopy plans the copy of req.Copy. It stages the skills (the staged
// copies are what the user approves) and writes nothing in the project.
func (m *manager) planCopy(req Request) (Proposal, error) {
	cr := req.Copy
	a := m.a
	if cr == nil || len(cr.Names) == 0 {
		return Proposal{}, refusal(ErrNothingToCopy)
	}
	if err := a.copyDeps(); err != nil {
		return Proposal{}, err
	}
	// An interrupted operation owns the staging: refuse before touching it.
	if err := a.CheckPending(); err != nil {
		return Proposal{}, err
	}
	origin, _, err := a.readOrigin(m.ctx, cr.From)
	if err != nil {
		return Proposal{}, err
	}
	by := map[string]projectcopy.Candidate{}
	for _, c := range origin.Candidates {
		by[c.Name] = c
	}
	var srcs []projectcopy.Source
	for _, name := range cr.Names {
		c, ok := by[name]
		if !ok {
			return Proposal{}, refusal(fmt.Errorf("%w: %q", ErrCopyNotOffered, name))
		}
		srcs = append(srcs, c.Source())
	}
	planner := a.copyPlanner(m)
	for _, name := range cr.Names {
		// The planner refuses a folder or an entry that is there; a skill with
		// no provenance of its own could still meet an entry of that name.
		present, err := planner.Present(name)
		if err != nil {
			return Proposal{}, err
		}
		if present {
			return Proposal{}, refusal(fmt.Errorf("%w: %q", ErrAlreadyInProject, name))
		}
	}
	// No operation is pending, so no staged copy is in use: start from none.
	if _, err := a.clearCopyStaging(); err != nil {
		return Proposal{}, err
	}
	cp, err := planner.PlanKeyed(a.stageKey(*cr), srcs)
	if err != nil {
		if terr := a.tidyCopyStaging(); terr != nil {
			err = errors.Join(err, terr)
		}
		return Proposal{}, err
	}
	view := &CopyPreview{From: cr.From, Layout: string(cp.Preview.Layout), OtherAgentsNotLinked: cp.Preview.OtherAgentsNotLinked}
	addsEntries := false
	for _, s := range cp.Preview.Skills {
		view.Skills = append(view.Skills, CopySkillView{Name: s.Name, Folder: s.Folder, LockEntry: s.LockEntry, Linked: by[s.Name].Linked})
		addsEntries = addsEntries || s.LockEntry
	}
	if addsEntries {
		view.LockReformatted = a.projectLockReformatted()
	}
	for _, w := range cp.Preview.Warnings {
		view.Warnings = append(view.Warnings, CopyWarning{Skill: w.Skill, Code: w.Code})
	}
	return Proposal{PlanID: cp.ID, plan: cp.Plan, Copy: view, discard: a.stagedDiscard(cp)}, nil
}

// CopyPreview is a copy plan as the user reads it.
type CopyPreview struct {
	// From is CopyFromGlobal or the origin project.
	From string
	// Layout is "npx" or "inverted" (docs/design-v3.md 6.2b).
	Layout string
	Skills []CopySkillView
	// Warnings are about single skills.
	Warnings []CopyWarning
	// LockReformatted is true when the project lock exists in a format other
	// than the one npx skills writes (2 spaces, LF): adding an entry rewrites
	// the whole file in that format, with every existing entry unchanged.
	LockReformatted bool
	// OtherAgentsNotLinked is true: only .agents/skills and .claude/skills are
	// written, never the folders of other agents.
	OtherAgentsNotLinked bool
}

// CopySkillView is one skill of a copy plan.
type CopySkillView struct {
	Name, Folder string
	// LockEntry is true when the plan adds its entry to the project lock.
	LockEntry bool
	// Linked is true when the origin holds a link and real files are copied.
	Linked bool
}

// CopyWarning is a projectcopy.Warn* code about one skill.
type CopyWarning struct{ Skill, Code string }

// Discard removes the staged copies of a copy plan that is not going to be
// applied. It is safe to call it more than once and on any plan.
func (p Proposal) Discard() error {
	if p.discard == nil {
		return nil
	}
	return p.discard()
}

// stagedDiscard is the discard of a plan that staged copies: it removes them
// and then the staging levels left empty (tidyCopyStaging, which touches
// nothing while a record is pending). A copy plan and the restore of a missing
// skill discard the same way.
func (a *App) stagedDiscard(cp projectcopy.Plan) func() error {
	return func() error {
		if err := cp.Discard(); err != nil {
			return errors.Join(err, a.tidyCopyStaging())
		}
		return a.tidyCopyStaging()
	}
}

// clearCopyStaging removes every staged copy (StagingDir/copy-*) and then the
// empty levels, when no version 2 record is pending: then no operation owns
// any of them. It is the single place that does it: a plan about to stage,
// the failure of a copy that ran, and recover call it. It reports whether it
// removed anything.
func (a *App) clearCopyStaging() (bool, error) {
	if busy, err := a.ManagedPending(); err != nil || busy {
		return false, err
	}
	dir := a.d.Paths.StagingDir()
	real, err := a.realDir(dir)
	if err != nil {
		return false, err
	}
	found := false
	if real {
		entries, err := a.d.Dirs.Scan(dir)
		if err != nil {
			return false, stagingFailed("look into %s: %w", dir, err)
		}
		for _, e := range entries {
			if !strings.HasPrefix(e.Name, "copy-") {
				continue
			}
			if err := a.d.Files.RemoveTree(filepath.Join(dir, e.Name)); err != nil {
				return found, stagingFailed("discard the staged copy %s: %w", e.Name, err)
			}
			found = true
		}
	}
	return found, a.tidyCopyStaging()
}

// tidyCopyStaging removes the staging folder, and the cache folder above it,
// when nothing is left in them: a copy that was not applied leaves the home as
// it was. While a version 2 record is pending it touches nothing, as the staged
// copies may belong to it.
func (a *App) tidyCopyStaging() error {
	if busy, err := a.ManagedPending(); err != nil || busy {
		return err
	}
	for _, dir := range []string{a.d.Paths.StagingDir(), a.d.Paths.CacheDir()} {
		real, err := a.realDir(dir)
		if err != nil {
			return err
		}
		if !real {
			continue
		}
		entries, err := a.d.Dirs.Scan(dir)
		if err != nil {
			return stagingFailed("look into %s: %w", dir, err)
		}
		if len(entries) > 0 {
			return nil
		}
		if err := a.d.Paths.Check(dir); err != nil {
			return stagingFailed("remove the empty %s: %w", dir, err)
		}
		if err := os.Remove(dir); err != nil && !errors.Is(err, syscall.ENOTEMPTY) && !errors.Is(err, syscall.EEXIST) && !errors.Is(err, fs.ErrNotExist) {
			return stagingFailed("remove the empty %s: %w", dir, err)
		}
	}
	return nil
}

// errNoGit is why a clone cannot be described while copying.
var errNoGit = errors.New("skillhub does not run git to copy skills")

// noGit is the git port of the global scan of a copy: it runs nothing.
type noGit struct{}

func (noGit) Describe(context.Context, string) (ports.CloneStatus, error) {
	return ports.CloneStatus{}, errNoGit
}
func (noGit) Fetch(context.Context, string, string) error { return errNoGit }
func (noGit) IsAncestor(context.Context, string, string, string) (bool, error) {
	return false, errNoGit
}
func (noGit) FastForward(context.Context, string, string) error { return errNoGit }
func (noGit) TreeSHA(context.Context, string, string) (string, error) {
	return "", errNoGit
}

// projectLockReformatted reports whether writing the project lock changes its
// bytes beyond the entries added: the file exists and is not what the lock
// store would write back. A lock that cannot be read says nothing here; the
// plan refuses it elsewhere.
func (a *App) projectLockReformatted() bool {
	data, err := a.d.Files.ReadFile(a.d.Paths.ProjectLockFile(a.projectDir))
	if err != nil || len(data) == 0 {
		return false
	}
	doc, err := orderedjson.Parse(data)
	return err == nil && !bytes.Equal(doc.Bytes(), data)
}

// The layout and the warning codes a CopyPreview carries, re-exported so the
// entrypoints do not import the manage package.
const (
	CopyLayoutInverted = string(projectcopy.LayoutInverted)

	CopyWarnOriginLocal       = projectcopy.WarnOriginLocal
	CopyWarnOriginModified    = projectcopy.WarnOriginModified
	CopyWarnOriginIncomplete  = projectcopy.WarnOriginIncomplete
	CopyWarnOriginUnsupported = projectcopy.WarnOriginUnsupported
	CopyWarnRefDropped        = projectcopy.WarnRefDropped
	CopyWarnLockUnread        = projectcopy.WarnLockUnread
)
