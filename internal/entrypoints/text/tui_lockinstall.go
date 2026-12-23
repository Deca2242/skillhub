package text

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
)

// The TUI's words for installing another machine's lock. The list, the review
// and the refusals reuse the CLI's texts; only what names a command or a flag
// is worded again, with the key that does it here.

// TUILockReading and TUILockPreparing are shown while the app works.
func TUILockReading() string { return tr("Leyendo el lock...", "Reading the lock...") }

func TUILockPreparing(n int) string {
	return fmt.Sprintf(tr("Preparando %s...", "Preparing %s..."), skillCount(n))
}

// TUILockOrigin is where a row comes from.
func TUILockOrigin(r app.LockRow) string { return lockOrigin(r) }

// TUILockState is LockRowState in the TUI's words; recorded tells the rows
// that the recorded version leaves out before anything is prepared.
func TUILockState(r app.LockRow, recorded bool) string {
	switch {
	case recorded && r.Status == app.LockWeb:
		return tr("quedará fuera: una web no publica commits", "left out: a website publishes no commits")
	case recorded && r.Status == app.LockInstallable && r.Commit == "":
		return tr("quedará fuera: el lock no registra su commit", "left out: the lock records no commit for it")
	}
	switch r.Status {
	case app.LockWeb:
		return tr("web: márcala si la quieres", "website: mark it if you want it")
	case app.LockDisabled:
		return tr("desactivada aquí: actívala en Skills con [a]", "disabled here: enable it in Skills with [a]")
	case app.LockMissingFolder:
		return tr("en tu lock sin carpeta: mira Salud (4)", "in your lock with no folder: see Health (4)")
	}
	return LockRowState(r)
}

// TUILockVersion is the version the batch installs and the key to change it.
func TUILockVersion(recorded bool) string {
	if recorded {
		return tr("Versión: registrada en el lock (v: actual)", "Version: recorded in the lock (v: current)")
	}
	return tr("Versión: actual (v: la registrada en el lock)", "Version: current (v: the one the lock records)")
}

// TUILockMarked counts the marked rows against the limit of one batch.
func TUILockMarked(n int) string {
	return fmt.Sprintf(tr("Marcadas: %d (máximo %d por vez)", "Marked: %d (at most %d at once)"), n, app.MaxLockBatch)
}

// TUILockPreselected tells that not every preselected row could be marked.
func TUILockPreselected() string {
	return fmt.Sprintf(tr("Hay más de %d para instalar: se marcaron las primeras %d.", "There are more than %d to install: the first %d were marked."), app.MaxLockBatch, app.MaxLockBatch)
}

func TUILockFull() string {
	return fmt.Sprintf(tr("Ya hay %d marcadas, el máximo; desmarca una para marcar otra.", "%d are already marked, the most allowed; unmark one to mark another."), app.MaxLockBatch)
}

func TUILockNoneMarked() string {
	return tr("No hay ninguna skill marcada: marca con espacio.", "No skill is marked: mark one with space.")
}

// TUILockEmpty is shown for a lock without skills.
func TUILockEmpty() string { return tr("El lock no tiene skills.", "The lock has no skills.") }

// TUILockRange tells which rows of a list or lines of a text are on screen.
func TUILockRange(from, to, total int) string {
	return fmt.Sprintf(tr("%d–%d de %d", "%d–%d of %d"), from, to, total)
}

// TUILockReviewTitle heads the review: how many are ready and how many not.
func TUILockReviewTitle(ready, left int, recorded bool) string {
	s := strings.TrimSpace(LockReviewHeader(ready, false))
	switch {
	case left == 1:
		s += tr(" · 1 queda fuera", " · 1 left out")
	case left > 1:
		s += fmt.Sprintf(tr(" · %d quedan fuera", " · %d left out"), left)
	}
	if recorded {
		s += tr(" · versión registrada", " · recorded version")
	}
	return s
}

// TUILockReviewRow is the line of a prepared skill in the review.
func TUILockReviewRow(p app.LockPrepared, width int) string {
	return lockName(p.Row.Key, width) + "  " + lockMatchText(p.Match)
}

// TUILockReviewMark returns the short risk or capability marker appended to a
// prepared row in the batch review list. Low-risk skills with no detected
// capabilities return an empty string.
func TUILockReviewMark(risk Risk, hasCaps, unread bool) string {
	switch {
	case unread:
		return " · " + capTagUnread
	case risk != RiskLow && hasCaps:
		return " · " + risk.Icon() + " " + risk.Word() + " · " + tr("capacidades", "caps")
	case risk != RiskLow:
		return " · " + risk.Icon() + " " + risk.Word()
	case hasCaps:
		return " · " + tr("capacidades", "caps")
	default:
		return ""
	}
}

// LockBatchCapEntry summarizes one prepared skill's risk and detected
// capabilities for the batch confirmation screen.
type LockBatchCapEntry struct {
	Key     string
	Risk    Risk
	Caps    []app.Capability
	Unread  bool
	CapsErr bool
}

// LockBatchSummaryLines formats the batch confirmation block: one line per
// skill with non-low risk, detected capabilities, or unread/failed analysis,
// plus a single count line for all remaining low-risk skills without detected
// capabilities.
func LockBatchSummaryLines(entries []LockBatchCapEntry) []string {
	if len(entries) == 0 {
		return nil
	}
	var lines []string
	quiet := 0
	for _, e := range entries {
		hasCaps := len(e.Caps) > 0 || e.Unread || e.CapsErr
		if e.Risk == RiskLow && !hasCaps {
			quiet++
			continue
		}
		var parts []string
		if e.Risk != RiskLow {
			parts = append(parts, e.Risk.Icon()+" "+e.Risk.Word())
		}
		if e.CapsErr {
			parts = append(parts, capTagUnread+" "+tr("(no se pudo analizar)", "(could not analyze)"))
		} else {
			for _, c := range e.Caps {
				parts = append(parts, CapabilityName(c))
			}
			if e.Unread {
				parts = append(parts, capTagUnread)
			}
		}
		lines = append(lines, "  "+SafeLine(e.Key)+": "+strings.Join(parts, ", "))
	}
	if quiet > 0 {
		if quiet == 1 {
			lines = append(lines, tr("  Otra 1 skill: riesgo bajo, sin capacidades detectadas (lee el diff).", "  1 other skill: low risk, no capabilities detected (read the diff)."))
		} else {
			lines = append(lines, fmt.Sprintf(tr("  Otras %d skills: riesgo bajo, sin capacidades detectadas (lee el diff).", "  %d other skills: low risk, no capabilities detected (read the diff)."), quiet))
		}
	}
	return append([]string{tr("Riesgo y capacidades del lote:", "Batch risk and capabilities:")}, lines...)
}

// lockName pads or cuts a name to its column.
func lockName(key string, width int) string {
	name := ansi.Truncate(SafeLine(key), width, "…")
	return name + strings.Repeat(" ", max(0, width-ansi.StringWidth(name)))
}

// TUILockLeftRow is the line of a skill that could not be prepared.
func TUILockLeftRow(f app.LockFailure, row app.LockRow, width int) string {
	return fmt.Sprintf(tr("%s  quedó fuera: %s", "%s  left out: %s"), lockName(f.Key, width), TUILockFailure(f, row))
}

// TUILockFailure is LockFailureReason in the TUI's words.
func TUILockFailure(f app.LockFailure, row app.LockRow) string {
	return lockFailure(f, row, TUIRefusal)
}

func TUILockNothingPrepared() string { return LockNotPrepared() }

// TUILockContentTitle heads the full content of one skill.
func TUILockContentTitle(key string) string {
	return fmt.Sprintf(tr("Contenido de %s que se instalaría", "Content of %s that would be installed"), SafeLine(key))
}

// The keys of each step, shown in the footer.
func TUILockListKeys() string {
	return tr("↑/↓ mover • espacio marcar • v versión • enter preparar • esc cancelar", "↑/↓ move • space mark • v version • enter prepare • esc cancel")
}

func TUILockReviewKeys() string {
	return tr("↑/↓ skill • pgup/pgdn detalle • enter contenido • i agentes • esc volver", "↑/↓ skill • pgup/pgdn detail • enter content • i agents • esc back")
}

func TUILockContentKeys() string {
	return tr("↑/↓ pgup/pgdn desplazar • enter/esc volver", "↑/↓ pgup/pgdn scroll • enter/esc back")
}

// maxLockNames is how much of a batch's names a summary holds before it cuts
// them: the whole batch of 25 usual names fits.
const maxLockNames = 300

// tuiLockNames joins the names, saying how many more there are when they would
// push the confirmation off a 24 line terminal: the
// detail and History still list them all.
func tuiLockNames(names []string) string {
	all := joinSafe(names)
	if len(all) <= maxLockNames {
		return all
	}
	n := 0
	for size := 0; n < len(names); n++ {
		if size += len(SafeLine(names[n])) + 2; size > maxLockNames {
			break
		}
	}
	return fmt.Sprintf(tr("%s y %d más (detalle: v)", "%s and %d more (detail: v)"), joinSafe(names[:n]), len(names)-n)
}
