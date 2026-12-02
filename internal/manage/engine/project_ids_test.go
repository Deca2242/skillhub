package engine_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/engine"
)

// The plans of operations that existed before project batches keep their
// identifiers: adding the batch fields to Plan changes neither the JSON nor
// the SHA-256 of any of them. The want values were computed with the code of
// commit 27cbda7, from the plans below, which need no disk.
func existingPlans() map[string]engine.Plan {
	const sha = "1111111111111111111111111111111111111111"
	projectRemoval := engine.Plan{
		Meta: engine.Meta{Action: "remove", Targets: []string{}, Canonical: "/p/.agents/skills/alpha", ReviewedTreeSHA: sha,
			Project: &engine.ProjectScope{ProjectDir: "/p", Root: engine.ProjectRootAgents, SkillName: "alpha"}},
		Steps: []engine.Step{
			{Kind: engine.StepUnlink, Path: "/p/.claude/skills/alpha", Target: "../../.agents/skills/alpha",
				Pre:  []engine.Image{{Path: "/p/.claude/skills/alpha", State: engine.StateLink, Target: "../../.agents/skills/alpha"}},
				Post: []engine.Image{{Path: "/p/.claude/skills/alpha", State: engine.StateAbsent}}},
			{Kind: engine.StepRemoveTree, Path: "/p/.agents/skills/alpha",
				Pre:  []engine.Image{{Path: "/p/.agents/skills/alpha", State: engine.StateTree, TreeSHA: sha}},
				Post: []engine.Image{{Path: "/p/.agents/skills/alpha", State: engine.StateAbsent}}},
		},
	}
	projectUndo := engine.Plan{
		Meta: engine.Meta{Action: "undo", Targets: []string{}, Canonical: "/p/.agents/skills/alpha", ReviewedTreeSHA: sha,
			Project: &engine.ProjectScope{ProjectDir: "/p", Root: engine.ProjectRootAgents, SkillName: "alpha"}},
		Undoes: "op-20260101T000000.000000000Z-abcdef",
		Steps: []engine.Step{
			{Kind: engine.StepRestoreTree, Path: "/p/.agents/skills/alpha", Src: "/h/snap/trees/0",
				Pre:  []engine.Image{{Path: "/p/.agents/skills/alpha", State: engine.StateAbsent}},
				Post: []engine.Image{{Path: "/p/.agents/skills/alpha", State: engine.StateTree, TreeSHA: sha}}},
			{Kind: engine.StepLink, Path: "/p/.claude/skills/alpha", Target: "../../.agents/skills/alpha",
				Pre:  []engine.Image{{Path: "/p/.claude/skills/alpha", State: engine.StateAbsent}},
				Post: []engine.Image{{Path: "/p/.claude/skills/alpha", State: engine.StateLink, Target: "../../.agents/skills/alpha"}}},
		},
	}
	disable := engine.Plan{
		Meta:        engine.Meta{Action: "disable", Targets: []string{"claude-code"}},
		LockSHA:     "2222222222222222222222222222222222222222222222222222222222222222",
		TouchesLock: true,
		Steps: []engine.Step{
			{Kind: engine.StepUnlink, Path: "/h/.claude/skills/alpha", Target: "../../.agents/skills/alpha",
				Pre:  []engine.Image{{Path: "/h/.claude/skills/alpha", State: engine.StateLink, Target: "../../.agents/skills/alpha"}},
				Post: []engine.Image{{Path: "/h/.claude/skills/alpha", State: engine.StateAbsent}}},
			{Kind: engine.StepMove, Src: "/h/.agents/skills/alpha", Dst: "/h/.agents/.skillhub/disabled/alpha",
				Pre:  []engine.Image{{Path: "/h/.agents/skills/alpha", State: engine.StateTree, TreeSHA: sha}, {Path: "/h/.agents/.skillhub/disabled/alpha", State: engine.StateAbsent}},
				Post: []engine.Image{{Path: "/h/.agents/skills/alpha", State: engine.StateAbsent}, {Path: "/h/.agents/.skillhub/disabled/alpha", State: engine.StateTree, TreeSHA: sha}}},
			{Kind: engine.StepLockPark, Name: "alpha",
				Pre:  []engine.Image{{Entry: "alpha", State: engine.StateEntry, Raw: []byte("{\"source\":\"a/b\"}")}},
				Post: []engine.Image{{Entry: "alpha", State: engine.StateAbsent}}},
		},
	}
	return map[string]engine.Plan{"project removal": projectRemoval, "project undo": projectUndo, "global disable": disable}
}

var existingPlanIDs = map[string]string{
	"project removal": "dcddba841f6dcd5c72e1770766bb6cb3d8e57c058c702ae55bcc26959045ae14",
	"project undo":    "96b2627171b66f2b5614e622d29052a0b48f2a28447eedc87020d06776bd4540",
	"global disable":  "243663b57f2417bf6f7b5c8997b091dd933f4ec1b95dd04a112cc4aabf836587",
}

func TestExistingProjectPlansKeepTheirIDs(t *testing.T) {
	for name, p := range existingPlans() {
		id, err := p.ComputeID()
		if err != nil {
			t.Fatal(err)
		}
		if id != existingPlanIDs[name] {
			t.Errorf("%s: id %s, want %s", name, id, existingPlanIDs[name])
		}
		data, _ := json.Marshal(p)
		for _, key := range []string{"project_batch", "project_lock", "\"entries\""} {
			if strings.Contains(string(data), key) {
				t.Errorf("%s: the JSON of an old plan holds %s", name, key)
			}
		}
	}
}
