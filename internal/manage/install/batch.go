package install

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// MaxBatch is the most skills one batch install publishes; the engine refuses
// more lockAdd steps in one plan.
const MaxBatch = 25

var (
	// ErrBatchTooLarge reports a batch of more than MaxBatch skills.
	ErrBatchTooLarge = errors.New("too many skills for one batch")
	// ErrBatchEmpty reports a batch with no skill.
	ErrBatchEmpty = errors.New("the batch has no skill")
	// ErrBatchCollision reports two skills of a batch with the same key.
	ErrBatchCollision = errors.New("two skills of the batch have the same key")
)

// BatchProposal is one plan that installs several reviewed skills, with the
// preview of each, sorted by key.
type BatchProposal struct {
	Plan     engine.Plan
	Previews []Preview
}

// Batch plans installing every review in targets as one operation: for each,
// sorted by key, the steps of Install, so one approval, one recover and one
// undo cover them all. The plan binds every staged tree and lock entry, in
// whatever order the reviews come. A review Install would refuse refuses the
// whole batch, with its key.
func (p *Planner) Batch(reviews []Review, targets []string) (BatchProposal, error) {
	switch {
	case len(reviews) == 0:
		return BatchProposal{}, ErrBatchEmpty
	case len(reviews) > MaxBatch:
		return BatchProposal{}, fmt.Errorf("%w: %d > %d", ErrBatchTooLarge, len(reviews), MaxBatch)
	}
	sorted := slices.Clone(reviews)
	slices.SortStableFunc(sorted, func(a, b Review) int { return strings.Compare(a.Resolved.Key, b.Resolved.Key) })
	for i := 1; i < len(sorted); i++ {
		if sorted[i].Resolved.Key == sorted[i-1].Resolved.Key {
			return BatchProposal{}, fmt.Errorf("%w: %s", ErrBatchCollision, sorted[i].Resolved.Key)
		}
	}
	staged := make([]stagedInstall, 0, len(sorted))
	managed := make([]domain.ManagedSkill, 0, len(sorted))
	for _, review := range sorted {
		st, err := p.stage(review, targets, false)
		if err != nil {
			return BatchProposal{}, fmt.Errorf("plan the batch: %s: %w", review.Resolved.Key, err)
		}
		staged = append(staged, st)
		managed = append(managed, st.managed())
	}
	b := p.d.Plans.NewBuilder(engine.Meta{Action: ActionInstall, Targets: staged[0].metaTargets})
	for _, st := range staged {
		st.addTo(b)
	}
	if err := b.SetEffect(engine.Effect{SetManaged: managed}); err != nil {
		return BatchProposal{}, err
	}
	plan, err := b.Build()
	if err != nil {
		return BatchProposal{}, fmt.Errorf("plan the batch: %w", err)
	}
	out := BatchProposal{Plan: plan}
	for _, st := range staged {
		if err := st.checkTree(plan); err != nil {
			return BatchProposal{}, err
		}
		out.Previews = append(out.Previews, st.preview(plan.ID))
	}
	return out, nil
}
