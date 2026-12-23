package cli_test

import (
	"os"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// The summary settings set prints is the one settings show prints, the AI
// settings included, whatever setting changed (S12).
func TestSettingsSetSummaryMatchesSettingsShow(t *testing.T) {
	for _, lang := range []string{"es", "en"} {
		t.Run(lang, func(t *testing.T) {
			f := newFixture(t)
			withAI(t, f)
			if lang == "en" {
				useEnglish(t)
			}
			for _, set := range [][2]string{
				{"notifications", "false"},
				{"ai_base_url", "https://api.example.test/v1"},
				{"ai_model", "small-model"},
				{"ai_key_env", aiKeyEnv},
				{"check_interval", "2h"},
				{"ai_model", ""},
			} {
				got := f.ok("settings", "set", set[0], set[1]).stdout
				show := f.ok("settings", "show").stdout
				if want := show + text.CLIMsgSaved; got != want {
					t.Errorf("settings set %s %q:\n got %q\nwant %q", set[0], set[1], got, want)
				}
				if !strings.Contains(got, "ai_base_url") {
					t.Errorf("settings set %s lacks the AI settings:\n%s", set[0], got)
				}
			}
		})
	}
}

// --dry-run shows the AI setting as it would be, like the other settings, and
// writes nothing.
func TestSettingsSetDryRunShowsTheProposedAISetting(t *testing.T) {
	const url, model, env = "https://api.example.test/v1", "small-model", aiKeyEnv
	tests := []struct {
		key, value                  string
		wantURL, wantModel, wantEnv string
	}{
		{"ai_base_url", " https://other.example.test/v2 ", "https://other.example.test/v2", model, env},
		{"ai_model", "other-model", url, "other-model", env},
		{"ai_key_env", "OTHER_KEY", url, model, "OTHER_KEY"},
		{"ai_model", "", url, "", env},
		{"notifications", "true", url, model, env},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			f := newFixture(t)
			withAI(t, f)
			configureCLIAI(f)
			before, err := os.ReadFile(f.home.Paths().SettingsFile())
			if err != nil {
				t.Fatal(err)
			}

			out := f.ok("settings", "set", tt.key, tt.value, "--dry-run").stdout
			if want := text.SettingsAI(tt.wantURL, tt.wantModel, tt.wantEnv) + text.CLIMsgDryRun; !strings.HasSuffix(out, want) {
				t.Errorf("stdout:\n got %q\nwant it to end with %q", out, want)
			}
			if after, err := os.ReadFile(f.home.Paths().SettingsFile()); err != nil || string(after) != string(before) {
				t.Errorf("--dry-run changed settings.toml: %v\n%s", err, after)
			}
		})
	}
}

// The summary names the key variable and never prints the key it holds, nor
// credentials written by hand in the address.
func TestSettingsSetSummaryNeverPrintsAKey(t *testing.T) {
	f := newFixture(t)
	withAI(t, f)
	configureCLIAI(f)
	file := f.home.Paths().SettingsFile()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	withCredentials := strings.Replace(string(raw), "https://api", "https://user:hunter2@api", 1)
	if err := os.WriteFile(file, []byte(withCredentials), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"settings", "set", "notifications", "false", "--dry-run"},
		{"settings", "set", "notifications", "false"},
	} {
		out := f.ok(args...).stdout
		if !strings.Contains(out, aiKeyEnv) || !strings.Contains(out, "https://api.example.test/v1") {
			t.Errorf("%v lacks the variable name or the address:\n%s", args, out)
		}
		for _, secret := range []string{aiKey, "hunter2", "user:"} {
			if strings.Contains(out, secret) {
				t.Errorf("%v prints %q:\n%s", args, secret, out)
			}
		}
	}
}
