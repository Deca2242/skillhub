package tui_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// Many skills that cannot be checked, and no update: the notes are cut to the
// window and say that there is more.
func TestManyUncheckedSkillsFitTheWindow(t *testing.T) {
	runForLangsAndSizes(t, func(t *testing.T, _ string, w, h int) {
		f := newFixture(t)
		for i := range 40 {
			name := fmt.Sprintf("manual-%02d", i)
			f.home.WriteFile(".claude/skills/"+name+"/SKILL.md", "---\nname: "+name+"\n---\n")
		}
		m := openSized(t, f.newApp(), w, h)
		pressRun(m, "2")
		got := screen(m)
		assertWithinSize(t, got, w, h)
		if !strings.Contains(got, "manual-00") || !strings.Contains(got, text.TUINotesCut) {
			t.Errorf("the notes must start with the first skill and say there is more:\n%s", got)
		}
	})
}

// The header grows with the notice of unread skills; the document viewer gives
// way instead of pushing the tabs out.
func TestDocumentViewerLeavesRoomForATallHeader(t *testing.T) {
	f := newFixture(t)
	f.installLock([]string{"alpha"}, map[string]map[string]string{
		"alpha": {"SKILL.md": "---\nname: alpha\ndescription: A\n---\n" + strings.Repeat("Line of text.\n\n", 80)},
	})
	f.home.WriteFile(".claude/skills/unreadable/.git/HEAD", "ref: refs/heads/main\n")
	f.home.WriteFile(".claude/skills/unreadable/SKILL.md", "---\nname: u1\n---\n")
	a := f.newAppWithDeps(func(d *app.Deps) {
		d.Dirs = unreadInjectScanner{base: d.Dirs, paths: []string{filepath.Join(f.home.Paths().Home(), ".claude/skills/unreadable")}}
	})
	m := openSized(t, a, 80, 24)
	selectSkill(t, m, "alpha")
	pressRun(m, "enter")
	pressRun(m, "v")
	got := ansi.Strip(m.View().Content)
	if !strings.Contains(got, text.TUIDocumentTitle("alpha")) || !strings.Contains(flat(got), text.UnreadNote) {
		t.Fatalf("want the document and the unread notice:\n%s", got)
	}
	assertWithinSize(t, got, 80, 24)
}
