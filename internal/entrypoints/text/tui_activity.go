package text

import (
	"fmt"
	"time"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// Activity block headings in the Skills panel and full skill detail view.
var (
	TUIActivityHeader = "Actividad en skillhub:"
	TUIActivityNone   = "Actividad en skillhub: sin actividad registrada"
)

var v1ActivityDid = map[domain.HistoryAction]string{
	domain.ActionApplied:   "Actualización aplicada",
	domain.ActionUndone:    "Actualización deshecha",
	domain.ActionSkipped:   "Actualización omitida",
	domain.ActionFailed:    "Falló la actualización",
	domain.ActionRecovered: "Actualización recuperada",
}

var v2ActivityDid = map[string]string{
	string(app.ActionDisable):   "Desactivada",
	string(app.ActionEnable):    "Activada",
	string(app.ActionUnlink):    "Quitada de un agente",
	string(app.ActionLink):      "Añadida a un agente",
	string(app.ActionRemove):    "Eliminada",
	string(app.ActionInstall):   "Instalada",
	string(app.ActionReinstall): "Reinstalada",
	string(app.ActionCopy):      "Copiada a un proyecto",
	string(app.ActionAdoptOff):  "Desactivada desde OFF/",
	"adopt_off":                 "Desactivada desde OFF/",
}

// TUIActivityLine formats one skill activity entry with its relative date.
func TUIActivityLine(e app.ActivityEntry, now time.Time) string {
	return "  • " + activityWhat(e) + " — " + TUIAgo(e.At, now)
}

func activityWhat(e app.ActivityEntry) string {
	if !e.V2 {
		if s, ok := v1ActivityDid[e.Action]; ok {
			return s
		}
		return HistoryAction(e.Action)
	}
	switch e.Action {
	case domain.ActionFailed:
		if label := activityActionLabel(e.Operation.Action); label != "" {
			return fmt.Sprintf(tr("Falló «%s»", "Failed «%s»"), label)
		}
		return tr("Falló la operación", "Operation failed")
	case domain.ActionRecovered:
		return tr("Operación recuperada", "Operation recovered")
	}
	if e.Operation.Undo {
		if label := activityActionLabel(e.Operation.Action); label != "" {
			return fmt.Sprintf(tr("Deshiciste «%s»", "You undid «%s»"), label)
		}
		return tr("Operación deshecha", "Operation undone")
	}
	if s, ok := v2ActivityDid[e.Operation.Action]; ok {
		return s
	}
	if r, ok := plainRepairs[e.Operation.Action]; ok {
		return tr("Reparada: ", "Repaired: ") + lowerFirst(r)
	}
	return tr("Operación aplicada", "Operation applied")
}

func activityActionLabel(action string) string {
	if action == "" {
		return ""
	}
	if r, ok := plainRepairs[action]; ok {
		return lowerFirst(r)
	}
	if name, ok := plainActions[action]; ok {
		return name
	}
	return SafeLine(action)
}
