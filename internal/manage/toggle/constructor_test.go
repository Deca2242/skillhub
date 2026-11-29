package toggle_test

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/manage/toggle"
)

func TestNewRejectsMissingDependencies(t *testing.T) {
	m := newMachine(t)
	files := m.files()
	valid := toggle.Deps{
		Paths: m.p, Plans: m.clean(), State: statefile.New(m.p),
		Lock: skillslock.New(m.p, files), Stat: files,
	}
	for _, tc := range []struct {
		name string
		drop func(*toggle.Deps)
	}{
		{"Plans", func(d *toggle.Deps) { d.Plans = (*engine.Engine)(nil) }},
		{"State", func(d *toggle.Deps) { d.State = nil }},
		{"Lock", func(d *toggle.Deps) { d.Lock = nil }},
		{"Stat", func(d *toggle.Deps) { d.Stat = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := valid
			tc.drop(&d)
			defer func() {
				if got, want := recover(), "toggle.New: missing dependency: "+tc.name; got != want {
					t.Errorf("panic = %v; want %q", got, want)
				}
			}()
			toggle.New(d)
		})
	}
	if toggle.New(valid) == nil {
		t.Error("New rejected optional Dirs")
	}
}
