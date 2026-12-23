package text

func init() {
	bind("ProjectShort", &ProjectShort, "Manage the skills of the current project")
	bind("CopyUse", &CopyUse, "copy --from <path|global> [--theme <id>]... [--skill <name>]... [--dry-run] [--yes --plan <id>]")
	bind("CopyShort", &CopyShort, "Copy skills from another project or from your global skills into the current project")
	bind("CopyLong", &CopyLong,
		"Copies skills into the current project (the folder you run the command from), from another project or from your global skills.\n\n"+
			"With --skill and --theme you choose what to copy: --theme copies every skill of that theme (the ids are at the end of this help), and --skill one by name; they can be repeated and combined. "+
			"With neither, the command only lists what the origin offers, by theme, and marks the ones that are already in this project.\n\n"+
			"The real files are copied, never a link that points outside the project, and they are left as “npx skills add” would leave them: the folder in .agents/skills, the link in .claude/skills and, if the skill has provenance, its entry in skills-lock.json. "+
			"A skill that is already in the project is neither copied nor replaced. skillhub does not run git: committing the skills to the repository is up to you.\n\n"+
			"With --dry-run it only shows the plan; without it, it asks for confirmation, or it is approved with --yes --plan <id>. It is undone with “skillhub undo”.")
	bind("FlagCopyFrom", &FlagCopyFrom, "origin: the path of another project, or “global” for your global skills")
	bind("FlagCopyTheme", &FlagCopyTheme, "copy every skill of this theme (can be repeated)")
	bind("FlagCopySkill", &FlagCopySkill, "copy this skill by its name (can be repeated)")
}
