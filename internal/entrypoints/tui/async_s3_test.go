package tui_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
	"github.com/Deca2242/skillhub/internal/updates"
)

type countingScanner struct {
	inner ports.SkillDirScanner
	calls *atomic.Int64
}

func (s countingScanner) Scan(dir string) ([]ports.DirEntry, error) {
	s.calls.Add(1)
	return s.inner.Scan(dir)
}

func TestS3AgentFilterViewAndKeysDoNotPerformDiskIO(t *testing.T) {
	mc := newMachine(t)
	p := mc.p
	files := fsadapter.NewFileOps(p.Guard())
	var scanCalls atomic.Int64
	scanner := countingScanner{inner: fsadapter.NewScanner(p.Guard()), calls: &scanCalls}
	git := fakes.NewGit()
	clone, err := filepath.EvalSymlinks(mc.h.Path(graphtest.KarpathyClone))
	if err != nil {
		t.Fatal(err)
	}
	git.AddClone(clone, ports.CloneStatus{
		Remote: "https://github.com/multica-ai/andrej-karpathy-skills.git", Branch: "main",
		Upstream: "origin/main", Head: "1111111111111111111111111111111111111111", Clean: true,
	})

	a, err := app.New(app.Deps{
		Paths:       p,
		Agents:      mc.newAppAgents(t, files),
		Files:       files,
		Dirs:        scanner,
		Lock:        skillslock.New(p, files),
		ManagedLock: skillslock.New(p, files),
		Links:       fsadapter.NewLinkOps(p.Guard()),
		State:       statefile.New(p),
		Settings:    settings.New(p),
		GitHub:      mc.gh,
		Git:         git,
		Notifier:    fakes.NewNotifier(),
		Background:  fakes.NewBackgroundService(),
		Clock:       mc.clock,
		ProcDir:     mc.proc,
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	m := openSized(t, a, 100, 35)
	scanCalls.Store(0)

	press(m, "g")
	got := screen(m)
	if !strings.Contains(got, "Claude Code") || !strings.Contains(got, "no detectado") {
		t.Fatalf("agent filter output missing expected cached entries:\n%s", got)
	}
	press(m, "down")
	_ = screen(m)
	press(m, "up")
	_ = screen(m)
	press(m, "esc")
	_ = screen(m)

	if n := scanCalls.Load(); n != 0 {
		t.Fatalf("DetectedAgents/Scan called %d times during Update/View of agent filter; want 0", n)
	}
}

func (m *machine) newAppAgents(t *testing.T, files ports.FileOps) []domain.AgentProfile {
	t.Helper()
	agents, err := data.LoadAgents(m.p, files)
	if err != nil {
		t.Fatal(err)
	}
	return agents
}

func TestS3SkillDocumentRunsViaCmdAndDropsStale(t *testing.T) {
	f := newFixture(t)
	f.installLock([]string{"alpha"}, map[string]map[string]string{
		"alpha": {"SKILL.md": "---\nname: alpha\ndescription: Doc test\n---\n# Alpha\n"},
	})
	p := f.home.Paths()
	var docReads atomic.Int64
	files := &fakes.FailingFileOps{
		Faults: fakes.Faults{
			Fail: func(c fakes.Call) error {
				if c.Op == "ReadFile" && strings.HasSuffix(c.Args[0], "SKILL.md") {
					docReads.Add(1)
				}
				return nil
			},
		},
		Inner: fsadapter.NewFileOps(p.Guard()),
	}
	a, err := app.New(app.Deps{
		Paths:      p,
		Agents:     []domain.AgentProfile{{ID: "claude-code", GlobalDir: ".claude/skills"}},
		Files:      files,
		Dirs:       fsadapter.NewScanner(p.Guard()),
		Lock:       skillslock.New(p, files),
		State:      statefile.New(p),
		Settings:   settings.New(p),
		GitHub:     f.gh,
		Git:        f.git,
		Notifier:   f.notifier,
		Background: f.bg,
		Clock:      f.clock,
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	t.Run("opens via tea.Cmd without synchronous ReadFile in Update", func(t *testing.T) {
		m := openSized(t, a, 100, 35)
		docReads.Store(0)

		cmd := press(m, "v")
		if cmd == nil {
			t.Fatal("pressing v returned nil cmd; expected async tea.Cmd")
		}
		if n := docReads.Load(); n != 0 {
			t.Fatalf("Update read SKILL.md %d times synchronously; want 0", n)
		}
		if strings.Contains(screen(m), text.TUIDocumentTitle("alpha")) {
			t.Fatalf("document view opened synchronously before cmd ran:\n%s", screen(m))
		}

		runSyncCmd(m, cmd)
		if !strings.Contains(screen(m), text.TUIDocumentTitle("alpha")) {
			t.Fatalf("document view did not open after cmd ran:\n%s", screen(m))
		}
	})

	t.Run("drops stale SkillDocument result when user leaves detail view", func(t *testing.T) {
		m := openSized(t, a, 100, 35)
		pressRun(m, "enter")
		if !strings.Contains(screen(m), "Skill: alpha") {
			t.Fatalf("expected detail view:\n%s", screen(m))
		}

		cmd := press(m, "v")
		if cmd == nil {
			t.Fatal("pressing v in detail view returned nil cmd")
		}
		pressRun(m, "esc")
		if strings.Contains(screen(m), "Skill: alpha") {
			t.Fatalf("esc did not close detail view:\n%s", screen(m))
		}

		runSyncCmd(m, cmd)
		got := screen(m)
		if strings.Contains(got, text.TUIDocumentTitle("alpha")) {
			t.Fatalf("stale SkillDocument result hijacked active mode:\n%s", got)
		}
		if !strings.Contains(got, stale) {
			t.Errorf("expected stale result notice, got:\n%s", got)
		}
	})
}

func TestS3CompareSkillsRunsViaCmdAndDropsStale(t *testing.T) {
	mc := newMachine(t)
	writeTree(t, mc.h.Path(".claude-omni/skills/orca-cli"), map[string]string{
		"SKILL.md": "---\nname: orca-cli\ndescription: Omni copy\n---\n# orca-cli\nfrom claude-omni\n",
	})
	a := mc.newApp()

	t.Run("opens via tea.Cmd from Salud and drops stale on tab switch", func(t *testing.T) {
		m := openSized(t, a, 100, 35)
		pressRun(m, "4")
		rows := healthOracle(t, a)
		idx := -1
		for i, r := range rows {
			if r.finding.ID == "homonyms:orca-cli" {
				idx = i
				break
			}
		}
		if idx < 0 {
			t.Fatal("homonyms:orca-cli not found")
		}
		for range idx {
			pressRun(m, "down")
		}

		cmd := press(m, "m")
		if cmd == nil {
			t.Fatal("pressing m returned nil cmd; expected async tea.Cmd")
		}
		if strings.Contains(screen(m), text.TUISkillCompareTitle("orca-cli")) {
			t.Fatalf("compare view opened synchronously before cmd ran:\n%s", screen(m))
		}

		pressRun(m, "1")
		runSyncCmd(m, cmd)
		got := screen(m)
		if m.ActiveScreen() != tui.ScreenSkills || strings.Contains(got, text.TUISkillCompareTitle("orca-cli")) {
			t.Fatalf("stale CompareSkills hijacked ScreenSkills:\n%s", got)
		}
	})

	t.Run("drops stale CompareSkills result from skill detail after esc", func(t *testing.T) {
		m := openSized(t, a, 100, 35)
		selectSkill(t, m, "orca-cli")
		pressRun(m, "enter")

		cmd := press(m, "m")
		if cmd == nil {
			t.Fatal("pressing m from skill detail returned nil cmd")
		}
		pressRun(m, "esc")
		runSyncCmd(m, cmd)
		if strings.Contains(screen(m), text.TUISkillCompareTitle("orca-cli")) {
			t.Fatalf("stale CompareSkills from detail hijacked modeNormal:\n%s", screen(m))
		}
	})
}

func TestS3DiscardRevisionRunsViaCmd(t *testing.T) {
	mc := newMachine(t)
	mc.publishTool()
	m := open(t, mc.newApp())
	before := mc.hash()

	pressRun(m, "3")
	pressRun(m, "enter")
	typeText(m, "acme/tools")
	pressRun(m, "enter")

	if _, err := os.Stat(mc.p.InstallStagingDir()); err != nil {
		t.Fatalf("expected staging dir before cancel: %v", err)
	}

	cmd := press(m, "esc")
	if cmd == nil {
		t.Fatal("cancelling install review returned nil cmd; expected async discardRevision tea.Cmd")
	}
	if _, err := os.Stat(mc.p.InstallStagingDir()); err != nil {
		t.Fatalf("Update removed staging synchronously before cmd ran: %v", err)
	}

	runSyncCmd(m, cmd)
	if mc.hash() != before {
		t.Fatal("discardRevision cmd did not clean staging directory")
	}
}

func TestS3StaleDataAndCheckAndDiffDropped(t *testing.T) {
	t.Run("stale dataLoadedMsg is discarded via dataSeq", func(t *testing.T) {
		f := newFixture(t)
		f.installLock([]string{"alpha"}, map[string]map[string]string{
			"alpha": {"SKILL.md": "---\nname: alpha\n---\n# Alpha\n"},
		})
		a := f.newApp()
		m := openSized(t, a, 100, 30)

		// Start a reload with only alpha, then mutate lock and start a newer loadData via checkFinishedMsg.
		staleCmd := press(m, "ctrl+r")
		if staleCmd == nil {
			t.Fatal("ctrl+r returned nil cmd")
		}
		staleMsg := staleCmd()

		f.installLock([]string{"alpha", "beta"}, map[string]map[string]string{
			"alpha": {"SKILL.md": "---\nname: alpha\n---\n# Alpha\n"},
			"beta":  {"SKILL.md": "---\nname: beta\n---\n# Beta\n"},
		})
		next, freshCmd := m.Update(tui.NewCheckFinishedMsgForTest(nil))
		*m = *next.(*tui.Model)
		runSyncCmd(m, freshCmd)
		if !strings.Contains(screen(m), "beta") {
			t.Fatalf("fresh load did not show beta:\n%s", screen(m))
		}

		// Deliver the older dataLoadedMsg; beta must remain.
		next, _ = m.Update(staleMsg)
		*m = *next.(*tui.Model)
		if !strings.Contains(screen(m), "beta") {
			t.Fatalf("stale dataLoadedMsg overwrote newer state and hid beta:\n%s", screen(m))
		}
	})

	t.Run("stale checkFinishedMsg is discarded via checkSeq", func(t *testing.T) {
		f := newFixture(t)
		f.setupSkillWithUpdate("alpha", "# Alpha v1\n", "# Alpha v2\n")
		a := f.newApp()
		m := openSized(t, a, 100, 30)
		pressRun(m, "2")

		cmd := press(m, "r")
		if cmd == nil {
			t.Fatal("r returned nil cmd")
		}
		// Simulate an older checkFinishedMsg (seq 0) arriving while seq 1 is in flight.
		next, staleFollow := m.Update(tui.NewCheckFinishedMsgForTest(nil))
		*m = *next.(*tui.Model)
		if staleFollow != nil {
			t.Fatalf("stale checkFinishedMsg triggered follow-up cmd")
		}
		if !strings.Contains(m.StatusForTest(), "Revisando") {
			t.Fatalf("stale checkFinishedMsg overwrote in-flight check status: %q", m.StatusForTest())
		}
		runSyncCmd(m, cmd)
	})

	t.Run("stale diffLoadedMsg is discarded without switching to modeDiff", func(t *testing.T) {
		f := newFixture(t)
		f.setupSkillWithUpdate("alpha", "# Alpha v1\n", "# Alpha v2\n")
		a := f.newApp()
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}
		m := openSized(t, a, 100, 30)
		pressRun(m, "2")

		diffCmd := press(m, "enter")
		if diffCmd == nil {
			t.Fatal("enter on candidate returned nil cmd")
		}
		pressRun(m, "?")
		if !strings.Contains(screen(m), "Atajos de teclado") {
			t.Fatalf("expected help modal open:\n%s", screen(m))
		}

		diffMsg := diffCmd()
		next, _ := m.Update(diffMsg)
		*m = *next.(*tui.Model)
		got := screen(m)
		if strings.Contains(got, "+# Alpha v2") {
			t.Fatalf("stale diffLoadedMsg hijacked active help modal:\n%s", got)
		}
		if !strings.Contains(got, "Atajos de teclado") {
			t.Fatalf("active help modal disappeared after stale diffLoadedMsg:\n%s", got)
		}
	})
}

func TestS3V1CompletionDoesNotHijackUnrelatedModal(t *testing.T) {
	t.Run("applyFinishedMsg preserves active help modal on normal error", func(t *testing.T) {
		f := newFixture(t)
		a := f.newApp()
		m := openSized(t, a, 100, 30)
		pressRun(m, "?")

		next, _ := m.Update(tui.NewApplyFinishedMsgForTest(
			updates.ApplyResult{Target: "lock:alpha", Outcome: updates.OutcomeRejected},
			nil,
			errors.New("boom"),
		))
		*m = *next.(*tui.Model)
		if !strings.Contains(screen(m), "Atajos de teclado") {
			t.Fatalf("applyFinishedMsg closed unrelated help modal:\n%s", screen(m))
		}
	})

	t.Run("applyFinishedMsg preserves active help modal even with replacement candidate", func(t *testing.T) {
		f := newFixture(t)
		f.setupSkillWithUpdate("alpha", "# Alpha v1\n", "# Alpha v2\n")
		a := f.newApp()
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}
		cand, err := a.CandidateFor("lock:alpha")
		if err != nil {
			t.Fatal(err)
		}
		m := openSized(t, a, 100, 30)
		pressRun(m, "?")

		next, cmd := m.Update(tui.NewApplyFinishedMsgForTest(
			updates.ApplyResult{Target: "lock:alpha", CandidateID: cand.ID, Outcome: updates.OutcomeRejected},
			&cand,
			errors.Join(updates.ErrRejected, updates.ErrNotPending),
		))
		*m = *next.(*tui.Model)
		runSyncCmd(m, cmd)
		got := screen(m)
		if !strings.Contains(got, "Atajos de teclado") || strings.Contains(got, "+# Alpha v2") {
			t.Fatalf("applyFinishedMsg hijacked active help modal:\n%s", got)
		}
	})

	t.Run("skipFinishedMsg preserves active help modal", func(t *testing.T) {
		f := newFixture(t)
		f.setupSkillWithUpdate("alpha", "# Alpha v1\n", "# Alpha v2\n")
		a := f.newApp()
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}
		m := openSized(t, a, 100, 30)
		pressRun(m, "2")

		skipCmd := press(m, "o")
		if skipCmd == nil {
			t.Fatal("o returned nil cmd")
		}
		pressRun(m, "?")
		skipMsg := skipCmd()
		next, _ := m.Update(skipMsg)
		*m = *next.(*tui.Model)
		if !strings.Contains(screen(m), "Atajos de teclado") {
			t.Fatalf("skipFinishedMsg closed unrelated help modal:\n%s", screen(m))
		}
	})

	t.Run("settingsSavedMsg preserves active help modal", func(t *testing.T) {
		f := newFixture(t)
		a := f.newApp()
		m := openSized(t, a, 100, 30)
		pressRun(m, "c")
		pressRun(m, "down")

		saveCmd := press(m, "enter")
		if saveCmd == nil {
			t.Fatal("toggling notifications returned nil cmd")
		}
		pressRun(m, "?")
		saveMsg := saveCmd()
		next, _ := m.Update(saveMsg)
		*m = *next.(*tui.Model)
		if !strings.Contains(screen(m), "Atajos de teclado") {
			t.Fatalf("settingsSavedMsg closed unrelated help modal:\n%s", screen(m))
		}
	})
}

func TestS3DiscardRevisionSerializesNewResolveCmd(t *testing.T) {
	mc := newMachine(t)
	mc.publishTool()
	m := open(t, mc.newApp())

	pressRun(m, "3")
	pressRun(m, "enter")
	typeText(m, "acme/tools")
	pressRun(m, "enter")

	if _, err := os.Stat(mc.p.InstallStagingDir()); err != nil {
		t.Fatalf("expected staging dir before cancel: %v", err)
	}

	discardCmd := press(m, "esc")
	if discardCmd == nil {
		t.Fatal("cancelling install review returned nil cmd")
	}

	// Start a new install immediately before DiscardRevision finishes.
	pressRun(m, "enter")
	typeText(m, "acme/tools")
	resolveCmd := press(m, "enter")
	if resolveCmd != nil {
		t.Fatal("new resolveCmd launched concurrently while DiscardRevision is still pending")
	}
	if !strings.Contains(m.StatusForTest(), text.TUIResolving) {
		t.Fatalf("expected resolving status while waiting on pending discard, got %q", m.StatusForTest())
	}

	// Finish the pending DiscardRevision; the queued resolveCmd must now be emitted.
	discardMsg := discardCmd()
	next, nextCmd := m.Update(discardMsg)
	*m = *next.(*tui.Model)
	if nextCmd == nil {
		t.Fatal("completing DiscardRevision did not dispatch queued resolveCmd")
	}
	runSyncCmd(m, nextCmd)
	if !strings.Contains(screen(m), "tidy") {
		t.Fatalf("queued install did not reach review screen:\n%s", screen(m))
	}
}

func extractBatchCmdMsg(cmd tea.Cmd, match func(tea.Msg) bool) tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if msg == nil {
		return nil
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if found := extractBatchCmdMsg(c, match); found != nil {
				return found
			}
		}
		return nil
	}
	if match(msg) {
		return msg
	}
	return nil
}

func TestS3EscDuringResolveSerializesNewResolveCmd(t *testing.T) {
	t.Run("cancelled resolve that already staged discards before starting queued resolve", func(t *testing.T) {
		mc := newMachine(t)
		mc.publishTool()
		m := open(t, mc.newApp())

		pressRun(m, "3")
		pressRun(m, "enter")
		typeText(m, "acme/tools")
		resolve1Cmd := press(m, "enter")
		if resolve1Cmd == nil {
			t.Fatal("starting install returned nil cmd")
		}

		// Simulate resolve1 finishing in the background right before Esc is processed.
		var resolve1Msg tea.Msg
		resolve1Msg = extractBatchCmdMsg(resolve1Cmd, func(msg tea.Msg) bool {
			// resolvedMsg is unexported in tui; match by type name.
			return strings.Contains(fmt.Sprintf("%T", msg), "resolvedMsg")
		})
		if resolve1Msg == nil {
			t.Fatal("expected resolvedMsg from resolve1Cmd")
		}

		// User presses Esc while resolve1Msg has not yet been delivered to Update.
		pressRun(m, "esc")

		// User immediately starts a second install before resolve1Msg arrives.
		pressRun(m, "enter")
		typeText(m, "acme/tools")
		resolve2Cmd := press(m, "enter")
		if resolve2Cmd != nil {
			t.Fatal("new resolveCmd launched concurrently while previous resolveCmd is still in flight")
		}
		if !strings.Contains(m.StatusForTest(), text.TUIResolving) {
			t.Fatalf("expected resolving status while waiting on in-flight resolve, got %q", m.StatusForTest())
		}

		// Deliver resolve1Msg; it must trigger DiscardRevision and still hold resolve2Cmd.
		next, discardCmd := m.Update(resolve1Msg)
		*m = *next.(*tui.Model)
		if discardCmd == nil {
			t.Fatal("stale resolvedMsg with staged path did not return DiscardRevision cmd")
		}
		if !strings.Contains(m.StatusForTest(), text.TUIResolving) {
			t.Fatalf("expected resolving status to remain while discarding stale staging, got %q", m.StatusForTest())
		}

		// Complete DiscardRevision; queued resolve2Cmd must now be dispatched.
		discardMsg := discardCmd()
		next, nextCmd := m.Update(discardMsg)
		*m = *next.(*tui.Model)
		if nextCmd == nil {
			t.Fatal("completing DiscardRevision did not dispatch queued resolveCmd")
		}
		runSyncCmd(m, nextCmd)
		if !strings.Contains(screen(m), "tidy") {
			t.Fatalf("queued install did not reach review screen:\n%s", screen(m))
		}
	})

	t.Run("cancelled resolve without staging dispatches queued resolve immediately", func(t *testing.T) {
		mc := newMachine(t)
		mc.publishTool()
		m := open(t, mc.newApp())

		pressRun(m, "3")
		pressRun(m, "enter")
		typeText(m, "acme/tools")
		resolve1Cmd := press(m, "enter")
		if resolve1Cmd == nil {
			t.Fatal("starting install returned nil cmd")
		}

		// User presses Esc before resolve1Cmd runs, cancelling its context.
		pressRun(m, "esc")

		// User immediately starts a second install.
		pressRun(m, "enter")
		typeText(m, "acme/tools")
		resolve2Cmd := press(m, "enter")
		if resolve2Cmd != nil {
			t.Fatal("new resolveCmd launched concurrently while cancelled resolveCmd is still in flight")
		}

		// Cancelled resolve1Cmd finishes with context.Canceled (no staging).
		resolve1Msg := extractBatchCmdMsg(resolve1Cmd, func(msg tea.Msg) bool {
			return strings.Contains(fmt.Sprintf("%T", msg), "resolvedMsg")
		})
		if resolve1Msg == nil {
			t.Fatal("expected resolvedMsg from cancelled resolve1Cmd")
		}
		next, nextCmd := m.Update(resolve1Msg)
		*m = *next.(*tui.Model)
		if nextCmd == nil {
			t.Fatal("completing cancelled resolveCmd did not dispatch queued resolveCmd")
		}
		runSyncCmd(m, nextCmd)
		if !strings.Contains(screen(m), "tidy") {
			t.Fatalf("queued install did not reach review screen:\n%s", screen(m))
		}
	})
}

func TestS3CandidateReplacementBlocksApprovalUntilNewDiffLoads(t *testing.T) {
	t.Run("replacement clears old diff immediately and blocks approval until diffLoadedMsg arrives", func(t *testing.T) {
		f := newFixture(t)
		f.setupSkillWithUpdate("alpha", "# Alpha v1\n", "# Alpha v2\n")
		a := f.newApp()
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}
		candV2, err := a.CandidateFor("lock:alpha")
		if err != nil {
			t.Fatal(err)
		}

		m := openSized(t, a, 100, 30)
		pressRun(m, "2")
		pressRun(m, "enter")
		if !strings.Contains(screen(m), "+# Alpha v2") {
			t.Fatalf("expected v2 diff visible:\n%s", screen(m))
		}

		// Upstream publishes v3 and another check supersedes v2.
		f.publish("alpha", map[string]string{"SKILL.md": "# Alpha v3\n"})
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}
		candV3, err := a.CandidateFor("lock:alpha")
		if err != nil {
			t.Fatal(err)
		}

		next, cmd := m.Update(tui.NewApplyFinishedMsgForTest(
			updates.ApplyResult{Target: "lock:alpha", CandidateID: candV2.ID, Outcome: updates.OutcomeRejected},
			&candV3,
			errors.Join(updates.ErrRejected, updates.ErrApprovalMismatch),
		))
		*m = *next.(*tui.Model)
		if cmd == nil {
			t.Fatal("expected follow-up batch cmd for replacement candidate")
		}

		// Immediately after replacement (before diffLoadedMsg arrives): old diff must be gone.
		got := screen(m)
		if strings.Contains(got, "+# Alpha v2") {
			t.Fatalf("old candidate diff remained visible after replacement:\n%s", got)
		}

		// Approval keys must be blocked while the new candidate's diff is still loading.
		if applyCmd := press(m, "a"); applyCmd != nil {
			t.Fatalf("pressing 'a' before new diff loaded returned cmd")
		}
		if strings.Contains(screen(m), "¿Actualizar alpha?") {
			t.Fatalf("pressing 'a' opened confirmation before new diff loaded:\n%s", screen(m))
		}
		if yCmd := press(m, "y"); yCmd != nil {
			t.Fatalf("pressing 'y' before new diff loaded triggered apply cmd")
		}

		// Now deliver the batched loadData + loadDiff commands; v3 diff appears and approval works.
		runSyncCmd(m, cmd)
		if !strings.Contains(screen(m), "+# Alpha v3") {
			t.Fatalf("expected v3 diff after diffLoadedMsg:\n%s", screen(m))
		}
		pressRun(m, "a")
		if !strings.Contains(screen(m), "¿Actualizar alpha?") {
			t.Fatalf("expected confirmation modal once v3 diff loaded:\n%s", screen(m))
		}
		pressRun(m, "y")
		disk, err := os.ReadFile(filepath.Join(f.home.Paths().StoreDir(), "alpha", "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		if string(disk) != "# Alpha v3\n" {
			t.Fatalf("SKILL.md = %q, want v3 after confirmed approval", string(disk))
		}
	})

	t.Run("failed diff load keeps approval blocked and does not show old diff", func(t *testing.T) {
		f := newFixture(t)
		f.setupSkillWithUpdate("alpha", "# Alpha v1\n", "# Alpha v2\n")
		a := f.newApp()
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}
		candV2, err := a.CandidateFor("lock:alpha")
		if err != nil {
			t.Fatal(err)
		}

		m := openSized(t, a, 100, 30)
		pressRun(m, "2")
		pressRun(m, "enter")
		if !strings.Contains(screen(m), "+# Alpha v2") {
			t.Fatalf("expected v2 diff visible:\n%s", screen(m))
		}

		f.publish("alpha", map[string]string{"SKILL.md": "# Alpha v3\n"})
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}
		candV3, err := a.CandidateFor("lock:alpha")
		if err != nil {
			t.Fatal(err)
		}

		next, cmd := m.Update(tui.NewApplyFinishedMsgForTest(
			updates.ApplyResult{Target: "lock:alpha", CandidateID: candV2.ID, Outcome: updates.OutcomeRejected},
			&candV3,
			errors.Join(updates.ErrRejected, updates.ErrApprovalMismatch),
		))
		*m = *next.(*tui.Model)

		// Corrupt/remove candV3 staged path so loadDiff fails.
		if err := os.RemoveAll(candV3.StagedPath); err != nil {
			t.Fatal(err)
		}
		batch := cmd().(tea.BatchMsg)
		for _, sub := range batch {
			runSyncCmd(m, sub)
		}

		got := screen(m)
		if strings.Contains(got, "+# Alpha v2") {
			t.Fatalf("old candidate diff visible after failed replacement diff load:\n%s", got)
		}
		if applyCmd := press(m, "a"); applyCmd != nil {
			t.Fatalf("pressing 'a' after failed diff load returned cmd")
		}
		if strings.Contains(screen(m), "¿Actualizar alpha?") {
			t.Fatalf("pressing 'a' opened confirmation after failed diff load:\n%s", screen(m))
		}
		if yCmd := press(m, "y"); yCmd != nil {
			t.Fatalf("pressing 'y' after failed diff load triggered apply cmd")
		}
	})
}
