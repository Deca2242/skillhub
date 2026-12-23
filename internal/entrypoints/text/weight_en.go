package text

func init() {
	bindDerived("SkillWeightUse", &SkillWeightUse, func() string { return "weight [--agent <id>] [--json]" })
	bind("SkillWeightShort", &SkillWeightShort, "Estimate how much context your skills load in each agent")
	bind("SkillWeightLong", &SkillWeightLong, "Estimates, for each agent, what is always loaded from your global skills (usually name and description). The full SKILL.md is loaded only when a skill is used. It only reads: it changes nothing.\n\nThese are estimates: tokens ≈ characters / 4. Agents are not added together, nor are the full SKILL.md files, and skills of providers are not measured. Those of the current project appear in a separate subtotal. With --agent <id> it shows one agent. With --json it returns the same data; an unknown weight is null.")
	bind("SkillsListSortLong", &SkillsListSortLong, "With --sort weight it orders them by estimated context weight, heaviest first, by the general rule (name and description always; the full SKILL.md when used), and shows those two numbers instead of the state and the purpose.")
	bind("FlagSort", &FlagSort, "order the skills; the only value is `weight` (estimated weight)")
	bind("FlagWeightAgent", &FlagWeightAgent, "show only the agent `id`")
	bind("WeightPending", &WeightPending, "an operation is unfinished; run “skillhub recover” before estimating")
}
