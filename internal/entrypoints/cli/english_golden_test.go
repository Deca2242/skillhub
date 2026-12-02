package cli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// goldenEnglish compares got with testdata/english/<name>.golden, or rewrites
// it with -update. The Spanish goldens live in testdata/ and never change.
func goldenEnglish(t *testing.T, name, got string) {
	t.Helper()
	file := filepath.Join("testdata", "english", name+".golden")
	if *update {
		must(t, os.MkdirAll(filepath.Dir(file), 0o755))
		must(t, os.WriteFile(file, []byte(got), 0o644))
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read %s: %v (run with -update to create it)", file, err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the golden file\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

var englishNormalizer = regexp.MustCompile(`[0-9a-f]{64}(@[0-9]+)?`)

// transcript is what the user sees for one command line: the command, both
// streams and the exit code, with the temporary home written as ~.
func transcript(home string, r result, args ...string) string {
	s := fmt.Sprintf("$ skillhub %s\n%s--- stderr ---\n%s--- exit %d ---\n", strings.Join(args, " "), r.stdout, r.stderr, r.code)
	s = strings.ReplaceAll(s, home, "~")
	return englishNormalizer.ReplaceAllString(s, "<plan>")
}

// The command line in English, as the user reads it: the help, the skills by
// theme, one skill, the scan, Doctor and an unknown flag, pinned by golden
// files under testdata/english (rewrite them with go test -update).
func TestGoldenEnglishCLI(t *testing.T) {
	useEnglish(t)
	tests := []struct {
		name string
		args []string
		code int
	}{
		{"help-root", []string{"--help"}, 0},
		{"help-skills", []string{"skills", "--help"}, 0},
		{"help-updates", []string{"updates", "--help"}, 0},
		{"skills-list-by-theme", []string{"skills", "list", "--by-theme"}, 0},
		{"skills-show", []string{"skills", "show", "archify"}, 0},
		{"scan", []string{"scan"}, 0},
		{"doctor", []string{"doctor"}, 0},
		{"unknown-flag", []string{"scan", "--nope"}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMachine(t)
			r := m.run("", tt.args...)
			if r.code != tt.code {
				t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", r.code, tt.code, r.stdout, r.stderr)
			}
			goldenEnglish(t, tt.name, transcript(m.h.Root(), r, tt.args...))
		})
	}

	t.Run("updates", func(t *testing.T) {
		f := newFixture(t)
		f.standard("alpha", "beta")
		f.ok("check")
		for _, tc := range []struct {
			name string
			args []string
		}{
			{"updates-list", []string{"updates", "list"}},
			{"updates-apply-preview", []string{"updates", "apply", "alpha", "--dry-run"}},
		} {
			r := f.run(nil, tc.args...)
			if r.code != 0 {
				t.Fatalf("%v: exit %d\nstdout: %s\nstderr: %s", tc.args, r.code, r.stdout, r.stderr)
			}
			goldenEnglish(t, tc.name, transcript(f.home.Root(), r, tc.args...))
		}
	})

	t.Run("popular", func(t *testing.T) {
		f := newFixture(t)
		cat := fakes.NewCatalog()
		cat.Set(app.PopularQueries("design")[0],
			catalogSkill("acme/tools", "ui-taste", 4389),
			catalogSkill("vercel-labs/agent-skills", "web-design", 12345),
		)
		args := []string{"skills", "popular", "--theme", "design"}
		r := f.runCatalog(cat, args...)
		if r.code != 0 {
			t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
		}
		goldenEnglish(t, "skills-popular", transcript(f.home.Root(), r, args...))
	})
}
