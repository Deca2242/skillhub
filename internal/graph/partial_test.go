package graph_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func lockedStore(t *testing.T) (*testsupport.Home, string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/stored/SKILL.md", "---\nname: stored\n---\n")
	h.WriteFile(".codex/skills/codex-only/SKILL.md", "---\nname: codex-only\n---\n")
	store := h.Path(".agents/skills")
	if err := os.Chmod(store, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(store, 0o755) })
	return h, store
}

func partialBuild(t *testing.T, h *testsupport.Home) graph.Graph {
	t.Helper()
	files := fsadapter.NewFileOps(h.Paths().Guard())
	dirs := fsadapter.NewScanner(h.Paths().Guard())
	agents, err := data.LoadAgents(h.Paths(), files)
	if err != nil {
		t.Fatal(err)
	}
	harnesses, err := data.LoadHarnesses(h.Paths(), files)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := data.DiagnosticProfiles()
	if err != nil {
		t.Fatal(err)
	}
	res, err := inventory.ScanPartial(context.Background(), inventory.Deps{
		Paths: h.Paths(), Agents: agents, Dirs: dirs, Files: files,
		Lock: fakes.NewSkillsLockStore(), Git: fakes.NewGit(),
	}, nil)
	if err != nil {
		t.Fatalf("ScanPartial: %v", err)
	}
	g, err := graph.Build(graph.Deps{
		Paths: h.Paths(), Harnesses: harnesses, Profiles: profiles, Inventory: res.Skills, Unread: res.Unread,
		Dirs: dirs, Files: files, Links: osLinks{},
	})
	if err != nil {
		t.Fatalf("an unreadable store must not fail Build: %v", err)
	}
	return g
}

func TestBuildKeepsWhatItReadWhenTheStoreIsUnreadable(t *testing.T) {
	h, store := lockedStore(t)
	g := partialBuild(t, h)

	if len(skillsNamed(g, "codex-only")) != 1 {
		t.Errorf("the readable skill was lost: %v", ids(g))
	}
	if !g.Unverified(filepath.Join(store, "stored")) || !g.Unverified(store) {
		t.Errorf("Unverified does not cover the store; Unread = %+v", g.Unread)
	}
	if g.Unverified(h.Path(".codex/skills/codex-only")) {
		t.Error("a readable folder is reported unverified")
	}
	err := g.Complete()
	if !errors.Is(err, ports.ErrScanIncomplete) {
		t.Fatalf("Complete() = %v, want ports.ErrScanIncomplete", err)
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Error("Complete() must never look like a missing path")
	}
}

func TestBuildOfAReadableMachineIsComplete(t *testing.T) {
	_, g := machine(t)
	if err := g.Complete(); err != nil {
		t.Errorf("Complete() = %v, want nil", err)
	}
	if len(g.Unread) != 0 {
		t.Errorf("Unread = %+v, want none", g.Unread)
	}
}

func lockedFile(t *testing.T, h *testsupport.Home, rel string) string {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	p := h.Path(rel)
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	return p
}

// A file the process cannot read inside one skill folder leaves that folder
// unread; Build neither fails nor hashes it again, and the other skills stay.
func TestBuildKeepsTheOtherSkillsWhenAFileOfOneFolderIsUnreadable(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".claude/skills/bad/SKILL.md", "---\nname: bad\n---\n")
	h.WriteFile(".claude/skills/bad/ref.md", "x")
	h.WriteFile(".claude/skills/good/SKILL.md", "---\nname: good\n---\n")
	lockedFile(t, h, ".claude/skills/bad/ref.md")

	g := partialBuild(t, h)
	if len(skillsNamed(g, "good")) != 1 {
		t.Errorf("the readable skill was lost: %v", ids(g))
	}
	if !g.Unverified(h.Path(".claude/skills/bad")) {
		t.Errorf("Unread = %+v, want the bad folder", g.Unread)
	}
	if !errors.Is(g.Complete(), ports.ErrScanIncomplete) {
		t.Error("an incomplete graph reports Complete")
	}
}

// The graph itself, with an inventory that did not see the problem (the file
// became unreadable afterwards), records the folder instead of failing.
func TestBuildRecordsAFolderItCannotHashItself(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".claude/skills/bad/SKILL.md", "---\nname: bad\n---\n")
	h.WriteFile(".claude/skills/bad/ref.md", "x")
	h.WriteFile(".claude/skills/good/SKILL.md", "---\nname: good\n---\n")
	files := fsadapter.NewFileOps(h.Paths().Guard())
	dirs := fsadapter.NewScanner(h.Paths().Guard())
	harnesses, err := data.LoadHarnesses(h.Paths(), files)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := data.DiagnosticProfiles()
	if err != nil {
		t.Fatal(err)
	}
	lockedFile(t, h, ".claude/skills/bad/ref.md")

	g, err := graph.Build(graph.Deps{
		Paths: h.Paths(), Harnesses: harnesses, Profiles: profiles,
		Dirs: dirs, Files: files, Links: osLinks{},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if !g.Unverified(h.Path(".claude/skills/bad")) {
		t.Errorf("Unread = %+v, want the bad folder", g.Unread)
	}
	if g.Unverified(h.Path(".claude/skills/good")) {
		t.Error("the readable folder is reported unread")
	}
}
