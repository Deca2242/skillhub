package cli

import (
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// skillhub project: the commands about the skills of the current project
// (docs/design-v3.md 6.3).
func (r *runner) projectCmd() *cobra.Command {
	return group("project", text.ProjectShort, r.projectCopyCmd())
}

// projectCopyCmd copies skills of another project, or the global ones, into
// the current project. It plans first, shows the plan with the identifier the
// approval binds and applies it only on a yes (R5); without --skill and --theme
// it only lists what the origin offers.
func (r *runner) projectCopyCmd() *cobra.Command {
	var ap approval
	var from string
	var themes, skills []string
	c := &cobra.Command{
		Use: text.CopyUse, Short: text.CopyShort, Long: text.CopyLong + text.CLICatalogThemesPrefix + text.ThemeChoices(app.ThemeIDs()) + ".", Args: exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := ap.check(); err != nil {
				return err
			}
			for _, th := range themes {
				if !slices.Contains(app.ThemeIDs(), th) {
					return fail("%s", text.UnknownTheme(th, app.ThemeIDs()))
				}
			}
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			req := app.Request{Action: app.ActionCopy}
			origin, err := a.CopyOrigin(from)
			if err != nil {
				return r.refuse(err, req, app.Proposal{})
			}
			listing, err := a.CopyCandidates(r.ctx, origin)
			if err != nil {
				return r.refuse(err, req, app.Proposal{})
			}
			if len(themes) == 0 && len(skills) == 0 {
				fmt.Fprint(cmd.OutOrStdout(), text.CopyOffer(listing))
				return nil
			}
			names, err := listing.Select(themes, skills)
			if err != nil {
				return r.refuse(err, req, app.Proposal{})
			}
			p, err := a.PlanCopy(r.ctx, origin, names)
			if err != nil {
				return r.refuse(err, req, app.Proposal{})
			}
			return r.decide(cmd, a, ap, p, applyPlan(r))
		},
	}
	c.Flags().StringVar(&from, "from", "", text.FlagCopyFrom)
	c.Flags().StringArrayVar(&themes, "theme", nil, text.FlagCopyTheme)
	c.Flags().StringArrayVar(&skills, "skill", nil, text.FlagCopySkill)
	_ = c.MarkFlagRequired("from")
	ap.flags(c)
	return c
}
