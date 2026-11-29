package engine_test

import (
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

var _ engine.ProjectFS = (*fsadapter.ProjectOps)(nil)

func TestNewRejectsMissingDependencies(t *testing.T) {
	e, _ := newEnv(t)
	valid := engine.Deps{
		Paths: e.p, Files: e.files, Links: fsadapter.NewLinkOps(e.p.Guard()),
		Lock: e.lock, State: e.state, Dirs: fsadapter.NewScanner(e.p.Guard()), Clock: e.clock,
	}
	for _, tc := range []struct {
		name string
		drop func(*engine.Deps)
	}{
		{"Files", func(d *engine.Deps) { d.Files = nil }},
		{"Links", func(d *engine.Deps) { d.Links = nil }},
		{"Lock", func(d *engine.Deps) { d.Lock = nil }},
		{"State", func(d *engine.Deps) { d.State = nil }},
		{"Dirs", func(d *engine.Deps) { d.Dirs = nil }},
		{"Clock", func(d *engine.Deps) { d.Clock = (*fakes.Clock)(nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := valid
			tc.drop(&d)
			defer func() {
				if got, want := recover(), "engine.New: missing dependency: "+tc.name; got != want {
					t.Errorf("panic = %v; want %q", got, want)
				}
			}()
			engine.New(d)
		})
	}
	if engine.New(valid) == nil {
		t.Error("New rejected optional DropLock, HashDir, and ProjectFS")
	}
}
