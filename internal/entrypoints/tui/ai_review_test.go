package tui_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// Review round of A2 in the TUI (docs/design-v3.md sections 5.7 and 8).

// B1 and B2: after the skill changes, its saved summary is still shown with
// the mark, and s asks before redoing it; n cancels without a request.
func TestRedoingAChangedSkillAsksAndTheOldLineIsMarked(t *testing.T) {
	mc, shim := aiMachine(t, true)
	m := openOnGoTesting(t, mc)
	pressRun(m, "s")
	pressRun(m, "s")
	if n := len(shim.Calls()); n != 1 {
		t.Fatalf("curl ran %d times, want once", n)
	}
	mc.h.WriteFile(".agents/skills/go-testing/SKILL.md", goTestingSkillMD+"\nMore.\n")
	pressRun(m, "ctrl+r")
	// The panel wraps the mark onto the next line of its box.
	if scr := screen(m); !strings.Contains(scr, tuiAILine) || !strings.Contains(scr, "("+text.TUIStaleNote+")") {
		t.Errorf("the saved line is not shown with the mark after the change:\n%s", screen(m))
	}
	pressRun(m, "s")
	if !strings.Contains(flat(screen(m)), flat(text.AIRedoLine("go-testing"))) {
		t.Fatalf("s on a changed skill does not ask before redoing it:\n%s", screen(m))
	}
	pressRun(m, "n")
	if n := len(shim.Calls()); n != 1 {
		t.Fatalf("a cancelled redo ran curl: %d calls", n)
	}
	pressRun(m, "s")
	pressRun(m, "s")
	if n := len(shim.Calls()); n != 2 {
		t.Errorf("a confirmed redo ran curl %d times in all, want 2", n)
	}
}

// B3: with insights.json damaged nothing is sent, for one skill or for all.
func TestADamagedInsightsFileSendsNothingInTheTUI(t *testing.T) {
	mc, shim := aiMachine(t, true)
	m := openOnGoTesting(t, mc)
	if err := os.MkdirAll(mc.p.StateDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mc.p.InsightsFile(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"s", "n"} {
		pressRun(m, key)
		if !strings.Contains(screen(m), "insights.json") {
			t.Errorf("%s with a damaged insights.json does not say so:\n%s", key, screen(m))
		}
		pressRun(m, "s") // a confirmation, if one had opened, would send
	}
	if n := len(shim.Calls()); n != 0 {
		t.Errorf("curl ran %d times with a damaged insights.json", n)
	}
}

// Aviso 7: esc cancels a running batch; what was saved stays.
func TestEscCancelsARunningBatch(t *testing.T) {
	mc, shim := aiMachine(t, true)
	shim.Delay(150 * time.Millisecond)
	m := openSized(t, mc.newApp(), 160, 120)
	pressRun(m, "n")
	cmd := press(m, "s")
	if cmd == nil {
		t.Fatal("accepting the batch started nothing")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- summaryMsgOf(cmd) }()
	deadline := time.Now().Add(10 * time.Second)
	for len(shim.Calls()) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	press(m, "esc")
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the batch did not stop after esc")
	}
	runSyncCmd(m, func() tea.Msg { return msg })
	calls := len(shim.Calls())
	if calls >= 10 {
		t.Errorf("the batch went on after esc: %d calls", calls)
	}
	if !strings.Contains(screen(m), "Cancelado tras") {
		t.Errorf("the cancel is not told:\n%s", screen(m))
	}
	data, _ := os.ReadFile(mc.p.InsightsFile())
	if !strings.Contains(string(data), `"summary_source": "ai"`) {
		t.Errorf("what was summarized before esc was not kept:\n%s", data)
	}
	if got := len(shim.Calls()); got != calls {
		t.Errorf("curl ran again after the batch stopped: %d, then %d", calls, got)
	}
}

// The key of the batch does not collide with the copy of K2: on a missing
// row with the AI configured, b opens the copy and n the batch.
func TestBCopiesAndNSummarizesOnAMissingRow(t *testing.T) {
	w := newMissingWorld(t)
	wireAI(t, w.machine, true)
	writeTUIProjectSkill(t, w.h.Path(".agents/skills/beta"), "SKILL.md", tuiBetaMD)
	writeTUIProjectSkill(t, w.h.Path(".agents/skills/beta"), "notes.md", "notes\n")
	global := "{\n  \"version\": 3,\n  \"skills\": {\n    \"beta\": {\n      \"source\": \"acme/tools\",\n      \"sourceType\": \"github\",\n      \"skillPath\": \"skills/beta/SKILL.md\",\n      \"skillFolderHash\": \"abc\"\n    }\n  },\n  \"dismissed\": {}\n}\n"
	if err := os.WriteFile(w.p.SkillsLockFile(), []byte(global), 0o644); err != nil {
		t.Fatal(err)
	}
	m := w.open()
	if !strings.Contains(screen(m), text.TUIKeyAISummaryAll) {
		t.Errorf("the footer does not offer the batch key:\n%s", screen(m))
	}
	pressRun(m, text.TUICopyKey)
	if !m.InPlanForTest() || strings.Contains(screen(m), "Se resumirán") {
		t.Fatalf("b did not open the copy:\n%s", screen(m))
	}
	pressRun(m, "esc")
	m = w.open()
	pressRun(m, "n")
	if m.InPlanForTest() || !strings.Contains(screen(m), "Se resumirán") {
		t.Errorf("n did not open the batch:\n%s", screen(m))
	}
}

// summaryMsgOf runs cmd, and the commands of a batch, and returns the end of
// the summary they hold.
func summaryMsgOf(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			if got := summaryMsgOf(sub); got != nil {
				return got
			}
		}
		return nil
	}
	if fmt.Sprintf("%T", msg) == "tui.aiSummaryMsg" {
		return msg
	}
	return nil
}
