package projectcopy

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// Candidate is a skill an origin offers to copy.
type Candidate struct {
	// Name is the lock key of the skill, or its folder name without an entry.
	Name string
	// Dir is the folder to copy. It may be a link: the copy takes the files it
	// leads to, never the link.
	Dir    string
	Linked bool
	// Lock is the provenance to write, nil when only the files are copied.
	Lock *LockSpec
	// Warnings are the codes of what is copied with less than the origin had.
	Warnings []string
}

// Source is the candidate as the planner takes it.
func (c Candidate) Source() Source {
	return Source{Dir: c.Dir, Name: c.Name, Lock: c.Lock, Warnings: slices.Clone(c.Warnings)}
}

// Origin is what reading an origin found.
type Origin struct {
	Candidates []Candidate
	// Unread are the places of the origin that could not be read: nothing is
	// offered from them.
	Unread []string
}

// entryFields are the keys of a lock entry that carry text.
type entryFields struct {
	Source          string `json:"source"`
	SourceType      string `json:"sourceType"`
	SourceURL       string `json:"sourceUrl"`
	Ref             string `json:"ref"`
	Commit          string `json:"commit"`
	SkillPath       string `json:"skillPath"`
	SkillName       string `json:"skillName"`
	ComputedHash    string `json:"computedHash"`
	SkillFolderHash string `json:"skillFolderHash"`
	WellKnownDigest string `json:"wellKnownDigest"`
}

// Keys a well-known and a download entry may carry to be copied as they are:
// anything else (a ref, a version, subagents) is provenance this copy cannot
// keep whole (docs/research/project-scope.md 4.2).
var (
	wellKnownKeys = []string{"source", "sourceUrl", "sourceType", "skillName", "computedHash", "wellKnownDigest", "skillFolderHash", "installedAt", "updatedAt"}
	downloadKeys  = []string{"source", "sourceUrl", "sourceType", "skillPath", "computedHash", "skillFolderHash", "installedAt", "updatedAt"}
)

// SpecFromEntry turns a lock entry of a project or of the global lock into the
// provenance to write in the destination lock (docs/research/project-scope.md
// 4.4 and 9.2). It returns a nil spec and the reason code when only the files
// are to be copied, and the extra warning codes of what is left out of a spec.
//
//   - github and git: copied without ref, installMode or subagents.
//   - local, node_modules and via: files only.
//   - well-known and download: copied only when every field they have is one
//     of theirs and they are complete; otherwise files only.
//   - anything else: files only.
func SpecFromEntry(raw []byte) (spec *LockSpec, code string, extra []string) {
	var keys map[string]json.RawMessage
	var f entryFields
	if json.Unmarshal(raw, &keys) != nil || json.Unmarshal(raw, &f) != nil {
		return nil, WarnOriginUnsupported, nil
	}
	if _, via := keys["via"]; via {
		return nil, WarnOriginLocal, nil
	}
	verified := LockSpec{OriginHash: f.ComputedHash, OriginTree: f.SkillFolderHash}
	if f.ComputedHash != "" {
		verified.OriginTree = ""
	}
	switch f.SourceType {
	case "local", "node_modules":
		return nil, WarnOriginLocal, nil
	case "github", "git":
		if f.Ref != "" {
			extra = append(extra, WarnRefDropped)
		}
		s := verified
		s.Source, s.SourceType, s.SkillPath, s.SkillName = f.Source, f.SourceType, f.SkillPath, f.SkillName
		if f.SourceType == "git" {
			s.SourceURL = f.SourceURL
		}
		if commitHex.MatchString(f.Commit) {
			s.Commit = f.Commit
		}
		if s.validate() != nil {
			return nil, WarnOriginIncomplete, nil
		}
		return unverifiable(s, extra)
	case "well-known", "download":
		allowed := wellKnownKeys
		if f.SourceType == "download" {
			allowed = downloadKeys
		}
		for k := range keys {
			if !slices.Contains(allowed, k) {
				return nil, WarnOriginIncomplete, nil
			}
		}
		s := verified
		s.Source, s.SourceType, s.SourceURL, s.SkillPath = f.Source, f.SourceType, f.SourceURL, f.SkillPath
		s.SkillName, s.WellKnownDigest = f.SkillName, f.WellKnownDigest
		if s.validate() != nil {
			return nil, WarnOriginIncomplete, nil
		}
		return unverifiable(s, extra)
	}
	return nil, WarnOriginUnsupported, nil
}

// unverifiable refuses a spec that recorded no hash to check the copy against:
// nothing proves the folder is what the entry describes.
func unverifiable(s LockSpec, extra []string) (*LockSpec, string, []string) {
	if s.OriginHash == "" && s.OriginTree == "" {
		return nil, WarnOriginModified, nil
	}
	return &s, "", extra
}

// ReadProjectOrigin lists the skills of another project: its byName folders in
// .agents/skills and .claude/skills, and the links that lead somewhere else,
// which are copied as byName files. Its lock gives the provenance; a lock that
// cannot be read leaves every skill as files only. It writes nothing.
func ReadProjectOrigin(proj Project, lock Lock, dir string) (Origin, error) {
	type found struct {
		path   string
		linked bool
	}
	byName := map[string]found{}
	var links []found
	var linkNames []string
	var out Origin
	err := proj.WalkProject(dir,
		func(_, root, name, path string) {
			// .agents/skills comes first in the walk: it wins over a second byName
			// copy of the same name.
			if prev, ok := byName[name]; ok && root != rootAgents && prev.path != "" {
				return
			}
			byName[name] = found{path: path}
		},
		func(root, name, path, reason string) {
			switch reason {
			case "unreadable", "unproven_scope":
				out.Unread = append(out.Unread, path)
			case "linked":
				if name != "" {
					links = append(links, found{path: path, linked: true})
					linkNames = append(linkNames, name)
				}
			}
		})
	if err != nil {
		return Origin{}, fmt.Errorf("%w: read the origin project: %w", ports.ErrScanIncomplete, err)
	}
	for i, l := range links {
		if _, ok := byName[linkNames[i]]; !ok {
			byName[linkNames[i]] = l
		}
	}

	entries, lockCode := map[string]domain.ProjectLockEntry{}, ""
	if lock != nil {
		pl, err := lock.Read()
		if err != nil || (pl.Version != 1 && pl.Version != 2) {
			lockCode, pl = WarnLockUnread, domain.ProjectLock{}
		}
		for _, e := range pl.Entries {
			f := SanitizeName(e.Name)
			if _, dup := entries[f]; !dup {
				entries[f] = e
			}
		}
	}
	for folder, f := range byName {
		c := Candidate{Name: folder, Dir: f.path, Linked: f.linked}
		if e, ok := entries[folder]; ok {
			c.Name = e.Name
			spec, code, extra := SpecFromEntry(e.Raw)
			c.Lock = spec
			if code != "" {
				c.Warnings = append(c.Warnings, code)
			}
			c.Warnings = append(c.Warnings, extra...)
		} else if lockCode != "" {
			c.Warnings = append(c.Warnings, lockCode)
		}
		out.Candidates = append(out.Candidates, c)
	}
	slices.SortFunc(out.Candidates, func(a, b Candidate) int { return strings.Compare(a.Name, b.Name) })
	slices.Sort(out.Unread)
	return out, nil
}

// Present reports whether name is already in the destination: a folder or a
// link in .agents/skills or .claude/skills, or a lock entry with that key. A
// place that cannot be read is an error, never "absent".
func (pl *Planner) Present(name string) (bool, error) {
	f := SanitizeName(name)
	// A skill is there under the folder name the copy would give it and under
	// the name it has in the origin (an existing «MySkill» or «My Tool» folder
	// is the same skill that would land as «myskill» or «my-tool»). The test is
	// exact on each name: a case-insensitive file system answers for itself
	// through the lookup, and a case-sensitive one keeps «MySkill» and
	// «myskill» apart, as it does for npx skills.
	names := []string{f}
	if name != f && name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`) {
		names = append(names, name)
	}
	for _, root := range []string{rootAgents, rootClaude} {
		for _, n := range names {
			err := pl.absent(root, n)
			if errors.Is(err, ErrAlreadyThere) {
				return true, nil
			}
			if err != nil {
				return false, err
			}
		}
	}
	lock, err := pl.d.Lock.Read()
	if err != nil {
		return false, fmt.Errorf("read the project lock: %w", err)
	}
	for _, e := range lock.Entries {
		if e.Name == name || SanitizeName(e.Name) == f {
			return true, nil
		}
	}
	return false, nil
}
