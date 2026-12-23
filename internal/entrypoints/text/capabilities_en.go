package text

import "github.com/Deca2242/skillhub/internal/app"

func init() {
	bindMap("capabilityNames", capabilityNames, map[app.Capability]string{
		app.CapNetwork:        "Uses network",
		app.CapCommands:       "Runs commands",
		app.CapScripts:        "Scripts",
		app.CapExecutables:    "Executable files",
		app.CapSensitivePaths: "Sensitive paths",
		app.CapCredentials:    "Credentials",
		app.CapTools:          "Allowed tools",
		app.CapInstructions:   "Sensitive instructions",
	})

	bind("capTagAppeared", &capTagAppeared, "APPEARS")
	bind("capTagKept", &capTagKept, "KEPT")
	bind("capTagChanged", &capTagChanged, "CHANGED")
	bind("capTagDisappeared", &capTagDisappeared, "REMOVED")
	bind("capTagUnread", &capTagUnread, "UNREAD")
	bind("capTagBrings", &capTagBrings, "BRINGS")

	bind("capReviewTitlePrefix", &capReviewTitlePrefix, "What changes in behavior: ")
	bind("capInstallTitle", &capInstallTitle, "What this skill brings")
	bind("capLocalEditsNotice", &capLocalEditsNotice, "Local edits: comparing what is installed with what will remain.")
	bind("capOutsideTitle", &capOutsideTitle, "  Outside skill folders:")
	bind("capNoChanges", &capNoChanges, "No capability changes detected. That does not mean it is safe: read the diff.")
	bind("capInstallNone", &capInstallNone, "No capabilities detected. That does not mean it is safe: read the diff.")
	bind("capFooter", &capFooter, "Based on text rules; some things may go undetected.")
	bind("capMentionsPrefix", &capMentionsPrefix, "  Mentions: ")
	bind("capSummaryNoChanges", &capSummaryNoChanges, "no changes detected (read the diff)")
}
