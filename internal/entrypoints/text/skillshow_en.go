package text

func init() {
	bindDerived("SkillShowUse", &SkillShowUse, func() string { return "show <skill> [--json]" })
	bind("SkillShowShort", &SkillShowShort, "Show the detail of a skill: what it is for, theme, state, agents, source and activity")
	bind("SkillShowLong", &SkillShowLong, "Shows what a skill is for and its theme, its state in skillhub (enabled, disabled or ignored), which agents see it and why, its source and its recent activity in skillhub. It only reads: it changes nothing.\n\n<skill> is the name of the skill, an alias or its id. With --json it returns an object with the unescaped data, which includes the fields themes, technologies, summary and summary_source; if you corrected the themes, it also includes themes_source and themes_stale.")
}
