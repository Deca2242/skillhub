package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/updates"
)

func (r *runner) updatesCmd() *cobra.Command {
	return group("updates", text.CLIUpdatesShort, r.listCmd(), r.showCmd(), r.applyCmd(), r.skipCmd())
}

// candidateFor resolves what the user typed to the candidate waiting for
// that skill.
func (r *runner) candidateFor(a *app.App, ref string) (domain.UpdateCandidate, error) {
	id, err := r.resolve(a, ref)
	if err != nil {
		return domain.UpdateCandidate{}, err
	}
	c, err := a.CandidateFor(id)
	if errors.Is(err, app.ErrNoCandidate) {
		return domain.UpdateCandidate{}, fail(text.CLIMsgNoCandidate, ref)
	}
	return c, err
}

// resolve turns a name or an id into an id; a name of several rows is
// refused listing the ids.
func (r *runner) resolve(a *app.App, ref string) (string, error) {
	id, err := a.Resolve(r.ctx, ref)
	if errors.Is(err, app.ErrSkillNotFound) {
		return "", fail(text.CLIMsgNotFound, ref)
	}
	return id, err
}

func (r *runner) listCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "list [--json]",
		Short: text.CLIListShort,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			cands, err := a.Candidates()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return writeJSON(out, cands)
			}
			if len(cands) == 0 {
				fmt.Fprint(out, text.CLIMsgNoUpdates)
				return nil
			}
			tw := table(out)
			fmt.Fprint(tw, text.CLIHdrUpdates)
			for _, c := range cands {
				state := text.CandidateState(c.State)
				if c.State == domain.CandidateBlocked {
					state += ": " + text.BlockReason(c.BlockReason)
				}
				version := shortSHA(c.ToCommit)
				if c.Web != nil {
					version = text.WebSiteName(webHost(c))
				}
				fmt.Fprintf(tw, text.CLIFmtUpdateRow, text.SafeLine(c.Target), c.ID, version, state, labelNames(c.Labels))
			}
			return tw.Flush()
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, text.CLIFlagJSON)
	return c
}

func (r *runner) showCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:               "show <skill> [--json]",
		Short:             text.CLIShowShort,
		Long:              text.CLIShowLong,
		Args:              exactArgs(1),
		ValidArgsFunction: r.completeCandidates(false),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			c, err := r.candidateFor(a, args[0])
			if err != nil {
				return err
			}
			review, err := a.DiffForReview(r.ctx, c)
			if err != nil {
				return err
			}
			var capReview *app.ReviewCapabilities
			var capErr error
			if rc, err := a.CapabilitiesForReview(r.ctx, c.ID); err != nil {
				if isInterruptedErr(err) {
					return err
				}
				capErr = err
			} else {
				capReview = &rc
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return writeJSON(out, newShowJSON(c, review, capReview, capErr))
			}
			if c.Web != nil {
				// An edited folder records the lock's digest as FromSHA; the
				// diff starts at the installed tree.
				fmt.Fprint(out, text.WebShowHeader(text.SafeLine(c.Target), c.ID, shortSHA(c.InstalledSHAAtStage), webHost(c),
					shortSHA(c.ToSHA), text.CandidateState(c.State), labelNames(c.Labels)))
				fmt.Fprintln(out, text.WebNoCommits())
			} else {
				fmt.Fprintf(out, text.CLIFmtShowHeader, text.SafeLine(c.Target), c.ID, shortSHA(c.FromSHA), shortSHA(c.ToCommit),
					shortSHA(c.ToSHA), text.CandidateState(c.State), labelNames(c.Labels))
			}
			if c.State == domain.CandidateBlocked {
				fmt.Fprintf(out, text.CLIFmtShowBlocked, text.BlockReason(c.BlockReason))
			}
			if c.Web == nil && (review.LocallyModified || isLocallyModified(c)) {
				fmt.Fprint(out, text.CLIMsgShowLocal)
			}
			fmt.Fprintln(out)
			if capErr != nil {
				fmt.Fprint(out, text.CapabilityBlock(text.CapabilitiesErrorLines(c.Target, capErr)))
			} else {
				fmt.Fprint(out, text.CapabilityBlock(text.CapabilityReviewLines(*capReview)))
			}
			switch {
			case c.Web != nil && (review.LocallyModified || isLocallyModified(c)):
				fmt.Fprint(out, text.WebShowLocal())
				return writeDiffs(out, fmt.Sprintf(text.CLIFmtShowSection, text.WebInstalledSection()), review.Installed)
			case review.Split():
				if err := writeDiffs(out, fmt.Sprintf(text.CLIFmtShowSection, text.CLIMsgShowUser), review.User); err != nil {
					return err
				}
				return writeDiffs(out, fmt.Sprintf(text.CLIFmtShowSection, text.CLIMsgShowAuthor), review.Author)
			case review.LocallyModified:
				fmt.Fprint(out, text.CLIMsgShowRegisteredGone)
				return writeDiffs(out, fmt.Sprintf(text.CLIFmtShowSection, text.CLIMsgShowInstalled), review.Installed)
			default:
				return writeDiffs(out, text.CLIMsgShowFiles, review.Installed)
			}
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, text.CLIFlagJSON)
	return cmd
}

// writeDiffs writes header, the list of files and each file's diff. File
// names and diff lines come from upstream or from the installed folder:
// they print escaped (A28).
func writeDiffs(out io.Writer, header string, diffs []app.FileDiff) error {
	fmt.Fprint(out, header)
	tw := table(out)
	for _, d := range diffs {
		fmt.Fprintf(tw, text.CLIFmtShowFile, text.FileChangeKind(d.Change), text.SafeLine(d.Path))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, d := range diffs {
		fmt.Fprintln(out)
		if d.Binary {
			fmt.Fprintf(out, "%s: %s", text.SafeLine(d.Path), text.CLIMsgShowBinary)
			continue
		}
		fmt.Fprint(out, text.SafeDiff(d.Path, d.Unified))
	}
	return nil
}

// showJSON is what updates show --json prints: the candidate and its
// review, each diff in its own field; a diff the review does not have is
// null. capabilities and unanalyzed are appended after all existing fields.
type showJSON struct {
	Candidate             domain.UpdateCandidate  `json:"candidate"`
	LocallyModified       bool                    `json:"locally_modified"`
	RegisteredAvailable   bool                    `json:"registered_available"`
	InstalledToUpstream   []fileDiffJSON          `json:"installed_to_upstream"`
	RegisteredToInstalled []fileDiffJSON          `json:"registered_to_installed"`
	RegisteredToUpstream  []fileDiffJSON          `json:"registered_to_upstream"`
	Capabilities          *app.ReviewCapabilities `json:"capabilities"`
	Unanalyzed            []string                `json:"unanalyzed"`
	CapabilitiesError     string                  `json:"capabilities_error,omitempty"`
}

// fileDiffJSON is one file of a diff in updates show --json.
type fileDiffJSON struct {
	Path    string                `json:"path"`
	Change  domain.FileChangeKind `json:"change"`
	Unified string                `json:"unified"`
	Binary  bool                  `json:"binary"`
}

func newShowJSON(c domain.UpdateCandidate, r app.ReviewDiff, capReview *app.ReviewCapabilities, capErr error) showJSON {
	s := showJSON{
		Candidate:           c,
		LocallyModified:     r.LocallyModified,
		RegisteredAvailable: r.RegisteredAvailable,
		Capabilities:        capReview,
		Unanalyzed:          flattenUnanalyzed(capReview),
	}
	if capErr != nil {
		s.CapabilitiesError = capErr.Error()
	}
	if r.Split() {
		s.RegisteredToInstalled = fileDiffsJSON(r.User)
		s.RegisteredToUpstream = fileDiffsJSON(r.Author)
	} else {
		s.InstalledToUpstream = fileDiffsJSON(r.Installed)
	}
	return s
}

func fileDiffsJSON(diffs []app.FileDiff) []fileDiffJSON {
	out := make([]fileDiffJSON, 0, len(diffs))
	for _, d := range diffs {
		out = append(out, fileDiffJSON{Path: d.Path, Change: d.Change, Unified: d.Unified, Binary: d.Binary})
	}
	return out
}

func (r *runner) applyCmd() *cobra.Command {
	var yes, dryRun, all bool
	c := &cobra.Command{
		Use:               "apply <skill>... | --all [--yes] [--dry-run]",
		Short:             text.CLIApplyShort,
		Long:              text.CLIApplyLong,
		ValidArgsFunction: r.completeCandidates(true),
		Args: func(_ *cobra.Command, args []string) error {
			switch {
			case all && len(args) > 0:
				return failText(text.CLIMsgApplyBoth)
			case !all && len(args) == 0:
				return failText(text.CLIMsgApplyWhat)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			if err := r.refuseInterrupted(a); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			plan, err := r.applyPlan(out, a, args, all)
			if err != nil || len(plan) == 0 {
				return err
			}
			fmt.Fprint(out, text.CLIMsgPlanHeader)
			tw := table(out)
			web := false
			for _, c := range plan {
				if c.Web != nil {
					web = true
					fmt.Fprint(tw, text.WebPlanRow(text.SafeLine(c.Target), c.ID, webHost(c), shortSHA(c.ToSHA), labelNames(c.Labels)))
					continue
				}
				fmt.Fprintf(tw, text.CLIFmtPlanRow, text.SafeLine(c.Target), c.ID, shortSHA(c.ToCommit), shortSHA(c.ToSHA), labelNames(c.Labels))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			if web {
				fmt.Fprintln(out, text.WebNoCommits())
			}
			r.printApplyCapabilities(out, a, plan, all)
			if dryRun {
				fmt.Fprint(out, text.CLIMsgDryRun)
				return nil
			}
			if !yes {
				if !r.env.Interactive {
					return failText(text.CLIMsgNeedsYes)
				}
				if !r.confirm(out, text.CLIMsgConfirmApply) {
					return failText(text.CLIMsgNotConfirmed)
				}
			}
			// The approval names exactly the candidates printed above.
			approvals := make([]updates.Approval, 0, len(plan))
			for _, c := range plan {
				approvals = append(approvals, updates.Approval{CandidateID: c.ID, ToSHA: c.ToSHA})
			}
			var results []updates.ApplyResult
			if all {
				results = a.ApplyAll(r.ctx, approvals)
			} else {
				for _, ap := range approvals {
					res, _ := a.Apply(r.ctx, ap) //nolint:errcheck // the error is res.Err, reported per target.
					results = append(results, res)
					if isInterruptedErr(res.Err) {
						break
					}
				}
			}
			return reportApply(out, plan, results)
		},
	}
	c.Flags().BoolVar(&all, "all", false, text.CLIFlagAll)
	c.Flags().BoolVar(&yes, "yes", false, text.CLIFlagYes)
	c.Flags().BoolVar(&dryRun, "dry-run", false, text.CLIFlagDryRun)
	return c
}

// applyPlan returns the candidates to apply. Named skills must each have a
// candidate that is not blocked; --all leaves out the locally modified and
// the blocked ones and says which.
func (r *runner) applyPlan(out io.Writer, a *app.App, refs []string, all bool) ([]domain.UpdateCandidate, error) {
	var plan []domain.UpdateCandidate
	if !all {
		for _, ref := range refs {
			c, err := r.candidateFor(a, ref)
			if err != nil {
				return nil, err
			}
			if c.State == domain.CandidateBlocked {
				return nil, fail(text.CLIMsgBlocked, text.SafeLine(c.Target), text.BlockReason(c.BlockReason))
			}
			if !containsCandidate(plan, c.ID) {
				plan = append(plan, c)
			}
		}
		return plan, nil
	}
	cands, err := a.Candidates()
	if err != nil {
		return nil, err
	}
	var left []string
	for _, c := range cands {
		switch {
		case c.State == domain.CandidateBlocked:
			left = append(left, fmt.Sprintf(text.CLIFmtExcludedBlock, text.SafeLine(c.Target), text.BlockReason(c.BlockReason)))
		case isLocallyModified(c):
			left = append(left, fmt.Sprintf(text.CLIFmtExcludedLocal, text.SafeLine(c.Target)))
		default:
			plan = append(plan, c)
		}
	}
	if len(left) > 0 {
		fmt.Fprint(out, text.CLIMsgExcludedHeader)
		tw := table(out)
		for _, l := range left {
			fmt.Fprint(tw, l)
		}
		if err := tw.Flush(); err != nil {
			return nil, err
		}
	}
	if len(plan) == 0 {
		fmt.Fprint(out, text.CLIMsgNothingToApply)
	}
	return plan, nil
}

func containsCandidate(cs []domain.UpdateCandidate, id string) bool {
	for _, c := range cs {
		if c.ID == id {
			return true
		}
	}
	return false
}

// reportApply prints the result of each target; any rejection or failure
// makes the exit code 2, except an interruption which returns context.Canceled.
func reportApply(out io.Writer, plan []domain.UpdateCandidate, results []updates.ApplyResult) error {
	failed := false
	canceled := false
	for i, res := range results {
		target := res.Target
		if target == "" && i < len(plan) {
			target = plan[i].Target
		}
		target = text.SafeLine(target)
		switch res.Outcome {
		case updates.OutcomeApplied:
			fmt.Fprintf(out, text.CLIFmtApplied, target, res.SnapshotID)
		case updates.OutcomeRejected:
			if isInterruptedErr(res.Err) {
				canceled = true
				fmt.Fprintf(out, text.CLIFmtNotAppliedInterrupted, target, text.Safe(explain(res.Err)))
				continue
			}
			failed = true
			fmt.Fprintf(out, text.CLIFmtRejected, target, text.Safe(explain(res.Err)))
		case updates.OutcomeExcluded:
			fmt.Fprintf(out, text.CLIFmtExcluded, target)
		default:
			if isInterruptedErr(res.Err) {
				canceled = true
				fmt.Fprintf(out, text.CLIFmtNotAppliedInterrupted, target, text.Safe(explain(res.Err)))
				continue
			}
			failed = true
			fmt.Fprintf(out, text.CLIFmtFailed, target, text.Safe(explain(res.Err)))
		}
	}
	if canceled {
		for i := len(results); i < len(plan); i++ {
			fmt.Fprintf(out, text.CLIFmtNotAppliedInterrupted, text.SafeLine(plan[i].Target), text.Safe(text.CLIMsgCanceled))
		}
		return context.Canceled
	}
	if failed {
		return failText(text.CLIMsgSomeNotApplied)
	}
	return nil
}

func (r *runner) skipCmd() *cobra.Command {
	var dryRun bool
	c := &cobra.Command{
		Use:               "skip <skill> [--dry-run]",
		Short:             text.CLISkipShort,
		Args:              exactArgs(1),
		ValidArgsFunction: r.completeCandidates(false),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			if err := r.refuseInterrupted(a); err != nil {
				return err
			}
			c, err := r.candidateFor(a, args[0])
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if dryRun {
				if c.Web != nil {
					fmt.Fprint(out, text.WebSkipPlan(webHost(c), text.SafeLine(c.Target)))
				} else {
					fmt.Fprintf(out, text.CLIFmtSkipPlan, shortSHA(c.ToCommit), text.SafeLine(c.Target))
				}
				fmt.Fprint(out, text.CLIMsgDryRun)
				return nil
			}
			if err := a.Skip(r.ctx, updates.Approval{CandidateID: c.ID, ToSHA: c.ToSHA}); err != nil {
				return err
			}
			if c.Web != nil {
				fmt.Fprint(out, text.WebSkipped(webHost(c), text.SafeLine(c.Target)))
			} else {
				fmt.Fprintf(out, text.CLIFmtSkipped, shortSHA(c.ToCommit), text.SafeLine(c.Target))
			}
			return nil
		},
	}
	c.Flags().BoolVar(&dryRun, "dry-run", false, text.CLIFlagDryRun)
	return c
}

// webHost is the website of a candidate from one.
func webHost(c domain.UpdateCandidate) string { return text.WebHost(c.Web.SourceURL) }
