package tui_test

import (
	"os"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/graph/graphtest"
)

func TestTUIGroupRemoveWithSharedAgentDir(t *testing.T) {
	mc := newMachine(t)
	mc.h.WriteFile(".agents/skills/alpha/SKILL.md", graphtest.SkillMD("alpha", "alpha skill"))
	mc.h.Symlink(".claude/skills/alpha", "../../.agents/skills/alpha")
	_ = os.RemoveAll(mc.h.Path(".gemini/skills"))
	mc.h.Symlink(".gemini/skills", "../.claude/skills")

	a := mc.newApp()
	m := openSized(t, a, goldenWidth, 40)
	selectSkill(t, m, "alpha")

	pressRun(m, "e")
	if !m.InPlanForTest() {
		t.Fatalf("e did not open confirmation plan; status=%q", m.StatusForTest())
	}
	confirm := screen(m)
	if strings.Contains(flat(confirm), ".gemini/skills/alpha") {
		t.Errorf("confirmation should not list duplicate alias .gemini/skills/alpha:\n%s", confirm)
	}
	pressRun(m, "s")
	if mc.exists(".agents/skills/alpha") || mc.exists(".claude/skills/alpha") {
		t.Fatalf("alpha still exists after confirmed removal; status=%q", m.StatusForTest())
	}
	if _, err := os.Stat(mc.p.OperationV2File()); !os.IsNotExist(err) {
		t.Fatalf("pending operation record left behind: %v", err)
	}

	pressRun(m, "z")
	if !m.InPlanForTest() {
		t.Fatalf("z did not open undo confirmation; status=%q", m.StatusForTest())
	}
	pressRun(m, "s")
	if !mc.exists(".agents/skills/alpha/SKILL.md") || !mc.exists(".claude/skills/alpha") {
		t.Fatalf("z did not restore alpha folder and link; status=%q", m.StatusForTest())
	}
	if _, err := os.Stat(mc.p.OperationV2File()); !os.IsNotExist(err) {
		t.Fatalf("pending operation record left behind after undo: %v", err)
	}
}
