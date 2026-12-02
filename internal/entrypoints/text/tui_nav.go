package text

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// The texts of UX3 (S13, L85): four tabs with counters, Historial and
// Ajustes as shortcuts, the Skills filters and summary, the agent check
// boxes, undoing the last operation with z, the risk traffic light and the
// panel that guides. Neutral Spanish (S11).

// The four tabs and the two shortcuts of the header.
var (
	TUITabSkills  = "1 Skills"
	TUITabUpdates = "2 Actualizar"
	TUITabInstall = "3 Instalar"
	TUITabHealth  = "4 Salud"
	// TUIHeaderShortcuts follows the tabs when the terminal has room.
	TUIHeaderShortcuts = "h historial • c ajustes"
	// TUIHeaderShortcutsCompact is shown when the full header shortcuts do not fit.
	TUIHeaderShortcutsCompact = "h hist • c ajus"
	// TUIKeySkillDocument announces the SKILL.md viewer in Skills.
	TUIKeySkillDocument = "v ver SKILL.md"
	// TUIKeySettingsChangeSpace announces both enter and space in Settings.
	TUIKeySettingsChangeSpace = "enter/espacio cambiar"
	// TUICancelled is shown when an in-flight operation is cancelled with esc.
	TUICancelled = "Operación cancelada."
	// TUIWaitToQuit is shown when exiting would interrupt a write.
	TUIWaitToQuit = "Hay una operación en curso; espera a que termine para salir."
	// TUITitleHistory and TUITitleSettings name the shortcut open in the
	// header, after the tabs.
	TUITitleHistory  = "Historial"
	TUITitleSettings = "Ajustes"
)

// TUITab is a tab's label with its counter; n < 0 shows none.
func TUITab(label string, n int) string {
	if n < 0 {
		return label
	}
	return fmt.Sprintf("%s (%d)", label, n)
}

// SkillFilter is a filter of the Skills list by state, in the order f
// goes through them.
type SkillFilter int

// The filters of the Skills list.
const (
	FilterAll SkillFilter = iota
	FilterActive
	FilterDisabled
	FilterProblems
	FilterUpdates
	// FilterIgnored shows only the skills the user ignored (UX4); every
	// other filter leaves them out.
	FilterIgnored
	filterCount
)

// Next is the filter f goes to after this one.
func (f SkillFilter) Next() SkillFilter { return (f + 1) % filterCount }

var filterNames = map[SkillFilter]string{
	FilterActive:   "activas",
	FilterDisabled: "desactivadas",
	FilterProblems: "con problemas",
	FilterUpdates:  "con actualización",
	FilterIgnored:  "ignoradas",
}

// Name is how the title of the Skills list names the filter; "" for all.
func (f SkillFilter) Name() string { return filterNames[f] }

// TUISkillsListTitle heads the Skills list: the agent whose view is shown,
// if any, the state filter, and the rows shown.
func TUISkillsListTitle(agent string, f SkillFilter, n int) string {
	title := tr("Skills", "Skills")
	if agent != "" {
		title = tr("Qué ve "+agent, "What "+agent+" sees")
	}
	if name := f.Name(); name != "" {
		title += " · " + name
	}
	return fmt.Sprintf("%s (%d)", title, n)
}

// TUISkillsNoneShown replaces the list when the filters keep no row.
var TUISkillsNoneShown = "Ninguna skill cumple el filtro. Pulsa f o g para cambiarlo."

// SkillCounts are the numbers of the summary line above the Skills list.
type SkillCounts struct {
	Total, Active, Disabled, Updates, Problems int
	// Ignored are the skills the ignore setting hides; Total leaves them out.
	Ignored int
}

// TUISkillsSummary is the one line that tells, before the list, how the
// skills are.
func TUISkillsSummary(c SkillCounts) string {
	s := fmt.Sprintf(tr("%d skills · %d activas · %d desactivadas · %d con actualización · %d con problemas", "%d skills · %d enabled · %d disabled · %d with update · %d with problems"),
		c.Total, c.Active, c.Disabled, c.Updates, c.Problems)
	if c.Ignored > 0 {
		s += fmt.Sprintf(tr(" · %d ignoradas", " · %d ignored"), c.Ignored)
	}
	return s
}

// The agent filter (g) and the agent check boxes (l).
var (
	TUIAgentFilterQuestion = "¿Qué agente quieres ver?"
	TUIAgentFilterAll      = "Todos los agentes"
	TUIAgentFilterHint     = "Muestra solo las skills que ese agente ve."
	TUIKeysAgentFilter     = "↑/↓ elegir • enter ver • m comparar • esc volver"

	TUIKeysChecks = "↑/↓ elegir • espacio marcar • enter confirmar • esc cancelar"
	// TUIChecksFixed marks an agent the app cannot change now.
	TUIChecksFixed = "(ahora no se puede cambiar)"
	// TUIChecksNone answers enter on check boxes that changed nothing.
	TUIChecksNone = "No cambiaste ningún agente; no se hizo nada."
	// TUIChecksEmpty is the check boxes of a skill with no agent to link.
	TUIChecksEmpty = "No hay agentes donde haga falta enlazarla."
	// TUIChecksReading is shown while the choices are read.
	TUIChecksReading = "Leyendo en qué agentes está..."
	// TUIChainLeft follows a cancelled step of chained plans.
	TUIChainLeft = "Los demás cambios de agentes tampoco se aplicaron."
	// TUIChainStale follows a step that ran when the user had left.
	TUIChainStale = "Te fuiste de la pantalla: los demás cambios de agentes no se planificaron. Vuelve a elegirlos con [l]."

	TUIActionAgents = "[l] Elegir agentes"
	TUIKeyAgents    = "l elegir agentes"
	TUIKeyFind      = "/ buscar"
	TUIKeyStates    = "f filtrar"
	TUIKeyByAgent   = "g ver por agente"
)

// TUIAgentFilterItem formats a detected agent choice with its skill count,
// distinguishing zero skills explicitly.
func TUIAgentFilterItem(name string, count int) string {
	if count == 0 {
		return fmt.Sprintf(tr("%s (0 · sin skills)", "%s (0 · no skills)"), name)
	}
	return fmt.Sprintf("%s (%d)", name, count)
}

// TUIAgentFilterUndetected summarizes how many known agents were not
// detected on this machine, without listing all of them one by one.
func TUIAgentFilterUndetected(n int) string {
	if n <= 0 {
		return ""
	}
	if n == 1 {
		return tr("1 agente conocido: no detectado en este equipo.", "1 known agent: not detected on this machine.")
	}
	return fmt.Sprintf(tr("%d agentes conocidos: no detectados en este equipo.", "%d known agents: not detected on this machine."), n)
}

// TUIChecksQuestion heads the check boxes of the skill key.
func TUIChecksQuestion(key string) string {
	return fmt.Sprintf(tr("¿En qué agentes está %s?", "Which agents is %s in?"), SafeLine(key))
}

// TUIChecksInstall heads the check boxes of an install, its step 3.
var TUIChecksInstall = "Marca los agentes donde quedará disponible. Se proponen los detectados en tu equipo: es una propuesta, nunca un permiso."

// TUIChecksReaders tells, in one line, why the agents that read the store
// are not in the list.
func TUIChecksReaders(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf(tr("%s no aparece: lee las skills directamente del almacén, así que no necesita enlace.", "%s is not listed: it reads skills directly from the store, so it needs no link."), names[0])
	}
	return fmt.Sprintf(tr("%s no aparecen: leen las skills directamente del almacén, así que no necesitan enlace.", "%s are not listed: they read skills directly from the store, so they need no link."), JoinNames(names))
}

// TUIChainStep heads the confirmation of step i of n chained plans.
func TUIChainStep(i, n int) string {
	return fmt.Sprintf(tr("Cambio %d de %d", "Change %d of %d"), i, n)
}

// Undoing the last operation with z.
var (
	TUIUndoKey = "[z] deshacer"
	// TUIZNothing is z before anything was applied in this session.
	TUIZNothing = "Todavía no aplicaste nada en esta sesión que se pueda deshacer con z. Lo anterior está en el Historial (h)."
	// TUIZUndone is z after the last operation was an undo.
	TUIZUndone = "Lo último fue deshacer, y un deshacer no se puede deshacer. Puedes repetir la operación."
	// TUIZApplyAll is z after applying every update at once.
	TUIZApplyAll = "Aplicar todas hizo varias operaciones: deshaz cada una desde el Historial (h)."
)

// TUIWithUndo adds the z hint to the first line of a done message.
func TUIWithUndo(done string) string {
	first, rest, found := strings.Cut(done, "\n")
	first += " " + TUIUndoKey
	if found {
		return first + "\n" + rest
	}
	return first
}

// TUIUndoUpdateAsk starts the confirmation of undoing, with z, a version 1
// update.
func TUIUndoUpdateAsk(name string) Summary {
	return Summary{
		Question: fmt.Sprintf(tr("¿Deshacer la actualización de %s?", "Undo the update of %s?"), name),
		Lines: []string{
			tr("Vuelve a la versión que tenías antes de actualizarla.", "Goes back to the version you had before updating."),
			tr("La versión nueva se puede volver a aplicar desde Actualizar (2) cuando la revises otra vez.", "The new version can be applied again from Updates (2) when you review it again."),
		},
	}
}

// Risk is a level of the traffic light of an update or an install.
type Risk int

// The levels, lowest first.
const (
	RiskLow Risk = iota
	RiskMedium
	RiskReview
)

var riskNames = map[Risk]string{RiskLow: "● bajo", RiskMedium: "▲ medio", RiskReview: "◆ revisar"}

// Icon and word of the level, as the list shows it.
func (r Risk) String() string { return riskNames[r] }

// Icon is the level's icon alone.
func (r Risk) Icon() string { icon, _, _ := strings.Cut(riskNames[r], " "); return icon }

// Word is the level's word alone.
func (r Risk) Word() string { _, word, _ := strings.Cut(riskNames[r], " "); return word }

// riskOf is the level of each label, and its consequence.
var riskOf = map[domain.Label]struct {
	level Risk
	why   string
}{
	domain.LabelTextOnly:        {RiskLow, "cambia las instrucciones que lee el agente"},
	domain.LabelTouchesScripts:  {RiskMedium, "cambia un script que el agente podría ejecutar"},
	domain.LabelNonTextFiles:    {RiskMedium, "trae binarios u otros archivos que no son texto y no se pueden leer aquí"},
	domain.LabelLocallyModified: {RiskMedium, "reemplaza una edición tuya, que queda guardada en una copia"},
	domain.LabelModeChange:      {RiskReview, "cambia qué archivos se pueden ejecutar"},
	domain.LabelNewPermissions:  {RiskReview, "le da al agente permisos nuevos para ejecutar herramientas"},
	domain.LabelSuspiciousText:  {RiskReview, "trae texto sospechoso o direcciones web que conviene leer antes"},
}

// RiskOf is the traffic light of labels: the highest level among them,
// and the consequence of each label at that level, in one sentence. A
// change with no label is told at the low level: it still changes what the
// agent reads.
func RiskOf(labels []domain.Label) (Risk, string) {
	level := RiskLow
	for _, l := range labels {
		if r, ok := riskOf[l]; ok && r.level > level {
			level = r.level
		}
	}
	var whys []string
	for _, l := range labels {
		if r, ok := riskOf[l]; ok && r.level == level && !contains(whys, r.why) {
			whys = append(whys, r.why)
		}
	}
	if len(whys) == 0 {
		whys = []string{riskOf[domain.LabelTextOnly].why}
	}
	return level, JoinNames(whys)
}

// TUIInstallRiskLine is the traffic light of an install: every install
// asks new permissions, since the whole skill is new, so that label alone
// raises nothing (L80).
func TUIInstallRiskLine(labels []domain.Label) string {
	var rest []domain.Label
	for _, l := range labels {
		if l != domain.LabelNewPermissions {
			rest = append(rest, l)
		}
	}
	return TUIRiskLine(rest)
}

// TUIRiskLine is the panel's line of the traffic light.
func TUIRiskLine(labels []domain.Label) string {
	r, why := RiskOf(labels)
	return fmt.Sprintf(tr("Riesgo: %s. %s.", "Risk: %s. %s."), r, upperFirst(why))
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && size == 1 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

// The panel that guides: the situation, then the recommended next step.
var (
	// TUIGuideRecommended introduces the recommended action.
	TUIGuideRecommended = "Recomendado: "
	TUIGuideUpdate      = "Hay una versión nueva de su autor."
	TUIGuideManual      = "Instalación manual: skillhub no la gestiona ni la actualiza."
	TUIGuideUnmgd       = "skillhub no la gestiona todavía."
	TUIGuideProbs       = "Tiene un problema que revisar."

	TUIActionSeeUpdate = "[2] Ver la actualización"
	TUIActionSeeHealth = "[4] Verla en Salud"
	TUIKeySeeUpdate    = "2 ver la actualización"
	TUIKeySeeHealth    = "4 verla en Salud"
)

// TUIGuideProvider explains that a skill belongs to a confirmed external
// provider or plugin manager and points to its verified surface or docs.
func TUIGuideProvider(provider string) string {
	switch provider {
	case app.ProviderClaudePlugin:
		return tr("Gestionada por un plugin de Claude Code. skillhub no puede eliminar una skill suelta de un plugin; desde Claude Code (plugins o «enabledPlugins» en settings.json, o con «claude plugin list» y «claude plugin uninstall <plugin>») desactivas o quitas el plugin completo.", "Managed by a Claude Code plugin. skillhub cannot remove a single skill from a plugin; from Claude Code (plugins or «enabledPlugins» in settings.json, or with «claude plugin list» and «claude plugin uninstall <plugin>») you disable or remove the whole plugin.")
	case app.ProviderGentleAI:
		return tr("Gestionada por gentle-ai. skillhub no puede eliminarla y gentle-ai no ofrece una acción verificada para quitar una sola skill; revisa la documentación o la configuración de gentle-ai (componente «skills» en state.json), que gestiona el conjunto.", "Managed by gentle-ai. skillhub cannot remove it, and gentle-ai offers no verified action to remove a single skill; check the gentle-ai documentation or configuration («skills» component in state.json), which manages the whole set.")
	case app.ProviderClaudeSynced:
		return tr("Gestionada por Claude Code (skills sincronizadas de claude.ai). skillhub no puede eliminarla; revísala desde la interfaz o la configuración de Claude Code / claude.ai.", "Managed by Claude Code (skills synced from claude.ai). skillhub cannot remove it; review it from the Claude Code / claude.ai interface or settings.")
	case app.ProviderCursor:
		return tr("Gestionada por Cursor (skills integradas). skillhub no puede eliminarla; revísala en los ajustes o la documentación de Cursor.", "Managed by Cursor (built-in skills). skillhub cannot remove it; review it in the Cursor settings or documentation.")
	case app.ProviderCodex:
		return tr("Gestionada por Codex (skills del sistema o plugins). skillhub no puede eliminarla; para desactivarla o revisar el plugin, usa la configuración de Codex («config.toml» / «[[skills.config]]» o su interfaz de plugins) según su documentación.", "Managed by Codex (system skills or plugins). skillhub cannot remove it; to disable it or review the plugin, use the Codex configuration («config.toml» / «[[skills.config]]» or its plugin interface) according to its documentation.")
	default:
		return tr("Gestionada por otro gestor. skillhub no puede eliminarla; revísala desde la interfaz o la documentación de ese proveedor.", "Managed by another manager. skillhub cannot remove it; review it from the interface or documentation of that provider.")
	}
}

// TUIGuideBrokenLinks is the situation of a skill with n broken links, in
// the agents named.
func TUIGuideBrokenLinks(n int, agents []string) string {
	where := ""
	if len(agents) > 0 {
		where = tr(" en ", " in ") + JoinNames(agents)
	}
	if n == 1 {
		return tr("Tiene un enlace roto", "It has a broken link") + where + "."
	}
	return fmt.Sprintf(tr("Tiene %d enlaces rotos%s.", "It has %d broken links%s."), n, where)
}

// The texts of UX4 (S13, L90): stopping to ignore a skill, from the check
// boxes of Ajustes or with x under the «ignoradas» filter of Skills.
var (
	// TUIIgnoredNone is the Ignoradas row of Ajustes with nothing ignored.
	TUIIgnoredNone = "ninguna"
	// TUIIgnoredEmpty answers enter on that row.
	TUIIgnoredEmpty = "No ignoras ninguna skill. Para ignorar una, selecciónala en Skills y pulsa x."
	// TUIIgnoredQuestion and TUIIgnoredHint head the check boxes.
	TUIIgnoredQuestion = "¿Qué skills sigues ignorando?"
	TUIIgnoredHint     = "Desmarca las que quieras volver a ver en Skills. Solo cambian tus ajustes: ningún archivo de las skills se toca."
	// TUIIgnoredNoSkill follows an entry of the setting that names no skill.
	TUIIgnoredNoSkill = "(ninguna skill tiene ese nombre)"
	// TUIIgnoredNoChange answers enter on boxes that changed nothing.
	TUIIgnoredNoChange = "No desmarcaste ninguna; no se hizo nada."
	// TUIIgnoredKeptComma refuses to rewrite a list whose kept entry has a
	// comma, which «settings set ignore» would split.
	TUIIgnoredKeptComma = "Una de las que sigues ignorando tiene una coma en el nombre; cambia la lista en settings.toml."
)

// TUIUnignored tells, in plain words, what stopping to ignore did: the
// skills that come back to Skills, and the entries that named no skill.
func TUIUnignored(skills, entries []string) string {
	var parts []string
	switch len(skills) {
	case 0:
	case 1:
		parts = append(parts, fmt.Sprintf(tr("Ya no se ignora %s: vuelve a aparecer en Skills.", "%s is no longer ignored: it appears again in Skills."), SafeLine(skills[0])))
	default:
		parts = append(parts, fmt.Sprintf(tr("Ya no se ignoran %s: vuelven a aparecer en Skills.", "%s are no longer ignored: they appear again in Skills."), JoinNames(skills)))
	}
	if len(entries) > 0 {
		parts = append(parts, fmt.Sprintf(tr("Se quitó %s de la lista de ignoradas.", "%s was removed from the ignored list."), JoinNames(entries)))
	}
	return strings.Join(parts, " ")
}

// TUIIgnoredRow tells why a write key does nothing on an ignored skill.
func TUIIgnoredRow(name string) string {
	return name + tr(" está ignorada: pulsa x para dejar de ignorarla.", " is ignored: press x to stop ignoring it.")
}
