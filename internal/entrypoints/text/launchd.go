package text

// UseLaunchd swaps the texts of the background check that name systemd for
// their launchd form, in the current language. The composition root calls it
// on macOS, after UseLanguage, which restores the systemd ones.
func UseLaunchd() {
	CLIBgEnableShort = tr("Activa la revisión en segundo plano (agente de launchd del usuario)", "Enable the background review (launchd user agent)")
	CLIBgDisableShort = tr("Desactiva la revisión en segundo plano y borra su agente", "Disable the background review and delete its agent")
	CLIFmtBgStatus = tr("Revisión en segundo plano: %s\nAgente instalado: %s\nAgente cargado: %s\n", "Background review: %s\nInstalled agent: %s\nLoaded agent: %s\n")
	CLIFmtBgEnablePlan = tr("Se escribiría io.github.deca2242.skillhub.check.plist en %s, apuntando a %s, y se cargaría el agente en launchd.\n", "io.github.deca2242.skillhub.check.plist would be written in %s, pointing to %s, and the agent would be loaded into launchd.\n")
	CLIMsgBgEnabled = tr("Revisión en segundo plano activada: launchd la ejecuta cada 15 minutos y revisa según check_interval.\n", "Background review enabled: launchd runs it every 15 minutes and it reviews according to check_interval.\n")
	CLIMsgBgDisablePl = tr("Se descargaría el agente de launchd y se borraría su plist.\n", "The launchd agent would be unloaded and its plist deleted.\n")
}
