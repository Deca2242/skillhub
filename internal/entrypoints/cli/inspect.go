package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/background"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/updates"
)

func (r *runner) scanCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "scan [--json]",
		Short: text.CLIScanShort,
		Long:  text.CLIScanLong,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			inv, err := a.Inventory(r.ctx)
			if err != nil {
				return err
			}
			skills := inv.Skills
			r.warnUnread(cmd.ErrOrStderr(), inv.Unread)
			out := cmd.OutOrStdout()
			if asJSON {
				return writeJSON(out, skills)
			}
			if len(skills) == 0 {
				fmt.Fprint(out, text.CLIMsgNoSkills)
				return nil
			}
			tw := table(out)
			fmt.Fprint(tw, text.CLIHdrSkills)
			for _, s := range skills {
				name := text.SafeLine(s.Name)
				if len(s.Aliases) > 0 {
					aliases := make([]string, len(s.Aliases))
					for i, a := range s.Aliases {
						aliases[i] = text.SafeLine(a)
					}
					name = fmt.Sprintf(text.CLIFmtSkillAlias, name, strings.Join(aliases, ", "))
				}
				fmt.Fprintf(tw, text.CLIFmtSkillRow, name, text.OriginKind(s.Origin.Kind), harnesses(s.Locations),
					text.State(s.State), issueNames(s.Issues))
			}
			return tw.Flush()
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, text.CLIFlagJSON)
	return c
}

// checkJSON is the --json output of check.
type checkJSON struct {
	Ran           bool              `json:"ran"`
	Failed        bool              `json:"failed"`
	Notified      bool              `json:"notified"`
	Targets       []checkTargetJSON `json:"targets"`
	NewCandidates []string          `json:"new_candidates"`
	Pending       int               `json:"pending"`
	Unread        []checkUnreadJSON `json:"unread,omitempty"`
}

type checkUnreadJSON struct {
	Path     string `json:"path"`
	Vanished bool   `json:"vanished,omitempty"`
	Cause    string `json:"cause,omitempty"`
}

type checkTargetJSON struct {
	Target      string `json:"target"`
	Outcome     string `json:"outcome"`
	CandidateID string `json:"candidate_id,omitempty"`
	// RemovedUpstream marks an up_to_date target whose folder is gone
	// upstream.
	RemovedUpstream bool `json:"removed_upstream,omitempty"`
	// WebSource marks a not_checked target whose skill comes from a
	// website: its updates are not checked yet (L84).
	WebSource bool   `json:"web_source,omitempty"`
	Error     string `json:"error,omitempty"`
}

func (r *runner) checkCmd() *cobra.Command {
	var ifDue, notify, exitCode, asJSON bool
	c := &cobra.Command{
		Use:   "check [--if-due] [--notify] [--exit-code] [--json]",
		Short: text.CLICheckShort,
		Long:  text.CLICheckLong,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			res, checkErr := a.Check(r.ctx, app.CheckOptions{IfDue: ifDue, Notify: notify, Message: notification})
			if isInterruptedErr(checkErr) {
				return checkErr
			}
			r.warnUnread(cmd.ErrOrStderr(), res.Unread)
			cands, err := a.Candidates()
			if err != nil {
				return err
			}
			pending := 0
			for _, c := range cands {
				if c.State == domain.CandidatePending {
					pending++
				}
			}
			out := cmd.OutOrStdout()
			if asJSON {
				if err := writeJSON(out, toCheckJSON(res, pending)); err != nil {
					return err
				}
			} else if err := r.printCheck(cmd, a, res, pending); err != nil {
				return err
			}
			switch {
			case checkErr != nil:
				return checkErr
			case res.Failed:
				return failText(text.CLIMsgCheckFailed)
			case exitCode && pending > 0:
				return silent(exitPending)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&ifDue, "if-due", false, text.CLIFlagIfDue)
	c.Flags().BoolVar(&notify, "notify", false, text.CLIFlagNotify)
	c.Flags().BoolVar(&exitCode, "exit-code", false, text.CLIFlagExitCode)
	c.Flags().BoolVar(&asJSON, "json", false, text.CLIFlagJSON)
	return c
}

func toCheckJSON(res app.CheckResult, pending int) checkJSON {
	out := checkJSON{
		Ran: res.Ran, Failed: res.Failed, Notified: res.Notified, Pending: pending,
		Targets: []checkTargetJSON{}, NewCandidates: []string{},
	}
	out.NewCandidates = append(out.NewCandidates, res.Report.NewCandidates...)
	for _, t := range res.Report.Targets {
		tj := checkTargetJSON{
			Target: t.Target, Outcome: string(t.Outcome), CandidateID: t.CandidateID, RemovedUpstream: t.RemovedUpstream,
			WebSource: t.WebSource,
		}
		if t.Err != nil {
			tj.Error = t.Err.Error()
		}
		out.Targets = append(out.Targets, tj)
	}
	for _, u := range res.Unread {
		out.Unread = append(out.Unread, checkUnreadJSON{Path: u.Path, Vanished: u.Vanished, Cause: u.Cause})
	}
	return out
}

func (r *runner) printCheck(cmd *cobra.Command, a *app.App, res app.CheckResult, pending int) error {
	out := cmd.OutOrStdout()
	if !res.Ran {
		st, err := a.Settings()
		if err != nil {
			return err
		}
		last, err := a.LastSuccessfulCheck()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, text.CLIMsgNotDue, formatTime(last), formatDuration(st.CheckInterval))
	} else {
		sites, err := a.WebSkills()
		if err != nil {
			return err
		}
		tw := table(out)
		for _, t := range res.Report.Targets {
			_, web := sites[t.Target]
			fmt.Fprintf(tw, text.CLIFmtCheckTarget, text.SafeLine(t.Target), outcomeName(t, web))
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, text.CLIMsgPending, pending)
	return nil
}

// outcomeName words the result of a target; web marks a website skill.
func outcomeName(t updates.TargetCheck, web bool) string {
	switch t.Outcome {
	case updates.CheckUpToDate:
		if t.RemovedUpstream && web {
			return fmt.Sprintf(text.CLIFmtOutcomeRemoved, text.CLIMsgOutcomeUp, text.WebRemovedUpstream())
		}
		if t.RemovedUpstream {
			return fmt.Sprintf(text.CLIFmtOutcomeRemoved, text.CLIMsgOutcomeUp, text.Issue(domain.IssueRemovedUpstream))
		}
		return text.CLIMsgOutcomeUp
	case updates.CheckUpdateAvailable:
		return text.CLIMsgOutcomeAv
	case updates.CheckBlocked:
		return text.CLIMsgOutcomeBl
	case updates.CheckSkipped:
		return text.CLIMsgOutcomeSk
	case updates.CheckFailed:
		if isInterruptedErr(t.Err) {
			return text.CLIMsgCanceled
		}
		if web {
			return fmt.Sprintf(text.CLIMsgOutcomeFail, text.WebCheckError(t.Err))
		}
		return fmt.Sprintf(text.CLIMsgOutcomeFail, text.GitHubCheckError(t.Err))
	case updates.CheckNotChecked:
		if t.WebSource {
			return text.WebUncheckable(t.Err)
		}
		return text.CLIMsgOutcomeNo
	default:
		return text.CLIMsgOutcomeNo
	}
}

// notificationMarkup escapes what a notification server that renders markup
// would read as such, so a skill name shows as it is and cannot carry a link.
var notificationMarkup = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// notification writes the one notification of a background run. Only its body
// is escaped for markup: the terminal and the JSON never go through here.
func notification(d background.Decision) (string, string) {
	var lines []string
	for _, reason := range d.Reasons {
		switch reason {
		case background.ReasonNewCandidates:
			var names []string
			for _, c := range d.NewCandidates {
				name := text.SafeLine(strings.TrimPrefix(c.Target, domain.LockID("")))
				if !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
			lines = append(lines, fmt.Sprintf(text.CLINotifyNew, strings.Join(names, ", ")))
		case background.ReasonCheckFailed:
			lines = append(lines, text.CLINotifyFailed)
		case background.ReasonInterrupted:
			lines = append(lines, text.CLINotifyInterrupted)
		}
	}
	return text.CLINotifyTitle, notificationMarkup.Replace(strings.Join(lines, "\n"))
}
