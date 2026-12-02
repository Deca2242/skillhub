package toggle_test

import (
	"path/filepath"
	"reflect"
	"testing"
)

// A Batch planner plans exactly what the planner it comes from plans: the same
// proposal, or the same error, for every key and harness of a rich machine.
func TestBatchPlansWhatThePlannerPlans(t *testing.T) {
	m := newMachine(t)
	g := m.graph()
	p := m.planner()
	b := p.Batch()

	keys := map[string]bool{}
	for _, s := range g.Skills {
		keys[filepath.Base(s.Canonical)] = true
		for _, f := range s.Folders {
			keys[filepath.Base(f)] = true
		}
	}
	if len(keys) < 10 || len(g.Harnesses) < 3 {
		t.Fatalf("the machine should be rich: %d keys, %d harnesses", len(keys), len(g.Harnesses))
	}
	same := func(what string, pa, pb any, ea, eb error) {
		t.Helper()
		if !reflect.DeepEqual(pa, pb) || !reflect.DeepEqual(ea, eb) {
			t.Errorf("%s differs:\nplanner: %+v / %v\nbatch:   %+v / %v", what, pa, ea, pb, eb)
		}
	}
	planned := 0
	for key := range keys {
		pa, ea := p.Disable(g, key)
		pb, eb := b.Disable(g, key)
		same("Disable "+key, pa, pb, ea, eb)
		if ea == nil {
			planned++
		}
		for _, h := range g.Harnesses {
			pa, ea := p.Unlink(g, key, h)
			pb, eb := b.Unlink(g, key, h)
			same("Unlink "+key+" "+h, pa, pb, ea, eb)
			if ea == nil {
				planned++
			}
			pa, ea = p.Link(g, key, h)
			pb, eb = b.Link(g, key, h)
			same("Link "+key+" "+h, pa, pb, ea, eb)
			if ea == nil {
				planned++
			}
		}
	}
	pa, ea := p.AdoptOff(g)
	pb, eb := b.AdoptOff(g)
	same("AdoptOff", pa, pb, ea, eb)
	if ea == nil {
		planned++
	}
	if planned < 5 {
		t.Fatalf("only %d plans succeeded; the comparison should cover real proposals", planned)
	}
}
