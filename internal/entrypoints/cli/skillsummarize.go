package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// skillsSummarizeCmd is skills summarize <skill> | --all: the optional AI
// summary (docs/design-v3.md section 8). Nothing runs with the AI off or
// before the user accepts the notice; a batch says how many skills it sends
// and asks first. It writes only skillhub's own state.
func (r *runner) skillsSummarizeCmd() *cobra.Command {
	var all, yes bool
	c := &cobra.Command{
		Use: text.SkillsSummarizeUse, Short: text.SkillsSummarizeShort, Long: text.SkillsSummarizeLong,
		Args: func(_ *cobra.Command, args []string) error {
			switch {
			case all && len(args) > 0:
				return failText(text.AISkillAndAll)
			case !all && len(args) != 1:
				return failText(text.AISkillOrAll)
			}
			return nil
		},
		ValidArgsFunction: r.completeSkills(false, false, false),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			cfg, err := a.CheckAI()
			if err != nil {
				return aiError("", err)
			}
			var skills []domain.Skill
			if all {
				inv, err := a.Inventory(r.ctx)
				if err != nil {
					return err
				}
				r.warnUnread(cmd.ErrOrStderr(), inv.Unread)
				skills = a.AIPending(inv.Skills)
				if len(skills) == 0 {
					fmt.Fprint(out, text.AIAllDone)
					return nil
				}
			} else {
				res, err := r.resolveSkillForShow(a, args[0])
				if err != nil {
					return err
				}
				if res.parked != nil {
					return failText(text.AIDisabledSkill)
				}
				skills = []domain.Skill{res.skill}
			}
			// A batch always asks; one skill asks before the first request
			// to an address, and before redoing a summary written for other
			// content or in another language (docs/design-v3.md section 8).
			redo := !all && a.AIRedo(skills[0])
			if all || redo || (!cfg.Accepted && len(a.AIPending(skills)) > 0) {
				q := aiQuestion{cfg: cfg, batch: all, n: len(skills), yes: yes}
				if redo {
					q.redo = skills[0].Name
				}
				if err := r.approveAI(out, a, q); err != nil {
					return err
				}
			}
			return r.summarizeEach(out, cmd.ErrOrStderr(), a, cfg, skills, all)
		},
	}
	c.Flags().BoolVar(&all, "all", false, text.FlagSummarizeAll)
	c.Flags().BoolVar(&yes, "yes", false, text.FlagSummarizeYes)
	return c
}

// aiQuestion is what approveAI asks about: the settings shown, the size of a
// batch, or the skill whose summary is redone.
type aiQuestion struct {
	cfg   app.AIConfig
	batch bool
	n     int
	redo  string
	yes   bool
}

// approveAI shows the notice, when it was not accepted for this address, the
// size of a batch or the redo of a summary, and asks once; yes answers for
// the user. Accepting the notice is remembered, for exactly the settings
// shown. A no runs nothing and remembers nothing.
func (r *runner) approveAI(out io.Writer, a *app.App, q aiQuestion) error {
	cfg, batch, n, yes := q.cfg, q.batch, q.n, q.yes
	question := text.AIBatchQuestion
	if !cfg.Accepted {
		fmt.Fprintln(out, text.AINoticeTitle())
		for _, l := range text.AINoticeLines(cfg.BaseURL, cfg.Model) {
			fmt.Fprintln(out, "  "+l)
		}
		question = text.AINoticeQuestion
	}
	if batch {
		fmt.Fprintln(out, text.AIBatchLine(n))
	}
	if q.redo != "" {
		fmt.Fprintln(out, text.AIRedoLine(q.redo))
	}
	if !yes {
		if !r.env.Interactive {
			return failText(text.AINeedsYes)
		}
		if !r.confirm(out, question) {
			return failText(text.AINotConfirmed)
		}
	}
	if !cfg.Accepted {
		if err := a.AcceptAINotice(r.ctx, cfg); err != nil {
			return aiError("", err)
		}
	}
	return nil
}

// summarizeEach asks for each skill in turn and prints its summary. The first
// failure stops: there are no retries, and what failed saved nothing.
func (r *runner) summarizeEach(out, errOut io.Writer, a *app.App, cfg app.AIConfig, skills []domain.Skill, batch bool) error {
	for i, s := range skills {
		summary, reused, err := a.SummarizeWithAI(r.ctx, s, cfg)
		if err != nil {
			if isInterruptedErr(err) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			if !batch {
				return aiError(s.Name, err)
			}
			fmt.Fprintln(errOut, text.CLIMsgErrorPrefix+aiErrorText(s.Name, err))
			fmt.Fprintln(errOut, text.CLIMsgErrorPrefix+text.AIBatchStopped(i, len(skills)))
			return silent(exitError)
		}
		fmt.Fprint(out, text.AISummaryLine(s.Name, summary, reused))
	}
	if batch {
		fmt.Fprintln(out, text.AIBatchDone(len(skills)))
	}
	return nil
}

// aiError turns an error of the AI summary into the message that explains it.
func aiError(name string, err error) error {
	switch {
	case errors.Is(err, app.ErrAIOff):
		return failText(strings.TrimRight(text.AIOff(), "\n"))
	case errors.Is(err, app.ErrInvalidSettingValue):
		return err
	}
	if isInterruptedErr(err) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if themes := themesError(err); themes != err {
		return themes
	}
	return failText(aiErrorText(name, err))
}

// aiErrorText is the reason a summary failed, from the client's stable code.
func aiErrorText(name string, err error) string {
	reason, status := app.AIReason(err)
	if name == "" {
		return text.AIReasonText(reason, status, err)
	}
	return text.AIFailure(name, reason, status, err)
}
