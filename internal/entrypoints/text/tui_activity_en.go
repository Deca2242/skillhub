package text

import (
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func init() {
	bind("TUIActivityHeader", &TUIActivityHeader, "Activity in skillhub:")
	bind("TUIActivityNone", &TUIActivityNone, "Activity in skillhub: no activity recorded")

	bindMap("v1ActivityDid", v1ActivityDid, map[domain.HistoryAction]string{
		domain.ActionApplied:   "Update applied",
		domain.ActionUndone:    "Update undone",
		domain.ActionSkipped:   "Update skipped",
		domain.ActionFailed:    "Update failed",
		domain.ActionRecovered: "Update recovered",
	})
	bindMap("v2ActivityDid", v2ActivityDid, map[string]string{
		string(app.ActionDisable):   "Disabled",
		string(app.ActionEnable):    "Enabled",
		string(app.ActionUnlink):    "Removed from an agent",
		string(app.ActionLink):      "Added to an agent",
		string(app.ActionRemove):    "Removed",
		string(app.ActionInstall):   "Installed",
		string(app.ActionReinstall): "Reinstalled",
		string(app.ActionCopy):      "Copied into a project",
		string(app.ActionAdoptOff):  "Disabled from OFF/",
		"adopt_off":                 "Disabled from OFF/",
	})
}
