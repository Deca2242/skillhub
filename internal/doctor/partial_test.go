package doctor_test

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/doctor"
	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

func kinds(fs []doctor.Finding) map[doctor.Kind]int {
	out := map[doctor.Kind]int{}
	for _, f := range fs {
		out[f.Kind]++
	}
	return out
}

// A lock skill without a folder is a finding only when the places its folder
// could be in were read.
func TestLockEntryWithoutFolderNeedsTheStoreToHaveBeenRead(t *testing.T) {
	lockSkill := graph.Skill{ID: "lock:ghost", LockKey: "ghost", Name: "ghost", Origin: domain.OriginLock}
	g := graph.Graph{Home: "/h", Store: "/h/.agents/skills", Skills: []graph.Skill{lockSkill}}

	if got := kinds(doctor.Detect(g))[doctor.LockEntryWithoutFolder]; got != 1 {
		t.Fatalf("with everything read: %d findings, want 1", got)
	}
	for name, unread := range map[string]string{
		"the store":     "/h/.agents/skills",
		"the entry":     "/h/.agents/skills/ghost",
		"the OFF area":  "/h/.agents/skills/OFF",
		"the OFF entry": "/h/.agents/skills/OFF/ghost",
	} {
		g.Unread = []ports.Unreadable{{Path: unread}}
		if got := kinds(doctor.Detect(g))[doctor.LockEntryWithoutFolder]; got != 0 {
			t.Errorf("%s unread: %d lock_entry_without_folder findings, want 0", name, got)
		}
	}
	g.Unread = []ports.Unreadable{{Path: "/h/.codex/skills"}}
	if got := kinds(doctor.Detect(g))[doctor.LockEntryWithoutFolder]; got != 1 {
		t.Errorf("an unrelated unread directory hid the finding: %d, want 1", got)
	}
}

func TestStoreAbsenceFindingsNeedTheStoreToHaveBeenRead(t *testing.T) {
	copyOnly := graph.Skill{ID: "dir:.codex/skills/x", Name: "x", Origin: domain.OriginNone, Folders: []string{"/h/.codex/skills/x"}}
	g := graph.Graph{Home: "/h", Store: "/h/.agents/skills", Skills: []graph.Skill{copyOnly}}
	if got := kinds(doctor.Detect(g))[doctor.UnmanagedSkill]; got != 1 {
		t.Fatalf("with everything read: %d unmanaged findings, want 1", got)
	}
	g.Unread = []ports.Unreadable{{Path: "/h/.agents/skills/y"}}
	if got := kinds(doctor.Detect(g))[doctor.UnmanagedSkill]; got != 0 {
		t.Errorf("an unread store entry still allows %d unmanaged findings", got)
	}
}
