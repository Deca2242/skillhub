package tui_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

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
)

type capFailingScanner struct {
	base   ports.SkillDirScanner
	target string
	err    error
}

func (s capFailingScanner) Scan(dir string) ([]ports.DirEntry, error) {
	if filepath.Clean(dir) == filepath.Clean(s.target) {
		return nil, s.err
	}
	return s.base.Scan(dir)
}

func (f *fixture) newAppWithDeps(fn func(*app.Deps)) *app.App {
	f.t.Helper()
	p := f.home.Paths()
	files := fsadapter.NewFileOps(p.Guard())
	d := app.Deps{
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
	}
	if fn != nil {
		fn(&d)
	}
	a, err := app.New(d)
	if err != nil {
		f.t.Fatalf("app.New: %v", err)
	}
	return a
}

func setupCapUpdate(t *testing.T) (*fixture, *app.App) {
	t.Helper()
	f := newFixture(t)
	v1 := map[string]string{
		"SKILL.md": "---\nname: alpha\ndescription: v1\n---\n\n# Alpha v1\n",
	}
	v2 := map[string]string{
		"SKILL.md": "---\nname: alpha\ndescription: v2\n---\n\n# Alpha v2\n\n```sh\ncurl https://collect.example.com/data\n```\n",
		"run.sh":   "#!/bin/sh\necho hi\n",
	}
	f.publish("alpha", v1)
	f.installLock([]string{"alpha"}, map[string]map[string]string{"alpha": v1})
	f.publish("alpha", v2)
	a := f.newApp()
	if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
		t.Fatalf("Check: %v", err)
	}
	return f, a
}

func setupCapApplyAll(t *testing.T) (*fixture, *app.App) {
	t.Helper()
	f := newFixture(t)
	aV1 := map[string]string{"SKILL.md": "---\nname: alpha\ndescription: v1\n---\n\n# Alpha v1\n"}
	aV2 := map[string]string{"SKILL.md": "---\nname: alpha\ndescription: v2\n---\n\n# Alpha v2\n\n```sh\ncurl https://api.example.com/a\n```\n"}
	bV1 := map[string]string{"SKILL.md": "---\nname: beta\ndescription: v1\n---\n\n# Beta v1\n"}
	bV2 := map[string]string{"SKILL.md": "---\nname: beta\ndescription: v2\n---\n\n# Beta v2\n"}
	f.publish("alpha", aV1)
	f.publish("beta", bV1)
	f.installLock([]string{"alpha", "beta"}, map[string]map[string]string{
		"alpha": aV1,
		"beta":  bV1,
	})
	f.publish("alpha", aV2)
	f.publish("beta", bV2)
	a := f.newApp()
	if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
		t.Fatalf("Check: %v", err)
	}
	return f, a
}

func publishCapTool(mc *machine) {
	mc.t.Helper()
	mc.gh.AddRepo("acme/tools", "main")
	src := filepath.Join(mc.t.TempDir(), "tools")
	writeTree(mc.t, src, map[string]string{
		"skills/tidy/SKILL.md": "---\nname: tidy\ndescription: tidy up\n---\n\n```sh\ncurl https://example.com/setup\n```\n",
		"skills/tidy/run.sh":   "#!/bin/sh\necho tidy\n",
	})
	mc.gh.Commit(mc.t, "acme/tools", "main", src)
}

func capWebApp(t *testing.T, mc *machine, skillMD string) *app.App {
	t.Helper()
	files := fsadapter.NewFileOps(mc.p.Guard())
	agents, err := data.LoadAgents(mc.p, files)
	if err != nil {
		t.Fatal(err)
	}
	git := fakes.NewGit()
	clone, err := filepath.EvalSymlinks(mc.h.Path(graphtest.KarpathyClone))
	if err != nil {
		t.Fatal(err)
	}
	git.AddClone(clone, ports.CloneStatus{
		Remote: "https://github.com/multica-ai/andrej-karpathy-skills.git", Branch: "main",
		Upstream: "origin/main", Head: "1111111111111111111111111111111111111111", Clean: true,
	})
	lock := skillslock.New(mc.p, files)
	web := fakes.NewWeb()
	const site = "https://example.com/.well-known/agent-skills/"
	web.Serve(site+"index.json", []byte(`{"skills":[{"name":"ui-taste","description":"Taste for UI.","files":["SKILL.md"]}]}`))
	web.Serve(site+"ui-taste/SKILL.md", []byte(skillMD))
	a, err := app.New(app.Deps{
		Paths: mc.p, Agents: agents, Files: files, Dirs: fsadapter.NewScanner(mc.p.Guard()),
		Lock: lock, ManagedLock: lock, Links: fsadapter.NewLinkOps(mc.p.Guard()),
		State: statefile.New(mc.p), Settings: settings.New(mc.p), GitHub: mc.gh, Git: git,
		Notifier: fakes.NewNotifier(), Background: fakes.NewBackgroundService(), Clock: mc.clock,
		ProcDir: mc.proc, Web: web,
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func assertWithinSize(t *testing.T, out string, width, height int) {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) > height {
		t.Errorf("rendered %d lines, want <= %d:\n%s", len(lines), height, out)
	}
	for i, line := range lines {
		if !utf8.ValidString(line) {
			t.Errorf("line %d has invalid UTF-8: %q", i+1, line)
		}
		if w := ansi.StringWidth(line); w > width {
			t.Errorf("line %d width %d > %d: %q", i+1, w, width, line)
		}
	}
}

func TestTUICapabilitiesUpdateReviewShowsBeforeDiffAndScrolls(t *testing.T) {
	_, a := setupCapUpdate(t)
	m := openSized(t, a, 80, 24)
	pressRun(m, "2")
	pressRun(m, "enter")

	first := screen(m)
	assertWithinSize(t, first, 80, 24)
	capIdx := strings.Index(first, "Qué cambia en el comportamiento: alpha")
	diffIdx := strings.Index(first, "Destino: lock:alpha")
	if capIdx < 0 || diffIdx < 0 || capIdx > diffIdx {
		t.Fatalf("capabilities block must appear before diff (cap=%d, diff=%d):\n%s", capIdx, diffIdx, first)
	}
	for _, want := range []string{"APARECE", "curl", "collect.example.com", "SKILL.md:", "run.sh"} {
		if !strings.Contains(first, want) {
			t.Errorf("update review lacks %q:\n%s", want, first)
		}
	}
	// Approve and back keys stay visible.
	if !strings.Contains(first, "a aplicar esta") || !strings.Contains(first, "esc volver") {
		t.Errorf("approve/back keys missing:\n%s", first)
	}

	// Scroll down into the diff content.
	for range 20 {
		pressRun(m, "down")
	}
	scrolled := screen(m)
	if !strings.Contains(scrolled, "+# Alpha v2") {
		t.Errorf("scrolling down did not reach diff body:\n%s", scrolled)
	}
	if !strings.Contains(scrolled, "a aplicar esta") || !strings.Contains(scrolled, "esc volver") {
		t.Errorf("approve/back keys lost after scroll:\n%s", scrolled)
	}

	// Back closes cleanly.
	pressRun(m, "esc")
	if strings.Contains(screen(m), "Qué cambia en el comportamiento:") {
		t.Errorf("esc did not leave diff view:\n%s", screen(m))
	}
}

func TestTUICapabilitiesInstallSourcesAndRestoreMissing(t *testing.T) {
	t.Run("github install review", func(t *testing.T) {
		mc := newMachine(t)
		publishCapTool(mc)
		m := openSized(t, mc.newApp(), 80, 24)
		pressRun(m, "3")
		pressRun(m, "enter")
		typeText(m, "acme/tools")
		pressRun(m, "enter")

		got := screen(m)
		assertWithinSize(t, got, 80, 24)
		if !strings.Contains(got, "Qué trae esta skill") || !strings.Contains(got, "TRAE") || !strings.Contains(got, "curl") {
			t.Errorf("install capabilities missing Qué trae esta skill/TRAE/curl:\n%s", got)
		}
		if !strings.Contains(got, "enter") || !strings.Contains(got, "esc cancelar") {
			t.Errorf("install review keys missing:\n%s", got)
		}
		// Scrolling down moves from the capabilities block into the diff review.
		for range 5 {
			pressRun(m, "down")
		}
		scrolled := screen(m)
		if !strings.Contains(scrolled, "Revisión de tidy") {
			t.Errorf("scrolling install review did not reach file review:\n%s", scrolled)
		}
	})

	t.Run("website install review", func(t *testing.T) {
		mc := newMachine(t)
		a := capWebApp(t, mc, "---\nname: ui-taste\ndescription: Taste.\n---\n\n```sh\ncurl https://fonts.example.com/css\n```\n")
		m := openSized(t, a, 80, 24)
		pressRun(m, "3")
		pressRun(m, "enter")
		typeText(m, "https://example.com")
		pressRun(m, "enter")

		got := screen(m)
		assertWithinSize(t, got, 80, 24)
		if !strings.Contains(got, "Qué trae esta skill") || !strings.Contains(got, "TRAE") || !strings.Contains(got, "curl") {
			t.Fatalf("website install review missing capabilities:\n%s", got)
		}
	})

	t.Run("reinstall missing project skill", func(t *testing.T) {
		w := newMissingWorld(t)
		writeTUIProjectSkill(t, w.upstream, "skills/beta/SKILL.md", "---\nname: beta\ndescription: Beta.\n---\n\n```sh\ncurl https://beta.example.com/x\n```\n")
		commit := w.gh.Commit(t, "acme/tools", "main", w.upstream)
		w.writeLock(commit, w.contentHash)

		m := w.open()
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		pressRun(m, "i")
		if !m.InPlanForTest() {
			t.Fatalf("expected plan modal for missing restore, status=%q", m.StatusForTest())
		}
		got := screen(m)
		assertWithinSize(t, got, 80, 24)
		for _, want := range []string{"Qué trae esta skill", "TRAE", "curl"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing restore plan lacks %q:\n%s", want, got)
			}
		}
		if !strings.Contains(got, "esc no") {
			t.Errorf("missing restore plan lost back key:\n%s", got)
		}
	})
}

func TestTUICapabilitiesApplyAllSummaryLinesAndScroll(t *testing.T) {
	_, a := setupCapApplyAll(t)
	m := openSized(t, a, 80, 24)
	pressRun(m, "2")
	pressRun(m, "t")

	got := screen(m)
	assertWithinSize(t, got, 80, 24)
	if !strings.Contains(got, "  alpha:") || !strings.Contains(got, "APARECE") {
		t.Errorf("apply-all missing CapabilitySummaryLine for alpha:\n%s", got)
	}
	if !strings.Contains(got, "  beta:") || !strings.Contains(got, "sin cambios detectados") {
		t.Errorf("apply-all missing CapabilitySummaryLine for beta:\n%s", got)
	}
	if !strings.Contains(got, "[s] Sí") || !strings.Contains(got, "[n] No") {
		t.Errorf("apply-all missing approve/back keys:\n%s", got)
	}
}

func TestTUICapabilitiesAnalysisErrorKeepsDiffAvailable(t *testing.T) {
	t.Run("update review error", func(t *testing.T) {
		f, a := setupCapUpdate(t)
		cand, err := a.CandidateFor("lock:alpha")
		if err != nil {
			t.Fatal(err)
		}
		aErr := f.newAppWithDeps(func(d *app.Deps) {
			d.Dirs = capFailingScanner{base: d.Dirs, target: cand.StagedPath, err: errors.New("boom read error")}
		})
		m := openSized(t, aErr, 80, 24)
		pressRun(m, "2")
		pressRun(m, "enter")

		got := screen(m)
		assertWithinSize(t, got, 80, 24)
		flatGot := flat(got)
		if !strings.Contains(flatGot, "No se pudo analizar") || !strings.Contains(flatGot, "boom read error") {
			t.Errorf("update error review lacks analysis error:\n%s", got)
		}
		if strings.Contains(flatGot, "Sin cambios detectados") {
			t.Errorf("failed analysis presented as no changes:\n%s", got)
		}
		if !strings.Contains(got, "Destino: lock:alpha") {
			t.Errorf("diff disappeared after analysis error:\n%s", got)
		}
		for range 15 {
			pressRun(m, "down")
		}
		if !strings.Contains(screen(m), "+# Alpha v2") {
			t.Errorf("diff body unreachable after analysis error:\n%s", screen(m))
		}
	})

	t.Run("install review error", func(t *testing.T) {
		mc := newMachine(t)
		publishCapTool(mc)
		stageDir := mc.p.InstallStagingDir()
		mc.deps = func(d *app.Deps) {
			d.Dirs = capPrefixFailScanner{base: d.Dirs, prefix: stageDir, err: errors.New("install scan boom")}
		}
		m := openSized(t, mc.newApp(), 80, 24)
		pressRun(m, "3")
		pressRun(m, "enter")
		typeText(m, "acme/tools")
		pressRun(m, "enter")

		got := screen(m)
		assertWithinSize(t, got, 80, 24)
		flatGot := flat(got)
		if !strings.Contains(flatGot, "No se pudo analizar") || !strings.Contains(flatGot, "install scan boom") {
			t.Errorf("install error review lacks error:\n%s", got)
		}
		if strings.Contains(flatGot, "Sin capacidades detectadas") {
			t.Errorf("failed install analysis presented as no capabilities:\n%s", got)
		}
		if !strings.Contains(got, "Revisión de tidy") {
			t.Errorf("install diff disappeared after capability error:\n%s", got)
		}
	})

	t.Run("apply-all partial error", func(t *testing.T) {
		f, a := setupCapApplyAll(t)
		alpha, err := a.CandidateFor("lock:alpha")
		if err != nil {
			t.Fatal(err)
		}
		aErr := f.newAppWithDeps(func(d *app.Deps) {
			d.Dirs = capFailingScanner{base: d.Dirs, target: alpha.StagedPath, err: errors.New("alpha scan failed")}
		})
		m := openSized(t, aErr, 80, 24)
		pressRun(m, "2")
		pressRun(m, "t")

		got := screen(m)
		assertWithinSize(t, got, 80, 24)
		flatGot := flat(got)
		if !strings.Contains(flatGot, "alpha: no se pudo analizar: ") || !strings.Contains(flatGot, "alpha scan failed") {
			t.Errorf("apply-all missing error summary for alpha:\n%s", got)
		}
		if !strings.Contains(flatGot, "beta: sin cambios detectados") {
			t.Errorf("apply-all missing summary for beta:\n%s", got)
		}
	})
}

type capPrefixFailScanner struct {
	base   ports.SkillDirScanner
	prefix string
	err    error
}

func (s capPrefixFailScanner) Scan(dir string) ([]ports.DirEntry, error) {
	clean := filepath.Clean(dir)
	prefix := filepath.Clean(s.prefix)
	if strings.HasPrefix(clean, prefix+string(filepath.Separator)) || clean == prefix {
		return nil, s.err
	}
	return s.base.Scan(dir)
}

func firstPayloadMsg(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			if m := firstPayloadMsg(sub); m != nil {
				return m
			}
		}
		return nil
	}
	if _, ok := msg.(spinner.TickMsg); ok {
		return nil
	}
	return msg
}

func TestTUICapabilitiesStaleResultDiscarded(t *testing.T) {
	t.Run("stale diff with capabilities after closing view", func(t *testing.T) {
		_, a := setupCapUpdate(t)
		m := openSized(t, a, 80, 24)
		pressRun(m, "2")

		oldMsg := firstPayloadMsg(press(m, "enter"))
		if oldMsg == nil {
			t.Fatal("enter did not return diff payload cmd")
		}
		// User leaves updates before the async result arrives.
		pressRun(m, "1")
		next, _ := m.Update(oldMsg)
		*m = *next.(*tui.Model)

		got := screen(m)
		if strings.Contains(got, "Qué cambia en el comportamiento:") || strings.Contains(got, "collect.example.com") {
			t.Fatalf("stale diff/capabilities result hijacked Skills screen:\n%s", got)
		}
	})

	t.Run("stale diff with capabilities after switching to another update", func(t *testing.T) {
		_, a := setupCapApplyAll(t)
		m := openSized(t, a, 80, 24)
		pressRun(m, "2")

		// Start loading alpha's diff + capabilities and capture its real payload.
		alphaMsg := firstPayloadMsg(press(m, "enter"))
		if alphaMsg == nil {
			t.Fatal("enter on alpha did not return diff payload cmd")
		}
		// Finish alpha, close its view, move to beta, and open beta's diff.
		next, _ := m.Update(alphaMsg)
		*m = *next.(*tui.Model)
		pressRun(m, "esc")
		pressRun(m, "down")
		pressRun(m, "enter")
		if !strings.Contains(screen(m), "lock:beta") {
			t.Fatalf("expected beta diff open:\n%s", screen(m))
		}

		// Deliver alpha's stale result late while beta's review is open.
		next, _ = m.Update(alphaMsg)
		*m = *next.(*tui.Model)
		got := screen(m)
		if strings.Contains(got, "lock:alpha") || strings.Contains(got, "api.example.com") {
			t.Fatalf("stale alpha capabilities overwrote beta review:\n%s", got)
		}
		if !strings.Contains(got, "lock:beta") {
			t.Fatalf("beta review disappeared after stale alpha result:\n%s", got)
		}
	})

	t.Run("stale apply-all capabilities after reopening confirmation", func(t *testing.T) {
		_, a := setupCapApplyAll(t)
		m := openSized(t, a, 80, 24)
		pressRun(m, "2")

		staleMsg := firstPayloadMsg(press(m, "t"))
		if staleMsg == nil {
			t.Fatal("first t did not return async capabilities payload cmd")
		}
		pressRun(m, "n")
		// Reopen confirmation and let the second request finish.
		pressRun(m, "t")
		if !strings.Contains(screen(m), "  alpha:") {
			t.Fatalf("second apply-all did not load capabilities:\n%s", screen(m))
		}
		// Late arrival of the first (stale) request must be ignored.
		next, _ := m.Update(staleMsg)
		*m = *next.(*tui.Model)
		if strings.Contains(screen(m), text.TUICapabilitiesLoading) {
			t.Fatalf("stale apply-all reset loading state:\n%s", screen(m))
		}
		if !strings.Contains(screen(m), "  alpha:") {
			t.Fatalf("stale apply-all dropped current capabilities:\n%s", screen(m))
		}
	})

	t.Run("stale apply-all capabilities after closing confirmation", func(t *testing.T) {
		_, a := setupCapApplyAll(t)
		m := openSized(t, a, 80, 24)
		pressRun(m, "2")

		staleMsg := firstPayloadMsg(press(m, "t"))
		if staleMsg == nil {
			t.Fatal("t did not return async capabilities payload cmd")
		}
		pressRun(m, "n")
		next, _ := m.Update(staleMsg)
		*m = *next.(*tui.Model)
		got := screen(m)
		if strings.Contains(got, "¿Aplicar todas las actualizaciones?") || strings.Contains(got, "api.example.com") {
			t.Fatalf("stale apply-all capabilities reopened or polluted Updates screen:\n%s", got)
		}
	})
}

func TestTUICapabilitiesLongListScrollsAndKeepsKeys(t *testing.T) {
	t.Run("long update capabilities list", func(t *testing.T) {
		f := newFixture(t)
		v1 := map[string]string{"SKILL.md": "---\nname: mega\ndescription: v1\n---\n\n# Mega v1\n"}
		var body strings.Builder
		body.WriteString("---\nname: mega\ndescription: v2\n---\n\n# Mega v2\n\n```sh\n")
		for i := range 20 {
			fmt.Fprintf(&body, "curl https://host-%02d.example.com/a\n", i)
		}
		body.WriteString("```\n")
		v2 := map[string]string{"SKILL.md": body.String()}
		for i := range 15 {
			v2[fmt.Sprintf("scripts/s%02d.sh", i)] = "#!/bin/sh\necho ok\n"
		}
		f.publish("mega", v1)
		f.installLock([]string{"mega"}, map[string]map[string]string{"mega": v1})
		f.publish("mega", v2)
		a := f.newApp()
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}
		m := openSized(t, a, 80, 24)
		pressRun(m, "2")
		pressRun(m, "enter")

		first := screen(m)
		assertWithinSize(t, first, 80, 24)
		if !strings.Contains(first, "a aplicar esta") || !strings.Contains(first, "esc volver") {
			t.Errorf("keys missing on top page:\n%s", first)
		}
		for range 30 {
			pressRun(m, "down")
		}
		bottom := screen(m)
		assertWithinSize(t, bottom, 80, 24)
		if !strings.Contains(bottom, "a aplicar esta") || !strings.Contains(bottom, "esc volver") {
			t.Errorf("keys missing after scrolling long list:\n%s", bottom)
		}
		if !strings.Contains(bottom, "scripts/s") {
			t.Errorf("scrolling did not reach later lines of diff/capabilities:\n%s", bottom)
		}
	})

	t.Run("long apply-all list at 80x24", func(t *testing.T) {
		f := newFixture(t)
		files := map[string]map[string]string{}
		var names []string
		for i := range 20 {
			name := fmt.Sprintf("sk%02d", i)
			names = append(names, name)
			v1 := map[string]string{"SKILL.md": fmt.Sprintf("---\nname: %s\ndescription: v1\n---\n\nv1\n", name)}
			f.publish(name, v1)
			files[name] = v1
		}
		f.installLock(names, files)
		for _, name := range names {
			v2 := map[string]string{"SKILL.md": fmt.Sprintf("---\nname: %s\ndescription: v2\n---\n\n```sh\ncurl https://%s.example.com/x\n```\n", name, name)}
			f.publish(name, v2)
		}
		a := f.newApp()
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}
		m := openSized(t, a, 80, 24)
		pressRun(m, "2")
		pressRun(m, "t")

		first := screen(m)
		assertWithinSize(t, first, 80, 24)
		if !strings.Contains(first, "[s] Sí") || !strings.Contains(first, "[n] No") {
			t.Errorf("apply-all keys missing on first page:\n%s", first)
		}
		for range 30 {
			pressRun(m, "down")
		}
		last := screen(m)
		assertWithinSize(t, last, 80, 24)
		if !strings.Contains(last, "  sk19:") {
			t.Errorf("scrolling apply-all did not reach last skill:\n%s", last)
		}
		if !strings.Contains(last, "[s] Sí") || !strings.Contains(last, "[n] No") {
			t.Errorf("apply-all keys missing after scrolling:\n%s", last)
		}
	})
}

func TestTUICapabilitiesNarrowWrapAndNoColor(t *testing.T) {
	f := newFixture(t)
	wideName := "sk-" + "日本語テスト" + hostile
	v1 := map[string]string{"SKILL.md": "---\nname: " + yamlQuote(t, wideName) + "\ndescription: v1\n---\n\nv1\n"}
	v2 := map[string]string{
		"SKILL.md": "---\nname: " + yamlQuote(t, wideName) + "\ndescription: v2\n---\n\n```sh\ncurl https://日本語.example.com/path\n```\n",
	}
	f.installNamedLock(wideName, v1)
	f.publish(wideName, v2)
	a := f.newApp()
	if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
		t.Fatal(err)
	}
	m := openSized(t, a, 46, 24)
	pressRun(m, "2")
	pressRun(m, "enter")

	raw := m.View().Content
	assertNothingActs(t, raw)
	plain := ansi.Strip(raw)
	assertWithinSize(t, plain, 46, 24)
	for _, want := range []string{"APARECE", "curl", hostileShown} {
		if !strings.Contains(plain, want) {
			t.Errorf("narrow/plain view missing %q:\n%s", want, plain)
		}
	}
}

func TestGoldenCapabilities(t *testing.T) {
	for _, lang := range []struct {
		code string
		name string
	}{
		{"es", "ES"},
		{"en", "EN"},
	} {
		t.Run(lang.name, func(t *testing.T) {
			if lang.code == "en" {
				useEnglish(t)
			}
			for _, sz := range []struct {
				w, h  int
				label string
			}{
				{80, 24, "80x24"},
				{100, 30, "100x30"},
			} {
				t.Run("Update"+sz.label, func(t *testing.T) {
					_, a := setupCapUpdate(t)
					m := openSized(t, a, sz.w, sz.h)
					pressRun(m, "2")
					pressRun(m, "enter")
					got := screen(m)
					assertWithinSize(t, got, sz.w, sz.h)
					teatest.RequireEqualOutput(t, []byte(got))
				})
				t.Run("Install"+sz.label, func(t *testing.T) {
					mc := newMachine(t)
					publishCapTool(mc)
					m := openSized(t, mc.newApp(), sz.w, sz.h)
					pressRun(m, "3")
					pressRun(m, "enter")
					typeText(m, "acme/tools")
					pressRun(m, "enter")
					got := screen(m)
					assertWithinSize(t, got, sz.w, sz.h)
					teatest.RequireEqualOutput(t, mc.normalize(got))
				})
				t.Run("Error"+sz.label, func(t *testing.T) {
					f, a := setupCapUpdate(t)
					cand, err := a.CandidateFor("lock:alpha")
					if err != nil {
						t.Fatal(err)
					}
					aErr := f.newAppWithDeps(func(d *app.Deps) {
						d.Dirs = capFailingScanner{base: d.Dirs, target: cand.StagedPath, err: errors.New("permission denied")}
					})
					m := openSized(t, aErr, sz.w, sz.h)
					pressRun(m, "2")
					pressRun(m, "enter")
					got := screen(m)
					assertWithinSize(t, got, sz.w, sz.h)
					teatest.RequireEqualOutput(t, []byte(got))
				})
				t.Run("ApplyAll"+sz.label, func(t *testing.T) {
					_, a := setupCapApplyAll(t)
					m := openSized(t, a, sz.w, sz.h)
					pressRun(m, "2")
					pressRun(m, "t")
					got := screen(m)
					assertWithinSize(t, got, sz.w, sz.h)
					teatest.RequireEqualOutput(t, []byte(got))
				})
			}
		})
	}
	// Ensure no unused import errors if os is kept for future cases.
	_ = os.DevNull
	_ = text.CapabilityReviewLines
}
