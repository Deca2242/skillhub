package app

import (
	"slices"

	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// SimilarPair is two active global skills whose purpose overlaps and that at
// least one detected agent sees at the same time. It is informational only and
// never proposes removing a skill.
type SimilarPair struct {
	A      string
	B      string
	Score  float64
	Shared []string
	Agents []string
}

// FindSimilar runs insight.Similar on the given active global skills and keeps
// only pairs seen simultaneously (without indeterminate visibility) by at
// least one agent. Callers must exclude ignored skills from skills.
func FindSimilar(skills []domain.Skill, sightings map[string][]Sighting) []SimilarPair {
	if len(skills) < 2 || len(sightings) == 0 {
		return nil
	}

	docs := make([]insight.Doc, 0, len(skills))
	visible := make(map[string][]string, len(skills))
	for _, s := range skills {
		docs = append(docs, insight.Doc{
			ID:          s.ID,
			Name:        s.Name,
			Description: s.Description,
		})
		visible[s.ID] = confirmedHarnesses(sightings[s.ID])
	}

	pairs := insight.Similar(docs)
	if len(pairs) == 0 {
		return nil
	}

	var out []SimilarPair
	for _, p := range pairs {
		common := commonAgents(visible[p.A], visible[p.B])
		if len(common) == 0 {
			continue
		}
		out = append(out, SimilarPair{
			A:      p.A,
			B:      p.B,
			Score:  p.Score,
			Shared: slices.Clone(p.Shared),
			Agents: common,
		})
	}
	return out
}

func confirmedHarnesses(sgs []Sighting) []string {
	if len(sgs) == 0 {
		return nil
	}
	out := make([]string, 0, len(sgs))
	for _, sg := range sgs {
		if sg.Kind != SightingIndeterminate && sg.Harness != "" {
			out = append(out, sg.Harness)
		}
	}
	if len(out) == 0 {
		return nil
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func commonAgents(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	var out []string
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		switch {
		case a[ia] < b[ib]:
			ia++
		case a[ia] > b[ib]:
			ib++
		default:
			out = append(out, a[ia])
			ia++
			ib++
		}
	}
	return out
}
