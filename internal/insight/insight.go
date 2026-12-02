// Package insight classifies skills by topic and technology and writes the
// one-line purpose of a skill, using fixed rules and a keyword table. It is
// pure: no I/O, no processes, no network, no randomness, and no dependence on
// map order, so the same input always gives the same output.
package insight

import (
	"slices"
	"strings"
	"unicode"
)

// ThemeOther is the theme of a skill that matches nothing; it is always last.
const ThemeOther = "other"

// Values of the algorithm of docs/design-v3.md 5.2.
const (
	nameWeight         = 2  // points for a keyword found in the name
	textWeight         = 1  // points for a keyword found in the description or the headings
	minPoints          = 2  // points a theme or technology needs to count
	secondaryPercent   = 60 // the second theme needs this share of the first (included)
	maxThemes          = 2
	percentDenominator = 100
)

// Theme is one entry of the fixed list of topics (design 5.1). The label shown
// to the user lives in the entrypoint text package.
type Theme struct{ ID string }

var themeList = []Theme{
	{"design"}, {"architecture"}, {"code-quality"}, {"testing"}, {"security"}, {"docs-writing"},
	{"git-workflow"}, {"devops"}, {"data-ai"}, {"media"}, {"agent-tools"}, {"research"}, {ThemeOther},
}

// Themes returns the topics in the order of design 5.1, with other last.
func Themes() []Theme { return slices.Clone(themeList) }

// Result is the classification of one skill.
type Result struct {
	// Themes has the main theme first and at most one more; it is [other]
	// when nothing reaches the threshold.
	Themes []string
	// Technologies is sorted by id and has no limit.
	Technologies []string
}

// Classify gives the topics and technologies of a skill from its name, the
// description of its frontmatter and its # and ## headings.
func Classify(name, description string, headings []string) Result {
	f := fields{
		name:     wordSet(name),
		desc:     wordSet(description),
		headings: wordSet(strings.Join(headings, " ")),
	}
	tbl := loadTable()

	type scored struct {
		id     string
		points int
	}
	var hits []scored
	for _, e := range tbl.Themes {
		if p := f.score(e.Keywords); p >= minPoints {
			hits = append(hits, scored{e.ID, p})
		}
	}
	// The table is in the order of 5.1, so a stable sort breaks ties by it.
	slices.SortStableFunc(hits, func(a, b scored) int { return b.points - a.points })

	themes := []string{ThemeOther}
	if len(hits) > 0 {
		themes = []string{hits[0].id}
		if len(hits) > 1 && hits[1].points*percentDenominator >= hits[0].points*secondaryPercent && len(themes) < maxThemes {
			themes = append(themes, hits[1].id)
		}
	}

	var techs []string
	for _, e := range tbl.Technologies {
		if f.score(e.Keywords) >= minPoints {
			techs = append(techs, e.ID)
		}
	}
	slices.Sort(techs)
	return Result{Themes: themes, Technologies: techs}
}

type fields struct{ name, desc, headings map[string]struct{} }

// score adds each keyword once per field: 2 in the name, 1 in the description
// and 1 in all the headings together.
func (f fields) score(keywords []string) int {
	p := 0
	for _, k := range keywords {
		if _, ok := f.name[k]; ok {
			p += nameWeight
		}
		if _, ok := f.desc[k]; ok {
			p += textWeight
		}
		if _, ok := f.headings[k]; ok {
			p += textWeight
		}
	}
	return p
}

func wordSet(s string) map[string]struct{} {
	set := map[string]struct{}{}
	for _, w := range words(s) {
		set[w] = struct{}{}
	}
	return set
}

// words lowercases s and splits it on every rune that is not a letter or a
// digit, which includes space, -, _ and /.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}
