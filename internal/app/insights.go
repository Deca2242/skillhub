package app

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// InsightSourceRules is the origin of an insight the automatic rules gave
// (docs/design-v3.md, glossary: origin).
const InsightSourceRules = "rules"

// SkillInsight is the ficha of a skill: what the app knows to show it by theme
// and to say, at a glance, what it is for. It is computed on every load and
// never stored: it comes from the rules.
type SkillInsight struct {
	// Themes has the main theme first and at most one more; [other] when
	// nothing matches.
	Themes []string
	// Technologies are sorted by id.
	Technologies []string
	// Summary is the «para qué sirve» line, in the skill's own language. It is
	// third-party text: show it through text.Safe. Empty when unknown.
	Summary string
	// Source is where Themes come from: InsightSourceRules, or
	// InsightSourceUser when the user corrected them.
	Source string
	// SummarySource is where Summary comes from: InsightSourceRules, or
	// InsightSourceAI when the AI summarized the skill's current content in
	// the interface's language.
	SummarySource string
	// SummaryStale reports an AI summary saved for content the skill no
	// longer has: it is still shown, as «puede estar desactualizado».
	SummaryStale bool
	// Stale reports a correction saved for content the skill no longer has:
	// it is still used, and shown as «puede estar desactualizado».
	Stale bool
}

// InsightOf classifies s from its name, its description and the titles of its
// SKILL.md, and writes its purpose line. Only a skill with no description
// reads its SKILL.md, once, for the first paragraph of the body; a read that
// fails leaves the line at «Sin descripción.». It never writes.
func (a *App) InsightOf(s domain.Skill) SkillInsight {
	return a.insightWith(s, a.userInsights())
}

// insightWith is InsightOf given the corrections already read.
func (a *App) insightWith(s domain.Skill, user map[string]domain.InsightEntry) SkillInsight {
	r := insight.Classify(s.Name, s.Description, s.Headings)
	body := ""
	if strings.TrimSpace(s.Description) == "" {
		body = a.skillBody(s)
	}
	in := SkillInsight{
		Themes:        r.Themes,
		Technologies:  r.Technologies,
		Summary:       insight.Purpose(s.Description, body),
		Source:        InsightSourceRules,
		SummarySource: InsightSourceRules,
	}
	return a.withAISummary(withCorrection(in, s, user), s, user)
}

// ThemeIDs are the ids of the themes, in the order of docs/design-v3.md 5.1
// with «other» last.
func ThemeIDs() []string {
	themes := insight.Themes()
	ids := make([]string, len(themes))
	for i, th := range themes {
		ids[i] = th.ID
	}
	return ids
}

// InsightOfName classifies by the name alone, for the rows that have no
// inventory skill behind them (a disabled skill or one of the current
// project): it has no summary.
func InsightOfName(name string) SkillInsight {
	r := insight.Classify(name, "", nil)
	return SkillInsight{Themes: r.Themes, Technologies: r.Technologies, Source: InsightSourceRules, SummarySource: InsightSourceRules}
}

// insightsOf is the insight of every skill, by skill id.
func (a *App) insightsOf(groups ...[]domain.Skill) map[string]SkillInsight {
	out := map[string]SkillInsight{}
	user := a.userInsights()
	for _, skills := range groups {
		for _, s := range skills {
			out[s.ID] = a.insightWith(s, user)
		}
	}
	return out
}

// skillBody is the start of the skill's SKILL.md, or "" when it cannot be read.
func (a *App) skillBody(s domain.Skill) string {
	dir := skillDocumentDir(s)
	if dir == "" {
		return ""
	}
	data, err := a.d.Files.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return ""
	}
	shown, _ := truncateUTF8Bytes(data, SkillDocumentMaxBytes)
	return string(shown)
}

// ThemeItem is one skill to place under its themes: Key identifies it for the
// caller, Name orders it inside a theme.
type ThemeItem struct {
	Key, Name string
	Themes    []string
}

// ThemeGroup is a theme and the keys of its skills, by name.
type ThemeGroup struct {
	Theme string
	Keys  []string
}

// GroupByTheme places each item under each of its themes (one with two themes
// is in both; one with none is in «other»). The themes with more skills come
// first, a tie goes by label alphabetically, and «other» is always last; inside
// a theme the items go by name. label gives the text the order is by, so the
// TUI and the CLI order the same way.
func GroupByTheme(items []ThemeItem, label func(string) string) []ThemeGroup {
	byTheme := map[string][]ThemeItem{}
	for _, it := range items {
		themes := it.Themes
		if len(themes) == 0 {
			themes = []string{insight.ThemeOther}
		}
		seen := map[string]bool{}
		for _, th := range themes {
			if !seen[th] {
				seen[th] = true
				byTheme[th] = append(byTheme[th], it)
			}
		}
	}
	groups := make([]ThemeGroup, 0, len(byTheme))
	for th, members := range byTheme {
		slices.SortFunc(members, func(x, y ThemeItem) int {
			return cmp.Or(
				cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)),
				cmp.Compare(x.Name, y.Name),
				cmp.Compare(x.Key, y.Key),
			)
		})
		g := ThemeGroup{Theme: th, Keys: make([]string, len(members))}
		for i, m := range members {
			g.Keys[i] = m.Key
		}
		groups = append(groups, g)
	}
	slices.SortFunc(groups, func(x, y ThemeGroup) int {
		switch {
		case x.Theme == y.Theme:
			return 0
		case x.Theme == insight.ThemeOther:
			return 1
		case y.Theme == insight.ThemeOther:
			return -1
		}
		return cmp.Or(
			cmp.Compare(len(y.Keys), len(x.Keys)),
			cmp.Compare(strings.ToLower(label(x.Theme)), strings.ToLower(label(y.Theme))),
			cmp.Compare(x.Theme, y.Theme),
		)
	})
	return groups
}
