package remove_test

import (
	"errors"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/manage/remove"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

func TestRemovalRefusesAnIncompleteGraph(t *testing.T) {
	e := machine(t)
	harnesses, err := data.LoadHarnesses(e.h.Paths(), e.files)
	must(t, err)
	profiles, err := data.DiagnosticProfiles()
	must(t, err)
	r := remove.New(remove.Deps{
		Paths: e.h.Paths(), Planner: e.eng, Lock: e.lock, State: e.state,
		Observe: func() (graph.Graph, error) {
			g, err := e.observe()
			g.Unread = []ports.Unreadable{{Path: e.h.Paths().StoreDir()}}
			return g, err
		},
		Harnesses: harnesses, Profiles: profiles, Files: e.files,
		Dirs: fsadapter.NewScanner(e.h.Paths().Guard()), Links: osLinks{},
	})
	before := e.everything()

	if _, err := r.Remove("find-skills"); !errors.Is(err, ports.ErrScanIncomplete) {
		t.Errorf("Remove = %v, want ports.ErrScanIncomplete", err)
	}
	if _, err := r.RemoveGroup("lock:find-skills"); !errors.Is(err, ports.ErrScanIncomplete) {
		t.Errorf("RemoveGroup = %v, want ports.ErrScanIncomplete", err)
	}
	e.sameAs(before, "refusing")
}
