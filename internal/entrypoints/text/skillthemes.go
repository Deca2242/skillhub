package text

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// Help and messages of skills list, the skills by theme in the command line
// (docs/design-v3.md 5.6), in neutral Spanish (S11).
var (
	SkillsListUse   = "list [--by-theme] [--theme <id>] [--sort weight]"
	SkillsListShort = "Lista las skills con lo que hace cada una, y opcionalmente por tema"
	SkillsListLong  = "Lista las skills instaladas con una línea que dice para qué sirve cada una. Solo lee: no cambia nada.\n\nCon --by-theme las agrupa por tema, como la pestaña Skills: primero los temas con más skills y «Otra» al final. Una skill con dos temas aparece en los dos. Con --theme <id> deja solo las skills de ese tema; <id> es uno de los temas que lista el error de un id desconocido (por ejemplo design, security o testing). Los dos se pueden combinar."

	FlagByTheme = "agrupa las skills por tema"
	FlagTheme   = "deja solo las skills del tema `id`"

	// SkillsListHeader heads the plain list: the skill, its state and what it
	// is for.
	SkillsListHeader = "NOMBRE\tESTADO\tPARA QUÉ SIRVE\n"
)

// UnknownTheme is the error for a theme id that is not in the fixed list; it
// names the valid ones.
func UnknownTheme(id string, valid []string) string {
	return fmt.Sprintf(tr("El tema %q no existe. Los temas son: %s.", "The theme %q does not exist. The themes are: %s."), SafeLine(id), strings.Join(valid, ", "))
}

// CLIThemeHeader heads a theme of skills list --by-theme.
func CLIThemeHeader(theme string, n int) string {
	return fmt.Sprintf("%s (%d)", ThemeLabel(theme), n)
}

// Help and messages of skills themes, the correction of the themes of a skill
// (docs/design-v3.md 5.5).
var (
	SkillsThemesUse   = "themes <skill> (--set <temas> | --auto)"
	SkillsThemesShort = "Corrige los temas de una skill, o vuelve a los temas automáticos"
	SkillsThemesLong  = "Cambia en qué temas aparece una skill. Tu elección manda siempre: sigue valiendo aunque la skill se actualice o cambien las reglas automáticas (si la skill cambió desde que la guardaste, se muestra «puede estar desactualizado»).\n\nCon --set pasas los ids de los temas separados por comas, por ejemplo --set design,security; debe haber al menos uno. Con --auto borras tu corrección y la skill vuelve a los temas automáticos. Los ids son los de la lista de temas; un id desconocido da un error que los lista.\n\nSolo escribe el estado propio de skillhub (insights.json): no toca la carpeta de la skill ni ningún lock."

	FlagSetThemes  = "temas de la skill, ids separados por comas (por ejemplo `design,security`)"
	FlagAutoThemes = "vuelve a los temas automáticos"

	// ThemesNeedChoice is the error of skills themes with neither --set nor --auto.
	ThemesNeedChoice = "Indica los temas con --set <ids> (por ejemplo --set design,security) o usa --auto para volver a los temas automáticos."
	// ThemesBothFlags is the error of --set together with --auto.
	ThemesBothFlags = "Usa --set o --auto, no los dos a la vez."
	// ThemesNeedOne is the error of --set with no theme: nothing is saved.
	ThemesNeedOne = "Indica al menos un tema: una skill no puede quedar sin temas."
	// ThemesDisabledSkill is the error for a skill whose folder is not in view.
	ThemesDisabledSkill = "No se pueden corregir los temas de una skill desactivada con skillhub: actívala primero."
)

// ThemesSet confirms a correction: the skill and the labels of its themes.
func ThemesSet(skill string, themes []string) string {
	return fmt.Sprintf(tr("Los temas de %s ahora son: %s.\n", "The themes of %s are now: %s.\n"), SafeLine(skill), joinThemeLabels(themes))
}

// ThemesAuto confirms the return to the automatic themes, and says which ones.
func ThemesAuto(skill string, themes []string) string {
	return fmt.Sprintf(tr("%s vuelve a los temas automáticos: %s.\n", "%s goes back to the automatic themes: %s.\n"), SafeLine(skill), joinThemeLabels(themes))
}

func joinThemeLabels(themes []string) string {
	labels := make([]string, len(themes))
	for i, th := range themes {
		labels[i] = ThemeLabel(th)
	}
	return strings.Join(labels, ", ")
}

// InsightsProblemWarning tells, on the error output, that insights.json cannot
// be used and that the themes shown are the automatic ones. detail is the
// error text, which holds the path.
func InsightsProblemWarning(corrupt bool, detail string) string {
	return fmt.Sprintf(tr("Aviso: %s; se muestran los temas automáticos. (%s)\n", "Warning: %s; the automatic themes are shown. (%s)\n"), InsightsProblemReason(corrupt), SafeLine(detail))
}

// InsightsProblemReason says what is wrong with insights.json.
func InsightsProblemReason(corrupt bool) string {
	if corrupt {
		return tr("insights.json está dañado", "insights.json is damaged")
	}
	return tr("insights.json es de una versión que esta versión no conoce", "insights.json is from a version this version does not know")
}

// InsightsProblemRefusal is the error of a correction that cannot be saved
// because insights.json is not usable; the file is left as it is.
func InsightsProblemRefusal(corrupt bool, detail string) string {
	return fmt.Sprintf(tr("No se guardó nada: %s. Revísalo o bórralo para poder guardar. (%s)", "Nothing was saved: %s. Check it or delete it to be able to save. (%s)"), InsightsProblemReason(corrupt), SafeLine(detail))
}

// TUIInsightsProblem is the status that tells insights.json cannot be used.
func TUIInsightsProblem(err error) string {
	return tr("Aviso: ", "Warning: ") + InsightsProblemReason(errors.Is(err, ports.ErrInsightsCorrupt)) + tr("; se muestran los temas automáticos.", "; the automatic themes are shown.")
}

// TUIInsightsRefusal is the status of a correction that was not saved because
// insights.json cannot be used.
func TUIInsightsRefusal(err error) string {
	return tr("No se guardó nada: ", "Nothing was saved: ") + InsightsProblemReason(errors.Is(err, ports.ErrInsightsCorrupt)) + tr(". Revísalo o bórralo para poder guardar.", ". Check it or delete it to be able to save.")
}
