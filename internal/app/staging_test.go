package app_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

type populateOnEmptyScan struct {
	inner     ports.SkillDirScanner
	targetDir string
	onEmpty   func()
	fired     bool
}

func (s *populateOnEmptyScan) Scan(dir string) ([]ports.DirEntry, error) {
	entries, err := s.inner.Scan(dir)
	if err == nil && len(entries) == 0 && !s.fired && filepath.Clean(dir) == filepath.Clean(s.targetDir) {
		s.fired = true
		if s.onEmpty != nil {
			s.onEmpty()
		}
	}
	return entries, err
}

func TestTidyStagingPreservesConcurrentlyPopulatedStaging(t *testing.T) {
	m := newMachine(t)
	m.publishTool()

	stagingDir := m.p.InstallStagingDir()
	newFile := filepath.Join(stagingDir, "new-rev", "SKILL.md")

	scanner := &populateOnEmptyScan{
		inner:     fsadapter.NewScanner(m.p.Guard()),
		targetDir: stagingDir,
		onEmpty: func() {
			must(t, os.MkdirAll(filepath.Dir(newFile), 0o755))
			must(t, os.WriteFile(newFile, []byte("---\nname: new-rev\n---\n"), 0o644))
		},
	}

	files := fsadapter.NewFileOps(m.p.Guard())
	agents, err := data.LoadAgents(m.p, files)
	must(t, err)
	lock := skillslock.New(m.p, files)
	a, err := app.New(app.Deps{
		Paths: m.p, Agents: agents, Files: files, Dirs: scanner,
		Lock: lock, ManagedLock: lock, Links: fsadapter.NewLinkOps(m.p.Guard()),
		State: m.state, Settings: m.settings, GitHub: m.gh, Git: m.git,
		Notifier: fakes.NewNotifier(), Background: fakes.NewBackgroundService(), Clock: m.clock,
		ProcDir: m.proc,
	})
	must(t, err)

	rev, err := a.ResolveInstall(bg, "acme/tools")
	must(t, err)

	if err := a.DiscardRevision(rev); err != nil {
		t.Fatalf("DiscardRevision = %v, want nil when staging was concurrently repopulated", err)
	}
	if !scanner.fired {
		t.Fatal("test hook did not fire during Scan(stagingDir)")
	}
	got, err := os.ReadFile(newFile)
	if err != nil {
		t.Fatalf("new staged file was removed by tidyStaging: %v", err)
	}
	if string(got) != "---\nname: new-rev\n---\n" {
		t.Fatalf("new staged file content = %q", string(got))
	}
}

func TestDiscardRevisionSerializesConcurrentCalls(t *testing.T) {
	m := newMachine(t)
	m.publishTool()

	rev, err := m.app.ResolveInstall(bg, "acme/tools")
	must(t, err)

	// Concurrent DiscardRevision calls on the same staging directory must
	// serialize without error or data race.
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() {
			errs <- m.app.DiscardRevision(rev)
		})
	}
	wg.Wait()
	close(errs)

	for derr := range errs {
		if derr != nil {
			t.Fatalf("concurrent DiscardRevision = %v, want nil", derr)
		}
	}
	if m.exists(".agents/.skillhub") {
		t.Error("concurrent DiscardRevision left staging directory behind")
	}
}
