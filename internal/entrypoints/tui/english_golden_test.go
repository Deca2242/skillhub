package tui_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// useEnglish switches the catalog to English for one test and restores
// Spanish after it. The catalog is package-global state, so the tests that
// call it never run in parallel (no test of this package does).
func useEnglish(t *testing.T) {
	t.Helper()
	text.UseLanguage("en")
	t.Cleanup(func() { text.UseLanguage("es") })
}

// The main screens of the TUI in English, at 80 and 100 columns, pinned by
// golden files under testdata/TestGoldenEnglish (rewrite them with go test
// -update). The Spanish ones keep their own goldens: nothing here changes them.
func TestGoldenEnglish(t *testing.T) {
	useEnglish(t)
	for _, width := range []int{80, 100} {
		goldenEnglishSkills(t, width)
		goldenEnglishUpdates(t, width)
		goldenEnglishInstall(t, width)
		goldenEnglishManage(t, width)
	}
	goldenEnglishHelp24(t)
}

func goldenEnglishSkills(t *testing.T, width int) {
	mc := newMachine(t)
	addRealisticSkills(mc)
	a := mc.newApp()
	t.Run(fmt.Sprintf("SkillsGrouped%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 30)
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
	t.Run(fmt.Sprintf("SkillsList%d", width), func(t *testing.T) {
		m := openListSized(t, a, width, 30)
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
	t.Run(fmt.Sprintf("DetailThemed%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 30)
		selectSkill(t, m, "go-testing")
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
	t.Run(fmt.Sprintf("DetailList%d", width), func(t *testing.T) {
		m := openListSized(t, a, width, 30)
		selectSkill(t, m, "go-testing")
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
	t.Run(fmt.Sprintf("EditThemes%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 30)
		selectSkill(t, m, "go-testing")
		pressRun(m, "t")
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
	t.Run(fmt.Sprintf("Health%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 30)
		pressRun(m, "4")
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
}

func goldenEnglishUpdates(t *testing.T, width int) {
	t.Run(fmt.Sprintf("Updates%d", width), func(t *testing.T) {
		u := openSized(t, setupGoldenFixture(t), width, 30)
		pressRun(u, "2")
		pressRun(u, "down")
		teatest.RequireEqualOutput(t, []byte(screen(u)))
	})
	t.Run(fmt.Sprintf("ApplyAll%d", width), func(t *testing.T) {
		u := openSized(t, setupGoldenFixture(t), width, 30)
		pressRun(u, "2")
		pressRun(u, "t")
		teatest.RequireEqualOutput(t, []byte(screen(u)))
	})
	t.Run(fmt.Sprintf("UpdatesNeverChecked%d", width), func(t *testing.T) {
		mc := newMachine(t)
		m := openSized(t, mc.newApp(), width, 30)
		pressRun(m, "2")
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
}

func goldenEnglishInstall(t *testing.T, width int) {
	t.Run(fmt.Sprintf("InstallPopular%d", width), func(t *testing.T) {
		mc := newMachine(t)
		cat := fakes.NewCatalog()
		cat.Set("design", catalogSkill("acme/tools", "agent-browser", "agent-browser", 12345), catalogSkill("example.com", "ui-taste", "ui-taste", 4389), catalogSkill("owner/agent-browser", "agent-browser", "agent-browser", 500), catalogSkill("unknown", "unsupported", "unsupported", 50))
		m := openSized(t, catalogApp(t, mc, cat), width, 30)
		pressRun(m, "3")
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
	t.Run(fmt.Sprintf("InstallTheme%d", width), func(t *testing.T) {
		mc := newMachine(t)
		mc.publishTool()
		cat := fakes.NewCatalog()
		word := app.PopularQueries("design")[0]
		cat.Set(word, catalogSkill("acme/tools", "tidy", "tidy", 500), catalogSkill("owner/agent-browser", "agent-browser", "agent-browser", 400))
		m := openSized(t, catalogApp(t, mc, cat), width, 30)
		pressRun(m, "3")
		pressRun(m, "t")
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
	t.Run(fmt.Sprintf("InstallReview%d", width), func(t *testing.T) {
		mc := newMachine(t)
		mc.publishTool()
		cat := fakes.NewCatalog()
		cat.Set(app.PopularQueries("design")[0], catalogSkill("acme/tools", "tidy", "tidy", 500))
		m := openSized(t, catalogApp(t, mc, cat), width, 30)
		pressRun(m, "3")
		pressRun(m, "t")
		pressRun(m, "enter")
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
	t.Run(fmt.Sprintf("ErrorNotice%d", width), func(t *testing.T) {
		mc := newMachine(t)
		cat := fakes.NewCatalog()
		cat.Fail("design", errors.New("catalog unreachable"))
		m := openSized(t, catalogApp(t, mc, cat), width, 30)
		pressRun(m, "3")
		if got := screen(m); !strings.Contains(got, "catalog unreachable") {
			t.Fatalf("the screen does not show the error:\n%s", got)
		}
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
}

func goldenEnglishManage(t *testing.T, width int) {
	mc := newMachine(t)
	a := mc.newApp()
	mc.approve(a, app.Request{Action: app.ActionDisable, Key: "agent-browser"})
	t.Run(fmt.Sprintf("PlanConfirmation%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 30)
		selectSkill(t, m, "archify")
		pressRun(m, "D")
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
	for _, sc := range []struct {
		name string
		keys []string
	}{
		{"History", []string{"h"}},
		{"Settings", []string{"c"}},
		{"DoctorRepairs", []string{"4", "enter"}},
	} {
		t.Run(fmt.Sprintf("%s%d", sc.name, width), func(t *testing.T) {
			m := openSized(t, a, width, 30)
			for _, k := range sc.keys {
				pressRun(m, k)
			}
			teatest.RequireEqualOutput(t, stable(mc, screen(m)))
		})
	}
	t.Run(fmt.Sprintf("Help%d", width), func(t *testing.T) {
		m := openSized(t, a, width, 40)
		pressRun(m, "?")
		teatest.RequireEqualOutput(t, stable(mc, screen(m)))
	})
	t.Run(fmt.Sprintf("Recover%d", width), func(t *testing.T) {
		r := newMachine(t)
		ra := r.newApp()
		r.pendingV2()
		teatest.RequireEqualOutput(t, r.normalize(screen(openSized(t, ra, width, 30))))
	})
}

// The help of the TUI must fit a 80x24 terminal without scrolling, in English
// as in Spanish.
func goldenEnglishHelp24(t *testing.T) {
	t.Run("Help80x24", func(t *testing.T) {
		mc := newMachine(t)
		m := openSized(t, mc.newApp(), 80, 24)
		pressRun(m, "?")
		got := screen(m)
		if n := len(strings.Split(strings.TrimRight(got, "\n"), "\n")); n > 24 {
			t.Errorf("the help takes %d lines, want at most 24:\n%s", n, got)
		}
		teatest.RequireEqualOutput(t, stable(mc, got))
	})
}
