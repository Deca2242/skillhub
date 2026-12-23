package text

func init() {
	bind("TUICapabilitiesLoading", &TUICapabilitiesLoading, "Analyzing capabilities...")
	bind("TUICapabilitiesWait", &TUICapabilitiesWait, "Capabilities are still being analyzed; wait a moment before confirming.")
	bind("TUICapabilitiesAllTitle", &TUICapabilitiesAllTitle, "What changes in each skill:")
	bind("TUIScrollConfirmFooter", &TUIScrollConfirmFooter, "esc no • ↑/↓ scroll")
}
