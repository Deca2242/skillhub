package text_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

func checkWeightLines(t *testing.T, lines []string) string {
	t.Helper()
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("line exceeds 80 columns (%d): %q", w, l)
		}
		if strings.ContainsAny(l, "\x1b\r\n\u202e") {
			t.Errorf("line carries controls: %q", l)
		}
	}
	return strings.Join(lines, "\n")
}

func TestWeightTokensAndRows(t *testing.T) {
	if got := text.WeightTokens(6500, true); got != "≈ 6.500" {
		t.Errorf("spanish thousands: %q", got)
	}
	if got := text.WeightTokens(0, false); got != "desconocido" {
		t.Errorf("unknown: %q", got)
	}
	row := text.WeightRow("  ", "ev\x1bil"+strings.Repeat("界", 80), 30, app.SkillWeight{})
	out := checkWeightLines(t, []string{row})
	if !strings.Contains(out, "siempre desconocido") || !strings.Contains(out, "completa desconocido") || strings.Contains(out, "≈") {
		t.Errorf("unknown row: %q", out)
	}
	english(t)
	if got := text.WeightTokens(1234567, true); got != "≈ 1,234,567" {
		t.Errorf("english thousands: %q", got)
	}
}

func TestAgentWeightLines(t *testing.T) {
	all := app.AgentWeight{Agent: "x", Skills: 3, IgnoredSkills: 1, AlwaysTokens: 120, Approximate: true,
		Unmeasured: 1, Indeterminate: 2, ProjectSkills: 2, ProjectUnmeasured: 2}
	none := app.AgentWeight{Agent: "y", Skills: 2, Unmeasured: 2, ConfirmedRule: true}
	name := func(id string) string { return "Agent \x1b" + id + strings.Repeat("n", 100) }
	es := checkWeightLines(t, text.WeightReportLines([]app.AgentWeight{all}, name))
	for _, want := range []string{"estimado", "≈ 120", "ignoradas: 1", "sin confirmar", "aproximado", "Sin medir", "Sin saber si las ve",
		"De proyecto, aparte: desconocido", "proveedores"} {
		if !strings.Contains(es, want) {
			t.Errorf("missing %q:\n%s", want, es)
		}
	}
	only := checkWeightLines(t, text.AgentWeightLines("Y", none))
	if !strings.Contains(only, "Siempre cargado: desconocido") || strings.Contains(only, "≈ 0") {
		t.Errorf("unknown total:\n%s", only)
	}
	unseen := checkWeightLines(t, text.AgentWeightLines("Y", app.AgentWeight{Indeterminate: 1}))
	if !strings.Contains(unseen, "Siempre cargado: desconocido") {
		t.Errorf("only indeterminate:\n%s", unseen)
	}
	english(t)
	en := checkWeightLines(t, text.WeightReportLines([]app.AgentWeight{all}, name))
	for _, want := range []string{"estimated", "ignored skills: 1", "Unconfirmed rule", "approximate", "Not measured",
		"Unknown whether", "Project, apart: unknown", "providers"} {
		if !strings.Contains(en, want) {
			t.Errorf("missing %q:\n%s", want, en)
		}
	}
}
