package tui_test

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

type countingStoreScanner struct {
	inner     ports.SkillDirScanner
	storeDir  string
	storeHits *atomic.Int64
}

func (s countingStoreScanner) Scan(dir string) ([]ports.DirEntry, error) {
	if dir == s.storeDir {
		s.storeHits.Add(1)
	}
	return s.inner.Scan(dir)
}

func TestS5LoadDataCmdUsesSingleObservation(t *testing.T) {
	mc := newMachine(t)
	p := mc.p
	files := fsadapter.NewFileOps(p.Guard())
	var storeHits atomic.Int64
	scanner := countingStoreScanner{
		inner:     fsadapter.NewScanner(p.Guard()),
		storeDir:  p.StoreDir(),
		storeHits: &storeHits,
	}
	git := fakes.NewGit()
	clone, err := filepath.EvalSymlinks(mc.h.Path(graphtest.KarpathyClone))
	if err != nil {
		t.Fatal(err)
	}
	git.AddClone(clone, ports.CloneStatus{
		Remote: "https://github.com/multica-ai/andrej-karpathy-skills.git", Branch: "main",
		Upstream: "origin/main", Head: "1111111111111111111111111111111111111111", Clean: true,
	})

	a, err := app.New(app.Deps{
		Paths:       p,
		Agents:      mc.newAppAgents(t, files),
		Files:       files,
		Dirs:        scanner,
		Lock:        skillslock.New(p, files),
		ManagedLock: skillslock.New(p, files),
		Links:       fsadapter.NewLinkOps(p.Guard()),
		State:       statefile.New(p),
		Settings:    settings.New(p),
		GitHub:      mc.gh,
		Git:         git,
		Notifier:    fakes.NewNotifier(),
		Background:  fakes.NewBackgroundService(),
		Clock:       mc.clock,
		ProcDir:     mc.proc,
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	m := openSized(t, a, 100, 35)
	storeHits.Store(0)

	// Trigger ctrl+r and execute ONLY loadDataCmd (before follow-up actionsCmd).
	// Model.Update batches m.spinner.Tick alongside loadDataCmd while m.busy is true.
	cmd := press(m, "ctrl+r")
	if cmd == nil {
		t.Fatal("ctrl+r returned nil cmd")
	}
	var msg tea.Msg
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, sub := range batch {
			if sub == nil {
				continue
			}
			gotMsg := sub()
			if _, isTick := gotMsg.(spinner.TickMsg); isTick {
				continue
			}
			msg = gotMsg
		}
	} else {
		msg = cmd()
	}
	if n := storeHits.Load(); n != 2 {
		t.Fatalf("loadDataCmd scanned store %d times, want 2 (1 inventory.Scan + 1 graph.Build)", n)
	}

	next, _ := m.Update(msg)
	*m = *next.(*tui.Model)
	got := screen(m)
	if len(got) == 0 {
		t.Fatal("empty screen after loadDataCmd")
	}
	// Verify agent filter and skill rows reflect populated DetectedAgents and Visibility.
	press(m, "g")
	filterScreen := screen(m)
	if !strings.Contains(filterScreen, "Claude Code") {
		t.Fatalf("agent filter missing Claude Code after LoadDashboard:\n%s", filterScreen)
	}
}
