package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/updates/risk"
)

// Capability identifies a behavioral capability detected in a skill tree.
type Capability string

const (
	CapNetwork        Capability = Capability(risk.CapNetwork)
	CapCommands       Capability = Capability(risk.CapCommands)
	CapScripts        Capability = Capability(risk.CapScripts)
	CapExecutables    Capability = Capability(risk.CapExecutables)
	CapSensitivePaths Capability = Capability(risk.CapSensitivePaths)
	CapCredentials    Capability = Capability(risk.CapCredentials)
	CapTools          Capability = Capability(risk.CapTools)
	CapInstructions   Capability = Capability(risk.CapInstructions)
)

// CapabilityState describes how a capability changed between before and after.
type CapabilityState string

const (
	CapabilityAppeared    CapabilityState = CapabilityState(risk.StateAppeared)
	CapabilityDisappeared CapabilityState = CapabilityState(risk.StateDisappeared)
	CapabilityChanged     CapabilityState = CapabilityState(risk.StateChanged)
	CapabilityKept        CapabilityState = CapabilityState(risk.StateKept)
)

// CapabilityEvidence locates a detected capability item within a skill tree.
// Line is 1-based for line-level findings and 0 for file-level findings.
type CapabilityEvidence struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
}

// CapabilityItem is one deduplicated capability entry.
type CapabilityItem struct {
	Capability Capability           `json:"capability"`
	Target     string               `json:"target"`
	Mention    bool                 `json:"mention,omitempty"`
	SHA        string               `json:"sha,omitempty"`
	Evidence   []CapabilityEvidence `json:"evidence,omitempty"`
}

// CapabilityChange summarizes the diff for one Capability across two profiles.
type CapabilityChange struct {
	Capability Capability       `json:"capability"`
	State      CapabilityState  `json:"state"`
	New        []CapabilityItem `json:"new,omitempty"`
	Removed    []CapabilityItem `json:"removed,omitempty"`
	Changed    []CapabilityItem `json:"changed,omitempty"`
	Kept       []CapabilityItem `json:"kept,omitempty"`
}

// CapabilityComparison holds the comparison between before and after profiles.
type CapabilityComparison struct {
	Changes           []CapabilityChange `json:"changes,omitempty"`
	Mentions          []CapabilityItem   `json:"mentions,omitempty"`
	UnanalyzedAdded   []string           `json:"unanalyzed_added,omitempty"`
	UnanalyzedRemoved []string           `json:"unanalyzed_removed,omitempty"`
	UnanalyzedKept    []string           `json:"unanalyzed_kept,omitempty"`
}

// Empty reports whether the comparison carries no changes, mentions, or
// unanalyzable files.
func (c CapabilityComparison) Empty() bool {
	return len(c.Changes) == 0 &&
		len(c.Mentions) == 0 &&
		len(c.UnanalyzedAdded) == 0 &&
		len(c.UnanalyzedRemoved) == 0 &&
		len(c.UnanalyzedKept) == 0
}

// SkillCapabilities is the capability comparison for one skill in a review.
type SkillCapabilities struct {
	// ID is the skill id (lock:<name> or git:<homeRel>).
	ID string `json:"id"`
	// Folder is the skill path relative to the clone root; empty for a lock
	// skill or a root skill.
	Folder     string               `json:"folder,omitempty"`
	Comparison CapabilityComparison `json:"comparison"`
}

// ReviewCapabilities is the read-only behavioral review of a pending update.
type ReviewCapabilities struct {
	CandidateID     string                `json:"candidate_id"`
	Target          string                `json:"target"`
	LocallyModified bool                  `json:"locally_modified,omitempty"`
	Skills          []SkillCapabilities   `json:"skills"`
	Outside         *CapabilityComparison `json:"outside,omitempty"`
}

// SkillProfile is the read-only behavioral profile of a prepared install skill.
type SkillProfile struct {
	ID         string           `json:"id"`
	Folder     string           `json:"folder,omitempty"`
	Items      []CapabilityItem `json:"items,omitempty"`
	Mentions   []CapabilityItem `json:"mentions,omitempty"`
	Unanalyzed []string         `json:"unanalyzed,omitempty"`
}

type capTree struct {
	files      map[string]risk.File
	unanalyzed map[string]struct{}
}

func newCapTree() capTree {
	return capTree{
		files:      make(map[string]risk.File),
		unanalyzed: make(map[string]struct{}),
	}
}

func (t *capTree) addUnanalyzed(rel string) {
	if rel != "" {
		t.unanalyzed[rel] = struct{}{}
	}
}

func (t capTree) allPaths() []string {
	seen := make(map[string]struct{}, len(t.files)+len(t.unanalyzed))
	for p := range t.files {
		seen[p] = struct{}{}
	}
	for p := range t.unanalyzed {
		seen[p] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// CapabilitiesForReview scans the full before and after trees of a pending
// update candidate and returns their behavioral capability comparison.
// It is strictly read-only and never downloads anything.
func (a *App) CapabilitiesForReview(ctx context.Context, candidateID string) (ReviewCapabilities, error) {
	if err := ctx.Err(); err != nil {
		return ReviewCapabilities{}, err
	}
	c, err := a.pendingCandidateByID(candidateID)
	if err != nil {
		return ReviewCapabilities{}, err
	}
	if c.StagedPath == "" {
		return ReviewCapabilities{}, fmt.Errorf("%s: %w", candidateID, ErrNoCandidate)
	}
	installed, err := a.installedFolder(c.Target)
	if err != nil {
		return ReviewCapabilities{}, err
	}

	locallyModified := slices.Contains(c.Labels, domain.LabelLocallyModified) || c.InstalledSHAAtStage != c.FromSHA
	if cloneRel, isClone := strings.CutPrefix(c.Target, domain.GitID("")); isClone {
		return a.cloneCapabilities(ctx, c, cloneRel, installed, locallyModified)
	}
	return a.lockCapabilities(ctx, c, installed, locallyModified)
}

func (a *App) pendingCandidateByID(id string) (domain.UpdateCandidate, error) {
	cands, err := a.upd.Candidates()
	if err != nil {
		return domain.UpdateCandidate{}, err
	}
	for _, c := range cands {
		if c.ID == id && c.State == domain.CandidatePending {
			return c, nil
		}
	}
	return domain.UpdateCandidate{}, fmt.Errorf("%s: %w", id, ErrNoCandidate)
}

func (a *App) lockCapabilities(ctx context.Context, c domain.UpdateCandidate, installed string, locallyModified bool) (ReviewCapabilities, error) {
	before, err := a.walkCapTree(ctx, installed)
	if err != nil {
		return ReviewCapabilities{}, fmt.Errorf("scan installed %s: %w", c.Target, err)
	}
	after, err := a.walkCapTree(ctx, c.StagedPath)
	if err != nil {
		return ReviewCapabilities{}, fmt.Errorf("scan staged %s: %w", c.Target, err)
	}
	comp := compareCapTrees(before, after)
	return ReviewCapabilities{
		CandidateID:     c.ID,
		Target:          c.Target,
		LocallyModified: locallyModified,
		Skills: []SkillCapabilities{
			{ID: c.Target, Folder: "", Comparison: comp},
		},
	}, nil
}

func (a *App) cloneCapabilities(ctx context.Context, c domain.UpdateCandidate, cloneRel, installed string, locallyModified bool) (ReviewCapabilities, error) {
	after, err := a.walkCapTree(ctx, c.StagedPath)
	if err != nil {
		return ReviewCapabilities{}, fmt.Errorf("scan staged clone %s: %w", c.Target, err)
	}
	before, err := a.cloneBeforeTree(ctx, c, installed, after)
	if err != nil {
		return ReviewCapabilities{}, fmt.Errorf("build before tree for clone %s: %w", c.Target, err)
	}

	allBefore := before.allPaths()
	allAfter := after.allPaths()
	skillDirs := capSkillFolders(allBefore, allAfter)

	res := ReviewCapabilities{
		CandidateID:     c.ID,
		Target:          c.Target,
		LocallyModified: locallyModified,
		Skills:          []SkillCapabilities{},
	}

	if len(skillDirs) == 0 {
		comp := compareCapTrees(before, after)
		hasRootSkill := slices.Contains(allBefore, "SKILL.md") || slices.Contains(allAfter, "SKILL.md")
		if hasRootSkill {
			res.Skills = append(res.Skills, SkillCapabilities{ID: c.Target, Folder: "", Comparison: comp})
		} else if !comp.Empty() {
			res.Outside = &comp
		}
		return res, nil
	}

	beforeGroups := groupCapTree(before, skillDirs)
	afterGroups := groupCapTree(after, skillDirs)

	// Sort skill folders lexicographically for stable output order.
	sortedDirs := slices.Clone(skillDirs)
	slices.Sort(sortedDirs)
	for _, dir := range sortedDirs {
		comp := compareCapTrees(beforeGroups[dir], afterGroups[dir])
		res.Skills = append(res.Skills, SkillCapabilities{
			ID:         domain.GitID(path.Join(cloneRel, dir)),
			Folder:     dir,
			Comparison: comp,
		})
	}

	outside := compareCapTrees(beforeGroups[""], afterGroups[""])
	if !outside.Empty() {
		res.Outside = &outside
	}
	return res, nil
}

// cloneBeforeTree builds the clone's "before" tree from unchanged staged files
// plus the old side of changed files read from the clone on disk. Files only
// in the clone (such as git-ignored files) never enter either side and never
// look disappeared (docs/design-v4.md section 1.2).
func (a *App) cloneBeforeTree(ctx context.Context, c domain.UpdateCandidate, installed string, after capTree) (capTree, error) {
	before := newCapTree()
	changed := make(map[string]domain.FileChange, len(c.FileChanges))
	for _, fc := range c.FileChanges {
		changed[fc.Path] = fc
	}

	for p, f := range after.files {
		if _, isChanged := changed[p]; !isChanged {
			before.files[p] = f
		}
	}
	for p := range after.unanalyzed {
		if _, isChanged := changed[p]; !isChanged {
			before.addUnanalyzed(p)
		}
	}

	for _, fc := range c.FileChanges {
		if err := ctx.Err(); err != nil {
			return capTree{}, err
		}
		if fc.Change == domain.ChangeAdded {
			continue
		}
		if fc.OldMode == symlinkMode {
			before.files[fc.Path] = risk.File{Path: fc.Path, Mode: symlinkMode}
			continue
		}
		abs := filepath.Join(installed, filepath.FromSlash(fc.Path))
		if err := a.addCapFile(abs, fc.Path, &before); err != nil {
			return capTree{}, err
		}
	}
	return before, nil
}

// RevisionCapabilities returns the behavioral profile ("what it brings") of
// each skill inside a prepared install revision. It is strictly read-only.
func (a *App) RevisionCapabilities(ctx context.Context, rev Revision) ([]SkillProfile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if rev.Prepared.StagedPath == "" {
		return nil, fmt.Errorf("%w: revision has no staged path", ErrInvalidRequest)
	}
	tree, err := a.walkCapTree(ctx, rev.Prepared.StagedPath)
	if err != nil {
		return nil, fmt.Errorf("scan revision %s: %w", rev.Key, err)
	}

	skillDirs := capSkillFolders(tree.allPaths())
	if len(skillDirs) == 0 {
		prof := scanCapGroup(tree, tree.allPaths())
		return []SkillProfile{toSkillProfile(rev.Key, "", prof)}, nil
	}

	groups := groupCapTree(tree, skillDirs)
	sortedDirs := slices.Clone(skillDirs)
	slices.Sort(sortedDirs)
	out := make([]SkillProfile, 0, len(sortedDirs)+1)
	for _, dir := range sortedDirs {
		g := groups[dir]
		out = append(out, toSkillProfile(path.Join(rev.Key, dir), dir, scanCapGroup(g, g.allPaths())))
	}
	if root := groups[""]; len(root.files) > 0 || len(root.unanalyzed) > 0 {
		out = append(out, toSkillProfile(rev.Key, "", scanCapGroup(root, root.allPaths())))
	}
	return out, nil
}

func (a *App) walkCapTree(ctx context.Context, root string) (capTree, error) {
	tree := newCapTree()
	if err := a.walkCapDir(ctx, root, "", &tree); err != nil {
		return capTree{}, err
	}
	return tree, nil
}

func (a *App) walkCapDir(ctx context.Context, dir, rel string, tree *capTree) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := a.d.Dirs.Scan(dir)
	var incomplete *ports.IncompleteScanError
	switch {
	case err == nil:
	case errors.As(err, &incomplete):
		for _, u := range incomplete.Unreadable {
			if rel == "" && filepath.Clean(u.Path) == filepath.Clean(dir) {
				// Nothing of this side can be read: comparing against an empty
				// tree would report every capability as new or gone.
				return err
			}
			uRel := rel
			if r, relErr := filepath.Rel(dir, u.Path); relErr == nil && r != "." && !strings.HasPrefix(r, "..") {
				uRel = joinCapRel(rel, filepath.ToSlash(r))
			}
			tree.addUnanalyzed(uRel)
		}
	default:
		return err
	}

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Name == ".git" {
			continue
		}
		entryRel := joinCapRel(rel, entry.Name)
		switch entry.Kind {
		case ports.EntryDir:
			if err := a.walkCapDir(ctx, entry.Path, entryRel, tree); err != nil {
				return err
			}
		case ports.EntrySymlink, ports.EntryBrokenLink:
			// Never follow symlinks inside a skill tree; record them as unanalyzed.
			tree.files[entryRel] = risk.File{Path: entryRel, Mode: symlinkMode}
		case ports.EntryFile:
			if err := a.addCapFile(entry.Path, entryRel, tree); err != nil {
				return err
			}
		default:
			tree.addUnanalyzed(entryRel)
		}
	}
	return nil
}

func (a *App) addCapFile(absPath, rel string, tree *capTree) error {
	mode, err := a.d.Files.Mode(absPath)
	if errors.Is(err, paths.ErrForbidden) {
		return err
	}
	if err != nil {
		tree.addUnanalyzed(rel)
		return nil
	}
	if mode&fs.ModeSymlink != 0 {
		tree.files[rel] = risk.File{Path: rel, Mode: symlinkMode}
		return nil
	}
	if !mode.IsRegular() {
		tree.addUnanalyzed(rel)
		return nil
	}

	data, err := a.d.Files.ReadRegularFile(absPath, risk.MaxScanFileSize)
	if errors.Is(err, paths.ErrForbidden) {
		return err
	}
	if err != nil {
		// ErrNotRegular, ErrFileTooLarge, and permission/I/O failures stay in
		// unanalyzed instead of aborting the review or being dropped (rule R6).
		if errors.Is(err, ports.ErrFileTooLarge) {
			// Keep mode metadata for oversized regular files so scripts and
			// executables match risk.Scan's handling without loading the body.
			tree.files[rel] = risk.File{Path: rel, Mode: gitFileMode(mode)}
		}
		tree.addUnanalyzed(rel)
		return nil
	}
	tree.files[rel] = risk.File{
		Path: rel,
		Mode: gitFileMode(mode),
		SHA:  treehash.BlobSHA(data),
		Data: data,
	}
	return nil
}

func joinCapRel(dir, name string) string {
	if dir == "" {
		return name
	}
	return path.Join(dir, name)
}

func gitFileMode(mode fs.FileMode) string {
	switch {
	case mode&fs.ModeSymlink != 0:
		return symlinkMode
	case mode&0o111 != 0:
		return string(treehash.ModeExecutable)
	default:
		return string(treehash.ModeFile)
	}
}

func compareCapTrees(before, after capTree) CapabilityComparison {
	known := unionPaths(before.allPaths(), after.allPaths())
	bp := scanCapGroup(before, known)
	ap := scanCapGroup(after, known)
	return convertComparison(risk.CompareProfiles(bp, ap))
}

func scanCapGroup(tree capTree, known []string) risk.Profile {
	files := make([]risk.File, 0, len(tree.files))
	for _, f := range tree.files {
		files = append(files, f)
	}
	prof := risk.ScanWithKnown(files, known)
	if len(tree.unanalyzed) == 0 {
		return prof
	}
	merged := make(map[string]struct{}, len(prof.Unanalyzed)+len(tree.unanalyzed))
	for _, p := range prof.Unanalyzed {
		merged[p] = struct{}{}
	}
	for p := range tree.unanalyzed {
		merged[p] = struct{}{}
	}
	out := make([]string, 0, len(merged))
	for p := range merged {
		out = append(out, p)
	}
	slices.Sort(out)
	prof.Unanalyzed = out
	return prof
}

func unionPaths(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	for _, p := range a {
		seen[p] = struct{}{}
	}
	for _, p := range b {
		seen[p] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// capSkillFolders lists directories holding a SKILL.md (excluding root "."),
// deepest first so nested skills capture their own files before parents.
func capSkillFolders(pathLists ...[]string) []string {
	var out []string
	for _, list := range pathLists {
		for _, p := range list {
			if path.Base(p) != "SKILL.md" {
				continue
			}
			if dir := path.Dir(p); dir != "." {
				out = append(out, dir)
			}
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.Count(b, "/"), strings.Count(a, "/")), strings.Compare(a, b))
	})
	return slices.Compact(out)
}

func capFolderOf(p string, skills []string) string {
	for _, dir := range skills {
		if strings.HasPrefix(p, dir+"/") {
			return dir
		}
	}
	return ""
}

func capRelTo(p, dir string) string {
	if dir == "" {
		return p
	}
	return strings.TrimPrefix(p, dir+"/")
}

func groupCapTree(tree capTree, skillDirs []string) map[string]capTree {
	groups := make(map[string]capTree, len(skillDirs)+1)
	get := func(dir string) capTree {
		g, ok := groups[dir]
		if !ok {
			g = newCapTree()
			groups[dir] = g
		}
		return g
	}
	for p, f := range tree.files {
		dir := capFolderOf(p, skillDirs)
		rel := capRelTo(p, dir)
		f.Path = rel
		g := get(dir)
		g.files[rel] = f
	}
	for p := range tree.unanalyzed {
		dir := capFolderOf(p, skillDirs)
		g := get(dir)
		g.addUnanalyzed(capRelTo(p, dir))
	}
	return groups
}

func convertComparison(c risk.Comparison) CapabilityComparison {
	changes := make([]CapabilityChange, 0, len(c.Changes))
	for _, ch := range c.Changes {
		changes = append(changes, CapabilityChange{
			Capability: Capability(ch.Capability),
			State:      CapabilityState(ch.State),
			New:        convertItems(ch.New),
			Removed:    convertItems(ch.Removed),
			Changed:    convertItems(ch.Changed),
			Kept:       convertItems(ch.Kept),
		})
	}
	return CapabilityComparison{
		Changes:           changes,
		Mentions:          convertItems(c.Mentions),
		UnanalyzedAdded:   slices.Clone(c.UnanalyzedAdded),
		UnanalyzedRemoved: slices.Clone(c.UnanalyzedRemoved),
		UnanalyzedKept:    slices.Clone(c.UnanalyzedKept),
	}
}

func toSkillProfile(id, folder string, p risk.Profile) SkillProfile {
	var items, mentions []CapabilityItem
	for _, it := range p.Items {
		conv := convertItem(it)
		if it.Mention {
			mentions = append(mentions, conv)
		} else {
			items = append(items, conv)
		}
	}
	return SkillProfile{
		ID:         id,
		Folder:     folder,
		Items:      items,
		Mentions:   mentions,
		Unanalyzed: slices.Clone(p.Unanalyzed),
	}
}

func convertItems(in []risk.Item) []CapabilityItem {
	if len(in) == 0 {
		return nil
	}
	out := make([]CapabilityItem, len(in))
	for i, it := range in {
		out[i] = convertItem(it)
	}
	return out
}

func convertItem(it risk.Item) CapabilityItem {
	ev := make([]CapabilityEvidence, len(it.Evidence))
	for i, e := range it.Evidence {
		ev[i] = CapabilityEvidence{Path: e.Path, Line: e.Line}
	}
	return CapabilityItem{
		Capability: Capability(it.Capability),
		Target:     it.Target,
		Mention:    it.Mention,
		SHA:        it.SHA,
		Evidence:   ev,
	}
}
