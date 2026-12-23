package graph_test

import (
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

// ReservedName says exactly which names the graph leaves out of the store,
// whatever the folder holds.
func TestReservedNameIsWhatTheGraphNeverLists(t *testing.T) {
	names := map[string]bool{
		"_shared": true, ".git": true, "OFF": true,
		"shared": false, "_shared-2": false, "_Shared": false, ".github": false, "git": false, "off": false, "plain": false,
	}
	h := testsupport.NewHome(t)
	if testsupport.FoldsCase(t, h.Root()) {
		// These would be the same folders as OFF and _shared.
		delete(names, "off")
		delete(names, "_Shared")
	}
	for name := range names {
		h.WriteFile(".agents/skills/"+name+"/SKILL.md", graphtest.SkillMD("skill", "in "+name))
	}
	h.WriteFile(".agents/skills/OFF/parked-one/SKILL.md", graphtest.SkillMD("parked-one", "inside OFF"))
	g := build(t, h, nil, nil)
	for name, want := range names {
		if got := graph.ReservedName(name); got != want {
			t.Errorf("ReservedName(%q) = %v, want %v", name, got, want)
		}
		entry := h.Path(".agents/skills/" + name)
		listed := slices.ContainsFunc(g.Folders, func(f graph.Folder) bool { return f.Entry == entry })
		if listed == graph.ReservedName(name) {
			t.Errorf("%s: listed by the graph = %v, ReservedName = %v", name, listed, graph.ReservedName(name))
		}
	}
	parkedEntry := h.Path(".agents/skills/OFF/parked-one")
	if !slices.ContainsFunc(g.Folders, func(f graph.Folder) bool { return f.Entry == parkedEntry }) {
		t.Errorf("skill inside OFF/ (%s) is no longer listed by the graph", parkedEntry)
	}
}
