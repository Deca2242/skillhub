package text

import (
	"fmt"
	"time"

	"github.com/Deca2242/skillhub/internal/app"
)

// TUIUpdatesNeverChecked is shown on the Actualizaciones tab when no
// successful check has ever completed.
var TUIUpdatesNeverChecked = "Todavía no se revisó si hay actualizaciones. Pulsa r para revisar ahora."

// TUIUpdatesNoChanges tells that no updates are pending since the last
// successful check at lastCheck, seen at now.
func TUIUpdatesNoChanges(lastCheck, now time.Time) string {
	return fmt.Sprintf(tr("No hay cambios desde la última revisión (%s).", "No changes since the last check (%s)."), TUIAgo(lastCheck, now))
}

// TUIUpdatesUnchecked formats the skills that could not be checked for
// updates in plain Spanish, seen at now.
func TUIUpdatesUnchecked(items []app.UncheckedSkill, now time.Time) []string {
	if len(items) == 0 {
		return nil
	}
	lines := make([]string, 0, len(items)+1)
	lines = append(lines, tr("No se pudieron revisar:", "These could not be checked:"))
	for _, item := range items {
		lines = append(lines, uncheckedLine(item, now))
	}
	return lines
}

func uncheckedLine(item app.UncheckedSkill, now time.Time) string {
	name := SafeLine(item.Name)
	switch item.Reason {
	case app.UncheckedWebSource:
		return fmt.Sprintf(tr("• %s — sin seguimiento (instalada desde un sitio web)", "• %s — not tracked (installed from a website)"), name)
	case app.UncheckedUntrackedOrigin:
		return fmt.Sprintf(tr("• %s — sin seguimiento (origen fuera de GitHub)", "• %s — not tracked (source outside GitHub)"), name)
	case app.UncheckedNoOrigin:
		return fmt.Sprintf(tr("• %s — no revisable (sin origen registrado)", "• %s — cannot be checked (no source recorded)"), name)
	case app.UncheckedCheckFailed:
		if !item.CheckedAt.IsZero() {
			return fmt.Sprintf(tr("• %s — falló la revisión (%s)", "• %s — check failed (%s)"), name, TUIAgo(item.CheckedAt, now))
		}
		return fmt.Sprintf(tr("• %s — falló la revisión", "• %s — check failed"), name)
	default:
		return fmt.Sprintf(tr("• %s — no revisable", "• %s — cannot be checked"), name)
	}
}
