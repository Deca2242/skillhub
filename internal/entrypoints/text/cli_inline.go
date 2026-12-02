package text

// Texts that lived inside the CLI entry point and now come from the catalog.
var (
	CLICatalogThemesPrefix   = "\n\nTemas: "
	CLICompleteCheckInterval = "intervalo de revisión automática (mínimo 15m)"
	CLICompleteLanguage      = "idioma de la interfaz (es, en o auto)"
	CLICompleteIgnore        = "skills ignoradas separadas por comas"
	CLICompleteNotifications = "notificaciones de escritorio (true o false)"
	CLIUndoNoSnapshot        = "no hay ninguna operación %s con el snapshot «»"
	CLIVersionFlagUsage      = "muestra la versión de skillhub"
	CLIVersionTemplate       = "{{.Name}} versión {{.Version}}\n"
)
