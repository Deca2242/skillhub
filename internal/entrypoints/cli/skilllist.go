package cli

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// sortWeight is the only value of skills list --sort.
const sortWeight = "weight"

// skillsListCmd is skills list: every skill with what it is for, plain or
// grouped by theme (docs/design-v3.md 5.6). It only reads.
func (r *runner) skillsListCmd() *cobra.Command {
	var byTheme bool
	var theme, sortBy string
	c := &cobra.Command{
		Use: text.SkillsListUse, Short: text.SkillsListShort, Long: text.SkillsListLong + "\n\n" + text.SkillsListSortLong,
		Args: exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if theme != "" && !slices.Contains(app.ThemeIDs(), theme) {
				return fail("%s", text.UnknownTheme(theme, app.ThemeIDs()))
			}
			if cmd.Flags().Changed("sort") && sortBy != sortWeight {
				return failText(text.UnknownSort(sortBy))
			}
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			inv, err := a.Inventory(r.ctx)
			if err != nil {
				return err
			}
			if sortBy == sortWeight {
				// The same skills as the plain list, with the weights of the
				// dashboard, whose warnings include what inv could not read.
				_, snap, err := r.dashboard(cmd)
				if err != nil {
					return err
				}
				r.warnInsights(cmd.ErrOrStderr(), a)
				return writeSkillsByWeight(cmd.OutOrStdout(), a, inv.Skills, snap.Weights.Skills, byTheme, theme)
			}
			r.warnUnread(cmd.ErrOrStderr(), inv.Unread)
			r.warnInsights(cmd.ErrOrStderr(), a)
			return writeSkillsList(cmd.OutOrStdout(), a, inv.Skills, byTheme, theme)
		},
	}
	c.Flags().BoolVar(&byTheme, "by-theme", false, text.FlagByTheme)
	c.Flags().StringVar(&theme, "theme", "", text.FlagTheme)
	c.Flags().StringVar(&sortBy, "sort", "", text.FlagSort)
	_ = c.RegisterFlagCompletionFunc("sort", cobra.FixedCompletions([]string{sortWeight}, cobra.ShellCompDirectiveNoFileComp))
	_ = c.RegisterFlagCompletionFunc("theme", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return app.ThemeIDs(), cobra.ShellCompDirectiveNoFileComp
	})
	return c
}

// writeSkillsList prints skills: grouped under their themes when byTheme, and
// only those of theme when it is not empty. The grouping and its order are the
// TUI's (app.GroupByTheme).
func writeSkillsList(out io.Writer, a *app.App, skills []domain.Skill, byTheme bool, theme string) error {
	insights := make(map[string]app.SkillInsight, len(skills))
	items := make([]app.ThemeItem, 0, len(skills))
	for i, s := range skills {
		in := a.InsightOf(s)
		insights[strconv.Itoa(i)] = in
		items = append(items, app.ThemeItem{Key: strconv.Itoa(i), Name: s.Name, Themes: in.Themes})
	}
	groups := app.GroupByTheme(items, text.ThemeLabel)
	if theme != "" {
		groups = slices.DeleteFunc(groups, func(g app.ThemeGroup) bool { return g.Theme != theme })
	}
	if len(groups) == 0 {
		fmt.Fprint(out, text.CLIMsgNoSkills)
		return nil
	}
	row := func(tw io.Writer, indent string, key string) {
		i, _ := strconv.Atoi(key)
		fmt.Fprintf(tw, "%s%s\t%s\t%s\n", indent, text.SafeLine(skills[i].Name), text.State(skills[i].State), text.SummaryShown(insights[key].Summary, insights[key].SummaryStale))
	}
	tw := table(out)
	if byTheme {
		for _, g := range groups {
			fmt.Fprintln(tw, text.CLIThemeHeader(g.Theme, len(g.Keys)))
			for _, k := range g.Keys {
				row(tw, "  ", k)
			}
			fmt.Fprintln(tw)
		}
		return tw.Flush()
	}
	// Plain: every skill once, by name, whatever its themes.
	seen := map[string]bool{}
	var keys []string
	for _, g := range groups {
		for _, k := range g.Keys {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	slices.SortFunc(keys, func(x, y string) int {
		xi, _ := strconv.Atoi(x)
		yi, _ := strconv.Atoi(y)
		return cmp.Or(
			cmp.Compare(strings.ToLower(skills[xi].Name), strings.ToLower(skills[yi].Name)),
			cmp.Compare(skills[xi].Name, skills[yi].Name),
			cmp.Compare(xi, yi),
		)
	})
	fmt.Fprint(tw, text.SkillsListHeader)
	for _, k := range keys {
		row(tw, "", k)
	}
	return tw.Flush()
}
