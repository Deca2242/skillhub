package text

func init() {
	bind("TUIKeysCompareAgents", &TUIKeysCompareAgents, "↑/↓ scroll • esc back to the filter")
	bind("TUICompareCommon", &TUICompareCommon, "In common")
	bind("TUICompareIndeterminate", &TUICompareIndeterminate, "Undetermined visibility")
	bind("TUICompareEmptyList", &TUICompareEmptyList, "(none)")
	bind("TUICompareSingleAgent", &TUICompareSingleAgent,
		"Only one agent was detected on this machine; another is needed to compare.")
	bind("TUICompareSameAgent", &TUICompareSameAgent,
		"You picked the same agent twice; all its skills appear in common.")

	bind("TUIKeyCompareSkills", &TUIKeyCompareSkills, "m compare")
	bind("TUIActionCompare", &TUIActionCompare, "[m] Compare")
	bind("TUIKeysCompareSkills", &TUIKeysCompareSkills, "↑/↓ scroll • PgUp/PgDn page • esc back")
	bindDerived("TUIKeysSkillDetailCompare", &TUIKeysSkillDetailCompare, func() string {
		return TUIKeysSkillDetail + " • " + TUIKeyCompareSkills
	})

	bind("TUISkillComparePaths", &TUISkillComparePaths, "  Paths:")
	bind("TUISkillCompareNoPaths", &TUISkillCompareNoPaths, "  Paths: (none)")
	bind("TUISkillCompareDiffHeader", &TUISkillCompareDiffHeader, "Files that differ:")
	bind("TUISkillCompareIdentical", &TUISkillCompareIdentical, "  Both copies have the same content.")
	bind("TUISkillCompareNoAgents", &TUISkillCompareNoAgents, "no agent")
	bind("TUISkillCompareFileBinary", &TUISkillCompareFileBinary, "binary file (not shown as text)")
	bind("TUISkillCompareFileEmpty", &TUISkillCompareFileEmpty, "no text changes")
}
