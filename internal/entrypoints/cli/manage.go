package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// The version 2 commands (docs/design-v2.md section 10): every one shows
// its plan with the identifier the approval binds, and runs it only on a
// yes in a terminal or with --yes --plan <id>, an identifier the user saw
// (section 11, point 8, and section 14). A plan that changed is refused and
// the regenerated one never runs. Every text comes from
// internal/entrypoints/text.

// approval holds the flags every version 2 command that writes takes.
type approval struct {
	yes    bool
	plan   string
	dryRun bool
}

func (ap *approval) flags(c *cobra.Command) {
	c.Flags().BoolVar(&ap.yes, "yes", false, text.FlagYes)
	c.Flags().StringVar(&ap.plan, "plan", "", text.FlagPlan)
	c.Flags().BoolVar(&ap.dryRun, "dry-run", false, text.FlagDryRun)
}

// check refuses --yes without --plan, and --plan without --yes, before
// anything is read.
func (ap approval) check() error {
	switch {
	case ap.yes && ap.plan == "":
		return failText(text.YesNeedsPlan)
	case ap.plan != "" && !ap.yes:
		return failText(text.PlanWithoutYes)
	}
	return nil
}

// token is the identifier the user approves. An install's plan covers the
// time its lock entries record, fixed when it was first planned; the token
// carries it, in Unix milliseconds, so that --yes --plan in another process
// plans exactly the same install again.
func token(p app.Proposal) string {
	var at time.Time
	switch {
	case p.Request.Install != nil:
		at = p.Request.Install.At
	case p.Request.Lock != nil:
		at = p.Request.Lock.At
	default:
		return p.PlanID
	}
	if p.PlanID == "" {
		return ""
	}
	return p.PlanID + "@" + strconv.FormatInt(at.UnixMilli(), 10)
}

// splitToken splits a token into the plan identifier and, for an install,
// the time it carries.
func splitToken(tok string) (id string, at time.Time, ok bool) {
	id, ms, found := strings.Cut(tok, "@")
	if !found {
		return id, time.Time{}, false
	}
	n, err := strconv.ParseInt(ms, 10, 64)
	if err != nil {
		return id, time.Time{}, false
	}
	return id, time.UnixMilli(n).UTC(), true
}

// applyFn runs an approved plan.
type applyFn func(a *app.App, p app.Proposal, approvedID string) (app.Result, error)

func applyPlan(r *runner) applyFn {
	return func(a *app.App, p app.Proposal, id string) (app.Result, error) {
		return a.ApplyPlan(r.ctx, p.Request, id)
	}
}

// decide shows the plan p and runs it with apply once approved: --dry-run
// stops after showing it, --yes approves the identifier of --plan, and
// otherwise a terminal asks. req is what the user asked for, to explain a
// refusal.
func (r *runner) decide(cmd *cobra.Command, a *app.App, ap approval, p app.Proposal, apply applyFn) (err error) {
	out := cmd.OutOrStdout()
	// A copy staged its files to be reviewed: whatever stops it before it is
	// applied discards them. Applying discards them itself.
	applied := false
	defer func() {
		if derr := discardUnless(applied, p); derr != nil {
			err = errors.Join(err, derr)
		}
	}()
	if p.PlanID == "" {
		if p.Repair != nil && p.Repair.Reinstall != nil {
			fmt.Fprint(out, text.Reinstall(p.Repair.Reinstall))
			return nil
		}
		return failText(text.NoPlanToApply)
	}
	fmt.Fprint(out, text.Proposal(p))
	if !ap.yes || ap.dryRun {
		fmt.Fprint(out, text.PlanID(token(p)))
	}
	if ap.dryRun {
		// A dry run refuses what the run would refuse first (B5).
		if err := a.CheckPending(); err != nil {
			return r.refuse(err, p.Request, app.Proposal{})
		}
		fmt.Fprint(out, text.DryRun)
		return nil
	}
	approved := p.PlanID
	switch {
	case ap.yes:
		approved, _, _ = splitToken(ap.plan)
	case !r.env.Interactive:
		return failText(text.NeedsTerminal)
	case !r.confirm(out, text.ConfirmPlan):
		return failText(text.NotConfirmed)
	}
	applied = true
	res, err := apply(a, p, approved)
	if ap.yes && !res.ClosePending {
		fmt.Fprint(out, text.PlanID(token(p)))
	}
	return r.report(cmd, p.Request, res, err)
}

// discardUnless discards the staged files of p unless it was applied.
func discardUnless(applied bool, p app.Proposal) error {
	if applied {
		return nil
	}
	return p.Discard()
}

// report prints what a plan that ran did. Once the operation ran (its
// snapshot is set) it is a success, and an error after it only a warning
// (A4 of L51).
func (r *runner) report(cmd *cobra.Command, req app.Request, res app.Result, err error) error {
	if res.ClosePending {
		return fail("%s", text.ClosePending(res.Committed, res.SnapshotID, err))
	}
	if res.SnapshotID != "" {
		fmt.Fprint(cmd.OutOrStdout(), text.Done(res))
		if err != nil {
			fmt.Fprint(cmd.ErrOrStderr(), text.SupersedeWarning(err))
		}
		return nil
	}
	if err == nil {
		return nil
	}
	return r.refuse(err, req, res.Proposal)
}

// refuse explains an error of a version 2 operation. now is the plan as it
// is now, when planning again gave another one.
func (r *runner) refuse(err error, req app.Request, now app.Proposal) error {
	if errors.Is(err, app.ErrPlanChanged) && now.PlanID != "" {
		return fail("%s", text.PlanChanged(token(now)))
	}
	if msg, ok := text.Refusal(err, req); ok {
		return fail("%s", msg)
	}
	return err
}

// planned plans req and shows and runs it.
func (r *runner) planned(cmd *cobra.Command, ap approval, req app.Request) error {
	if err := ap.check(); err != nil {
		return err
	}
	a, err := r.facade(cmd.ErrOrStderr(), true)
	if err != nil {
		return err
	}
	p, err := a.Plan(r.ctx, req)
	if err != nil {
		return r.refuse(err, req, app.Proposal{})
	}
	return r.decide(cmd, a, ap, p, applyPlan(r))
}

func (r *runner) skillsCmd() *cobra.Command {
	c := group("skills", text.SkillsShort)
	c.AddGroup(
		&cobra.Group{ID: text.CLIGroupInspectionID, Title: text.CLIGroupInspectionTitle},
		&cobra.Group{ID: text.CLIGroupCatalogID, Title: text.CLIGroupCatalogTitle},
		&cobra.Group{ID: text.CLIGroupManagementID, Title: text.CLIGroupManagementTitle},
	)
	c.AddCommand(
		withGroup(text.CLIGroupInspectionID, r.skillsListCmd()),
		withGroup(text.CLIGroupInspectionID, r.skillsShowCmd()),
		withGroup(text.CLIGroupInspectionID, r.skillsWeightCmd()),
		withGroup(text.CLIGroupInspectionID, r.skillsSimilarCmd()),
		withGroup(text.CLIGroupInspectionID, r.skillsThemesCmd()),
		withGroup(text.CLIGroupInspectionID, r.skillsSummarizeCmd()),
		withGroup(text.CLIGroupCatalogID, r.searchCmd()),
		withGroup(text.CLIGroupCatalogID, r.popularCmd()),
		withGroup(text.CLIGroupManagementID, r.installCmd()),
		withGroup(text.CLIGroupManagementID, r.removeCmd()),
		withGroup(text.CLIGroupManagementID, r.keyCmd(text.DisableUse, text.DisableShort, text.DisableLong, app.ActionDisable)),
		withGroup(text.CLIGroupManagementID, r.keyCmd(text.EnableUse, text.EnableShort, "", app.ActionEnable)),
		withGroup(text.CLIGroupManagementID, r.linkCmd(text.UnlinkUse, text.UnlinkShort, text.UnlinkLong, app.ActionUnlink, "from", text.FlagFrom)),
		withGroup(text.CLIGroupManagementID, r.linkCmd(text.LinkUse, text.LinkShort, "", app.ActionLink, "to", text.FlagLinkTo)),
		withGroup(text.CLIGroupManagementID, r.adoptOffCmd()),
	)
	return c
}

// keyCmd is a command that acts on one skill by its store key.
func (r *runner) keyCmd(use, short, long string, action app.Action) *cobra.Command {
	var ap approval
	complete := r.completeSkills(false, false, false)
	if action == app.ActionEnable {
		complete = r.completeParked
	}
	c := &cobra.Command{
		Use: use, Short: short, Long: long, Args: exactArgs(1),
		ValidArgsFunction: complete,
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.planned(cmd, ap, app.Request{Action: action, Key: args[0]})
		},
	}
	ap.flags(c)
	return c
}

// removeCmd removes one skill by exact target or store key, optionally
// authorizing confirmed provider zones via --allow-provider.
func (r *runner) removeCmd() *cobra.Command {
	var ap approval
	var allowProvider bool
	c := &cobra.Command{
		Use: text.RemoveUse, Short: text.RemoveShort, Long: text.RemoveLong, Args: exactArgs(1),
		ValidArgsFunction: r.completeSkills(false, true, false),
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.planned(cmd, ap, app.Request{
				Action:        app.ActionRemove,
				Key:           args[0],
				AllowProvider: allowProvider,
			})
		},
	}
	c.Flags().BoolVar(&allowProvider, "allow-provider", false, text.FlagAllowProvider)
	ap.flags(c)
	return c
}

// linkCmd is unlink or link: a skill and the harness named by flag.
func (r *runner) linkCmd(use, short, long string, action app.Action, flag, usage string) *cobra.Command {
	var ap approval
	var harness string
	c := &cobra.Command{
		Use: use, Short: short, Long: long, Args: exactArgs(1),
		ValidArgsFunction: r.completeSkills(false, false, false),
		RunE: func(cmd *cobra.Command, args []string) error {
			if harness == "" {
				return fail("%s", text.NeedsHarness(cmd.CommandPath(), flag))
			}
			return r.planned(cmd, ap, app.Request{Action: action, Key: args[0], Harness: harness})
		},
	}
	c.Flags().StringVar(&harness, flag, "", usage)
	_ = c.MarkFlagRequired(flag)
	_ = c.RegisterFlagCompletionFunc(flag, r.completeHarnesses(false))
	ap.flags(c)
	return c
}

func (r *runner) adoptOffCmd() *cobra.Command {
	var ap approval
	c := &cobra.Command{
		Use: text.AdoptOffUse, Short: text.AdoptOffShort, Long: text.AdoptOffLong, Args: exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return r.planned(cmd, ap, app.Request{Action: app.ActionAdoptOff})
		},
	}
	ap.flags(c)
	return c
}

func (r *runner) installCmd() *cobra.Command {
	var ap approval
	var targets []string
	var li lockInstall
	c := &cobra.Command{
		Use: text.InstallUse, Short: text.InstallShort, Long: text.InstallLong + "\n\n" + text.CLIInstallCapabilitiesNote + "\n\n" + text.InstallLockLong,
		Example: text.CLIInstallExample,
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("from-lock") {
				return nil
			}
			return exactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := li.check(ap, args, cmd.Flags().Changed); err != nil {
				return err
			}
			if cmd.Flags().Changed("from-lock") {
				return r.installFromLock(cmd, ap, li, targets)
			}
			if err := ap.check(); err != nil {
				return err
			}
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			return r.reviewed(cmd, a, ap, app.ActionInstall, args[0], targets)
		},
	}
	c.Flags().StringSliceVar(&targets, "to", nil, text.FlagTargets)
	_ = c.RegisterFlagCompletionFunc("to", r.completeHarnesses(true))
	c.Flags().StringVar(&li.path, "from-lock", "", text.FlagFromLock)
	c.Flags().StringArrayVar(&li.skills, "skill", nil, text.FlagSkill)
	c.Flags().BoolVar(&li.recorded, "recorded", false, text.FlagRecorded)
	c.Flags().BoolVar(&li.json, "json", false, text.CLIFlagJSON)
	ap.flags(c)
	return c
}

// reviewed resolves input and shows its review, the diff of the prepared
// revision the plan covers (A2 of L51), then plans installing it, or
// reinstalling it when action is ActionReinstall, in targets (the proposed
// ones when there are none), and shows and runs that plan. With --yes, the
// plan is made again with the time the approved token carries. A revision
// that does not run, shown, refused or not confirmed, is discarded: the home
// stays as it was (B2).
func (r *runner) reviewed(cmd *cobra.Command, a *app.App, ap approval, action app.Action, input string, targets []string) (err error) {
	req := app.Request{Action: action, Install: &app.InstallRequest{Revision: app.Revision{Input: input}}}
	rev, err := a.ResolveInstall(r.ctx, input)
	if err != nil {
		return r.refuse(err, req, app.Proposal{})
	}
	ran := false
	defer func() {
		if !ran {
			err = errors.Join(err, a.DiscardRevision(rev))
		}
	}()
	req.Install = &app.InstallRequest{Revision: rev}
	if len(targets) == 0 {
		if targets, err = a.ProposeTargets(r.ctx); err != nil {
			return err
		}
	}
	diffs, err := a.RevisionDiff(r.ctx, rev)
	if err != nil {
		return err
	}
	r.printInstallCapabilities(cmd.OutOrStdout(), a, rev)
	fmt.Fprint(cmd.OutOrStdout(), text.InstallReview(rev, diffs))
	var p app.Proposal
	switch _, at, ok := splitToken(ap.plan); {
	case ap.yes && ok:
		// The approved plan: the same revision, targets and time.
		req.Install = &app.InstallRequest{Revision: rev, Targets: targets, At: at}
		p, err = a.Plan(r.ctx, req)
	case action == app.ActionReinstall:
		p, err = a.PlanReinstall(r.ctx, rev, targets)
	default:
		p, err = a.PlanInstall(r.ctx, rev, targets)
	}
	if err != nil {
		return r.refuse(err, req, app.Proposal{})
	}
	return r.decide(cmd, a, ap, p, func(a *app.App, p app.Proposal, id string) (app.Result, error) {
		res, err := a.ApplyPlan(r.ctx, p.Request, id)
		ran = res.SnapshotID != "" || res.ClosePending
		return res, err
	})
}

type doctorFindingJSON struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Skill     string   `json:"skill,omitempty"`
	Name      string   `json:"name,omitempty"`
	LockKey   string   `json:"lock_key,omitempty"`
	Paths     []string `json:"paths,omitempty"`
	Target    string   `json:"target,omitempty"`
	Related   []string `json:"related,omitempty"`
	Harnesses []string `json:"harnesses,omitempty"`
	Skills    []string `json:"skills,omitempty"`
}

func toDoctorJSON(findings []app.Finding) []doctorFindingJSON {
	out := make([]doctorFindingJSON, 0, len(findings))
	for _, f := range findings {
		out = append(out, doctorFindingJSON{
			ID:        f.ID,
			Kind:      f.Kind,
			Skill:     f.Skill,
			Name:      f.Name,
			LockKey:   f.LockKey,
			Paths:     f.Paths,
			Target:    f.Target,
			Related:   f.Related,
			Harnesses: f.Harnesses,
			Skills:    f.Skills,
		})
	}
	return out
}

func (r *runner) doctorCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use: text.DoctorUse, Short: text.DoctorShort, Long: text.DoctorLong,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fail(text.CLIMsgUnknownCommand, cmd.Name()+" "+args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			report, err := a.DoctorReport(r.ctx)
			if err != nil {
				return err
			}
			findings := report.Findings
			r.warnUnread(cmd.ErrOrStderr(), report.Unread)
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), toDoctorJSON(findings))
			}
			fmt.Fprint(cmd.OutOrStdout(), text.Findings(findings))
			return nil
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, text.CLIFlagJSON)
	c.AddCommand(r.fixCmd())
	return c
}

// reinstallRepair is Doctor's repair of a lock entry without its folder.
const reinstallRepair = "reinstall"

// missingFindingPrefix starts the finding of a skill the project lock records
// and the project lacks (docs/design-v3.md 6.4).
const missingFindingPrefix = "missing_in_project:"

func (r *runner) fixCmd() *cobra.Command {
	var ap approval
	var kind, canonical string
	var targets []string
	var approveWarnings bool
	c := &cobra.Command{
		Use: text.FixUse, Short: text.FixShort, Long: text.FixLong,
		Example: text.CLIFixExample, Args: exactArgs(1),
		ValidArgsFunction: r.completeFindings,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := ap.check(); err != nil {
				return err
			}
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			req := app.Request{Action: app.ActionRepair, Finding: args[0], Repair: kind, Canonical: canonical}
			if name, ok := strings.CutPrefix(args[0], missingFindingPrefix); ok {
				// --to and --canonical belong to other repairs: refused as with
				// any finding, before anything is resolved or planned.
				if len(targets) > 0 {
					return failText(text.ToNeedsReinstall)
				}
				if canonical != "" {
					return r.refuse(&app.RefusalError{Kind: app.ErrCanonicalNotUsed, Err: app.ErrCanonicalNotUsed}, req, app.Proposal{})
				}
				return r.fixMissing(cmd, a, ap, name, args[0], kind, approveWarnings)
			}
			if approveWarnings {
				return failText(text.ApproveWarningsOnlyMissing)
			}
			if kind == "" {
				o, err := a.Repairs(r.ctx, args[0])
				if err != nil {
					return r.refuse(err, req, app.Proposal{})
				}
				switch len(o.Repairs) {
				case 0:
					return fail("%s", text.NoRepair(o))
				case 1:
					req.Repair = o.Repairs[0]
				default:
					return fail("%s", text.ChooseRepair(o))
				}
			}
			if len(targets) > 0 && req.Repair != reinstallRepair {
				return failText(text.ToNeedsReinstall)
			}
			p, err := a.Plan(r.ctx, req)
			if err != nil {
				return r.refuse(err, req, app.Proposal{})
			}
			if p.PlanID == "" && p.Repair != nil && p.Repair.Reinstall != nil && p.Repair.Reinstall.Input != "" {
				// The reinstall repair has no plan of its own: it is the
				// install review of the entry's source, then a plan that
				// replaces the entry.
				fmt.Fprint(cmd.OutOrStdout(), text.Reinstall(p.Repair.Reinstall))
				return r.reviewed(cmd, a, ap, app.ActionReinstall, p.Repair.Reinstall.Input, targets)
			}
			return r.decide(cmd, a, ap, p, applyPlan(r))
		},
	}
	c.Flags().StringVar(&kind, "repair", "", text.FlagRepair)
	c.Flags().StringVar(&canonical, "canonical", "", text.FlagCanonical)
	c.Flags().StringSliceVar(&targets, "to", nil, text.FlagFixTo)
	c.Flags().BoolVar(&approveWarnings, "approve-warnings", false, text.FlagApproveWarnings)
	_ = c.RegisterFlagCompletionFunc("repair", r.completeRepairs)
	_ = c.RegisterFlagCompletionFunc("to", r.completeHarnesses(true))
	ap.flags(c)
	return c
}

// undoV2 undoes the version 2 operation of the journal line target, the
// one of snapshot or, without it, the last one, through the same approval
// as every plan.
func (r *runner) undoV2(cmd *cobra.Command, ap approval, target, snapshot string, toSet bool) error {
	if err := ap.check(); err != nil {
		return err
	}
	if toSet && snapshot == "" {
		return fail(text.CLIUndoNoSnapshot, text.SafeLine(target))
	}
	a, err := r.facade(cmd.ErrOrStderr(), true)
	if err != nil {
		return err
	}
	journal, err := a.History()
	if err != nil {
		return err
	}
	undone := map[string]bool{}
	for i := range journal {
		h := &journal[i]
		if h.Action == domain.ActionUndone && strings.HasPrefix(h.Target, "v2:") {
			if id := undoDetailSnapshot(h.Detail); id != "" {
				undone[id] = true
			}
		}
	}
	var line *domain.HistoryEntry
	sawApplied := false
	for i := range journal {
		h := &journal[i]
		if h.Target != target || h.SnapshotID == "" {
			continue
		}
		if snapshot != "" {
			if h.SnapshotID == snapshot {
				line = h
			}
			continue
		}
		if h.Action == domain.ActionApplied {
			sawApplied = true
			if !undone[h.SnapshotID] {
				line = h
			}
		}
	}
	if line == nil {
		if snapshot == "" && sawApplied {
			return r.refuse(app.ErrNothingToUndo, app.Request{Action: app.ActionUndo}, app.Proposal{})
		}
		return fail("%s", text.UndoLineNotFound(target, snapshot))
	}
	req := app.Request{Action: app.ActionUndo, Snapshot: line.SnapshotID}
	p, err := a.PlanUndo(r.ctx, line.SnapshotID)
	if err != nil {
		return r.refuse(err, req, app.Proposal{})
	}
	return r.decide(cmd, a, ap, p, func(a *app.App, p app.Proposal, id string) (app.Result, error) {
		done, err := a.UndoOperation(r.ctx, app.UndoLine{Target: line.Target, SnapshotID: line.SnapshotID, PlanID: id})
		return done.V2, err
	})
}

// recoverV2 resolves a pending version 2 operation and tells what it did,
// and whether a version 1 operation is still pending after it.
func (r *runner) recoverV2(out io.Writer, a *app.App, rec app.Recovery, err error) error {
	if err != nil && !rec.V2.Resolved {
		if isInterruptedErr(err) {
			return err
		}
		if msg, ok := text.Refusal(err, app.Request{}); ok {
			return fail("%s", msg)
		}
		return fail("%s", text.RecoverFailed(err))
	}
	fmt.Fprint(out, text.Recovery(rec.V2))
	// An operation of several skills says which ones; a single one stays as
	// it was.
	if op, operr := a.Operation(r.ctx, rec.V2.SnapshotID); operr == nil && op.Action == string(app.ActionInstall) && len(op.Keys) > 1 {
		fmt.Fprint(out, text.RecoveredSkills(op.Keys))
	}
	if _, ok, ierr := a.Interrupted(); ierr == nil && ok {
		fmt.Fprint(out, text.V1StillPending)
	}
	if err != nil {
		fmt.Fprint(out, text.RecoverCleanupWarning(err))
	}
	return nil
}

func undoDetailSnapshot(detail string) string {
	for _, f := range strings.Fields(detail) {
		if id, ok := strings.CutPrefix(f, "undoes="); ok {
			return id
		}
	}
	return ""
}

// fixMissing brings back the skill name the project lock records and the
// project lacks: from GitHub after its review (install_in_project), or from
// the global copy that has its provenance and content (copy_from_global).
// A plan with warnings runs only with --approve-warnings. Nothing here writes
// the lock.
func (r *runner) fixMissing(cmd *cobra.Command, a *app.App, ap approval, name, finding, kind string, approve bool) error {
	offer, err := a.Repairs(r.ctx, finding)
	if err != nil {
		return r.refuse(err, app.Request{Action: app.ActionRepair, Finding: finding}, app.Proposal{})
	}
	if kind == "" {
		switch len(offer.Repairs) {
		case 0:
			return fail("%s", text.NoRepair(offer))
		case 1:
			kind = offer.Repairs[0]
		default:
			return fail("%s", text.ChooseRepair(offer))
		}
	}
	if !slices.Contains(offer.Repairs, kind) {
		if len(offer.Repairs) == 0 {
			return fail("%s", text.NoRepair(offer))
		}
		return r.refuse(app.ErrNotOffered, app.Request{Action: app.ActionRepair, Finding: finding, Repair: kind}, app.Proposal{})
	}
	if kind == app.RepairCopyFromGlobal {
		p, err := a.PlanCopyMissing(r.ctx, name)
		if err != nil {
			return r.refuse(err, app.Request{Action: app.ActionRestoreMissing}, app.Proposal{})
		}
		return r.decideMissing(cmd, a, ap, p, approve, nil)
	}
	return r.reviewedMissing(cmd, a, ap, name, approve)
}

// reviewedMissing resolves the skill the lock records, shows its review, then
// plans bringing it back and shows and runs that plan. A review that does not
// run, shown, refused or not confirmed, is discarded: the home stays as it was.
func (r *runner) reviewedMissing(cmd *cobra.Command, a *app.App, ap approval, name string, approve bool) (err error) {
	req := app.Request{Action: app.ActionRestoreMissing, Missing: &app.MissingRequest{Name: name}}
	rev, err := a.ResolveMissing(r.ctx, name)
	if err != nil {
		return r.refuse(err, req, app.Proposal{})
	}
	ran := false
	defer func() {
		if !ran {
			err = errors.Join(err, a.DiscardRevision(rev.Revision))
		}
	}()
	diffs, err := a.RevisionDiff(r.ctx, rev.Revision)
	if err != nil {
		return err
	}
	r.printInstallCapabilities(cmd.OutOrStdout(), a, rev.Revision)
	fmt.Fprint(cmd.OutOrStdout(), text.InstallReview(rev.Revision, diffs))
	p, err := a.PlanRestoreMissing(r.ctx, name, rev.Revision)
	if err != nil {
		return r.refuse(err, req, app.Proposal{})
	}
	return r.decideMissing(cmd, a, ap, p, approve, &ran)
}

// decideMissing shows and runs the plan that brings a missing skill back. A
// warning of the plan is approved only by --approve-warnings: without it the
// plan is shown, the command says how to approve, and nothing runs.
func (r *runner) decideMissing(cmd *cobra.Command, a *app.App, ap approval, p app.Proposal, approve bool, ran *bool) error {
	if p.Missing != nil && p.Missing.NeedsApproval && !approve && !ap.dryRun {
		fmt.Fprint(cmd.OutOrStdout(), text.Proposal(p))
		fmt.Fprint(cmd.OutOrStdout(), text.PlanID(token(p)))
		return failText(text.ApproveWarningsHint)
	}
	return r.decide(cmd, a, ap, p, func(a *app.App, p app.Proposal, id string) (app.Result, error) {
		req := p.Request
		if approve {
			req = req.WithApproval()
		}
		res, err := a.ApplyPlan(r.ctx, req, id)
		if ran != nil {
			*ran = res.SnapshotID != "" || res.ClosePending
		}
		return res, err
	})
}
