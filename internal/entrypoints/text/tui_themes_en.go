package text

func init() {
	bind("TUIKeyViewAsList", &TUIKeyViewAsList, "w view as list")
	bind("TUIKeyViewByTheme", &TUIKeyViewByTheme, "w view by themes")
	bind("TUIKeyFoldTheme", &TUIKeyFoldTheme, "space fold or unfold")
	bind("TUIPanelThemeHint", &TUIPanelThemeHint,
		"Press space (or enter) to fold or unfold this theme. Use ← to fold it and → to unfold it.")
	bind("TUIPanelThemeFolded", &TUIPanelThemeFolded,
		"This theme is folded: its skills are not shown in the list.")
	bind("TUIThemeScopeGlobal", &TUIThemeScopeGlobal, "Global")
	bind("TUIThemeScopeProject", &TUIThemeScopeProject, "Current project")
	bind("TUIDetailDescriptionFormat", &TUIDetailDescriptionFormat, "Description: %s\n")
	bind("TUIStaleNote", &TUIStaleNote, "may be out of date")
	bind("TUIKeysEditThemes", &TUIKeysEditThemes,
		"↑/↓ choose • space mark • enter save • a back to automatic • esc cancel")
	bind("TUIThemesNeedOne", &TUIThemesNeedOne,
		"Mark at least one theme: a skill cannot be left without themes.")
	bind("TUIThemesNotHere", &TUIThemesNotHere,
		"Only the themes of an installed, enabled skill can be corrected.")
	bind("TUIThemesAutoDone", &TUIThemesAutoDone, "%s goes back to the automatic themes.")
	bind("TUIThemesSavedDone", &TUIThemesSavedDone, "Themes of %s saved.")
}
