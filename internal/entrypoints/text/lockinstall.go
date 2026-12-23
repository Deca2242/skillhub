package text

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
)

// Texts of installing another machine's global lock (docs/design-v4.md
// section 3). Everything that comes from that lock is escaped and every line
// of the list and of the review fits in 80 columns.

// Help and usage errors of skills install --from-lock.
var (
	FlagFromLock = "instala las skills de un `lock` global de npx skills traído de otra máquina"
	FlagSkill    = "con --from-lock, instala solo esta skill (`nombre`); se puede repetir"
	FlagRecorded = "con --from-lock, instala la versión que registra el lock cuando guarda su commit"

	InstallLockLong = "Con --from-lock <ruta> no se da <origen>: se instalan las skills de un lock global de npx skills traído de otra máquina. Ese lock no es de confianza: se vuelve a leer y a revisar todo, nunca se copia su URL ni su entrada, y se muestran los problemas de cada skill. Sin --skill se eligen las de GitHub que faltan aquí; las de sitios web solo si las pides con --skill. --recorded instala la versión registrada cuando el lock guarda el commit; sin él, la actual. Todo se revisa y se aprueba junto, y se deshace como una sola operación. Máximo 25 por vez. --json necesita --dry-run o --yes --plan <id>."

	LockNeedsSource = "con --from-lock el comando no lleva <origen>: las skills salen del lock"
	LockOnlyFlags   = "--skill, --recorded y --json solo se usan con --from-lock"
	LockJSONNeeds   = "--json necesita --dry-run o --yes --plan <id>: con JSON no se hace ninguna pregunta"
	LockNothing     = "No hay ninguna skill que instalar. Para instalar una de un sitio web, pídela con --skill <nombre>.\n"
)

// LockHeader is the first line of the classified list.
func LockHeader(path string, n int) string {
	// The path is the user's own input: it is shown whole.
	return fmt.Sprintf(tr("Desde %s · %s", "From %s · %s"), SafeLine(path), skillCount(n)) + "\n"
}

func skillCount(n int) string {
	if n == 1 {
		return tr("1 skill", "1 skill")
	}
	return fmt.Sprintf(tr("%d skills", "%d skills"), n)
}

// LockList is the classified list: a mark for the chosen rows, the name, the
// origin and the state, on a second line when they do not fit together.
func LockList(rows []app.LockRow, chosen []string) string {
	width := 0
	for _, r := range rows {
		width = max(width, ansi.StringWidth(SafeLine(r.Key)))
	}
	width = min(width, 24)
	var b strings.Builder
	for _, r := range rows {
		mark := "[ ]"
		if slices.Contains(chosen, r.Key) {
			mark = "[x]"
		}
		name := fitCapWidth(SafeLine(r.Key), 40)
		head := " " + mark + " " + name + strings.Repeat(" ", max(0, width-ansi.StringWidth(name))) + "  " + lockOrigin(r)
		state := LockRowState(r)
		if line := head + "  " + state; ansi.StringWidth(line) <= capMaxWidth {
			b.WriteString(line + "\n")
			continue
		}
		b.WriteString(fitCapWidth(head, capMaxWidth) + "\n" + fitCapWidth("       "+state, capMaxWidth) + "\n")
	}
	return b.String()
}

func lockOrigin(r app.LockRow) string {
	switch {
	case r.Source == "":
		return "—"
	case r.Site != "" || r.Status == app.LockWeb || string(r.OriginKind) == "well-known":
		return tr("web ", "web ") + SafeLine(r.Source)
	}
	return tr("github ", "github ") + SafeLine(r.Source)
}

// LockRowState says in plain words what a row's status and reason mean. Every
// value has its own text.
func LockRowState(r app.LockRow) string {
	switch r.Status {
	case app.LockInstallable:
		return tr("se puede instalar", "can be installed")
	case app.LockWeb:
		return tr("web: pídela con --skill", "website: ask for it with --skill")
	case app.LockAlreadyInstalled:
		return tr("ya está instalada", "already installed")
	case app.LockDisabled:
		return tr("desactivada aquí: usa «skills enable»", "disabled here: use “skills enable”")
	case app.LockMissingFolder:
		return tr("en tu lock sin carpeta: mira «doctor»", "in your lock with no folder: see “doctor”")
	case app.LockPinnedRef:
		return fmt.Sprintf(tr("no instalable: fija el ref %s", "not installable: pins the ref %s"), SafeLine(r.Ref))
	}
	reason, ok := lockReasons()[string(r.Reason)]
	if !ok {
		reason = SafeLine(string(r.Reason))
	}
	if r.Status == app.LockConflict {
		return fmt.Sprintf(tr("no se toca: %s", "left alone: %s"), reason)
	}
	return fmt.Sprintf(tr("no instalable: %s", "not installable: %s"), reason)
}

// lockReasons are the reasons of a conflict or of an unsupported row, keyed by
// app.LockReason.
func lockReasons() map[string]string {
	return map[string]string{
		"different_origin":  tr("aquí viene de otro origen", "here it comes from another source"),
		"manual_folder":     tr("hay una carpeta tuya con ese nombre", "a folder of yours has that name"),
		"unreadable_parked": tr("no se lee su registro desactivado", "its disabled record cannot be read"),
		"invalid_key":       tr("el nombre no es válido", "the name is not valid"),
		"reserved_key":      tr("el nombre está reservado", "the name is reserved"),
		"renamed":           tr("se instaló con otro nombre", "it was installed under another name"),
		"local":             tr("viene de una carpeta local", "it comes from a local folder"),
		"git":               tr("viene de un git que no es GitHub", "it comes from a git other than GitHub"),
		"source_type":       tr("tipo de origen no admitido", "unsupported kind of source"),
		"incomplete":        tr("la entrada del lock está incompleta", "the lock entry is incomplete"),
		"web_invalid_url":   tr("la dirección web no es válida", "the web address is not valid"),
		"web_host_mismatch": tr("la dirección web no coincide con el origen", "the web address does not match the source"),
	}
}

// LockReviewHeader starts the review of the prepared skills.
func LockReviewHeader(n int, recorded bool) string {
	s := fmt.Sprintf(tr("\nRevisión: %s\n", "\nReview: %s\n"), skillCount(n))
	if recorded {
		s += tr("Se instala la versión registrada en el lock.\n", "The version the lock records is installed.\n") + LockRecordedNotice() + "\n"
	}
	return s + "\n"
}

// LockRecordedNotice warns that the lock chooses the commit: GitHub serves
// commits of a fork through the original repository.
func LockRecordedNotice() string {
	return tr("Ese commit lo elige el lock y puede venir de un fork: lee el contenido.",
		"The lock chooses that commit and it may come from a fork: read the content.")
}

// LockReviewSkill heads the review of one prepared skill: where it comes
// from, its version, how it compares with the other machine and its risk.
func LockReviewSkill(p app.LockPrepared) string {
	rev := p.Revision
	version := fmt.Sprintf(tr("commit %s", "commit %s"), SafeLine(short(rev.Commit)))
	if rev.Site != "" {
		version = tr("el contenido actual del sitio (no publica commits)", "the current content of the website (it publishes no commits)")
	}
	var b strings.Builder
	line := func(s string) { b.WriteString(fitCapWidth(s, capMaxWidth) + "\n") }
	line(fmt.Sprintf("%s  (%s)", SafeLine(p.Row.Key), lockOrigin(p.Row)))
	line(fmt.Sprintf(tr("  Versión: %s; %s", "  Version: %s; %s"), version, lockMatchText(p.Match)))
	line(fmt.Sprintf(tr("  Riesgo: %s", "  Risk: %s"), labelList(rev.Prepared.Labels)))
	return b.String()
}

func lockMatchText(m app.LockMatch) string {
	switch m {
	case app.LockSame:
		return tr("igual que en la otra máquina", "same as on the other machine")
	case app.LockChanged:
		return tr("cambió desde entonces", "changed since then")
	}
	return tr("no se puede comparar", "cannot be compared")
}

// LockAgents names the agents the whole batch reaches.
func LockAgents(targets []string) string {
	return fitCapWidth(fmt.Sprintf(tr("Agentes: %s", "Agents: %s"), joinSafe(targets)), capMaxWidth) + "\n"
}

// LockReadContent says how to read all the content before approving it.
func LockReadContent() string {
	return tr("Para leer antes todo el contenido, repite el comando con --dry-run.\n",
		"To read all the content first, repeat the command with --dry-run.\n")
}

// LockLeftOut lists the chosen skills that could not be prepared.
func LockLeftOut(failed []app.LockFailure, rows []app.LockRow) string {
	if len(failed) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(tr("\nQuedan fuera:\n", "\nLeft out:\n"))
	for _, f := range failed {
		var row app.LockRow
		if i := slices.IndexFunc(rows, func(r app.LockRow) bool { return r.Key == f.Key }); i >= 0 {
			row = rows[i]
		}
		b.WriteString(fitCapWidth("  "+SafeLine(f.Key)+":", capMaxWidth) + "\n")
		for _, l := range strings.Split(ansi.Wordwrap(LockFailureReason(f, row), capMaxWidth-4, ""), "\n") {
			b.WriteString("    " + fitCapWidth(l, capMaxWidth-4) + "\n")
		}
	}
	return b.String()
}

// LockFailureReason explains why a row could not be prepared.
func LockFailureReason(f app.LockFailure, row app.LockRow) string {
	return lockFailure(f, row, Refusal)
}

// lockFailure words a failure with refuse, the CLI's or the TUI's refusals.
func lockFailure(f app.LockFailure, row app.LockRow, refuse func(error, app.Request) (string, bool)) string {
	req := app.Request{Action: app.ActionInstall, Key: f.Key,
		Install: &app.InstallRequest{Revision: app.Revision{Key: f.Key, Input: row.Source, Repo: row.Source}}}
	if msg, ok := refuse(f.Err, req); ok {
		return msg
	}
	return SafeLine(f.Err.Error())
}

// LockPartial is the closing error of a run that left some skills out.
func LockPartial(n int) string {
	return fmt.Sprintf(tr("quedaron fuera %s: mira la lista «Quedan fuera»", "%s left out: see the “Left out” list"), skillCount(n))
}

// LockNotPrepared is the error of a run that prepared no skill.
func LockNotPrepared() string {
	return tr("no se pudo preparar ninguna skill; no se cambió nada", "no skill could be prepared; nothing was changed")
}

// LockReadProblem explains a lock file that cannot be opened.
func LockReadProblem(path string, err error) (string, bool) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf(tr("no existe el archivo %s", "the file %s does not exist"), SafeLine(path)), true
	case errors.Is(err, fs.ErrPermission):
		return fmt.Sprintf(tr("no hay permiso para leer %s", "no permission to read %s"), SafeLine(path)), true
	}
	return "", false
}

// lockRefusal explains the refusals of a lock install; tui words them without
// commands or flags.
func lockRefusal(err error, tui bool) (string, bool) {
	var sel *app.LockSelectionError
	if errors.As(err, &sel) {
		return fmt.Sprintf(tr("«%s» no se puede instalar: %s", "“%s” cannot be installed: %s"),
			SafeLine(sel.Row.Key), LockRowState(sel.Row)), true
	}
	if errors.Is(err, app.ErrLockBatchStale) {
		if tui {
			return tr("otra preparación reemplazó las copias de este lote; vuelve a empezar desde Instalar (3)", "another preparation replaced the copies of this batch; start again from Install (3)"), true
		}
		return tr("otra preparación reemplazó las copias de este lote; vuelve a ejecutar el comando", "another preparation replaced the copies of this batch; run the command again"), true
	}
	var re *app.RefusalError
	if !errors.As(err, &re) {
		return "", false
	}
	switch re.Kind {
	case app.ErrForeignLockNotRegular:
		return tr("el lock no es un archivo normal", "the lock is not a regular file"), true
	case app.ErrForeignLockTooLarge:
		return tr("el lock es demasiado grande (máximo 1 MiB); no se leyó", "the lock is too large (1 MiB at most); it was not read"), true
	case app.ErrForeignLockVersion:
		return tr("el lock no tiene la versión 3 de npx skills", "the lock is not version 3 of npx skills"), true
	case app.ErrForeignLockTooManyEntries:
		return tr("el lock tiene demasiadas entradas (máximo 200)", "the lock has too many entries (200 at most)"), true
	case app.ErrForeignLockDuplicateKey:
		return tr("el lock repite un nombre; no se usa", "the lock repeats a name; it is not used"), true
	case app.ErrForeignLockMalformed:
		return tr("el lock está mal formado", "the lock is malformed"), true
	case app.ErrLockRowNotFound:
		// The key travels quoted at the end of the message.
		_, quoted, _ := strings.Cut(re.Err.Error(), app.ErrLockRowNotFound.Error()+": ")
		key, uerr := strconv.Unquote(quoted)
		if uerr != nil {
			key = quoted
		}
		return fmt.Sprintf(tr("no hay ninguna skill «%s» en ese lock", "there is no skill “%s” in that lock"), SafeLine(key)), true
	case app.ErrLockBatchTooLarge:
		if tui {
			return fmt.Sprintf(tr("se pueden instalar como máximo %d skills a la vez; marca menos", "at most %d skills can be installed at once; mark fewer"), app.MaxLockBatch), true
		}
		return fmt.Sprintf(tr("se pueden instalar como máximo %d skills a la vez; elige con --skill", "at most %d skills can be installed at once; choose with --skill"), app.MaxLockBatch), true
	case app.ErrNoRecordedCommit:
		if tui {
			return tr("el lock no registra el commit de esa skill; instálala en su versión actual", "the lock records no commit for that skill; install its current version"), true
		}
		return tr("el lock no registra el commit de esa skill; quita --recorded para instalar la actual", "the lock records no commit for that skill; remove --recorded to install the current one"), true
	case app.ErrLockNothingPrepared:
		return LockNotPrepared(), true
	case app.ErrSkillTooLarge:
		return tr("la skill supera los límites de descarga (cantidad de archivos o tamaño)", "the skill exceeds the download limits (number of files or size)"), true
	case app.ErrSkillUnsupportedFiles:
		return tr("la skill tiene un enlace, un submódulo o un nombre que skillhub no escribe", "the skill holds a link, a submodule or a name skillhub does not write"), true
	}
	return "", false
}

// LockBatchNames lists the skills a plan installs, or undoes installing.
func LockBatchNames(p app.Proposal) []string {
	var names []string
	if p.Batch != nil {
		for _, s := range p.Batch.Skills {
			names = append(names, s.Key)
		}
		return names
	}
	for _, s := range p.Steps {
		switch s.Kind {
		case "lockAdd", "lockRemove", "lockRemoveLast":
			if s.Name != "" && !slices.Contains(names, s.Name) {
				names = append(names, s.Name)
			}
		}
	}
	slices.Sort(names)
	return names
}

// SkillsNamed is "3 skills: a, b, c", escaped.
func SkillsNamed(keys []string) string {
	return fmt.Sprintf("%s: %s", skillCount(len(keys)), joinSafe(keys))
}

// RecoveredSkills names the skills of a recovered operation of several.
func RecoveredSkills(keys []string) string {
	return fmt.Sprintf(tr("La operación era de %s\n", "The operation was of %s\n"), SkillsNamed(keys))
}

// writeBatch is the plan of a batch: each skill as a single install shows it.
func writeBatch(b *strings.Builder, preview *app.LockInstallPreview) {
	for i, s := range preview.Skills {
		fmt.Fprintf(b, tr("Skill %s:\n", "Skill %s:\n"), SafeLine(s.Key))
		// Only the first one creates a missing lock.
		s.LockCreated = s.LockCreated && i == 0
		writeInstall(b, &s)
	}
}
