package text

import (
	"fmt"

	"github.com/Deca2242/skillhub/internal/app"
)

// Texts of the skills the project lock records and the project lacks
// (docs/design-v3.md 6.4), in the TUI.
var (
	TUIMissingShort         = "Falta en el proyecto"
	TUIMissingWhy           = "El skills-lock.json de este proyecto la registra, pero su carpeta no está."
	TUIActionInstallProject = "[i] Instalar en el proyecto"
	TUICopyKey              = "b"
	TUIActionCopyProject    = "[b] Copiar desde mis globales"
	TUIKeyInstallProject    = "i instalar en el proyecto"
	TUIKeyCopyProject       = "b copiar desde mis globales"
	TUIConfirmFooterWarn    = "a aprobar los avisos • esc no • ↑/↓ desplazar el detalle"
	TUIMissingNeedsApproval = "Este plan tiene avisos: para aprobarlos de forma expresa, pulsa [a]. Con s, y o enter no se aplica nada."
	TUIMissingNoAction      = "No se puede restaurar desde GitHub: "
	TUIMissingOriginLine    = "Origen: %s (%s)"
	TUIMissingCommitLine    = "Commit registrado: %s"
	TUIMissingNoCommitLine  = "El lock no registra un commit fijado."
	TUIMissingGlobalLine    = "Tienes una skill global con el mismo origen y contenido: se puede copiar sin red."
	TUIMissingKeyNotOffered = "Esa acción no está disponible para esta skill."
)

// TUIMissingPanel are the lines of the panel of a missing skill.
func TUIMissingPanel(s app.MissingSkill) []string {
	lines := []string{TUIMissingWhy}
	lines = append(lines, fmt.Sprintf(TUIMissingOriginLine, SafeLine(s.Source), SafeLine(s.SourceType)))
	if s.Commit != "" {
		lines = append(lines, fmt.Sprintf(TUIMissingCommitLine, SafeLine(shortHash(s.Commit))))
	} else if s.Restorable {
		lines = append(lines, TUIMissingNoCommitLine)
	}
	if s.FromGlobal {
		lines = append(lines, TUIMissingGlobalLine)
	}
	if !s.Restorable && !s.FromGlobal {
		lines = append(lines, TUIMissingNoAction+offerReason(s))
	}
	return lines
}

func shortHash(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

func offerReason(app.MissingSkill) string {
	return lookup(offerReasons, app.ReasonMissingNotRestorable)
}

// tuiMissingSummary is the plain summary of the plan that brings a missing
// skill back.
func tuiMissingSummary(p app.Proposal, who string) Summary {
	v := p.Missing
	var s Summary
	name := SafeLine(v.Name)
	if v.FromGlobal {
		s.Question = fmt.Sprintf(tr("¿Copiar %s al proyecto desde tus skills globales?", "Copy %s into the project from your global skills?"), name)
		s.Lines = []string{tr("Se copia tu skill global, que tiene el mismo origen y contenido que registra el lock. No usa la red.", "Your global skill is copied; it has the same origin and content the lock records. It does not use the network.")}
	} else {
		s.Question = fmt.Sprintf(tr("¿Instalar %s en el proyecto?", "Install %s in the project?"), name)
		s.Lines = []string{fmt.Sprintf(tr("Se descarga de nuevo desde %s, en el commit %s.", "It is downloaded again from %s, at commit %s."), SafeLine(v.Source), SafeLine(shortHash(v.Commit)))}
	}
	s.Lines = append(s.Lines, tr("El skills-lock.json del proyecto no se toca.", "The project's skills-lock.json is not touched."))
	if v.Tip {
		s.Lines = append(s.Lines, tr("AVISO: el lock no registra un commit; se instala la punta del repositorio, resuelta al commit mostrado.", "WARNING: the lock records no commit; the tip of the repository is installed, resolved to the commit shown."))
	}
	if v.HashMismatch {
		s.Lines = append(s.Lines, tr("AVISO: el contenido ya no coincide con lo bloqueado.", "WARNING: the content no longer matches what was locked."))
	}
	if v.NeedsApproval {
		s.Lines = append(s.Lines, TUIMissingNeedsApproval)
	}
	s.Lines = append(s.Lines, tr("Se deshace con z enseguida, o desde el Historial (h): quita la carpeta y deja la entrada del lock.", "Undo it with z right away, or from History (h): it removes the folder and keeps the lock entry."))
	_ = who
	return s
}
