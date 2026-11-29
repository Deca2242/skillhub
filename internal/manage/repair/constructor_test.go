package repair_test

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/manage/repair"
	"github.com/Deca2242/skillhub/internal/manage/toggle"
)

func TestNewRejectsMissingDependencies(t *testing.T) {
	m := newMachine(t)
	files := m.files()
	valid := repair.Deps{
		Paths: m.p, Observe: observer{m}, Plans: m.engine(), Toggle: m.toggle(),
		State: statefile.New(m.p), Lock: skillslock.New(m.p, files), Stat: files,
	}
	for _, tc := range []struct {
		name string
		drop func(*repair.Deps)
	}{
		{"Observe", func(d *repair.Deps) { d.Observe = nil }},
		{"Plans", func(d *repair.Deps) { d.Plans = nil }},
		{"Toggle", func(d *repair.Deps) { d.Toggle = (*toggle.Planner)(nil) }},
		{"State", func(d *repair.Deps) { d.State = nil }},
		{"Lock", func(d *repair.Deps) { d.Lock = nil }},
		{"Stat", func(d *repair.Deps) { d.Stat = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := valid
			tc.drop(&d)
			defer func() {
				if got, want := recover(), "repair.New: missing dependency: "+tc.name; got != want {
					t.Errorf("panic = %v; want %q", got, want)
				}
			}()
			repair.New(d)
		})
	}
	if repair.New(valid) == nil {
		t.Error("New rejected optional Dirs and HashDir")
	}
}
