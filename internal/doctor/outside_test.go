package doctor_test

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/doctor"
	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// A lock skill whose place in the store is a link that leaves the known roots
// is explained by that link alone: its folder was not looked for, so it is not
// reported as missing.
func TestALinkOutsideTheRootsIsNotALockEntryWithoutFolder(t *testing.T) {
	const store = "/h/.agents/skills"
	tests := []struct {
		name   string
		link   string
		status graph.LinkStatus
		ghosts int
		links  int
	}{
		{"the store entry", store + "/x", graph.LinkOutside, 0, 1},
		{"the OFF entry", store + "/OFF/x", graph.LinkOutside, 0, 1},
		{"OFF itself", store + "/OFF", graph.LinkOutside, 0, 1},
		{"another store entry", store + "/x-2", graph.LinkOutside, 1, 1},
		{"a harness link", "/h/.claude/skills/x", graph.LinkOutside, 1, 1},
		{"a broken store link", store + "/x", graph.LinkBroken, 1, 0},
		{"a store link cycle", store + "/x", graph.LinkCycle, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := kinds(doctor.Detect(graph.Graph{
				Home: "/h", Store: store,
				Skills: []graph.Skill{{ID: "lock:x", LockKey: "x", Origin: domain.OriginLock}},
				Links:  []graph.Link{{Path: tt.link, Status: tt.status, Final: "/h/dotfiles/x"}},
			}))
			if got[doctor.LockEntryWithoutFolder] != tt.ghosts {
				t.Errorf("%d lock_entry_without_folder findings, want %d", got[doctor.LockEntryWithoutFolder], tt.ghosts)
			}
			if got[doctor.LinkOutsideRoots] != tt.links {
				t.Errorf("%d link_outside_roots findings, want %d", got[doctor.LinkOutsideRoots], tt.links)
			}
		})
	}
}

// A lock entry whose folder is there but belongs to another tool is not
// reported as missing, whether the folder or a link to it is in the store.
func TestAFolderOfAForeignZoneIsNotALockEntryWithoutFolder(t *testing.T) {
	const store = "/h/.agents/skills"
	tests := []struct {
		name     string
		boundary graph.Boundary
		links    []graph.Link
		ghosts   int
	}{
		{"gentle-ai", graph.Boundary{Path: store + "/x", Zone: graph.ZoneGentle}, nil, 0},
		{"a plugin", graph.Boundary{Path: store + "/x", Zone: graph.ZonePlugin}, nil, 0},
		{"a plugin in OFF", graph.Boundary{Path: store + "/OFF/x", Zone: graph.ZonePlugin}, nil, 0},
		{"a link to gentle-ai", graph.Boundary{Path: "/h/.claude/skills/x", Zone: graph.ZoneGentle},
			[]graph.Link{{Path: store + "/x", Status: graph.LinkOK, Final: "/h/.claude/skills/x", Zone: graph.ZoneGentle}}, 0},
		{"a loose file", graph.Boundary{Path: store + "/x", Zone: graph.ZoneFile}, nil, 1},
		{"gentle-ai in a harness only", graph.Boundary{Path: "/h/.claude/skills/x", Zone: graph.ZoneGentle}, nil, 1},
		{"a plugin with a longer name", graph.Boundary{Path: store + "/x-2", Zone: graph.ZonePlugin}, nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := kinds(doctor.Detect(graph.Graph{
				Home: "/h", Store: store,
				Skills:   []graph.Skill{{ID: "lock:x", LockKey: "x", Origin: domain.OriginLock}},
				Boundary: []graph.Boundary{tt.boundary}, Links: tt.links,
			}))
			if got[doctor.LockEntryWithoutFolder] != tt.ghosts {
				t.Errorf("%d lock_entry_without_folder findings, want %d", got[doctor.LockEntryWithoutFolder], tt.ghosts)
			}
		})
	}
}
