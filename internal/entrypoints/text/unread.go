package text

import (
	"fmt"
	"strings"

	"github.com/Deca2242/skillhub/internal/app"
)

// UnreadNote says what an incomplete reading means, under the warnings in the
// CLI and in the TUI: what was read is shown, and nothing that depends on what
// was not is offered (docs/design-v3.md, rule R6).
var UnreadNote = "Se muestra lo que sí se leyó. Mientras tanto no hay acciones que dependan de lo que no se pudo leer."

// TUIUnreadNoActions is the status when a key asks for an action that is not
// offered because something could not be read.
var TUIUnreadNoActions = "No hay acciones disponibles mientras no se pueda leer todo: mira el aviso de arriba y revisa esa ruta."

// TUIUnreadMore is the line that stands for the warnings the header leaves out.
func TUIUnreadMore(n int) string { return fmt.Sprintf(tr("… y %d más", "… and %d more"), n) }

// UnreadWarning is the line for one directory or entry that could not be read.
func UnreadWarning(w app.ReadWarning) string {
	if w.Vanished {
		return fmt.Sprintf(tr("No se pudo leer %s: desapareció mientras se leía.", "Could not read %s: it disappeared while it was being read."), SafeLine(w.Path))
	}
	if w.Cause != "" {
		return fmt.Sprintf(tr("No se pudo leer %s: %s.", "Could not read %s: %s."), SafeLine(w.Path), SafeLine(w.Cause))
	}
	return fmt.Sprintf(tr("No se pudo leer %s.", "Could not read %s."), SafeLine(w.Path))
}

// unreadRefusal is the message of a refusal because something could not be
// read.
func unreadRefusal(_ app.Request, related []string) string {
	if len(related) == 0 {
		return tr("no se pudo leer parte de lo que la operación necesita revisar; no se cambió nada",
			"part of what the operation needs to review could not be read; nothing was changed")
	}
	return fmt.Sprintf(tr("No se pudo leer %s: la operación depende de lo que hay ahí y no se cambió nada. Revisa esa ruta y vuelve a intentarlo",
		"Could not read %s: the operation depends on what is there and nothing was changed. Check that path and try again"),
		strings.Join(related, ", "))
}
