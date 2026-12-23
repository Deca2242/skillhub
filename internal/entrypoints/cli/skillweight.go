package cli

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// skillsWeightCmd is skills weight: the estimated context weight of the skills
// for each detected agent (docs/design-v4.md section 4). It only reads.
func (r *runner) skillsWeightCmd() *cobra.Command {
	var agent string
	var asJSON bool
	c := &cobra.Command{
		Use: text.SkillWeightUse, Short: text.SkillWeightShort, Long: text.SkillWeightLong,
		Args: exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, snap, err := r.dashboard(cmd)
			if err != nil {
				return err
			}
			agents := snap.Weights.Agents
			if cmd.Flags().Changed("agent") {
				i := slices.IndexFunc(agents, func(w app.AgentWeight) bool { return w.Agent == agent })
				if i < 0 {
					return failText(text.UnknownWeightAgent(agent, snap.DetectedAgents.Detected))
				}
				agents = agents[i : i+1]
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), weightReport(a, agents, len(snap.Unread) > 0))
			}
			return writeLines(cmd.OutOrStdout(), text.WeightReportLines(agents, a.AgentName))
		},
	}
	c.Flags().StringVar(&agent, "agent", "", text.FlagWeightAgent)
	c.Flags().BoolVar(&asJSON, "json", false, text.CLIFlagJSON)
	return c
}

// dashboard loads the data the weight and similar commands read, warning of
// what could not be read. While an operation is unfinished the app loads
// nothing, so it refuses instead of reporting an empty machine.
func (r *runner) dashboard(cmd *cobra.Command) (*app.App, app.DashboardSnapshot, error) {
	a, err := r.facade(cmd.ErrOrStderr(), true)
	if err != nil {
		return nil, app.DashboardSnapshot{}, err
	}
	snap, err := a.LoadDashboard(r.ctx)
	if err != nil {
		return nil, app.DashboardSnapshot{}, err
	}
	if snap.ManagedPending || snap.HasOp {
		return nil, app.DashboardSnapshot{}, failText(text.WeightPending)
	}
	r.warnUnread(cmd.ErrOrStderr(), snap.Unread)
	return a, snap, nil
}

func writeLines(out io.Writer, lines []string) error {
	_, err := fmt.Fprintln(out, strings.Join(lines, "\n"))
	return err
}

type weightReportJSON struct {
	Estimate   bool              `json:"estimate"`
	Incomplete bool              `json:"incomplete"`
	Agents     []agentWeightJSON `json:"agents"`
}

// agentWeightJSON is one agent; an unknown total is null, never zero.
type agentWeightJSON struct {
	Agent             string `json:"agent"`
	AgentName         string `json:"agent_name"`
	Skills            int    `json:"skills"`
	IgnoredSkills     int    `json:"ignored_skills"`
	AlwaysTokens      *int   `json:"always_tokens"`
	ConfirmedRule     bool   `json:"confirmed_rule"`
	Approximate       bool   `json:"approximate"`
	Unmeasured        int    `json:"unmeasured"`
	Indeterminate     int    `json:"indeterminate"`
	ProjectSkills     int    `json:"project_skills"`
	ProjectTokens     *int   `json:"project_tokens"`
	ProjectUnmeasured int    `json:"project_unmeasured"`
}

func weightReport(a *app.App, agents []app.AgentWeight, incomplete bool) weightReportJSON {
	out := weightReportJSON{Estimate: true, Incomplete: incomplete, Agents: make([]agentWeightJSON, 0, len(agents))}
	for _, w := range agents {
		j := agentWeightJSON{
			Agent: w.Agent, AgentName: a.AgentName(w.Agent), Skills: w.Skills, IgnoredSkills: w.IgnoredSkills,
			ConfirmedRule: w.ConfirmedRule, Approximate: w.Approximate, Unmeasured: w.Unmeasured,
			Indeterminate: w.Indeterminate, ProjectSkills: w.ProjectSkills, ProjectUnmeasured: w.ProjectUnmeasured,
		}
		if text.AlwaysKnownFor(w) {
			j.AlwaysTokens = &w.AlwaysTokens
		}
		if text.ProjectKnownFor(w) {
			j.ProjectTokens = &w.ProjectTokens
		}
		out.Agents = append(out.Agents, j)
	}
	return out
}

// writeSkillsByWeight is skills list --sort weight: the skills writeSkillsList
// would show, heaviest first and unknown weights last.
func writeSkillsByWeight(out io.Writer, a *app.App, skills []domain.Skill, weights map[string]app.SkillWeight, byTheme bool, theme string) error {
	items := make([]app.ThemeItem, 0, len(skills))
	byKey := make(map[string]domain.Skill, len(skills))
	names := make([]string, 0, len(skills))
	for i, s := range skills {
		key := fmt.Sprint(i)
		byKey[key] = s
		names = append(names, s.Name)
		items = append(items, app.ThemeItem{Key: key, Name: s.Name, Themes: a.InsightOf(s).Themes})
	}
	groups := app.GroupByTheme(items, text.ThemeLabel)
	if theme != "" {
		groups = slices.DeleteFunc(groups, func(g app.ThemeGroup) bool { return g.Theme != theme })
	}
	if len(groups) == 0 {
		_, err := fmt.Fprint(out, text.CLIMsgNoSkills)
		return err
	}
	heavier := func(x, y string) int {
		sx, sy := byKey[x], byKey[y]
		wx, wy := weights[sx.ID], weights[sy.ID]
		return cmp.Or(
			compareKnown(wx.AlwaysKnown, wx.AlwaysTokens, wy.AlwaysKnown, wy.AlwaysTokens),
			compareKnown(wx.FullKnown, wx.FullTokens, wy.FullKnown, wy.FullTokens),
			cmp.Compare(strings.ToLower(sx.Name), strings.ToLower(sy.Name)),
			cmp.Compare(sx.ID, sy.ID),
		)
	}
	var keys []string
	seen := map[string]bool{}
	for _, g := range groups {
		for _, k := range g.Keys {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	nameWidth := text.WeightNameWidth(names)
	row := func(indent, key string) string {
		s := byKey[key]
		return text.WeightRow(indent, s.Name, nameWidth, weights[s.ID])
	}
	lines := []string{text.WeightListTitle(len(keys))}
	if byTheme {
		for _, g := range groups {
			lines = append(lines, text.CLIThemeHeader(g.Theme, len(g.Keys)))
			for _, k := range slices.SortedStableFunc(slices.Values(g.Keys), heavier) {
				lines = append(lines, row("  ", k))
			}
			lines = append(lines, "")
		}
	} else {
		slices.SortStableFunc(keys, heavier)
		for _, k := range keys {
			lines = append(lines, row("", k))
		}
	}
	return writeLines(out, append(lines, text.WeightListNote()...))
}

// compareKnown orders a known weight before an unknown one, and a larger one
// first.
func compareKnown(xKnown bool, x int, yKnown bool, y int) int {
	switch {
	case xKnown != yKnown:
		if xKnown {
			return -1
		}
		return 1
	case !xKnown:
		return 0
	}
	return cmp.Compare(y, x)
}
