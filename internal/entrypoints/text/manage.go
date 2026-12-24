package text

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// The texts of the version 2 operations (docs/design-v2.md sections 9 and
// 10): plans, refusals, results and help, in neutral Spanish (S11). The CLI
// prints them as they are; the TUI reuses the same functions, so both entry
// points tell the user the same thing. Every value they interpolate (a
// name, a path, a link target, a process, an identifier, a diff) goes
// through SafeLine, Safe or SafeDiff (A28): a plan cannot hide what it does.

// Help of the version 2 commands.
var (
	SkillsShort   = "Instala, elimina, activa, desactiva y enlaza skills administradas"
	InstallUse    = "install (<origen> | --from-lock <ruta>) [--to <harness>...] [--dry-run] [--yes --plan <id>]"
	InstallShort  = "Instala una skill desde GitHub o desde un sitio web tras revisarla"
	InstallLong   = "Resuelve el origen, de GitHub (owner/repo, owner/repo@skill, owner/repo/ruta o la URL github.com/o/r/tree/ref/ruta) o de un sitio web que publica sus skills en /.well-known/agent-skills/ (https://sitio@skill, por ejemplo https://uizze.sh@ui-taste; sin @skill, el sitio debe publicar una sola), prepara la skill y muestra su revisión completa: archivos, etiquetas de riesgo y diff contra una carpeta vacía. Después muestra el plan (mover la copia revisada al almacén, crear los enlaces y añadir la entrada del lock) y pide confirmación. Sin --to, los destinos son los harness detectados que se proponen; es una propuesta que apruebas con el plan, nunca un permiso automático. Un sitio web se lee solo por https, con curl y con límites de tamaño; check también revisa las actualizaciones de sus skills."
	RemoveUse     = "remove <skill> [--allow-provider] [--dry-run] [--yes --plan <id>]"
	RemoveShort   = "Elimina una skill independiente (global o del proyecto actual)"
	RemoveLong    = "Quita los enlaces que apuntan a la carpeta elegida, borra esa carpeta y, cuando corresponde, quita su entrada del lock. Acepta una clave del almacén o aparcada (<clave>), o un identificador exacto: dir:<ruta> (carpeta global directa en el almacén, en OFF/ o en el directorio de un agente), lock:<nombre>, parked:<clave>, project:.agents/skills/<nombre> o project:.claude/skills/<nombre>. Por defecto rechaza zonas de proveedor; con --allow-provider permite planificar la eliminación reversible de skills en zonas de proveedor confirmadas (gentle-ai, plugins o synced), mostrando un aviso explícito de que solo borra archivos del disco sin actualizar el estado ni el manifiesto del proveedor. Al eliminar una carpeta real del proyecto actual (project:.agents/skills/<nombre> o project:.claude/skills/<nombre>), también quita los enlaces simbólicos directos del mismo proyecto que apuntan a esa carpeta para no dejar enlaces rotos; elegir directamente un enlace sigue rechazándose. Nunca elimina varias copias por nombre ni toca clones de git, enlaces simbólicos elegidos directamente, otros proyectos, _shared/ ni perfiles. Todo queda en un snapshot y se deshace con «skillhub undo» (una skill de proyecto requiere ejecutarlo en ese mismo proyecto y restaura tanto la carpeta como esos enlaces). Las copias con el mismo nombre en otros ámbitos o agentes no se tocan: se informan. Una actualización pendiente de la skill pasa a reemplazada."
	DisableUse    = "disable <skill> [--dry-run] [--yes --plan <id>]"
	DisableShort  = "Desactiva una skill en todos sus destinos gestionados"
	DisableLong   = "Quita sus enlaces, aparca su carpeta en ~/.agents/.skillhub/disabled y aparca su entrada del lock, para que «npx skills update» no la reinstale. Un harness que tiene una copia propia la sigue viendo, y el plan lo avisa."
	EnableUse     = "enable <skill> [--dry-run] [--yes --plan <id>]"
	EnableShort   = "Activa una skill desactivada, con los enlaces que tenía"
	UnlinkUse     = "unlink <skill> --from <harness> [--dry-run] [--yes --plan <id>]"
	UnlinkShort   = "Quita el enlace de una skill en un harness"
	UnlinkLong    = "Solo funciona donde la ruta es administrable. Si el harness sigue viendo la skill (por ejemplo, porque lee el almacén directamente), el plan lo avisa."
	LinkUse       = "link <skill> --to <harness> [--dry-run] [--yes --plan <id>]"
	LinkShort     = "Enlaza una skill en un harness"
	AdoptOffUse   = "adopt-off [--dry-run] [--yes --plan <id>]"
	AdoptOffShort = "Adopta como desactivadas las skills de ~/.agents/skills/OFF/"
	AdoptOffLong  = "Las aparca fuera de todo directorio que lea un harness, quita los enlaces que llevan a ellas y aparca sus entradas del lock. OFF/README.md no se toca."
	DoctorUse     = "doctor"
	DoctorShort   = "Lista los enlaces rotos, los duplicados y las copias divergentes"
	DoctorLong    = "Lista los hallazgos: enlaces rotos, copias idénticas o divergentes, skills fuera del almacén, entradas del lock sin carpeta y, dentro de un proyecto, skills que registra su skills-lock.json y cuya carpeta falta. Solo lee: no cambia nada. Si no puede leer una carpeta, lo dice en la salida de error («No se pudo leer …») y no reporta como faltante lo que no vio. Repara un hallazgo con «skillhub doctor fix <hallazgo>», que muestra su plan o explica por qué no tiene reparación."
	FixUse        = "fix <hallazgo> [--repair <tipo>] [--canonical <ruta>] [--to <harness>] [--approve-warnings] [--dry-run] [--yes --plan <id>]"
	FixShort      = "Repara un hallazgo de Doctor tras tu confirmación"
	FixLong       = "Sin --repair, aplica la única reparación que admite el hallazgo; si admite varias, indica una con --repair. Adoptar copias divergentes necesita que elijas la canónica con --canonical. Reinstalar una entrada del lock sin carpeta (--repair reinstall) muestra primero la revisión de su origen en GitHub, como «skills install», y después el plan que reemplaza la entrada; --to elige sus destinos. Un hallazgo missing_in_project (la skill está en el skills-lock.json del proyecto actual y falta la carpeta) se repara con install_in_project, que muestra la revisión de la skill en GitHub, en el commit registrado, y el plan; o con copy_from_global, que copia tu skill global solo si tiene el mismo origen y el mismo contenido que registra el lock. Ninguna de las dos escribe el lock. Si el plan tiene avisos (el lock no registra un commit, o el contenido ya no coincide con lo bloqueado), no se aplica sin --approve-warnings."

	FlagYes             = "aprueba sin preguntar el plan cuyo identificador indica --plan"
	FlagPlan            = "identificador (`id`) del plan que viste y apruebas; se usa con --yes"
	FlagDryRun          = "muestra el plan sin cambiar nada; se niega, como la ejecución, si hay una operación interrumpida"
	FlagAllowProvider   = "permite planificar la eliminación reversible de una skill en zona de proveedor (avisa el riesgo antes de confirmar)"
	FlagTargets         = "`harness` de destino; se puede repetir o separar con comas (por defecto, los detectados que se proponen)"
	FlagFrom            = "`harness` del que se quita el enlace"
	FlagLinkTo          = "`harness` donde se crea el enlace"
	FlagRepair          = "`tipo` de reparación que se aplica, si el hallazgo admite varias"
	FlagCanonical       = "`ruta` de la carpeta canónica; solo con la reparación adopt"
	FlagApproveWarnings = "aprueba de forma expresa los avisos del plan de una skill que falta en el proyecto (sin commit registrado, o contenido que ya no coincide con el lock)"
	FlagFixTo           = "`harness` de destino de una reinstalación; se puede repetir o separar con comas (por defecto, los detectados que se proponen)"
	UndoLong            = "Deshace una actualización aplicada: <skill> es su nombre o su id, y --to elige el snapshot. Para deshacer una operación de gestión (instalar, eliminar, activar, desactivar, enlazar, quitar un enlace, reparar, reinstalar, restaurar o copiar a un proyecto), <skill> es su línea del historial, por ejemplo v2:disable, y --to su snapshot; sin --to, la última operación elegible. Deshacer una operación de gestión muestra su plan y pide confirmación, o se aprueba con --yes --plan <id>."
	FlagUndoPlan        = "identificador (`id`) del plan de deshacer que viste (operaciones de gestión, con --yes)"
	FlagUndoYes         = "aprueba sin preguntar el deshacer cuyo identificador indica --plan (operaciones de gestión)"
)

// Messages of the approval flow.
var (
	DryRun                     = "Simulación: no se cambió nada.\n"
	ConfirmPlan                = "¿Aplicar este plan?"
	YesNeedsPlan               = "--yes necesita --plan <id>, el identificador de un plan que viste: ejecuta el mismo comando con --dry-run para ver el plan y su identificador, y vuelve a ejecutarlo con --yes --plan <id>; no se cambió nada"
	PlanWithoutYes             = "--plan solo se usa junto con --yes"
	ToNeedsReinstall           = "--to solo se usa con la reparación reinstall; no se cambió nada"
	ApproveWarningsHint        = "Este plan tiene avisos. Para aprobarlos de forma expresa, ejecuta el comando con --approve-warnings; no se cambió nada.\n"
	ApproveWarningsOnlyMissing = "--approve-warnings solo se usa con la reparación de una skill que falta en el proyecto; no se cambió nada"
	NeedsTerminal              = "sin una terminal, aprueba el plan con --yes --plan <id>; no se cambió nada"
	NotConfirmed               = "no se confirmó; no se cambió nada"
	NoFindings                 = "Doctor no encontró nada que informar.\n"
	FixHint                    = "Repara uno con «skillhub doctor fix <hallazgo>»: muestra su plan y pide confirmación, o explica por qué no tiene reparación.\n"
	NoPlanToApply              = "esta acción no tiene un plan que aplicar; no se cambió nada"
	// V1StillPending follows a version 2 recover when a version 1
	// operation is interrupted too: the next recover resolves it.
	V1StillPending = "Queda además una operación interrumpida de una actualización: vuelve a ejecutar «skillhub recover».\n"
	// UndoFlagsV2Only refuses --yes and --plan on the undo of an update:
	// they approve only the undo plans of version 2 operations.
	UndoFlagsV2Only = "--yes y --plan solo se usan para deshacer operaciones de gestión (v2:...); no se cambió nada"
	// ManagedPendingPlan is what recover --dry-run says while a version 2
	// operation record is pending (A5 of L51).
	ManagedPendingPlan = "Hay una operación de gestión sin terminar; «skillhub recover» la resuelve: la revierte si no llegó a completarse o termina de cerrarla si ya se había completado.\n"
	// NewPermissions explains why every install carries new_permissions
	// (L39).
	NewPermissions = "Toda instalación lleva la etiqueta «permisos nuevos»: la skill entera es nueva en esta máquina, así que cada archivo cuenta como un permiso que no tenía.\n"
)

// Texts of the multi-skill install picker in the TUI (S11).
var (
	TUIInstallPickTitle  = "El origen contiene varias skills"
	TUIInstallPickPrompt = "Elige la skill que quieres revisar antes de instalar:"
	TUIKeysInstallPick   = "↑/↓ elegir · enter revisar · esc cancelar"
)

// PlanChanged explains engine and app ErrPlanChanged: the approved plan is
// not the one planning gives now, and the new one never runs by itself.
func PlanChanged(now string) string {
	return fmt.Sprintf(tr("el plan cambió desde que lo viste (ahora es %s); no se ejecutó nada. Revisa el plan nuevo y apruébalo si sigue siendo lo que quieres", "the plan changed since you saw it (it is now %s); nothing was run. Review the new plan and approve it if it is still what you want"), SafeLine(now))
}

// NeedsHarness refuses unlink or link without the harness flag.
func NeedsHarness(command, flag string) string {
	return fmt.Sprintf(tr("«%s» necesita --%s <harness>", "“%s” needs --%s <agent>"), command, flag)
}

// UndoLineNotFound is the refusal of undo for a version 2 line that is not
// in the journal.
func UndoLineNotFound(target, snapshot string) string {
	if snapshot == "" {
		return fmt.Sprintf(tr("no hay ninguna operación %s en el historial", "there is no %s operation in the history"), SafeLine(target))
	}
	return fmt.Sprintf(tr("no hay ninguna operación %s con el snapshot «%s»", "there is no %s operation with the snapshot “%s”"), SafeLine(target), SafeLine(snapshot))
}

// SupersedeWarning is the warning of A4 of L51: the operation ran and is
// undoable, but what came after it failed. The cause stays as a detail.
func SupersedeWarning(err error) string {
	if errors.Is(err, app.ErrCandidatesNotSuperseded) {
		cause := strings.TrimPrefix(err.Error(), app.ErrCandidatesNotSuperseded.Error()+": ")
		return fmt.Sprintf(tr("aviso: la skill se eliminó y se puede deshacer, pero sus actualizaciones pendientes no se pudieron marcar como reemplazadas; siguen listadas como pendientes (detalle: %s)\n", "warning: the skill was removed and can be undone, but its pending updates could not be marked as superseded; they are still listed as pending (detail: %s)\n"), Safe(cause))
	}
	return fmt.Sprintf(tr("aviso: la operación se completó y se puede deshacer, pero falló lo que venía después (detalle: %s)\n", "warning: the operation completed and can be undone, but what came after it failed (detail: %s)\n"), Safe(err.Error()))
}

// ClosePending explains an operation whose engine close did not finish,
// distinguishing a confirmed journal commit from an unreadable journal where
// commit could not be confirmed.
func ClosePending(committed bool, snapshotID string, err error) string {
	detail := ""
	if err != nil {
		detail = SafeLine(err.Error())
	}
	suffix := ""
	if detail != "" {
		suffix = fmt.Sprintf(tr(" (detalle: %s)", " (detail: %s)"), detail)
	}
	if committed {
		if snapshotID != "" {
			return fmt.Sprintf(tr("la operación ya quedó confirmada en el diario (snapshot %s), pero su cierre quedó pendiente; ejecuta «skillhub recover» para terminarlo%s", "the operation is already confirmed in the journal (snapshot %s), but its closing is still pending; run “skillhub recover” to finish it%s"), SafeLine(snapshotID), suffix)
		}
		return fmt.Sprintf(tr("la operación ya quedó confirmada en el diario, pero su cierre quedó pendiente; ejecuta «skillhub recover» para terminarlo%s", "the operation is already confirmed in the journal, but its closing is still pending; run “skillhub recover” to finish it%s"), suffix)
	}
	return fmt.Sprintf(tr("no se pudo confirmar si la operación quedó registrada en el diario y su cierre quedó pendiente; no se revirtió nada: ejecuta «skillhub recover» para comprobarlo y cerrarla%s", "it could not be confirmed whether the operation was recorded in the journal and its closing is still pending; nothing was reverted: run “skillhub recover” to check it and close it%s"), suffix)
}

// RecoverFailed is what recover says when it could not resolve the
// interrupted operation and the cause is no refusal; the cause stays as a
// detail.
func RecoverFailed(err error) string {
	return fmt.Sprintf(tr("no se pudo resolver la operación interrumpida; vuelve a ejecutar «skillhub recover» y, si se repite, revisa el registro de la operación (detalle: %s)", "could not resolve the interrupted operation; run “skillhub recover” again and, if it happens again, check the operation record (detail: %s)"), Safe(err.Error()))
}

var stepKinds = map[string]string{
	"move":           "mover %[1]s a %[2]s",
	"link":           "crear el enlace %[3]s → %[4]s",
	"unlink":         "quitar el enlace %[3]s (→ %[4]s)",
	"lockPark":       "aparcar la entrada «%[5]s» del lock",
	"lockUnpark":     "devolver la entrada «%[5]s» al lock, en su posición",
	"lockAdd":        "añadir la entrada «%[5]s» al lock",
	"lockRemove":     "quitar la entrada «%[5]s» del lock",
	"lockReplace":    "reemplazar la entrada «%[5]s» del lock, en su posición, por la revisada",
	"lockRemoveLast": "quitar la entrada «%[5]s», la última, y borrar el lock que queda vacío",
	"removeTree":     "borrar %[3]s (queda en el snapshot)",
	"restoreTree":    "restaurar %[3]s desde el snapshot",
	"removeClone":    "borrar el clon %[3]s (queda en el snapshot)",
	"restoreClone":   "restaurar el clon %[3]s desde el snapshot",
	"require":        "comprobar que %[3]s sigue igual (no se toca)",
	// A copy into a project (copy.go).
	"publishTree":       "copiar a %[3]s los archivos revisados",
	"projectLockAdd":    "añadir al skills-lock.json del proyecto las entradas de las skills que registran su origen",
	"projectLockRemove": "quitar del skills-lock.json del proyecto las entradas que se añadieron",
}

// Step describes one plan step.
func Step(s app.Step) string {
	src, dst, path, target, name := SafeLine(s.Src), SafeLine(s.Dst), SafeLine(s.Path), SafeLine(s.Target), SafeLine(s.Name)
	f, ok := stepKinds[s.Kind]
	if !ok {
		return fmt.Sprintf("%s %s%s%s%s", SafeLine(s.Kind), src, dst, path, name)
	}
	if !strings.Contains(f, "%") {
		// A step that says nothing about its arguments (the project lock steps).
		return f
	}
	return fmt.Sprintf(f, src, dst, path, target, name)
}

var sightingKinds = map[string]string{
	"direct":        "lo lee directamente",
	"link":          "por un enlace",
	"copy":          "por una copia propia",
	"indeterminate": "quizá: no se verificó cómo lee esa carpeta",
}

// Sighting describes how a harness sees a skill.
func Sighting(s app.Sighting) string {
	return fmt.Sprintf("%s: %s (%s)", SafeLine(s.Harness), lookup(sightingKinds, s.Kind), SafeLine(s.Entry))
}

var findingKinds = map[string]string{
	"broken_link":               "enlace roto",
	"link_cycle":                "enlace en ciclo",
	"link_outside_roots":        "enlace fuera de las raíces conocidas",
	"identical_copies":          "copias idénticas",
	"no_canonical":              "copias sin canónica en el almacén",
	"unmanaged_skill":           "skill no administrada",
	"lock_entry_without_folder": "entrada del lock sin carpeta",
	"lock_name_mismatch":        "clave del lock distinta del nombre",
	"parked_but_visible":        "desactivada en OFF/ pero visible",
	"homonyms":                  "homónimos",
	"managed_by_gentle_ai":      "administrada por gentle-ai",
	"missing_in_project":        "falta en el proyecto",
}

// FindingKind is the Spanish name of a Doctor finding kind.
func FindingKind(k string) string { return lookup(findingKinds, k) }

var repairKinds = map[string]string{
	"delete_link":     "borrar el enlace",
	"repoint_link":    "reapuntar el enlace",
	"enable_and_link": "activar y enlazar",
	"adopt_off":       "adoptar las desactivadas de OFF/",
	"adopt":           "adoptar al almacén",
	"park_entry":      "aparcar la entrada del lock",
	"reinstall":       "reinstalar desde el origen",

	"install_in_project": "instalarla en el proyecto",
	"copy_from_global":   "copiarla desde mis skills globales",
}

// RepairKind is the Spanish name of a repair.
func RepairKind(k string) string { return lookup(repairKinds, k) }

var offerReasons = map[string]string{
	"managed_by_gentle_ai":   "gentle-ai administra esta copia: «gentle-ai sync» la volvería a crear, así que solo se informa",
	"homonyms":               "skillhub nunca une skills por su nombre; solo se informa",
	"lock_name_mismatch":     "la clave es la de npx skills; cambiarla no es una reparación",
	"link_cycle":             "skillhub no sigue enlaces en ciclo; solo se informa",
	"link_outside_roots":     "el enlace sale de las raíces conocidas; skillhub no lo sigue",
	"diagnostic_profile":     "la ruta está en un perfil de diagnóstico de solo lectura",
	"foreign_zone":           "la ruta está en una zona que skillhub nunca toca",
	"canonical_not_in_store": "la carpeta canónica no está en el almacén (es un clon o está en OFF/); nunca se adopta",
	"ambiguous":              "la carpeta la comparte un alias u otra skill",
	"already_parked":         "la clave ya está desactivada",

	"missing_not_restorable": "el lock del proyecto no permite restaurarla desde GitHub (solo se reinstalan las skills de GitHub) y ninguna skill global tiene el mismo origen y contenido; solo se informa",
}

// NoRepair explains why a finding gets no repair.
func NoRepair(o app.Offer) string {
	if o.Reason == "" {
		return tr("no hay ninguna reparación para este hallazgo", "there is no repair for this finding")
	}
	return lookup(offerReasons, o.Reason)
}

// ChooseRepair is the refusal of doctor fix without --repair when the
// finding takes several.
func ChooseRepair(o app.Offer) string {
	return fmt.Sprintf(tr("el hallazgo admite varias reparaciones; indica una con --repair: %s", "the finding supports several repairs; give one with --repair: %s"), repairList(o.Repairs))
}

func repairList(kinds []string) string {
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, fmt.Sprintf("%s (%s)", k, RepairKind(k)))
	}
	return strings.Join(out, ", ")
}

// Findings lists Doctor's findings. Listing them only reads; the repairs
// a finding takes are told by doctor fix, which reads it again.
func Findings(findings []app.Finding) string {
	if len(findings) == 0 {
		return NoFindings
	}
	var b strings.Builder
	fmt.Fprintf(&b, tr("Hallazgos: %d\n", "Findings: %d\n"), len(findings))
	for _, f := range findings {
		fmt.Fprintf(&b, "\n%s\n  %s", SafeLine(f.ID), FindingKind(f.Kind))
		if f.Skill != "" {
			fmt.Fprintf(&b, " · %s", SafeLine(f.Skill))
		}
		b.WriteString("\n")
		for _, p := range f.Paths {
			fmt.Fprintf(&b, "  %s\n", SafeLine(p))
		}
		if f.Target != "" {
			fmt.Fprintf(&b, tr("  lleva a %s\n", "  leads to %s\n"), SafeLine(f.Target))
		}
		if len(f.Harnesses) > 0 {
			fmt.Fprintf(&b, tr("  harness: %s\n", "  agent: %s\n"), joinSafe(f.Harnesses))
		}
	}
	b.WriteString("\n" + FixHint)
	return b.String()
}

// Title is the first line of a plan.
func Title(p app.Proposal) string {
	r := p.Request
	key, harness := SafeLine(r.Key), SafeLine(r.Harness)
	switch r.Action {
	case app.ActionDisable:
		return fmt.Sprintf(tr("Desactivar %s en todos sus destinos gestionados", "Disable %s in all its managed targets"), key)
	case app.ActionEnable:
		return fmt.Sprintf(tr("Activar %s", "Enable %s"), key)
	case app.ActionUnlink:
		return fmt.Sprintf(tr("Quitar el enlace de %s en %s", "Remove the link of %s in %s"), key, harness)
	case app.ActionLink:
		return fmt.Sprintf(tr("Enlazar %s en %s", "Link %s in %s"), key, harness)
	case app.ActionAdoptOff:
		return tr("Adoptar como desactivadas las skills de OFF/", "Adopt the skills of OFF/ as disabled")
	case app.ActionRemove:
		if p.Remove != nil && p.Remove.Group {
			label := p.Remove.SkillName
			if label == "" {
				label = p.Remove.Key
			}
			return fmt.Sprintf(tr("Eliminar por completo %s", "Remove %s completely"), SafeLine(label))
		}
		if p.Remove != nil && p.Remove.Key != "" {
			return fmt.Sprintf(tr("Eliminar %s", "Remove %s"), SafeLine(p.Remove.Key))
		}
		return fmt.Sprintf(tr("Eliminar %s", "Remove %s"), key)
	case app.ActionInstall:
		if p.Install != nil {
			return fmt.Sprintf(tr("Instalar %s desde %s", "Install %s from %s"), SafeLine(p.Install.Key), installOrigin(p.Install.Source, p.Install.Site))
		}
		return tr("Instalar", "Install")
	case app.ActionReinstall:
		if p.Install != nil {
			return fmt.Sprintf(tr("Reinstalar %s desde %s", "Reinstall %s from %s"), SafeLine(p.Install.Key), installOrigin(p.Install.Source, p.Install.Site))
		}
		return tr("Reinstalar", "Reinstall")
	case app.ActionRestoreMissing:
		name := ""
		if r.Missing != nil {
			name = SafeLine(r.Missing.Name)
			if r.Missing.FromGlobal {
				return fmt.Sprintf(tr("Copiar %s al proyecto desde tus skills globales", "Copy %s into the project from your global skills"), name)
			}
		}
		return fmt.Sprintf(tr("Instalar %s en el proyecto desde GitHub", "Install %s in the project from GitHub"), name)
	case app.ActionInstallBatch:
		return fmt.Sprintf(tr("Instalar %s desde el lock de otra máquina", "Install %s from another machine's lock"), skillCount(len(LockBatchNames(p))))
	case app.ActionRepair:
		return fmt.Sprintf(tr("Reparar %s: %s", "Repair %s: %s"), SafeLine(r.Finding), SafeLine(RepairKind(r.Repair)))
	case app.ActionCopy:
		return copyTitle(p)
	case app.ActionUndo:
		if names := LockBatchNames(p); p.Undo != nil && p.Undo.Of == string(app.ActionInstall) && len(names) > 1 {
			return fmt.Sprintf(tr("Se desharía la instalación de %s (snapshot %s)", "The install of %s would be undone (snapshot %s)"), SkillsNamed(names), SafeLine(p.Undo.Snapshot))
		}
		if p.Undo != nil {
			return fmt.Sprintf(tr("Se desharía la operación %s del snapshot %s", "Operation %s of snapshot %s would be undone"), SafeLine(p.Undo.Of), SafeLine(p.Undo.Snapshot))
		}
		return tr("Deshacer", "Undo")
	}
	return SafeLine(string(r.Action))
}

// Proposal is a plan as the user approves it: what it does, step by step,
// what it leaves visible or broken, the agents open now and the ones to
// reload, and the identifier the approval binds.
func Proposal(p app.Proposal) string {
	var b strings.Builder
	fmt.Fprintf(&b, tr("Plan: %s\n", "Plan: %s\n"), Title(p))
	switch {
	case p.Toggle != nil:
		writeToggle(&b, p.Toggle, p.Request.Action == app.ActionEnable)
	case p.Remove != nil:
		writeRemove(&b, p.Remove)
	case p.Install != nil:
		writeInstall(&b, p.Install)
	case p.Batch != nil:
		writeBatch(&b, p.Batch)
	case p.Repair != nil:
		writeRepair(&b, p.Repair)
	case p.Copy != nil:
		writeCopy(&b, p.Copy)
	case p.Missing != nil:
		writeMissing(&b, p.Missing)
	}
	if len(p.Targets) > 0 {
		fmt.Fprintf(&b, tr("Destinos: %s\n", "Targets: %s\n"), joinSafe(p.Targets))
	}
	if len(p.Steps) > 0 {
		b.WriteString(tr("Pasos:\n", "Steps:\n"))
		for i, s := range p.Steps {
			fmt.Fprintf(&b, "  %d. %s\n", i+1, Step(s))
		}
	}
	if len(p.Running) > 0 {
		b.WriteString(tr("Agentes abiertos ahora (pueden tener la skill cargada; no se bloquea nada):\n", "Agents open now (they may have the skill loaded; nothing is blocked):\n"))
		for _, r := range p.Running {
			fmt.Fprintf(&b, tr("  %s (proceso %d, %s)\n", "  %s (process %d, %s)\n"), SafeLine(r.Harness), r.PID, SafeLine(r.Command))
		}
	}
	if len(p.Reload) > 0 {
		fmt.Fprintf(&b, tr("Después, recarga las skills en: %s\n", "Afterwards, reload the skills in: %s\n"), joinSafe(p.Reload))
	}
	return b.String()
}

// PlanID tells the identifier the approval binds and how to approve it
// without a question.
func PlanID(id string) string {
	id = SafeLine(id)
	return fmt.Sprintf(tr("Identificador del plan: %s\nPara aprobarlo sin preguntar, vuelve a ejecutar el comando con --yes --plan %s\n", "Plan identifier: %s\nTo approve it without asking, run the command again with --yes --plan %s\n"), id, id)
}

func writeLinks(b *strings.Builder, title string, links []app.LinkChange) {
	if len(links) == 0 {
		return
	}
	fmt.Fprintf(b, "%s:\n", title)
	for _, l := range links {
		fmt.Fprintf(b, "  %s → %s", SafeLine(l.Path), SafeLine(l.Target))
		if len(l.Harnesses) > 0 {
			fmt.Fprintf(b, " (%s)", joinSafe(l.Harnesses))
		}
		if l.Broken {
			b.WriteString(tr(" [roto]", " [broken]"))
		}
		b.WriteString("\n")
	}
}

func writeSightings(b *strings.Builder, title string, ss []app.Sighting) {
	if len(ss) == 0 {
		return
	}
	fmt.Fprintf(b, "%s:\n", title)
	for _, s := range ss {
		fmt.Fprintf(b, "  %s\n", Sighting(s))
	}
}

func writeList(b *strings.Builder, title string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "%s:\n", title)
	for _, it := range items {
		fmt.Fprintf(b, "  %s\n", SafeLine(it))
	}
}

func writeToggle(b *strings.Builder, t *app.TogglePreview, enabling bool) {
	creating := enabling
	for _, s := range t.Skills {
		if len(s.CreatedLinks) > 0 && len(s.RemovedLinks) == 0 {
			creating = true
		}
		if len(t.Skills) > 1 {
			fmt.Fprintf(b, tr("Skill %s:\n", "Skill %s:\n"), SafeLine(s.Key))
		}
		if s.From != "" {
			fmt.Fprintf(b, tr("Carpeta: %s → %s\n", "Folder: %s → %s\n"), SafeLine(s.From), SafeLine(s.To))
		}
		writeLinks(b, tr("Enlaces que se quitan", "Links that are removed"), s.RemovedLinks)
		writeLinks(b, tr("Enlaces que se crean", "Links that are created"), s.CreatedLinks)
		switch {
		case s.LockEntry && enabling:
			b.WriteString(tr("Su entrada del lock vuelve al lock, en la posición que tenía.\n", "Its lock entry goes back to the lock, in the position it had.\n"))
		case s.LockEntry:
			b.WriteString(tr("Su entrada del lock se aparca junto con la carpeta, para que «npx skills update» no la reinstale.\n", "Its lock entry is parked along with the folder, so that “npx skills update” does not reinstall it.\n"))
		}
		if len(s.RestoreLinks) > 0 {
			b.WriteString(tr("Enlaces que se recrearán al activarla:\n", "Links that will be created again when it is enabled:\n"))
			for _, l := range s.RestoreLinks {
				fmt.Fprintf(b, "  %s → %s\n", SafeLine(l.Path), SafeLine(l.Target))
			}
		}
		if len(t.Skills) > 1 {
			writeSightings(b, tr("Siguen viendo la skill", "Still see the skill"), s.StillVisible)
		}
	}
	if len(t.Skills) <= 1 {
		writeSightings(b, tr("Siguen viendo la skill (el plan no lo cambia)", "Still see the skill (the plan does not change this)"), t.StillVisible)
	}
	writeSightings(b, tr("Ya la ven antes de enlazar", "Already see it before linking"), t.Visible)
	switch {
	case t.FolderShared && len(t.SharesDirWith) > 0 && creating:
		fmt.Fprintf(b, tr("Comparten la carpeta, y también la verán: %s\n", "They share the folder, and will also see it: %s\n"), joinSafe(t.SharesDirWith))
	case t.FolderShared && len(t.SharesDirWith) > 0:
		fmt.Fprintf(b, tr("Comparten la carpeta, y también dejarán de verla: %s\n", "They share the folder, and will also stop seeing it: %s\n"), joinSafe(t.SharesDirWith))
	case len(t.SharesDirWith) > 0:
		fmt.Fprintf(b, tr("Comparten ese directorio, y también ven el cambio: %s\n", "They share that directory, and also see the change: %s\n"), joinSafe(t.SharesDirWith))
	}
	writeList(b, tr("No se tocan", "Not touched"), t.Kept)
}

var modified = map[string]string{
	"no":      "no",
	"yes":     "sí: la carpeta difiere de lo que registra el lock; tus cambios quedan en el snapshot",
	"unknown": "no se sabe: no hay un hash registrado con qué comparar",
}

func keptCopyReason(c app.KeptCopy) string {
	switch c.Reason {
	case "diagnostic_profile":
		if c.Profile != "" {
			return tr("perfil ", "profile ") + c.Profile + tr(" (solo lectura)", " (read-only)")
		}
		return tr("perfil de diagnóstico (solo lectura)", "diagnostic profile (read-only)")
	case "git":
		return tr("clon o repositorio de git (protegido)", "git clone or repository (protected)")
	case "foreign_zone":
		return tr("zona protegida que skillhub no toca", "protected zone that skillhub does not touch")
	case "outside_global_root":
		return tr("fuera de las carpetas globales de skills", "outside the global skills folders")
	case "ambiguous":
		return tr("reclamada por otra skill o entrada", "claimed by another skill or entry")
	case "alias":
		return tr("enlace simbólico, no carpeta real", "symbolic link, not a real folder")
	default:
		if c.Reason != "" {
			return c.Reason
		}
		return tr("excluida por seguridad", "excluded for safety")
	}
}

func providerLabel(provider string) string {
	switch provider {
	case app.ProviderClaudePlugin:
		return tr("Claude Code (plugin)", "Claude Code (plugin)")
	case app.ProviderGentleAI:
		return "gentle-ai"
	case app.ProviderClaudeSynced:
		return tr("Claude Code (skills sincronizadas)", "Claude Code (synced skills)")
	case app.ProviderCursor:
		return tr("Cursor", "Cursor")
	case app.ProviderCodex:
		return tr("Codex", "Codex")
	default:
		return SafeLine(provider)
	}
}

func writeRemove(b *strings.Builder, r *app.RemovePreview) {
	if r.Provider != "" {
		fmt.Fprintf(b, tr("Aviso de proveedor (%s): borrarla solo elimina los archivos del disco, sin actualizar el estado ni el manifiesto del proveedor, por lo que el proveedor podría volver a crearla o dejar un plugin incompleto. La operación queda en el snapshot y se puede deshacer con «skillhub undo».\n", "Provider warning (%s): deleting it only removes the files from the disk, without updating the provider's state or manifest, so the provider could create it again or leave a plugin incomplete. The operation stays in the snapshot and can be undone with “skillhub undo”.\n"), providerLabel(r.Provider))
	}
	if r.Group {
		for _, f := range r.Folders {
			state := tr("activa", "enabled")
			if f.Off {
				state = tr("desactivada a mano en OFF/", "disabled by hand in OFF/")
			}
			fmt.Fprintf(b, tr("Carpeta (%s): %s (árbol %s)\n", "Folder (%s): %s (tree %s)\n"), state, SafeLine(f.Path), SafeLine(short(f.TreeSHA)))
		}
		if len(r.Targets) > 0 {
			fmt.Fprintf(b, tr("Agentes que dejan de detectarla: %s\n", "Agents that stop detecting it: %s\n"), joinSafe(r.Targets))
		} else {
			b.WriteString(tr("Agentes que dejan de detectarla: ninguno\n", "Agents that stop detecting it: none\n"))
		}
	} else {
		state := tr("activa", "enabled")
		switch {
		case r.Project:
			state = tr("proyecto (", "project (") + SafeLine(r.ProjectRoot) + ")"
		case r.Parked:
			state = tr("desactivada", "disabled")
		case r.Off:
			state = tr("desactivada a mano en OFF/", "disabled by hand in OFF/")
		}
		if r.Folder == "" {
			// A parked record whose folder was already gone (park_entry).
			b.WriteString(tr("Sin carpeta: solo queda su registro desactivado.\n", "No folder: only its disabled record remains.\n"))
		} else if r.Clone {
			fmt.Fprintf(b, tr("Carpeta (clon completo): %s (clon %s)\n", "Folder (full clone): %s (clone %s)\n"), SafeLine(r.Folder), SafeLine(short(r.TreeSHA)))
			if len(r.CloneSkills) > 0 {
				fmt.Fprintf(b, tr("Skills del clon que se eliminan juntas: %s\n", "Skills of the clone that are removed together: %s\n"), joinSafe(r.CloneSkills))
			}
		} else {
			fmt.Fprintf(b, tr("Carpeta (%s): %s (árbol %s)\n", "Folder (%s): %s (tree %s)\n"), state, SafeLine(r.Folder), SafeLine(short(r.TreeSHA)))
		}
	}
	if r.Modified != "" {
		fmt.Fprintf(b, tr("Modificada localmente: %s\n", "Modified locally: %s\n"), SafeLine(lookup(modified, r.Modified)))
	}
	writeLinks(b, tr("Enlaces que se quitan", "Links that are removed"), r.Links)
	if r.Project && len(r.Links) > 0 {
		b.WriteString(tr("También se quitan los enlaces simbólicos del proyecto que apuntan a esa carpeta para no dejar enlaces rotos; todo se restaura con «skillhub undo».\n", "The project's symbolic links that point to that folder are also removed so that no broken links are left; everything is restored with “skillhub undo”.\n"))
	}
	switch {
	case r.LockEntry != nil && r.LockEntry.DeletesLock:
		fmt.Fprintf(b, tr("Entrada del lock que se quita: «%s» (era la última: se borra el lock vacío)\n", "Lock entry that is removed: “%s” (it was the last one: the empty lock is deleted)\n"), SafeLine(r.LockEntry.Name))
	case r.LockEntry != nil:
		fmt.Fprintf(b, tr("Entrada del lock que se quita: «%s»\n", "Lock entry that is removed: “%s”\n"), SafeLine(r.LockEntry.Name))
	case r.ParkedEntry != nil:
		b.WriteString(tr("Su entrada del lock aparcada se descarta (queda en el snapshot).\n", "Its parked lock entry is discarded (it stays in the snapshot).\n"))
	}
	if len(r.KeptCopies) > 0 {
		b.WriteString(tr("Copias protegidas o excluidas que se conservan:\n", "Protected or excluded copies that are kept:\n"))
		for _, c := range r.KeptCopies {
			fmt.Fprintf(b, "  %s (%s)\n", SafeLine(c.Path), SafeLine(keptCopyReason(c)))
		}
	}
	if len(r.Homonyms) > 0 {
		b.WriteString(tr("Otras copias con el mismo nombre (no se tocan; se resuelven con «skillhub doctor»):\n", "Other copies with the same name (not touched; resolve them with “skillhub doctor”):\n"))
		for _, h := range r.Homonyms {
			same := tr("distinta", "different")
			if h.Identical {
				same = tr("idéntica", "identical")
			}
			where := joinSafe(h.Harnesses)
			if h.Profile != "" {
				where = tr("perfil ", "profile ") + SafeLine(h.Profile)
			}
			fmt.Fprintf(b, "  %s (%s, %s)\n", SafeLine(h.Path), same, where)
		}
	}
	if len(r.KeptLinks) > 0 {
		b.WriteString(tr("Enlaces de zonas que skillhub no toca y que quedarán rotos:\n", "Links in zones that skillhub does not touch and that will be left broken:\n"))
		for _, k := range r.KeptLinks {
			where := SafeLine(k.Zone)
			if k.Profile != "" {
				where = tr("perfil ", "profile ") + SafeLine(k.Profile)
			}
			fmt.Fprintf(b, "  %s → %s (%s)\n", SafeLine(k.Path), SafeLine(k.Target), where)
		}
	}
	writeList(b, tr("Actualizaciones pendientes que pasarán a reemplazadas", "Pending updates that will become superseded"), r.PendingCandidates)
}

func writeInstall(b *strings.Builder, in *app.InstallPreview) {
	if in.Site != "" {
		fmt.Fprintf(b, tr("Origen: %s, %s\n", "Source: %s, %s\n"), installOrigin(in.Source, in.Site), SafeLine(in.SourceURL))
	} else {
		ref := tr("sigue la rama por defecto", "follows the default branch")
		if !in.FollowsDefaultBranch {
			ref = tr("ref fijado", "pinned ref")
		}
		fmt.Fprintf(b, tr("Origen: %s, commit %s, %s (%s)\n", "Source: %s, commit %s, %s (%s)\n"), SafeLine(in.Source), SafeLine(short(in.Commit)), SafeLine(in.SkillPath), ref)
	}
	fmt.Fprintf(b, tr("Copia revisada: %s (árbol %s) → %s\n", "Reviewed copy: %s (tree %s) → %s\n"), SafeLine(in.StagedPath), SafeLine(short(in.TreeSHA)), SafeLine(in.StorePath))
	writeLinks(b, tr("Enlaces que se crean", "Links that are created"), in.Links)
	if len(in.SharedWith) > 0 {
		fmt.Fprintf(b, tr("Comparten la carpeta, y también la verán: %s\n", "They share the folder, and will also see it: %s\n"), joinSafe(in.SharedWith))
	}
	if in.LockCreated {
		b.WriteString(tr("El lock de skills no existe: se crea con esta entrada.\n", "The skills lock does not exist: it is created with this entry.\n"))
	}
	if len(in.ReplacedEntry) > 0 {
		fmt.Fprintf(b, tr("Entrada del lock que se reemplaza:\n%s\n", "Lock entry that is replaced:\n%s\n"), Safe(indent(string(in.ReplacedEntry))))
	}
	if len(in.LockEntry) > 0 {
		fmt.Fprintf(b, tr("Entrada del lock que se añade:\n%s\n", "Lock entry that is added:\n%s\n"), Safe(indent(string(in.LockEntry))))
	}
}

// writeMissing is the plan that brings a skill the project lock records back
// into the project.
func writeMissing(b *strings.Builder, m *app.MissingPreview) {
	if m.FromGlobal {
		fmt.Fprintf(b, tr("Origen: tu copia global de %s, con el mismo origen y el mismo contenido que registra el lock\n", "Source: your global copy of %s, with the same origin and the same content the lock records\n"), SafeLine(m.Name))
	} else {
		fmt.Fprintf(b, tr("Origen: %s, commit %s, %s\n", "Source: %s, commit %s, %s\n"), SafeLine(m.Source), SafeLine(short(m.Commit)), SafeLine(m.SkillPath))
	}
	if m.Recorded != "" {
		fmt.Fprintf(b, tr("Commit que registra el lock: %s\n", "Commit the lock records: %s\n"), SafeLine(short(m.Recorded)))
	}
	if m.Tip {
		fmt.Fprintf(b, tr("AVISO: el lock no registra un commit fijado. Se instalaría lo último del repositorio, resuelto al commit %s, que puede no ser lo que se usó cuando se escribió el lock.\n", "WARNING: the lock records no pinned commit. What would be installed is the latest of the repository, resolved to commit %s, which may not be what was used when the lock was written.\n"), SafeLine(short(m.Commit)))
	}
	if m.HashMismatch {
		want := m.WantHash
		if want == "" {
			want = tr("(el lock no lo registra)", "(the lock does not record it)")
		}
		fmt.Fprintf(b, tr("AVISO: el contenido ya no coincide con lo bloqueado. El lock registra %s y esta copia da %s.\n", "WARNING: the content no longer matches what was locked. The lock records %s and this copy gives %s.\n"), SafeLine(want), SafeLine(m.GotHash))
	}
	layout := tr("la de npx skills: la carpeta en .agents/skills y un enlace en .claude/skills", "the one of npx skills: the folder in .agents/skills and a link in .claude/skills")
	if m.Layout == "inverted" {
		layout = tr("la de este proyecto: la carpeta en .claude/skills y un enlace en .agents/skills", "the one of this project: the folder in .claude/skills and a link in .agents/skills")
	}
	fmt.Fprintf(b, tr("Distribución: %s\n", "Layout: %s\n"), layout)
	b.WriteString(tr("Solo se escriben .agents/skills y .claude/skills; las carpetas de otros agentes no se enlazan.\n", "Only .agents/skills and .claude/skills are written; the folders of other agents are not linked.\n"))
	b.WriteString(tr("El lock no se escribe: su entrada se queda como está.\n", "The lock is not written: its entry stays as it is.\n"))
	if len(m.Labels) > 0 {
		fmt.Fprintf(b, tr("Etiquetas: %s\n", "Labels: %s\n"), labelList(m.Labels))
	}
	if len(m.Files) > 0 {
		b.WriteString(tr("Archivos:\n", "Files:\n"))
		for _, fc := range m.Files {
			fmt.Fprintf(b, "  %s\t%s %s\n", SafeLine(fc.Path), FileChangeKind(fc.Change), SafeLine(fc.NewMode))
		}
	}
	if m.NeedsApproval {
		b.WriteString(tr("Este plan tiene avisos: no se aplica sin tu aprobación explícita de ellos.\n", "This plan has warnings: it does not run without your explicit approval of them.\n"))
	}
}

func writeRepair(b *strings.Builder, r *app.RepairPreview) {
	if r.Canonical != "" {
		fmt.Fprintf(b, tr("Carpeta canónica: %s\n", "Canonical folder: %s\n"), SafeLine(r.Canonical))
	}
	for _, m := range r.Moved {
		fmt.Fprintf(b, tr("Se mueve: %s → %s\n", "Moves: %s → %s\n"), SafeLine(m.From), SafeLine(m.To))
	}
	writeLinks(b, tr("Enlaces que se quitan", "Links that are removed"), r.RemovedLinks)
	writeLinks(b, tr("Enlaces que se crean", "Links that are created"), r.CreatedLinks)
	if len(r.RemovedCopies) > 0 {
		b.WriteString(tr("Copias que se quitan (quedan en el snapshot):\n", "Copies that are removed (they stay in the snapshot):\n"))
		for _, c := range r.RemovedCopies {
			how := tr("se borra", "it is deleted")
			if c.Replaced {
				how = tr("se reemplaza por un enlace", "it is replaced by a link")
			}
			fmt.Fprintf(b, tr("  %s (árbol %s, %s)\n", "  %s (tree %s, %s)\n"), SafeLine(c.Path), SafeLine(short(c.TreeSHA)), how)
		}
	}
	for _, c := range r.Copies {
		if len(c.Added)+len(c.Removed)+len(c.Changed) == 0 {
			fmt.Fprintf(b, tr("Diferencias de %s con la canónica: sin diferencias\n", "Differences of %s from the canonical one: none\n"), SafeLine(c.Path))
			continue
		}
		fmt.Fprintf(b, tr("Diferencias de %s con la canónica:\n", "Differences of %s from the canonical one:\n"), SafeLine(c.Path))
		for _, f := range c.Added {
			fmt.Fprintf(b, "  + %s\n", SafeLine(f))
		}
		for _, f := range c.Removed {
			fmt.Fprintf(b, "  - %s\n", SafeLine(f))
		}
		for _, f := range c.Changed {
			fmt.Fprintf(b, "  ~ %s\n", SafeLine(f))
		}
	}
	if r.LockEntry != "" {
		fmt.Fprintf(b, tr("Entrada del lock: «%s»\n", "Lock entry: “%s”\n"), SafeLine(r.LockEntry))
	}
	writeList(b, tr("No se tocan", "Not touched"), r.Kept)
	if r.Toggle != nil {
		writeToggle(b, r.Toggle, r.Repair == "enable_and_link")
	}
}

// isSiteInput reports whether an install source is a website rather than
// GitHub.
func isSiteInput(input string) bool {
	in := strings.ToLower(strings.TrimSpace(input))
	return strings.HasPrefix(in, "https://") && !strings.HasPrefix(in, "https://github.com/") &&
		!strings.HasPrefix(in, "https://www.github.com/")
}

// installOrigin names where an install comes from: the owner/repo of
// GitHub, or «sitio web <host> (no es GitHub)» for a website.
func installOrigin(source, site string) string {
	if site == "" {
		return SafeLine(source)
	}
	return fmt.Sprintf(tr("sitio web %s (no es GitHub)", "website %s (not GitHub)"), SafeLine(source))
}

// Reinstall is what doctor fix says for the reinstall repair before its
// review: the repair has no plan of its own and goes through the install
// review of the entry's source, then a plan that replaces the entry.
func Reinstall(r *app.Reinstall) string {
	if r.Input == "" {
		return fmt.Sprintf(tr("La entrada «%s» no viene de GitHub (%s %s): skillhub no puede reinstalarla. No se cambió nada.\n", "The entry “%s” does not come from GitHub (%s %s): skillhub cannot reinstall it. Nothing was changed.\n"),
			SafeLine(r.Key), SafeLine(r.SourceType), SafeLine(r.Source))
	}
	return fmt.Sprintf(tr("Reinstalar «%s» es instalarla de nuevo desde su origen, %s: primero se revisa la revisión que se instalaría y después el plan que reemplaza su entrada del lock.\n", "Reinstalling “%s” means installing it again from its source, %s: first the review of what would be installed is shown, and then the plan that replaces its lock entry.\n"),
		SafeLine(r.Key), SafeLine(r.Input))
}

// InstallReview is the complete review of a prepared install: the files,
// the risk labels and the diff of each file against nothing. It is what
// the plan identifier covers (A2 of L51).
func InstallReview(rev app.Revision, diffs []app.FileDiff) string {
	var b strings.Builder
	key, tree := SafeLine(rev.Prepared.Resolved.Key), SafeLine(short(rev.Prepared.TreeSHA))
	if rev.Site != "" {
		fmt.Fprintf(&b, tr("Revisión de %s (%s, árbol %s)\n", "Review of %s (%s, tree %s)\n"), key, installOrigin(rev.Repo, rev.Site), tree)
	} else {
		fmt.Fprintf(&b, tr("Revisión de %s (%s, commit %s, árbol %s)\n", "Review of %s (%s, commit %s, tree %s)\n"), key, SafeLine(rev.Input), SafeLine(short(rev.Commit)), tree)
	}
	fmt.Fprintf(&b, tr("Etiquetas: %s\n", "Labels: %s\n"), labelList(rev.Prepared.Labels))
	b.WriteString(NewPermissions)
	b.WriteString(tr("Archivos:\n", "Files:\n"))
	for _, fc := range rev.Prepared.FileChanges {
		fmt.Fprintf(&b, "  %s\t%s %s\n", SafeLine(fc.Path), FileChangeKind(fc.Change), SafeLine(fc.NewMode))
	}
	if len(rev.Prepared.FrontmatterDelta.Changed) > 0 {
		fmt.Fprintf(&b, tr("Frontmatter: %s\n", "Frontmatter: %s\n"), joinSafe(rev.Prepared.FrontmatterDelta.Changed))
	}
	for _, d := range diffs {
		fmt.Fprintf(&b, "\n%s\n", SafeLine(d.Path))
		switch {
		case d.Binary:
			b.WriteString(tr("(archivo binario: sin diff de texto)\n", "(binary file: no text diff)\n"))
		case d.Unified == "":
			b.WriteString(tr("(sin contenido de texto)\n", "(no text content)\n"))
		default:
			b.WriteString(SafeDiff(d.Path, d.Unified))
		}
	}
	b.WriteString("\n")
	return b.String()
}

func labelList(labels []domain.Label) string {
	if len(labels) == 0 {
		return tr("ninguna", "none")
	}
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		out = append(out, Label(l))
	}
	return strings.Join(out, ", ")
}

// Done is what a plan that ran says: how to undo it, the candidates it
// superseded and the harnesses to reload.
func Done(res app.Result) string {
	var b strings.Builder
	b.WriteString(tr("Hecho.\n", "Done.\n"))
	if res.Proposal.Batch != nil {
		fmt.Fprintf(&b, tr("Instaladas %s\n", "Installed %s\n"), SkillsNamed(LockBatchNames(res.Proposal)))
	}
	if len(res.Superseded) > 0 {
		fmt.Fprintf(&b, tr("Actualizaciones pendientes marcadas como reemplazadas: %s\n", "Pending updates marked as superseded: %s\n"), joinSafe(res.Superseded))
	}
	if len(res.Proposal.Reload) > 0 {
		fmt.Fprintf(&b, tr("Recarga las skills en: %s (/reload-skills, o reinicia Gemini CLI y Qwen Code)\n", "Reload the skills in: %s (/reload-skills, or restart Gemini CLI and Qwen Code)\n"), joinSafe(res.Proposal.Reload))
	}
	// An undo cannot itself be undone, so it offers no undo command.
	if res.SnapshotID != "" && res.Proposal.Operation != "v2:undo" {
		fmt.Fprintf(&b, tr("Para deshacerlo: skillhub undo %s --to %s\n", "To undo it: skillhub undo %s --to %s\n"), SafeLine(UndoTarget(res.Proposal)), SafeLine(res.SnapshotID))
	}
	return b.String()
}

// UndoTarget is the journal target of a plan's operation: what undo takes.
func UndoTarget(p app.Proposal) string { return p.Operation }

// Recovery tells what recover did with a version 2 operation.
func Recovery(r app.ManagedRecovery) string {
	switch {
	case !r.Found:
		return RecoverNoOp
	case r.Committed && r.Undo:
		return tr("La operación de deshacer interrumpida ya se había completado: se terminó de cerrar.\n", "The interrupted undo operation had already completed: its closing was finished.\n")
	case r.Committed:
		return fmt.Sprintf(tr("La operación de gestión interrumpida ya se había completado: se terminó de cerrar. Se deshace con su snapshot %s (búscala en «skillhub history»).\n", "The interrupted management operation had already completed: its closing was finished. It is undone with its snapshot %s (find it in “skillhub history”).\n"), SafeLine(r.SnapshotID))
	default:
		return fmt.Sprintf(tr("Se revirtió la operación de gestión interrumpida (plan %s): todo quedó como estaba antes de empezar.\n", "The interrupted management operation was reverted (plan %s): everything is as it was before it started.\n"), SafeLine(r.PlanID))
	}
}

type rateLimitInfo interface {
	RateLimitReset() time.Time
	RateLimitUnauthenticated() bool
}

type retryAfterInfo interface {
	RateLimitRetryAfter() time.Duration
}

type unauthNotFoundInfo interface {
	UnauthenticatedNotFound() bool
}

type githubToolMissing interface {
	GitHubToolMissing() bool
}

type blobSHAMismatch interface {
	BlobSHAMismatch() bool
}

func isUnauthRateLimitErr(err error) bool {
	var info rateLimitInfo
	return errors.As(err, &info) && info.RateLimitUnauthenticated()
}

func formatWaitDuration(d time.Duration) string {
	if d < time.Minute {
		secs := max(int(d.Round(time.Second)/time.Second), 1)
		if secs == 1 {
			return tr("1 segundo", "1 second")
		}
		return fmt.Sprintf(tr("%d segundos", "%d seconds"), secs)
	}
	mins := int((d + time.Minute - 1) / time.Minute)
	if mins == 1 {
		return tr("1 minuto", "1 minute")
	}
	return fmt.Sprintf(tr("%d minutos", "%d minutes"), mins)
}

func formatRateLimit(err error) string {
	var info rateLimitInfo
	if errors.As(err, &info) && info.RateLimitUnauthenticated() {
		var ra retryAfterInfo
		if errors.As(err, &ra) && ra.RateLimitRetryAfter() > 0 {
			return fmt.Sprintf(tr(
				"se alcanzó el límite secundario de GitHub sin sesión; espera %s o ejecuta «gh auth login» para tener un límite mucho mayor",
				"the GitHub secondary usage limit without a session was reached; wait %s or run “gh auth login” for a much higher limit",
			), formatWaitDuration(ra.RateLimitRetryAfter()))
		}
		if resetAt := info.RateLimitReset(); !resetAt.IsZero() {
			return fmt.Sprintf(tr(
				"se agotó el límite de uso de GitHub sin sesión (60 consultas por hora); vuelve a intentarlo a las %s (hora local) o ejecuta «gh auth login» para tener un límite mucho mayor",
				"the GitHub usage limit without a session was reached (60 requests per hour); try again at %s (local time) or run “gh auth login” for a much higher limit",
			), resetAt.Local().Format("15:04"))
		}
		return tr(
			"se agotó el límite de uso de GitHub sin sesión (60 consultas por hora); vuelve a intentarlo más tarde o ejecuta «gh auth login» para tener un límite mucho mayor",
			"the GitHub usage limit without a session was reached (60 requests per hour); try again later or run “gh auth login” for a much higher limit",
		)
	}
	return tr("se agotó el límite de uso de GitHub; vuelve a intentarlo más tarde", "the GitHub usage limit was reached; try again later")
}

func noGitHubToolText() string {
	return tr(
		"ni gh ni curl están instalados; instala gh (GitHub CLI) y ejecuta «gh auth login», o instala curl para consultar repositorios públicos de GitHub; no se cambió nada",
		"neither gh nor curl is installed; install gh (GitHub CLI) and run “gh auth login”, or install curl to query public GitHub repositories; nothing was changed",
	)
}

func blobSHAMismatchText() string {
	return tr(
		"el contenido no coincide con su huella; no se instaló nada",
		"the content does not match its digest; nothing was installed",
	)
}

// HasGitHubCheckError reports whether err is an unauthenticated rate limit or
// missing gh/curl failure that should be explained inline in the TUI.
func HasGitHubCheckError(err error) bool {
	var tm githubToolMissing
	if errors.Is(err, app.ErrNoGitHubTool) || (errors.As(err, &tm) && tm.GitHubToolMissing()) {
		return true
	}
	return isUnauthRateLimitErr(err)
}

// GitHubCheckError explains an unauthenticated GitHub rate limit, missing
// gh/curl tools, or a blob digest mismatch in plain words; authenticated and
// other errors keep their raw SafeLine text.
func GitHubCheckError(err error) string {
	var tm githubToolMissing
	if errors.Is(err, app.ErrNoGitHubTool) || (errors.As(err, &tm) && tm.GitHubToolMissing()) {
		return SafeLine(noGitHubToolText())
	}
	if isUnauthRateLimitErr(err) {
		return SafeLine(formatRateLimit(err))
	}
	var bm blobSHAMismatch
	if errors.Is(err, app.ErrBlobSHAMismatch) || (errors.As(err, &bm) && bm.BlobSHAMismatch()) {
		return SafeLine(blobSHAMismatchText())
	}
	return SafeLine(fmt.Sprint(err))
}

// Refusal explains a refusal of a version 2 operation, with its cause, for
// the request that got it. ok is false when err is not a refusal. Every
// refusal is one line, so the whole sentence is SafeLine: the keys, paths
// and harnesses it names print escaped.
func Refusal(err error, req app.Request) (msg string, ok bool) {
	if msg, ok := lockRefusal(err, false); ok {
		return msg, true
	}
	var re *app.RefusalError
	if !errors.As(err, &re) {
		return "", false
	}
	if errors.Is(re.Kind, app.ErrRateLimited) {
		return SafeLine(formatRateLimit(re.Err)), true
	}
	if errors.Is(re.Kind, app.ErrRepoNotFound) {
		var unf unauthNotFoundInfo
		if errors.As(re.Err, &unf) && unf.UnauthenticatedNotFound() {
			return SafeLine(fmt.Sprintf(tr(
				"el repositorio %s no existe en GitHub o no es visible sin sesión (si es privado, inicia sesión con «gh auth login»)",
				"the repository %s does not exist on GitHub or is not visible without a session (if it is private, sign in with “gh auth login”)",
			), installInput(req))), true
		}
	}
	for _, r := range refusalTexts {
		if errors.Is(re.Kind, r.kind) {
			msg := SafeLine(r.text(req, re.Related))
			if errors.Is(re.Kind, app.ErrAmbiguousSkill) {
				if choices := app.InstallChoices(err); len(choices) > 0 {
					var b strings.Builder
					b.WriteString(msg)
					for _, c := range choices {
						fmt.Fprintf(&b, "\n  - %s (%s)", SafeLine(c.Name), SafeLine(c.Source))
					}
					return b.String(), true
				}
			}
			return msg, true
		}
	}
	return "", false
}

type refusalText struct {
	kind error
	text func(req app.Request, related []string) string
}

// foreignZoneRefusal tells a key in a zone skillhub does not manage. An
// install has its own words: the skill is not installed yet.
func foreignZoneRefusal(req app.Request, _ []string) string {
	if req.Action == app.ActionInstall || req.Install != nil {
		return tr("skillhub no puede gestionar una skill con esa clave: su carpeta o su enlace quedaría en una zona reservada; no se instaló nada", "skillhub cannot manage a skill with that key: its folder or its link would be in a reserved zone; nothing was installed")
	}
	return tr("la skill está en una zona que skillhub nunca toca (synced/, un plugin, .system, _shared/ o gentle-ai); solo se informa", "the skill is in a zone that skillhub never touches (synced/, a plugin, .system, _shared/ or gentle-ai); it is only reported")
}

var refusalTexts = []refusalText{
	{app.ErrPlanChanged, trFixed("el plan cambió desde que lo viste; no se ejecutó nada", "the plan changed since you saw it; nothing was run")},
	{app.ErrNoPlan, trFixed("esta reparación no tiene un plan propio que aplicar", "this repair has no plan of its own to apply")},
	{app.ErrInvalidRequest, trFixed("la solicitud no es válida", "the request is not valid")},
	{app.ErrInvalidKey, trKey("«%s» no es un nombre de skill válido: es el nombre de su carpeta en el almacén, sin barras", "“%s” is not a valid skill name: it is the name of its folder in the store, without slashes")},
	{app.ErrNotFound, trKey("no hay ninguna skill administrable «%s»; «skillhub scan» lista las skills y «skillhub doctor», las que están fuera del almacén", "there is no manageable skill “%s”; “skillhub scan” lists the skills and “skillhub doctor”, those outside the store")},
	{app.ErrLinkedOutside, trKey("la carpeta de «%s» es un enlace hacia otro lugar; skillhub no la gestiona y no se cambió nada", "the folder of “%s” is a link to another place; skillhub does not manage it and nothing was changed")},
	{app.ErrForeignZone, foreignZoneRefusal},
	{app.ErrAmbiguous, trKey("«%s» corresponde a más de una skill; skillhub nunca elige una por su nombre", "“%s” matches more than one skill; skillhub never picks one by its name")},
	{app.ErrAlias, trKey("«%s» es un alias de otra carpeta de skill; usa el nombre de la carpeta real", "“%s” is an alias of another skill folder; use the name of the real folder")},
	{app.ErrChanged, trFixed("la skill cambió mientras se observaba; vuelve a intentarlo", "the skill changed while it was being observed; try again")},
	{app.ErrAlreadyDisabled, trKey("«%s» ya está desactivada", "“%s” is already disabled")},
	{app.ErrNotDisabled, trKey("«%s» no está desactivada", "“%s” is not disabled")},
	{app.ErrKeyReinstalled, func(req app.Request, related []string) string {
		return fmt.Sprintf(tr("mientras «%s» estaba desactivada se volvió a instalar una skill con la misma clave%s; elige cuál conservar: elimina primero la instalada, o conserva la instalada y descarta la desactivada", "while “%s” was disabled, a skill with the same key was installed again%s; choose which one to keep: remove the installed one first, or keep the installed one and discard the disabled one"), req.Key, inParens(related))
	}},
	{app.ErrKeyInUse, trFixed("la clave ya está ocupada en el almacén", "the key is already taken in the store")},
	{app.ErrKeyExists, func(req app.Request, related []string) string {
		return fmt.Sprintf(tr("ya existe una skill con la clave «%s»%s; instalar nunca reemplaza una skill", "a skill with the key “%s”%s already exists; installing never replaces a skill"), installKey(req), inParens(related))
	}},
	{app.ErrUnknownHarness, func(req app.Request, _ []string) string {
		if req.Harness == "" {
			return tr("uno de los agentes indicados no es conocido; «skillhub scan» muestra los agentes", "one of the given agents is not known; “skillhub scan” shows the agents")
		}
		return fmt.Sprintf(tr("«%s» no es un agente conocido", "“%s” is not a known agent"), req.Harness)
	}},
	{app.ErrNotAdministrable, trFixed("ese agente no tiene un directorio de enlaces que skillhub pueda gestionar: lee el almacén directamente o no admite enlaces", "that agent has no links directory that skillhub can manage: it reads the store directly or does not support links")},
	{app.ErrHarnessNotDetected, trFixed("ese agente no está detectado en esta máquina", "that agent is not detected on this machine")},
	{app.ErrNotLinked, func(req app.Request, _ []string) string {
		return fmt.Sprintf(tr("%s no tiene un enlace a «%s»", "%s has no link to “%s”"), req.Harness, req.Key)
	}},
	{app.ErrAlreadyLinked, func(req app.Request, _ []string) string {
		return fmt.Sprintf(tr("%s ya enlaza «%s»", "%s already links “%s”"), req.Harness, req.Key)
	}},
	{app.ErrPathTaken, func(req app.Request, _ []string) string {
		if k := installKey(req); k != "" {
			return fmt.Sprintf(tr("ya existe algo en una ruta que el plan de «%s» necesita; skillhub no lo reemplaza", "something already exists at a path that the plan for “%s” needs; skillhub does not replace it"), k)
		}
		return tr("ya existe algo en una ruta que el plan necesita; skillhub no lo reemplaza", "something already exists at a path that the plan needs; skillhub does not replace it")
	}},
	{app.ErrParkingVisible, trFixed("la zona de aparcamiento queda dentro de un directorio que lee un agente; desactivar no ocultaría la skill", "the parking zone is inside a directory that an agent reads; disabling would not hide the skill")},
	{app.ErrNothingToAdopt, trFixed("no hay ninguna skill que adoptar en OFF/", "there is no skill to adopt in OFF/")},
	{app.ErrNeighbourParked, func(req app.Request, related []string) string {
		if len(related) == 0 {
			return fmt.Sprintf(tr("«%s» no puede volver al lock: falta una entrada vecina que skillhub no guarda", "“%s” cannot go back to the lock: a neighbouring entry that skillhub does not keep is missing"), req.Key)
		}
		cmds := make([]string, 0, len(related))
		for _, k := range related {
			cmds = append(cmds, tr("«skillhub skills enable ", "“skillhub skills enable ")+k+tr("»", "”"))
		}
		return fmt.Sprintf(tr("«%s» no puede volver todavía a su posición en el lock: su vecina %s también está desactivada, y las entradas vuelven en el orden inverso al que salieron. Activa primero %s con %s", "“%s” cannot go back to its position in the lock yet: its neighbour %s is also disabled, and entries come back in the reverse of the order they left. Enable %s first with %s"),
			req.Key, strings.Join(related, ", "), strings.Join(related, ", "), strings.Join(cmds, tr(" y ", " and ")))
	}},
	{app.ErrBadParkedRecord, trFixed("el registro de la skill desactivada no coincide con su carpeta aparcada; no se toca nada", "the record of the disabled skill does not match its parked folder; nothing is touched")},
	{app.ErrNameMismatch, trFixed("el name del frontmatter no coincide con la clave de la skill en el almacén; skillhub no instala una skill cuyo nombre y carpeta difieren", "the frontmatter name does not match the key of the skill in the store; skillhub does not install a skill whose name and folder differ")},
	{app.ErrPinnedRef, trFixed("el origen fija un ref y una instalación nunca escribe un ref en el lock; indica el origen sin ref", "the source pins a ref and an install never writes a ref in the lock; give the source without a ref")},
	{app.ErrMissingDir, trFixed("falta un directorio que la instalación necesita (~/.agents/skills o el directorio de enlaces de un destino)", "a directory that the install needs is missing (~/.agents/skills or the links directory of a target)")},
	{app.ErrInvalidReview, trFixed("la revisión no es una instalación preparada; vuelve a ejecutar el comando", "the review is not a prepared install; run the command again")},
	{app.ErrStagingChanged, trFixed("la copia preparada cambió desde que se revisó; vuelve a ejecutar el comando para revisarla de nuevo", "the prepared copy changed since it was reviewed; run the command again to review it anew")},
	{app.ErrUnsupportedSource, func(req app.Request, _ []string) string {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(installInput(req))), "http://") {
			return tr("un sitio web se lee solo por https: escribe https:// en lugar de http://", "a website is read only over https: write https:// instead of http://")
		}
		return tr("origen no admitido: instalar acepta GitHub (owner/repo, owner/repo@skill, owner/repo/ruta o github.com/o/r/tree/ref/ruta) o un sitio web que publica /.well-known/agent-skills/ (https://sitio@skill)", "unsupported source: install accepts GitHub (owner/repo, owner/repo@skill, owner/repo/path or github.com/o/r/tree/ref/path) or a website that publishes /.well-known/agent-skills/ (https://site@skill)")
	}},
	{app.ErrNoSkill, trFixed("no se encontró ninguna skill (SKILL.md) en ese origen", "no skill (SKILL.md) was found at that source")},
	{app.ErrAmbiguousSkill, func(req app.Request, _ []string) string {
		if isSiteInput(installInput(req)) {
			return tr("el sitio web publica varias skills; indica una con https://sitio@skill", "the website publishes several skills; give one with https://site@skill")
		}
		return tr("el origen contiene varias skills; indica una con owner/repo@skill o con su ruta", "the source contains several skills; give one with owner/repo@skill or with its path")
	}},
	{app.ErrUnreadable, unreadRefusal},
	{app.ErrStale, trFixed("el hallazgo cambió desde que se detectó o ya no existe; vuelve a ejecutar «skillhub doctor»", "the finding changed since it was detected or no longer exists; run “skillhub doctor” again")},
	{app.ErrNotOffered, trFixed("esa reparación no se aplica a este hallazgo; «skillhub doctor» lista las que sí", "that repair does not apply to this finding; “skillhub doctor” lists the ones that do")},
	{app.ErrNeedsCanonical, trFixed("esta reparación necesita que elijas la carpeta canónica con --canonical <ruta>", "this repair needs you to choose the canonical folder with --canonical <path>")},
	{app.ErrBadCanonical, trFixed("la carpeta indicada con --canonical no es una de las carpetas de la skill", "the folder given with --canonical is not one of the skill's folders")},
	{app.ErrLockedSkill, trFixed("la carpeta de una skill del lock nunca se reemplaza por una copia de origen desconocido", "the folder of a lock skill is never replaced by a copy of unknown source")},
	{app.ErrLinkedCopy, trFixed("hay enlaces que llevan a una carpeta que la reparación movería o borraría", "there are links that lead to a folder that the repair would move or delete")},
	{app.ErrNoPlacement, trFixed("un agente que no lee el almacén perdería la skill", "an agent that does not read the store would lose the skill")},
	{app.ErrAgentsLink, trFixed("~/.agents, o una de sus carpetas (skills o .skillhub), es un enlace que no lleva a una carpeta. Revisa a dónde apunta y corrígelo. Si quedó una operación sin terminar, recupérala después.", "~/.agents, or one of its folders (skills or .skillhub), is a link that does not lead to a folder. Check where it points and fix it. If an operation was left unfinished, recover it afterwards.")},
	{app.ErrDamagedRecord, func(_ app.Request, related []string) string {
		return fmt.Sprintf(tr("el registro de la operación interrumpida está dañado: su id de snapshot «%s» no es válido. No se recuperó la operación. Revisa state.json en la carpeta de estado de skillhub.", "the record of the interrupted operation is damaged: its snapshot id “%s” is not valid. The operation was not recovered. Check state.json in the skillhub state folder."), strings.Join(related, ""))
	}},
	{app.ErrPrecondition, trFixed("algo que el plan esperaba cambió; no se cambió nada. Vuelve a ver el plan", "something the plan expected changed; nothing was changed. Review the plan again")},
	{app.ErrForeignState, trFixed("otro programa cambió algo durante la operación; se conservaron los dos estados y no se sobrescribió nada. Ejecuta «skillhub recover» para ver el diagnóstico", "another program changed something during the operation; both states were kept and nothing was overwritten. Run “skillhub recover” to see the diagnosis")},
	{app.ErrOperationPending, trFixed("hay una operación sin terminar; ejecuta «skillhub recover» antes de continuar", "there is an unfinished operation; run “skillhub recover” before continuing")},
	{app.ErrChangedSince, trFixed("algo cambió después de la operación; deshacer se niega para no pisar ese cambio", "something changed after the operation; undo refuses so as not to overwrite that change")},
	{app.ErrNothingToUndo, trFixed("no hay nada que deshacer", "there is nothing to undo")},
	{app.ErrCloneACLs, func(req app.Request, _ []string) string {
		if req.Action == app.ActionRemove {
			return CloneRemoveUnsupported
		}
		return CloneUnsupported
	}},
	{app.ErrCloneUnsupported, func(app.Request, []string) string { return CloneUnsupported }},
	{app.ErrUnsupportedTree, trFixed("la carpeta no se puede guardar en un snapshot (por ejemplo, es un clon de git o pertenece a uno, o tiene archivos especiales o bits setuid)", "the folder cannot be saved in a snapshot (for example, it is a git clone or belongs to one, or it has special files or setuid bits)")},
	{app.ErrNoEntryToReinstall, func(req app.Request, _ []string) string {
		return fmt.Sprintf(tr("el lock no tiene ninguna entrada «%s» que reinstalar; para una skill nueva, usa «skillhub skills install»", "the lock has no entry “%s” to reinstall; for a new skill, use “skillhub skills install”"), installKey(req))
	}},
	{app.ErrEntryPinsRef, func(req app.Request, _ []string) string {
		return fmt.Sprintf(tr("la entrada «%s» del lock fija un ref, y skillhub nunca quita el ref de una entrada; no se reinstala", "the lock entry “%s” pins a ref, and skillhub never removes the ref of an entry; it is not reinstalled"), installKey(req))
	}},
	{app.ErrSourceMismatch, func(req app.Request, _ []string) string {
		repo := ""
		if req.Install != nil {
			repo = req.Install.Revision.Repo
		}
		return fmt.Sprintf(tr("la entrada «%s» del lock registra otro origen que %s; reinstalar solo usa el origen que registra la entrada", "the lock entry “%s” records a different source than %s; reinstall only uses the source the entry records"), installKey(req), repo)
	}},
	{app.ErrLinkedLinkDir, trFixed("el directorio de enlaces está bajo un enlace simbólico cuya ruta real no se pudo leer; no se crea un enlace que quedaría roto", "the links directory is under a symbolic link whose real path could not be read; a link that would be left broken is not created")},
	{app.ErrCanonicalNotUsed, trFixed("--canonical solo se usa con la reparación adopt, que elige la carpeta canónica; no se cambió nada", "--canonical is only used with the adopt repair, which chooses the canonical folder; nothing was changed")},
	{app.ErrRepoNotFound, func(req app.Request, _ []string) string {
		return fmt.Sprintf(tr("el repositorio %s no existe en GitHub o no es visible con tu sesión de gh", "the repository %s does not exist on GitHub or is not visible with your gh session"), installInput(req))
	}},
	{app.ErrRefNotFound, trFixed("el ref o la ruta indicados no existen en el repositorio de GitHub", "the given ref or path does not exist in the GitHub repository")},
	{app.ErrRateLimited, trFixed("se agotó el límite de uso de GitHub; vuelve a intentarlo más tarde", "the GitHub usage limit was reached; try again later")},
	{app.ErrNotAuthenticated, trFixed("gh no tiene una sesión iniciada; ejecuta «gh auth login» y vuelve a intentarlo", "gh has no signed-in session; run “gh auth login” and try again")},
	{app.ErrNoGitHubTool, func(app.Request, []string) string { return noGitHubToolText() }},
	{app.ErrBlobSHAMismatch, func(app.Request, []string) string { return blobSHAMismatchText() }},
	{app.ErrGitHubUnavailable, trFixed("no se pudo consultar GitHub (¿sin conexión a la red, o gh falló?); no se cambió nada", "could not query GitHub (no network connection, or did gh fail?); nothing was changed")},
	{app.ErrSiteUnavailable, trFixed("no se pudo leer el sitio web (¿sin conexión a la red, sin curl, o el sitio respondió con un error?); no se cambió nada", "could not read the website (no network connection, no curl, or did the site respond with an error?); nothing was changed")},
	{app.ErrNoWellKnown, trFixed("el sitio web no publica skills en /.well-known/agent-skills/ ni en /.well-known/skills/ (si indicaste una ruta, se busca solo bajo esa ruta); no se cambió nada", "the website does not publish skills at /.well-known/agent-skills/ or at /.well-known/skills/ (if you gave a path, it is searched only under that path); nothing was changed")},
	{app.ErrWebTooLarge, trFixed("la skill del sitio web supera los límites de descarga (cantidad de archivos o tamaño); no se instaló nada", "the website skill exceeds the download limits (number of files or size); nothing was installed")},
	{app.ErrUnsafeWebFile, trFixed("el índice del sitio web nombra un archivo que skillhub no descarga: una ruta no segura, otro sitio o algo fuera de la dirección indicada; no se instaló nada", "the website index names a file that skillhub does not download: an unsafe path, another site or something outside the given address; nothing was installed")},
	{app.ErrWebDigestMismatch, trFixed("la skill descargada no coincide con el digest que publica el índice del sitio web; no se instaló nada", "the downloaded skill does not match the digest that the website index publishes; nothing was installed")},
	{app.ErrWebArchive, trFixed("el sitio web publica la skill como un archivo comprimido, que skillhub todavía no instala; no se cambió nada", "the website publishes the skill as a compressed archive, which skillhub does not install yet; nothing was changed")},
	{app.ErrLockUnsupported, trFixed("el lock de skills tiene una versión que skillhub no escribe (solo la 3, la de npx skills 1.9.0); no se cambió nada", "the skills lock has a version that skillhub does not write (only 3, the one from npx skills 1.9.0); nothing was changed")},
	{app.ErrStagingFailed, trFixed("no se pudo leer ni vaciar la copia preparada para instalar en ~/.agents/.skillhub/staging; revisa los permisos de esa carpeta y vuelve a intentarlo", "could not read or empty the copy prepared for install in ~/.agents/.skillhub/staging; check the permissions of that folder and try again")},
	{app.ErrLockMalformed, trFixed("el lock de skills está mal formado; skillhub no lo toca. Corrígelo o vuelve a generarlo con npx skills", "the skills lock is malformed; skillhub does not touch it. Fix it or generate it again with npx skills")},
	{app.ErrLockChanged, trFixed("el lock de skills cambió mientras tanto (quizá por «npx skills»); no se cambió nada. Vuelve a ver el plan", "the skills lock changed in the meantime (perhaps because of “npx skills”); nothing was changed. Review the plan again")},
	{app.ErrNoProject, func(req app.Request, _ []string) string {
		if req.Action == app.ActionCopy {
			return tr("no hay un proyecto actual válido: ejecuta el comando dentro de la carpeta del proyecto al que quieres copiar skills", "there is no valid current project: run the command inside the folder of the project you want to copy skills into")
		}
		return tr("no hay un proyecto actual válido desde el que eliminar una skill de proyecto", "there is no valid current project to remove a project skill from")
	}},
	{app.ErrProjectLinked, trFixed("la raíz o la carpeta de la skill en el proyecto es un enlace simbólico; skillhub solo opera sobre carpetas reales del proyecto actual", "the root or the skill folder in the project is a symbolic link; skillhub only works on real folders of the current project")},
	{app.ErrWrongProject, func(_ app.Request, related []string) string {
		if len(related) > 0 {
			return fmt.Sprintf(tr("esta operación pertenece al proyecto %s; vuelve a abrir skillhub desde esa carpeta para continuarla o deshacerla", "this operation belongs to the project %s; open skillhub again from that folder to continue or undo it"), SafeLine(related[0]))
		}
		return tr("esta operación pertenece a otro proyecto; vuelve a abrir skillhub desde esa carpeta para continuarla o deshacerla", "this operation belongs to another project; open skillhub again from that folder to continue or undo it")
	}},
	{app.ErrNotMissing, trFixed("el lock del proyecto no registra una skill faltante con ese nombre (o la skill ya está en el proyecto)", "the project lock records no missing skill with that name (or the skill is already in the project)")},
	{app.ErrNotRestorable, trFixed("esta entrada del lock no se puede restaurar desde GitHub: solo se reinstalan las skills de GitHub que registran su repositorio y la ruta de su SKILL.md", "this lock entry cannot be restored from GitHub: only GitHub skills that record their repository and the path of their SKILL.md are reinstalled")},
	{app.ErrLockedMismatch, trFixed("GitHub no tiene lo que registra el lock (otra ruta u otro commit); no se instaló nada", "GitHub does not hold what the lock records (another path or another commit); nothing was installed")},
	{app.ErrNeedsApproval, trFixed("el plan tiene avisos y no se aplica sin tu aprobación explícita de esos avisos; no se cambió nada", "the plan has warnings and it does not run without your explicit approval of them; nothing was changed")},
	{app.ErrNoGlobalCopy, trFixed("ninguna skill global tiene el mismo origen y el mismo contenido que registra el lock; no se copió nada", "no global skill has the same origin and the same content the lock records; nothing was copied")},
	{app.ErrProjectLockUnreadable, trFixed("no se pudo leer el skills-lock.json del proyecto (una versión que skillhub no lee, o un archivo dañado); no se decidió nada sobre él", "the skills-lock.json of the project could not be read (a version skillhub does not read, or a damaged file); nothing was decided about it")},
	{app.ErrCrossDevice, trFixed("la carpeta de la skill y la papelera de skillhub están en sistemas de archivos distintos; no se movió nada", "the skill folder and the skillhub trash are on different file systems; nothing was moved")},
	{app.ErrSameFile, func(req app.Request, _ []string) string {
		if req.Action == app.ActionEnable {
			return tr("dos rutas del plan apuntan a la misma carpeta en el disco; no se cambió nada. Separa los directorios enlazados o elimina la skill desactivada",
				"two paths in the plan point to the same folder on disk; nothing was changed. Separate the linked directories or remove the disabled skill")
		}
		return tr("dos rutas del plan apuntan a la misma carpeta en el disco; no se cambió nada para no borrar ni reemplazar la carpeta original. Revisa si hay enlaces simbólicos en las carpetas padre o diferencias de mayúsculas en el nombre",
			"two paths in the plan point to the same folder on disk; nothing was changed so as not to delete or replace the original folder. Check for symbolic links in the parent folders or case differences in the name")
	}},
	{app.ErrCopyOrigin, func(_ app.Request, _ []string) string {
		return tr("el origen indicado no sirve: tiene que ser la carpeta de otro proyecto que exista (no el proyecto actual) o «global»; no se cambió nada", "the given origin cannot be used: it must be the folder of another project that exists (not the current project) or “global”; nothing was changed")
	}},
	{app.ErrCopyNotOffered, trFixed("el origen no ofrece esa skill o ese tema; sin --skill ni --theme, el comando lista lo que ofrece", "the origin does not offer that skill or theme; without --skill or --theme, the command lists what it offers")},
	{app.ErrNothingToCopy, trFixed("no hay ninguna skill marcada para copiar", "no skill is marked to copy")},
	{app.ErrAlreadyInProject, trFixed("la skill ya está en este proyecto (en una carpeta o en su lock); copiar nunca reemplaza nada, así que no se cambió nada", "the skill is already in this project (in a folder or in its lock); copying never replaces anything, so nothing was changed")},
	{app.ErrProjectFolderUnusable, trFixed("una carpeta de skills del proyecto (.agents/skills o .claude/skills) es un enlace o no es una carpeta, y no se puede escribir en ella; no se cambió nada", "a skills folder of the project (.agents/skills or .claude/skills) is a link or not a folder, and cannot be written; nothing was changed")},
	{app.ErrCopyProvenance, trFixed("el origen de una skill no se puede escribir en el lock del proyecto; no se cambió nada", "the origin of a skill cannot be written in the project lock; nothing was changed")},
	{app.ErrCopyDuplicate, trFixed("dos de las skills elegidas darían la misma carpeta (los nombres solo difieren en mayúsculas o símbolos); copia una de ellas por separado", "two of the chosen skills would give the same folder (the names differ only in capitals or symbols); copy one of them separately")},
	{app.ErrCopySource, func(_ app.Request, related []string) string {
		if len(related) > 0 {
			return fmt.Sprintf(tr("la skill «%s» no se puede copiar con seguridad (un enlace que sale de su carpeta, un archivo que no es normal, o demasiado tamaño); no se cambió nada", "the skill “%s” cannot be copied safely (a link that leaves its folder, a file that is not regular, or too large); nothing was changed"), SafeLine(related[0]))
		}
		return tr("una skill no se puede copiar con seguridad (un enlace que sale de su carpeta, un archivo que no es normal, o demasiado tamaño); no se cambió nada", "a skill cannot be copied safely (a link that leaves its folder, a file that is not regular, or too large); nothing was changed")
	}},
}

// installKey is the skill key of an install or reinstall request.
func installKey(req app.Request) string {
	if req.Install != nil {
		return req.Install.Revision.Key
	}
	return req.Key
}

// installInput is the source the user gave an install or reinstall.
func installInput(req app.Request) string {
	if req.Install != nil {
		return req.Install.Revision.Input
	}
	return ""
}

func inParens(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return " (" + strings.Join(items, ", ") + ")"
}

// joinSafe joins the SafeLine of each item with commas.
func joinSafe(items []string) string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, SafeLine(it))
	}
	return strings.Join(out, ", ")
}

func indent(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = "  " + l
	}
	return strings.Join(lines, "\n")
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
