package text

// bindUnchangedB gives *p, a text with no words to translate (a command line
// or a usage string), an English binding that keeps its Spanish value.
func bindUnchangedB(name string, p *string) {
	same := *p
	bindDerived(name, p, func() string { return same })
}

func init() {
	bind("SkillsShort", &SkillsShort, "Install, remove, enable, disable and link managed skills")
	bind("InstallUse", &InstallUse, "install <source> [--to <agent>...] [--dry-run] [--yes --plan <id>]")
	bind("InstallShort", &InstallShort, "Install a skill from GitHub or from a website after reviewing it")
	bind("InstallLong", &InstallLong, "Resolves the source, from GitHub (owner/repo, owner/repo@skill, owner/repo/path or the URL github.com/o/r/tree/ref/path) or from a website that publishes its skills at /.well-known/agent-skills/ (https://site@skill, for example https://uizze.sh@ui-taste; without @skill, the site must publish only one), prepares the skill and shows its full review: files, risk labels and diff against an empty folder. Then it shows the plan (move the reviewed copy to the store, create the links and add the lock entry) and asks for confirmation. Without --to, the targets are the detected agents that are proposed; it is a proposal you approve with the plan, never an automatic permission. A website is read only over https, with curl and with size limits; updates of its skills are not reviewed yet.")
	bindUnchangedB("RemoveUse", &RemoveUse)
	bind("RemoveShort", &RemoveShort, "Remove an independent skill (global or of the current project)")
	bind("RemoveLong", &RemoveLong, "Removes the links that point to the chosen folder, deletes that folder and, when it applies, removes its lock entry. It accepts a store or parked key (<key>), or an exact identifier: dir:<path> (global folder directly in the store, in OFF/ or in an agent's directory), lock:<name>, parked:<key>, project:.agents/skills/<name> or project:.claude/skills/<name>. By default it refuses provider zones; with --allow-provider it allows planning the reversible removal of skills in confirmed provider zones (gentle-ai, plugins or synced), showing an explicit warning that it only deletes files from the disk without updating the provider's state or manifest. When removing a real folder of the current project (project:.agents/skills/<name> or project:.claude/skills/<name>), it also removes the direct symbolic links of the same project that point to that folder so that no broken links are left; choosing a link directly is still refused. It never removes several copies by name or touches git clones, symbolic links chosen directly, other projects, _shared/ or profiles. Everything stays in a snapshot and is undone with “skillhub undo” (a project skill requires running it in that same project and restores both the folder and those links). Copies with the same name in other scopes or agents are not touched: they are reported. A pending update of the skill becomes superseded.")
	bindUnchangedB("DisableUse", &DisableUse)
	bind("DisableShort", &DisableShort, "Disable a skill in all its managed targets")
	bind("DisableLong", &DisableLong, "Removes its links, parks its folder in ~/.agents/.skillhub/disabled and parks its lock entry, so that “npx skills update” does not reinstall it. An agent that has its own copy still sees it, and the plan says so.")
	bindUnchangedB("EnableUse", &EnableUse)
	bind("EnableShort", &EnableShort, "Enable a disabled skill, with the links it had")
	bind("UnlinkUse", &UnlinkUse, "unlink <skill> --from <agent> [--dry-run] [--yes --plan <id>]")
	bind("UnlinkShort", &UnlinkShort, "Remove the link of a skill in an agent")
	bind("UnlinkLong", &UnlinkLong, "It only works where the path is manageable. If the agent still sees the skill (for example, because it reads the store directly), the plan says so.")
	bind("LinkUse", &LinkUse, "link <skill> --to <agent> [--dry-run] [--yes --plan <id>]")
	bind("LinkShort", &LinkShort, "Link a skill in an agent")
	bindUnchangedB("AdoptOffUse", &AdoptOffUse)
	bind("AdoptOffShort", &AdoptOffShort, "Adopt the skills of ~/.agents/skills/OFF/ as disabled")
	bind("AdoptOffLong", &AdoptOffLong, "It parks them outside every directory an agent reads, removes the links that lead to them and parks their lock entries. OFF/README.md is not touched.")
	bind("DoctorShort", &DoctorShort, "List broken links, duplicates and divergent copies")
	bind("DoctorLong", &DoctorLong, "Lists the findings: broken links, identical or divergent copies, skills outside the store, lock entries without a folder and, inside a project, skills its skills-lock.json records whose folder is missing. It only reads: it changes nothing. If it cannot read a folder, it says so on the error output (“Could not read …”) and does not report as missing what it did not see. Fix a finding with “skillhub doctor fix <finding>”, which shows its plan or explains why it has no repair.")
	bind("FixUse", &FixUse, "fix <finding> [--repair <type>] [--canonical <path>] [--to <agent>] [--approve-warnings] [--dry-run] [--yes --plan <id>]")
	bind("FixShort", &FixShort, "Fix a Doctor finding after your confirmation")
	bind("FixLong", &FixLong, "Without --repair, it applies the only repair the finding supports; if it supports several, give one with --repair. Adopting divergent copies needs you to choose the canonical one with --canonical. Reinstalling a lock entry without a folder (--repair reinstall) first shows the review of its source on GitHub, like “skills install”, and then the plan that replaces the entry; --to chooses its targets. A missing_in_project finding (the skill is in the skills-lock.json of the current project and its folder is missing) is fixed with install_in_project, which shows the review of the skill on GitHub, at the recorded commit, and the plan; or with copy_from_global, which copies your global skill only if it has the same origin and the same content the lock records. Neither writes the lock. If the plan has warnings (the lock records no commit, or the content no longer matches what was locked), it does not run without --approve-warnings.")

	bind("FlagYes", &FlagYes, "approve without asking the plan whose identifier --plan gives")
	bind("FlagPlan", &FlagPlan, "identifier (`id`) of the plan you saw and approve; used with --yes")
	bind("FlagDryRun", &FlagDryRun, "show the plan without changing anything; it refuses, like running it for real, if there is an interrupted operation")
	bind("FlagAllowProvider", &FlagAllowProvider, "allow planning the reversible removal of a skill in a provider zone (it warns about the risk before confirming)")
	bind("FlagTargets", &FlagTargets, "target `agent`; it can be repeated or separated with commas (by default, the detected ones that are proposed)")
	bind("FlagFrom", &FlagFrom, "`agent` whose link is removed")
	bind("FlagLinkTo", &FlagLinkTo, "`agent` where the link is created")
	bind("FlagRepair", &FlagRepair, "`type` of repair to apply, if the finding supports several")
	bind("FlagCanonical", &FlagCanonical, "`path` of the canonical folder; only with the adopt repair")
	bind("FlagApproveWarnings", &FlagApproveWarnings, "explicitly approve the warnings of the plan of a skill missing from the project (no recorded commit, or content that no longer matches the lock)")
	bind("FlagFixTo", &FlagFixTo, "target `agent` of a reinstall; it can be repeated or separated with commas (by default, the detected ones that are proposed)")
	bind("UndoLong", &UndoLong, "Undoes an applied update: <skill> is its name or its id, and --to chooses the snapshot. To undo a management operation (install, remove, enable, disable, link, unlink or fix), <skill> is its history line, for example v2:disable, and --to its snapshot; without --to, the latest eligible operation. Undoing a management operation shows its plan and asks for confirmation, or it is approved with --yes --plan <id>.")
	bind("FlagUndoPlan", &FlagUndoPlan, "identifier (`id`) of the undo plan you saw (management operations, with --yes)")
	bind("FlagUndoYes", &FlagUndoYes, "approve without asking the undo whose identifier --plan gives (management operations)")

	bind("DryRun", &DryRun, "Simulation: nothing was changed.\n")
	bind("ConfirmPlan", &ConfirmPlan, "Apply this plan?")
	bind("YesNeedsPlan", &YesNeedsPlan, "--yes needs --plan <id>, the identifier of a plan you saw: run the same command with --dry-run to see the plan and its identifier, and run it again with --yes --plan <id>; nothing was changed")
	bind("PlanWithoutYes", &PlanWithoutYes, "--plan is only used together with --yes")
	bind("ApproveWarningsHint", &ApproveWarningsHint, "This plan has warnings. To approve them explicitly, run the command with --approve-warnings; nothing was changed.\n")
	bind("ApproveWarningsOnlyMissing", &ApproveWarningsOnlyMissing, "--approve-warnings is only used with the repair of a skill missing from the project; nothing was changed")
	bind("ToNeedsReinstall", &ToNeedsReinstall, "--to is only used with the reinstall repair; nothing was changed")
	bind("NeedsTerminal", &NeedsTerminal, "without a terminal, approve the plan with --yes --plan <id>; nothing was changed")
	bind("NotConfirmed", &NotConfirmed, "not confirmed; nothing was changed")
	bind("NoFindings", &NoFindings, "Doctor found nothing to report.\n")
	bind("FixHint", &FixHint, "Fix one with “skillhub doctor fix <finding>”: it shows its plan and asks for confirmation, or explains why it has no repair.\n")
	bind("NoPlanToApply", &NoPlanToApply, "this action has no plan to apply; nothing was changed")
	bind("V1StillPending", &V1StillPending, "There is also an interrupted update operation: run “skillhub recover” again.\n")
	bind("UndoFlagsV2Only", &UndoFlagsV2Only, "--yes and --plan are only used to undo management operations (v2:...); nothing was changed")
	bind("ManagedPendingPlan", &ManagedPendingPlan, "There is an unfinished management operation; “skillhub recover” resolves it: it reverts it if it never completed or finishes closing it if it had already completed.\n")
	bind("NewPermissions", &NewPermissions, "Every install carries the label “new permissions”: the whole skill is new on this machine, so each file counts as a permission it did not have before.\n")

	bind("TUIInstallPickTitle", &TUIInstallPickTitle, "The source contains several skills")
	bind("TUIInstallPickPrompt", &TUIInstallPickPrompt, "Choose the skill you want to review before installing:")
	bind("TUIKeysInstallPick", &TUIKeysInstallPick, "↑/↓ choose · enter review · esc cancel")

	bindMap("stepKinds", stepKinds, map[string]string{
		"move":              "move %[1]s to %[2]s",
		"link":              "create the link %[3]s → %[4]s",
		"unlink":            "remove the link %[3]s (→ %[4]s)",
		"lockPark":          "park the lock entry “%[5]s”",
		"lockUnpark":        "put the entry “%[5]s” back in the lock, in its position",
		"lockAdd":           "add the entry “%[5]s” to the lock",
		"lockRemove":        "remove the entry “%[5]s” from the lock",
		"lockReplace":       "replace the lock entry “%[5]s”, in its position, with the reviewed one",
		"lockRemoveLast":    "remove the entry “%[5]s”, the last one, and delete the lock that is left empty",
		"removeTree":        "delete %[3]s (it stays in the snapshot)",
		"restoreTree":       "restore %[3]s from the snapshot",
		"removeClone":       "delete the clone %[3]s (it stays in the snapshot)",
		"restoreClone":      "restore the clone %[3]s from the snapshot",
		"require":           "check that %[3]s is still the same (it is not touched)",
		"publishTree":       "copy the reviewed files to %[3]s",
		"projectLockAdd":    "add to the project's skills-lock.json the entries of the skills that record their origin",
		"projectLockRemove": "remove from the project's skills-lock.json the entries that were added",
	})
	bindMap("sightingKinds", sightingKinds, map[string]string{
		"direct":        "reads it directly",
		"link":          "through a link",
		"copy":          "through its own copy",
		"indeterminate": "maybe: how it reads that folder was not verified",
	})
	bind("WebUpdatesLater", &WebUpdatesLater, "web source: the update review will come later")

	bindMap("findingKinds", findingKinds, map[string]string{
		"broken_link":               "broken link",
		"link_cycle":                "link in a cycle",
		"link_outside_roots":        "link outside the known roots",
		"identical_copies":          "identical copies",
		"no_canonical":              "copies without a canonical one in the store",
		"unmanaged_skill":           "unmanaged skill",
		"lock_entry_without_folder": "lock entry without a folder",
		"lock_name_mismatch":        "lock key different from the name",
		"parked_but_visible":        "disabled in OFF/ but visible",
		"homonyms":                  "homonyms",
		"managed_by_gentle_ai":      "managed by gentle-ai",
		"missing_in_project":        "missing from the project",
	})
	bindMap("repairKinds", repairKinds, map[string]string{
		"delete_link":     "delete the link",
		"repoint_link":    "repoint the link",
		"enable_and_link": "enable and link",
		"adopt_off":       "adopt the disabled skills of OFF/",
		"adopt":           "adopt into the store",
		"park_entry":      "park the lock entry",
		"reinstall":       "reinstall from the source",

		"install_in_project": "install it in the project",
		"copy_from_global":   "copy it from my global skills",
	})
	bindMap("offerReasons", offerReasons, map[string]string{
		"managed_by_gentle_ai":   "gentle-ai manages this copy: “gentle-ai sync” would create it again, so it is only reported",
		"homonyms":               "skillhub never merges skills by their name; it is only reported",
		"lock_name_mismatch":     "the key is the one from npx skills; changing it is not a repair",
		"link_cycle":             "skillhub does not follow links in a cycle; it is only reported",
		"link_outside_roots":     "the link leaves the known roots; skillhub does not follow it",
		"diagnostic_profile":     "the path is in a read-only diagnostic profile",
		"foreign_zone":           "the path is in a zone that skillhub never touches",
		"canonical_not_in_store": "the canonical folder is not in the store (it is a clone or it is in OFF/); it is never adopted",
		"ambiguous":              "the folder is shared by an alias or another skill",
		"already_parked":         "the key is already disabled",

		"missing_not_restorable": "the project lock does not allow restoring it from GitHub (only GitHub skills are reinstalled) and no global skill has the same origin and content; it is only reported",
	})
	bindMap("modified", modified, map[string]string{
		"no":      "no",
		"yes":     "yes: the folder differs from what the lock records; your changes stay in the snapshot",
		"unknown": "unknown: there is no recorded hash to compare with",
	})
}
