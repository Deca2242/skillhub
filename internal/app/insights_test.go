package app_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// label stands for text.ThemeLabel: the app has no labels of its own.
func label(id string) string {
	return map[string]string{
		"design": "Diseño e interfaz", "architecture": "Arquitectura", "security": "Seguridad",
		"testing": "Pruebas", "other": "Otra",
	}[id]
}

// InsightOf gives the themes, technologies and purpose line of the rules, with
// the source that says so.
func TestInsightOfClassifiesAndSummarizesWithTheRules(t *testing.T) {
	f := newFixture(t)
	s := domain.Skill{
		ID: "lock:go-testing", Name: "go-testing",
		Description: "Trigger: Go tests, go test coverage, Bubbletea teatest, golden files. Apply focused Go testing patterns.",
		Headings:    []string{"Go testing"},
	}
	got := f.app.InsightOf(s)
	want := insight.Classify(s.Name, s.Description, s.Headings)
	if !slices.Equal(got.Themes, want.Themes) || !slices.Equal(got.Technologies, want.Technologies) {
		t.Errorf("InsightOf = %v / %v, want the rules' %v / %v", got.Themes, got.Technologies, want.Themes, want.Technologies)
	}
	if got.Summary != "Go tests, go test coverage, Bubbletea teatest, golden files." {
		t.Errorf("Summary = %q", got.Summary)
	}
	if got.Source != app.InsightSourceRules {
		t.Errorf("Source = %q, want %q", got.Source, app.InsightSourceRules)
	}
}

// A skill with no description takes its purpose from the first paragraph of
// its SKILL.md, read once; one with a description never reads the file.
func TestInsightOfFallsBackToTheBodyOnlyWithoutADescription(t *testing.T) {
	f := newFixture(t)
	dir := f.home.WriteFile(".agents/skills/quiet/SKILL.md", "---\nname: quiet\n---\n\n# Quiet\n\nKeeps the logs short and readable.\n")
	s := domain.Skill{
		ID: "dir:.agents/skills/quiet", Name: "quiet",
		Locations: []domain.Location{{AgentID: domain.StoreAgentID, Path: dir[:len(dir)-len("/SKILL.md")], Kind: domain.LocationReal}},
	}
	if got := f.app.InsightOf(s).Summary; got != "Keeps the logs short and readable." {
		t.Errorf("Summary = %q, want the first paragraph of the body", got)
	}

	s.Locations = nil
	if got := f.app.InsightOf(s).Summary; got != insight.NoDescription {
		t.Errorf("a skill with nothing to read: Summary = %q, want %q", got, insight.NoDescription)
	}

	// With a description the body is not consulted: the folder is not even there.
	s.Description = "Does one thing."
	if got := f.app.InsightOf(s).Summary; got != "Does one thing." {
		t.Errorf("Summary = %q, want the description", got)
	}
}

// LoadDashboard carries the insight of every skill it reports, the ignored ones
// included, keyed by the skill's id.
func TestLoadDashboardCarriesTheInsightOfEverySkill(t *testing.T) {
	f := newFixture(t)
	f.home.WriteFile(".agents/skills/sec-audit/SKILL.md", "---\nname: sec-audit\ndescription: Audit security vulnerabilities and secrets.\n---\n")
	f.home.WriteFile(".agents/skills/hidden/SKILL.md", "---\nname: hidden\ndescription: Hidden helper.\n---\n")
	if _, err := f.app.SetSetting(app.KeyIgnore, "hidden", false); err != nil {
		t.Fatal(err)
	}
	snap, err := f.app.LoadDashboard(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range snap.Skills {
		if _, ok := snap.Insights[s.ID]; !ok {
			t.Errorf("no insight for %s", s.ID)
		}
	}
	for _, s := range snap.Ignored {
		if _, ok := snap.Insights[s.Skill.ID]; !ok {
			t.Errorf("no insight for the ignored %s", s.Skill.ID)
		}
	}
	var found bool
	for _, s := range snap.Skills {
		if s.Name == "sec-audit" {
			found = true
			if got := snap.Insights[s.ID].Themes; !slices.Contains(got, "security") {
				t.Errorf("sec-audit themes = %v, want security", got)
			}
		}
	}
	if !found {
		t.Fatal("the fixture skill sec-audit is not in the inventory")
	}
}

func TestInsightOfNameClassifiesByTheNameAlone(t *testing.T) {
	got := app.InsightOfName("security-audit")
	if !slices.Contains(got.Themes, "security") || got.Summary != "" || got.Source != app.InsightSourceRules {
		t.Errorf("InsightOfName = %+v", got)
	}
	if got := app.InsightOfName("zzz"); !slices.Equal(got.Themes, []string{insight.ThemeOther}) {
		t.Errorf("a name that matches nothing: themes = %v, want [other]", got.Themes)
	}
}

func keysOf(g app.ThemeGroup) string { return strings.Join(g.Keys, ",") }

// The themes with more skills come first; a tie goes by label; Otra is always
// last; inside a theme the skills go by name; a skill with two themes is in both.
func TestGroupByThemeOrdersAsTheDesignSays(t *testing.T) {
	items := []app.ThemeItem{
		{Key: "k-zeta", Name: "zeta", Themes: []string{"security"}},
		{Key: "k-alpha", Name: "alpha", Themes: []string{"security", "testing"}},
		{Key: "k-other1", Name: "o1", Themes: []string{"other"}},
		{Key: "k-other2", Name: "o2", Themes: []string{"other"}},
		{Key: "k-other3", Name: "o3", Themes: []string{"other"}},
		{Key: "k-mid", Name: "mid", Themes: []string{"design"}},
		{Key: "k-arch", Name: "arch", Themes: []string{"architecture"}},
		{Key: "k-empty", Name: "empty"},
	}
	got := app.GroupByTheme(items, label)
	type g struct{ theme, keys string }
	var have []g
	for _, x := range got {
		have = append(have, g{x.Theme, keysOf(x)})
	}
	want := []g{
		{"security", "k-alpha,k-zeta"}, // 2 skills
		{"architecture", "k-arch"},     // 1 skill each: by label Arquitectura < Diseño < Pruebas
		{"design", "k-mid"},
		{"testing", "k-alpha"},
		{"other", "k-empty,k-other1,k-other2,k-other3"}, // 4 skills, still last; no theme is other
	}
	if !slices.Equal(have, want) {
		t.Errorf("GroupByTheme =\n %v\nwant\n %v", have, want)
	}
}

func TestGroupByThemeOfNothingIsNothing(t *testing.T) {
	if got := app.GroupByTheme(nil, label); len(got) != 0 {
		t.Errorf("GroupByTheme(nil) = %v", got)
	}
}
