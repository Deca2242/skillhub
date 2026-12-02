package cli_test

import (
	"encoding/json"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lockDir removes every permission of the directory until the test ends.
func lockDir(t *testing.T, dir string) (unlock func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	unlock = func() { _ = os.Chmod(dir, 0o755) }
	t.Cleanup(unlock)
	return unlock
}

func TestScanKeepsTheOtherSkillsAndSaysWhatItCouldNotRead(t *testing.T) {
	m := newMachine(t)
	codex := m.h.Path(".codex/skills")
	lockDir(t, codex)

	r := m.run("", "scan")
	if r.code != 0 {
		t.Fatalf("scan: exit %d\nstderr: %s", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "archify") {
		t.Errorf("a skill of a readable directory is missing:\n%s", r.stdout)
	}
	if strings.Contains(r.stdout, "brainstorming") {
		t.Error("a skill of the unreadable directory was listed")
	}
	if !strings.Contains(r.stderr, "No se pudo leer "+codex) {
		t.Errorf("stderr does not say what could not be read:\n%s", r.stderr)
	}
	if !strings.Contains(r.stderr, "sí se leyó") {
		t.Errorf("stderr does not explain what is shown meanwhile:\n%s", r.stderr)
	}
}

func TestScanJSONStaysAnArrayAndTheWarningGoesToStderr(t *testing.T) {
	m := newMachine(t)
	codex := m.h.Path(".codex/skills")
	lockDir(t, codex)
	r := m.run("", "scan", "--json")
	if r.code != 0 {
		t.Fatalf("scan --json: exit %d\nstderr: %s", r.code, r.stderr)
	}
	var skills []map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &skills); err != nil || len(skills) == 0 {
		t.Fatalf("stdout is not the array of skills: %v\n%s", err, r.stdout)
	}
	if !strings.Contains(r.stderr, "No se pudo leer "+codex) {
		t.Errorf("stderr = %q, want the warning", r.stderr)
	}
}

func TestScanOfAReadableMachineSaysNothingOnStderr(t *testing.T) {
	m := newMachine(t)
	if r := m.ok("scan"); r.stderr != "" {
		t.Errorf("stderr = %q, want empty", r.stderr)
	}
}

func TestDoctorSaysWhatItCouldNotRead(t *testing.T) {
	m := newMachine(t)
	codex := m.h.Path(".codex/skills")
	lockDir(t, codex)
	r := m.run("", "doctor")
	if r.code != 0 {
		t.Fatalf("doctor: exit %d\nstderr: %s", r.code, r.stderr)
	}
	if !strings.Contains(r.stderr, "No se pudo leer "+codex) {
		t.Errorf("stderr = %q, want the warning", r.stderr)
	}
	if r.stdout == "" {
		t.Error("doctor printed nothing for what it did read")
	}
}

func TestAWriteThatDependsOnWhatWasNotReadIsRefusedWhenPlanning(t *testing.T) {
	m := newMachine(t)
	codex := m.h.Path(".codex/skills")
	before := m.hash()
	unlock := lockDir(t, codex)

	r := m.run("", "skills", "disable", "archify", "--dry-run")
	if r.code == 0 {
		t.Fatalf("disable --dry-run over an unreadable directory succeeded:\n%s", r.stdout)
	}
	if !strings.Contains(r.stderr, "No se pudo leer "+codex) || !strings.Contains(r.stderr, "no se cambió nada") {
		t.Errorf("stderr = %q, want the refusal naming %s", r.stderr, codex)
	}
	unlock()
	if m.hash() != before {
		t.Error("the refusal changed the machine")
	}
}

func TestAWriteIsRefusedWhenApplyingIfADirectoryBecameUnreadable(t *testing.T) {
	m := newMachine(t)
	codex := m.h.Path(".codex/skills")
	shown := m.ok("skills", "disable", "archify", "--dry-run")
	id := planID(t, shown.stdout)
	before := m.hash()
	unlock := lockDir(t, codex)

	r := m.run("", "skills", "disable", "archify", "--yes", "--plan", id)
	if r.code == 0 {
		t.Fatalf("applying over an unreadable directory succeeded:\n%s", r.stdout)
	}
	if !strings.Contains(r.stderr, "No se pudo leer "+codex) {
		t.Errorf("stderr = %q, want the refusal naming %s", r.stderr, codex)
	}
	unlock()
	if m.hash() != before {
		t.Error("the refused apply changed the machine")
	}
}

// lockFile removes every permission of the file until the test ends.
func lockFile(t *testing.T, file string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(file, 0o644) })
}

// A file the process cannot read inside a skill folder leaves that folder
// unread and nothing else: the other skills stay, the folder is named, and a
// write that depends on the observation is refused without changes.
func TestAnUnreadableFileInASkillFolderIsReportedThroughTheCLI(t *testing.T) {
	// Each case names the file to lock; extra files are created first.
	cases := map[string]string{
		"SKILL.md":      ".claude/skills/humanizer/SKILL.md",
		"an extra file": ".claude/skills/humanizer/ref.md",
	}
	for name, rel := range cases {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			folder := m.h.Path(".claude/skills/humanizer")
			file := m.h.Path(rel)
			if _, err := os.Stat(file); err != nil {
				must(t, os.WriteFile(file, []byte("x"), 0o644))
			}
			before := m.hash()
			lockFile(t, file)
			warn := "No se pudo leer " + folder

			scan := m.run("", "scan")
			if scan.code != 0 || !strings.Contains(scan.stdout, "archify") || !strings.Contains(scan.stderr, warn) {
				t.Errorf("scan: exit %d\nstdout: %s\nstderr: %s", scan.code, scan.stdout, scan.stderr)
			}
			doctor := m.run("", "doctor")
			if doctor.code != 0 || !strings.Contains(doctor.stderr, warn) {
				t.Errorf("doctor: exit %d\nstdout: %s\nstderr: %s", doctor.code, doctor.stdout, doctor.stderr)
			}
			dis := m.run("", "skills", "disable", "archify", "--dry-run")
			if dis.code == 0 || !strings.Contains(dis.stderr, warn) || !strings.Contains(dis.stderr, "no se cambió nada") {
				t.Errorf("disable --dry-run: exit %d\nstdout: %s\nstderr: %s", dis.code, dis.stdout, dis.stderr)
			}
			must(t, os.Chmod(file, 0o644))
			if m.hash() != before {
				t.Error("the commands changed the machine")
			}
		})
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

func TestAnEntryThatVanishedDoesNotEmptyItsDirectoryThroughTheCLI(t *testing.T) {
	m := newMachine(t)
	claude := m.h.Path(".claude/skills")
	m.dirs = func(s ports.SkillDirScanner) ports.SkillDirScanner { return vanishing{s, claude, "humanizer"} }
	before := m.hash()

	r := m.ok("scan")
	if !strings.Contains(r.stderr, "No se pudo leer "+claude+"/humanizer") {
		t.Errorf("scan does not name the entry that vanished:\n%s", r.stderr)
	}
	// What lives only in .claude/skills: the karpathy-guidelines clone, and
	// the link that makes claude-code see archify. An emptied directory loses
	// both.
	if !strings.Contains(r.stdout, "karpathy-guidelines") {
		t.Errorf("the clone that only exists in .claude/skills is gone:\n%s", r.stdout)
	}
	var archify string
	for _, line := range strings.Split(r.stdout, "\n") {
		if strings.HasPrefix(line, "archify") {
			archify = line
		}
	}
	if !strings.Contains(archify, "claude-code") {
		t.Errorf("archify lost claude-code, whose folder is .claude/skills: %q\n%s", archify, r.stdout)
	}
	if !strings.Contains(r.stderr, "desapareció") {
		t.Errorf("stderr does not say it vanished:\n%s", r.stderr)
	}
	if r := m.run("", "skills", "disable", "archify", "--dry-run"); r.code == 0 || !strings.Contains(r.stderr, "No se pudo leer") {
		t.Errorf("disable --dry-run: %+v", r)
	}
	if m.hash() != before {
		t.Error("the commands changed the machine")
	}
}
