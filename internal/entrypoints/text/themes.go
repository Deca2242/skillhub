package text

// themeLabels are the Spanish labels of the themes of internal/insight, as
// the user approved them (docs/design-v3.md 5.1, D2).
var themeLabels = map[string]string{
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

// ThemeLabel returns the label the interface shows for a theme id; an
// unknown id is shown as it is.
func ThemeLabel(id string) string {
	if label, ok := themeLabels[id]; ok {
		return label
	}
	return id
}
