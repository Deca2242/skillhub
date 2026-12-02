package tui_test

import (
	"os"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func TestCatalogThemeSelectorShowsTheTopOfTheTheme(t *testing.T) {
	mc := newMachine(t)
	media := app.PopularQueries("media")
	cat := fakes.NewCatalog()
	cat.Set(media[0], catalogSkill("acme/tools", "small", "small", 10), catalogSkill("acme/tools", "shared", "shared", 50))
	cat.Set(media[1], catalogSkill("acme/tools", "shared", "shared", 70), catalogSkill("big/repo", "big", "big", 9000))
	m := openSized(t, catalogApp(t, mc, cat), 100, 30)
	pressRun(m, "3")
	wantCatalogView(t, m, "Populares en skills.sh", "[t] Tema")
	n := len(cat.Calls())

	// Themes come in the order of 5.1: media is the tenth with a Top.
	for _, id := range app.PopularThemes() {
		pressRun(m, "t")
		if id == "media" {
			break
		}
	}
	wantCatalogView(t, m, "Top de Multimedia en skills.sh (3)")
	got := screen(m)
	if i, j := strings.Index(got, "big"), strings.Index(got, "shared"); i < 0 || j < 0 || i > j {
		t.Errorf("results are not ordered by installs, most first:\n%s", got)
	}
	if strings.Count(got, "shared") != 1 {
		t.Errorf("a duplicate result is listed:\n%s", got)
	}
	// The entry already asked and cached every word: choosing a theme reads the cache.
	if got := len(cat.Calls()); got != n {
		t.Errorf("choosing a theme made %d new catalog calls", got-n)
	}
}

func TestCatalogThemeSelectorNeverOffersOtherAndWrapsToPopular(t *testing.T) {
	mc := newMachine(t)
	cat := fakes.NewCatalog()
	m := openSized(t, catalogApp(t, mc, cat), 100, 30)
	pressRun(m, "3")
	for range app.PopularThemes() {
		pressRun(m, "t")
		if strings.Contains(screen(m), "Top de Otra") {
			t.Fatalf("the selector offered Otra:\n%s", screen(m))
		}
	}
	pressRun(m, "t")
	wantCatalogView(t, m, "Populares en skills.sh")
	for _, q := range cat.Queries() {
		if q == insight.ThemeOther {
			t.Error("the theme other was searched")
		}
	}
}

func TestCatalogThemeKeepsTheMarksAndEnterOpensTheReview(t *testing.T) {
	mc := newMachine(t)
	mc.publishTool()
	cat := fakes.NewCatalog()
	word := app.PopularQueries("design")[0]
	cat.Set(word, catalogSkill("acme/tools", "tidy", "tidy", 500), catalogSkill("owner/agent-browser", "agent-browser", "agent-browser", 400))
	m := openSized(t, catalogApp(t, mc, cat), 160, 44)
	pressRun(m, "3")
	pressRun(m, "t")
	wantCatalogView(t, m, "Top de Diseño e interfaz en skills.sh (2)", "instalada")
	if mc.exists(".agents/skills/tidy/SKILL.md") {
		t.Fatal("the theme view installed something")
	}
	pressRun(m, "enter")
	wantCatalogView(t, m, "Revisión de tidy", "SKILL.md")
	pressRun(m, "esc")
	wantCatalogView(t, m, "Top de Diseño e interfaz en skills.sh (2)")
}

func TestCatalogThemeShowsResultsWhenTheCacheCannotBeSaved(t *testing.T) {
	mc := newMachine(t)
	cat := fakes.NewCatalog()
	cat.Set(app.PopularQueries("design")[0], catalogSkill("acme/tools", "tidy", "tidy", 500))
	m := openSized(t, catalogApp(t, mc, cat), 100, 30)
	if err := os.MkdirAll(mc.p.CatalogCacheFile(), 0o755); err != nil {
		t.Fatal(err)
	}
	pressRun(m, "3")
	pressRun(m, "t")
	wantCatalogView(t, m, "Top de Diseño e interfaz en skills.sh (1)", "tidy")
}

func TestCatalogSearchStillReturnsToTheThemeTop(t *testing.T) {
	mc := newMachine(t)
	cat := fakes.NewCatalog()
	cat.Set(app.PopularQueries("design")[0], catalogSkill("acme/tools", "tidy", "tidy", 500))
	cat.Set("úi", catalogSkill("example.com", "ui-taste", "Taste", 12))
	m := openSized(t, catalogApp(t, mc, cat), 100, 30)
	pressRun(m, "3")
	pressRun(m, "t")
	catalogSearch(t, m, "úi")
	pressRun(m, "enter")
	wantCatalogView(t, m, "Búsqueda «úi» en skills.sh (1)", "Taste")
	pressRun(m, "esc")
	wantCatalogView(t, m, "Top de Diseño e interfaz en skills.sh (1)", "tidy")
}
