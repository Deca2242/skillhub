package cli

import (
	"fmt"
	"io"
	"path"
	"slices"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// printReviewCapabilities writes the behavioral capabilities block for one
// update candidate. If analysis fails, it reports why and never implies there
// were no changes.
func (r *runner) printReviewCapabilities(out io.Writer, a *app.App, c domain.UpdateCandidate) {
	rc, err := a.CapabilitiesForReview(r.ctx, c.ID)
	if err != nil {
		fmt.Fprint(out, text.CapabilityBlock(text.CapabilitiesErrorLines(c.Target, err)))
		return
	}
	fmt.Fprint(out, text.CapabilityBlock(text.CapabilityReviewLines(rc)))
}

// printApplyCapabilities prints full capability blocks for named updates, or
// one summary line per skill when applying all updates.
func (r *runner) printApplyCapabilities(out io.Writer, a *app.App, plan []domain.UpdateCandidate, all bool) {
	for _, c := range plan {
		if all {
			rc, err := a.CapabilitiesForReview(r.ctx, c.ID)
			if err != nil {
				fmt.Fprintln(out, text.CapabilitySummaryErrorLine(c.Target, err))
				continue
			}
			fmt.Fprintln(out, text.CapabilitySummaryLine(rc))
			continue
		}
		fmt.Fprintln(out)
		r.printReviewCapabilities(out, a, c)
	}
}

// printInstallCapabilities writes the "what it brings" block before the diff
// in an install review. Analysis errors never abort the review or masquerade as
// no capabilities.
func (r *runner) printInstallCapabilities(out io.Writer, a *app.App, rev app.Revision) {
	profiles, err := a.RevisionCapabilities(r.ctx, rev)
	if err != nil {
		fmt.Fprint(out, text.CapabilityBlock(text.InstallCapabilitiesErrorLines(err)))
		fmt.Fprintln(out)
		return
	}
	fmt.Fprint(out, text.CapabilityBlock(text.InstallCapabilityLines(profiles)))
	fmt.Fprintln(out)
}

// flattenUnanalyzed returns the sorted unique paths that could not be analyzed
// in the reviewed version across all skills and outside files. It never returns
// nil so JSON encodes an empty array rather than null.
func flattenUnanalyzed(rc *app.ReviewCapabilities) []string {
	if rc == nil {
		return []string{}
	}
	seen := make(map[string]struct{})
	add := func(folder string, paths []string) {
		for _, p := range paths {
			if p == "" {
				continue
			}
			if folder != "" {
				p = path.Join(folder, p)
			}
			seen[p] = struct{}{}
		}
	}
	for _, sk := range rc.Skills {
		add(sk.Folder, sk.Comparison.UnanalyzedAdded)
		add(sk.Folder, sk.Comparison.UnanalyzedKept)
	}
	if rc.Outside != nil {
		add("", rc.Outside.UnanalyzedAdded)
		add("", rc.Outside.UnanalyzedKept)
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}
