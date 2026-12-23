package text

import (
	"fmt"
	"strings"

	"github.com/Deca2242/skillhub/internal/app"
)

// The texts of copying skills into the current project (docs/design-v3.md
// 6.3): the plan the user approves, the warnings about what is copied with
// less than its origin had, and the CLI command and its help.

// The command skillhub project copy.
var (
	ProjectShort = "Gestiona las skills del proyecto actual"
	CopyUse      = "copy --from <ruta|global> [--theme <id>]... [--skill <nombre>]... [--dry-run] [--yes --plan <id>]"
	CopyShort    = "Copia skills de otro proyecto o de tus skills globales al proyecto actual"
	CopyLong     = "Copia skills al proyecto actual (la carpeta desde la que ejecutas el comando), desde otro proyecto o desde tus skills globales.\n\n" +
		"Con --skill y --theme eliges qué copiar: --theme copia todas las skills de ese tema (los ids están al final de esta ayuda), y --skill, una por nombre; se pueden repetir y combinar. " +
		"Sin ninguno de los dos, el comando solo lista lo que ofrece el origen, por tema, y marca las que ya están en este proyecto.\n\n" +
		"Se copian los archivos reales, nunca un enlace que apunte fuera del proyecto, y se dejan como los dejaría «npx skills add»: la carpeta en .agents/skills, el enlace en .claude/skills y, si la skill tiene procedencia, su entrada en skills-lock.json. " +
		"Una skill que ya está en el proyecto no se copia ni se reemplaza. skillhub no ejecuta git: subir las skills al repositorio es decisión tuya.\n\n" +
		"Con --dry-run solo muestra el plan; sin él, pide confirmación, o se aprueba con --yes --plan <id>. Se deshace con «skillhub undo»."
	FlagCopyFrom  = "origen: la ruta de otro proyecto, o «global» para tus skills globales"
	FlagCopyTheme = "copia todas las skills de este tema (se puede repetir)"
	FlagCopySkill = "copia esta skill por su nombre (se puede repetir)"
)

// copyOrigin names where a copy comes from.
func copyOrigin(from string) string {
	if from == app.CopyFromGlobal {
		return tr("tus skills globales", "your global skills")
	}
	return SafeLine(from)
}

// CopyOrigin is copyOrigin for the TUI.
func CopyOrigin(from string) string { return copyOrigin(from) }

func copyTitle(p app.Proposal) string {
	if p.Copy == nil {
		return tr("Copiar skills a este proyecto", "Copy skills into this project")
	}
	return fmt.Sprintf(tr("Copiar %d skills a este proyecto desde %s", "Copy %d skills into this project from %s"), len(p.Copy.Skills), copyOrigin(p.Copy.From))
}

func writeCopy(b *strings.Builder, c *app.CopyPreview) {
	if c.Layout == app.CopyLayoutInverted {
		b.WriteString(tr("Distribución: la carpeta real en .claude/skills y el enlace en .agents/skills, como ya está este proyecto.\n", "Layout: the real folder in .claude/skills and the link in .agents/skills, as this project already is.\n"))
	} else {
		b.WriteString(tr("Distribución: la carpeta real en .agents/skills y el enlace en .claude/skills, como la deja «npx skills add».\n", "Layout: the real folder in .agents/skills and the link in .claude/skills, as “npx skills add” leaves it.\n"))
	}
	b.WriteString(tr("Skills:\n", "Skills:\n"))
	for _, s := range c.Skills {
		lock := tr("sin entrada en el lock", "no lock entry")
		if s.LockEntry {
			lock = tr("con su entrada en skills-lock.json", "with its entry in skills-lock.json")
		}
		linked := ""
		if s.Linked {
			linked = tr("; en el origen es un enlace: se copian sus archivos", "; in the origin it is a link: its files are copied")
		}
		fmt.Fprintf(b, "  - %s → %s (%s%s)\n", SafeLine(s.Name), SafeLine(s.Folder), lock, linked)
	}
	if len(c.Warnings) > 0 {
		b.WriteString(tr("Avisos:\n", "Warnings:\n"))
		for _, w := range c.Warnings {
			fmt.Fprintf(b, "  - %s\n", CopyWarning(w))
		}
	}
	if c.LockReformatted {
		b.WriteString(tr("El skills-lock.json del proyecto no está escrito como lo escribe «npx skills» (sangría de 2 espacios y saltos de línea LF): se reescribe entero con ese formato, sin cambiar ninguna de sus entradas.\n", "The project's skills-lock.json is not written the way “npx skills” writes it (2-space indent and LF line endings): it is rewritten whole in that format, with none of its entries changed.\n"))
	}
	if c.OtherAgentsNotLinked {
		b.WriteString(tr("Solo se escriben .agents/skills y .claude/skills: las carpetas de otros agentes no se enlazan.\n", "Only .agents/skills and .claude/skills are written: the skills folders of other agents are not linked.\n"))
	}
	b.WriteString(tr("skillhub no ejecuta git en el proyecto: subir estas skills al repositorio es decisión tuya.\n", "skillhub does not run git in the project: committing these skills to the repository is up to you.\n"))
}

// CopyWarning says in one sentence why a skill is copied with less than its
// origin had.
func CopyWarning(w app.CopyWarning) string {
	name := SafeLine(w.Skill)
	switch w.Code {
	case app.CopyWarnOriginLocal:
		return fmt.Sprintf(tr("«%s»: se copia la carpeta sin entrada en el lock; su origen es local o un paquete de node_modules y no se registra", "“%s”: the folder is copied with no lock entry; its origin is local or a node_modules package and is not recorded"), name)
	case app.CopyWarnOriginModified:
		return fmt.Sprintf(tr("«%s»: se copia sin entrada en el lock; sus archivos ya no coinciden con lo que registra su origen (o este no registra nada), y una entrada así no describiría lo copiado", "“%s”: it is copied with no lock entry; its files no longer match what its origin records (or it records nothing), and such an entry would not describe what is copied"), name)
	case app.CopyWarnOriginIncomplete:
		return fmt.Sprintf(tr("«%s»: se copian solo los archivos; su procedencia está incompleta y el lock del proyecto no permite restaurarla", "“%s”: only the files are copied; its provenance is incomplete and the project lock cannot restore it"), name)
	case app.CopyWarnOriginUnsupported:
		return fmt.Sprintf(tr("«%s»: se copian solo los archivos; skillhub no escribe ese tipo de origen en el lock del proyecto", "“%s”: only the files are copied; skillhub does not write that kind of origin in the project lock"), name)
	case app.CopyWarnRefDropped:
		return fmt.Sprintf(tr("«%s»: su entrada fijaba un ref y no se copia; «npx skills update» seguirá la rama por defecto", "“%s”: its entry pinned a ref, which is not copied; “npx skills update” will follow the default branch"), name)
	case app.CopyWarnLockUnread:
		return fmt.Sprintf(tr("«%s»: no se pudo leer el lock del origen; se copian solo los archivos", "“%s”: the lock of the origin could not be read; only the files are copied"), name)
	}
	return fmt.Sprintf("%s: %s", name, SafeLine(w.Code))
}

// CopyOffer lists what an origin offers by theme, for the command without a
// selection: marked with «ya está en este proyecto» the skills that cannot be
// copied.
func CopyOffer(l app.CopyListing) string {
	var b strings.Builder
	fmt.Fprintf(&b, tr("Skills que ofrece %s:\n", "Skills offered by %s:\n"), copyOrigin(l.From))
	if len(l.Candidates) == 0 {
		b.WriteString(tr("  (ninguna)\n", "  (none)\n"))
	}
	byName := map[string]app.CopyCandidate{}
	items := make([]app.ThemeItem, 0, len(l.Candidates))
	for _, c := range l.Candidates {
		byName[c.Name] = c
		items = append(items, app.ThemeItem{Key: c.Name, Name: c.Name, Themes: c.Themes})
	}
	for _, g := range app.GroupByTheme(items, ThemeLabel) {
		fmt.Fprintf(&b, "%s (%d)\n", SafeLine(ThemeLabel(g.Theme)), len(g.Keys))
		for _, k := range g.Keys {
			fmt.Fprintf(&b, "  %s%s\n", SafeLine(k), CopyCandidateNote(byName[k]))
		}
	}
	if len(l.Unread) > 0 {
		fmt.Fprintf(&b, tr("No se pudo leer, y no se ofrece: %s\n", "Could not be read, and is not offered: %s\n"), joinSafe(l.Unread))
	}
	b.WriteString(tr("Elige qué copiar con --theme <id> o --skill <nombre>; con --dry-run ves el plan antes de confirmar.\n", "Choose what to copy with --theme <id> or --skill <name>; with --dry-run you see the plan before confirming.\n"))
	return b.String()
}

// CopyCandidateNote is what follows a skill's name in a list: why it cannot be
// marked, or what is copied with less than its origin had.
func CopyCandidateNote(c app.CopyCandidate) string {
	switch {
	case c.Present:
		return "  — " + tr("ya está en este proyecto", "already in this project")
	case c.Unreadable != "":
		return "  — " + tr("no se pudo leer el destino", "the destination could not be read")
	case len(c.Warnings) > 0:
		return "  — " + tr("se copia con menos procedencia (se explica en el plan)", "copied with less provenance (explained in the plan)")
	}
	return ""
}
