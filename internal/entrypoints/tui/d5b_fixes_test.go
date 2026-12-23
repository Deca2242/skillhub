package tui_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
	"github.com/Deca2242/skillhub/internal/updates"
)

func runForLangsAndSizes(t *testing.T, fn func(t *testing.T, lang string, w, h int)) {
	t.Helper()
	for _, lang := range []string{"es", "en"} {
		for _, sz := range [][2]int{{80, 24}, {100, 24}} {
			name := fmt.Sprintf("%s_%dx%d", lang, sz[0], sz[1])
			t.Run(name, func(t *testing.T) {
				if lang == "en" {
					useEnglish(t)
				}
				fn(t, lang, sz[0], sz[1])
			})
		}
	}
}

// Finding 1: Pressing 'a' from Updates list opens confirmation WITH risk and
// capabilities; while capabilities load, s/y/enter do not apply and say so;
// if capabilities fail to read, the error is shown and confirming is allowed.
func TestD5bFinding1ConfirmApplyShowsRiskAndCaps(t *testing.T) {
	t.Run("shows risk and caps after pressing a", func(t *testing.T) {
		runForLangsAndSizes(t, func(t *testing.T, lang string, w, h int) {
			_, a := setupCapUpdate(t)
			m := openSized(t, a, w, h)
			pressRun(m, "2")
			pressRun(m, "a")

			got := screen(m)
			assertWithinSize(t, got, w, h)
			if !strings.Contains(got, "collect.example.com") || !strings.Contains(got, "curl") {
				t.Errorf("confirm apply missing capabilities:\n%s", got)
			}
			riskWant := "Riesgo:"
			if lang == "en" {
				riskWant = "Risk:"
			}
			if !strings.Contains(got, riskWant) {
				t.Errorf("confirm apply missing %q:\n%s", riskWant, got)
			}
			if strings.Contains(got, "lock:alpha") {
				t.Errorf("confirm apply leaked lock: prefix:\n%s", got)
			}
		})
	})

	t.Run("blocks confirm while capabilities load and says so", func(t *testing.T) {
		runForLangsAndSizes(t, func(t *testing.T, lang string, w, h int) {
			_, a := setupCapUpdate(t)
			m := openSized(t, a, w, h)
			pressRun(m, "2")

			// Do not deliver the async capabilities load command yet.
			cmd := press(m, "a")
			if cmd == nil {
				t.Fatal("pressing a did not start loading capabilities")
			}
			loadingScreen := screen(m)
			assertWithinSize(t, loadingScreen, w, h)
			if !strings.Contains(loadingScreen, text.TUICapabilitiesLoading) {
				t.Errorf("confirm apply does not say capabilities are loading:\n%s", loadingScreen)
			}

			for _, k := range []string{"s", "y", "enter"} {
				pressRun(m, k)
				cand, err := a.CandidateFor("lock:alpha")
				if err != nil || cand.State != domain.CandidatePending {
					t.Fatalf("key %q applied update while caps were still loading: %+v, %v", k, cand, err)
				}
				if got := screen(m); !strings.Contains(got, text.TUICapabilitiesLoading) {
					t.Errorf("after %q while loading, screen stopped saying loading:\n%s", k, got)
				}
				if !strings.Contains(flat(m.StatusForTest()), "capacidad") && !strings.Contains(strings.ToLower(flat(m.StatusForTest())), "capabilit") {
					t.Errorf("after %q while loading, status did not explain why: %q", k, m.StatusForTest())
				}
			}

			// Now finish loading and verify confirmation works.
			runSyncCmd(m, cmd)
			pressRun(m, "s")
			if cands, err := a.Candidates(); err != nil || len(cands) != 0 {
				t.Fatalf("s did not apply update after caps loaded: %+v, %v", cands, err)
			}
		})
	})

	t.Run("a late answer after esc does not free a busy app", func(t *testing.T) {
		_, a := setupCapUpdate(t)
		m := openSized(t, a, 80, 24)
		pressRun(m, "2")
		late := press(m, "a")
		pressRun(m, "esc")
		check := press(m, "r") // looks for updates: the app is busy until it ends
		if late == nil || check == nil {
			t.Fatal("a and r must both start their work")
		}
		runSyncCmd(m, late)
		if cmd := press(m, "a"); cmd != nil {
			t.Error("the late answer freed the app while it looked for updates")
		}
	})

	t.Run("error reading capabilities says so and still allows confirm", func(t *testing.T) {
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
		pressRun(m, "a")

		got := flat(screen(m))
		if !strings.Contains(got, "No se pudo analizar") {
			t.Errorf("error state missing notice:\n%s", screen(m))
		}
		if strings.Contains(got, "Sin cambios detectados") {
			t.Errorf("error presented as no changes:\n%s", screen(m))
		}
		if strings.Contains(screen(m), "lock:alpha") {
			t.Errorf("error leaked lock:alpha:\n%s", screen(m))
		}
		pressRun(m, "s")
		if cands, err := aErr.Candidates(); err != nil || len(cands) != 0 {
			t.Fatalf("s did not confirm update after capability read error: %+v, %v", cands, err)
		}
	})
}

// Finding 2: Apply-all cannot be confirmed with s/y/enter while capabilities
// are still loading.
func TestD5bFinding2ApplyAllBlocksWhileLoading(t *testing.T) {
	runForLangsAndSizes(t, func(t *testing.T, lang string, w, h int) {
		_, a := setupCapApplyAll(t)
		m := openSized(t, a, w, h)
		pressRun(m, "2")

		cmd := press(m, "t")
		if cmd == nil {
			t.Fatal("t did not start loading capabilities")
		}
		for _, k := range []string{"s", "y", "enter"} {
			pressRun(m, k)
			cands, err := a.Candidates()
			if err != nil || len(cands) != 2 {
				t.Fatalf("key %q applied all while capabilities were loading: %+v, %v", k, cands, err)
			}
			if !strings.Contains(strings.ToLower(flat(m.StatusForTest())), "capacidad") && !strings.Contains(strings.ToLower(flat(m.StatusForTest())), "capabilit") {
				t.Errorf("after %q while loading, status did not explain why: %q", k, m.StatusForTest())
			}
		}

		// After loading finishes, confirming works.
		runSyncCmd(m, cmd)
		pressRun(m, "s")
		if cands, err := a.Candidates(); err != nil || len(cands) != 0 {
			t.Fatalf("s did not apply all after capabilities loaded: %+v, %v", cands, err)
		}
	})
}

// Finding 3: Lock batch review marks rows with risk or capabilities, and batch
// confirmation lists one line per skill with non-low risk or detected caps and
// one line counting the rest; scrolls cleanly with 25 skills.
func TestD5bFinding3LockBatchReviewAndConfirmCaps(t *testing.T) {
	runForLangsAndSizes(t, func(t *testing.T, lang string, w, h int) {
		mc := newMachine(t)
		dir := filepath.Join(t.TempDir(), "src")
		names := make([]string, 25)
		for i := range 25 {
			n := fmt.Sprintf("lk%02d", i)
			names[i] = n
			body := "---\nname: " + n + "\ndescription: " + n + "\n---\nPlain instructions.\n"
			if i == 0 || i == 24 {
				body = "---\nname: " + n + "\ndescription: " + n + "\n---\n```sh\ncurl https://example.com/x\n```\n"
			}
			writeTree(t, filepath.Join(dir, "skills", n), map[string]string{"SKILL.md": body})
		}
		mc.gh.AddRepo(lockRepo, "main")
		commit := mc.gh.Commit(t, lockRepo, "main", dir)
		o := &otherMachine{t: t, m: mc, names: names, entries: map[string]map[string]any{}}
		for _, n := range names {
			o.entries[n] = map[string]any{
				"source": lockRepo, "sourceType": "github", "skillPath": "skills/" + n + "/SKILL.md",
				"skillFolderHash": strings.Repeat("0", 40), "commit": commit,
			}
		}

		m := openLock(t, mc, o.write(3), w, h)
		pressRun(m, "enter")

		review := screen(m)
		fits(t, review, w, h)
		// Row lk00 has detected capabilities/risk, so its row must be marked.
		foundMark := false
		for _, line := range strings.Split(review, "\n") {
			if strings.Contains(line, "lk00") && (strings.Contains(line, "▲") || strings.Contains(line, "◆") || strings.Contains(strings.ToLower(line), "cap")) {
				foundMark = true
				break
			}
		}
		if !foundMark {
			t.Errorf("review row for lk00 does not mark its risk/capabilities:\n%s", review)
		}

		pressRun(m, "i")
		pressRun(m, "enter")
		confirm := screen(m)
		fits(t, confirm, w, h)

		flatConfirm := flat(confirm)
		if !strings.Contains(flatConfirm, "lk00:") {
			t.Errorf("batch confirmation missing line for lk00:\n%s", confirm)
		}
		rangeRe := regexp.MustCompile(`\d+–\d+ (de|of) \d+`)
		if !rangeRe.MatchString(confirm) {
			t.Errorf("batch confirmation with 25 skills missing scroll range counter:\n%s", confirm)
		}
		// Scroll down to reach lk24 at the bottom.
		for range 30 {
			pressRun(m, "down")
		}
		bottom := flat(screen(m))
		fits(t, screen(m), w, h)
		if !strings.Contains(bottom, "lk24:") {
			t.Errorf("scrolling batch confirmation did not reach lk24:\n%s", screen(m))
		}
		// Also verify low-risk / no-cap folding directly on the summary formatter.
		summary := strings.Join(text.LockBatchSummaryLines([]text.LockBatchCapEntry{
			{Key: "risky", Risk: text.RiskReview, Caps: []app.Capability{app.CapNetwork}},
			{Key: "quiet-a", Risk: text.RiskLow},
			{Key: "quiet-b", Risk: text.RiskLow},
		}), "\n")
		if lang == "es" {
			if !strings.Contains(summary, "Otras 2 skills") || !strings.Contains(summary, "sin capacidades") {
				t.Errorf("summary missing count line for quiet skills:\n%s", summary)
			}
		} else {
			if !strings.Contains(summary, "2 other skills") || !strings.Contains(summary, "no capabilities") {
				t.Errorf("summary missing count line for quiet skills:\n%s", summary)
			}
		}
	})
}

// Finding 5: Missing skill plan with warnings shows [a] instead of [s].
func TestD5bFinding5MissingPlanBoxShowsAKey(t *testing.T) {
	runForLangsAndSizes(t, func(t *testing.T, lang string, w, h int) {
		mw := newMissingWorld(t)
		mw.writeLock(mw.commit, strings.Repeat("0", 64))
		m := mw.open()
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		pressRun(m, "i")

		got := screen(m)
		assertWithinSize(t, got, w, h)
		if strings.Contains(got, "[s] Sí") || strings.Contains(got, "[y] Yes") {
			t.Errorf("missing warning plan box still advertises [s]/[y]:\n%s", got)
		}
		if !strings.Contains(got, "[a]") {
			t.Errorf("missing warning plan box does not advertise [a]:\n%s", got)
		}
	})
}

// Finding 6: Blocked candidate diff footer does not offer 'a' or 'o'.
func TestD5bFinding6BlockedDiffOmitsApplyAndSkip(t *testing.T) {
	runForLangsAndSizes(t, func(t *testing.T, lang string, w, h int) {
		m := openSized(t, setupGoldenFixture(t), w, h)
		pressRun(m, "2")
		// First candidate in setupGoldenFixture is blocked (myclone).
		pressRun(m, "enter")

		got := screen(m)
		assertWithinSize(t, got, w, h)
		lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
		footer := lines[len(lines)-1]
		if strings.Contains(footer, "a aplicar") || strings.Contains(footer, "a apply") ||
			strings.Contains(footer, "o omitir") || strings.Contains(footer, "o skip") {
			t.Errorf("blocked diff footer still offers apply/skip: %q\n%s", footer, got)
		}
	})
}

// Finding 7: Pending operation errors name ctrl+r / f5 instead of r.
func TestD5bFinding7PendingOperationNamesCtrlR(t *testing.T) {
	for _, lang := range []string{"es", "en"} {
		t.Run(lang, func(t *testing.T) {
			if lang == "en" {
				useEnglish(t)
			}
			for _, err := range []error{app.ErrForeignState, app.ErrOperationPending} {
				ref := &app.RefusalError{Kind: err}
				msg, ok := text.TUIRefusal(ref, app.Request{Action: app.ActionDisable})
				if !ok {
					t.Fatalf("no refusal text for %v", err)
				}
				if !strings.Contains(msg, "ctrl+r") || !strings.Contains(msg, "f5") {
					t.Errorf("refusal for %v does not name ctrl+r/f5: %q", err, msg)
				}
				if strings.Contains(msg, "con r ") || strings.Contains(msg, "with r ") {
					t.Errorf("refusal for %v still says 'with r': %q", err, msg)
				}
			}
			msg := tui.ExplainError(updates.ErrInterrupted)
			if !strings.Contains(msg, "ctrl+r") || !strings.Contains(msg, "f5") {
				t.Errorf("ExplainError(ErrInterrupted) does not name ctrl+r/f5: %q", msg)
			}
		})
	}
}

// Findings 8 and 9: Neither Updates with unchecked skills nor split screens
// with unreadBanner overflow the terminal height.
func TestD5bFindings8And9NoVerticalOverflow(t *testing.T) {
	t.Run("updates with unchecked skills fits terminal height", func(t *testing.T) {
		for _, sz := range [][2]int{{80, 24}, {80, 30}, {100, 24}} {
			t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
				f := setupUpdatesUnchecked(t, true)
				m := openSized(t, f.newApp(), sz[0], sz[1])
				pressRun(m, "2")
				got := ansi.Strip(m.View().Content)
				assertWithinSize(t, got, sz[0], sz[1])
			})
		}
	})

	t.Run("split screens with unread banner fit terminal height", func(t *testing.T) {
		f := newFixture(t)
		f.installLock([]string{"alpha", "beta"}, map[string]map[string]string{
			"alpha": {"SKILL.md": "---\nname: alpha\ndescription: A\n---\n"},
			"beta":  {"SKILL.md": "---\nname: beta\ndescription: B\n---\n"},
		})
		f.publish("alpha", map[string]string{"SKILL.md": "---\nname: alpha\ndescription: A2\n---\n"})
		// Unreadable git clones trigger unreadBanner in the header (Finding 9).
		f.home.WriteFile(".claude/skills/unreadable-1/.git/HEAD", "ref: refs/heads/main\n")
		f.home.WriteFile(".claude/skills/unreadable-1/SKILL.md", "---\nname: u1\n---\n")
		f.home.WriteFile(".claude/skills/unreadable-2/.git/HEAD", "ref: refs/heads/main\n")
		f.home.WriteFile(".claude/skills/unreadable-2/SKILL.md", "---\nname: u2\n---\n")
		f.home.WriteFile(".claude/skills/unreadable-3/.git/HEAD", "ref: refs/heads/main\n")
		f.home.WriteFile(".claude/skills/unreadable-3/SKILL.md", "---\nname: u3\n---\n")
		p := f.home.Paths()
		a := f.newAppWithDeps(func(d *app.Deps) {
			d.Dirs = unreadInjectScanner{base: d.Dirs, paths: []string{
				filepath.Join(p.Home(), ".claude/skills/unreadable-1"),
				filepath.Join(p.Home(), ".claude/skills/unreadable-2"),
				filepath.Join(p.Home(), ".claude/skills/unreadable-3"),
			}}
		})
		for _, sz := range [][2]int{{80, 24}, {100, 24}} {
			t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
				m := openSized(t, a, sz[0], sz[1])
				for _, tab := range []string{"1", "2", "4", "h"} {
					pressRun(m, tab)
					got := ansi.Strip(m.View().Content)
					if !strings.Contains(flat(got), text.UnreadNote) {
						t.Fatalf("expected unread banner on tab %s:\n%s", tab, got)
					}
					assertWithinSize(t, got, sz[0], sz[1])
				}
			})
		}
	})
}

type unreadInjectScanner struct {
	base  ports.SkillDirScanner
	paths []string
}

func (s unreadInjectScanner) Scan(dir string) ([]ports.DirEntry, error) {
	for _, p := range s.paths {
		if filepath.Clean(dir) == filepath.Clean(p) {
			return nil, os.ErrPermission
		}
	}
	return s.base.Scan(dir)
}

// Finding 10: No Spanish strings leak when the TUI is in English.
func TestD5bFinding10NoSpanishInEnglishScreens(t *testing.T) {
	useEnglish(t)
	banned := regexp.MustCompile(`(?i)\b(de|volver|proyecto|desplazar|aplicar|omitir|capacidades|bloqueada|ninguno|detalles|recupérala|recuperala)\b`)

	checkScreen := func(t *testing.T, name, got string) {
		t.Helper()
		lines := strings.Split(got, "\n")
		for i, line := range lines {
			if m := banned.FindString(line); m != "" {
				t.Errorf("%s line %d leaked Spanish word %q: %q", name, i+1, m, line)
			}
		}
	}

	// 1. Agent filter pagination (1–14 of 16, not 1–14 de 16).
	mc := newMachine(t)
	addRealisticSkills(mc)
	m := openSized(t, mc.newApp(), 80, 24)
	pressRun(m, "g")
	checkScreen(t, "AgentFilter80x24", screen(m))
	pressRun(m, "esc")

	// 2. Project skill row & detail footer ("project", "enter/esc back").
	projDir := t.TempDir()
	projSkill := filepath.Join(projDir, ".agents", "skills", "local-proj", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(projSkill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projSkill, []byte("---\nname: local-proj\ndescription: Local project skill\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mc.deps = func(d *app.Deps) {
		d.ProjectDir = projDir
		d.Project = fsadapter.NewProjectOps(mc.p.Guard())
	}
	pm := openSized(t, mc.newApp(), 80, 24)
	pressRun(pm, "w") // plain list view shows Origin/Short cleanly
	checkScreen(t, "ProjectSkillsList", screen(pm))
	selectSkill(t, pm, "local-proj")
	pressRun(pm, "enter")
	if !strings.Contains(screen(pm), "local-proj") {
		t.Fatalf("did not open project skill detail:\n%s", screen(pm))
	}
	checkScreen(t, "ProjectSkillDetail", screen(pm))

	// 3. Updates, diff, confirm apply, apply all, doctor, history, settings, help.
	_, ua := setupCapApplyAll(t)
	um := openSized(t, ua, 80, 24)
	pressRun(um, "2")
	checkScreen(t, "Updates", screen(um))
	pressRun(um, "enter")
	checkScreen(t, "Diff", screen(um))
	pressRun(um, "a")
	checkScreen(t, "ConfirmApply", screen(um))
	pressRun(um, "n")
	pressRun(um, "t")
	checkScreen(t, "ApplyAll", screen(um))
	pressRun(um, "n")
	pressRun(um, "4")
	checkScreen(t, "Health", screen(um))
	pressRun(um, "h")
	checkScreen(t, "History", screen(um))
	pressRun(um, "c")
	checkScreen(t, "Settings", screen(um))
	pressRun(um, "?")
	checkScreen(t, "Help", screen(um))
}

// Finding 11: Diff view, install review, plan detail and apply-all show X–Y de Z
// (or X–Y of Z in English) when content overflows.
func TestD5bFinding11ScrollRangeCounters(t *testing.T) {
	rangeRe := regexp.MustCompile(`\d+–\d+ (de|of) \d+`)

	runForLangsAndSizes(t, func(t *testing.T, lang string, w, h int) {
		// Long diff
		f := newFixture(t)
		v1 := map[string]string{"SKILL.md": "---\nname: mega\ndescription: v1\n---\n\n# v1\n"}
		var body strings.Builder
		body.WriteString("---\nname: mega\ndescription: v2\n---\n\n")
		for i := range 40 {
			fmt.Fprintf(&body, "line %02d\n", i)
		}
		f.publish("mega", v1)
		f.installLock([]string{"mega"}, map[string]map[string]string{"mega": v1})
		f.publish("mega", map[string]string{"SKILL.md": body.String()})
		a := f.newApp()
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}
		m := openSized(t, a, w, h)
		pressRun(m, "2")
		pressRun(m, "enter")
		if got := screen(m); !rangeRe.MatchString(got) {
			t.Errorf("diff view missing scroll range counter:\n%s", got)
		}

		// Long install review
		mc := newMachine(t)
		dir := filepath.Join(t.TempDir(), "src")
		var inst strings.Builder
		inst.WriteString("---\nname: big\ndescription: big\n---\n\n")
		for i := range 40 {
			fmt.Fprintf(&inst, "step %02d\n", i)
		}
		writeTree(t, filepath.Join(dir, "skills", "big"), map[string]string{"SKILL.md": inst.String()})
		mc.gh.AddRepo("acme/big", "main")
		mc.gh.Commit(t, "acme/big", "main", dir)
		im := openSized(t, mc.newApp(), w, h)
		pressRun(im, "3")
		pressRun(im, "enter")
		typeText(im, "acme/big")
		pressRun(im, "enter")
		if got := screen(im); !rangeRe.MatchString(got) {
			t.Errorf("install review missing scroll range counter:\n%s", got)
		}
		// Plan detail
		pressRun(im, "enter")
		pressRun(im, "enter")
		pressRun(im, "v")
		if got := screen(im); !rangeRe.MatchString(got) {
			t.Errorf("plan detail missing scroll range counter:\n%s", got)
		}
	})
}

// Finding 12: No raw err.Error() in document/compare errors, actionable error
// texts, and no lock: prefix in capability blocks.
func TestD5bFinding12CleanErrorsAndNoLockPrefix(t *testing.T) {
	t.Run("document read failure does not leak raw error", func(t *testing.T) {
		ff := newFixture(t)
		ff.installLock([]string{"alpha"}, map[string]map[string]string{
			"alpha": {"SKILL.md": "---\nname: alpha\n---\n# Alpha\n"},
		})
		p := ff.home.Paths()
		var failDoc atomic.Bool
		files := &fakes.FailingFileOps{
			Faults: fakes.Faults{
				Fail: func(c fakes.Call) error {
					if failDoc.Load() && c.Op == "ReadFile" && strings.HasSuffix(c.Args[0], "SKILL.md") {
						return fmt.Errorf("secret-raw-sentinel\x1b[31m")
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
			GitHub:     ff.gh,
			Git:        ff.git,
			Notifier:   ff.notifier,
			Background: ff.bg,
			Clock:      ff.clock,
		})
		if err != nil {
			t.Fatal(err)
		}
		m := openSized(t, a, 100, 30)
		selectSkill(t, m, "alpha")
		failDoc.Store(true)
		pressRun(m, "v")
		if got := screen(m); strings.Contains(got, "secret-raw-sentinel") {
			t.Errorf("document error leaked raw err.Error():\n%s", got)
		}
		if got := m.StatusForTest(); got != text.TUIMsgErrGeneric {
			t.Errorf("status = %q, want %q", got, text.TUIMsgErrGeneric)
		}
	})

	t.Run("capability blocks hide lock: prefix in diff and apply-all", func(t *testing.T) {
		_, a := setupCapApplyAll(t)
		m := openSized(t, a, 80, 24)
		pressRun(m, "2")
		pressRun(m, "t")
		if got := screen(m); strings.Contains(got, "lock:alpha") || strings.Contains(got, "lock:beta") {
			t.Errorf("apply-all leaked lock: prefix:\n%s", got)
		}
		pressRun(m, "n")
		pressRun(m, "enter")
		for _, line := range strings.Split(screen(m), "\n") {
			if strings.Contains(line, "Qué cambia") && strings.Contains(line, "lock:") {
				t.Errorf("diff capability header leaked lock: prefix: %q", line)
			}
		}
	})

	t.Run("error messages include next step", func(t *testing.T) {
		for _, lang := range []string{"es", "en"} {
			t.Run(lang, func(t *testing.T) {
				if lang == "en" {
					useEnglish(t)
				}
				for _, msg := range []string{
					text.TUIMsgErrInstalledChanged,
					text.TUIMsgErrStagedChanged,
					text.TUIMsgErrCandidateReplaced,
					text.TUIMsgErrRejected,
					text.TUIMsgErrGeneric,
				} {
					hasAction := strings.Contains(msg, "r ") || strings.Contains(msg, "CLI") || strings.Contains(strings.ToLower(msg), "revisar") || strings.Contains(strings.ToLower(msg), "check again") || strings.Contains(strings.ToLower(msg), "try again") || strings.Contains(strings.ToLower(msg), "vuelve")
					if !hasAction {
						t.Errorf("error message lacks next step: %q", msg)
					}
				}
			})
		}
	})
}
