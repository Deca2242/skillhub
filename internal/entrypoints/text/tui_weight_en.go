package text

func init() {
	bind("TUIKeySortByWeight", &TUIKeySortByWeight, "y weight")
	bind("TUIKeySortPrevious", &TUIKeySortPrevious, "y previous order")
	bind("TUIWeightUnavailable", &TUIWeightUnavailable, "Always loaded: unknown (pending or incomplete data).")
	bind("TUIWeightAgentNote", &TUIWeightAgentNote, "Estimate per agent (tokens ≈ characters / 4). Agents and full SKILL.md files are not summed; provider skills are not measured.")
	bind("TUISimilarIncomplete", &TUISimilarIncomplete, "Could not read all data: similar skills cannot be ruled out.")
	bind("TUISimilarFilterLabel", &TUISimilarFilterLabel, "similar")
}
