package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// addSkill installs a global skill for claude-code.
func addSkill(t *testing.T, f *fixture, dir, name, description, body string) {
	t.Helper()
	writeTree(t, f.home.Path(".claude/skills/"+dir), map[string]string{
		"SKILL.md": "---\nname: " + name + "\ndescription: " + description + "\n---\n" + body + "\n",
	})
}

func assertFits(t *testing.T, out string) {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if w := ansi.StringWidth(line); w > 80 {
			t.Errorf("line exceeds 80 columns (%d): %q", w, line)
		}
	}
}

func assertNoControls(t *testing.T, out string) {
	t.Helper()
	for _, bad := range []string{"\x1b", "\u202e", "\r", "\a"} {
		if strings.Contains(out, bad) {
			t.Errorf("output carries %q:\n%q", bad, out)
		}
	}
}

type weightJSON struct {
	Estimate   *bool `json:"estimate"`
	Incomplete *bool `json:"incomplete"`
	Agents     []struct {
		Agent             string `json:"agent"`
		AgentName         string `json:"agent_name"`
		Skills            int    `json:"skills"`
		IgnoredSkills     int    `json:"ignored_skills"`
		AlwaysTokens      *int   `json:"always_tokens"`
		ConfirmedRule     bool   `json:"confirmed_rule"`
		Approximate       bool   `json:"approximate"`
		Unmeasured        int    `json:"unmeasured"`
		Indeterminate     int    `json:"indeterminate"`
		ProjectSkills     int    `json:"project_skills"`
		ProjectTokens     *int   `json:"project_tokens"`
		ProjectUnmeasured int    `json:"project_unmeasured"`
	} `json:"agents"`
}

func TestSkillsListSortWeight(t *testing.T) {
	f := newFixture(t)
	addSkill(t, f, "alpha", "alpha", "short one", "tiny")
	addSkill(t, f, "zulu", "zulu", strings.Repeat("palabra ", 100), strings.Repeat("x", 26000))
	plain := f.ok("skills", "list").stdout

	es := f.ok("skills", "list", "--sort", "weight").stdout
	for _, want := range []string{"Skills (2) · por peso (estimado)", "siempre ≈ 200", "completa ≈ 6.", "Estimación"} {
		if !strings.Contains(es, want) {
			t.Errorf("missing %q:\n%s", want, es)
		}
	}
	if strings.Index(es, "zulu") > strings.Index(es, "alpha") {
		t.Errorf("heaviest skill must come first:\n%s", es)
	}
	assertFits(t, es)

	useEnglish(t)
	en := f.ok("skills", "list", "--sort", "weight").stdout
	for _, want := range []string{"Skills (2) · by weight (estimated)", "always ≈ 200", "full ≈ 6,", "Estimate"} {
		if !strings.Contains(en, want) {
			t.Errorf("missing %q:\n%s", want, en)
		}
	}
	text.UseLanguage("es")
	if got := f.ok("skills", "list").stdout; got != plain {
		t.Errorf("skills list changed:\n%s\nwas:\n%s", got, plain)
	}

	byTheme := f.ok("skills", "list", "--sort", "weight", "--by-theme").stdout
	if strings.Index(byTheme, "zulu") > strings.Index(byTheme, "alpha") || !strings.Contains(byTheme, "siempre ≈") {
		t.Errorf("by theme keeps the weight order:\n%s", byTheme)
	}

	bad := f.run(nil, "skills", "list", "--sort", "size")
	if bad.code != 2 || bad.stdout != "" || !strings.Contains(bad.stderr, "weight") {
		t.Errorf("unknown sort: code %d stdout %q stderr %q", bad.code, bad.stdout, bad.stderr)
	}
}

func TestSkillsListSortWeightUnknownHostileAndWide(t *testing.T) {
	f := newFixture(t)
	addSkill(t, f, "ev\x1b[31mil\u202e", "evil", "hostile", "b")
	addSkill(t, f, "long", strings.Repeat("界", 90), "wide", "b")
	writeTree(t, f.home.Path(".claude/skills/noskillmd"), map[string]string{"notes.txt": "x"})
	out := f.ok("skills", "list", "--sort", "weight").stdout
	assertNoControls(t, out)
	assertFits(t, out)
	if strings.Contains(out, "≈ 0") {
		t.Errorf("an unknown weight printed as zero:\n%s", out)
	}
	empty := newFixture(t).ok("skills", "list", "--sort", "weight").stdout
	if empty != newFixture(t).ok("skills", "list").stdout {
		t.Errorf("no skills: %q", empty)
	}
}

func TestSkillsWeightOneAgent(t *testing.T) {
	f := newFixture(t)
	addSkill(t, f, "alpha", "alpha", strings.Repeat("d", 4000), strings.Repeat("y", 8000))
	addSkill(t, f, "beta", "beta", "another one", "b")

	es := f.ok("skills", "weight").stdout
	for _, want := range []string{"estimad", "Claude Code", "Siempre cargado: ≈", "proveedores"} {
		if !strings.Contains(es, want) {
			t.Errorf("missing %q:\n%s", want, es)
		}
	}
	assertFits(t, es)

	var doc weightJSON
	raw := f.ok("skills", "weight", "--agent", "claude-code", "--json").stdout
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	if doc.Estimate == nil || !*doc.Estimate || doc.Incomplete == nil || len(doc.Agents) != 1 {
		t.Fatalf("unexpected document:\n%s", raw)
	}
	a := doc.Agents[0]
	if a.Agent != "claude-code" || a.AgentName != "Claude Code" || a.Skills != 2 || a.Approximate ||
		a.AlwaysTokens == nil || *a.AlwaysTokens < 300 || !a.ConfirmedRule {
		t.Errorf("agent entry: %+v\n%s", a, raw)
	}
	one := f.ok("skills", "weight", "--agent", "claude-code").stdout
	if strings.Contains(one, "OpenCode") {
		t.Errorf("--agent shows other agents:\n%s", one)
	}
	bad := f.run(nil, "skills", "weight", "--agent", "nope\x1b")
	if bad.code != 2 || bad.stdout != "" || !strings.Contains(bad.stderr, "claude-code") {
		t.Errorf("unknown agent: code %d stdout %q stderr %q", bad.code, bad.stdout, bad.stderr)
	}
	assertNoControls(t, bad.stderr)

	useEnglish(t)
	en := f.ok("skills", "weight").stdout
	for _, want := range []string{"estimat", "Always loaded: ≈", "providers"} {
		if !strings.Contains(en, want) {
			t.Errorf("missing %q:\n%s", want, en)
		}
	}
	assertFits(t, en)
}

func TestSkillsWeightNoSkillsAndNoAgents(t *testing.T) {
	f := newFixture(t)
	out := f.ok("skills", "weight").stdout
	if !strings.Contains(out, "No se detectó ningún agente") {
		t.Errorf("no agent: %q", out)
	}
	if got := f.ok("skills", "weight", "--json").stdout; !strings.Contains(got, `"agents": []`) {
		t.Errorf("agents must be an empty list:\n%s", got)
	}
}

func TestSkillsWeightSeveralAgentsAndUnreadFolder(t *testing.T) {
	m := newMachine(t)
	out := m.ok("skills", "weight").stdout
	for _, want := range []string{"Claude Code", "Codex", "sin confirmar"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	assertFits(t, out)
	claude := m.h.Path(".claude/skills")
	m.dirs = func(s ports.SkillDirScanner) ports.SkillDirScanner { return vanishing{s, claude, "humanizer"} }
	r := m.run("", "skills", "weight", "--json")
	if r.code != 0 || !strings.Contains(r.stderr, "No se pudo leer") || !strings.Contains(r.stdout, `"incomplete": true`) {
		t.Errorf("unread folder: code %d\nstderr %q\nstdout %s", r.code, r.stderr, r.stdout)
	}
}

func TestSkillsWeightWhileAnOperationIsPending(t *testing.T) {
	m := newMachine(t)
	m.pendingV2()
	for _, args := range [][]string{{"skills", "weight"}, {"skills", "similar"}, {"skills", "list", "--sort", "weight"}} {
		r := m.run("", args...)
		if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "skillhub recover") {
			t.Errorf("%v: code %d stdout %q stderr %q", args, r.code, r.stdout, r.stderr)
		}
	}
}
