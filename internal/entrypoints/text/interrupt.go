package text

// Signal interruption messages of the CLI (docs/design-v4.md section 6).
var (
	CLIMsgFinishingChange       = "terminando el cambio…"
	CLIMsgCanceled              = "interrumpido"
	CLIMsgDeadlineExceeded      = "se agotó el tiempo de espera"
	CLIFmtNotAppliedInterrupted = "no aplicada: %s: %s\n"
)
