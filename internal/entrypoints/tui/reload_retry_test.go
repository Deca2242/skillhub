package tui_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
)

// saveOnly presses key and delivers the result of its write, leaving the
// reload that follows unrun: the screen still shows the old list.
func saveOnly(t *testing.T, m *tui.Model, key string) {
	t.Helper()
	cmd := press(m, key)
	if cmd == nil {
		t.Fatalf("%q saved nothing:\n%s", key, screen(m))
	}
	msg := cmd()
	// The batch holds the write first; the other command animates the spinner.
	if batch, ok := msg.(tea.BatchMsg); ok {
		msg = batch[0]()
	}
	next, _ := m.Update(msg)
	*m = *next.(*tui.Model)
}

func skillName(m *tui.Model) string {
	id := m.SelectedIDForTest()
	return id[strings.LastIndex(id, ":")+1:]
}

// A second x before the reload keeps what the first one saved.
func TestTwoXBeforeTheReloadKeepBothChanges(t *testing.T) {
	for _, tt := range []struct {
		name string
		move bool
	}{{"two skills", true}, {"the same skill twice", false}} {
		t.Run("ignore "+tt.name, func(t *testing.T) {
			mc := newMachine(t)
			a := mc.newApp()
			m := openList(t, a)
			want := []string{skillName(m)}
			saveOnly(t, m, "x")
			if tt.move {
				press(m, "down")
				want = append(want, skillName(m))
			}
			saveOnly(t, m, "x")
			if got := ignored(t, a); !slices.Equal(got, want) {
				t.Errorf("ignore = %v, want %v", got, want)
			}
		})
	}
	t.Run("stop ignoring two skills", func(t *testing.T) {
		mc := newMachine(t)
		a := mc.newApp()
		mc.ignore(a, "grill-with-docs,domain-driven-design,agent-browser")
		m := openList(t, a)
		for range 5 {
			pressRun(m, "f")
		}
		first := skillName(m)
		saveOnly(t, m, "x")
		press(m, "down")
		second := skillName(m)
		if first == second {
			t.Fatalf("the cursor stayed on %s", first)
		}
		saveOnly(t, m, "x")
		got := ignored(t, a)
		if len(got) != 1 || got[0] == first || got[0] == second {
			t.Errorf("ignore = %v after stopping to ignore %s and %s", got, first, second)
		}
	})
}

// The key the stale finding names looks for the findings again.
func TestRAfterAStaleFindingLooksForTheFindingsAgain(t *testing.T) {
	mc := newMachine(t)
	mc.h.Symlink(".claude/skills/aaa-ghost", "../../.agents/skills/aaa-ghost")
	const id = "broken_link:.claude/skills/aaa-ghost"
	m := open(t, mc.newApp())
	pressRun(m, "4")
	if got := panelFinding(screen(m)); got != id {
		t.Fatalf("the cursor is on %q, want %q:\n%s", got, id, screen(m))
	}
	if err := os.Remove(mc.h.Path(".claude/skills/aaa-ghost")); err != nil {
		t.Fatal(err)
	}
	pressRun(m, "enter")
	if !strings.Contains(m.StatusForTest(), "pulsa r ") {
		t.Fatalf("status = %q, want the stale finding", m.StatusForTest())
	}
	pressRun(m, "r")
	if got := screen(m); strings.Contains(got, "aaa-ghost") {
		t.Errorf("r kept the finding that is gone:\n%s", got)
	}
}

// After a failed first load, the screen names the keys that try again.
func TestReloadKeysRetryAFailedFirstLoad(t *testing.T) {
	for _, key := range []string{"r", "ctrl+r", "f5"} {
		t.Run(key, func(t *testing.T) {
			mc := newMachine(t)
			a := mc.newApp()
			path := mc.p.SettingsFile()
			if err := os.MkdirAll(mc.p.ConfigDir(), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
				t.Fatal(err)
			}
			m := openSized(t, a, 100, 30)
			got := flat(screen(m))
			if !strings.Contains(got, text.TUIMsgLoadFailed) || !strings.Contains(got, "Pulsa r para reintentar") {
				t.Fatalf("the failed load does not offer a retry:\n%s", screen(m))
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			before := mc.hash()
			pressRun(m, key)
			if m.RowCountForTest() == 0 || strings.Contains(screen(m), text.TUIMsgLoadFailed) {
				t.Fatalf("%s did not load the data:\n%s", key, screen(m))
			}
			if mc.hash() != before {
				t.Errorf("%s wrote something", key)
			}
		})
	}
}
