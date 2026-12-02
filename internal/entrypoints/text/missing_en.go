package text

func init() {
	bind("TUIMissingShort", &TUIMissingShort, "Missing from the project")
	bind("TUIMissingWhy", &TUIMissingWhy, "This project's skills-lock.json records it, but its folder is not there.")
	bind("TUIActionInstallProject", &TUIActionInstallProject, "[i] Install in the project")
	bindUnchangedB("TUICopyKey", &TUICopyKey)
	bind("TUIActionCopyProject", &TUIActionCopyProject, "[b] Copy from my globals")
	bind("TUIKeyInstallProject", &TUIKeyInstallProject, "i install in the project")
	bind("TUIKeyCopyProject", &TUIKeyCopyProject, "b copy from my globals")
	bind("TUIConfirmFooterWarn", &TUIConfirmFooterWarn, "a approve the warnings • esc no • ↑/↓ scroll the detail")
	bind("TUIMissingNeedsApproval", &TUIMissingNeedsApproval, "This plan has warnings: to approve them explicitly, press [a]. With s, y or enter nothing is applied.")
	bind("TUIMissingNoAction", &TUIMissingNoAction, "It cannot be restored from GitHub: ")
	bind("TUIMissingOriginLine", &TUIMissingOriginLine, "Origin: %s (%s)")
	bind("TUIMissingCommitLine", &TUIMissingCommitLine, "Recorded commit: %s")
	bind("TUIMissingNoCommitLine", &TUIMissingNoCommitLine, "The lock records no pinned commit.")
	bind("TUIMissingGlobalLine", &TUIMissingGlobalLine, "You have a global skill with the same origin and content: it can be copied without the network.")
	bind("TUIMissingKeyNotOffered", &TUIMissingKeyNotOffered, "That action is not available for this skill.")
}
