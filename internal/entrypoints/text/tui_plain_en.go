package text

import (
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func init() {
	bind("TUIConfirmKeys", &TUIConfirmKeys, "[y] Yes  [n] No  [v] Show details")
	bind("TUIConfirmKeysHide", &TUIConfirmKeysHide, "[y] Yes  [n] No  [v] Hide details")
	bind("TUIConfirmKeysApprove", &TUIConfirmKeysApprove, "[a] Approve warnings  [n] No  [v] Show details")
	bind("TUIConfirmKeysApproveHide", &TUIConfirmKeysApproveHide, "[a] Approve warnings  [n] No  [v] Hide details")
	bind("TUIDetailsHelp", &TUIDetailsHelp, "Technical detail: ↑/↓ scroll • v hide details")

	bind("TUIRowUpToDate", &TUIRowUpToDate, "up to date")
	bind("TUIRowUnchecked", &TUIRowUnchecked, "not checked")
	bind("TUIRowUpdate", &TUIRowUpdate, "update")
	bind("TUIRowDisabled", &TUIRowDisabled, "disabled")
	bind("TUIRowProvider", &TUIRowProvider, "provider")
	bind("TUIRowUnmanaged", &TUIRowUnmanaged, "unmanaged")
	bind("TUIRowIgnored", &TUIRowIgnored, "ignored")

	bindMap("rowIssues", rowIssues, map[domain.Issue]string{
		domain.IssueLocallyModified:   "modified",
		domain.IssueDuplicate:         "duplicate",
		domain.IssueDivergentCopy:     "different copy",
		domain.IssueBrokenLink:        "broken link",
		domain.IssueUntrackedBranch:   "not tracked",
		domain.IssueInterruptedUpdate: "half done",
		domain.IssueRemovedUpstream:   "gone upstream",
	})

	bind("TUIPanelNoDescription", &TUIPanelNoDescription, "No description.")
	bind("TUIPanelNowhere", &TUIPanelNowhere, "no agent")
	bind("TUIPanelNoOrigin", &TUIPanelNoOrigin, "copied by hand, no source recorded")
	bind("TUIPanelDisabledBy", &TUIPanelDisabledBy, "disabled with skillhub")
	bind("TUIPanelUnmanaged", &TUIPanelUnmanaged, "skillhub does not manage it: review it in Health (4).")
	bind("TUIPanelIgnored", &TUIPanelIgnored, "Ignored: skillhub does not show or check it.")

	bind("TUIActionDisable", &TUIActionDisable, "[d] Disable")
	bind("TUIActionRemove", &TUIActionRemove, "[e] Remove")
	bind("TUIActionRemoveComplete", &TUIActionRemoveComplete, "[e] Remove completely")
	bind("TUIActionEnable", &TUIActionEnable, "[a] Enable")
	bind("TUIActionDetail", &TUIActionDetail, "[enter] See all")
	bind("TUIActionAdoptOff", &TUIActionAdoptOff, "[o] Disable for real")
	bind("TUIActionFixLink", &TUIActionFixLink, "[p] Fix the broken link")
	bind("TUIActionDoctor", &TUIActionDoctor, "[4] See in Health")
	bind("TUIActionIgnore", &TUIActionIgnore, "[x] Ignore")
	bind("TUIActionUnignore", &TUIActionUnignore, "[x] Stop ignoring")

	bind("TUIKeyDisable", &TUIKeyDisable, "d disable")
	bind("TUIKeyRemove", &TUIKeyRemove, "e remove")
	bind("TUIKeyRemoveComplete", &TUIKeyRemoveComplete, "e remove completely")
	bind("TUIKeyEnable", &TUIKeyEnable, "a enable")
	bind("TUIKeyDetail", &TUIKeyDetail, "enter see all")
	bind("TUIKeyIgnore", &TUIKeyIgnore, "x ignore")
	bind("TUIKeyUnignore", &TUIKeyUnignore, "x stop ignoring")
	bind("TUIKeyAdoptOff", &TUIKeyAdoptOff, "o disable for real")
	bind("TUIKeyFixLink", &TUIKeyFixLink, "p fix the broken link")
	bind("TUIKeyDoctor", &TUIKeyDoctor, "4 see in Health")
	bind("TUIKeyHelp", &TUIKeyHelp, "? help")
	bind("TUIKeyQuit", &TUIKeyQuit, "q quit")

	bind("TUINotOff", &TUINotOff, "«Disable for real» [o] only works for skills turned off by hand in OFF/.")
	bind("TUINoBrokenLink", &TUINoBrokenLink, "This skill has no broken links to fix.")
	bind("TUIFixInDoctor", &TUIFixInDoctor, "The broken links of this skill are fixed from Health (4), one by one.")
	bind("TUIFixWithOff", &TUIFixWithOff, "The broken links of this skill are deleted with «Disable for real» [o].")

	bindMap("plainIssues", plainIssues, map[domain.Issue]string{
		domain.IssueLocallyModified:   "It has changes of yours that are not in its source.",
		domain.IssueDuplicate:         "There is another copy with the same name.",
		domain.IssueDivergentCopy:     "One of its copies is different from the others.",
		domain.IssueBrokenLink:        "It has a link that leads nowhere.",
		domain.IssueUntrackedBranch:   "Its git clone does not follow any remote branch.",
		domain.IssueInterruptedUpdate: "An update was left half done.",
		domain.IssueRemovedUpstream:   "It no longer exists in its source repository.",
	})
	bindMap("plainStates", plainStates, map[domain.State]string{
		domain.StateUpdateAvailable: "There is an update: see it in Updates (2).",
		domain.StateCheckFailed:     "The last update check failed.",
		domain.StateNoOrigin:        "It has no recorded source: skillhub cannot update it.",
		domain.StateMissing:         "Its folder is missing.",
	})

	bind("undoFromHistory", &undoFromHistory, "Undo it with z right away, or from History (h).")
	bind("reloadThose", &reloadThose, "Afterwards, reload the skills in those agents.")

	bindMap("plainRepairs", plainRepairs, map[string]string{
		"delete_link":     "Delete the link that leads nowhere",
		"repoint_link":    "Make the link point to the right skill",
		"enable_and_link": "Enable the skill and link it again",
		"adopt_off":       "Disable the skills in OFF/ with skillhub",
		"adopt":           "Move the skill under skillhub management",
		"park_entry":      "Disable the record of a skill with no folder",
		"reinstall":       "Reinstall the skill from its source",
	})
	bindMap("plainActions", plainActions, map[string]string{
		string(app.ActionDisable):      "disable",
		string(app.ActionEnable):       "enable",
		string(app.ActionUnlink):       "remove from an agent",
		string(app.ActionLink):         "add to an agent",
		string(app.ActionAdoptOff):     "disable the skills in OFF/",
		string(app.ActionRemove):       "remove",
		string(app.ActionInstall):      "install",
		string(app.ActionReinstall):    "reinstall",
		string(app.ActionRepair):       "repair",
		string(app.ActionCopy):         "copy skills into the project",
		string(app.ActionInstallBatch): "install",
	})

	bind("TUIUpdateShortBlocked", &TUIUpdateShortBlocked, "blocked")
	bind("TUIUpdateActionView", &TUIUpdateActionView, "[enter] See changes")
	bind("TUIUpdateActionApply", &TUIUpdateActionApply, "[a] Apply this one")
	bind("TUIUpdateActionSkip", &TUIUpdateActionSkip, "[o] Skip this version")
	bind("TUIUpdateActionAll", &TUIUpdateActionAll, "[t] Apply all")
	bind("TUIKeyView", &TUIKeyView, "enter see changes")
	bind("TUIKeyApply", &TUIKeyApply, "a apply this one")
	bind("TUIKeySkip", &TUIKeySkip, "o skip this version")
	bind("TUIKeyApplyAll", &TUIKeyApplyAll, "t apply all")
	bind("TUIKeyCheck", &TUIKeyCheck, "r check now")
	bind("TUIUpdateModifiedNote", &TUIUpdateModifiedNote,
		"It has changes of yours: apply it alone; when applied they are saved in a permanent copy.")

	bindMap("riskShort", riskShort, map[domain.Label]string{
		domain.LabelTouchesScripts: "scripts",
		domain.LabelNewPermissions: "permissions",
		domain.LabelSuspiciousText: "review text",
		domain.LabelNonTextFiles:   "other files",
		domain.LabelModeChange:     "executables",
	})
	bindMap("plainLabels", plainLabels, map[domain.Label]string{
		domain.LabelTextOnly:        "changes text only",
		domain.LabelTouchesScripts:  "adds or changes scripts the agent can run",
		domain.LabelNewPermissions:  "asks for new permissions for the agent",
		domain.LabelSuspiciousText:  "brings web addresses or text worth reviewing",
		domain.LabelNonTextFiles:    "brings files that are not text",
		domain.LabelModeChange:      "changes which files can be run",
		domain.LabelLocallyModified: "replaces changes of yours, which are kept in a copy",
	})

	bind("TUIExcludedModified", &TUIExcludedModified, "it has changes of yours: apply it alone")
	bind("TUIExcludedBlocked", &TUIExcludedBlocked, "blocked: %s")

	bind("TUIHistoryUndoable", &TUIHistoryUndoable, "can be undone [u]")
	bind("TUIHistoryActionUndo", &TUIHistoryActionUndo, "[u] Undo")
	bind("TUIKeyUndo", &TUIKeyUndo, "u undo")
	bind("TUIHistoryNoSkill", &TUIHistoryNoSkill, "a skill")
	bind("TUIHistoryRecoveredV2", &TUIHistoryRecoveredV2, "An interrupted operation was recovered")
	bind("TUIHistoryFailedV2", &TUIHistoryFailedV2, "An operation failed")

	bindMap("updateDid", updateDid, map[domain.HistoryAction]string{
		domain.ActionApplied:   "You updated %s",
		domain.ActionUndone:    "You undid the update of %s",
		domain.ActionSkipped:   "You skipped a version of %s",
		domain.ActionFailed:    "The update of %s failed",
		domain.ActionRecovered: "An interrupted update of %s was recovered",
	})
	bindMap("operationDid", operationDid, map[string]string{
		string(app.ActionDisable):   "You disabled %s",
		string(app.ActionEnable):    "You enabled %s",
		string(app.ActionUnlink):    "You removed %s from an agent",
		string(app.ActionLink):      "You added %s to an agent",
		string(app.ActionRemove):    "You removed %s",
		string(app.ActionInstall):   "You installed %s",
		string(app.ActionReinstall): "You reinstalled %s",
		string(app.ActionCopy):      "You copied %s into a project",
	})

	bind("TUIInstallIntro", &TUIInstallIntro,
		"Install a skill from GitHub or from a website, in four steps:\n\n"+
			"(1) Where it comes from: you type its source, for example owner/repo or https://site.\n"+
			"(2) Review what it brings: you see its files and what each change does, before installing anything.\n"+
			"(3) Choose the agents: you mark which ones it is available in.\n"+
			"(4) Confirm: you read the summary and answer yes or no. Undo it with z right away, or from History (h).\n\n"+
			"Press enter to start.")
	bind("TUIInstallSourceHelp", &TUIInstallSourceHelp,
		"Type where it comes from. From GitHub: owner/repo, owner/repo@skill, owner/repo/path or the URL github.com/o/r/tree/ref/path. From a website that publishes skills: https://site, https://site/path or https://site@skill. From another machine: the path of its npx skills lock, starting with /, ~/, ./ or ../.")
	bindSlice("installSteps", &installSteps,
		[]string{"where it comes from", "review what it brings", "choose the agents", "confirm"})

	bindMap("findingGroups", findingGroups, map[string]findingGroup{
		"broken_link": {"Broken links", "broken link", "broken links",
			"agents that point to a skill that no longer exists", "delete the link"},
		"link_cycle": {"Link cycles", "link cycle", "link cycles",
			"links that point to each other and lead to no skill", "none, skillhub only reports it"},
		"link_outside_roots": {"Links to other folders", "link to another folder", "links to other folders",
			"links that lead outside the known skill folders", "none, skillhub does not follow them"},
		"identical_copies": {"Identical copies", "identically copied skill", "identically copied skills",
			"the same skill is in several places, with the same content", "keep a single copy and link the others"},
		"no_canonical": {"Copies without original", "skill without original", "skills without original",
			"they are copied into several agents, but not in the skillhub store", "choose the copy to keep and link the others"},
		"unmanaged_skill": {"Unmanaged skills", "unmanaged skill", "unmanaged skills",
			"copied by hand, outside the skillhub store", "move it under skillhub management"},
		"lock_entry_without_folder": {"Records without folder", "record without folder", "records without folder",
			"npx skills remembers a skill whose folder is gone", "reinstall it or disable its record"},
		"lock_name_mismatch": {"Different names", "different name", "different names",
			"the name npx skills keeps does not match the skill's name", "none, skillhub only reports it"},
		"parked_but_visible": {"Turned off but visible", "skill turned off but visible", "skills turned off but visible",
			"they are in OFF/, but some agent still sees them", "disable them with skillhub"},
		"homonyms": {"Repeated names", "skill with a repeated name", "skills with a repeated name",
			"different skills with the same name", "none, skillhub never merges them by name"},
		"missing_in_project": {"Missing from the project", "skill missing from the project", "skills missing from the project",
			"the project's skills-lock.json records them, but their folder is not there", "install them in the project or copy them from your globals"},
	})

	bind("TUIDoctorActionRepair", &TUIDoctorActionRepair, "[enter] See how to repair it")
	bind("TUIKeyRepair", &TUIKeyRepair, "enter see how to repair it")
	bind("TUIDoctorAgents", &TUIDoctorAgents, "Agents: ")
	bind("TUIDoctorWhere", &TUIDoctorWhere, "Where:")
	bind("TUIRepairsQuestion", &TUIRepairsQuestion, "How do I repair it?")
	bind("TUIChooseCanon", &TUIChooseCanon, "Choose which copy stays as the original; the others are kept.")

	bind("TUISettingInterval", &TUISettingInterval,
		"How often to look for new versions of your skills (minimum 15 minutes).")
	bind("TUISettingNotifications", &TUISettingNotifications,
		"Notifies on the desktop when there are new versions; it never installs anything.")
	bind("TUISettingIgnore", &TUISettingIgnore,
		"Ignoring a skill (x in Skills) hides the skill from skillhub; your agents keep using it. With enter you choose which ones to stop ignoring.")
	bind("TUISettingBackground", &TUISettingBackground,
		"Checks even when skillhub is closed; it never applies anything. It is enabled with the command below.")
	bind("TUIKeySettingsMove", &TUIKeySettingsMove, "↑/↓ choose")
	bind("TUIKeySettingsChange", &TUIKeySettingsChange, "enter change")
	bind("TUIStatusCheckDoneWithUnread", &TUIStatusCheckDoneWithUnread, "Review finished; some places could not be read.")
	bind("TUIStatusCheckDoneWithErrorsAndUnread", &TUIStatusCheckDoneWithErrorsAndUnread, "Review finished with errors on some target; some places could not be read.")

	bind("TUIKeyHelpQuit", &TUIKeyHelpQuit, "? help • q quit")
	bind("TUIConfirmFooter", &TUIConfirmFooter, "esc no • ↑/↓ scroll the detail")
	// "esc no" reads the same in both languages: declared as derived so the
	// catalog tests see it as handled.
	bindDerived("TUIConfirmFooterShort", &TUIConfirmFooterShort, func() string { return "esc no" })
	bind("TUIKeysChoose", &TUIKeysChoose, "↑/↓ choose • enter accept • esc back")
	bind("TUIKeysInstallRun", &TUIKeysInstallRun, "enter continue • esc cancel")

	bind("TUIKeysDiff", &TUIKeysDiff, "↑/↓ scroll • a apply this one • o skip this version • esc back")
	bind("TUIKeysDiffSplit", &TUIKeysDiffSplit,
		"↑/↓ scroll • v switch view • a apply this one • o skip this version • esc back")
	bind("TUIKeysDiffBlocked", &TUIKeysDiffBlocked, "↑/↓ scroll • esc back")
	bind("TUIKeysDiffBlockedSplit", &TUIKeysDiffBlockedSplit, "↑/↓ scroll • v switch view • esc back")
	bind("TUINotesCut", &TUINotesCut, "… (make the window larger to see the rest)")
	bind("TUIKeysSkillDetailBack", &TUIKeysSkillDetailBack, "enter/esc back")
	bind("TUIProjectWord", &TUIProjectWord, "project")
	bind("TUIKeysInstallStart", &TUIKeysInstallStart, "enter start • r check now • ? help • q quit")
}
