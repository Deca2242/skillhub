package cli_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
)

// Where clones are read only (macOS), one is still checked and shown, and
// applying or undoing it says why it is refused.
func TestAReadOnlyCloneIsShownAndExplained(t *testing.T) {
	f := newFixture(t)
	f.deps = func(d *app.Deps) { d.RefuseCloneWrites = true }
	target := addReadableClone(t, f)
	f.ok("check")
	f.ok("updates", "show", target)
	for _, args := range [][]string{{"updates", "apply", target, "--yes"}, {"undo", target}} {
		r := f.run(nil, args...)
		if r.code != 2 || !strings.Contains(r.stdout+r.stderr, "en macOS todavía no se hacen cambios en clones de git") {
			t.Errorf("%v: code %d\n%s%s", args, r.code, r.stdout, r.stderr)
		}
	}
	if got := mustHash(t, f.home.Path(".claude/skills/clone/skills")); got != mustHash(t, treeOf(t, unreadCloneV1, "skills")) {
		t.Error("the clone changed")
	}
}

func treeOf(t *testing.T, files map[string]string, dir string) string {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, files)
	return filepath.Join(root, dir)
}

// The plan names the folder the composition root chose, not always systemd's.
func TestBackgroundEnableDryRunNamesTheBackgroundDir(t *testing.T) {
	f := newFixture(t)
	r := f.ok("background", "enable", "--dry-run")
	if want := f.home.Paths().SystemdUserDir(); !strings.Contains(r.stdout, want) {
		t.Errorf("enable --dry-run = %q, want %s", r.stdout, want)
	}
}
