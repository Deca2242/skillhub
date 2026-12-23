package text

import (
	"fmt"
	"strings"
)

// The Skills screen by theme (docs/design-v3.md 5.4). The labels of the themes
// are in themes.go.

var (
	// TUIKeyViewAsList announces, in the themed view, the key that goes to the
	// plain list.
	TUIKeyViewAsList = "w ver como lista"
	// TUIKeyViewByTheme announces, in the list, the key that goes back to the
	// themes.
	TUIKeyViewByTheme = "w ver por temas"
	// TUIKeyFoldTheme announces the fold key while a theme header is selected.
	TUIKeyFoldTheme = "espacio plegar o desplegar"

	// TUIPanelThemeHint tells how to fold a theme when its header is selected.
	TUIPanelThemeHint = "Pulsa espacio (o enter) para plegar o desplegar este tema. Con ← lo pliegas y con → lo despliegas."
	// TUIPanelThemeFolded says a folded theme hides its skills.
	TUIPanelThemeFolded = "Este tema está plegado: sus skills no se ven en la lista."

	// TUIThemeScopeGlobal and TUIThemeScopeProject name, in the panel of a
	// theme header, the scope of its skills.
	TUIThemeScopeGlobal  = "Globales"
	TUIThemeScopeProject = "Proyecto actual"

	// TUIDetailDescriptionFormat is the description line of the full detail of
	// a skill.
	TUIDetailDescriptionFormat = "Descripción: %s\n"
)

// TUIThemeHeader is the row that heads a theme: ▾ when its skills are shown,
// ▸ when it is folded, with its label and how many skills it holds.
func TUIThemeHeader(theme string, n int, folded bool) string {
	mark := "▾"
	if folded {
		mark = "▸"
	}
	return fmt.Sprintf("%s %s (%d)", mark, ThemeLabel(theme), n)
}

// TUIPanelThemeTitle is the title of the panel of a selected theme header: the
// theme, its scope (the current project or the globals) and its skills there.
func TUIPanelThemeTitle(theme string, project bool, n int) string {
	scope := TUIThemeScopeGlobal
	if project {
		scope = TUIThemeScopeProject
	}
	return fmt.Sprintf("%s · %s · %s", ThemeLabel(theme), scope, TUISkillCount(n))
}

// TUISkillCount is «1 skill» or «n skills».
func TUISkillCount(n int) string {
	if n == 1 {
		return tr("1 skill", "1 skill")
	}
	return fmt.Sprintf(tr("%d skills", "%d skills"), n)
}

// TUIPanelPurpose is the «para qué sirve» line of the panel. purpose is third
// party text: the caller passes it through SafeLine.
func TUIPanelPurpose(purpose string) string {
	return tr("Para qué sirve: ", "What it is for: ") + purpose
}

// TUIPanelThemes names the themes of a skill: «Tema: A» or «Temas: A, B».
func TUIPanelThemes(themes []string) string {
	labels := make([]string, len(themes))
	for i, th := range themes {
		labels[i] = ThemeLabel(th)
	}
	if len(labels) == 1 {
		return tr("Tema: ", "Theme: ") + labels[0]
	}
	return tr("Temas: ", "Themes: ") + strings.Join(labels, ", ")
}

// TUIPanelTechnologies names the technologies of a skill.
func TUIPanelTechnologies(techs []string) string {
	return tr("Tecnologías: ", "Technologies: ") + strings.Join(techs, ", ")
}

// TUIPanelClassifiedBy tells where the themes and the line come from when it
// is not the automatic rules, which are the unmarked case: the source of the
// glossary is ai or user. It is "" for rules.
func TUIPanelClassifiedBy(source string) string {
	switch source {
	case "ai":
		return tr("Clasificación: resumen con IA", "Classification: AI summary")
	case "user":
		return tr("Clasificación: corregida por ti", "Classification: corrected by you")
	}
	return ""
}

// TUIStaleNote is said of a correction saved for content the skill no longer
// has.
var TUIStaleNote = "puede estar desactualizado"

// TUIPanelClassification is TUIPanelClassifiedBy with the note of a correction
// that may be out of date; "" for rules.
func TUIPanelClassification(source string, stale bool) string {
	by := TUIPanelClassifiedBy(source)
	if by != "" && stale {
		by += " (" + TUIStaleNote + ")"
	}
	return by
}

// TUIPanelFicha joins the parts of the second line of a skill's panel: its
// themes, its technologies and, when it is not automatic, where they come from.
func TUIPanelFicha(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " · ")
}

// TUIPanelOriginalDescription is the last line of the panel: the description
// the skill's author wrote, complete. It is third party text: the caller
// passes it through Safe.
func TUIPanelOriginalDescription(desc string) string {
	return tr("Descripción original: ", "Original description: ") + desc
}

// The correction of the themes of a skill (docs/design-v3.md 5.5).
var (
	// TUICorrectedMark follows the name of a skill whose themes the user
	// corrected.
	TUICorrectedMark = "✎"
	// TUIKeysEditThemes is the footer while the boxes of the themes are open.
	TUIKeysEditThemes = "↑/↓ elegir • espacio marcar • enter guardar • a volver a automático • esc cancelar"
	// TUIThemesNeedOne answers enter with no theme marked: nothing is saved.
	TUIThemesNeedOne = "Marca al menos un tema: una skill no puede quedar sin temas."
	// TUIThemesNotHere answers t on a row whose themes cannot be corrected.
	TUIThemesNotHere = "Solo se pueden corregir los temas de una skill instalada y activa."
	// TUIThemesAutoDone tells the skill is back to the automatic themes.
	TUIThemesAutoDone = "%s vuelve a los temas automáticos."
	// TUIThemesSavedDone tells the correction was saved.
	TUIThemesSavedDone = "Temas de %s guardados."
)

// TUIThemesQuestion titles the boxes of the themes of the skill name.
func TUIThemesQuestion(name string) string {
	return SafeLine(name) + tr(" · ¿En qué temas va?", " · Which themes does it belong to?")
}

// TUIThemesSaved is the status after saving a correction.
func TUIThemesSaved(name string) string { return fmt.Sprintf(TUIThemesSavedDone, SafeLine(name)) }

// TUIThemesAuto is the status after going back to the automatic themes.
func TUIThemesAuto(name string) string { return fmt.Sprintf(TUIThemesAutoDone, SafeLine(name)) }
