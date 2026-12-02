package doctor_test

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/doctor"
	"github.com/Deca2242/skillhub/internal/graph"
)

// The only finding about the project is a lock entry whose skill is not
// there (docs/design-v3.md 6.4); the graph never produces it.
func TestDetectProjectListsOneFindingForEachMissingSkillSortedByName(t *testing.T) {
	got := doctor.DetectProject([]string{"zeta", "alpha"})
	if len(got) != 2 {
		t.Fatalf("findings %+v", got)
	}
	for i, name := range []string{"alpha", "zeta"} {
		f := got[i]
		if f.ID != "missing_in_project:"+name || f.Kind != doctor.MissingInProject || f.Name != name || f.LockKey != name || f.Skill != "" {
			t.Fatalf("finding %d: %+v", i, f)
		}
	}
	if got := doctor.DetectProject(nil); got == nil || len(got) != 0 {
		t.Fatalf("no missing skill: %#v", got)
	}
}

func TestMissingInProjectIsNotFoundInTheGraph(t *testing.T) {
	for _, f := range doctor.Detect(graph.Graph{Home: "/h", Store: "/h/.agents/skills"}) {
		if f.Kind == doctor.MissingInProject {
			t.Fatalf("the graph produced %+v", f)
		}
	}
	if doctor.MissingInProject != "missing_in_project" {
		t.Fatal("kind name")
	}
}
