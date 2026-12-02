package text

func init() {
	bind("TUIStateActive", &TUIStateActive, "enabled")
	bind("TUIStateDisabled", &TUIStateDisabled, "disabled")
	bind("TUIStateDisabledHand", &TUIStateDisabledHand, "disabled (by hand in OFF/)")
	bind("TUIStateIgnored", &TUIStateIgnored, "ignored")
	bind("TUISkillsExclusions", &TUISkillsExclusions,
		"Left out: provider skills, Claude Code plugins, gentle-ai and project skills.")
	bind("TUISkillDetailWhyHeader", &TUISkillDetailWhyHeader, "Why agents can see it:")
}
