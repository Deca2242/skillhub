package text

func init() {
	bind("FlagFromLock", &FlagFromLock, "install the skills of a global `lock` of npx skills brought from another machine")
	bind("FlagSkill", &FlagSkill, "with --from-lock, install only this skill (`name`); it can be repeated")
	bind("FlagRecorded", &FlagRecorded, "with --from-lock, install the version the lock records when it keeps its commit")
	bind("InstallLockLong", &InstallLockLong, "With --from-lock <path> there is no <source>: the skills of a global npx skills lock brought from another machine are installed. That lock is not trusted: everything is read and reviewed again, its URL and its entry are never copied, and the problems of each skill are shown. Without --skill, the GitHub ones missing here are chosen; website ones only if you ask with --skill. --recorded installs the recorded version when the lock keeps the commit; without it, the current one. Everything is reviewed and approved together, and undone as one operation. At most 25 at once. --json needs --dry-run or --yes --plan <id>.")
	bind("LockNeedsSource", &LockNeedsSource, "with --from-lock the command takes no <source>: the skills come from the lock")
	bind("LockOnlyFlags", &LockOnlyFlags, "--skill, --recorded and --json are only used with --from-lock")
	bind("LockJSONNeeds", &LockJSONNeeds, "--json needs --dry-run or --yes --plan <id>: with JSON no question is asked")
	bind("LockNothing", &LockNothing, "There is no skill to install. To install one from a website, ask for it with --skill <name>.\n")
}
