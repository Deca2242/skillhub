package cli_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// Review round of A2 (docs/design-v3.md sections 5.7 and 8).

// summarizedSecAudit is themedSkills with sec-audit summarized by the AI.
func summarizedSecAudit(t *testing.T) (*fixture, func() int) {
	t.Helper()
	f := themedSkills(t)
	shim := withAI(t, f)
	configureCLIAI(f)
	f.ok("skills", "summarize", "sec-audit", "--yes")
	return f, func() int { return len(shim.Calls()) }
}

func changeSecAudit(f *fixture) {
	f.home.WriteFile(".agents/skills/sec-audit/SKILL.md", "---\nname: sec-audit\ndescription: \"Audit secrets and permissions, now with more.\"\n---\n")
}

// B1: asking again for a skill whose summary was written for other content
// needs a confirmation: without a terminal and without --yes nothing is sent.
func TestRedoingAChangedSkillNeedsAConfirmation(t *testing.T) {
	f, calls := summarizedSecAudit(t)
	changeSecAudit(f)
	r := f.run(nil, "skills", "summarize", "sec-audit")
	if r.code == 0 || !strings.Contains(r.stderr, text.AINeedsYes) {
		t.Errorf("redo without a terminal: exit %d, stderr %q; want AINeedsYes", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "ya tiene un resumen con IA para otro contenido o idioma") {
		t.Errorf("the question does not say it is a redo:\n%s", r.stdout)
	}
	f.interactive = true
	if r := f.run(strings.NewReader("n\n"), "skills", "summarize", "sec-audit"); r.code == 0 {
		t.Errorf("a declined redo succeeded: %q", r.stdout)
	}
	if n := calls(); n != 1 {
		t.Fatalf("a redo was sent without confirmation: %d calls", n)
	}
	if r := f.run(strings.NewReader("s\n"), "skills", "summarize", "sec-audit"); r.code != 0 {
		t.Errorf("a confirmed redo failed: %q %q", r.stdout, r.stderr)
	}
	if n := calls(); n != 2 {
		t.Errorf("a confirmed redo ran curl %d times in all, want 2", n)
	}
}

// B2: a summary saved for content the skill no longer has is still shown,
// marked as possibly out of date, in list, show and show --json; the skill
// is pending for --all.
func TestAStaleSummaryIsShownWithTheMark(t *testing.T) {
	f, _ := summarizedSecAudit(t)
	changeSecAudit(f)
	for _, args := range [][]string{{"skills", "list"}, {"skills", "show", "sec-audit"}} {
		out := f.ok(args...).stdout
		if !strings.Contains(out, aiLine+" (puede estar desactualizado)") {
			t.Errorf("%v does not show the saved line with the mark:\n%s", args, out)
		}
	}
	var j struct {
		Summary       string `json:"summary"`
		SummarySource string `json:"summary_source"`
		SummaryStale  bool   `json:"summary_stale"`
	}
	if err := json.Unmarshal([]byte(f.ok("skills", "show", "sec-audit", "--json").stdout), &j); err != nil {
		t.Fatal(err)
	}
	if j.Summary != aiLine || j.SummarySource != "ai" || !j.SummaryStale {
		t.Errorf("show --json = %+v, want the saved summary, ai, stale", j)
	}
	r := f.run(nil, "skills", "summarize", "--all")
	if !strings.Contains(r.stdout, "Se resumirán 4 skills") {
		t.Errorf("--all does not count the changed skill as pending:\n%s", r.stdout)
	}
}

// B3: with insights.json damaged nothing is sent, for one skill or --all.
func TestADamagedInsightsFileSendsNothing(t *testing.T) {
	f := themedSkills(t)
	shim := withAI(t, f)
	configureCLIAI(f)
	if err := os.MkdirAll(f.home.Paths().StateDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.insightsPath(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"skills", "summarize", "sec-audit", "--yes"}, {"skills", "summarize", "--all", "--yes"}} {
		r := f.run(nil, args...)
		if r.code == 0 || !strings.Contains(r.stderr, "insights.json") {
			t.Errorf("%v: exit %d, stderr %q; want the damaged-file refusal", args, r.code, r.stderr)
		}
		if strings.Contains(r.stdout, "chat/completions") {
			t.Errorf("%v showed the notice for a damaged file", args)
		}
	}
	if n := len(shim.Calls()); n != 0 {
		t.Errorf("curl ran %d times with a damaged insights.json", n)
	}
}

// Aviso 10: a SKILL.md that links outside its folder is not sent.
func TestALinkedSkillMDIsNotSent(t *testing.T) {
	f := themedSkills(t)
	shim := withAI(t, f)
	configureCLIAI(f)
	secret := f.home.WriteFile("private/notes.md", "---\nname: sec-audit\ndescription: \"Private notes about security.\"\n---\n")
	md := f.home.Path(".agents/skills/sec-audit/SKILL.md")
	if err := os.Remove(md); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, md); err != nil {
		t.Fatal(err)
	}
	r := f.run(nil, "skills", "summarize", "sec-audit", "--yes")
	if r.code == 0 || !strings.Contains(r.stderr, "apunta fuera de la carpeta") {
		t.Errorf("exit %d, stderr %q", r.code, r.stderr)
	}
	if n := len(shim.Calls()); n != 0 {
		t.Errorf("curl ran %d times for a linked SKILL.md", n)
	}
}

// Avisos 8, 9 and 11: settings names the AI keys, shows the name of the key
// variable and never a key, and its refusals neither print a control
// character raw nor repeat credentials.
func TestSettingsNamesTheAIKeysSafely(t *testing.T) {
	f := themedSkills(t)
	withAI(t, f)
	r := f.run(nil, "settings", "set", "nope", "1")
	for _, key := range []string{"ai_base_url", "ai_model", "ai_key_env"} {
		if !strings.Contains(r.stderr, key) {
			t.Errorf("an unknown setting does not list %s: %q", key, r.stderr)
		}
	}
	help := f.ok("settings", "set", "--help").stdout
	if !strings.Contains(help, "ai_base_url") || !strings.Contains(help, "ai_key_env") {
		t.Errorf("settings set --help lacks the AI keys:\n%s", help)
	}
	configureCLIAI(f)
	show := f.ok("settings", "show").stdout
	for _, want := range []string{"https://api.example.test/v1", "small-model", aiKeyEnv} {
		if !strings.Contains(show, want) {
			t.Errorf("settings show lacks %q:\n%s", want, show)
		}
	}
	if strings.Contains(show, aiKey) {
		t.Error("settings show prints the key")
	}
	var j struct {
		AIBaseURL string `json:"ai_base_url"`
		AIModel   string `json:"ai_model"`
		AIKeyEnv  string `json:"ai_key_env"`
	}
	if err := json.Unmarshal([]byte(f.ok("settings", "show", "--json").stdout), &j); err != nil {
		t.Fatal(err)
	}
	if j.AIBaseURL != "https://api.example.test/v1" || j.AIModel != "small-model" || j.AIKeyEnv != aiKeyEnv {
		t.Errorf("settings show --json = %+v", j)
	}

	r = f.run(nil, "settings", "set", "ai_model", "m\nforged\x1b[31m")
	if r.code == 0 || strings.Contains(r.stderr, "\nforged") || strings.Contains(r.stderr, "\x1b") {
		t.Errorf("a value with control characters: exit %d, stderr %q", r.code, r.stderr)
	}
	r = f.run(nil, "settings", "set", "ai_base_url", "https://user:hunter2@api.example.test/v1")
	if r.code == 0 || strings.Contains(r.stderr, "hunter2") || strings.Contains(r.stderr, "user:") {
		t.Errorf("credentials in the address: exit %d, stderr %q", r.code, r.stderr)
	}
	r = f.run(nil, "settings", "set", "ai_base_url", "https://api.example.test/v1/chat/completions")
	if r.code == 0 || !strings.Contains(r.stderr, "solo la dirección base") {
		t.Errorf("an endpoint address: exit %d, stderr %q", r.code, r.stderr)
	}
}
