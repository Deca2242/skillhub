package app_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

var updateGolden = flag.Bool("update", false, "rewrite the Overview golden file")

// countingDirs counts the directory scans the app asks for.
type countingDirs struct {
	ports.SkillDirScanner
	mu    sync.Mutex
	scans map[string]int
}

func (c *countingDirs) Scan(dir string) ([]ports.DirEntry, error) {
	c.mu.Lock()
	c.scans[dir]++
	c.mu.Unlock()
	return c.SkillDirScanner.Scan(dir)
}

// Overview reports exactly these actions, findings and repairs for the rich
// machine of graphtest: the safety net for how it is computed.
func TestOverviewOfTheRichMachineIsPinned(t *testing.T) {
	m := newMachine(t)
	ov, err := m.app.Overview(bg)
	must(t, err)
	raw, err := json.MarshalIndent(ov, "", "  ")
	must(t, err)
	// The home is a temporary directory: keep the golden file independent of it.
	got := bytes.ReplaceAll(raw, []byte(strings.ReplaceAll(m.h.Root(), `\`, `\\`)), []byte("<home>"))
	// The golden file is the Linux one: it offers to remove the clone.
	testsupport.RequireCloneMetadata(t)
	golden := filepath.Join("testdata", "overview_rich_machine.golden.json")
	if *updateGolden {
		must(t, os.MkdirAll("testdata", 0o755))
		must(t, os.WriteFile(golden, append(got, '\n'), 0o644))
	}
	want, err := os.ReadFile(golden)
	must(t, err)
	if !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(got)) {
		t.Fatalf("Overview changed; run with -update to see the diff against %s\ngot:\n%s", golden, got)
	}
}

// One Overview observes the machine once: no directory is scanned once per
// skill. The bound is the scans one observation needs (the inventory scan, the
// graph and the planners each read a folder a few times), far under the number
// of skills.
func TestOverviewObservesTheMachineOnceNotOncePerSkill(t *testing.T) {
	counter := &countingDirs{scans: map[string]int{}}
	m := newMachineDirs(t, func(d ports.SkillDirScanner) ports.SkillDirScanner {
		counter.SkillDirScanner = d
		return counter
	})
	ov, err := m.app.Overview(bg)
	must(t, err)
	skills := len(ov.Actions)
	if skills < 10 {
		t.Fatalf("the machine should have many skills, has %d", skills)
	}
	total, worst, worstDir := 0, 0, ""
	for dir, n := range counter.scans {
		total += n
		if n > worst {
			worst, worstDir = n, dir
		}
	}
	t.Logf("%d skills, %d scans in total, %d scans of %s", skills, total, worst, worstDir)
	if worst > 4 {
		t.Errorf("%s was scanned %d times by one Overview; want a few, not one per skill (%d skills)", worstDir, worst, skills)
	}
}

// Nothing is kept between calls: an Overview after the machine changed sees the
// change. Removing Claude Code's link to archify takes it out of what the skill
// can unlink.
func TestOverviewSeesAChangeMadeBetweenCalls(t *testing.T) {
	m := newMachine(t)
	first, err := m.app.Overview(bg)
	must(t, err)
	if got := first.Actions["lock:archify"].Unlink; !slices.Contains(got, "claude-code") {
		t.Fatalf("before the change archify unlinks from %v, want claude-code among them", got)
	}
	must(t, os.Remove(m.h.Path(".claude/skills/archify")))
	second, err := m.app.Overview(bg)
	must(t, err)
	if got := second.Actions["lock:archify"].Unlink; slices.Contains(got, "claude-code") {
		t.Errorf("after the change archify still unlinks from %v; the second Overview kept the first one's view", got)
	}
}
