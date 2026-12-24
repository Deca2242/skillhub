// Package graph builds the read-only identity and visibility graph of version
// 2 (docs/design-v2.md section 11, item 3): which folder is a skill's
// canonical one, its lock key, aliases, frontmatter name and profile, and
// which harnesses see it and how. Identity data (lock key, origin, state)
// comes from the inventory; every relation (folder, link, target) comes from
// what is observed in each harness's read roots. Two skills are never the
// same because of their name. It only reads.
package graph

import (
	"cmp"
	"errors"
	"fmt"
	iofs "io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

// sameFileChecker is implemented by fs.FileOps.
type sameFileChecker interface {
	SameFile(a, b string) (bool, error)
}

// DirLister lists the direct entries of a directory; ports.SkillDirScanner
// satisfies it.
type DirLister interface {
	Scan(dir string) ([]ports.DirEntry, error)
}

// FileReader reads files and modes; the FileOps adapter satisfies it.
type FileReader interface {
	ReadFile(path string) ([]byte, error)
	ReadRegularFile(path string, limit int64) ([]byte, error)
	// Mode does not follow a final symlink.
	Mode(path string) (iofs.FileMode, error)
	Exists(path string) (bool, error)
}

// LinkReader reads the text of a symlink; the LinkOps adapter satisfies it.
type LinkReader interface {
	Readlink(path string) (string, error)
}

// ErrMissingDependency reports Deps without something Build needs.
var ErrMissingDependency = errors.New("graph: missing dependency")

// Deps are what Build reads.
type Deps struct {
	Paths     paths.Paths
	Harnesses []data.Harness
	Profiles  []data.DiagnosticProfile
	// Inventory is the result of inventory.Scan, without an ignore list.
	Inventory []domain.Skill
	// Unread are the paths inventory.ScanPartial could not read; the graph
	// adds what it could not read itself.
	Unread []ports.Unreadable
	Dirs   DirLister
	Files  FileReader
	Links  LinkReader
	// HashDir hashes a folder on disk; nil means treehash.Dir.
	HashDir func(dir string) (treehash.Tree, error)
}

func (d Deps) validate() error {
	var missing []string
	if d.Paths.Home() == "" {
		missing = append(missing, "Paths")
	}
	if d.Dirs == nil {
		missing = append(missing, "Dirs")
	}
	if d.Files == nil {
		missing = append(missing, "Files")
	}
	if d.Links == nil {
		missing = append(missing, "Links")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %v", ErrMissingDependency, missing)
	}
	return nil
}

// Kind is how a harness sees a skill.
type Kind string

const (
	// Direct: the harness reads the canonical folder where it lives.
	Direct Kind = "direct"
	// ViaLink: through a symlink, in a harness known to follow links.
	ViaLink Kind = "link"
	// OwnCopy: a real folder of the skill other than the canonical one.
	OwnCopy Kind = "copy"
	// Indeterminate: the folder is in a read root whose depth, or whose
	// handling of links, is not verified.
	Indeterminate Kind = "indeterminate"
)

// Sighting is one way a harness, or a diagnostic profile, reaches a skill.
type Sighting struct {
	Harness string
	Kind    Kind
	// Entry is the path the harness finds, as listed.
	Entry string
}

// LinkStatus is where a symlink leads.
type LinkStatus string

const (
	LinkOK     LinkStatus = "ok"
	LinkBroken LinkStatus = "broken"
	LinkCycle  LinkStatus = "cycle"
	// LinkOutside: a hop leaves the known roots and is not followed.
	LinkOutside LinkStatus = "outside"
)

// Link is a symlink found in a read root.
type Link struct {
	Path string
	// Text is the content of the link, as written.
	Text string
	// Hops are the absolute lexical targets, one per link of the chain. A
	// relative text is resolved from the real directory holding its link, as
	// the kernel does, and a target below the real path of a known root is
	// written below that root, the way the roots are entered.
	Hops []string
	// Final is the last hop: the lexical target of a broken link.
	Final  string
	Status LinkStatus
	// Folder is the physical skill folder it reaches; empty when none.
	Folder string
	// Zone is the foreign zone of the skill folder it reaches; empty when that
	// folder is in Folder or there is none.
	Zone Zone
}

// Zone is why something is not a manageable skill.
type Zone string

const (
	ZoneNone Zone = ""
	// ZoneProvider is a folder S1 leaves out (inventory.Excluded).
	ZoneProvider Zone = "provider"
	// ZonePlugin is a folder holding .claude-plugin.
	ZonePlugin Zone = "plugin"
	// ZoneShared is gentle-ai's _shared folder.
	ZoneShared Zone = "shared"
	// ZoneGentle is a skill folder gentle-ai manages.
	ZoneGentle Zone = "gentle_ai"
	// ZoneFile is a loose file in a skills directory, such as OFF/README.md.
	ZoneFile Zone = "file"
	// ZoneProfile is a skill of a read-only diagnostic profile.
	ZoneProfile Zone = "diagnostic_profile"
)

// The folder names the graph sets apart by name alone.
const (
	sharedDirName = "_shared"
	gitDirName    = ".git"
)

// ReservedName reports whether the graph never lists a folder of that name as
// a skill: gentle-ai's _shared notes, git's own directory, and the manual
// OFF/ parking directory.
func ReservedName(name string) bool {
	return name == sharedDirName || name == gitDirName || name == inventory.OffDirName
}

// Boundary is something met while walking that is never a manageable skill.
type Boundary struct {
	Path string
	Zone Zone
}

// GitEvidence describes whether a skill folder has .git metadata at or
// around it, or whether Git observation was incomplete.
type GitEvidence uint8

const (
	// GitUnknown means Git evidence was not completely observed.
	GitUnknown GitEvidence = iota
	// GitNone means every observed path, resolved folder, relevant ancestor
	// (including configured roots), and bounded nested directory was observed
	// free of .git.
	GitNone
	// GitPresent means .git evidence (directory, marker file, or symlink) was
	// observed at the folder, an observed path, a relevant ancestor, or nested
	// inside the folder.
	GitPresent
)

// Folder is a physical skill folder, however many entries reach it.
type Folder struct {
	// Path is the folder with every link resolved.
	Path string
	// Entry is the first real (not linked) entry listing it, or the final
	// hop of a link when none was walked.
	Entry   string
	Name    string
	TreeSHA string
	// Profile is the diagnostic profile whose root holds it; empty otherwise.
	Profile string
	// Entries are every listed path that reaches it.
	Entries   []string
	Sightings []Sighting
	// Git reports whether .git evidence was observed at, above, or inside the folder.
	Git GitEvidence
}

// Skill is a node of the graph.
type Skill struct {
	ID string
	// LockKey is the key of its lock entry; empty without one.
	LockKey string
	Origin  domain.OriginKind
	State   domain.State
	// Canonical is the physical folder of the skill: the store folder of
	// its lock key or of its own, or a clone's folder. Empty when there is
	// none, as for copies found only outside the store.
	Canonical string
	// Folders are the canonical folder first, then every real folder with
	// identical content that is attributed to it.
	Folders []string
	// Aliases are the store entries, other than the canonical folder's own,
	// that are links resolving to it.
	Aliases []string
	// Name is the frontmatter name.
	Name    string
	Profile string
	Zone    Zone
	// SharedWith lists other skills claiming the same canonical folder.
	SharedWith []string
	Visibility []Sighting
}

// Graph is the whole read-only graph.
type Graph struct {
	// Home and Store are the home and the store, as lexical paths.
	Home  string
	Store string
	// Off is the parking folder of the store as the disk spells it; read it
	// through Parking.
	Off string
	// Harnesses are the detected harnesses, in table order.
	Harnesses []string
	Skills    []Skill
	Folders   []Folder
	Links     []Link
	Boundary  []Boundary
	// Unread are the directories and entries that could not be read, sorted
	// by path (docs/design-v3.md section 4). What is under them was not seen:
	// nothing may be decided from its absence.
	Unread []ports.Unreadable
}

// Parking is the parking folder of the store, OFF/ unless the volume keeps it
// under another case.
func (g Graph) Parking() string {
	return cmp.Or(g.Off, filepath.Join(g.Store, inventory.OffDirName))
}

// Unverified reports whether path is, or is inside, something that could not
// be read: whether its absence was never checked.
func (g Graph) Unverified(path string) bool { return inventory.Unverified(g.Unread, path) }

// LockFolderUnchecked reports whether nothing may be decided from the lock
// entry of key having no folder: one of the two places it could be in, the
// store entry of that name or the one in OFF/, was not read, or is or lies
// behind a link that leaves the known roots. Such a link is not followed, so
// what it leads to, if anything, was never looked at.
func (g Graph) LockFolderUnchecked(key string) bool {
	for _, p := range lockPlaces(g.Store, g.Parking(), key) {
		if g.Unverified(p) || slices.ContainsFunc(g.Links, func(l Link) bool {
			return l.Status == LinkOutside && within(p, l.Path)
		}) {
			return true
		}
	}
	return false
}

// LockFolderZone is the foreign zone holding the folder of the lock entry of
// key: the folder is there, in one of the two places it could be in or at the
// end of a link in one of them, but another tool manages it, so the graph
// gives the skill no Canonical. ZoneNone means no such folder was found.
func (g Graph) LockFolderZone(key string) Zone {
	for _, p := range lockPlaces(g.Store, g.Parking(), key) {
		if z := g.boundaryZone(p); z != ZoneNone {
			return z
		}
		i := slices.IndexFunc(g.Links, func(l Link) bool { return l.Path == p && l.Status == LinkOK })
		if i < 0 {
			continue
		}
		if z := g.Links[i].Zone; z != ZoneNone {
			return z
		}
		if z := g.boundaryZone(g.Links[i].Final); z != ZoneNone {
			return z
		}
	}
	return ZoneNone
}

// boundaryZone is the foreign zone path is, or is inside; a loose file is no
// zone.
func (g Graph) boundaryZone(path string) Zone {
	for _, b := range g.Boundary {
		if b.Zone != ZoneFile && within(path, b.Path) {
			return b.Zone
		}
	}
	return ZoneNone
}

// lockPlaces are the paths the folder of a lock key can be at: the store
// entry of that name, then the one parked in OFF/.
func lockPlaces(store, parking, key string) []string {
	return []string{filepath.Join(store, key), filepath.Join(parking, key)}
}

// Complete is nil when everything was read, and otherwise an error matching
// ports.ErrScanIncomplete that names what was not. Every planner that decides
// from what is, or is not, on disk calls it first.
func (g Graph) Complete() error {
	if len(g.Unread) == 0 {
		return nil
	}
	return &ports.IncompleteScanError{Dir: g.Home, Unreadable: g.Unread}
}

// maxWalk bounds every walk below a read root; only real directories are
// entered, so the walk itself cannot loop.
const maxWalk = 16

// maxHops bounds a link chain.
const maxHops = 40

type rawKind int

const (
	rawReal rawKind = iota
	rawLink
)

// observed is a skill folder entry found in a root.
type observed struct {
	entry  ports.DirEntry
	level  int
	kind   rawKind
	folder string
}

type builder struct {
	d          Deps
	ro         ports.FileOps
	store      string
	parking    string
	roots      []string
	gentle     bool
	walks      map[string][]observed
	folders    map[string]*Folder
	links      map[string]*Link
	boundary   map[string]Zone
	zoneByPath map[string]Zone
	gitHints   map[string]bool
	gitDirs    map[string]GitEvidence
	// realDirs caches the real path of each directory resolved, the known
	// roots among them.
	realDirs map[string]string
	// invHashes caches tree hashes already computed by inventory.Scan (and any
	// computed on demand during Build), keyed by cleaned path.
	invHashes map[string]string
	// unread are the paths that could not be read; the inventory's come first.
	unread []ports.Unreadable
	// frontmatters caches parsed SKILL.md frontmatter per cleaned directory path
	// so zone() and observe()/cloneFolder() never read the same file twice.
	frontmatters map[string]inventory.Frontmatter
}

// Build builds the graph.
func Build(d Deps) (Graph, error) {
	if err := d.validate(); err != nil {
		return Graph{}, err
	}
	if d.HashDir == nil {
		d.HashDir = treehash.Dir
	}
	invHashes := make(map[string]string, len(d.Inventory)*2)
	for _, inv := range d.Inventory {
		for _, loc := range inv.Locations {
			if loc.Kind == domain.LocationBrokenLink || loc.ContentTreeSHA == "" || loc.Path == "" {
				continue
			}
			invHashes[filepath.Clean(loc.Path)] = loc.ContentTreeSHA
		}
	}
	b := &builder{
		d: d, ro: readOnly{d.Files}, store: d.Paths.StoreDir(),
		walks: map[string][]observed{}, folders: map[string]*Folder{}, links: map[string]*Link{}, realDirs: map[string]string{},
		boundary: map[string]Zone{}, zoneByPath: map[string]Zone{},
		gitHints: map[string]bool{}, gitDirs: map[string]GitEvidence{},
		invHashes: invHashes, frontmatters: map[string]inventory.Frontmatter{},
		unread: slices.Clone(d.Unread),
	}
	var err error
	if b.gentle, err = inventory.GentleManagesSkills(b.ro, d.Paths.GentleAIStateFile()); err != nil {
		return Graph{}, err
	}
	if err := b.collectRoots(); err != nil {
		return Graph{}, err
	}
	for _, r := range b.roots {
		if err := b.walk(r, r, 1); err != nil {
			return Graph{}, err
		}
	}
	b.dedupeLinks()
	g := Graph{Home: d.Paths.Home(), Store: b.store, Off: b.parking, Unread: b.unreadSorted()}
	if g.Harnesses, err = b.sight(); err != nil {
		return Graph{}, err
	}
	if g.Skills, err = b.skills(); err != nil {
		return Graph{}, err
	}
	for _, f := range b.folders {
		f.Git = b.folderGit(f)
		g.Folders = append(g.Folders, *f)
	}
	slices.SortFunc(g.Folders, func(x, y Folder) int { return cmp.Compare(x.Path, y.Path) })
	for _, l := range b.links {
		g.Links = append(g.Links, *l)
	}
	slices.SortFunc(g.Links, func(x, y Link) int { return cmp.Compare(x.Path, y.Path) })
	for p, z := range b.boundary {
		g.Boundary = append(g.Boundary, Boundary{Path: p, Zone: z})
	}
	slices.SortFunc(g.Boundary, func(x, y Boundary) int { return cmp.Compare(x.Path, y.Path) })
	return g, nil
}

func (b *builder) abs(rel string) (string, error) {
	return b.d.Paths.Join(filepath.FromSlash(rel))
}

// collectRoots gathers every read root, link dir and profile root: the known
// roots links may be followed into.
func (b *builder) collectRoots() error {
	set := map[string]bool{b.store: true}
	add := func(rel string) error {
		p, err := b.abs(rel)
		if err != nil {
			return err
		}
		set[p] = true
		return nil
	}
	for _, h := range b.d.Harnesses {
		for _, r := range h.ReadRoots {
			if err := add(r.Dir); err != nil {
				return fmt.Errorf("harness %s: %w", h.ID, err)
			}
		}
		if h.LinkDir != "" {
			if err := add(h.LinkDir); err != nil {
				return fmt.Errorf("harness %s: %w", h.ID, err)
			}
		}
	}
	for _, p := range b.d.Profiles {
		for _, r := range p.ReadRoots {
			if err := add(r.Dir); err != nil {
				return fmt.Errorf("profile %s: %w", p.ID, err)
			}
		}
	}
	for p := range set {
		b.roots = append(b.roots, p)
		if _, err := b.realDir(p); err != nil {
			return err
		}
	}
	slices.Sort(b.roots)
	return nil
}

func within(p, root string) bool {
	return p == root || strings.HasPrefix(p, root+string(filepath.Separator))
}

func (b *builder) within(p, root string) bool {
	if within(p, root) {
		return true
	}
	if !foldname.VolumesFold {
		return false
	}
	return within(foldname.Path(p), foldname.Path(root))
}

func (b *builder) sameFileFn() func(a, b string) (bool, error) {
	if sf, ok := b.d.Files.(sameFileChecker); ok {
		return sf.SameFile
	}
	return nil
}

func (b *builder) excluded(p string) bool {
	return inventory.ExcludedOn(b.d.Paths, p, b.sameFileFn())
}

func (b *builder) isGitName(dir, name string) bool {
	return inventory.IsGitName(b.d.Paths, dir, name, b.sameFileFn())
}

// linkKey identifies a symlink on disk by its resolved parent directory and
// exact entry name. Names that match only after folding are merged by
// dedupeLinks solely when SameFile confirms they are the same entry.
func (b *builder) linkKey(p string) (string, error) {
	realParent, err := b.realDir(filepath.Dir(p))
	if err != nil {
		return "", err
	}
	return filepath.Join(realParent, filepath.Base(p)), nil
}

func (b *builder) symlinkCount(dir string) int {
	home := b.d.Paths.Home()
	count := 0
	for cur := filepath.Clean(dir); ; cur = filepath.Dir(cur) {
		if cur == home || !b.within(cur, home) {
			break
		}
		if b.d.Paths.Check(cur) == nil {
			if mode, err := b.d.Files.Mode(cur); err == nil && mode&iofs.ModeSymlink != 0 {
				count++
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
	}
	return count
}

func (b *builder) chooseLinkPath(paths []string) string {
	return slices.MinFunc(paths, func(a, c string) int {
		return cmp.Or(cmp.Compare(b.symlinkCount(filepath.Dir(a)), b.symlinkCount(filepath.Dir(c))), cmp.Compare(a, c))
	})
}

// dedupeLinks collapses symlink paths that reach the same physical link entry
// (e.g. when .gemini/skills is a symlink to ../.claude/skills) into one stable
// canonical path, rewriting walks and folder entries so every harness that
// sees the link is still reported under that single entry.
func (b *builder) dedupeLinks() {
	if len(b.links) < 2 {
		return
	}
	groups := make(map[string][]string, len(b.links))
	for p := range b.links {
		key, err := b.linkKey(p)
		if err != nil {
			// Its folder can no longer be resolved: it stands on its own, and
			// the engine still refuses a plan that touches one entry twice.
			key = p
		}
		groups[key] = append(groups[key], p)
	}
	// Two spellings of one folder merge only when SameFile confirms it, since
	// macOS also has volumes that tell case apart. The names come from
	// directory listings, so two different names are always two entries, even
	// when they are hard links to one symlink.
	if sameFile := b.sameFileFn(); sameFile != nil && len(groups) > 1 {
		byFold := make(map[string][]string, len(groups))
		for k := range groups {
			fk := foldname.Path(k)
			byFold[fk] = append(byFold[fk], k)
		}
		for _, keys := range byFold {
			if len(keys) < 2 {
				continue
			}
			slices.Sort(keys)
			for i := 0; i < len(keys); i++ {
				gi := groups[keys[i]]
				if len(gi) == 0 {
					continue
				}
				for j := i + 1; j < len(keys); j++ {
					gj := groups[keys[j]]
					if len(gj) == 0 {
						continue
					}
					if filepath.Base(keys[i]) != filepath.Base(keys[j]) {
						continue
					}
					if same, err := sameFile(filepath.Dir(keys[i]), filepath.Dir(keys[j])); err == nil && same {
						gi = append(gi, gj...)
						delete(groups, keys[j])
					}
				}
				groups[keys[i]] = gi
			}
		}
	}
	var canonOf map[string]string
	for _, ps := range groups {
		if len(ps) < 2 {
			continue
		}
		if canonOf == nil {
			canonOf = map[string]string{}
		}
		keep := b.chooseLinkPath(ps)
		for _, p := range ps {
			if p != keep {
				canonOf[p] = keep
				delete(b.links, p)
			}
		}
	}
	if len(canonOf) == 0 {
		return
	}
	for root, list := range b.walks {
		for i := range list {
			if list[i].kind != rawLink {
				continue
			}
			if keep, ok := canonOf[list[i].entry.Path]; ok {
				list[i].entry.Path = keep
			}
		}
		b.walks[root] = list
	}
	for _, f := range b.folders {
		if keep, ok := canonOf[f.Entry]; ok {
			f.Entry = keep
		}
		changed := false
		for i, ep := range f.Entries {
			if keep, ok := canonOf[ep]; ok {
				f.Entries[i] = keep
				changed = true
			}
		}
		if changed {
			slices.Sort(f.Entries)
			f.Entries = slices.Compact(f.Entries)
		}
	}
}

func (b *builder) known(p string) bool {
	return slices.ContainsFunc(b.roots, func(r string) bool { return within(p, r) })
}

// list scans dir. A directory checked not to exist has no entries; one that
// could not be read, or whose entries could not, keeps the entries that were
// read and is recorded in b.unread.
func (b *builder) list(dir string) ([]ports.DirEntry, error) {
	entries, err := b.d.Dirs.Scan(dir)
	if errors.Is(err, iofs.ErrNotExist) {
		return nil, nil
	}
	if ie, ok := errors.AsType[*ports.IncompleteScanError](err); ok {
		b.unread = append(b.unread, ie.Unreadable...)
		return entries, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan %s: %w", dir, err)
	}
	return entries, nil
}

func (b *builder) unreadSorted() []ports.Unreadable {
	out := slices.Clone(b.unread)
	slices.SortStableFunc(out, func(x, y ports.Unreadable) int { return cmp.Compare(x.Path, y.Path) })
	return slices.CompactFunc(out, func(x, y ports.Unreadable) bool { return x.Path == y.Path })
}

// walk records every skill folder, link and boundary below dir, a level
// below root.
func (b *builder) walk(root, dir string, level int) error {
	entries, err := b.list(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if b.excluded(e.Path) {
			b.boundary[e.Path] = ZoneProvider
			continue
		}
		switch e.Kind {
		case ports.EntryFile, ports.EntryOther:
			b.boundary[e.Path] = ZoneFile
		case ports.EntryBrokenLink, ports.EntrySymlink:
			l, err := b.link(e.Path)
			if err != nil {
				return err
			}
			if l.Status != LinkOK || !e.HasSkillMD {
				continue
			}
			if b.isGitName(filepath.Dir(l.Final), filepath.Base(l.Final)) {
				continue
			}
			zone, err := b.zone(e.ResolvedPath, "", filepath.Base(l.Final))
			if err != nil {
				if b.unreadSkip(err, e.Path) {
					continue
				}
				return err
			}
			if zone == ZoneNone && b.excluded(l.Final) {
				zone = ZoneProvider
			}
			if zone != ZoneNone {
				l.Zone = zone
				continue
			}
			if err := b.observe(root, e, level, rawLink, l.Final); err != nil {
				if b.unreadSkip(err, e.Path) {
					continue
				}
				return err
			}
			l.Folder = e.ResolvedPath
		case ports.EntryDir:
			if b.isGitName(dir, e.Name) {
				continue
			}
			zone, err := b.zone(e.Path, e.ResolvedPath, e.Name)
			if err != nil {
				if b.unreadSkip(err, e.Path) {
					continue
				}
				return err
			}
			if zone != ZoneNone {
				b.boundary[e.Path] = zone
				continue
			}
			if root == b.store && level == 1 && inventory.IsParkingFolder(b.d.Files, b.store, e) {
				b.parking = e.Path
			}
			if e.HasSkillMD && !(root == b.store && level == 1 && e.Name == inventory.OffDirName) {
				if err := b.observe(root, e, level, rawReal, e.Path); err != nil {
					if b.unreadSkip(err, e.Path) {
						continue
					}
					return err
				}
			} else if level < maxWalk {
				if err := b.walk(root, e.Path, level+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// zone tells whether the directory dir, named name, is a foreign zone.
func (b *builder) zone(dir, resolved, name string) (Zone, error) {
	if z, ok := b.zoneByPath[dir]; ok {
		return z, nil
	}
	z := ZoneNone
	switch {
	case name == sharedDirName:
		z = ZoneShared
	default:
		plugin, err := b.d.Files.Exists(filepath.Join(dir, ".claude-plugin"))
		if err != nil {
			return "", fmt.Errorf("look for .claude-plugin in %s: %w", dir, err)
		}
		if plugin {
			z = ZonePlugin
			break
		}
		if b.gentle {
			fm, err := b.readFrontmatter(dir, resolved)
			if err != nil {
				return "", err
			}
			if inventory.IsGentleAuthor(fm) {
				z = ZoneGentle
			}
		}
	}
	b.zoneByPath[dir] = z
	return z, nil
}

// errAlreadyUnread is the cause of a folder the graph does not read because
// the inventory could not.
var errAlreadyUnread = errors.New("the folder could not be read")

// unreadErr is a skill folder the graph could not read. It never fails Build:
// the folder is recorded in Graph.Unread and left out (docs/design-v3.md,
// rule R6).
type unreadErr struct {
	path string
	err  error
}

func (e *unreadErr) Error() string { return fmt.Sprintf("read %s: %v", e.path, e.err) }
func (e *unreadErr) Unwrap() error { return e.err }

// unreadSkip records err as an unread path, named path, and reports true when
// it is an unreadErr; any other error is for the caller to return.
func (b *builder) unreadSkip(err error, path string) bool {
	ue, ok := errors.AsType[*unreadErr](err)
	if !ok {
		return false
	}
	if errors.Is(ue.err, errAlreadyUnread) {
		return true
	}
	b.unread = append(b.unread, ports.Unreadable{Path: path, Err: ue.err})
	return true
}

func (b *builder) treeSHA(resolved string, paths ...string) (string, error) {
	cleanResolved := filepath.Clean(resolved)
	if sha, ok := b.invHashes[cleanResolved]; ok {
		return sha, nil
	}
	for _, p := range paths {
		if p == "" {
			continue
		}
		if sha, ok := b.invHashes[filepath.Clean(p)]; ok {
			b.invHashes[cleanResolved] = sha
			return sha, nil
		}
	}
	if inventory.Unverified(b.unread, resolved) {
		// The inventory already found this folder unreadable: do not hash it.
		return "", &unreadErr{path: resolved, err: errAlreadyUnread}
	}
	tree, err := b.d.HashDir(resolved)
	if err != nil {
		return "", &unreadErr{path: resolved, err: fmt.Errorf("hash %s: %w", resolved, err)}
	}
	b.invHashes[cleanResolved] = tree.SHA
	return tree.SHA, nil
}

func (b *builder) readFrontmatter(dir string, aliases ...string) (inventory.Frontmatter, error) {
	cleanDir := filepath.Clean(dir)
	if fm, ok := b.frontmatters[cleanDir]; ok {
		return fm, nil
	}
	for _, a := range aliases {
		if a == "" {
			continue
		}
		if fm, ok := b.frontmatters[filepath.Clean(a)]; ok {
			b.frontmatters[cleanDir] = fm
			return fm, nil
		}
	}
	if inventory.Unverified(b.unread, dir) {
		return inventory.Frontmatter{}, &unreadErr{path: dir, err: errAlreadyUnread}
	}
	fm, err := inventory.ReadFrontmatter(b.ro, dir)
	if err != nil {
		return inventory.Frontmatter{}, &unreadErr{path: dir, err: err}
	}
	b.frontmatters[cleanDir] = fm
	for _, a := range aliases {
		if a != "" {
			b.frontmatters[filepath.Clean(a)] = fm
		}
	}
	return fm, nil
}

// observe records a skill folder entry of root.
func (b *builder) observe(root string, e ports.DirEntry, level int, kind rawKind, lexical string) error {
	if e.HasGit {
		b.gitHints[e.ResolvedPath] = true
	}
	f, ok := b.folders[e.ResolvedPath]
	if !ok {
		if err := b.d.Paths.Check(e.ResolvedPath); err != nil {
			return err
		}
		sha, err := b.treeSHA(e.ResolvedPath, e.Path, lexical)
		if err != nil {
			return err
		}
		fm, err := b.readFrontmatter(e.ResolvedPath, e.Path, lexical)
		if err != nil {
			return err
		}
		f = &Folder{Path: e.ResolvedPath, Entry: lexical, Name: fm.Name, TreeSHA: sha}
		b.folders[e.ResolvedPath] = f
	}
	if kind == rawReal && f.Entry != e.Path && !b.isRealEntry(f) {
		f.Entry = e.Path
	}
	if !slices.Contains(f.Entries, e.Path) {
		f.Entries = append(f.Entries, e.Path)
		slices.Sort(f.Entries)
	}
	for _, p := range b.d.Profiles {
		for _, r := range p.ReadRoots {
			if pr, err := b.abs(r.Dir); err == nil && pr == root {
				f.Profile = p.ID
			}
		}
	}
	b.walks[root] = append(b.walks[root], observed{entry: e, level: level, kind: kind, folder: e.ResolvedPath})
	return nil
}

// isRealEntry reports whether the folder's Entry was set from a real entry.
func (b *builder) isRealEntry(f *Folder) bool {
	for _, obs := range b.walks {
		for _, o := range obs {
			if o.kind == rawReal && o.entry.Path == f.Entry {
				return true
			}
		}
	}
	return false
}

// realDir is the real path of the directory dir, every symlink resolved, as
// the scanner reports it for dir's entry in its parent. A dir the parent does
// not list is returned as it is.
func (b *builder) realDir(dir string) (string, error) {
	if r, ok := b.realDirs[dir]; ok {
		return r, nil
	}
	entries, err := b.list(filepath.Dir(dir))
	if err != nil {
		return "", err
	}
	r := dir
	i := slices.IndexFunc(entries, func(e ports.DirEntry) bool { return filepath.Clean(e.Path) == dir })
	if i >= 0 && entries[i].ResolvedPath != "" {
		r = filepath.Clean(entries[i].ResolvedPath)
	}
	b.realDirs[dir] = r
	return r, nil
}

// underRoot writes a path found below the real path of a known root, such as
// ~/dotfiles/a/claude/skills/x when ~/.claude is a symlink to
// ~/dotfiles/a/claude, below that root (~/.claude/skills/x), so containment
// and the targets shown use the paths the roots are entered by. Any other path
// is returned as it is.
func (b *builder) underRoot(p string) string {
	if b.known(p) {
		return p
	}
	best := ""
	for _, root := range b.roots {
		r := b.realDirs[root]
		if r == "" || r == root || !within(p, r) || len(r) <= len(b.realDirs[best]) {
			continue
		}
		best = root
	}
	if best == "" {
		return p
	}
	rel, err := filepath.Rel(b.realDirs[best], p)
	if err != nil {
		return p
	}
	return filepath.Join(best, rel)
}

// link resolves the symlink at path hop by hop, as the kernel does, never
// past the known roots.
func (b *builder) link(path string) (*Link, error) {
	if l, ok := b.links[path]; ok {
		return l, nil
	}
	l := &Link{Path: path, Status: LinkCycle}
	b.links[path] = l
	seen := map[string]bool{path: true}
	cur := path
	for range maxHops {
		text, err := b.d.Links.Readlink(cur)
		if err != nil {
			return nil, fmt.Errorf("read the link %s: %w", cur, err)
		}
		if cur == path {
			l.Text = text
		}
		next := filepath.FromSlash(text)
		if !filepath.IsAbs(next) {
			// The kernel resolves a relative text from the real directory
			// holding the link, not from the path it was reached by.
			dir, err := b.realDir(filepath.Dir(cur))
			if err != nil {
				return nil, err
			}
			next = filepath.Join(dir, next)
		}
		next = b.underRoot(filepath.Clean(next))
		l.Hops = append(l.Hops, next)
		l.Final = next
		if !b.known(next) {
			l.Status = LinkOutside
			return l, nil
		}
		if seen[next] {
			l.Status = LinkCycle
			return l, nil
		}
		seen[next] = true
		mode, err := b.d.Files.Mode(next)
		if errors.Is(err, iofs.ErrNotExist) {
			l.Status = LinkBroken
			return l, nil
		}
		if err != nil {
			return nil, fmt.Errorf("inspect %s: %w", next, err)
		}
		if mode&iofs.ModeSymlink == 0 {
			l.Status = LinkOK
			return l, nil
		}
		cur = next
	}
	return l, nil
}

// sight turns the walks into sightings for every detected harness and
// profile, and returns the detected harnesses.
func (b *builder) sight() ([]string, error) {
	var detected []string
	for _, h := range b.d.Harnesses {
		present, err := b.present(h)
		if err != nil {
			return nil, err
		}
		if !present {
			continue
		}
		detected = append(detected, h.ID)
		for _, r := range h.ReadRoots {
			if err := b.sightRoot(h.ID, r, h.FollowsLinks); err != nil {
				return nil, err
			}
		}
	}
	for _, p := range b.d.Profiles {
		for _, r := range p.ReadRoots {
			if err := b.sightRoot(p.ID, r, data.Yes); err != nil {
				return nil, err
			}
		}
	}
	for _, f := range b.folders {
		slices.SortFunc(f.Sightings, func(x, y Sighting) int {
			return cmp.Or(cmp.Compare(x.Harness, y.Harness), cmp.Compare(x.Entry, y.Entry))
		})
		f.Sightings = slices.Compact(f.Sightings)
	}
	return detected, nil
}

// present reports whether a directory of the harness other than the store
// exists. A harness whose only directory is the store cannot be detected.
func (b *builder) present(h data.Harness) (bool, error) {
	dirs := []string{h.LinkDir}
	for _, r := range h.ReadRoots {
		dirs = append(dirs, r.Dir)
	}
	for _, rel := range dirs {
		if rel == "" {
			continue
		}
		p, err := b.abs(rel)
		if err != nil {
			return false, err
		}
		if p == b.store {
			continue
		}
		ok, err := b.d.Files.Exists(p)
		if err != nil {
			return false, fmt.Errorf("look for %s: %w", p, err)
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// sightRoot adds who's sightings of the folders observed in root. The kind
// is provisional: Direct stands for a real entry until skills() knows the
// canonical folder.
func (b *builder) sightRoot(who string, r data.ReadRoot, follows data.Tri) error {
	root, err := b.abs(r.Dir)
	if err != nil {
		return err
	}
	for _, o := range b.walks[root] {
		if r.Depth > 0 && o.level > int(r.Depth) {
			continue
		}
		kind := Direct
		switch {
		case r.Depth == data.DepthUnknown:
			kind = Indeterminate
		case o.kind == rawLink && follows == data.Yes:
			kind = ViaLink
		case o.kind == rawLink && follows == data.No:
			continue
		case o.kind == rawLink:
			kind = Indeterminate
		}
		f := b.folders[o.folder]
		f.Sightings = append(f.Sightings, Sighting{Harness: who, Kind: kind, Entry: o.entry.Path})
	}
	return nil
}

// skills builds the nodes: inventory skills with a lock entry or a clone,
// then every folder no such skill claims, never grouped by name.
func (b *builder) skills() ([]Skill, error) {
	var out []*Skill
	claimed := map[string]bool{}
	for _, inv := range b.d.Inventory {
		s := &Skill{ID: inv.ID, Origin: inv.Origin.Kind, State: inv.State}
		switch inv.Origin.Kind {
		case domain.OriginLock:
			s.LockKey = inv.Name
			s.Canonical = b.lockFolder(inv.Name)
		case domain.OriginGitClone:
			if len(inv.Locations) == 0 {
				continue
			}
			canonical, zone, err := b.cloneFolder(inv.Locations[0].Path)
			if err != nil {
				return nil, err
			}
			s.Canonical, s.Zone = canonical, zone
		default:
			continue
		}
		if s.Canonical != "" {
			claimed[s.Canonical] = true
			s.Folders = []string{s.Canonical}
		}
		out = append(out, s)
	}

	var rest []*Folder
	for _, f := range b.sortedFolders() {
		if claimed[f.Path] {
			continue
		}
		switch {
		case f.Profile != "":
			out = append(out, &Skill{
				ID: domain.DirID(b.homeRel(f.Entry)), Origin: domain.OriginNone, State: domain.StateNoOrigin,
				Folders: []string{f.Path}, Profile: f.Profile, Zone: ZoneProfile,
			})
		case within(f.Entry, b.store):
			out = append(out, &Skill{
				ID: domain.DirID(b.homeRel(f.Entry)), Origin: domain.OriginNone, State: domain.StateNoOrigin,
				Canonical: f.Path, Folders: []string{f.Path},
			})
		default:
			rest = append(rest, f)
		}
	}

	// A folder outside the store with the content of exactly one canonical
	// folder is that skill's own copy; the others group by identical
	// content into skills without a canonical folder.
	bySHA := map[string][]*Skill{}
	for _, s := range out {
		if s.Canonical != "" && s.Zone == ZoneNone {
			if f, ok := b.folders[s.Canonical]; ok {
				bySHA[f.TreeSHA] = append(bySHA[f.TreeSHA], s)
			}
		}
	}
	groups := map[string]*Skill{}
	for _, f := range rest {
		if owners := bySHA[f.TreeSHA]; len(owners) == 1 {
			owners[0].Folders = append(owners[0].Folders, f.Path)
			continue
		}
		g, ok := groups[f.TreeSHA]
		if !ok {
			g = &Skill{ID: domain.DirID(b.homeRel(f.Entry)), Origin: domain.OriginNone, State: domain.StateNoOrigin}
			groups[f.TreeSHA] = g
			out = append(out, g)
		}
		g.Folders = append(g.Folders, f.Path)
	}

	byCanonical := map[string][]string{}
	for _, s := range out {
		if s.Canonical != "" {
			byCanonical[s.Canonical] = append(byCanonical[s.Canonical], s.ID)
		}
	}
	result := make([]Skill, 0, len(out))
	for _, s := range out {
		b.finish(s, byCanonical)
		result = append(result, *s)
	}
	slices.SortFunc(result, func(x, y Skill) int { return cmp.Compare(x.ID, y.ID) })
	return result, nil
}

func (b *builder) sortedFolders() []*Folder {
	out := make([]*Folder, 0, len(b.folders))
	for _, f := range b.folders {
		out = append(out, f)
	}
	slices.SortFunc(out, func(x, y *Folder) int { return cmp.Compare(x.Entry, y.Entry) })
	return out
}

func (b *builder) homeRel(p string) string {
	if rel, ok := b.d.Paths.HomeRel(p); ok {
		return rel
	}
	return filepath.ToSlash(p)
}

// lockFolder is the physical folder of a lock key: the store entry of that
// name, through any link, or else the folder parked in OFF/.
func (b *builder) lockFolder(key string) string {
	for _, want := range lockPlaces(b.store, Graph{Store: b.store, Off: b.parking}.Parking(), key) {
		for _, o := range b.walks[b.store] {
			if o.entry.Path == want {
				return o.folder
			}
		}
	}
	return ""
}

// cloneFolder resolves a clone skill's folder, which the inventory found
// through git, and tells whether it lies in a foreign zone.
func (b *builder) cloneFolder(path string) (string, Zone, error) {
	entries, err := b.list(filepath.Dir(path))
	if err != nil {
		return "", ZoneNone, err
	}
	i := slices.IndexFunc(entries, func(e ports.DirEntry) bool { return e.Path == path })
	if i < 0 || entries[i].ResolvedPath == "" {
		return "", ZoneNone, nil
	}
	resolved := entries[i].ResolvedPath
	if entries[i].HasGit {
		b.gitHints[resolved] = true
	}
	if _, ok := b.folders[resolved]; !ok {
		sha, err := b.treeSHA(resolved, path)
		if err != nil {
			if b.unreadSkip(err, path) {
				return "", ZoneNone, nil
			}
			return "", ZoneNone, err
		}
		fm, err := b.readFrontmatter(resolved, path)
		if err != nil {
			if b.unreadSkip(err, path) {
				return "", ZoneNone, nil
			}
			return "", ZoneNone, err
		}
		b.folders[resolved] = &Folder{
			Path:    resolved,
			Entry:   path,
			Name:    fm.Name,
			TreeSHA: sha,
			Entries: []string{path},
		}
	}
	if b.excluded(path) || b.excluded(resolved) {
		return resolved, ZoneProvider, nil
	}
	for dir := filepath.Dir(path); b.within(dir, b.d.Paths.Home()) && !b.sameHome(dir); dir = filepath.Dir(dir) {
		zone, err := b.zone(dir, "", filepath.Base(dir))
		if err != nil {
			if b.unreadSkip(err, dir) {
				continue
			}
			return "", ZoneNone, err
		}
		if zone == ZonePlugin || zone == ZoneShared {
			return resolved, zone, nil
		}
	}
	return resolved, ZoneNone, nil
}

// finish fills the name, aliases, shared claims and visibility of s.
func (b *builder) finish(s *Skill, byCanonical map[string][]string) {
	if len(s.Folders) > 0 {
		s.Name = b.folders[s.Folders[0]].Name
	}
	if s.Canonical != "" {
		for _, o := range b.walks[b.store] {
			if o.level == 1 && o.kind == rawLink && o.folder == s.Canonical {
				s.Aliases = append(s.Aliases, o.entry.Path)
			}
		}
		slices.Sort(s.Aliases)
		for _, id := range byCanonical[s.Canonical] {
			if id != s.ID {
				s.SharedWith = append(s.SharedWith, id)
			}
		}
	}
	for _, path := range s.Folders {
		for _, v := range b.folders[path].Sightings {
			if v.Kind == Direct && path != s.Canonical && s.Zone != ZoneProfile {
				v.Kind = OwnCopy
			}
			s.Visibility = append(s.Visibility, v)
		}
	}
	slices.SortFunc(s.Visibility, func(x, y Sighting) int {
		return cmp.Or(cmp.Compare(x.Harness, y.Harness), cmp.Compare(x.Entry, y.Entry))
	})
}

// folderGit evaluates .git evidence across f's observed entries, resolved
// folder, relevant ancestors (including configured roots), and bounded nested
// subdirectories, failing closed to GitUnknown when observation is incomplete.
func (b *builder) folderGit(f *Folder) GitEvidence {
	if b.gitHints[f.Path] {
		return GitPresent
	}
	incomplete := f.Path == "" || (f.Entry == "" && len(f.Entries) == 0)

	seen := map[string]bool{}
	candidates := make([]string, 0, len(f.Entries)+2)
	addCandidate := func(p string) {
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if !seen[clean] {
			seen[clean] = true
			candidates = append(candidates, clean)
		}
	}
	addCandidate(f.Path)
	addCandidate(f.Entry)
	for _, e := range f.Entries {
		addCandidate(e)
	}

	for _, p := range candidates {
		switch b.ancestorsGit(p) {
		case GitPresent:
			return GitPresent
		case GitUnknown:
			incomplete = true
		}
	}

	if f.Path != "" {
		switch b.nestedGit(f.Path, 0) {
		case GitPresent:
			return GitPresent
		case GitUnknown:
			incomplete = true
		}
	}

	if incomplete {
		return GitUnknown
	}
	return GitNone
}

func (b *builder) sameHome(dir string) bool {
	home := b.d.Paths.Home()
	return dir == home || (foldname.VolumesFold && foldname.Path(dir) == foldname.Path(home))
}

func (b *builder) ancestorsGit(p string) GitEvidence {
	home := b.d.Paths.Home()
	if !b.within(p, home) || b.sameHome(p) {
		if b.dirHasGit(p) == GitPresent {
			return GitPresent
		}
		return GitUnknown
	}
	incomplete := false
	for cur := p; b.within(cur, home) && !b.sameHome(cur); cur = filepath.Dir(cur) {
		switch b.dirHasGit(cur) {
		case GitPresent:
			return GitPresent
		case GitUnknown:
			incomplete = true
		}
		if r, ok := b.realDirs[cur]; ok && r != "" && r != cur {
			switch b.dirHasGit(r) {
			case GitPresent:
				return GitPresent
			case GitUnknown:
				incomplete = true
			}
		}
	}
	if incomplete {
		return GitUnknown
	}
	return GitNone
}

func (b *builder) dirHasGit(dir string) GitEvidence {
	if v, ok := b.gitDirs[dir]; ok {
		return v
	}
	exists, err := b.d.Files.Exists(filepath.Join(dir, gitDirName))
	if err != nil {
		b.gitDirs[dir] = GitUnknown
		return GitUnknown
	}
	v := GitNone
	if exists {
		v = GitPresent
	}
	b.gitDirs[dir] = v
	return v
}

func (b *builder) nestedGit(dir string, depth int) GitEvidence {
	if depth >= maxWalk {
		return GitUnknown
	}
	entries, err := b.d.Dirs.Scan(dir)
	if err != nil {
		return GitUnknown
	}
	incomplete := false
	for _, e := range entries {
		if b.isGitName(dir, e.Name) || e.HasGit {
			return GitPresent
		}
		if e.Kind == ports.EntryDir {
			switch b.nestedGit(e.Path, depth+1) {
			case GitPresent:
				return GitPresent
			case GitUnknown:
				incomplete = true
			}
		}
	}
	if incomplete {
		return GitUnknown
	}
	return GitNone
}

// errReadOnly is what readOnly answers to any write.
var errReadOnly = errors.New("graph: read-only access")

// readOnly lends a FileReader to the inventory helpers, which take a
// ports.FileOps: every write method fails without touching anything.
type readOnly struct{ FileReader }

func (readOnly) WriteFileAtomic(string, []byte, iofs.FileMode) error { return errReadOnly }
func (readOnly) Rename(string, string) error                         { return errReadOnly }
func (readOnly) CopyTree(string, string) error                       { return errReadOnly }
func (readOnly) RemoveTree(string) error                             { return errReadOnly }
func (readOnly) MkdirAll(string, iofs.FileMode) error                { return errReadOnly }
func (readOnly) Chmod(string, iofs.FileMode) error                   { return errReadOnly }
