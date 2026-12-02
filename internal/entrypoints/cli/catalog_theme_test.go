package cli_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func TestSkillsPopularThemeAsksOnlyItsWords(t *testing.T) {
	f := newFixture(t)
	words := app.PopularQueries("media")
	catalog := fakes.NewCatalog()
	catalog.Set(words[0], catalogSkill("acme/skills", "alpha", 10), catalogSkill("acme/skills", "shared", 50))
	catalog.Set(words[1], catalogSkill("acme/skills", "shared", 70), catalogSkill("other/repo", "big", 900))
	catalog.Set("design", catalogSkill("never/asked", "kit", 5000))

	r := f.runCatalog(catalog, "skills", "popular", "--theme", "media", "--json")
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("popular --theme media = exit %d, stderr %q", r.code, r.stderr)
	}
	if q := catalog.Queries(); !slices.Equal(q, words) {
		t.Errorf("queries = %q, want %q", q, words)
	}
	var got []app.CatalogEntry
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range got {
		ids = append(ids, e.ID)
	}
	if want := []string{"other/repo/big", "acme/skills/shared", "acme/skills/alpha"}; !slices.Equal(ids, want) {
		t.Errorf("ids = %q, want %q", ids, want)
	}
}

func TestSkillsPopularThemeWithNoTopFailsBeforeAskingAnything(t *testing.T) {
	f := newFixture(t)
	for _, theme := range []string{"other", "nope"} {
		catalog := fakes.NewCatalog()
		r := f.runCatalog(catalog, "skills", "popular", "--theme", theme)
		if r.code == 0 || r.stdout != "" {
			t.Errorf("--theme %s = exit %d, stdout %q; want an error", theme, r.code, r.stdout)
		}
		if !strings.Contains(r.stderr, "no tiene populares") || !strings.Contains(r.stderr, "media (Multimedia)") {
			t.Errorf("--theme %s stderr = %q, want the reason and the themes that have a Top", theme, r.stderr)
		}
		if n := len(catalog.Calls()); n != 0 {
			t.Errorf("--theme %s contacted the catalog %d times", theme, n)
		}
	}
}

func TestSkillsPopularHelpListsTheThemes(t *testing.T) {
	f := newFixture(t)
	r := f.runCatalog(fakes.NewCatalog(), "skills", "popular", "--help")
	for _, want := range []string{"--theme", "design (Diseño e interfaz)", "media (Multimedia)", "«Otra» no tiene populares"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("popular --help lacks %q:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "other (") {
		t.Errorf("popular --help offers the theme without a Top:\n%s", r.stdout)
	}
}
