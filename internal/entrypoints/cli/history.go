package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/updates"
)

func (r *runner) historyCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "history [--json]",
		Short: text.CLIHistoryShort,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			entries, err := a.History()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return writeJSON(out, entries)
			}
			if len(entries) == 0 {
				fmt.Fprint(out, text.CLIMsgNoHistory)
				return nil
			}
			// The sites only decorate the lines: an unreadable lock must not
			// hide the history.
			sites, _ := a.WebSkills() //nolint:errcheck
			// An install of several skills (--from-lock) names them: the
			// journal line only names the operation.
			var installs []domain.HistoryEntry
			for _, e := range entries {
				if e.Target == "v2:"+string(app.ActionInstall) {
					installs = append(installs, e)
				}
			}
			ops := a.Operations(r.ctx, installs)
			tw := table(out)
			fmt.Fprint(tw, text.CLIHdrHistory)
			for _, e := range entries {
				from, to := shortSHA(e.FromSHA), shortSHA(e.ToSHA)
				// A website has no commits, and an edited skill of one records
				// the lock's digest; the site stands for both versions.
				if host, web := sites[e.Target]; web || isWebDigest(e.FromSHA) {
					from, to = orNone(""), text.WebSiteName(host)
				}
				detail := text.SafeLine(e.Detail)
				if keys := ops[e.SnapshotID].Keys; len(keys) > 1 && strings.HasPrefix(e.Target, "v2:") {
					detail = text.SkillsNamed(keys) + "; " + detail
				}
				fmt.Fprintf(tw, text.CLIFmtHistory, formatTime(e.At), text.HistoryAction(e.Action), text.SafeLine(e.Target),
					from, to, orNone(text.SafeLine(e.SnapshotID)), orNone(detail))
			}
			return tw.Flush()
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, text.CLIFlagJSON)
	return c
}

func (r *runner) undoCmd() *cobra.Command {
	var to string
	var dryRun, yes bool
	var plan string
	c := &cobra.Command{
		Use:               "undo <skill> [--to <snapshot>] [--dry-run] [--yes --plan <id>]",
		Short:             text.CLIUndoShort,
		Long:              text.UndoLong,
		Example:           text.CLIUndoExample,
		Args:              exactArgs(1),
		ValidArgsFunction: r.completeUndoTargets,
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.HasPrefix(args[0], "v2:") {
				return r.undoV2(cmd, approval{yes: yes, plan: plan, dryRun: dryRun}, args[0], to, cmd.Flags().Changed("to"))
			}
			if yes || plan != "" {
				return failText(text.UndoFlagsV2Only)
			}
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			if err := r.refuseInterrupted(a); err != nil {
				return err
			}
			target, err := r.resolve(a, args[0])
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if dryRun {
				// The undo itself refuses while a version 2 operation is
				// pending; its dry run says so too (A5 of L51).
				if pending, err := a.ManagedPending(); err != nil || pending {
					if err != nil {
						return err
					}
					return failText(text.V2OperationPending)
				}
				from := text.CLIMsgUndoLatest
				if to != "" {
					from = fmt.Sprintf(text.CLIFmtUndoSnapshot, text.SafeLine(to))
				}
				fmt.Fprintf(out, text.CLIFmtUndoPlan, text.SafeLine(target), from)
				fmt.Fprint(out, text.CLIMsgDryRun)
				return nil
			}
			req := updates.UndoRequest{Target: target, SnapshotID: to}
			res, err := a.Undo(r.ctx, req)
			if errors.Is(err, updates.ErrUndoNeedsConfirmation) {
				// The current folder is already saved, with keep set.
				fmt.Fprintf(out, text.CLIFmtUndoChanged, text.SafeLine(target), text.SafeLine(res.SavedSnapshotID))
				if !r.env.Interactive {
					return failText(text.CLIMsgUndoNeedsTerminal)
				}
				if !r.confirm(out, text.CLIMsgConfirmUndo) {
					return failText(text.CLIMsgNotConfirmed)
				}
				req.SnapshotID, req.Confirm = res.SnapshotID, true
				res, err = a.Undo(r.ctx, req)
			}
			switch {
			case errors.Is(err, updates.ErrNothingToUndo):
				return fail(text.CLIMsgNothingToUndo, text.SafeLine(target))
			case errors.Is(err, updates.ErrSnapshotNotFound):
				return fail(text.CLIMsgSnapshotNotFound, text.SafeLine(target))
			case err != nil:
				return err
			}
			fmt.Fprintf(out, text.CLIFmtUndone, text.SafeLine(target), text.SafeLine(res.SnapshotID))
			if res.Detail != "" {
				fmt.Fprintf(out, text.CLIFmtDetail, text.SafeLine(res.Detail))
			}
			return nil
		},
	}
	c.Flags().StringVar(&to, "to", "", text.CLIFlagTo)
	c.Flags().BoolVar(&dryRun, "dry-run", false, text.CLIFlagDryRun)
	c.Flags().BoolVar(&yes, "yes", false, text.FlagUndoYes)
	c.Flags().StringVar(&plan, "plan", "", text.FlagUndoPlan)
	_ = c.RegisterFlagCompletionFunc("to", r.completeUndoSnapshots)
	return c
}

func (r *runner) recoverCmd() *cobra.Command {
	var dryRun bool
	c := &cobra.Command{
		Use:   "recover [--dry-run]",
		Short: text.CLIRecoverShort,
		Long:  text.CLIRecoverLong,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), false)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if dryRun {
				// A pending version 2 operation is what recover resolves
				// first (A5 of L51).
				pending, err := a.ManagedPending()
				if err != nil {
					return err
				}
				if pending {
					fmt.Fprint(out, text.ManagedPendingPlan)
					fmt.Fprint(out, text.CLIMsgDryRun)
					return nil
				}
				op, ok, err := a.Interrupted()
				if err != nil {
					return err
				}
				if !ok {
					fmt.Fprint(out, text.RecoverNoOp)
				} else {
					fmt.Fprintf(out, text.CLIFmtRecoverPlan, text.SafeLine(op.Target), text.SafeLine(op.RestoreSnapshotID), opKind(op.Kind), formatTime(op.StartedAt))
				}
				if orphan, err := a.OrphanStaging(); err != nil {
					return err
				} else if orphan {
					fmt.Fprint(out, text.CLIMsgRecoverWouldClear)
				}
				fmt.Fprint(out, text.CLIMsgDryRun)
				return nil
			}
			rec, err := a.RecoverOperation(r.ctx)
			if rec.Version == 2 {
				return r.recoverV2(out, a, rec, err)
			}
			res := rec.V1
			switch {
			case errors.Is(err, updates.ErrNoOperation):
				fmt.Fprint(out, text.RecoverNoOp)
				return nil
			case err != nil:
				if msg, ok := text.Refusal(err, app.Request{}); ok {
					return fail("%s", msg)
				}
				return err
			default:
				fmt.Fprint(out, text.RecoveryV1(res, rec.Leftovers))
			}
			return nil
		},
	}
	c.Flags().BoolVar(&dryRun, "dry-run", false, text.CLIFlagDryRun)
	return c
}

// isWebDigest reports a wellKnownDigest, which only a website skill records,
// even one that has left the lock.
func isWebDigest(sha string) bool { return strings.HasPrefix(sha, "sha256:") }
