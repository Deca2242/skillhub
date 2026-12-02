package text

import "github.com/Deca2242/skillhub/internal/shared/domain"

func init() {
	// "1 Skills" is the same word in both languages: it is declared as derived
	// so the catalog tests see it as handled.
	bindDerived("TUITabSkills", &TUITabSkills, func() string { return "1 Skills" })
	bind("TUITabUpdates", &TUITabUpdates, "2 Updates")
	bind("TUITabInstall", &TUITabInstall, "3 Install")
	bind("TUITabHealth", &TUITabHealth, "4 Health")
	bind("TUIHeaderShortcuts", &TUIHeaderShortcuts, "h history • c settings")
	bind("TUIHeaderShortcutsCompact", &TUIHeaderShortcutsCompact, "h hist • c set")
	bind("TUIKeySkillDocument", &TUIKeySkillDocument, "v view SKILL.md")
	bind("TUIKeySettingsChangeSpace", &TUIKeySettingsChangeSpace, "enter/space change")
	bind("TUICancelled", &TUICancelled, "Operation cancelled.")
	bind("TUIWaitToQuit", &TUIWaitToQuit, "An operation is in progress; wait for it to finish before quitting.")
	bind("TUITitleHistory", &TUITitleHistory, "History")
	bind("TUITitleSettings", &TUITitleSettings, "Settings")

	bindMap("filterNames", filterNames, map[SkillFilter]string{
		FilterActive:   "enabled",
		FilterDisabled: "disabled",
		FilterProblems: "with problems",
		FilterUpdates:  "with update",
		FilterIgnored:  "ignored",
	})

	bind("TUISkillsNoneShown", &TUISkillsNoneShown, "No skill matches the filter. Press f or g to change it.")

	bind("TUIAgentFilterQuestion", &TUIAgentFilterQuestion, "Which agent do you want to see?")
	bind("TUIAgentFilterAll", &TUIAgentFilterAll, "All agents")
	bind("TUIAgentFilterHint", &TUIAgentFilterHint, "Shows only the skills that agent sees.")
	bind("TUIKeysAgentFilter", &TUIKeysAgentFilter, "↑/↓ choose • enter view • m compare • esc back")
	bind("TUIKeysChecks", &TUIKeysChecks, "↑/↓ choose • space mark • enter confirm • esc cancel")
	bind("TUIChecksFixed", &TUIChecksFixed, "(cannot be changed now)")
	bind("TUIChecksNone", &TUIChecksNone, "You did not change any agent; nothing was done.")
	bind("TUIChecksEmpty", &TUIChecksEmpty, "There are no agents that need a link.")
	bind("TUIChecksReading", &TUIChecksReading, "Reading which agents it is in...")
	bind("TUIChainLeft", &TUIChainLeft, "The other agent changes were not applied either.")
	bind("TUIChainStale", &TUIChainStale,
		"You left the screen: the other agent changes were not planned. Choose them again with [l].")
	bind("TUIActionAgents", &TUIActionAgents, "[l] Choose agents")
	bind("TUIKeyAgents", &TUIKeyAgents, "l choose agents")
	bind("TUIKeyFind", &TUIKeyFind, "/ search")
	bind("TUIKeyStates", &TUIKeyStates, "f filter")
	bind("TUIKeyByAgent", &TUIKeyByAgent, "g view by agent")

	bind("TUIChecksInstall", &TUIChecksInstall,
		"Mark the agents where it will be available. The ones detected on your machine are suggested: it is a suggestion, never a permission.")

	bind("TUIUndoKey", &TUIUndoKey, "[z] undo")
	bind("TUIZNothing", &TUIZNothing,
		"You have not applied anything yet in this session that z can undo. Earlier operations are in History (h).")
	bind("TUIZUndone", &TUIZUndone,
		"The last thing was an undo, and an undo cannot be undone. You can repeat the operation.")
	bind("TUIZApplyAll", &TUIZApplyAll,
		"Apply all did several operations: undo each one from History (h).")

	bindMap("riskNames", riskNames, map[Risk]string{RiskLow: "● low", RiskMedium: "▲ medium", RiskReview: "◆ review"})
	bindMap("riskOf", riskOf, map[domain.Label]struct {
		level Risk
		why   string
	}{
		domain.LabelTextOnly:        {RiskLow, "changes the instructions the agent reads"},
		domain.LabelTouchesScripts:  {RiskMedium, "changes a script the agent could run"},
		domain.LabelNonTextFiles:    {RiskMedium, "brings binaries or other non-text files that cannot be read here"},
		domain.LabelLocallyModified: {RiskMedium, "replaces an edit of yours, which is kept in a copy"},
		domain.LabelModeChange:      {RiskReview, "changes which files can be run"},
		domain.LabelNewPermissions:  {RiskReview, "gives the agent new permissions to run tools"},
		domain.LabelSuspiciousText:  {RiskReview, "brings suspicious text or web addresses worth reading first"},
	})

	bind("TUIGuideRecommended", &TUIGuideRecommended, "Recommended: ")
	bind("TUIGuideUpdate", &TUIGuideUpdate, "There is a new version from its author.")
	bind("TUIGuideManual", &TUIGuideManual, "Manual install: skillhub does not manage or update it.")
	bind("TUIGuideUnmgd", &TUIGuideUnmgd, "skillhub does not manage it yet.")
	bind("TUIGuideProbs", &TUIGuideProbs, "It has a problem to review.")
	bind("TUIActionSeeUpdate", &TUIActionSeeUpdate, "[2] See the update")
	bind("TUIActionSeeHealth", &TUIActionSeeHealth, "[4] See it in Health")
	bind("TUIKeySeeUpdate", &TUIKeySeeUpdate, "2 see the update")
	bind("TUIKeySeeHealth", &TUIKeySeeHealth, "4 see it in Health")

	bind("TUIIgnoredNone", &TUIIgnoredNone, "none")
	bind("TUIIgnoredEmpty", &TUIIgnoredEmpty,
		"You are not ignoring any skill. To ignore one, select it in Skills and press x.")
	bind("TUIIgnoredQuestion", &TUIIgnoredQuestion, "Which skills do you keep ignoring?")
	bind("TUIIgnoredHint", &TUIIgnoredHint,
		"Uncheck the ones you want to see again in Skills. Only your settings change: no skill file is touched.")
	bind("TUIIgnoredNoSkill", &TUIIgnoredNoSkill, "(no skill has that name)")
	bind("TUIIgnoredNoChange", &TUIIgnoredNoChange, "You did not uncheck any; nothing was done.")
	bind("TUIIgnoredKeptComma", &TUIIgnoredKeptComma,
		"One of the skills you keep ignoring has a comma in its name; change the list in settings.toml.")
}
