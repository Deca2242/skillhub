package text_test

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/insight"
)

// The labels are the ones the user approved in docs/design-v3.md 5.1 (D2).
func TestEveryThemeHasItsApprovedLabel(t *testing.T) {
	want := map[string]string{
		"design":       "Diseño e interfaz",
		"architecture": "Arquitectura",
		"code-quality": "Calidad de código",
		"testing":      "Pruebas",
		"security":     "Seguridad",
		"docs-writing": "Documentación y escritura",
		"git-workflow": "Git y flujo de trabajo",
		"devops":       "DevOps y despliegue",
		"data-ai":      "Datos e IA",
		"media":        "Multimedia",
		"agent-tools":  "Herramientas del agente",
		"research":     "Investigación",
		"other":        "Otra",
	}
	themes := insight.Themes()
	if len(themes) != len(want) {
		t.Fatalf("insight has %d themes, the approved list has %d", len(themes), len(want))
	}
	for _, th := range themes {
		if got := text.ThemeLabel(th.ID); got != want[th.ID] {
			t.Errorf("ThemeLabel(%q) = %q, want %q", th.ID, got, want[th.ID])
		}
	}
}

func TestAnUnknownThemeShowsItsID(t *testing.T) {
	if got := text.ThemeLabel("made-up"); got != "made-up" {
		t.Errorf("ThemeLabel(made-up) = %q, want the id itself", got)
	}
}
