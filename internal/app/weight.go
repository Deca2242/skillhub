package app

import (
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// SkillWeight is the estimated context weight of one skill under the general
// load rule (name and description always loaded; full SKILL.md on activation).
// AlwaysKnown and FullKnown are false when SKILL.md was not read; an unknown
// weight is never reported as zero.
type SkillWeight struct {
	ID           string
	AlwaysTokens int
	AlwaysKnown  bool
	FullTokens   int
	FullKnown    bool
}

// AgentWeight is the estimated always-loaded context weight seen by one
// detected agent. Provider skills are not measured because the inventory does
// not scan their contents.
type AgentWeight struct {
	Agent             string
	Skills            int
	IgnoredSkills     int
	AlwaysTokens      int
	ConfirmedRule     bool
	Approximate       bool // true when the agent sees distinct homonyms
	Unmeasured        int  // global skills seen whose SKILL.md was not read
	Indeterminate     int  // global skills whose visibility is indeterminate only
	ProjectSkills     int
	ProjectTokens     int
	ProjectUnmeasured int
}

// ContextWeights holds per-skill and per-agent context-weight estimates
// computed from already-loaded data. It holds no cross-agent total and no sum
// of full SKILL.md lengths.
type ContextWeights struct {
	Skills map[string]SkillWeight
	Agents []AgentWeight
}

// WeightInput gathers already-loaded read-only inputs for ComputeWeights.
type WeightInput struct {
	Skills        []domain.Skill
	Ignored       []IgnoredSkill
	ProjectSkills []ProjectSkillView
	Sightings     map[string][]Sighting
	Agents        []string
	Profiles      []domain.AgentProfile
	Unread        []ReadWarning
}

type weightEntry struct {
	skill   domain.Skill
	ignored bool
	unread  bool
}

// ComputeWeights calculates per-skill and per-agent context-weight estimates
// strictly from in-memory data without reading or writing disk.
func ComputeWeights(in WeightInput) ContextWeights {
	entries := make([]weightEntry, 0, len(in.Skills)+len(in.Ignored))
	seenSkills := make(map[string]bool, len(in.Skills)+len(in.Ignored))
	addSkill := func(s domain.Skill, ignored bool) {
		if seenSkills[s.ID] {
			return
		}
		seenSkills[s.ID] = true
		entries = append(entries, weightEntry{
			skill:   s,
			ignored: ignored,
			unread:  isSkillUnread(s, in.Unread),
		})
	}
	for _, s := range in.Skills {
		addSkill(s, false)
	}
	for _, ig := range in.Ignored {
		addSkill(ig.Skill, true)
	}

	generalRule := insight.RuleFor("")
	out := ContextWeights{
		Skills: make(map[string]SkillWeight, len(entries)),
	}
	for _, e := range entries {
		if e.unread {
			out.Skills[e.skill.ID] = SkillWeight{ID: e.skill.ID}
			continue
		}
		alwaysRunes := insight.AlwaysRunes(generalRule, e.skill.Name, e.skill.Description, "", e.skill.ModelInvocationOff)
		out.Skills[e.skill.ID] = SkillWeight{
			ID:           e.skill.ID,
			AlwaysTokens: insight.EstimateTokens(alwaysRunes),
			AlwaysKnown:  true,
			FullTokens:   insight.EstimateTokens(e.skill.SkillMDRunes),
			FullKnown:    true,
		}
	}

	agents := slices.Clone(in.Agents)
	slices.Sort(agents)
	agents = slices.Compact(agents)
	if len(agents) == 0 {
		return out
	}

	profiles := make(map[string]domain.AgentProfile, len(in.Profiles))
	for _, p := range in.Profiles {
		profiles[p.ID] = p
	}

	out.Agents = make([]AgentWeight, 0, len(agents))
	for _, agentID := range agents {
		rule := insight.RuleFor(agentID)
		aw := AgentWeight{
			Agent:         agentID,
			ConfirmedRule: rule.Confirmed,
		}
		var alwaysRunes int
		nameCount := make(map[string]int, len(entries))
		for _, e := range entries {
			entry, ok, indet := bestSightingForAgent(in.Sightings[e.skill.ID], agentID)
			if indet {
				aw.Indeterminate++
				continue
			}
			if !ok {
				continue
			}
			aw.Skills++
			if e.ignored {
				aw.IgnoredSkills++
			}
			if e.skill.Name != "" {
				nameCount[e.skill.Name]++
			}
			if e.unread {
				aw.Unmeasured++
				continue
			}
			alwaysRunes += insight.AlwaysRunes(rule, e.skill.Name, e.skill.Description, entry, e.skill.ModelInvocationOff)
		}
		for _, n := range nameCount {
			if n > 1 {
				// Distinct homonyms both count because it is unknown which one the agent loads.
				aw.Approximate = true
				break
			}
		}
		aw.AlwaysTokens = insight.EstimateTokens(alwaysRunes)

		if profile, ok := profiles[agentID]; ok {
			var projectRunes int
			seenProj := make(map[string]bool, len(in.ProjectSkills))
			for _, ps := range in.ProjectSkills {
				if ps.Root != "" && ps.ID == "project:"+ps.Root {
					continue
				}
				if ps.ID != "" && seenProj[ps.ID] {
					continue
				}
				projEntry, visible := projectEntryFor(ps, profile)
				if !visible {
					continue
				}
				if ps.ID != "" {
					seenProj[ps.ID] = true
				}
				aw.ProjectSkills++
				// ProjectSkillView does not carry a description.
				if rule.Description || (rule.Path && projEntry == "") {
					aw.ProjectUnmeasured++
					continue
				}
				projectRunes += insight.AlwaysRunes(rule, ps.Name, "", projEntry, false)
			}
			aw.ProjectTokens = insight.EstimateTokens(projectRunes)
		}

		out.Agents = append(out.Agents, aw)
	}
	return out
}

func isSkillUnread(s domain.Skill, unread []ReadWarning) bool {
	if s.SkillMDRunes <= 0 {
		return true
	}
	if len(unread) == 0 || len(s.Locations) == 0 {
		return false
	}
	primary := filepath.Clean(s.Locations[0].Path)
	skillMD := filepath.Join(primary, "SKILL.md")
	sep := string(filepath.Separator)
	for _, w := range unread {
		if w.Path == "" {
			continue
		}
		wp := filepath.Clean(w.Path)
		if wp == primary || wp == skillMD || strings.HasPrefix(primary, wp+sep) {
			return true
		}
	}
	return false
}

// bestSightingForAgent picks one sighting for harness so copies and links of
// the same skill count once, preferring direct, then link, then copy.
func bestSightingForAgent(sgs []Sighting, harness string) (entry string, ok bool, indeterminate bool) {
	const unset = 999
	bestRank := unset
	hasIndet := false
	for _, sg := range sgs {
		if sg.Harness != harness {
			continue
		}
		if sg.Kind == SightingIndeterminate {
			hasIndet = true
			continue
		}
		rank := sightingRank(sg.Kind)
		if rank < bestRank || (rank == bestRank && sg.Entry < entry) {
			bestRank = rank
			entry = sg.Entry
		}
	}
	if bestRank < unset {
		return entry, true, false
	}
	if hasIndet {
		return "", false, true
	}
	return "", false, false
}

func sightingRank(kind string) int {
	switch kind {
	case SightingDirect:
		return 0
	case SightingViaLink:
		return 1
	case SightingOwnCopy:
		return 2
	default:
		return 3
	}
}

func projectEntryFor(ps ProjectSkillView, ap domain.AgentProfile) (string, bool) {
	const universalRoot = ".agents/skills"
	if (ap.GlobalDir != "" && ps.Root == ap.GlobalDir) || (ps.Root == universalRoot && ap.ReadsUniversal) {
		return ps.Path, true
	}
	best := ""
	for _, link := range ps.Links {
		dir := path.Dir(link)
		if (ap.GlobalDir != "" && dir == ap.GlobalDir) || (dir == universalRoot && ap.ReadsUniversal) {
			if best == "" || link < best {
				best = link
			}
		}
	}
	if best == "" {
		return "", false
	}
	if ps.ProjectDir != "" {
		return filepath.Join(ps.ProjectDir, filepath.FromSlash(best)), true
	}
	return best, true
}
