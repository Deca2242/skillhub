package text

func init() {
	bind("CLICatalogThemesPrefix", &CLICatalogThemesPrefix, "\n\nThemes: ")
	bind("CLICompleteCheckInterval", &CLICompleteCheckInterval, "automatic review interval (minimum 15m)")
	bind("CLICompleteLanguage", &CLICompleteLanguage, "interface language (es, en or auto)")
	bind("CLICompleteIgnore", &CLICompleteIgnore, "ignored skills separated by commas")
	bind("CLICompleteNotifications", &CLICompleteNotifications, "desktop notifications (true or false)")
	bind("CLIUndoNoSnapshot", &CLIUndoNoSnapshot, "there is no %s operation with the snapshot “”")
	bind("CLIVersionFlagUsage", &CLIVersionFlagUsage, "show the skillhub version")
	bind("CLIVersionTemplate", &CLIVersionTemplate, "{{.Name}} version {{.Version}}\n")
}
