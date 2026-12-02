package text

func init() {
	bind("TUICopyOriginPrompt", &TUICopyOriginPrompt, "Path of the origin project: ")
	bind("TUICopyOriginHelp", &TUICopyOriginHelp, "Type the path of another project (it can start with ~/ or be relative to this one). Press tab to choose your global skills.")
	bind("TUICopyNeedOne", &TUICopyNeedOne, "Mark at least one skill with the space bar.")
	bind("TUICopyNone", &TUICopyNone, "This origin offers no skills.")
	bind("TUICopyLoading", &TUICopyLoading, "Reading the origin…")
	bind("TUICopyNotHere", &TUICopyNotHere, "Copying needs a project: open skillhub from the folder of the project you want to bring the skills to.")
	bind("TUIKeysCopyOrigin", &TUIKeysCopyOrigin, "enter see what it offers • tab my global skills • esc cancel")
	bind("TUIKeysCopy", &TUIKeysCopy, "↑/↓ move • space mark • enter see the plan • tab change the origin • esc cancel")
	bind("TUIKeyCopy", &TUIKeyCopy, "p copy skills from another project")
	bind("TUIHelpCopy", &TUIHelpCopy, "Copy (in Install, inside a project): [p] pick another project or your global skills; mark skills or themes with the space bar; [enter] shows the plan and nothing is copied until you confirm it.")
}
