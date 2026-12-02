package remove_test

import (
	"reflect"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/remove"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// A Batch remover plans exactly what the remover it comes from plans: the same
// plan, or the same error, for every target of a rich machine, with and
// without AllowProvider.
func TestBatchPlansWhatTheRemoverPlans(t *testing.T) {
	e := machine(t)
	g, err := e.observe()
	must(t, err)
	r := e.remover()
	b := r.Batch()

	targets := map[string]bool{}
	var groups []string
	for _, s := range g.Skills {
		targets[s.ID] = true
		if len(s.Folders) > 1 {
			groups = append(groups, s.ID)
		}
	}
	for _, f := range g.Folders {
		if rel, ok := e.h.Paths().HomeRel(f.Entry); ok {
			targets[domain.DirID(rel)] = true
		}
	}
	if len(targets) < 20 {
		t.Fatalf("the machine should be rich: %d targets", len(targets))
	}
	planned := 0
	for _, allow := range []bool{false, true} {
		opts := remove.Options{AllowProvider: allow}
		for target := range targets {
			pa, ea := r.RemoveWithOptions(target, opts)
			pb, eb := b.RemoveWithOptions(target, opts)
			if !reflect.DeepEqual(pa, pb) || !reflect.DeepEqual(ea, eb) {
				t.Errorf("RemoveWithOptions(%q, allow=%v) differs:\nremover: %+v / %v\nbatch:   %+v / %v", target, allow, pa, ea, pb, eb)
			}
			if ea == nil {
				planned++
			}
		}
		for _, id := range groups {
			pa, ea := r.RemoveGroupWithOptions(id, opts)
			pb, eb := b.RemoveGroupWithOptions(id, opts)
			if !reflect.DeepEqual(pa, pb) || !reflect.DeepEqual(ea, eb) {
				t.Errorf("RemoveGroupWithOptions(%q, allow=%v) differs:\nremover: %+v / %v\nbatch:   %+v / %v", id, allow, pa, ea, pb, eb)
			}
			if ea == nil {
				planned++
			}
		}
	}
	if planned < 5 {
		t.Fatalf("only %d plans succeeded; the comparison should cover real plans", planned)
	}
}
