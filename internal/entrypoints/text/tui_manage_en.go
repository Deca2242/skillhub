package text

func init() {
	bind("TUIHelpGlobal", &TUIHelpGlobal,
		"All screens: 1-4 tabs • tab next • shift+tab previous • h history • c settings • z undo last • r check now • ? help • q quit")
	bind("TUIHelpLists", &TUIHelpLists, "Lists: ↑/↓ move • PgUp/PgDn one page • home/end start and end")
	bind("TUIHelpSkills", &TUIHelpSkills,
		"1 Skills: / search • f filter • g view by agent • w themes or list • v view SKILL.md • l choose agents • d disable • a enable • e remove • y weight")
	bind("TUIHelpSkills2", &TUIHelpSkills2,
		"1 Skills: o disable for real (OFF/) • p fix the broken link • x ignore or stop ignoring (ignored filter) • t themes • enter see all")
	bind("TUIHelpUpdates", &TUIHelpUpdates,
		"2 Updates: enter see changes • a apply this one • o skip this version • t apply all")
	bind("TUIHelpDiff", &TUIHelpDiff,
		"Changes: ↑/↓ scroll • v switch view (if you modified it) • esc back")
	bind("TUIHelpInstall", &TUIHelpInstall,
		"3 Install: enter start or continue • space mark an agent • esc cancel")
	bind("TUIHelpDoctor", &TUIHelpDoctor, "4 Health: ↑/↓ choose • enter see how to repair it")
	bind("TUIHelpHistory", &TUIHelpHistory, "History (h): u undo the chosen operation • esc back")
	bind("TUIHelpSetting", &TUIHelpSetting, "Settings (c): ↑/↓ choose • enter change • esc back")
	bind("TUIHelpPlan", &TUIHelpPlan, "Confirmation: y yes • n no • v show or hide details • esc no")
	bind("TUIHelpChoose", &TUIHelpChoose, "↑/↓ choose • enter accept • esc back")

	bind("TUIConfirmPlan", &TUIConfirmPlan, "Apply this plan? (y/n)")
	bind("TUIPlanning", &TUIPlanning, "Preparing the plan...")
	bind("TUIApplying", &TUIApplying, "Applying the plan...")
	bind("TUIResolving", &TUIResolving, "Resolving and preparing the source...")
	bind("TUISearching", &TUISearching, "Looking for findings...")
	bind("TUIReadRepairs", &TUIReadRepairs, "Reading the repairs for the finding...")
	bind("TUIReadingActions", &TUIReadingActions,
		"Reading what can be done with each skill; try again in a moment.")

	bind("TUIPromptEnable", &TUIPromptEnable, "Key of the disabled skill: ")
	bind("TUIPromptSource", &TUIPromptSource, "Source (GitHub, website or lock): ")
	bind("TUIPromptHint", &TUIPromptHint, "enter to continue, esc to cancel")

	bind("TUIInstallReview", &TUIInstallReview,
		"enter choose the agents • ↑/↓ scroll the review • esc cancel")

	bind("TUINoFindings", &TUINoFindings, "Health found nothing to report.")
	bind("TUIFindingsHint", &TUIFindingsHint,
		"Searching changes nothing: only what you choose and confirm is repaired.")

	bind("TUIColFinding", &TUIColFinding, "Finding")

	bind("TUIStaleResult", &TUIStaleResult,
		"A result arrived when you were already on another screen or in another mode; it was discarded and nothing was applied. Ask again if you still want it.")
	bind("TUIDiscardFailed", &TUIDiscardFailed,
		"Warning: the prepared copy of the install could not be deleted from ~/.agents/.skillhub/staging; nothing was installed.")
	bind("TUIHelpScroll", &TUIHelpScroll, "↑/↓ scroll the help")

	bind("TUIManagedPending", &TUIManagedPending,
		"A skill management operation is unfinished.\n"+
			"Recovering it reverts it if it never completed,\n"+
			"or finishes closing it if it had already completed.\n"+
			"The TUI never resolves it on its own.")
	bind("TUIManagedRecoverPrompt", &TUIManagedRecoverPrompt, "Press r or enter to recover it, or q to quit.")

	bind("TUIParkedEntry", &TUIParkedEntry, "parked entry")
	bind("TUIParkedOrigin", &TUIParkedOrigin, "parked")

	bind("TUIUndoHint", &TUIUndoHint,
		"In the TUI, undo it with z right away, or with u in History (h).")

	bindMap("healthRows", healthRows, map[string]string{
		"broken_link":               "broken link",
		"link_cycle":                "link cycle",
		"link_outside_roots":        "link to another folder",
		"identical_copies":          "identical copies",
		"no_canonical":              "copies without original",
		"unmanaged_skill":           "unmanaged",
		"lock_entry_without_folder": "record without folder",
		"lock_name_mismatch":        "different name",
		"parked_but_visible":        "turned off but visible",
		"homonyms":                  "repeated name",
		"missing_in_project":        "missing from the project",
	})

	bindMap("healthOne", healthOne, map[string]struct{ what, fix string }{
		"broken_link":               {"points to a skill that no longer exists", "delete the link"},
		"link_cycle":                {"forms a cycle and leads to no skill", "none, skillhub only reports it"},
		"link_outside_roots":        {"leads outside the known skill folders", "none, skillhub does not follow it"},
		"identical_copies":          {"the same skill is in several places, with the same content", "keep a single copy and link the others"},
		"no_canonical":              {"it is copied into several agents, but not in the skillhub store", "choose the copy to keep and link the others"},
		"unmanaged_skill":           {"it was copied by hand, outside the skillhub store", "move it under skillhub management"},
		"lock_entry_without_folder": {"npx skills remembers a skill whose folder is gone", "reinstall it or disable its record"},
		"lock_name_mismatch":        {"the name npx skills keeps does not match the skill's name", "none, skillhub only reports it"},
		"parked_but_visible":        {"it is in OFF/, but some agent still sees it", "disable it with skillhub"},
		"homonyms":                  {"another, different skill has the same name", "none, skillhub never merges them by name"},
		"missing_in_project":        {"the project's skills-lock.json records it, but its folder is not there", "install it in the project or copy it from your globals"},
	})
}
