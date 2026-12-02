package text

import (
	"fmt"

	"github.com/Deca2242/skillhub/internal/app"
)

// The screen «Copiar skills a este proyecto» (docs/design-v3.md 6.3): p on the
// Install tab, inside a project. It asks for the origin, lists what it offers
// by theme and plans what the user marks; the plan is confirmed as every other.
var (
	TUICopyOriginPrompt = "Ruta del proyecto de origen: "
	TUICopyOriginHelp   = "Escribe la ruta de otro proyecto (puede empezar por ~/ o ser relativa a este). Pulsa tab para elegir tus skills globales."
	TUICopyNeedOne      = "Marca al menos una skill con la barra espaciadora."
	TUICopyNone         = "Este origen no ofrece skills."
	TUICopyLoading      = "Leyendo el origen…"
	TUICopyNotHere      = "Copiar necesita un proyecto: abre skillhub desde la carpeta del proyecto al que quieres llevar las skills."
	TUIKeysCopyOrigin   = "enter ver lo que ofrece • tab mis skills globales • esc cancelar"
	TUIKeysCopy         = "↑/↓ moverse • espacio marcar • enter ver el plan • tab cambiar de origen • esc cancelar"
	TUIKeyCopy          = "p copiar skills de otro proyecto"
	TUIHelpCopy         = "Copiar (en Instalar, dentro de un proyecto): [p] elige otro proyecto o tus skills globales; marca skills o temas con la barra espaciadora; [enter] muestra el plan y no se copia nada hasta que lo confirmes."
)

// TUICopyTitle heads the screen.
func TUICopyTitle(project string) string {
	return fmt.Sprintf(tr("Copiar skills a este proyecto (%s)", "Copy skills into this project (%s)"), SafeLine(project))
}

// TUICopyFrom is the origin line of the picker.
func TUICopyFrom(from string) string {
	return fmt.Sprintf(tr("Desde: %s   (tab: cambiar de origen)", "From: %s   (tab: change the origin)"), copyOrigin(from))
}

// TUICopyUnread says what the origin could not be read in.
func TUICopyUnread(paths []string) string {
	return fmt.Sprintf(tr("No se pudo leer, y no se ofrece: %s", "Could not be read, and is not offered: %s"), joinSafe(paths))
}

// TUICopyThemeRow is the row of a theme: box is [x], [-] or [ ].
func TUICopyThemeRow(box, theme string, n int) string {
	return fmt.Sprintf("%s %s (%d)", box, SafeLine(ThemeLabel(theme)), n)
}

// TUICopySkillRow is the row of a skill under its theme.
func TUICopySkillRow(box string, c app.CopyCandidate) string {
	return fmt.Sprintf("    %s %s%s", box, SafeLine(c.Name), CopyCandidateNote(c))
}

// TUICopyKeys are the footer keys of a mode of the copy.
func TUICopyKeys(origin bool) string {
	if origin {
		return TUIKeysCopyOrigin
	}
	return TUIKeysCopy
}
