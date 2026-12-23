package text

// User-facing texts of the CLI, in neutral Spanish (S11). Command names, flag
// names and JSON keys stay in English; the Spanish names of states, issues
// and labels come from internal/entrypoints/text.
var (
	CLIMsgErrorPrefix = "skillhub: "

	// Help.
	CLIUsageTemplate = `Uso:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} <comando>{{end}}{{if .HasExample}}

Ejemplos:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}{{$cmds := .Commands}}{{if eq (len .Groups) 0}}

Comandos:{{range $cmds}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{else}}{{range $group := .Groups}}

{{.Title}}{{range $cmds}}{{if (and (eq .GroupID $group.ID) (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if not .AllChildCommandsHaveGroup}}

Comandos:{{range $cmds}}{{if (and (eq .GroupID "") (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Opciones:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

Opciones globales:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableSubCommands}}

Usa «{{.CommandPath}} <comando> --help» para ver la ayuda de un comando.{{end}}
`
	CLIHelpFlagUsage = "muestra esta ayuda"
	CLIHelpShort     = "Muestra la ayuda de un comando"

	// Command groups.
	CLIGroupInspectionID    = "inspection"
	CLIGroupInspectionTitle = "Inspección:"
	CLIGroupUpdatesID       = "updates"
	CLIGroupUpdatesTitle    = "Actualizaciones:"
	CLIGroupManagementID    = "management"
	CLIGroupManagementTitle = "Gestión:"
	CLIGroupConfigID        = "configuration"
	CLIGroupConfigTitle     = "Configuración:"
	CLIGroupCatalogID       = "catalog"
	CLIGroupCatalogTitle    = "Catálogo:"

	// Shell completion help.
	CLICompletionShort     = "Genera el script de autocompletado para la shell"
	CLICompletionLong      = "Genera el script de autocompletado de %s para la shell indicada.\nConsulta la ayuda de cada subcomando para ver cómo cargar el script generado."
	CLICompletionShellDesc = "Genera el script de autocompletado para %s"
	CLICompletionNoDesc    = "desactiva las descripciones en las sugerencias"

	// Examples.
	CLIInstallExample     = "  skillhub skills install owner/repo@skill --dry-run\n  skillhub skills install https://sitio.example@skill --to claude-code\n  skillhub skills install --from-lock ~/copia/.skill-lock.json --dry-run"
	CLIFixExample         = "  skillhub doctor fix broken_link:.claude/skills/ghost --dry-run\n  skillhub doctor fix <hallazgo> --repair adopt --canonical <ruta>"
	CLIUndoExample        = "  skillhub undo alpha --dry-run\n  skillhub undo v2:disable --to <snapshot> --dry-run"
	CLISettingsSetExample = "  skillhub settings set check_interval 2h\n  skillhub settings set notifications false --dry-run\n  skillhub settings set ignore alpha,beta\n  skillhub settings set language en\n  skillhub settings set ai_base_url https://api.example.com/v1"

	CLIRootShort = "Administra las skills de agentes que instalaste"
	CLIRootLong  = `skillhub administra las skills de agentes que instalaste: las lista en un solo
inventario, detecta las actualizaciones upstream y las aplica solo cuando tú lo
apruebas. Sin argumentos, en una terminal, abre la interfaz de terminal.`

	CLITuiShort     = "Abre la interfaz de terminal"
	CLIScanShort    = "Lista las skills instaladas"
	CLIScanLong     = "Lista las skills instaladas. Si no puede leer una carpeta, muestra las demás y lo dice en la salida de error («No se pudo leer …»); la salida de --json no cambia."
	CLICheckShort   = "Revisa si hay actualizaciones; nunca aplica nada"
	CLICheckLong    = "Detecta los cambios upstream, prepara las actualizaciones y las etiqueta. Nunca aplica ni recupera nada. Una skill cuya carpeta ya no existe en el repositorio de origen queda al día, con ese problema, y no cuenta como fallo. Una skill instalada desde un sitio web (/.well-known/agent-skills/) se revisa contra el índice de ese sitio; si no se puede revisar, dice por qué y tampoco cuenta como fallo. Si no puede leer una carpeta, revisa las demás y lo dice en la salida de error («No se pudo leer …»); con --json añade unread y lo omite si está vacío."
	CLIUpdatesShort = "Lista, muestra, aplica u omite actualizaciones"
	CLIListShort    = "Lista las actualizaciones pendientes y las bloqueadas"
	CLIShowShort    = "Muestra una actualización: sus capacidades, sus etiquetas, sus archivos y su diff"
	CLIShowLong     = "Muestra una actualización: primero qué capacidades cambian en el comportamiento, " +
		"después sus etiquetas, sus archivos y su diff.\n\n" +
		"Si editaste la skill, muestra dos diffs: tus cambios (de la versión registrada a la instalada) y " +
		"los del autor (de la versión registrada a upstream). Si la versión registrada ya no está en " +
		"upstream, muestra solo el diff de la instalada a upstream y lo indica. Aplicar reemplaza tus " +
		"cambios por la versión del autor.\n\n" +
		"Con --json, cada diff va en su propio campo: installed_to_upstream, registered_to_installed y " +
		"registered_to_upstream; el que no corresponde es null. Además suma capabilities y unanalyzed."
	CLIApplyShort              = "Aplica actualizaciones tras tu confirmación"
	CLIApplyLong               = "Muestra lo que va a aplicar, qué cambia en el comportamiento (o una línea por skill con --all) y pide confirmación; la confirmación vale solo para los candidatos mostrados. --yes aprueba los candidatos pendientes en el momento de ejecutarse, sin mostrártelos antes. Sin terminal y sin --yes, se niega. Si pulsas ctrl+c o cierras la terminal durante una escritura, esa skill termina o se revierte y con --all no empieza la siguiente."
	CLIInstallCapabilitiesNote = "Antes del diff muestra «Qué trae esta skill», con las capacidades detectadas por reglas sobre el texto."
	CLISkipShort               = "Omite la versión pendiente hasta que el autor publique otra"
	CLIHistoryShort            = "Muestra lo que se aplicó, deshizo, omitió o recuperó"
	CLIUndoShort               = "Deshace una actualización aplicada"
	CLIRecoverShort            = "Restaura la versión anterior tras una operación interrumpida"
	CLIRecoverLong             = "Resuelve una operación interrumpida: la revierte si no llegó a completarse o termina de cerrarla si ya se había completado. Sin ninguna operación pendiente, borra los restos incompletos: snapshots sin terminar y la copia de una instalación que se cortó."
	CLISettingsShort           = "Muestra o cambia los ajustes"
	CLISettingsShowS           = "Muestra los ajustes"
	CLISettingsSetS            = "Cambia un ajuste: check_interval, notifications, ignore, language, ai_base_url, ai_model o ai_key_env"
	CLIBackgroundShort         = "Estado, activación o desactivación de la revisión en segundo plano"
	CLIBgStatusShort           = "Muestra si la revisión en segundo plano está activa"
	CLIBgEnableShort           = "Activa la revisión en segundo plano (timer de usuario de systemd)"
	CLIBgDisableShort          = "Desactiva la revisión en segundo plano y borra sus unidades"

	CLIFlagJSON     = "salida en JSON"
	CLIFlagIfDue    = "revisa solo si ya pasó check_interval desde la última revisión exitosa"
	CLIFlagNotify   = "envía una notificación de escritorio cuando hay algo nuevo"
	CLIFlagExitCode = "termina con código 1 si hay actualizaciones pendientes"
	CLIFlagYes      = "aprueba sin preguntar los candidatos pendientes al ejecutarse"
	CLIFlagDryRun   = "muestra el plan sin cambiar nada"
	CLIFlagAll      = "aplica todas las pendientes, salvo las modificadas localmente y las bloqueadas"
	CLIFlagTo       = "snapshot que se restaura, en lugar del de la última aplicación"

	// Usage errors.
	CLIMsgUnknownCommand   = "comando desconocido «%s»; usa «skillhub --help»"
	CLIMsgBadFlag          = "%s; usa «%s --help»"
	CLIMsgRequiredFlag     = "falta la opción obligatoria: --%s"
	CLIMsgFlagGroupMissing = "las opciones %s deben usarse juntas; falta %s"
	CLIMsgArgsExact        = "«%s» necesita %d argumento(s) y recibió %d"
	CLIMsgArgsMin          = "«%s» necesita al menos %d argumento(s)"
	CLIMsgApplyWhat        = "indica una o varias skills, o --all"
	CLIMsgApplyBoth        = "indica skills o --all, no ambos"

	// Errors.
	CLIMsgError             = "error: %v"
	CLIMsgCompose           = "no se pudo preparar skillhub: %v"
	CLIMsgInterruptedRefuse = "hay una operación interrumpida; ejecuta «skillhub recover» antes de continuar"
	CLIMsgStateLocked       = "otro proceso de skillhub está trabajando; vuelve a intentarlo en un momento"
	CLIMsgAmbiguous         = "«%s» corresponde a varias skills; indica una por su id:"
	CLIMsgNotFound          = "no hay ninguna skill «%s»"
	CLIMsgNoCandidate       = "«%s» no tiene ninguna actualización pendiente"
	CLIMsgBlocked           = "la actualización de %s está bloqueada: %s"
	CLIMsgNeedsYes          = "sin una terminal, confirma con --yes; no se aplicó nada"
	CLIMsgNotConfirmed      = "no se confirmó; no se cambió nada"
	CLIMsgSomeNotApplied    = "alguna actualización no se aplicó"
	CLIMsgCheckFailed       = "la revisión falló en algún destino"
	CLIMsgUnknownSetting    = "«%s» no es un ajuste; los ajustes son check_interval, notifications, ignore, language, ai_base_url, ai_model y ai_key_env"
	CLIMsgInvalidSetting    = "valor no válido para %s: «%s»"
	CLIMsgIntervalTooShort  = "el intervalo mínimo es 15m"
	CLIMsgUndoNeedsTerminal = "confirma el deshacer en una terminal; no se restauró nada"
	CLIMsgNothingToUndo     = "no hay ninguna aplicación de %s que deshacer"
	CLIMsgSnapshotNotFound  = "no existe ese snapshot de %s"
	CLIMsgNoExecutable      = "no se pudo determinar la ruta de skillhub"

	// Warnings.
	CLIMsgInterruptedWarning = "aviso: hay una operación interrumpida (%s de %s, iniciada el %s). Ejecuta «skillhub recover» para restaurar la versión anterior.\n"

	// Common.
	CLIMsgDryRun    = "Simulación: no se cambió nada.\n"
	CLIMsgConfirmYN = " [s/N] "
	CLIMsgNone      = "—"
	CLIMsgYes       = "sí"
	CLIMsgNo        = "no"
	CLIMsgStore     = "almacén"

	// scan.
	CLIMsgNoSkills   = "No se encontró ninguna skill.\n"
	CLIHdrSkills     = "NOMBRE\tORIGEN\tHARNESS\tESTADO\tPROBLEMAS\n"
	CLIFmtSkillRow   = "%s\t%s\t%s\t%s\t%s\n"
	CLIFmtSkillAlias = "%s (también %s)"

	// check.
	CLIMsgNotDue      = "La revisión todavía no toca: la última revisión exitosa fue el %s y el intervalo es %s.\n"
	CLIFmtCheckTarget = "  %s\t%s\n"
	CLIMsgPending     = "Actualizaciones pendientes: %d\n"
	CLIMsgOutcomeUp   = "al día"
	// fmtOutcomeRemoved is "al día" followed by the removed_upstream issue.
	CLIFmtOutcomeRemoved = "%s (%s)"
	CLIMsgOutcomeAv      = "actualización disponible"
	CLIMsgOutcomeBl      = "bloqueada"
	CLIMsgOutcomeSk      = "omitida"
	CLIMsgOutcomeFail    = "revisión fallida: %v"
	CLIMsgOutcomeNo      = "no se revisa"

	// Notifications.
	CLINotifyTitle       = "skillhub"
	CLINotifyNew         = "Hay actualizaciones nuevas: %s. Revísalas con «skillhub updates list»."
	CLINotifyFailed      = "La revisión de actualizaciones falló. Ejecuta «skillhub check» para ver el motivo."
	CLINotifyInterrupted = "Hay una actualización interrumpida. Ejecuta «skillhub recover» para restaurar la versión anterior."

	// updates list and show.
	CLIMsgNoUpdates          = "No hay actualizaciones pendientes.\n"
	CLIHdrUpdates            = "SKILL\tCANDIDATO\tVERSIÓN\tESTADO\tETIQUETAS\n"
	CLIFmtUpdateRow          = "%s\t%s\t%s\t%s\t%s\n"
	CLIFmtShowHeader         = "Skill:      %s\nCandidato:  %s\nDe:         árbol %s\nA:          commit %s, árbol %s\nEstado:     %s\nEtiquetas:  %s\n"
	CLIFmtShowBlocked        = "Motivo:     %s\n"
	CLIMsgShowLocal          = "Esta skill tiene cambios tuyos: aplicar la reemplaza por la versión del autor. Tus cambios se conservan en un snapshot.\n"
	CLIMsgShowFiles          = "\nArchivos:\n"
	CLIFmtShowSection        = "\n== %s ==\nArchivos:\n"
	CLIMsgShowUser           = "Tus cambios (registrada → instalada)"
	CLIMsgShowAuthor         = "Cambios del autor (registrada → upstream)"
	CLIMsgShowInstalled      = "instalada → upstream"
	CLIMsgShowRegisteredGone = "La versión registrada ya no está en upstream: solo se muestra el diff de instalada a upstream.\n"
	CLIFmtShowFile           = "  %s\t%s\n"
	CLIMsgShowBinary         = "(archivo binario: sin diff de texto)\n"

	// updates apply.
	CLIMsgPlanHeader     = "Se va a aplicar:\n"
	CLIFmtPlanRow        = "  %s\tcandidato %s\tversión %s (árbol %s)\tetiquetas: %s\n"
	CLIMsgExcludedHeader = "Quedan fuera:\n"
	CLIFmtExcludedLocal  = "  %s\tmodificada localmente; se aplica de una en una\n"
	CLIFmtExcludedBlock  = "  %s\tbloqueada: %s\n"
	CLIMsgNothingToApply = "No hay actualizaciones para aplicar.\n"
	CLIMsgConfirmApply   = "¿Aplicar estas actualizaciones?"
	CLIFmtApplied        = "aplicada: %s (snapshot %s)\n"
	CLIFmtRejected       = "rechazada: %s: %v; vuelve a revisarla\n"
	CLIFmtFailed         = "fallida: %s: %v\n"
	CLIFmtExcluded       = "fuera: %s: modificada localmente; se aplica de una en una\n"

	// updates skip.
	CLIFmtSkipPlan = "Se omitiría la versión %s de %s.\n"
	CLIFmtSkipped  = "Versión %s de %s omitida: no se mostrará hasta que el autor publique otra.\n"

	// history.
	CLIMsgNoHistory = "El historial está vacío.\n"
	CLIHdrHistory   = "FECHA\tACCIÓN\tSKILL\tDE\tA\tSNAPSHOT\tDETALLE\n"
	CLIFmtHistory   = "%s\t%s\t%s\t%s\t%s\t%s\t%s\n"

	// undo.
	CLIFmtUndoPlan     = "Se restauraría %s desde %s.\n"
	CLIMsgUndoLatest   = "el snapshot de su última aplicación"
	CLIFmtUndoSnapshot = "el snapshot %s"
	CLIFmtUndoChanged  = "La carpeta de %s cambió después de aplicar; se guardó una copia de su estado actual en el snapshot %s.\n"
	CLIMsgConfirmUndo  = "¿Deshacer de todos modos?"
	CLIFmtUndone       = "Deshecha la actualización de %s: se restauró el snapshot %s.\n"
	CLIFmtDetail       = "Nota: %s\n"
	CLIFmtRecoverPlan  = "Se restauraría %s desde el snapshot %s (%s iniciada el %s).\n"
	// msgRecoverWouldClear is what recover --dry-run adds when the install
	// staging holds copies no operation owns.
	CLIMsgRecoverWouldClear = "Se eliminaría la copia de una instalación sin terminar.\n"

	// settings.
	CLIFmtSettings = "Intervalo de revisión (check_interval): %s\nNotificaciones (notifications): %s\nIgnoradas (ignore): %s\n"
	CLIMsgSaved    = "Ajustes guardados.\n"

	// background.
	CLIFmtBgStatus     = "Revisión en segundo plano: %s\nUnidades instaladas: %s\nTimer activo: %s\n"
	CLIMsgBgOn         = "activada"
	CLIMsgBgOff        = "desactivada"
	CLIMsgBgHowTo      = "Para activarla, ejecuta «skillhub background enable».\n"
	CLIFmtBgEnablePlan = "Se escribirían skillhub-check.service y skillhub-check.timer en %s, apuntando a %s, y se activaría el timer.\n"
	CLIMsgBgEnabled    = "Revisión en segundo plano activada: el timer se dispara cada 15 minutos y revisa según check_interval.\n"
	CLIMsgBgDisablePl  = "Se desactivaría el timer y se borrarían sus unidades.\n"
	CLIMsgBgDisabled   = "Revisión en segundo plano desactivada.\n"
)

// flagErrorPrefixes are pflag's error prefixes and their Spanish text.
var CLIFlagErrorPrefixes = [][2]string{
	{"unknown flag: ", "opción desconocida: "},
	{"unknown shorthand flag: ", "opción corta desconocida: "},
	{"flag needs an argument: ", "la opción necesita un valor: "},
	{"invalid argument ", "valor no válido "},
	{"bad flag syntax: ", "opción mal escrita: "},
}
