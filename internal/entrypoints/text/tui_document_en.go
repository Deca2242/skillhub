package text

func init() {
	bind("TUIKeysSkillDetail", &TUIKeysSkillDetail, "v view SKILL.md • enter/esc back")
	bind("TUIKeysDocument", &TUIKeysDocument, "↑/↓ scroll • PgUp/PgDn page • esc back")
	bind("TUIDocumentMissing", &TUIDocumentMissing, "The SKILL.md file was not found in the installed folder.")
	bind("TUIDocumentNoDescription", &TUIDocumentNoDescription, "No description in the frontmatter.")
	bind("TUIDocumentNoCompanions", &TUIDocumentNoCompanions, "Companion files: none")
}
