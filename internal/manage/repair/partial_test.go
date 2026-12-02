package repair_test

import (
	"errors"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/manage/repair"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

type incompleteObserver struct{ m *machine }

func (o incompleteObserver) Observe() (graph.Graph, error) {
	g, err := o.m.observe()
	g.Unread = []ports.Unreadable{{Path: o.m.p.StoreDir()}}
	return g, err
}

func TestRepairRefusesAnIncompleteGraph(t *testing.T) {
	m := newMachine(t)
	files := m.files()
	findings := m.findings()
	if len(findings) == 0 {
		t.Fatal("the machine has no finding to repair")
	}
	seen := findings[0]
	p := repair.New(repair.Deps{
		Paths: m.p, Harnesses: m.harness, Profiles: m.profiles(),
		Observe: incompleteObserver{m}, Plans: m.engine(), Toggle: m.toggle(),
		State: statefile.New(m.p), Lock: skillslock.New(m.p, files), Stat: files,
		Dirs: fsadapter.NewScanner(m.p.Guard()),
	})
	before := m.world()
	if _, err := p.Plan(seen, repair.ParkEntry, repair.Options{}); !errors.Is(err, ports.ErrScanIncomplete) {
		t.Errorf("Plan over an incomplete graph = %v, want ports.ErrScanIncomplete", err)
	}
	g := m.graph()
	g.Unread = []ports.Unreadable{{Path: m.p.StoreDir()}}
	if _, err := p.Repairs(g, seen); !errors.Is(err, ports.ErrScanIncomplete) {
		t.Errorf("Repairs over an incomplete graph = %v, want ports.ErrScanIncomplete", err)
	}
	sameWorld(t, "refusing", before, m.world())
}
