package inventory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// sameFileChecker is implemented by fs.FileOps.
type sameFileChecker interface {
	SameFile(a, b string) (bool, error)
}

const maxCloneWorkers = 6

// excludedDirs are provider folders that are never listed, as home-relative
// patterns (docs/design.md section 2). A scanned directory or entry at or
// below one of them is left out.
var excludedDirs = []string{
	".cursor/skills-cursor",
	".codex/skills/.system",
	".codex/.tmp",
	".codex/plugins",
	".claude/plugins",
	".claude/skills/synced",
	".gemini/antigravity-cli/brain/*/scratch",
}

// offDirName is the folder of the store where the user parks disabled skills
// by hand (local-inventory.md section 5).
const offDirName = "OFF"

// maxCloneDepth bounds how deep below a clone's root its skills are looked
// for: skills/<name>/SKILL.md is depth 2.
const maxCloneDepth = 4

// folder is one entry of a scanned directory that may be part of a skill.
type folder struct {
	entry   ports.DirEntry
	agentID string
	// order is the position of the scanned directory: the store first,
	// then the agents table.
	order int
}

func (f folder) broken() bool { return f.entry.Kind == ports.EntryBrokenLink }

func (f folder) kind() domain.LocationKind {
	switch f.entry.Kind {
	case ports.EntryBrokenLink:
		return domain.LocationBrokenLink
	case ports.EntrySymlink:
		return domain.LocationSymlink
	default:
		return domain.LocationReal
	}
}

// rank orders folders for picking a skill's main folder: a real folder, then
// a link, then a broken link.
func (f folder) rank() int {
	switch f.kind() {
	case domain.LocationReal:
		return 0
	case domain.LocationSymlink:
		return 1
	default:
		return 2
	}
}

func compareFolders(a, b folder) int {
	return cmp.Or(cmp.Compare(a.rank(), b.rank()), cmp.Compare(a.order, b.order), cmp.Compare(a.entry.Path, b.entry.Path))
}

// unit is every folder that resolves to the same real folder; a broken link
// is a unit of its own.
type unit struct {
	folders []folder
}

func (u *unit) best() folder { return slices.MinFunc(u.folders, compareFolders) }

func (u *unit) names() []string {
	var names []string
	for _, f := range u.folders {
		names = append(names, f.entry.Name)
		if f.entry.ResolvedPath != "" {
			names = append(names, filepath.Base(f.entry.ResolvedPath))
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// building is a skill being assembled.
type building struct {
	id     string
	name   string
	origin domain.Origin
	state  domain.State
	// primary is the skill's own folder; nil when it has none.
	primary *folder
	units   []*unit
	// lockHash is compared with the primary folder of an active lock skill.
	lockHash string
	clone    *ports.CloneStatus
	// localCommits is true for a clone whose HEAD has commits its origin
	// tracking branch does not.
	localCommits bool
}

type scan struct {
	deps                Deps
	ctx                 context.Context
	gentleManagesSkills bool

	units     []*unit
	unitByKey map[string]*unit
	// taken marks units a GitHub clone took, and clones of other hosts
	// without SKILL.md at their root, which are not skills.
	taken map[*unit]bool
	// lockUnits marks units that are the store folder of a lock entry.
	lockUnits map[*unit]bool
	// storeEntries are the kept entries of the store, by path.
	storeEntries map[string]folder
	off          map[string]folder
	// parking is the name of the parking folder of the store on disk, "" when
	// the volume reads OFF as a skill of that name.
	parking string
	skills  []*building

	hashes map[string]string

	// unread are the paths that could not be read; classifyClone's workers
	// add to it, so mu guards it.
	mu           sync.Mutex
	unread       []ports.Unreadable
	frontmatters map[string]frontmatter
}

func (s *scan) homeRel(p string) string {
	if rel, ok := s.deps.Paths.HomeRel(p); ok {
		return rel
	}
	return filepath.ToSlash(p)
}

func (s *scan) excluded(p string) bool {
	return excludedCheck(s.deps.Paths, p, foldname.VolumesFold, s.sameFileFn())
}

func (s *scan) sameFileFn() func(a, b string) (bool, error) {
	if s.deps.Files == nil {
		return nil
	}
	if sf, ok := s.deps.Files.(sameFileChecker); ok {
		return sf.SameFile
	}
	return nil
}

func (s *scan) isGitName(dir, name string) bool {
	return isGitEntry(s.deps.Paths, dir, name, foldname.VolumesFold, s.sameFileFn())
}

func isGitEntry(p paths.Paths, dir, name string, fold bool, sameFile func(a, b string) (bool, error)) bool {
	if name == ".git" {
		return true
	}
	if !foldname.IsGit(name) {
		return false
	}
	if fold {
		return true
	}
	if sameFile == nil {
		return false
	}
	cand := filepath.Join(dir, name)
	canon := filepath.Join(dir, ".git")
	if p.Home() != "" && (p.Check(cand) != nil || p.Check(canon) != nil) {
		return true
	}
	same, err := sameFile(cand, canon)
	return err != nil || same
}

func pathSegs(p string) []string {
	clean := filepath.ToSlash(filepath.Clean(p))
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" {
		return nil
	}
	return strings.Split(clean, "/")
}

func homeRelFold(home, p string, fold bool) (rel string, actualHome string, ok bool) {
	if !filepath.IsAbs(p) || !filepath.IsAbs(home) {
		return "", "", false
	}
	cleanHome := filepath.Clean(home)
	cleanP := filepath.Clean(p)
	if !fold {
		r, err := filepath.Rel(cleanHome, cleanP)
		if err != nil || !filepath.IsLocal(r) {
			return "", "", false
		}
		return filepath.ToSlash(r), cleanHome, true
	}
	hSegs := pathSegs(cleanHome)
	pSegs := pathSegs(cleanP)
	if len(pSegs) <= len(hSegs) {
		return "", "", false
	}
	for i := range hSegs {
		if foldname.Fold(hSegs[i]) != foldname.Fold(pSegs[i]) {
			return "", "", false
		}
	}
	actual := string(filepath.Separator) + filepath.Join(pSegs[:len(hSegs)]...)
	return strings.Join(pSegs[len(hSegs):], "/"), actual, true
}

func excludedMatch(rel string, fold bool) (matched bool, canonPrefix, candPrefix string) {
	segs := strings.Split(rel, "/")
	for _, pattern := range excludedDirs {
		pSegs := strings.Split(pattern, "/")
		n := len(pSegs)
		if len(segs) < n {
			continue
		}
		cand := strings.Join(segs[:n], "/")
		test := cand
		if fold {
			test = foldname.Fold(cand)
		}
		if ok, _ := path.Match(pattern, test); ok {
			canonSegs := make([]string, n)
			for i, ps := range pSegs {
				if ps == "*" {
					canonSegs[i] = segs[i]
				} else {
					canonSegs[i] = ps
				}
			}
			return true, strings.Join(canonSegs, "/"), cand
		}
	}
	return false, "", ""
}

func excludedCheck(p paths.Paths, target string, fold bool, sameFile func(a, b string) (bool, error)) bool {
	home := p.Home()
	if rel, _, ok := homeRelFold(home, target, false); ok {
		if matched, _, _ := excludedMatch(rel, false); matched {
			return true
		}
		matched, canonPrefix, candPrefix := excludedMatch(rel, true)
		if !matched {
			return false
		}
		if fold {
			return true
		}
		if sameFile == nil {
			return false
		}
		canonPath := filepath.Join(home, filepath.FromSlash(canonPrefix))
		candPath := filepath.Join(home, filepath.FromSlash(candPrefix))
		if p.Check(canonPath) != nil || p.Check(candPath) != nil {
			return true
		}
		same, err := sameFile(canonPath, candPath)
		return err != nil || same
	}
	// HOME itself may be spelled differently from what the disk reports.
	rel, actualHome, ok := homeRelFold(home, target, true)
	if !ok {
		return false
	}
	matched, canonPrefix, candPrefix := excludedMatch(rel, true)
	if !matched {
		return false
	}
	if fold {
		return true
	}
	if sameFile == nil {
		return false
	}
	canonPath := filepath.Join(home, filepath.FromSlash(canonPrefix))
	candPath := filepath.Join(actualHome, filepath.FromSlash(candPrefix))
	if p.Check(canonPath) != nil || p.Check(candPath) != nil {
		return true
	}
	same, err := sameFile(canonPath, candPath)
	return err != nil || same
}

// linksToProvider reports whether u is only links whose target is a provider
// folder: it is the provider's skill under another path, so it is left out
// like the folder itself, as the graph does. A lock entry keeps its folder
// (buildLockSkills), so the rule never hides one nor makes it missing.
func (s *scan) linksToProvider(u *unit) bool {
	best := u.best().entry
	return best.Kind == ports.EntrySymlink && s.excluded(best.ResolvedPath)
}

type scannedDir struct {
	path    string
	agentID string
}

func (s *scan) dirs() ([]scannedDir, error) {
	store := s.deps.Paths.StoreDir()
	out := []scannedDir{{path: store, agentID: domain.StoreAgentID}}
	seen := map[string]bool{store: true}
	for _, a := range s.deps.Agents {
		dir, err := s.deps.Paths.Join(filepath.FromSlash(a.GlobalDir))
		if err != nil {
			return nil, fmt.Errorf("agent %s: %w", a.ID, err)
		}
		if seen[dir] || s.excluded(dir) {
			continue
		}
		seen[dir] = true
		out = append(out, scannedDir{path: dir, agentID: a.ID})
	}
	return out, nil
}

// list scans dir; a directory that was checked not to exist has no entries.
// A directory or entries that could not be read are recorded in s.unread and
// the entries that were read are returned.
func (s *scan) list(dir string) ([]ports.DirEntry, error) {
	entries, err := s.deps.Dirs.Scan(dir)
	if errors.Is(err, iofs.ErrNotExist) {
		return nil, nil
	}
	if ie, ok := errors.AsType[*ports.IncompleteScanError](err); ok {
		for _, u := range ie.Unreadable {
			s.warn(u)
		}
		return entries, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan %s: %w", dir, err)
	}
	return entries, nil
}

// warn records a path that could not be read.
func (s *scan) warn(u ports.Unreadable) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unread = append(s.unread, u)
}

// unreadSorted is the unread paths, by path, each once.
func (s *scan) unreadSorted() []ports.Unreadable {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.unread)
	slices.SortStableFunc(out, func(a, b ports.Unreadable) int { return cmp.Compare(a.Path, b.Path) })
	return slices.CompactFunc(out, func(a, b ports.Unreadable) bool { return a.Path == b.Path })
}

// unreadError is a skill folder that could not be hashed.
type unreadError struct {
	path string
	err  error
}

func (e *unreadError) Error() string { return fmt.Sprintf("read %s: %v", e.path, e.err) }
func (e *unreadError) Unwrap() error { return e.err }

func isFolderKind(k ports.EntryKind) bool {
	return k == ports.EntryDir || k == ports.EntrySymlink
}

// collect scans every directory, groups the entries into units and turns
// GitHub clones into skills.
func (s *scan) collect() error {
	s.unitByKey = map[string]*unit{}
	s.taken = map[*unit]bool{}
	s.lockUnits = map[*unit]bool{}
	s.storeEntries = map[string]folder{}
	s.off = map[string]folder{}

	dirs, err := s.dirs()
	if err != nil {
		return err
	}
	s.parking = offDirName
	for order, dir := range dirs {
		entries, err := s.list(dir.path)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if dir.agentID == domain.StoreAgentID && e.Name != offDirName {
				switch {
				case IsParkingFolder(s.deps.Files, dir.path, e):
					s.parking = e.Name
				case e.HasSkillMD && isOffSpelling(s.deps.Files, dir.path, e.Name):
					s.parking = ""
				}
			}
			keep := e.Kind == ports.EntryBrokenLink || (isFolderKind(e.Kind) && (e.HasSkillMD || e.HasGit))
			if !keep || s.excluded(e.Path) {
				continue
			}
			f := folder{entry: e, agentID: dir.agentID, order: order}
			if dir.agentID == domain.StoreAgentID {
				s.storeEntries[e.Path] = f
			}
			s.addToUnit(f)
		}
	}

	var offEntries []ports.DirEntry
	if s.parking != "" {
		if offEntries, err = s.list(filepath.Join(s.deps.Paths.StoreDir(), s.parking)); err != nil {
			return err
		}
	}
	for _, e := range offEntries {
		if isFolderKind(e.Kind) && e.HasSkillMD {
			s.off[e.Name] = folder{entry: e, agentID: domain.StoreAgentID}
		}
	}

	if err := s.classifyClones(); err != nil {
		return err
	}
	return nil
}

func unitKey(f folder) string {
	if f.broken() {
		return "broken:" + f.entry.Path
	}
	return f.entry.ResolvedPath
}

func (s *scan) addToUnit(f folder) {
	key := unitKey(f)
	u, ok := s.unitByKey[key]
	if !ok {
		u = &unit{}
		s.unitByKey[key] = u
		s.units = append(s.units, u)
	}
	u.folders = append(u.folders, f)
}

type cloneClassification struct {
	unit   *unit
	taken  bool
	skills []*building
	err    error
}

func (s *scan) classifyClones() error {
	var targets []*unit
	for _, u := range s.units {
		root := u.best()
		if !root.broken() && root.entry.HasGit && !s.linksToProvider(u) {
			targets = append(targets, u)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	if len(targets) == 1 {
		res := s.classifyClone(s.ctx, targets[0])
		if res.err != nil {
			return res.err
		}
		if res.taken {
			s.taken[res.unit] = true
		}
		s.skills = append(s.skills, res.skills...)
		return nil
	}

	results := make([]cloneClassification, len(targets))
	workCtx, cancel := context.WithCancel(s.ctx)
	defer cancel()

	workers := min(maxCloneWorkers, len(targets))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, u := range targets {
		if err := workCtx.Err(); err != nil {
			results[i] = cloneClassification{unit: u, err: err}
			continue
		}
		select {
		case sem <- struct{}{}:
		case <-workCtx.Done():
			results[i] = cloneClassification{unit: u, err: workCtx.Err()}
			continue
		}
		wg.Add(1)
		go func(idx int, unitPtr *unit) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := workCtx.Err(); err != nil {
				results[idx] = cloneClassification{unit: unitPtr, err: err}
				return
			}
			res := s.classifyClone(workCtx, unitPtr)
			results[idx] = res
			if res.err != nil {
				cancel()
			}
		}(i, u)
	}
	wg.Wait()

	var firstErr, firstNonCancel error
	for _, res := range results {
		if res.err == nil {
			continue
		}
		if firstErr == nil {
			firstErr = res.err
		}
		if !errors.Is(res.err, context.Canceled) && firstNonCancel == nil {
			firstNonCancel = res.err
		}
	}
	if firstNonCancel != nil && s.ctx.Err() == nil {
		return firstNonCancel
	}
	if firstErr != nil {
		return firstErr
	}
	for _, res := range results {
		if res.taken {
			s.taken[res.unit] = true
		}
		s.skills = append(s.skills, res.skills...)
	}
	return nil
}

// classifyClone turns a unit holding a .git directory into skills when its
// origin is on GitHub. Any other repository is a plain folder, listed only
// when it holds SKILL.md at its root.
func (s *scan) classifyClone(ctx context.Context, u *unit) cloneClassification {
	root := u.best()
	if root.broken() || !root.entry.HasGit {
		return cloneClassification{unit: u}
	}
	status, err := s.deps.Git.Describe(ctx, root.entry.ResolvedPath)
	if err != nil {
		if ctx.Err() != nil {
			return cloneClassification{unit: u, err: fmt.Errorf("describe the clone %s: %w", root.entry.Path, err)}
		}
		// A clone git cannot describe is not decided: it is left out and
		// reported, so it is not taken for a plain folder.
		s.warn(ports.Unreadable{Path: root.entry.Path, Err: err})
		return cloneClassification{unit: u, taken: true}
	}
	if _, github := domain.GitHubRemoteRepo(status.Remote); !github {
		return cloneClassification{unit: u, taken: !root.entry.HasSkillMD}
	}
	found, err := s.cloneSkillDirs(root.entry)
	if err != nil {
		return cloneClassification{unit: u, taken: true, err: err}
	}
	localCommits := s.hasLocalCommits(ctx, root.entry.ResolvedPath, status)
	skills := make([]*building, 0, len(found))
	for _, e := range found {
		b := &building{
			id:   domain.GitID(s.homeRel(e.Path)),
			name: e.Name,
			origin: domain.Origin{Kind: domain.OriginGitClone, GitClone: &domain.GitCloneOrigin{
				Root:     root.entry.ResolvedPath,
				Remote:   status.Remote,
				Branch:   status.Branch,
				Upstream: status.Upstream,
				Head:     status.Head,
			}},
			state:        domain.StateUnchecked,
			clone:        &status,
			localCommits: localCommits,
		}
		if e.Path == root.entry.Path {
			b.primary = &root
			b.units = []*unit{u}
		} else {
			f := folder{entry: e, agentID: root.agentID, order: root.order}
			b.primary = &f
			b.units = []*unit{{folders: []folder{f}}}
		}
		skills = append(skills, b)
	}
	return cloneClassification{unit: u, taken: true, skills: skills}
}

// hasLocalCommits reports whether a clone's HEAD is not an ancestor of the
// origin branch it tracks: commits of the user's, or a history that diverged
// (docs/design.md section 7, "Skills modificadas localmente"). The scan never
// fetches, so the tracking branch stands for upstream; when git cannot tell,
// for instance because the tracking branch was never fetched, the clone is
// not marked here and the check decides.
func (s *scan) hasLocalCommits(ctx context.Context, root string, st ports.CloneStatus) bool {
	if st.Head == "" || st.Branch == "" || !strings.HasPrefix(st.Upstream, "origin/") {
		return false
	}
	ok, err := s.deps.Git.IsAncestor(ctx, root, st.Head, st.Upstream)
	return err == nil && !ok
}

// cloneSkillDirs finds the skill folders of a clone: its root when it holds
// SKILL.md, otherwise every folder holding one below it, without following
// links or entering .git.
func (s *scan) cloneSkillDirs(root ports.DirEntry) ([]ports.DirEntry, error) {
	if root.HasSkillMD {
		return []ports.DirEntry{root}, nil
	}
	var found []ports.DirEntry
	var walk func(dir string, depth int) error
	walk = func(dir string, depth int) error {
		entries, err := s.list(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if s.isGitName(dir, e.Name) || e.Kind != ports.EntryDir {
				continue
			}
			if e.HasSkillMD {
				found = append(found, e)
			} else if depth < maxCloneDepth {
				if err := walk(e.Path, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root.Path, 1); err != nil {
		return nil, err
	}
	return found, nil
}

// buildLockSkills makes one skill per lock entry. Its folder is the store
// folder named after the entry, through any link; when that is absent, the
// folder parked in OFF/ makes it disabled, and with neither it is missing.
func (s *scan) buildLockSkills(entries []domain.LockEntry) {
	store := s.deps.Paths.StoreDir()
	for _, e := range entries {
		b := &building{
			id:   domain.LockID(e.Name),
			name: e.Name,
			origin: domain.Origin{Kind: domain.OriginLock, Lock: &domain.LockOrigin{
				Source:     e.Source,
				SkillPath:  e.SkillPath,
				FolderHash: e.SkillFolderHash,
				Ref:        e.Ref,
			}},
			state: domain.StateMissing,
		}
		if f, ok := s.storeEntries[filepath.Join(store, e.Name)]; ok {
			// A unit a clone took is not this entry's folder. Two lock
			// entries may share one folder through a link; each lists it.
			if u := s.unitByKey[unitKey(f)]; !s.taken[u] {
				s.lockUnits[u] = true
				b.units = append(b.units, u)
				if !f.broken() {
					b.primary = &f
					b.state = domain.StateUnchecked
					b.lockHash = e.SkillFolderHash
				}
			}
		}
		if f, ok := s.off[e.Name]; ok {
			b.units = append(b.units, &unit{folders: []folder{f}})
			if b.primary == nil {
				b.primary = &f
				b.state = domain.StateDisabled
			}
		}
		if len(b.units) == 0 && (Unverified(s.unread, filepath.Join(store, e.Name)) ||
			Unverified(s.unread, filepath.Join(store, cmp.Or(s.parking, offDirName), e.Name))) {
			// The folder could be in a place that was not read: neither
			// present nor missing.
			b.state = domain.StateUnchecked
		}
		s.skills = append(s.skills, b)
	}
}

// aliases are every name of a skill's units other than its own.
func (b *building) aliases() []string {
	names := []string{}
	for _, u := range b.units {
		for _, n := range u.names() {
			if n != b.name {
				names = append(names, n)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// attachOriginless groups the remaining folders: a folder sharing a name
// with a lock skill joins it, otherwise one sharing a name with exactly one
// clone skill joins that; the rest group by name into skills without origin.
// gentle-ai copies and links to provider folders are left out here, so neither
// rule hides a lock entry.
func (s *scan) attachOriginless() error {
	byName := map[string]*building{}
	gitNames := map[string][]*building{}
	for _, b := range s.skills {
		switch b.origin.Kind {
		case domain.OriginLock:
			for _, n := range append([]string{b.name}, b.aliases()...) {
				if _, ok := byName[n]; !ok {
					byName[n] = b
				}
			}
		case domain.OriginGitClone:
			gitNames[b.name] = append(gitNames[b.name], b)
		}
	}
	for n, bs := range gitNames {
		if _, ok := byName[n]; !ok && len(bs) == 1 {
			byName[n] = bs[0]
		}
	}

	var rest []*unit
	for _, u := range s.units {
		if s.taken[u] || s.lockUnits[u] || s.linksToProvider(u) {
			continue
		}
		best := u.best()
		if !best.broken() && s.gentleManagesSkills {
			fm, err := s.frontmatter(best.entry.ResolvedPath)
			if ur, ok := errors.AsType[*unreadError](err); ok {
				// A folder whose SKILL.md cannot be read is not decided: it
				// is left out and reported.
				s.warn(ports.Unreadable{Path: best.entry.Path, Err: ur.err})
				continue
			}
			if err != nil {
				return err
			}
			if fm.author == gentleAuthor {
				continue
			}
		}
		rest = append(rest, u)
	}
	slices.SortFunc(rest, func(a, b *unit) int { return compareFolders(a.best(), b.best()) })

	noOrigin := map[string]*building{}
	for _, u := range rest {
		names := u.names()
		target := firstMatch(names, byName)
		if target == nil {
			target = firstMatch(names, noOrigin)
		}
		if target == nil {
			best := u.best()
			target = &building{
				id:      domain.DirID(s.homeRel(best.entry.Path)),
				name:    best.entry.Name,
				origin:  domain.Origin{Kind: domain.OriginNone},
				state:   domain.StateNoOrigin,
				primary: &best,
			}
			s.skills = append(s.skills, target)
		}
		target.units = append(target.units, u)
		if target.origin.Kind == domain.OriginNone {
			for _, n := range names {
				if _, ok := noOrigin[n]; !ok {
					noOrigin[n] = target
				}
			}
		}
	}
	return nil
}

func firstMatch(names []string, index map[string]*building) *building {
	for _, n := range names {
		if b, ok := index[n]; ok {
			return b
		}
	}
	return nil
}

func (s *scan) hash(dir string) (string, error) {
	if sha, ok := s.hashes[dir]; ok {
		return sha, nil
	}
	if err := s.deps.Paths.Check(dir); err != nil {
		return "", err
	}
	tree, err := s.deps.HashDir(dir)
	if err != nil {
		return "", &unreadError{path: dir, err: err}
	}
	s.hashes[dir] = tree.SHA
	return tree.SHA, nil
}

// finish turns a building into a Skill: locations with the main folder
// first, description, state and issues.
func (s *scan) finish(b *building) (domain.Skill, error) {
	var rest []folder
	seen := map[string]bool{}
	if b.primary != nil {
		seen[b.primary.entry.Path] = true
	}
	for _, u := range b.units {
		for _, f := range u.folders {
			if !seen[f.entry.Path] {
				seen[f.entry.Path] = true
				rest = append(rest, f)
			}
		}
	}
	slices.SortFunc(rest, func(x, y folder) int {
		return cmp.Or(cmp.Compare(x.order, y.order), cmp.Compare(x.entry.Path, y.entry.Path))
	})
	ordered := rest
	if b.primary != nil {
		ordered = append([]folder{*b.primary}, rest...)
	}

	skill := domain.Skill{
		ID:        b.id,
		Name:      b.name,
		Aliases:   b.aliases(),
		Origin:    b.origin,
		State:     b.state,
		Locations: []domain.Location{},
		Issues:    []domain.Issue{},
	}
	for _, f := range ordered {
		loc := domain.Location{Path: f.entry.Path, AgentID: f.agentID, Kind: f.kind()}
		if !f.broken() {
			sha, err := s.hash(f.entry.ResolvedPath)
			if ur, ok := errors.AsType[*unreadError](err); ok {
				return domain.Skill{}, &unreadError{path: f.entry.Path, err: ur.err}
			}
			if err != nil {
				return domain.Skill{}, err
			}
			loc.ContentTreeSHA = sha
		}
		skill.Locations = append(skill.Locations, loc)
	}

	var primarySHA, primaryDir string
	if b.primary != nil && !b.primary.broken() {
		primarySHA = skill.Locations[0].ContentTreeSHA
		primaryDir = b.primary.entry.ResolvedPath
		fm, err := s.frontmatter(primaryDir)
		if ur, ok := errors.AsType[*unreadError](err); ok {
			return domain.Skill{}, &unreadError{path: b.primary.entry.Path, err: ur.err}
		}
		if err != nil {
			return domain.Skill{}, err
		}
		skill.Description = fm.description
		skill.Headings = fm.headings
		skill.SkillMDRunes = fm.runes
		skill.ModelInvocationOff = fm.modelInvocationOff
	}
	skill.Issues = issues(b, ordered, skill.Locations, primaryDir, primarySHA)
	return skill, nil
}

// issues lists a skill's issues in the order the domain declares them.
func issues(b *building, ordered []folder, locs []domain.Location, primaryDir, primarySHA string) []domain.Issue {
	out := []domain.Issue{}
	locallyModified := (b.lockHash != "" && primarySHA != "" && primarySHA != b.lockHash) ||
		(b.clone != nil && (!b.clone.Clean || b.localCommits))
	if locallyModified {
		out = append(out, domain.IssueLocallyModified)
	}
	var duplicate, divergent, broken bool
	compared := map[string]bool{primaryDir: true}
	for i, f := range ordered {
		if f.broken() {
			broken = true
			continue
		}
		if primaryDir == "" || compared[f.entry.ResolvedPath] {
			continue
		}
		compared[f.entry.ResolvedPath] = true
		if locs[i].ContentTreeSHA == primarySHA {
			duplicate = true
		} else {
			divergent = true
		}
	}
	if duplicate {
		out = append(out, domain.IssueDuplicate)
	}
	if divergent {
		out = append(out, domain.IssueDivergentCopy)
	}
	if broken {
		out = append(out, domain.IssueBrokenLink)
	}
	if b.clone != nil && (b.clone.Branch == "" || !strings.HasPrefix(b.clone.Upstream, "origin/")) {
		out = append(out, domain.IssueUntrackedBranch)
	}
	return out
}
