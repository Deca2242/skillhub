package text

func init() {
	bindDerived("SkillsListUse", &SkillsListUse, func() string { return "list [--by-theme] [--theme <id>] [--sort weight]" })
	bind("SkillsListShort", &SkillsListShort, "List the skills with what each one does, and optionally by theme")
	bind("SkillsListLong", &SkillsListLong, "Lists the installed skills with a line saying what each one is for. It only reads: it changes nothing.\n\nWith --by-theme it groups them by theme, like the Skills tab: first the themes with the most skills and “Other” at the end. A skill with two themes appears in both. With --theme <id> it keeps only the skills of that theme; <id> is one of the themes that the error for an unknown id lists (for example design, security or testing). The two can be combined.")

	bind("FlagByTheme", &FlagByTheme, "group the skills by theme")
	bind("FlagTheme", &FlagTheme, "keep only the skills of the theme `id`")
	bind("SkillsListHeader", &SkillsListHeader, "NAME\tSTATE\tWHAT IT IS FOR\n")

	bind("SkillsThemesUse", &SkillsThemesUse, "themes <skill> (--set <themes> | --auto)")
	bind("SkillsThemesShort", &SkillsThemesShort, "Correct the themes of a skill, or go back to the automatic themes")
	bind("SkillsThemesLong", &SkillsThemesLong, "Changes the themes a skill appears in. Your choice always wins: it stays valid even if the skill is updated or the automatic rules change (if the skill changed since you saved it, “may be out of date” is shown).\n\nWith --set you pass the theme ids separated by commas, for example --set design,security; there must be at least one. With --auto you delete your correction and the skill goes back to the automatic themes. The ids are those of the theme list; an unknown id gives an error that lists them.\n\nIt only writes skillhub's own state (insights.json): it does not touch the skill folder or any lock.")

	bind("FlagSetThemes", &FlagSetThemes, "themes of the skill, ids separated by commas (for example `design,security`)")
	bind("FlagAutoThemes", &FlagAutoThemes, "go back to the automatic themes")
	bind("ThemesNeedChoice", &ThemesNeedChoice, "Give the themes with --set <ids> (for example --set design,security) or use --auto to go back to the automatic themes.")
	bind("ThemesBothFlags", &ThemesBothFlags, "Use --set or --auto, not both at the same time.")
	bind("ThemesNeedOne", &ThemesNeedOne, "Give at least one theme: a skill cannot be left without themes.")
	bind("ThemesDisabledSkill", &ThemesDisabledSkill, "The themes of a skill disabled with skillhub cannot be corrected: enable it first.")
}
