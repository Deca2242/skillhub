package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// skills install --from-lock (docs/design-v4.md section 3): read and classify
// another machine's lock, prepare the chosen rows, review them and approve one
// plan for all of them.

type lockInstall struct {
	path     string
	skills   []string
	recorded bool
	json     bool
}

// check refuses the combinations before anything is read. changed tells
// whether a flag was written.
func (li lockInstall) check(ap approval, args []string, changed func(string) bool) error {
	if !changed("from-lock") {
		if changed("skill") || changed("recorded") || changed("json") {
			return failText(text.LockOnlyFlags)
		}
		return nil
	}
	if len(args) > 0 {
		return failText(text.LockNeedsSource)
	}
	if err := ap.check(); err != nil {
		return err
	}
	if li.json && !ap.dryRun && !ap.yes {
		return failText(text.LockJSONNeeds)
	}
	return nil
}

func (r *runner) installFromLock(cmd *cobra.Command, ap approval, li lockInstall, targets []string) (err error) {
	a, err := r.facade(cmd.ErrOrStderr(), true)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	req := app.Request{Action: app.ActionInstallBatch}
	reading, err := a.ReadLockInstall(r.ctx, li.path)
	if err != nil {
		if msg, ok := text.LockReadProblem(li.path, err); ok {
			return failText(msg)
		}
		return r.refuse(err, req, app.Proposal{})
	}
	chosen := li.skills
	if len(chosen) == 0 {
		for _, row := range reading.Rows {
			if row.Preselect {
				chosen = append(chosen, row.Key)
			}
		}
	}
	if !li.json {
		fmt.Fprint(out, text.LockHeader(li.path, len(reading.Rows)))
		fmt.Fprint(out, text.LockList(reading.Rows, chosen))
	}
	doc := newLockDoc(li, reading, chosen)
	if len(chosen) == 0 {
		if li.json {
			return writeJSON(out, doc)
		}
		fmt.Fprint(out, text.LockNothing)
		return nil
	}

	batch, err := a.PrepareLockInstall(r.ctx, app.LockSelection{Path: li.path, Keys: chosen, Recorded: li.recorded})
	if err != nil {
		return r.refuse(err, req, app.Proposal{})
	}
	// Whatever stops the run before the plan is applied discards the batch.
	ran := false
	defer func() {
		if !ran {
			err = errors.Join(err, a.DiscardLockBatch(batch))
		}
	}()
	doc.addBatch(batch, reading.Rows)
	if len(batch.Prepared) == 0 {
		if li.json {
			if werr := writeJSON(out, doc); werr != nil {
				return werr
			}
		} else {
			fmt.Fprint(out, text.LockLeftOut(batch.Failed, reading.Rows))
		}
		return failText(text.LockNotPrepared())
	}
	if len(targets) == 0 {
		if targets, err = a.ProposeTargets(r.ctx); err != nil {
			return err
		}
	}
	if !li.json {
		fmt.Fprint(out, text.LockReviewHeader(len(batch.Prepared), batch.Recorded))
		for _, p := range batch.Prepared {
			fmt.Fprint(out, text.LockReviewSkill(p))
			r.printInstallCapabilities(out, a, p.Revision)
			if ap.dryRun {
				// Exactly the staged content the plan installs, as a single
				// install shows it.
				diffs, err := a.RevisionDiff(r.ctx, p.Revision)
				if err != nil {
					return err
				}
				fmt.Fprint(out, text.InstallReview(p.Revision, diffs))
			}
		}
		fmt.Fprint(out, text.LockAgents(targets))
		if !ap.dryRun {
			fmt.Fprint(out, text.LockReadContent())
		}
	}
	// The approved plan carries the time its lock entries record.
	if _, at, ok := splitToken(ap.plan); ap.yes && ok {
		batch.At = at
	}
	p, err := a.PlanLockInstall(r.ctx, batch, targets)
	if err != nil {
		return r.refuse(err, req, app.Proposal{})
	}
	apply := func(a *app.App, p app.Proposal, id string) (app.Result, error) {
		res, err := a.ApplyPlan(r.ctx, p.Request, id)
		ran = res.SnapshotID != "" || res.ClosePending
		return res, err
	}
	if li.json {
		doc.PlanID, doc.Targets = token(p), targets
		err = r.decideLockJSON(cmd, a, ap, p, apply, &doc)
	} else {
		if len(batch.Failed) > 0 {
			fmt.Fprint(out, text.LockLeftOut(batch.Failed, reading.Rows))
		}
		err = r.decide(cmd, a, ap, p, apply)
	}
	if err == nil && len(batch.Failed) > 0 {
		// As updates apply --all: what could be done is done, and the exit
		// code says something was left out.
		return failText(text.LockPartial(len(batch.Failed)))
	}
	return err
}

// decideLockJSON is decide for --json: it asks nothing and writes one document.
func (r *runner) decideLockJSON(cmd *cobra.Command, a *app.App, ap approval, p app.Proposal, apply applyFn, doc *lockDoc) error {
	out := cmd.OutOrStdout()
	if ap.dryRun {
		if err := a.CheckPending(); err != nil {
			return r.refuse(err, p.Request, app.Proposal{})
		}
		return writeJSON(out, doc)
	}
	approved, _, _ := splitToken(ap.plan)
	res, err := apply(a, p, approved)
	doc.Applied, doc.Snapshot = res.SnapshotID != "" && !res.ClosePending, res.SnapshotID
	if werr := writeJSON(out, doc); werr != nil {
		return werr
	}
	switch {
	case res.ClosePending:
		return fail("%s", text.ClosePending(res.Committed, res.SnapshotID, err))
	case res.SnapshotID != "":
		if err != nil {
			fmt.Fprint(cmd.ErrOrStderr(), text.SupersedeWarning(err))
		}
		return nil
	case err != nil:
		return r.refuse(err, p.Request, res.Proposal)
	}
	return nil
}

type lockDoc struct {
	Lock     string         `json:"lock"`
	Recorded bool           `json:"recorded"`
	Rows     []lockRowJSON  `json:"rows"`
	Prepared []lockPrepJSON `json:"prepared"`
	Failed   []lockFailJSON `json:"failed"`
	Targets  []string       `json:"targets"`
	PlanID   string         `json:"plan_id,omitempty"`
	Applied  bool           `json:"applied"`
	Snapshot string         `json:"snapshot_id,omitempty"`
}

type lockRowJSON struct {
	Key      string `json:"key"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
	Origin   string `json:"origin,omitempty"`
	Source   string `json:"source,omitempty"`
	Ref      string `json:"ref,omitempty"`
	Selected bool   `json:"selected"`
}

type lockPrepJSON struct {
	Key    string   `json:"key"`
	Commit string   `json:"commit,omitempty"`
	Site   string   `json:"site,omitempty"`
	Match  string   `json:"match"`
	Labels []string `json:"labels"`
}

type lockFailJSON struct {
	Key     string `json:"key"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func newLockDoc(li lockInstall, reading app.LockReading, chosen []string) lockDoc {
	d := lockDoc{Lock: li.path, Recorded: li.recorded, Rows: []lockRowJSON{},
		Prepared: []lockPrepJSON{}, Failed: []lockFailJSON{}, Targets: []string{}}
	for _, row := range reading.Rows {
		d.Rows = append(d.Rows, lockRowJSON{Key: row.Key, Status: string(row.Status), Reason: string(row.Reason),
			Origin: string(row.OriginKind), Source: row.Source, Ref: row.Ref, Selected: slices.Contains(chosen, row.Key)})
	}
	return d
}

func (d *lockDoc) addBatch(batch app.LockBatch, rows []app.LockRow) {
	for _, p := range batch.Prepared {
		labels := []string{}
		for _, l := range p.Revision.Prepared.Labels {
			labels = append(labels, string(l))
		}
		d.Prepared = append(d.Prepared, lockPrepJSON{Key: p.Row.Key, Commit: p.Revision.Commit,
			Site: p.Revision.Site, Match: string(p.Match), Labels: labels})
	}
	for _, f := range batch.Failed {
		var row app.LockRow
		if i := slices.IndexFunc(rows, func(r app.LockRow) bool { return r.Key == f.Key }); i >= 0 {
			row = rows[i]
		}
		d.Failed = append(d.Failed, lockFailJSON{Key: f.Key, Code: failureCode(f.Err), Message: text.LockFailureReason(f, row)})
	}
}

// failureCodes are the stable codes of --json for a skill left out; the first
// match wins.
var failureCodes = []struct {
	kind error
	code string
}{
	{app.ErrNoRecordedCommit, "no_recorded_commit"},
	{app.ErrNameMismatch, "name_mismatch"},
	{app.ErrSkillTooLarge, "too_large"},
	{app.ErrWebTooLarge, "too_large"},
	{app.ErrSkillUnsupportedFiles, "unsupported_files"},
	{app.ErrUnsafeWebFile, "unsupported_files"},
	{app.ErrRepoNotFound, "repo_not_found"},
	{app.ErrRefNotFound, "ref_not_found"},
	{app.ErrRateLimited, "rate_limited"},
	{app.ErrNotAuthenticated, "not_authenticated"},
	{app.ErrNoGitHubTool, "github_tool_missing"},
	{app.ErrBlobSHAMismatch, "blob_sha_mismatch"},
	{app.ErrGitHubUnavailable, "github_unavailable"},
	{app.ErrSiteUnavailable, "site_unavailable"},
	{app.ErrNoWellKnown, "no_well_known"},
	{app.ErrWebDigestMismatch, "digest_mismatch"},
	{app.ErrWebArchive, "web_archive"},
	{app.ErrNoSkill, "no_skill"},
	{app.ErrAmbiguousSkill, "ambiguous_skill"},
	{app.ErrLockedMismatch, "locked_mismatch"},
	{app.ErrKeyExists, "key_exists"},
	{app.ErrForeignZone, "foreign_zone"},
}

func failureCode(err error) string {
	for _, f := range failureCodes {
		if errors.Is(err, f.kind) {
			return f.code
		}
	}
	return "error"
}
