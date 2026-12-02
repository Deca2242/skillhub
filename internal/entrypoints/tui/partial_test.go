package tui_test

import (
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lockDir removes every permission of the directory until the test ends.
func lockDir(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

// An unreadable directory keeps the skills that were read, and the TUI says
// what it could not read on every screen, with the path.
func TestUnreadDirectoryKeepsTheOtherSkillsAndIsNamedOnEveryScreen(t *testing.T) {
	mc := newMachine(t)
	codex := mc.h.Path(".codex/skills")
	lockDir(t, codex)
	m := openSized(t, mc.newApp(), 160, 60)

	for _, key := range []string{"1", "2", "4"} {
		pressRun(m, key)
		got := screen(m)
		if !strings.Contains(squash(got), squash("No se pudo leer "+codex)) {
			t.Errorf("screen %s does not name what could not be read:\n%s", key, got)
		}
		if !strings.Contains(squash(got), squash("no hay acciones")) {
			t.Errorf("screen %s does not say why there are no actions:\n%s", key, got)
		}
	}
	pressRun(m, "1")
	got := screen(m)
	if !strings.Contains(got, "archify") {
		t.Errorf("a skill of a readable directory is missing from Skills:\n%s", got)
	}
	if strings.Contains(got, "brainstorming") {
		t.Errorf("a skill of the unreadable directory is listed:\n%s", got)
	}
}

// Asking for an action while something is unread says why it is not offered.
func TestNoActionIsOfferedWhileSomethingIsUnreadAndTheTUIExplainsWhy(t *testing.T) {
	mc := newMachine(t)
	codex := mc.h.Path(".codex/skills")
	lockDir(t, codex)
	m := openSized(t, mc.newApp(), 160, 60)
	pressRun(m, "1")
	selectSkill(t, m, "archify")

	pressRun(m, "d")
	got := screen(m)
	if strings.Contains(got, "Plan") && strings.Contains(got, "Aprobar") {
		t.Errorf("a plan was offered over an unreadable directory:\n%s", got)
	}
	if !strings.Contains(squash(got), squash("No se pudo leer "+codex)) || !strings.Contains(got, "No hay acciones") {
		t.Errorf("the TUI does not say why disable is not offered:\n%s", got)
	}
}

func TestAReadableMachineShowsNoWarning(t *testing.T) {
	mc := newMachine(t)
	m := openSized(t, mc.newApp(), 160, 60)
	if got := screen(m); strings.Contains(got, "No se pudo leer") {
		t.Errorf("a warning on a readable machine:\n%s", got)
	}
}

// A plan shown while everything was readable is refused when it is approved
// after a directory became unreadable, and nothing changes.
func TestApprovingAPlanIsRefusedIfADirectoryBecameUnreadable(t *testing.T) {
	mc := newMachine(t)
	codex := mc.h.Path(".codex/skills")
	m := openSized(t, mc.newApp(), 160, 60)
	pressRun(m, "1")
	selectSkill(t, m, "archify")
	pressRun(m, "d")
	if got := screen(m); !strings.Contains(got, "esc no") {
		t.Fatalf("no plan was shown:\n%s", got)
	}
	before := mc.hash()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	if err := os.Chmod(codex, 0); err != nil {
		t.Fatal(err)
	}
	unlock := func() { _ = os.Chmod(codex, 0o755) }
	t.Cleanup(unlock)

	pressRun(m, "s")
	got := screen(m)
	unlock()
	if !strings.Contains(squash(got), squash("No se pudo leer "+codex)) {
		t.Errorf("the refusal does not name what could not be read:\n%s", got)
	}
	if !strings.Contains(squash(got), squash("la operación depende de lo que hay ahí y no se cambió nada")) {
		t.Errorf("the status is not the refusal:\n%s", got)
	}
	if mc.hash() != before {
		t.Error("the refused approval changed the machine")
	}
}

// vanishing lists dir without the entry name, as the scanner does when the
// entry disappears while it is read.
type vanishing struct {
	inner     ports.SkillDirScanner
	dir, name string
}

func (v vanishing) Scan(dir string) ([]ports.DirEntry, error) {
	entries, err := v.inner.Scan(dir)
	if err != nil || filepath.Clean(dir) != v.dir {
		return entries, err
	}
	var kept []ports.DirEntry
	for _, e := range entries {
		if e.Name != v.name {
			kept = append(kept, e)
		}
	}
	return kept, &ports.IncompleteScanError{Dir: dir, Unreadable: []ports.Unreadable{{Path: filepath.Join(dir, v.name), Vanished: true}}}
}

func TestAnEntryThatVanishedDoesNotEmptyItsDirectoryThroughTheTUI(t *testing.T) {
	mc := newMachine(t)
	claude := mc.h.Path(".claude/skills")
	mc.dirs = func(s ports.SkillDirScanner) ports.SkillDirScanner { return vanishing{s, claude, "humanizer"} }
	m := openSized(t, mc.newApp(), 160, 60)
	pressRun(m, "1")
	got := screen(m)
	if !strings.Contains(squash(got), squash("No se pudo leer "+claude+"/humanizer")) {
		t.Errorf("the TUI does not name the entry that vanished:\n%s", got)
	}
	// What lives only in .claude/skills: the karpathy-guidelines clone, and
	// the link that makes Claude Code see archify. An emptied directory loses
	// both.
	if !strings.Contains(got, "karpathy-guidelines") {
		t.Errorf("the clone that only exists in .claude/skills is gone:\n%s", got)
	}
	selectSkill(t, m, "archify")
	if panel := screen(m); !strings.Contains(squash(panel), squash("Claude Code: por un enlace")) {
		t.Errorf("archify lost the link Claude Code sees it by:\n%s", panel)
	}
	pressRun(m, "d")
	if got := screen(m); !strings.Contains(got, "No hay acciones") {
		t.Errorf("an action was offered over an incomplete reading:\n%s", got)
	}
}
