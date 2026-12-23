package graph_test

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

// The folder of a lock key is unchecked when one of the two places it could be
// in was not read, or is behind a link that leaves the known roots.
func TestLockFolderUnchecked(t *testing.T) {
	const key = "linked"
	target := func(h *testsupport.Home) {
		h.WriteFile("dotfiles/linked/SKILL.md", graphtest.SkillMD(key, "kept in dotfiles"))
	}
	tests := []struct {
		name  string
		setup func(h *testsupport.Home)
		want  bool
	}{
		{"nothing there", func(h *testsupport.Home) { h.Mkdir(".agents/skills") }, false},
		{"the store entry leads outside", func(h *testsupport.Home) {
			target(h)
			h.Symlink(".agents/skills/linked", "../../dotfiles/linked")
		}, true},
		{"it leads outside to nothing", func(h *testsupport.Home) {
			h.Symlink(".agents/skills/linked", "../../dotfiles/gone")
		}, true},
		{"the OFF entry leads outside", func(h *testsupport.Home) {
			target(h)
			h.Symlink(".agents/skills/OFF/linked", "../../../dotfiles/linked")
		}, true},
		{"OFF itself leads outside", func(h *testsupport.Home) {
			target(h)
			h.Symlink(".agents/skills/OFF", "../../dotfiles")
		}, true},
		{"a broken link inside the roots", func(h *testsupport.Home) {
			h.Symlink(".agents/skills/linked", "../../.claude/skills/gone")
		}, false},
		{"a link cycle", func(h *testsupport.Home) {
			h.Symlink(".agents/skills/linked", "linked")
		}, false},
		{"a longer name leads outside", func(h *testsupport.Home) {
			target(h)
			h.Symlink(".agents/skills/linked-2", "../../dotfiles/linked")
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := testsupport.NewHome(t)
			tt.setup(h)
			g := build(t, h, []domain.LockEntry{{Name: key, Source: "owner/linked", SourceType: "github", SkillPath: "SKILL.md"}}, nil)
			if s := skillByID(t, g, domain.LockID(key)); s.Canonical != "" {
				t.Errorf("Canonical = %q, want none: the link is not followed", s.Canonical)
			}
			if got := g.LockFolderUnchecked(key); got != tt.want {
				t.Errorf("LockFolderUnchecked(%q) = %v, want %v; links = %+v", key, got, tt.want, g.Links)
			}
		})
	}

	for _, unread := range []string{"/h/s", "/h/s/linked", "/h/s/OFF", "/h/s/OFF/linked"} {
		g := graph.Graph{Home: "/h", Store: "/h/s", Unread: []ports.Unreadable{{Path: unread}}}
		if !g.LockFolderUnchecked(key) {
			t.Errorf("with %s unread, LockFolderUnchecked = false, want true", unread)
		}
	}
}

// The folder of a lock key can be there and be another tool's: the graph
// leaves it out of the skills, and tells which zone it is in.
func TestLockFolderZone(t *testing.T) {
	const key = "linked"
	gentle := "---\nname: linked\nmetadata:\n  author: gentleman-programming\n---\n"
	gentleOn := func(h *testsupport.Home) {
		h.WriteFile(".gentle-ai/state.json", `{"components":["skills"]}`)
	}
	plugin := func(h *testsupport.Home, dir string) {
		h.WriteFile(dir+"/SKILL.md", graphtest.SkillMD(key, "of a plugin"))
		h.WriteFile(dir+"/.claude-plugin/plugin.json", "{}")
	}
	tests := []struct {
		name  string
		setup func(h *testsupport.Home)
		want  graph.Zone
	}{
		{"nothing there", func(h *testsupport.Home) { h.Mkdir(".agents/skills") }, graph.ZoneNone},
		{"a gentle-ai folder in the store", func(h *testsupport.Home) {
			gentleOn(h)
			h.WriteFile(".agents/skills/linked/SKILL.md", gentle)
		}, graph.ZoneGentle},
		{"a gentle-ai folder in OFF", func(h *testsupport.Home) {
			gentleOn(h)
			h.WriteFile(".agents/skills/OFF/linked/SKILL.md", gentle)
		}, graph.ZoneGentle},
		{"a plugin in the store", func(h *testsupport.Home) { plugin(h, ".agents/skills/linked") }, graph.ZonePlugin},
		{"a plugin without SKILL.md at its root", func(h *testsupport.Home) {
			h.WriteFile(".agents/skills/linked/.claude-plugin/plugin.json", "{}")
		}, graph.ZonePlugin},
		{"a store link to a gentle-ai folder", func(h *testsupport.Home) {
			gentleOn(h)
			h.WriteFile(".claude/skills/linked/SKILL.md", gentle)
			h.Symlink(".agents/skills/linked", "../../.claude/skills/linked")
		}, graph.ZoneGentle},
		{"a store link to a plugin", func(h *testsupport.Home) {
			plugin(h, ".claude/skills/linked")
			h.Symlink(".agents/skills/linked", "../../.claude/skills/linked")
		}, graph.ZonePlugin},
		{"a store link to a plugin without SKILL.md", func(h *testsupport.Home) {
			h.WriteFile(".claude/skills/linked/.claude-plugin/plugin.json", "{}")
			h.Symlink(".agents/skills/linked", "../../.claude/skills/linked")
		}, graph.ZonePlugin},
		{"a store link to a plugin below a linked folder", func(h *testsupport.Home) {
			plugin(h, ".claude/skills/group/linked")
			h.Symlink(".codex/skills/group", "../../.claude/skills/group")
			h.Symlink(".agents/skills/linked", "../../.codex/skills/group/linked")
		}, graph.ZonePlugin},
		{"a store link to a provider folder", func(h *testsupport.Home) {
			h.WriteFile(".claude/skills/synced/linked/SKILL.md", graphtest.SkillMD(key, "synced"))
			h.Symlink(".agents/skills/linked", "../../.claude/skills/synced/linked")
		}, graph.ZoneProvider},
		{"a gentle-ai copy only in a harness", func(h *testsupport.Home) {
			gentleOn(h)
			h.Mkdir(".agents/skills")
			h.WriteFile(".claude/skills/linked/SKILL.md", gentle)
		}, graph.ZoneNone},
		{"a loose file", func(h *testsupport.Home) { h.WriteFile(".agents/skills/linked", "text") }, graph.ZoneNone},
		{"a folder without SKILL.md", func(h *testsupport.Home) {
			h.WriteFile(".agents/skills/linked/README.md", "empty")
		}, graph.ZoneNone},
		{"a plugin with a longer name", func(h *testsupport.Home) { plugin(h, ".agents/skills/linked-2") }, graph.ZoneNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := testsupport.NewHome(t)
			tt.setup(h)
			g := build(t, h, []domain.LockEntry{{Name: key, Source: "owner/linked", SourceType: "github", SkillPath: "SKILL.md"}}, nil)
			if s := skillByID(t, g, domain.LockID(key)); s.Canonical != "" {
				t.Errorf("Canonical = %q, want none", s.Canonical)
			}
			if got := g.LockFolderZone(key); got != tt.want {
				t.Errorf("LockFolderZone(%q) = %q, want %q; boundary = %+v, links = %+v", key, got, tt.want, g.Boundary, g.Links)
			}
			if err := g.Complete(); err != nil {
				t.Errorf("Complete() = %v", err)
			}
		})
	}
}
