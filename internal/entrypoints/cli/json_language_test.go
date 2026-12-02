package cli_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// jsonEnv is a fresh machine for one run of a command: how to run it and the
// home to write as ~ so two homes compare equal.
type jsonEnv struct {
	run  func(args ...string) result
	home string
}

// inLanguage runs fn with the catalog in lang and restores Spanish after it.
func inLanguage(lang string, fn func()) {
	text.UseLanguage(lang)
	defer text.UseLanguage("es")
	fn()
}

var operationID = regexp.MustCompile(`op-[0-9T.]+Z-[0-9a-f]+`)

// jsonStable removes what differs between two homes of the same fixture: the
// temporary home and the operation identifiers.
func jsonStable(home, s string) string {
	s = strings.ReplaceAll(s, home, "~")
	s = englishNormalizer.ReplaceAllString(s, "<plan>")
	return operationID.ReplaceAllString(s, "<op>")
}

// JSON is for scripts: the same command prints the same bytes in Spanish and
// in English, codes and fields included (docs/design-v3.md section 9).
func TestJSONIsIdenticalInBothLanguages(t *testing.T) {
	onMachine := func(prepare func(m *machine)) func(t *testing.T) jsonEnv {
		return func(t *testing.T) jsonEnv {
			m := newMachine(t)
			if prepare != nil {
				prepare(m)
			}
			return jsonEnv{run: func(args ...string) result { return m.run("", args...) }, home: m.h.Root()}
		}
	}
	updates := func(t *testing.T) jsonEnv {
		f := newFixture(t)
		f.standard("alpha", "beta")
		f.ok("check")
		return jsonEnv{run: func(args ...string) result { return f.run(nil, args...) }, home: f.home.Root()}
	}
	catalog := func(t *testing.T) jsonEnv {
		f := newFixture(t)
		cat := fakes.NewCatalog()
		cat.Set("react hooks",
			catalogSkill("vercel-labs/agent-skills", "react-best", 48213),
			catalogSkill("acme/skills", "alpha", 1204),
		)
		cat.Set(app.PopularQueries("design")[0], catalogSkill("acme/tools", "ui-taste", 4389))
		return jsonEnv{run: func(args ...string) result { return f.runCatalog(cat, args...) }, home: f.home.Root()}
	}

	tests := []struct {
		name string
		env  func(t *testing.T) jsonEnv
		args []string
		code int
	}{
		{"scan", onMachine(nil), []string{"scan", "--json"}, 0},
		{"skills show", onMachine(nil), []string{"skills", "show", "archify", "--json"}, 0},
		{"skills show of a disabled skill", onMachine(nil), []string{"skills", "show", "accessibility", "--json"}, 0},
		{"skills show of an own copy", onMachine(nil), []string{"skills", "show", "humanizer", "--json"}, 0},
		{"skills popular", catalog, []string{"skills", "popular", "--theme", "design", "--json"}, 0},
		{"skills search", catalog, []string{"skills", "search", "react", "hooks", "--json"}, 0},
		{"updates list", updates, []string{"updates", "list", "--json"}, 0},
		{"updates show", updates, []string{"updates", "show", "alpha", "--json"}, 0},
		{"check", updates, []string{"check", "--json"}, 0},
		{"doctor", onMachine(nil), []string{"doctor", "--json"}, 0},
		{"history", onMachine(func(m *machine) { m.approve("skills", "disable", "agent-browser") }), []string{"history", "--json"}, 0},
		{"settings show", onMachine(nil), []string{"settings", "show", "--json"}, 0},
		{"background status", onMachine(nil), []string{"background", "status", "--json"}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var es, en result
			var esHome, enHome string
			inLanguage("es", func() {
				e := tt.env(t)
				es, esHome = e.run(tt.args...), e.home
			})
			inLanguage("en", func() {
				e := tt.env(t)
				en, enHome = e.run(tt.args...), e.home
			})
			if es.code != tt.code || en.code != tt.code {
				t.Fatalf("exit codes: es %d, en %d, want %d\nes: %s%s\nen: %s%s", es.code, en.code, tt.code, es.stdout, es.stderr, en.stdout, en.stderr)
			}
			if !strings.HasPrefix(strings.TrimSpace(es.stdout), "[") && !strings.HasPrefix(strings.TrimSpace(es.stdout), "{") {
				t.Fatalf("the Spanish run did not print JSON:\n%s\n%s", es.stdout, es.stderr)
			}
			if out := strings.TrimSpace(es.stdout); out == "[]" || out == "{}" || out == "null" {
				t.Fatalf("the fixture left nothing to compare: %s", out)
			}
			if got, want := jsonStable(enHome, en.stdout), jsonStable(esHome, es.stdout); got != want {
				t.Errorf("the JSON differs between languages\n--- es ---\n%s\n--- en ---\n%s", want, got)
			}
		})
	}
}

// The failures of a command with --json are plain text on stderr, not JSON.
// They are translated, as every message is, but stdout stays empty and the
// exit code is the same in both languages.
func TestJSONFailuresAreTheSameShapeInBothLanguages(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"unknown skill", []string{"skills", "show", "nope", "--json"}},
		{"unknown flag", []string{"scan", "--json", "--nope"}},
		{"update without a candidate", []string{"updates", "show", "archify", "--json"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var es, en result
			inLanguage("es", func() { es = newMachine(t).run("", tt.args...) })
			inLanguage("en", func() { en = newMachine(t).run("", tt.args...) })
			if es.code == 0 || es.code != en.code {
				t.Fatalf("exit codes: es %d, en %d, want the same non-zero code", es.code, en.code)
			}
			if es.stdout != "" || en.stdout != "" {
				t.Errorf("a failure printed on stdout: es %q, en %q", es.stdout, en.stdout)
			}
			if es.stderr == en.stderr {
				t.Errorf("the failure message is the same in both languages: %q", es.stderr)
			}
		})
	}
}
