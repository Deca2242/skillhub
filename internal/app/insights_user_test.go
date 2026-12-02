package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// The user's correction of the themes of a skill (docs/design-v3.md 5.5, 5.7,
// R2): it is kept in insights.json, wins over the rules and is never lost.

const secDesc = "Audit security vulnerabilities, secrets and authentication flaws."

func secSkillFiles(desc string) map[string]string {
	return map[string]string{"SKILL.md": "---\nname: sec-audit\ndescription: " + desc + "\n---\n\n# sec-audit\n"}
}

// insightFixture installs one skill, sec-audit, whose rules theme is security.
func insightFixture(t *testing.T) (*fixture, domain.Skill) {
	t.Helper()
	f := newFixture(t)
	f.installLock(map[string]map[string]string{"sec-audit": secSkillFiles(secDesc)})
	return f, skillNamed(t, f, "sec-audit")
}

func skillNamed(t *testing.T, f *fixture, name string) domain.Skill {
	t.Helper()
	inv, err := f.app.Inventory(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range inv.Skills {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("skill %q not in the inventory", name)
	return domain.Skill{}
}

func rulesThemes(s domain.Skill) []string {
	return insight.Classify(s.Name, s.Description, s.Headings).Themes
}

// A correction is read back as the skill's themes, with the user as source, and
// it is what the file holds: the round trip through the app.
func TestSetThemesIsReadBackAsTheUsersAndKept(t *testing.T) {
	f, s := insightFixture(t)
	if !slices.Contains(rulesThemes(s), "security") {
		t.Fatalf("the fixture's rules themes are %v, want security", rulesThemes(s))
	}
	if err := f.app.SetThemes(bg, s, []string{"testing", "design", "testing"}); err != nil {
		t.Fatalf("SetThemes: %v", err)
	}
	got := f.app.InsightOf(s)
	if !reflect.DeepEqual(got.Themes, []string{"testing", "design"}) || got.Source != app.InsightSourceUser || got.Stale {
		t.Errorf("InsightOf = %v / %q / stale %v, want [testing design] / user / not stale", got.Themes, got.Source, got.Stale)
	}
	file, err := f.state.LoadInsights()
	if err != nil {
		t.Fatal(err)
	}
	e := file.Items[s.ID]
	if e.ThemesSource != "user" || !reflect.DeepEqual(e.Themes, []string{"testing", "design"}) || e.ContentTreeSHA == "" || e.UpdatedAt == "" {
		t.Errorf("entry = %+v", e)
	}
	// The technologies and the purpose line still come from the rules.
	if got.Summary != insight.Purpose(s.Description, "") || got.SummarySource != app.InsightSourceRules {
		t.Errorf("Summary = %q, want the rules' line", got.Summary)
	}
}

// The correction wins after the skill's content changes, shown as possibly out
// of date, and the entry is kept.
func TestCorrectionSurvivesAContentChangeAsStale(t *testing.T) {
	f, s := insightFixture(t)
	if err := f.app.SetThemes(bg, s, []string{"design"}); err != nil {
		t.Fatal(err)
	}
	f.home.WriteFile(".agents/skills/sec-audit/SKILL.md", "---\nname: sec-audit\ndescription: Something else about security audits and secrets.\n---\n\n# sec-audit\n\nMore.\n")
	changed := skillNamed(t, f, "sec-audit")
	if changed.Locations[0].ContentTreeSHA == s.Locations[0].ContentTreeSHA {
		t.Fatal("the fixture did not change the content")
	}
	got := f.app.InsightOf(changed)
	if !reflect.DeepEqual(got.Themes, []string{"design"}) || got.Source != app.InsightSourceUser {
		t.Errorf("after the change: %v / %q, want the correction", got.Themes, got.Source)
	}
	if !got.Stale {
		t.Error("Stale = false after the content changed, want true («puede estar desactualizado»)")
	}
	if file, _ := f.state.LoadInsights(); len(file.Items[s.ID].Themes) == 0 {
		t.Error("the entry was removed by itself")
	}
	// Saving again records the new content: no longer stale.
	if err := f.app.SetThemes(bg, changed, []string{"design"}); err != nil {
		t.Fatal(err)
	}
	if f.app.InsightOf(changed).Stale {
		t.Error("Stale after saving the correction again")
	}
}

// Nothing is saved without a theme, and an unknown id is refused naming it.
func TestSetThemesRefusesNoThemesAndUnknownIds(t *testing.T) {
	f, s := insightFixture(t)
	for _, themes := range [][]string{nil, {}} {
		if err := f.app.SetThemes(bg, s, themes); !errors.Is(err, app.ErrNoThemes) {
			t.Errorf("SetThemes(%v) = %v, want ErrNoThemes", themes, err)
		}
	}
	err := f.app.SetThemes(bg, s, []string{"testing", "nope"})
	if !errors.Is(err, app.ErrUnknownTheme) {
		t.Errorf("SetThemes with an unknown id = %v, want ErrUnknownTheme", err)
	}
	if _, statErr := os.Stat(f.home.Paths().InsightsFile()); !os.IsNotExist(statErr) {
		t.Errorf("insights.json exists after refused saves: %v", statErr)
	}
	if got := f.app.InsightOf(s); got.Source != app.InsightSourceRules {
		t.Errorf("Source = %q after refused saves", got.Source)
	}
}

// Clearing goes back to the rules and removes the correction.
func TestClearThemesGoesBackToTheRules(t *testing.T) {
	f, s := insightFixture(t)
	if err := f.app.SetThemes(bg, s, []string{"media"}); err != nil {
		t.Fatal(err)
	}
	if err := f.app.ClearThemes(bg, s); err != nil {
		t.Fatalf("ClearThemes: %v", err)
	}
	got := f.app.InsightOf(s)
	if got.Source != app.InsightSourceRules || !reflect.DeepEqual(got.Themes, rulesThemes(s)) {
		t.Errorf("after clearing: %v / %q, want the rules' %v", got.Themes, got.Source, rulesThemes(s))
	}
	if file, _ := f.state.LoadInsights(); len(file.Items) != 0 {
		t.Errorf("entries left: %+v", file.Items)
	}
	// Clearing what was never corrected is not an error.
	if err := f.app.ClearThemes(bg, s); err != nil {
		t.Errorf("second ClearThemes: %v", err)
	}
}

// A correction removes only the themes: an AI summary of the same entry stays.
func TestClearThemesKeepsTheSummaryOfTheEntry(t *testing.T) {
	f, s := insightFixture(t)
	if err := f.state.SaveInsights(domain.InsightsFile{Items: map[string]domain.InsightEntry{
		s.ID: {Themes: []string{"design"}, ThemesSource: "user", Summary: "Resumen.", SummarySource: "ai", ContentTreeSHA: "x"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := f.app.ClearThemes(bg, s); err != nil {
		t.Fatal(err)
	}
	file, _ := f.state.LoadInsights()
	e := file.Items[s.ID]
	if e.Summary != "Resumen." || e.SummarySource != "ai" || len(e.Themes) != 0 || e.ThemesSource != "" {
		t.Errorf("entry = %+v, want the summary kept and the themes gone", e)
	}
}

// A corrupt file or one of an unknown version is reported and the view falls
// back to the rules; saving refuses and leaves the file as it was.
func TestBadInsightsFileIsReportedAndTheRulesApply(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		want          error
	}{
		{"corrupt", "{oops", ports.ErrInsightsCorrupt},
		{"unknown version", `{"version": 7, "items": {"lock:sec-audit": {"themes": ["design"], "themes_source": "user"}}}`, ports.ErrInsightsVersion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, s := insightFixture(t)
			if err := os.MkdirAll(filepath.Dir(f.home.Paths().InsightsFile()), 0o755); err != nil {
				t.Fatal(err)
			}
			path := f.home.Paths().InsightsFile()
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			got := f.app.InsightOf(s)
			if got.Source != app.InsightSourceRules || !reflect.DeepEqual(got.Themes, rulesThemes(s)) {
				t.Errorf("InsightOf = %v / %q, want the rules'", got.Themes, got.Source)
			}
			if err := f.app.InsightsProblem(); !errors.Is(err, tc.want) {
				t.Errorf("InsightsProblem = %v, want %v", err, tc.want)
			}
			if err := f.app.SetThemes(bg, s, []string{"design"}); !errors.Is(err, tc.want) {
				t.Errorf("SetThemes = %v, want %v", err, tc.want)
			}
			if err := f.app.ClearThemes(bg, s); !errors.Is(err, tc.want) {
				t.Errorf("ClearThemes = %v, want %v", err, tc.want)
			}
			if data, _ := os.ReadFile(path); string(data) != tc.content {
				t.Errorf("the file changed: %q", data)
			}
			snap, err := f.app.LoadDashboard(bg)
			if err != nil {
				t.Fatalf("LoadDashboard with a bad insights file: %v", err)
			}
			if in := snap.Insights[s.ID]; in.Source != app.InsightSourceRules {
				t.Errorf("dashboard insight source = %q, want rules", in.Source)
			}
		})
	}
}

// With no problem InsightsProblem is nil, also when the file does not exist.
func TestInsightsProblemIsNilForAMissingFile(t *testing.T) {
	f, _ := insightFixture(t)
	if err := f.app.InsightsProblem(); err != nil {
		t.Errorf("InsightsProblem = %v, want nil", err)
	}
}

// The dashboard carries the correction, so the TUI shows it.
func TestDashboardCarriesTheCorrection(t *testing.T) {
	f, s := insightFixture(t)
	if err := f.app.SetThemes(bg, s, []string{"design"}); err != nil {
		t.Fatal(err)
	}
	snap, err := f.app.LoadDashboard(bg)
	if err != nil {
		t.Fatal(err)
	}
	in := snap.Insights[s.ID]
	if in.Source != app.InsightSourceUser || !reflect.DeepEqual(in.Themes, []string{"design"}) {
		t.Errorf("dashboard insight = %v / %q", in.Themes, in.Source)
	}
}

// Saving and clearing a correction touch only insights.json: no skill folder,
// link or lock changes (the tree of the home is the same byte for byte).
func TestCorrectionsNeverTouchSkillFoldersOrTheLock(t *testing.T) {
	f, s := insightFixture(t)
	before := f.homeTree()
	if err := f.app.SetThemes(bg, s, []string{"design", "media"}); err != nil {
		t.Fatal(err)
	}
	if err := f.app.ClearThemes(bg, s); err != nil {
		t.Fatal(err)
	}
	if err := f.app.SetThemes(bg, s, []string{"testing"}); err != nil {
		t.Fatal(err)
	}
	if after := f.homeTree(); !reflect.DeepEqual(before, after) {
		t.Errorf("the home changed:\nbefore %v\nafter  %v", before, after)
	}
}
