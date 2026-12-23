//go:build darwin

package engine_test

import (
	"errors"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/engine"
)

// macOS cannot rule out ACLs, so removing a clone is refused while the plan is
// built, and nothing is written.
func TestRemovingACloneIsRefusedOnMacOS(t *testing.T) {
	e, _ := newEnv(t)
	cloneDir := cloneFixture(t, e, ".agents/skills/pack")
	before := observeWorld(t, e)

	b := e.engine().NewBuilder(engine.Meta{Action: "remove-clone"})
	if err := b.RemoveClone(cloneDir); !errors.Is(err, engine.ErrUnsupportedTree) {
		t.Errorf("RemoveClone = %v, want ErrUnsupportedTree", err)
	}
	if _, err := b.Build(); !errors.Is(err, engine.ErrUnsupportedTree) {
		t.Errorf("Build = %v, want ErrUnsupportedTree", err)
	}
	if recordExists(t, e.p) || len(snapshotDirs(t, e.p)) != 0 {
		t.Errorf("refused removal left a record or snapshots: %v", snapshotDirs(t, e.p))
	}
	assertWorld(t, "refused RemoveClone leaves the clone untouched", observeWorld(t, e), before)
}
