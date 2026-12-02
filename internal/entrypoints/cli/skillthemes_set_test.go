package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/insight"
)

// skills themes <skill> --set | --auto: the user's correction of the themes
// (docs/design-v3.md 5.5 to 5.7, S4 of odd/tasks/beta-insights-plan.md).

type showThemes struct {
	Themes        []string `json:"themes"`
	ThemesSource  string   `json:"themes_source"`
	ThemesStale   bool     `json:"themes_stale"`
	SummarySource string   `json:"summary_source"`
}

func showThemesOf(t *testing.T, f *fixture, skill string) showThemes {
	t.Helper()
	var j showThemes
	if err := json.Unmarshal([]byte(f.ok("skills", "show", skill, "--json").stdout), &j); err != nil {
		t.Fatal(err)
	}
	return j
}

func (f *fixture) insightsPath() string { return f.home.Paths().InsightsFile() }

func rulesThemesOf(t *testing.T, f *fixture, skill string) []string {
	t.Helper()
	// Taken before any correction.
	return showThemesOf(t, f, skill).Themes
}

// --set replaces the themes: show and list reflect them, the file holds them,
// and the rules' themes no longer appear.
func TestSkillsThemesSetCorrectsTheThemes(t *testing.T) {
	f := themedSkills(t)
	r := f.ok("skills", "themes", "sec-audit", "--set", "design,testing")
	if !strings.Contains(r.stdout, "sec-audit") || !strings.Contains(r.stdout, "Diseño e interfaz, Pruebas") {
		t.Errorf("confirmation = %q, want the skill and the labels of its new themes", r.stdout)
	}

	j := showThemesOf(t, f, "sec-audit")
	if !reflect.DeepEqual(j.Themes, []string{"design", "testing"}) || j.ThemesSource != "user" || j.ThemesStale {
		t.Errorf("show --json = %+v, want the corrected themes from the user, not stale", j)
	}
	if j.SummarySource != "rules" {
		t.Errorf("summary_source = %q, want rules: only the themes were corrected", j.SummarySource)
	}
	if out := f.ok("skills", "show", "sec-audit").stdout; !strings.Contains(out, "Clasificación: corregida por ti") {
		t.Errorf("skills show text does not say the themes were corrected:\n%s", out)
	}

	design := f.ok("skills", "list", "--theme", "design").stdout
	security := f.ok("skills", "list", "--theme", "security").stdout
	if !strings.Contains(design, "sec-audit") || strings.Contains(security, "sec-audit") {
		t.Errorf("list --theme: design has it = %v, security has it = %v", strings.Contains(design, "sec-audit"), strings.Contains(security, "sec-audit"))
	}

	data, err := os.ReadFile(f.insightsPath())
	if err != nil {
		t.Fatalf("insights.json: %v", err)
	}
	for _, want := range []string{`"version": 1`, `"themes_source": "user"`, `"design"`, `"content_tree_sha"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("insights.json lacks %s:\n%s", want, data)
		}
	}
}

// --auto removes the correction: the skill is back to what the rules say.
func TestSkillsThemesAutoGoesBackToTheRules(t *testing.T) {
	f := themedSkills(t)
	rules := rulesThemesOf(t, f, "sec-audit")
	f.ok("skills", "themes", "sec-audit", "--set", "media")
	if got := showThemesOf(t, f, "sec-audit").Themes; !reflect.DeepEqual(got, []string{"media"}) {
		t.Fatalf("after --set: %v", got)
	}

	r := f.ok("skills", "themes", "sec-audit", "--auto")
	if !strings.Contains(r.stdout, "sec-audit") || !strings.Contains(r.stdout, "Seguridad") {
		t.Errorf("confirmation = %q, want the skill and the themes the rules give it", r.stdout)
	}
	j := showThemesOf(t, f, "sec-audit")
	if !slices.Equal(j.Themes, rules) || j.ThemesSource != "" {
		t.Errorf("after --auto: %+v, want the rules' %v with no source", j, rules)
	}
	if data, _ := os.ReadFile(f.insightsPath()); strings.Contains(string(data), "sec-audit") {
		t.Errorf("the correction is still in insights.json:\n%s", data)
	}
	// --auto on a skill with no correction is fine.
	f.ok("skills", "themes", "go-testing", "--auto")
}

// A correction outlives a change of the skill's content, shown as possibly out
// of date, and is not removed.
func TestSkillsThemesCorrectionSurvivesAContentChange(t *testing.T) {
	f := themedSkills(t)
	f.ok("skills", "themes", "sec-audit", "--set", "design")
	writeTree(t, filepath.Join(f.home.Paths().StoreDir(), "sec-audit"), map[string]string{
		"SKILL.md": "---\nname: sec-audit\ndescription: \"Audit security vulnerabilities, secrets and authentication flaws. Now more.\"\n---\n\n# sec-audit\n\nNew.\n",
	})

	j := showThemesOf(t, f, "sec-audit")
	if !reflect.DeepEqual(j.Themes, []string{"design"}) || j.ThemesSource != "user" || !j.ThemesStale {
		t.Errorf("show --json = %+v, want the correction kept and stale", j)
	}
	if out := f.ok("skills", "show", "sec-audit").stdout; !strings.Contains(out, "puede estar desactualizado") {
		t.Errorf("skills show lacks «puede estar desactualizado»:\n%s", out)
	}
	if _, err := os.Stat(f.insightsPath()); err != nil {
		t.Errorf("insights.json removed: %v", err)
	}
}

// Nothing is saved without a theme, with an unknown one or without a choice;
// the errors say what to do and the file does not appear.
func TestSkillsThemesRefusals(t *testing.T) {
	f := themedSkills(t)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"empty set", []string{"skills", "themes", "sec-audit", "--set", ""}, "al menos un tema"},
		{"only commas", []string{"skills", "themes", "sec-audit", "--set", ","}, "al menos un tema"},
		{"unknown theme", []string{"skills", "themes", "sec-audit", "--set", "design,nope"}, "Los temas son: " + strings.Join(themeIDs(), ", ")},
		{"neither flag", []string{"skills", "themes", "sec-audit"}, "--set"},
		{"both flags", []string{"skills", "themes", "sec-audit", "--set", "design", "--auto"}, "--auto"},
		{"no skill", []string{"skills", "themes", "--auto"}, "themes"},
		{"unknown skill", []string{"skills", "themes", "nope", "--auto"}, "nope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := f.run(nil, tc.args...)
			if r.code == 0 {
				t.Fatalf("exit 0, want a failure\nstdout: %s", r.stdout)
			}
			if !strings.Contains(r.stderr, tc.want) {
				t.Errorf("stderr lacks %q:\n%s", tc.want, r.stderr)
			}
			if _, err := os.Stat(f.insightsPath()); !os.IsNotExist(err) {
				t.Errorf("insights.json exists after a refused command: %v", err)
			}
		})
	}
}

func themeIDs() []string {
	var ids []string
	for _, th := range insight.Themes() {
		ids = append(ids, th.ID)
	}
	return ids
}

// A corrupt file or one of an unknown version is reported, the view falls back
// to the rules and a correction is refused without touching the file.
func TestSkillsThemesWithABadInsightsFile(t *testing.T) {
	for _, tc := range []struct{ name, content, inError string }{
		{"corrupt", "{oops", "dañado"},
		{"unknown version", `{"version": 9, "items": {"lock:sec-audit": {"themes": ["media"], "themes_source": "user"}}}`, "versión"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := themedSkills(t)
			rules := rulesThemesOf(t, f, "sec-audit")
			if err := os.MkdirAll(filepath.Dir(f.insightsPath()), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f.insightsPath(), []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}

			r := f.ok("skills", "show", "sec-audit", "--json")
			var j showThemes
			if err := json.Unmarshal([]byte(r.stdout), &j); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(j.Themes, rules) || j.ThemesSource != "" {
				t.Errorf("themes = %v (%q), want the rules' %v", j.Themes, j.ThemesSource, rules)
			}
			if !strings.Contains(r.stderr, "insights.json") || !strings.Contains(r.stderr, tc.inError) {
				t.Errorf("stderr does not report the file (%q):\n%s", tc.inError, r.stderr)
			}
			if l := f.ok("skills", "list", "--by-theme"); !strings.Contains(l.stderr, "insights.json") {
				t.Errorf("list does not report the file:\n%s", l.stderr)
			}

			for _, args := range [][]string{
				{"skills", "themes", "sec-audit", "--set", "design"},
				{"skills", "themes", "sec-audit", "--auto"},
			} {
				w := f.run(nil, args...)
				if w.code == 0 || !strings.Contains(w.stderr, "insights.json") {
					t.Errorf("%v: exit %d, stderr %q; want a failure that names insights.json", args, w.code, w.stderr)
				}
			}
			if data, _ := os.ReadFile(f.insightsPath()); string(data) != tc.content {
				t.Errorf("the file changed: %q", data)
			}
		})
	}
}

// Neither --set nor --auto touches a skill folder, a link or the skills lock:
// the home is the same byte for byte; only skillhub's own state is written.
func TestSkillsThemesNeverTouchSkillFoldersOrLock(t *testing.T) {
	f := themedSkills(t)
	before := f.homeTree()
	f.ok("skills", "themes", "sec-audit", "--set", "design,media")
	f.ok("skills", "themes", "go-testing", "--set", "security")
	f.ok("skills", "themes", "sec-audit", "--auto")
	if after := f.homeTree(); !reflect.DeepEqual(before, after) {
		t.Errorf("the home changed:\nbefore %v\nafter  %v", before, after)
	}
}

// The help of the command says what it does, and the new fields of show come
// only with a correction: an uncorrected skill's JSON has the same keys.
func TestSkillsThemesHelpAndUncorrectedShowKeys(t *testing.T) {
	f := themedSkills(t)
	help := f.ok("skills", "themes", "--help").stdout
	for _, want := range []string{"--set", "--auto", "temas", "design,security"} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, help)
		}
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(f.ok("skills", "show", "go-testing", "--json").stdout), &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"themes_source", "themes_stale"} {
		if _, ok := m[k]; ok {
			t.Errorf("an uncorrected skill has the key %q", k)
		}
	}
}
