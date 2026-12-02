// Package projectcopy plans the copy of skills into a project
// (docs/design-v3.md 6.2b): it reads the destination, stages the sources,
// decides the layout and returns one engine plan that the user approves and
// the engine applies as a whole. It writes nothing in the project.
package projectcopy

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	iofs "io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

var (
	// ErrAlreadyThere means a folder, link or lock entry of the plan exists in
	// the destination. Nothing is ever overwritten.
	ErrAlreadyThere = errors.New("already in the destination project")
	// ErrDestinationUnusable means a skills root of the project is not a plain
	// folder (for example a link), so nothing can be placed in it.
	ErrDestinationUnusable = errors.New("the destination skills folder cannot be used")
	// ErrUnsupportedProvenance means a source's origin cannot be written in
	// the project lock the way npx skills writes it.
	ErrUnsupportedProvenance = errors.New("the origin of the skill cannot be written in the project lock")
	// ErrDuplicate means two skills of the plan share a folder or entry name.
	ErrDuplicate = errors.New("two skills of the plan share a name")
	// ErrSourceRejected means a source could not be staged: a link that leaves
	// its folder, an entry that is not a file, a size over the limit.
	ErrSourceRejected = errors.New("the skill cannot be copied safely")
)

// SourceError is ErrSourceRejected for one skill of the plan: it says which.
type SourceError struct {
	Skill string
	Err   error
}

func (e *SourceError) Error() string {
	return fmt.Sprintf("%v: stage %s: %v", ErrSourceRejected, e.Skill, e.Err)
}

func (e *SourceError) Unwrap() error { return e.Err }

func (e *SourceError) Is(target error) bool { return target == ErrSourceRejected }

// Layout is how a skill is laid out in the project.
type Layout string

const (
	// LayoutNpx is what npx skills add leaves: the folder in .agents/skills
	// and a link in .claude/skills.
	LayoutNpx Layout = "npx"
	// LayoutInverted is the reverse: the folder in .claude/skills and a link
	// in .agents/skills. Used only when the whole destination already is.
	LayoutInverted Layout = "inverted"
)

const (
	rootAgents = ".agents/skills"
	rootClaude = ".claude/skills"
)

// LockSpec is the origin of a skill, as the project lock records it.
type LockSpec struct {
	Source     string
	SourceType string // "github", "git", "well-known" or "download"
	SourceURL  string // git, well-known and download
	Commit     string // optional, 40 hex
	SkillPath  string // not for well-known
	// SkillName is the upstream name of a skill installed with --rename.
	SkillName string
	// WellKnownDigest is the digest a well-known entry records.
	WellKnownDigest string
	// OriginHash is the computedHash the origin's own lock recorded, and
	// OriginTree the git tree SHA its global lock recorded. When either is
	// set, the entry is written only if the staged copy still has that hash:
	// a copy the user changed after installing it no longer is what the
	// entry says (docs/research/project-scope.md 9.2, point 20).
	OriginHash string
	OriginTree string
}

// matches reports whether the staged copy is what the origin recorded; a
// spec with no recorded hash is not checked.
func (l LockSpec) matches(st Staged) bool {
	switch {
	case l.OriginHash != "":
		return l.OriginHash == st.ContentHash
	case l.OriginTree != "":
		return l.OriginTree == st.TreeSHA
	}
	return true
}

// Source is a skill to copy. Lock is nil for a skill with no known origin,
// which gets no lock entry. Warnings are the codes the reading of the origin
// found; they go to the preview.
type Source struct {
	Dir      string
	Name     string
	Lock     *LockSpec
	Warnings []string
}

// Staged is what staging a source returns.
type Staged struct {
	TreeSHA     string
	ContentHash string
}

// Project is the destination port: the engine's project operations plus the
// read-only scan.
type Project interface {
	engine.ProjectFS
	WalkProject(projectDir string, onSkill func(id, root, name, path string), onRejected func(root, name, path, reason string)) error
}

// Lock reads the project's skills-lock.json.
type Lock interface {
	Read() (domain.ProjectLock, error)
}

// Files is the part of the file port the planner uses on the staging area.
type Files interface {
	MkdirAll(path string, perm iofs.FileMode) error
	RemoveTree(path string) error
}

// Deps are the planner's collaborators.
type Deps struct {
	Paths      paths.Paths
	Engine     *engine.Engine
	Stage      func(srcDir, dstDir string) (Staged, error)
	Project    Project
	Lock       Lock
	Files      Files
	ProjectDir string
}

// Planner builds copy plans for one project.
type Planner struct{ d Deps }

// New returns a planner.
func New(d Deps) *Planner { return &Planner{d: d} }

// Preview is what the approval screen shows besides the steps.
type Preview struct {
	Layout Layout
	Skills []PreviewSkill
	// Warnings are about single skills, in the order of the skills.
	Warnings []Warning
	// OtherAgentsNotLinked is always true for now: only .agents/skills and
	// .claude/skills are written, never the folders of other agents.
	OtherAgentsNotLinked bool
}

// PreviewSkill is one skill of the plan.
type PreviewSkill struct {
	Name, Folder string
	LockEntry    bool
	// ContentHash is the computedHash of the staged copy (4.3), what a lock
	// entry of npx skills records for it.
	ContentHash string
}

// Warning codes: why a skill is copied without a lock entry, or with less
// than its origin had. The entry points say them in the user's language.
const (
	// WarnOriginLocal is a local, node_modules or via entry: only files.
	WarnOriginLocal = "origin-local"
	// WarnOriginModified is a folder that no longer has the hash its origin
	// recorded (or an origin that recorded none): only files.
	WarnOriginModified = "origin-modified"
	// WarnOriginIncomplete is a well-known or download entry whose
	// provenance is not complete: only files, and the lock cannot restore it.
	WarnOriginIncomplete = "origin-incomplete"
	// WarnOriginUnsupported is an origin type the project lock is not
	// written with here (gitlab, others): only files.
	WarnOriginUnsupported = "origin-unsupported"
	// WarnRefDropped is a ref the origin entry had: the copy never writes one.
	WarnRefDropped = "ref-dropped"
	// WarnLockUnread is an origin whose lock could not be read: only files.
	WarnLockUnread = "lock-unread"
)

// Warning is a code about one skill of the plan.
type Warning struct{ Skill, Code string }

// Plan is an engine plan with its preview and the staged copies it reads.
// Discard removes the copies once the plan is applied or abandoned.
type Plan struct {
	engine.Plan
	Preview Preview
	discard func() error
}

// Discard removes the staged copies. It is safe to call more than once.
func (p Plan) Discard() error {
	if p.discard == nil {
		return nil
	}
	return p.discard()
}

var (
	sanitizeRuns = regexp.MustCompile(`[^a-z0-9._]+`)
	sanitizeEdge = regexp.MustCompile(`^[.\-]+|[.\-]+$`)
	commitHex    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	keyHex       = regexp.MustCompile(`^[0-9a-f]{8,64}$`)
)

// SanitizeName is the folder name npx skills gives a skill.
func SanitizeName(name string) string {
	s := sanitizeRuns.ReplaceAllString(strings.ToLower(name), "-")
	s = sanitizeEdge.ReplaceAllString(s, "")
	if len(s) > 255 {
		s = s[:255]
	}
	if s == "" {
		return "unnamed-skill"
	}
	return s
}

// Plan builds the plan that copies srcs into the project. It reads the
// destination and stages the sources; on any error it leaves no staged copy
// and nothing in the project.
func (pl *Planner) Plan(srcs []Source) (Plan, error) { return pl.plan("copy", "", srcs) }

// PlanKeyed is Plan with a staging folder named by key, so that planning the
// same request again gives the same plan identifier: the folder the plan
// publishes from is part of it. A folder left by an earlier plan with the same
// key is replaced. key must be hexadecimal.
func (pl *Planner) PlanKeyed(key string, srcs []Source) (Plan, error) {
	return pl.PlanKeyedAs("copy", key, srcs)
}

// PlanKeyedAs is PlanKeyed with the action the journal records the operation
// under, such as "restore-missing". A source with no Lock adds no lock step:
// an entry the lock already has stays as it is.
func (pl *Planner) PlanKeyedAs(action, key string, srcs []Source) (Plan, error) {
	if !keyHex.MatchString(key) {
		return Plan{}, fmt.Errorf("the plan key %q is not hexadecimal", key)
	}
	return pl.plan(action, key, srcs)
}

func (pl *Planner) plan(action, key string, srcs []Source) (out Plan, err error) {
	if len(srcs) == 0 {
		return Plan{}, errors.New("nothing to copy")
	}
	folders, entries := map[string]bool{}, map[string]bool{}
	for _, s := range srcs {
		f := SanitizeName(s.Name)
		if folders[f] || (s.Lock != nil && entries[s.Name]) {
			return Plan{}, fmt.Errorf("%w: %q", ErrDuplicate, f)
		}
		folders[f] = true
		if s.Lock != nil {
			entries[s.Name] = true
			if err := s.Lock.validate(); err != nil {
				return Plan{}, fmt.Errorf("%w: %s: %w", ErrUnsupportedProvenance, s.Name, err)
			}
		}
	}

	layout, err := pl.scan()
	if err != nil {
		return Plan{}, err
	}
	realRoot, linkRoot := rootAgents, rootClaude
	if layout == LayoutInverted {
		realRoot, linkRoot = rootClaude, rootAgents
	}
	lock, err := pl.d.Lock.Read()
	if err != nil {
		return Plan{}, fmt.Errorf("read the project lock: %w", err)
	}
	for _, s := range srcs {
		if s.Lock == nil {
			continue
		}
		for _, e := range lock.Entries {
			if e.Name == s.Name {
				return Plan{}, fmt.Errorf("%w: the project lock has %q", ErrAlreadyThere, s.Name)
			}
		}
	}
	for _, s := range srcs {
		f := SanitizeName(s.Name)
		for _, root := range []string{realRoot, linkRoot} {
			if err := pl.absent(root, f); err != nil {
				return Plan{}, err
			}
		}
	}

	batchDir, err := pl.batchDir(key)
	if err != nil {
		return Plan{}, err
	}
	discard := func() error { return pl.d.Files.RemoveTree(batchDir) }
	defer func() {
		if err != nil {
			_ = discard()
		}
	}()

	meta := engine.Meta{Action: action, Batch: &engine.ProjectBatch{ProjectDir: pl.d.ProjectDir,
		Notes: []string{"Only " + rootAgents + " and " + rootClaude + " are written; the skills folders of other agents are not linked."}}}
	staged := make([]Staged, len(srcs))
	useLock := make([]bool, len(srcs))
	var warnings []Warning
	for i, s := range srcs {
		f := SanitizeName(s.Name)
		st, err := pl.d.Stage(s.Dir, filepath.Join(batchDir, f))
		if err != nil {
			return Plan{}, &SourceError{Skill: s.Name, Err: err}
		}
		staged[i] = st
		for _, code := range s.Warnings {
			warnings = append(warnings, Warning{Skill: s.Name, Code: code})
		}
		useLock[i] = s.Lock != nil
		if s.Lock != nil && !s.Lock.matches(st) {
			// A copy the user changed no longer is what its entry says.
			useLock[i] = false
			warnings = append(warnings, Warning{Skill: s.Name, Code: WarnOriginModified})
		}
		sk := engine.BatchSkill{Folder: f}
		if useLock[i] {
			sk.Entry = s.Name
		}
		meta.Batch.Skills = append(meta.Batch.Skills, sk)
	}

	b := pl.d.Engine.NewBuilder(meta)
	prev := Preview{Layout: layout, Warnings: warnings, OtherAgentsNotLinked: true}
	var raws []domain.RawEntry
	for i, s := range srcs {
		f := SanitizeName(s.Name)
		real := filepath.Join(pl.d.ProjectDir, filepath.FromSlash(realRoot), f)
		link := filepath.Join(pl.d.ProjectDir, filepath.FromSlash(linkRoot), f)
		if err := b.PublishTree(real, filepath.Join(batchDir, f), staged[i].TreeSHA); err != nil {
			return Plan{}, err
		}
		if err := b.Link(link, "../../"+realRoot+"/"+f); err != nil {
			return Plan{}, err
		}
		if useLock[i] {
			raws = append(raws, domain.RawEntry{Name: s.Name, Raw: s.Lock.raw(staged[i].ContentHash)})
		}
		prev.Skills = append(prev.Skills, PreviewSkill{Name: s.Name, Folder: f, LockEntry: useLock[i], ContentHash: staged[i].ContentHash})
	}
	if len(raws) > 0 {
		if err := b.ProjectLockAdd(raws); err != nil {
			return Plan{}, err
		}
	}
	p, err := b.Build()
	if err != nil {
		return Plan{}, err
	}
	return Plan{Plan: p, Preview: prev, discard: discard}, nil
}

func (l LockSpec) validate() error {
	switch l.SourceType {
	case "github":
	case "git":
		if l.SourceURL == "" {
			return errors.New("a git origin needs its URL")
		}
	case "well-known":
		if l.SourceURL == "" || l.WellKnownDigest == "" {
			return errors.New("a well-known origin needs its URL and digest")
		}
		if l.Source == "" || l.SkillPath != "" || l.Commit != "" {
			return errors.New("a well-known origin has a source and no skill path or commit")
		}
		return nil
	case "download":
		if l.SourceURL == "" {
			return errors.New("a download origin needs its URL")
		}
	default:
		return fmt.Errorf("origin type %q", l.SourceType)
	}
	if l.Source == "" || l.SkillPath == "" {
		return errors.New("source and skill path are required")
	}
	if l.Commit != "" && !commitHex.MatchString(l.Commit) {
		return errors.New("the commit is not a 40 character hash")
	}
	return nil
}

// raw is the entry as npx skills writes it, at depth zero; the project lock
// adapter indents it where it lands. There is never a ref.
func (l LockSpec) raw(contentHash string) []byte {
	q := func(s string) string {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(s)
		return strings.TrimSuffix(buf.String(), "\n")
	}
	lines := []string{"  \"source\": " + q(l.Source)}
	if l.SourceType != "github" {
		lines = append(lines, "  \"sourceUrl\": "+q(l.SourceURL))
	}
	if l.Commit != "" {
		lines = append(lines, "  \"commit\": "+q(l.Commit))
	}
	lines = append(lines, "  \"sourceType\": "+q(l.SourceType))
	if l.SkillPath != "" {
		lines = append(lines, "  \"skillPath\": "+q(l.SkillPath))
	}
	// A well-known entry has skillName before computedHash (wellKnownLockEntry),
	// the others after it (docs/research/project-scope.md 4.2).
	if l.SkillName != "" && l.SourceType == "well-known" {
		lines = append(lines, "  \"skillName\": "+q(l.SkillName))
	}
	lines = append(lines, "  \"computedHash\": "+q(contentHash))
	if l.SkillName != "" && l.SourceType != "well-known" {
		lines = append(lines, "  \"skillName\": "+q(l.SkillName))
	}
	if l.WellKnownDigest != "" {
		lines = append(lines, "  \"wellKnownDigest\": "+q(l.WellKnownDigest))
	}
	return []byte("{\n" + strings.Join(lines, ",\n") + "\n}")
}

func (pl *Planner) batchDir(key string) (string, error) {
	if key == "" {
		var id [6]byte
		if _, err := rand.Read(id[:]); err != nil {
			return "", err
		}
		key = hex.EncodeToString(id[:])
	}
	dir := filepath.Join(pl.d.Paths.StagingDir(), "copy-"+key)
	// A folder an earlier plan with the same key left is never the copy this
	// plan stages: start from nothing.
	if err := pl.d.Files.RemoveTree(dir); err != nil {
		return "", fmt.Errorf("clear the staging folder: %w", err)
	}
	if err := pl.d.Files.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create the staging folder: %w", err)
	}
	return dir, nil
}

// absent proves that root/name is neither a folder nor a link: an unreadable
// place is never taken for an absent one.
func (pl *Planner) absent(root, name string) error {
	dir := pl.d.ProjectDir
	unread := func(err error) error {
		return fmt.Errorf("%w: look at %s/%s: %w", ports.ErrScanIncomplete, root, name, err)
	}
	exists, _, _, err := pl.d.Project.ObserveLink(dir, root, name)
	if err != nil {
		return unread(err)
	}
	if exists {
		return fmt.Errorf("%w: %s/%s", ErrAlreadyThere, root, name)
	}
	exists, _, _, err = pl.d.Project.ObserveSkill(dir, root, name)
	if err != nil {
		return unread(err)
	}
	if exists {
		return fmt.Errorf("%w: %s/%s", ErrAlreadyThere, root, name)
	}
	return nil
}

// scan reads the destination and decides the layout. Anything it cannot read
// blocks the plan.
func (pl *Planner) scan() (Layout, error) {
	links := map[string]bool{} // linked entries in .agents/skills
	realAgents, realClaude := map[string]bool{}, map[string]bool{}
	var bad error
	err := pl.d.Project.WalkProject(pl.d.ProjectDir,
		func(_, root, name, _ string) {
			if root == rootAgents {
				realAgents[name] = true
			} else {
				realClaude[name] = true
			}
		},
		func(root, name, path, reason string) {
			switch reason {
			case "unreadable", "unproven_scope":
				if bad == nil {
					bad = fmt.Errorf("%w: %s (%s)", ports.ErrScanIncomplete, path, reason)
				}
			case "linked":
				if name == "" {
					if bad == nil {
						bad = fmt.Errorf("%w: %s is a link", ErrDestinationUnusable, path)
					}
				} else if root == rootAgents {
					links[name] = true
				}
			case "not_dir":
				if name == "" && bad == nil {
					bad = fmt.Errorf("%w: %s is not a folder", ErrDestinationUnusable, path)
				}
			}
		})
	if err != nil {
		return "", fmt.Errorf("%w: scan the project: %w", ports.ErrScanIncomplete, err)
	}
	if bad != nil {
		return "", bad
	}
	if len(realAgents) == 0 && len(realClaude) > 0 {
		inverted := true
		for n := range realClaude {
			if !links[n] {
				inverted = false
			}
		}
		if inverted {
			return LayoutInverted, nil
		}
	}
	return LayoutNpx, nil
}
