package text

func init() {
	bind("CLIUsageTemplate", &CLIUsageTemplate, `Usage:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} <command>{{end}}{{if .HasExample}}

Examples:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}{{$cmds := .Commands}}{{if eq (len .Groups) 0}}

Commands:{{range $cmds}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{else}}{{range $group := .Groups}}

{{.Title}}{{range $cmds}}{{if (and (eq .GroupID $group.ID) (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if not .AllChildCommandsHaveGroup}}

Commands:{{range $cmds}}{{if (and (eq .GroupID "") (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Flags:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

Global flags:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableSubCommands}}

Use “{{.CommandPath}} <command> --help” for help on a command.{{end}}
`)
	bind("CLIHelpFlagUsage", &CLIHelpFlagUsage, "show this help")
	bind("CLIHelpShort", &CLIHelpShort, "Show the help of a command")

	bind("CLIGroupInspectionTitle", &CLIGroupInspectionTitle, "Inspection:")
	bind("CLIGroupUpdatesTitle", &CLIGroupUpdatesTitle, "Updates:")
	bind("CLIGroupManagementTitle", &CLIGroupManagementTitle, "Management:")
	bind("CLIGroupConfigTitle", &CLIGroupConfigTitle, "Settings:")
	bind("CLIGroupCatalogTitle", &CLIGroupCatalogTitle, "Catalog:")

	bind("CLICompletionShort", &CLICompletionShort, "Generate the autocompletion script for the shell")
	bind("CLICompletionLong", &CLICompletionLong, "Generates the %s autocompletion script for the given shell.\nSee the help of each subcommand to learn how to load the generated script.")
	bind("CLICompletionShellDesc", &CLICompletionShellDesc, "Generate the autocompletion script for %s")
	bind("CLICompletionNoDesc", &CLICompletionNoDesc, "disable descriptions in the suggestions")

	bind("CLIInstallExample", &CLIInstallExample, "  skillhub skills install owner/repo@skill --dry-run\n  skillhub skills install https://site.example@skill --to claude-code\n  skillhub skills install --from-lock ~/copy/.skill-lock.json --dry-run")
	bind("CLIFixExample", &CLIFixExample, "  skillhub doctor fix broken_link:.claude/skills/ghost --dry-run\n  skillhub doctor fix <finding> --repair adopt --canonical <path>")
	// Examples and prefixes that are the same in both languages.
	bindDerived("CLIUndoExample", &CLIUndoExample, func() string {
		return "  skillhub undo alpha --dry-run\n  skillhub undo v2:disable --to <snapshot> --dry-run"
	})
	bindDerived("CLISettingsSetExample", &CLISettingsSetExample, func() string {
		return "  skillhub settings set check_interval 2h\n  skillhub settings set notifications false --dry-run\n  skillhub settings set ignore alpha,beta\n  skillhub settings set language en\n  skillhub settings set ai_base_url https://api.example.com/v1"
	})
	bindDerived("CLIMsgErrorPrefix", &CLIMsgErrorPrefix, func() string { return "skillhub: " })
	bindDerived("CLIMsgError", &CLIMsgError, func() string { return "error: %v" })

	bind("CLIRootShort", &CLIRootShort, "Manage the agent skills you installed")
	bind("CLIRootLong", &CLIRootLong, `skillhub manages the agent skills you installed: it lists them in a single
inventory, detects upstream updates and applies them only when you
approve. With no arguments, in a terminal, it opens the terminal interface.`)

	bind("CLITuiShort", &CLITuiShort, "Open the terminal interface")
	bind("CLIScanShort", &CLIScanShort, "List the installed skills")
	bind("CLIScanLong", &CLIScanLong, "Lists the installed skills. If it cannot read a folder, it shows the others and says so on the error output (“Could not read …”); the --json output does not change.")
	bind("CLICheckShort", &CLICheckShort, "Check for updates; it never applies anything")
	bind("CLICheckLong", &CLICheckLong, "Detects upstream changes, prepares the updates and labels them. It never applies or recovers anything. A skill whose folder no longer exists in the source repository is up to date, with that problem, and does not count as a failure. A skill installed from a website (/.well-known/agent-skills/) is reviewed against that website's index; if it cannot be reviewed, it says why and does not count as a failure either. If it cannot read a folder, it reviews the others and says so on the error output (“Could not read …”); with --json it adds unread and omits it when empty.")
	bind("CLIUpdatesShort", &CLIUpdatesShort, "List, show, apply or skip updates")
	bind("CLIListShort", &CLIListShort, "List the pending and blocked updates")
	bind("CLIShowShort", &CLIShowShort, "Show an update: its capabilities, its labels, its files and its diff")
	bind("CLIShowLong", &CLIShowLong, "Shows an update: first which behavioral capabilities change, "+
		"then its labels, its files and its diff.\n\n"+
		"If you edited the skill, it shows two diffs: your changes (from the registered version to the installed one) and "+
		"the author's (from the registered version to upstream). If the registered version is no longer in "+
		"upstream, it shows only the diff from the installed version to upstream and says so. Applying replaces your "+
		"changes with the author's version.\n\n"+
		"With --json, each diff goes in its own field: installed_to_upstream, registered_to_installed and "+
		"registered_to_upstream; the one that does not apply is null. It also adds capabilities and unanalyzed.")
	bind("CLIApplyShort", &CLIApplyShort, "Apply updates after your confirmation")
	bind("CLIApplyLong", &CLIApplyLong, "Shows what it is going to apply, what changes in behavior (or one line per skill with --all) and asks for confirmation; the confirmation is valid only for the candidates shown. --yes approves the candidates that are pending at the moment it runs, without showing them to you first. Without a terminal and without --yes, it refuses. If you press ctrl+c or close the terminal during a write, that skill finishes or rolls back, and with --all the next one does not start.")
	bind("CLIInstallCapabilitiesNote", &CLIInstallCapabilitiesNote, "Before the diff it shows “What this skill brings”, listing capabilities detected by rules over the text.")
	bind("CLISkipShort", &CLISkipShort, "Skip the pending version until the author publishes another")
	bind("CLIHistoryShort", &CLIHistoryShort, "Show what was applied, undone, skipped or recovered")
	bind("CLIUndoShort", &CLIUndoShort, "Undo an applied update")
	bind("CLIRecoverShort", &CLIRecoverShort, "Restore the previous version after an interrupted operation")
	bind("CLIRecoverLong", &CLIRecoverLong, "Resolves an interrupted operation: it reverts it if it never completed or finishes closing it if it had already completed. With no pending operation, it deletes the incomplete leftovers: unfinished snapshots and the copy of an install that was cut short.")
	bind("CLISettingsShort", &CLISettingsShort, "Show or change the settings")
	bind("CLISettingsShowS", &CLISettingsShowS, "Show the settings")
	bind("CLISettingsSetS", &CLISettingsSetS, "Change a setting: check_interval, notifications, ignore, language, ai_base_url, ai_model or ai_key_env")
	bind("CLIBackgroundShort", &CLIBackgroundShort, "Status, enabling or disabling of the background review")
	bind("CLIBgStatusShort", &CLIBgStatusShort, "Show whether the background review is on")
	bind("CLIBgEnableShort", &CLIBgEnableShort, "Enable the background review (systemd user timer)")
	bind("CLIBgDisableShort", &CLIBgDisableShort, "Disable the background review and delete its units")

	bind("CLIFlagJSON", &CLIFlagJSON, "JSON output")
	bind("CLIFlagIfDue", &CLIFlagIfDue, "review only if check_interval has passed since the last successful review")
	bind("CLIFlagNotify", &CLIFlagNotify, "send a desktop notification when there is something new")
	bind("CLIFlagExitCode", &CLIFlagExitCode, "exit with code 1 if there are pending updates")
	bind("CLIFlagYes", &CLIFlagYes, "approve the pending candidates without asking when it runs")
	bind("CLIFlagDryRun", &CLIFlagDryRun, "show the plan without changing anything")
	bind("CLIFlagAll", &CLIFlagAll, "apply all pending updates, except those modified locally and the blocked ones")
	bind("CLIFlagTo", &CLIFlagTo, "snapshot to restore, instead of the one from the last apply")

	bind("CLIMsgUnknownCommand", &CLIMsgUnknownCommand, "unknown command “%s”; use “skillhub --help”")
	bind("CLIMsgBadFlag", &CLIMsgBadFlag, "%s; use “%s --help”")
	bind("CLIMsgRequiredFlag", &CLIMsgRequiredFlag, "missing required flag: --%s")
	bind("CLIMsgFlagGroupMissing", &CLIMsgFlagGroupMissing, "the flags %s must be used together; %s is missing")
	bind("CLIMsgArgsExact", &CLIMsgArgsExact, "“%s” needs %d argument(s) and got %d")
	bind("CLIMsgArgsMin", &CLIMsgArgsMin, "“%s” needs at least %d argument(s)")
	bind("CLIMsgApplyWhat", &CLIMsgApplyWhat, "give one or more skills, or --all")
	bind("CLIMsgApplyBoth", &CLIMsgApplyBoth, "give skills or --all, not both")

	bind("CLIMsgCompose", &CLIMsgCompose, "could not set up skillhub: %v")
	bind("CLIMsgInterruptedRefuse", &CLIMsgInterruptedRefuse, "there is an interrupted operation; run “skillhub recover” before continuing")
	bind("CLIMsgStateLocked", &CLIMsgStateLocked, "another skillhub process is working; try again in a moment")
	bind("CLIMsgAmbiguous", &CLIMsgAmbiguous, "“%s” matches several skills; give one by its id:")
	bind("CLIMsgNotFound", &CLIMsgNotFound, "there is no skill “%s”")
	bind("CLIMsgNoCandidate", &CLIMsgNoCandidate, "“%s” has no pending update")
	bind("CLIMsgBlocked", &CLIMsgBlocked, "the update of %s is blocked: %s")
	bind("CLIMsgNeedsYes", &CLIMsgNeedsYes, "without a terminal, confirm with --yes; nothing was applied")
	bind("CLIMsgNotConfirmed", &CLIMsgNotConfirmed, "not confirmed; nothing was changed")
	bind("CLIMsgSomeNotApplied", &CLIMsgSomeNotApplied, "some update was not applied")
	bind("CLIMsgCheckFailed", &CLIMsgCheckFailed, "the review failed on some target")
	bind("CLIMsgUnknownSetting", &CLIMsgUnknownSetting, "“%s” is not a setting; the settings are check_interval, notifications, ignore, language, ai_base_url, ai_model and ai_key_env")
	bind("CLIMsgInvalidSetting", &CLIMsgInvalidSetting, "invalid value for %s: “%s”")
	bind("CLIMsgIntervalTooShort", &CLIMsgIntervalTooShort, "the minimum interval is 15m")
	bind("CLIMsgUndoNeedsTerminal", &CLIMsgUndoNeedsTerminal, "confirm the undo in a terminal; nothing was restored")
	bind("CLIMsgNothingToUndo", &CLIMsgNothingToUndo, "there is no apply of %s to undo")
	bind("CLIMsgSnapshotNotFound", &CLIMsgSnapshotNotFound, "that snapshot of %s does not exist")
	bind("CLIMsgNoExecutable", &CLIMsgNoExecutable, "could not determine the path of skillhub")

	bind("CLIMsgInterruptedWarning", &CLIMsgInterruptedWarning, "warning: there is an interrupted operation (%s of %s, started on %s). Run “skillhub recover” to restore the previous version.\n")

	bind("CLIMsgDryRun", &CLIMsgDryRun, "Simulation: nothing was changed.\n")
	bind("CLIMsgConfirmYN", &CLIMsgConfirmYN, " [y/N] ")
	bind("CLIMsgYes", &CLIMsgYes, "yes")
	bind("CLIMsgStore", &CLIMsgStore, "store")

	bind("CLIMsgNoSkills", &CLIMsgNoSkills, "No skills found.\n")
	bind("CLIHdrSkills", &CLIHdrSkills, "NAME\tSOURCE\tAGENT\tSTATE\tPROBLEMS\n")
	bind("CLIFmtSkillAlias", &CLIFmtSkillAlias, "%s (also %s)")

	bind("CLIMsgNotDue", &CLIMsgNotDue, "The review is not due yet: the last successful review was on %s and the interval is %s.\n")
	bind("CLIMsgPending", &CLIMsgPending, "Pending updates: %d\n")
	bind("CLIMsgOutcomeUp", &CLIMsgOutcomeUp, "up to date")
	bind("CLIMsgOutcomeAv", &CLIMsgOutcomeAv, "update available")
	bind("CLIMsgOutcomeBl", &CLIMsgOutcomeBl, "blocked")
	bind("CLIMsgOutcomeSk", &CLIMsgOutcomeSk, "skipped")
	bind("CLIMsgOutcomeFail", &CLIMsgOutcomeFail, "review failed: %v")
	bind("CLIMsgOutcomeNo", &CLIMsgOutcomeNo, "not reviewed")

	bind("CLINotifyNew", &CLINotifyNew, "There are new updates: %s. Review them with “skillhub updates list”.")
	bind("CLINotifyFailed", &CLINotifyFailed, "The update review failed. Run “skillhub check” to see the reason.")
	bind("CLINotifyInterrupted", &CLINotifyInterrupted, "There is an interrupted update. Run “skillhub recover” to restore the previous version.")

	bind("CLIMsgNoUpdates", &CLIMsgNoUpdates, "There are no pending updates.\n")
	bind("CLIHdrUpdates", &CLIHdrUpdates, "SKILL\tCANDIDATE\tVERSION\tSTATE\tLABELS\n")
	bind("CLIFmtShowHeader", &CLIFmtShowHeader, "Skill:      %s\nCandidate:  %s\nFrom:       tree %s\nTo:         commit %s, tree %s\nState:      %s\nLabels:     %s\n")
	bind("CLIFmtShowBlocked", &CLIFmtShowBlocked, "Reason:     %s\n")
	bind("CLIMsgShowLocal", &CLIMsgShowLocal, "This skill has changes of yours: applying replaces it with the author's version. Your changes are kept in a snapshot.\n")
	bind("CLIMsgShowFiles", &CLIMsgShowFiles, "\nFiles:\n")
	bind("CLIFmtShowSection", &CLIFmtShowSection, "\n== %s ==\nFiles:\n")
	bind("CLIMsgShowUser", &CLIMsgShowUser, "Your changes (registered → installed)")
	bind("CLIMsgShowAuthor", &CLIMsgShowAuthor, "Author's changes (registered → upstream)")
	bind("CLIMsgShowInstalled", &CLIMsgShowInstalled, "installed → upstream")
	bind("CLIMsgShowRegisteredGone", &CLIMsgShowRegisteredGone, "The registered version is no longer in upstream: only the diff from installed to upstream is shown.\n")
	bind("CLIMsgShowBinary", &CLIMsgShowBinary, "(binary file: no text diff)\n")

	bind("CLIMsgPlanHeader", &CLIMsgPlanHeader, "This will be applied:\n")
	bind("CLIFmtPlanRow", &CLIFmtPlanRow, "  %s\tcandidate %s\tversion %s (tree %s)\tlabels: %s\n")
	bind("CLIMsgExcludedHeader", &CLIMsgExcludedHeader, "Left out:\n")
	bind("CLIFmtExcludedLocal", &CLIFmtExcludedLocal, "  %s\tmodified locally; applied one at a time\n")
	bind("CLIFmtExcludedBlock", &CLIFmtExcludedBlock, "  %s\tblocked: %s\n")
	bind("CLIMsgNothingToApply", &CLIMsgNothingToApply, "There are no updates to apply.\n")
	bind("CLIMsgConfirmApply", &CLIMsgConfirmApply, "Apply these updates?")
	bind("CLIFmtApplied", &CLIFmtApplied, "applied: %s (snapshot %s)\n")
	bind("CLIFmtRejected", &CLIFmtRejected, "rejected: %s: %v; review it again\n")
	bind("CLIFmtFailed", &CLIFmtFailed, "failed: %s: %v\n")
	bind("CLIFmtExcluded", &CLIFmtExcluded, "left out: %s: modified locally; applied one at a time\n")

	bind("CLIFmtSkipPlan", &CLIFmtSkipPlan, "Version %s of %s would be skipped.\n")
	bind("CLIFmtSkipped", &CLIFmtSkipped, "Version %s of %s skipped: it will not be shown until the author publishes another.\n")

	bind("CLIMsgNoHistory", &CLIMsgNoHistory, "The history is empty.\n")
	bind("CLIHdrHistory", &CLIHdrHistory, "DATE\tACTION\tSKILL\tFROM\tTO\tSNAPSHOT\tDETAIL\n")

	bind("CLIFmtUndoPlan", &CLIFmtUndoPlan, "%s would be restored from %s.\n")
	bind("CLIMsgUndoLatest", &CLIMsgUndoLatest, "the snapshot of its last apply")
	bind("CLIFmtUndoSnapshot", &CLIFmtUndoSnapshot, "snapshot %s")
	bind("CLIFmtUndoChanged", &CLIFmtUndoChanged, "The folder of %s changed after the apply; a copy of its current state was saved in snapshot %s.\n")
	bind("CLIMsgConfirmUndo", &CLIMsgConfirmUndo, "Undo anyway?")
	bind("CLIFmtUndone", &CLIFmtUndone, "Undid the update of %s: snapshot %s was restored.\n")
	bind("CLIFmtDetail", &CLIFmtDetail, "Note: %s\n")
	bind("CLIFmtRecoverPlan", &CLIFmtRecoverPlan, "%s would be restored from snapshot %s (%s started on %s).\n")
	bind("CLIMsgRecoverWouldClear", &CLIMsgRecoverWouldClear, "The copy of an unfinished install would be removed.\n")

	bind("CLIFmtSettings", &CLIFmtSettings, "Review interval (check_interval): %s\nNotifications (notifications): %s\nIgnored (ignore): %s\n")
	bind("CLIMsgSaved", &CLIMsgSaved, "Settings saved.\n")

	bind("CLIFmtBgStatus", &CLIFmtBgStatus, "Background review: %s\nInstalled units: %s\nActive timer: %s\n")
	bind("CLIMsgBgOn", &CLIMsgBgOn, "enabled")
	bind("CLIMsgBgOff", &CLIMsgBgOff, "disabled")
	bind("CLIMsgBgHowTo", &CLIMsgBgHowTo, "To enable it, run “skillhub background enable”.\n")
	bind("CLIFmtBgEnablePlan", &CLIFmtBgEnablePlan, "skillhub-check.service and skillhub-check.timer would be written in %s, pointing to %s, and the timer would be enabled.\n")
	bind("CLIMsgBgEnabled", &CLIMsgBgEnabled, "Background review enabled: the timer fires every 15 minutes and reviews according to check_interval.\n")
	bind("CLIMsgBgDisablePl", &CLIMsgBgDisablePl, "The timer would be disabled and its units deleted.\n")
	bind("CLIMsgBgDisabled", &CLIMsgBgDisabled, "Background review disabled.\n")

	// pflag's own English text stays as it is.
	bindSlice("CLIFlagErrorPrefixes", &CLIFlagErrorPrefixes, [][2]string{
		{"unknown flag: ", "unknown flag: "},
		{"unknown shorthand flag: ", "unknown shorthand flag: "},
		{"flag needs an argument: ", "flag needs an argument: "},
		{"invalid argument ", "invalid argument "},
		{"bad flag syntax: ", "bad flag syntax: "},
	})
}
