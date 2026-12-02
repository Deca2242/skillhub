package toggle_test

import (
	"errors"
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// Planning from a graph that did not read everything is refused: what is not
// seen is not absent (docs/design-v3.md, rule R6).
func TestPlannersRefuseAnIncompleteGraph(t *testing.T) {
	m := newMachine(t)
	g := m.graph()
	g.Unread = []ports.Unreadable{{Path: m.p.StoreDir()}}
	p := m.planner()
	before := m.state()

	for name, plan := range map[string]func() error{
		"Disable":  func() error { _, err := p.Disable(g, "find-skills"); return err },
		"Unlink":   func() error { _, err := p.Unlink(g, "find-skills", "claude-code"); return err },
		"Link":     func() error { _, err := p.Link(g, "find-skills", "claude-code"); return err },
		"AdoptOff": func() error { _, err := p.AdoptOff(g); return err },
	} {
		if err := plan(); !errors.Is(err, ports.ErrScanIncomplete) {
			t.Errorf("%s over an incomplete graph = %v, want ports.ErrScanIncomplete", name, err)
		}
	}
	if after := m.state(); len(after.Parked) != len(before.Parked) {
		t.Error("a refused plan changed the state")
	}
}
