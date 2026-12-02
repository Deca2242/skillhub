package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// skillsThemesCmd is skills themes <skill> --set | --auto: the user's
// correction of the themes of a skill (docs/design-v3.md 5.5). It writes only
// insights.json.
func (r *runner) skillsThemesCmd() *cobra.Command {
	var set string
	var auto bool
	c := &cobra.Command{
		Use: text.SkillsThemesUse, Short: text.SkillsThemesShort, Long: text.SkillsThemesLong,
		Args:              exactArgs(1),
		ValidArgsFunction: r.completeSkills(false, false, false),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("set") && auto {
				return fail("%s", text.ThemesBothFlags)
			}
			if !cmd.Flags().Changed("set") && !auto {
				return fail("%s", text.ThemesNeedChoice)
			}
			var themes []string
			if cmd.Flags().Changed("set") {
				for _, id := range strings.Split(set, ",") {
					if id = strings.TrimSpace(id); id != "" {
						themes = append(themes, id)
					}
				}
				if len(themes) == 0 {
					return fail("%s", text.ThemesNeedOne)
				}
				for _, id := range themes {
					if !slices.Contains(app.ThemeIDs(), id) {
						return fail("%s", text.UnknownTheme(id, app.ThemeIDs()))
					}
				}
			}
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			res, err := r.resolveSkillForShow(a, args[0])
			if err != nil {
				return err
			}
			if res.parked != nil {
				return fail("%s", text.ThemesDisabledSkill)
			}
			if themes != nil {
				if err := a.SetThemes(r.ctx, res.skill, themes); err != nil {
					return themesError(err)
				}
				fmt.Fprint(cmd.OutOrStdout(), text.ThemesSet(res.skill.Name, themes))
				return nil
			}
			if err := a.ClearThemes(r.ctx, res.skill); err != nil {
				return themesError(err)
			}
			fmt.Fprint(cmd.OutOrStdout(), text.ThemesAuto(res.skill.Name, a.InsightOf(res.skill).Themes))
			return nil
		},
	}
	c.Flags().StringVar(&set, "set", "", text.FlagSetThemes)
	c.Flags().BoolVar(&auto, "auto", false, text.FlagAutoThemes)
	_ = c.RegisterFlagCompletionFunc("set", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return app.ThemeIDs(), cobra.ShellCompDirectiveNoFileComp
	})
	return c
}

// themesError turns an unusable insights.json into the message that says so.
func themesError(err error) error {
	switch {
	case errors.Is(err, ports.ErrInsightsCorrupt):
		return fail("%s", text.InsightsProblemRefusal(true, err.Error()))
	case errors.Is(err, ports.ErrInsightsVersion):
		return fail("%s", text.InsightsProblemRefusal(false, err.Error()))
	}
	return err
}

// warnInsights tells on out that insights.json cannot be used, when it cannot:
// the themes shown are then the automatic ones.
func (r *runner) warnInsights(out io.Writer, a *app.App) {
	err := a.InsightsProblem()
	switch {
	case err == nil || out == nil:
	case errors.Is(err, ports.ErrInsightsCorrupt):
		fmt.Fprint(out, text.InsightsProblemWarning(true, err.Error()))
	case errors.Is(err, ports.ErrInsightsVersion):
		fmt.Fprint(out, text.InsightsProblemWarning(false, err.Error()))
	}
}
