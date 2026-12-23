package text

// User-facing texts of the TUI, in neutral Spanish (S11).
var (
	TUIAppTitle = "skillhub"

	TUIColSkillName   = "Nombre"
	TUIColSkillOrigin = "Origen"
	TUIColSkillHarns  = "Agentes"
	TUIColSkillState  = "Estado"
	TUIColSkillIssues = "Problemas"

	TUIColUpdTarget = "Destino"
	TUIColUpdID     = "Candidato"
	TUIColUpdCommit = "Commit"
	TUIColUpdState  = "Estado"
	TUIColUpdLabels = "Etiquetas"

	TUIColHistAt       = "Fecha"
	TUIColHistAction   = "Acción"
	TUIColHistTarget   = "Destino"
	TUIColHistVersions = "Versiones"
	TUIColHistSnapshot = "Snapshot"
	TUIColHistDetail   = "Detalle"

	TUIMsgEmpty            = "ninguno"
	TUIMsgYes              = "sí"
	TUIMsgNo               = "no"
	TUIMsgNoSkills         = "No se encontraron skills instaladas."
	TUIMsgAllSkillsIgnored = "Todas las skills están ignoradas. Pulsa f hasta «ignoradas» o c en Ajustes para volver a verlas."
	TUIMsgNoHistory        = "No hay entradas en el historial."
	TUIMsgFilterPrompt     = "Filtro: "
	TUIMsgChecking         = "Revisando actualizaciones..."
	TUIMsgApplying         = "Aplicando actualización..."
	TUIMsgApplyingAll      = "Aplicando actualizaciones..."
	TUIMsgSkipping         = "Omitiendo actualización..."
	TUIMsgUndoing          = "Deshaciendo aplicación..."
	TUIMsgRecovering       = "Recuperando operación interrumpida..."
	TUIMsgLoadingDiff      = "Cargando diff..."
	TUIMsgLoadingData      = "Cargando datos..."
	TUIMsgReloading        = "Recargando inventario local..."
	TUIMsgReloaded         = "Inventario recargado."
	TUIMsgLoadFailed       = "No se pudieron cargar los datos; el motivo aparece abajo."
	TUIMsgRejectedReplaced = "Aprobación rechazada: el candidato %s cambió durante la revisión. Se cargó el candidato actual."
	TUIMsgBlockedNoApply   = "El candidato %s está bloqueado (%s) y no se puede aplicar."
	TUIMsgExcludedLocal    = "modificada localmente (aplicar una por una)"
	TUIMsgLocallyModified  = "Aviso: esta skill fue modificada localmente. Aplicar reemplaza tus cambios con la versión del autor (se guarda una copia permanente)."

	TUIMsgDiffLabel          = "Vista: instalada → upstream"
	TUIMsgDiffUserLabel      = "Tus cambios (registrada → instalada)"
	TUIMsgDiffAuthorLabel    = "Cambios del autor (registrada → upstream)"
	TUIMsgDiffRegisteredGone = "La versión registrada ya no está en upstream:\nsolo se muestra el diff de instalada a upstream."
	TUIMsgDiffLocalNotice    = "Esta skill tiene cambios locales: aplicar la actualización\nlos reemplaza con la versión del autor."
	TUIMsgDiffBinary         = "(archivo binario)"
	TUIMsgDiffEmpty          = "(sin diferencias de texto)"

	TUIMsgErrStateLocked       = "Otro proceso de skillhub está trabajando; vuelve a intentarlo en un momento."
	TUIMsgErrInterrupted       = "Hay una operación interrumpida; pulsa ctrl+r o f5 (o vuelve a abrir skillhub) para recuperarla antes de continuar."
	TUIMsgErrInstalledChanged  = "Aprobación rechazada: la carpeta instalada cambió. Pulsa r para volver a revisar."
	TUIMsgErrStagedChanged     = "Aprobación rechazada: la copia preparada cambió. Pulsa r para volver a revisar."
	TUIMsgErrCandidateReplaced = "Aprobación rechazada: el candidato cambió durante la revisión. Pulsa r para volver a revisar."
	TUIMsgErrRejected          = "Aprobación rechazada. Pulsa r para volver a revisar."
	TUIMsgErrNothingToUndo     = "No hay ninguna aplicación que deshacer."
	TUIMsgErrSnapshotNotFound  = "No existe ese snapshot."
	TUIMsgErrAmbiguous         = "«%s» corresponde a varias skills: %s"
	TUIMsgErrUnknownSetting    = "Ajuste desconocido."
	TUIMsgErrGeneric           = "Ocurrió un error inesperado al ejecutar la operación. Vuelve a intentarlo o revisa el detalle en la CLI."

	TUIMsgIgnoreComma = "No se puede ignorar desde aquí un nombre con coma; añádelo en settings.toml."

	TUIMsgBgOn  = "activada"
	TUIMsgBgOff = "desactivada"

	TUIMsgCmdEnable  = "skillhub background enable"
	TUIMsgCmdDisable = "skillhub background disable"

	TUIMsgIntervalTooShort = "El intervalo mínimo es de 15 minutos."
	TUIMsgInvalidInterval  = "Intervalo inválido (ejemplo: 1h, 30m)."
	TUIMsgSettingsSaved    = "Ajustes guardados."
	TUIMsgIgnoredAdded     = "Se añadió %q a ignoradas (pulsa f hasta ignoradas o c en Ajustes para volver a verla)."

	TUIMsgOutcomeApplied  = "aplicada"
	TUIMsgOutcomeRejected = "rechazada (revisar de nuevo)"
	TUIMsgOutcomeFailed   = "fallida y revertida"
	TUIMsgOutcomeExcluded = "excluida"

	TUIMsgConfirmApplyPrompt    = "¿Aplicar esta actualización? (s/n)"
	TUIMsgConfirmApplyAllPrompt = "¿Aplicar las actualizaciones incluidas? (s/n)"
	TUIMsgConfirmUndoPrompt     = "La carpeta cambió después de aplicar. Se guardó una copia en %s. ¿Deshacer de todos modos? (s/n)"
	TUIMsgRecoverPrompt         = "Pulsa r o enter para recuperar la versión anterior, o q para salir."

	TUIMsgInterruptedTitle = "Operación interrumpida detectada"
	TUIMsgInterruptedNote  = "La TUI no repara operaciones automáticamente. Recupera la versión anterior antes de continuar."

	TUIMsgHelpTitle = "Atajos de teclado"
	TUIMsgHelpClose = "Pulsa ? o esc para cerrar la ayuda."

	TUIMsgTUINilApp = "skillhub: la aplicación no se pudo inicializar.\n"
)
