package app_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unicode/utf8"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// dirFiles lists the files under dir by relative path, with their bytes.
func dirFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			t.Fatal(rerr)
		}
		rel, _ := filepath.Rel(dir, p)
		out[rel] = string(b)
		return nil
	})
	return out
}

func TestThemeSearchWordsCoverEveryThemeButOther(t *testing.T) {
	for _, th := range insight.Themes() {
		words := app.PopularQueries(th.ID)
		if th.ID == insight.ThemeOther {
			if len(words) != 0 {
				t.Errorf("%s has search words %q, want none", th.ID, words)
			}
			continue
		}
		if len(words) == 0 {
			t.Errorf("theme %s has no search words", th.ID)
		}
		for _, w := range words {
			if utf8.RuneCountInString(w) < 2 {
				t.Errorf("theme %s word %q is shorter than two characters", th.ID, w)
			}
		}
	}
	// No theme means every theme, in the order of design 5.1, with no repeats.
	var want []string
	for _, th := range insight.Themes() {
		for _, w := range app.PopularQueries(th.ID) {
			if !slices.Contains(want, w) {
				want = append(want, w)
			}
		}
	}
	if got := app.PopularQueries(""); !slices.Equal(got, want) || len(got) == 0 {
		t.Errorf("PopularQueries(\"\") = %q, want %q", got, want)
	}
}

func TestPopularThemesAreTheThemeListWithoutOther(t *testing.T) {
	var want []string
	for _, th := range insight.Themes() {
		if th.ID != insight.ThemeOther {
			want = append(want, th.ID)
		}
	}
	if got := app.PopularThemes(); !slices.Equal(got, want) {
		t.Errorf("PopularThemes = %q, want %q", got, want)
	}
}

func TestPopularCatalogThemeSearchesOnlyItsWordsMergedAndSorted(t *testing.T) {
	f := newFixture(t)
	words := app.PopularQueries("media")
	if len(words) < 2 {
		t.Fatalf("media words = %q, want at least two to merge", words)
	}
	catalog := fakes.NewCatalog()
	catalog.Set(words[0], skill("acme/skills", "alpha", 10), skill("acme/skills", "shared", 50))
	catalog.Set(words[1], skill("acme/skills", "shared", 70), skill("other/repo", "big", 900), skill("z/z", "tie", 10))
	catalog.Set("design", skill("never/asked", "design-kit", 5000))

	res, err := f.withCatalog(catalog).PopularCatalog(t.Context(), "media", app.CatalogOptions{})
	if err != nil {
		t.Fatalf("PopularCatalog(media) = %v", err)
	}
	if q := catalog.Queries(); !slices.Equal(q, words) {
		t.Errorf("queries = %q, want %q", q, words)
	}
	// No duplicates by id (the larger count wins), most installs first, ties by id.
	want := []string{"other/repo/big", "acme/skills/shared", "acme/skills/alpha", "z/z/tie"}
	if got := ids(res.Entries); !slices.Equal(got, want) {
		t.Errorf("entries = %q, want %q", got, want)
	}
	if res.Entries[1].Installs != 70 {
		t.Errorf("shared installs = %d, want 70", res.Entries[1].Installs)
	}
}

func TestPopularCatalogOtherHasNoTop(t *testing.T) {
	f := newFixture(t)
	catalog := fakes.NewCatalog()
	_, err := f.withCatalog(catalog).PopularCatalog(t.Context(), insight.ThemeOther, app.CatalogOptions{})
	if !errors.Is(err, app.ErrCatalogNoTop) {
		t.Errorf("PopularCatalog(other) = %v, want ErrCatalogNoTop", err)
	}
	_, err = f.withCatalog(catalog).PopularCatalog(t.Context(), "nope", app.CatalogOptions{})
	if !errors.Is(err, app.ErrCatalogNoTop) {
		t.Errorf("PopularCatalog(nope) = %v, want ErrCatalogNoTop", err)
	}
	if n := len(catalog.Calls()); n != 0 {
		t.Errorf("a theme with no Top contacted the catalog %d times", n)
	}
}

func TestPopularCatalogThemeKeepsTheInstalledAndDuplicateMarks(t *testing.T) {
	f := newFixture(t)
	f.installLock(map[string]map[string]string{"alpha": v1})
	f.home.WriteFile(".agents/skills/beta/SKILL.md", "---\nname: beta\ndescription: b\n---\n")
	word := app.PopularQueries("design")[0]
	catalog := fakes.NewCatalog()
	catalog.Set(word, skill("acme/skills", "alpha", 900), skill("acme/skills", "beta", 800), skill("new/repo", "gamma", 700))

	res, err := f.withCatalog(catalog).PopularCatalog(t.Context(), "design", app.CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Entries) != 3 {
		t.Fatalf("entries = %+v", res.Entries)
	}
	a, b, g := res.Entries[0], res.Entries[1], res.Entries[2]
	if !a.Installed || a.InstalledSource != "acme/skills" || a.PossibleDuplicate {
		t.Errorf("alpha = %+v, want installed", a)
	}
	if b.Installed || !b.PossibleDuplicate || b.DuplicateOf != "beta" || !b.Installable {
		t.Errorf("beta = %+v, want a possible duplicate", b)
	}
	if g.Installed || g.PossibleDuplicate || !g.Installable || g.InstallSource != "new/repo@gamma" {
		t.Errorf("gamma = %+v, want a plain installable result", g)
	}
}

func TestPopularCatalogThemeWithAnEmptyCacheOnlyWritesTheCatalogCache(t *testing.T) {
	f := newFixture(t)
	f.installLock(map[string]map[string]string{"alpha": v1})
	f.home.WriteFile(".agents/skills/beta/SKILL.md", "---\nname: beta\ndescription: b\n---\n")
	words := app.PopularQueries("testing")
	catalog := fakes.NewCatalog()
	catalog.Set(words[0], skill("acme/skills", "alpha", 10))
	p := f.home.Paths()
	if _, err := os.Stat(p.CatalogCacheFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cache exists before: %v", err)
	}
	homeBefore := f.homeTree()
	stateBefore := dirFiles(t, p.StateDir())
	lockBefore := dirFiles(t, filepath.Join(f.home.Root(), ".agents"))

	res, err := f.withCatalog(catalog).PopularCatalog(t.Context(), "testing", app.CatalogOptions{})
	if err != nil || res.CacheErr != nil {
		t.Fatalf("PopularCatalog = %v, CacheErr = %v", err, res.CacheErr)
	}
	if !maps.Equal(homeBefore, f.homeTree()) {
		t.Error("the query changed files outside skillhub's own directories")
	}
	if !maps.Equal(lockBefore, dirFiles(t, filepath.Join(f.home.Root(), ".agents"))) {
		t.Error("the query changed the skills folder or the lock")
	}
	if !maps.Equal(stateBefore, dirFiles(t, p.StateDir())) {
		t.Error("the query changed the state directory")
	}
	cache := dirFiles(t, p.CacheDir())
	if len(cache) != 1 || cache["catalog.json"] == "" {
		t.Errorf("cache directory = %v, want only catalog.json", slices.Sorted(maps.Keys(cache)))
	}
}

func TestPopularCatalogThemeShowsResultsWhenTheCacheCannotBeSaved(t *testing.T) {
	f := newFixture(t)
	word := app.PopularQueries("security")[0]
	catalog := fakes.NewCatalog()
	catalog.Set(word, skill("acme/skills", "audit", 10))
	// A directory where catalog.json goes makes the atomic write fail.
	if err := os.MkdirAll(f.home.Paths().CatalogCacheFile(), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := f.withCatalog(catalog).PopularCatalog(t.Context(), "security", app.CatalogOptions{})
	if err != nil {
		t.Fatalf("PopularCatalog = %v, want the results anyway", err)
	}
	if res.CacheErr == nil || len(res.Entries) != 1 {
		t.Errorf("CacheErr = %v, entries = %+v; want an error and the entry", res.CacheErr, res.Entries)
	}
}

func TestSearchCatalogStillCachesAndAsksTheSameWayAfterThemes(t *testing.T) {
	f := newFixture(t)
	catalog := fakes.NewCatalog()
	catalog.Set("react hooks", ports.CatalogSkill{ID: "a/b/c", Source: "a/b", SkillID: "c", Name: "c", Installs: 3})
	a := f.withCatalog(catalog)
	for range 2 {
		if _, err := a.SearchCatalog(t.Context(), "react hooks", 10, app.CatalogOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if calls := catalog.Calls(); !slices.Equal(calls, []fakes.CatalogCall{{Query: "react hooks", Limit: 10}}) {
		t.Errorf("calls = %v, want one cached search", calls)
	}
}
