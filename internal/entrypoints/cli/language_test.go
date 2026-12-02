package cli_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// useEnglish selects the English catalog for one test and restores Spanish.
func useEnglish(t *testing.T) {
	t.Helper()
	text.UseLanguage("en")
	t.Cleanup(func() { text.UseLanguage("es") })
}

// The language is chosen before the CLI is built, and the theme headings of
// skills list --by-theme come out in it (docs/design-v3.md section 9).
func TestSkillsListByThemeSpeaksTheChosenLanguage(t *testing.T) {
	f := themedSkills(t)
	spanish, _ := listGroups(f.ok("skills", "list", "--by-theme").stdout)
	if !slices.Contains(spanish, "Pruebas") || spanish[len(spanish)-1] != "Otra" {
		t.Fatalf("Spanish headings = %v, want Pruebas and Otra last", spanish)
	}

	useEnglish(t)
	out := f.ok("skills", "list", "--by-theme").stdout
	labels, skills := listGroups(out)
	if len(labels) != len(spanish) {
		t.Fatalf("English headings = %v, Spanish = %v: the same themes are expected", labels, spanish)
	}
	if labels[len(labels)-1] != "Other" || !slices.Contains(skills["Other"], "quiet") {
		t.Errorf("Other is not last with its skill:\n%s", out)
	}
	if !slices.Contains(skills["Testing"], "go-testing") {
		t.Errorf("go-testing is not under Testing:\n%s", out)
	}
	for _, spanishLabel := range []string{"Pruebas", "Otra", "Seguridad"} {
		if strings.Contains(out, spanishLabel) {
			t.Errorf("English output still has the Spanish heading %q:\n%s", spanishLabel, out)
		}
	}
}

// The theme labels also describe the ids of --theme in the completions.
func TestThemeFilterErrorListsTheIDsInEveryLanguage(t *testing.T) {
	f := themedSkills(t)
	useEnglish(t)
	r := f.run(nil, "skills", "list", "--theme", "no-existe")
	if r.code == 0 || !strings.Contains(r.stderr, "security") {
		t.Errorf("--theme no-existe in English: exit %d, stderr %q; want a failure that lists the theme ids", r.code, r.stderr)
	}
}

// The JSON a command writes is the same in both languages: the keys and the
// ids are not translated (docs/design-v3.md section 9).
func TestJSONIsTheSameInBothLanguages(t *testing.T) {
	f := themedSkills(t)
	spanish := f.ok("scan", "--json").stdout
	if !strings.Contains(spanish, "\"state\"") {
		t.Fatalf("scan --json has no state key:\n%s", spanish)
	}
	useEnglish(t)
	if english := f.ok("scan", "--json").stdout; english != spanish {
		t.Errorf("scan --json differs between languages:\nes: %s\nen: %s", spanish, english)
	}
}

// settings set language keeps the choice in settings.toml, validates it and
// honors --dry-run, like the other settings.
func TestSettingsSetLanguage(t *testing.T) {
	f := newFixture(t)
	file := f.home.Paths().SettingsFile()

	if r := f.ok("settings", "set", "language", "en", "--dry-run"); !strings.Contains(r.stdout, "Simulación") {
		t.Errorf("--dry-run did not say it changed nothing: %q", r.stdout)
	}
	if _, err := os.Stat(file); err == nil {
		t.Errorf("--dry-run wrote %s", file)
	}

	if r := f.ok("settings", "set", "language", "en"); !strings.Contains(r.stdout, "Ajustes guardados.") {
		t.Errorf("settings set language en: stdout %q", r.stdout)
	}
	if raw, _ := os.ReadFile(file); !strings.Contains(string(raw), `language = "en"`) {
		t.Errorf("settings.toml = %q, want language = \"en\"", raw)
	}

	r := f.run(nil, "settings", "set", "language", "fr")
	if r.code == 0 || !strings.Contains(r.stderr, "valor no válido para language") {
		t.Errorf("language fr: exit %d, stderr %q; want an invalid value error", r.code, r.stderr)
	}
	if raw, _ := os.ReadFile(file); !strings.Contains(string(raw), `language = "en"`) {
		t.Errorf("a refused value changed settings.toml: %q", raw)
	}

	f.ok("settings", "set", "language", "auto")
	if raw, _ := os.ReadFile(file); strings.Contains(string(raw), "language") {
		t.Errorf("auto must remove the key, settings.toml = %q", raw)
	}
}
