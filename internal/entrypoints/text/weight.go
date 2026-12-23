package text

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
)

// The context weight of the skills (docs/design-v4.md section 4). Every number
// is an estimate and says so, an unknown weight is never written as zero, and
// every line is escaped and at most 80 visible columns wide. The CLI and the
// TUI share these lines.

// Help of skills weight and of skills list --sort weight.
var (
	SkillWeightUse   = "weight [--agent <id>] [--json]"
	SkillWeightShort = "Estima cuánto contexto cargan tus skills en cada agente"
	SkillWeightLong  = "Estima, por agente, lo que se carga siempre de tus skills globales (por lo general, nombre y descripción). El SKILL.md completo se carga solo al activar una skill. Solo lee: no cambia nada.\n\nSon estimaciones: tokens ≈ caracteres / 4. No se suman agentes entre sí ni los SKILL.md completos, y las skills de proveedores no se miden. Las del proyecto actual salen en un subtotal aparte. Con --agent <id> muestra un solo agente. Con --json devuelve los mismos datos; un peso desconocido es null."

	// SkillsListSortLong is added to the help of skills list.
	SkillsListSortLong = "Con --sort weight las ordena por el peso estimado en contexto, de mayor a menor, según la regla general (nombre y descripción siempre; el SKILL.md completo al activarla), y muestra esos dos números en lugar del estado y del propósito."

	FlagSort        = "ordena las skills; el único valor es `weight` (peso estimado)"
	FlagWeightAgent = "muestra solo el agente `id`"

	// WeightPending refuses to estimate while an operation is unfinished.
	WeightPending = "hay una operación sin terminar; ejecuta «skillhub recover» antes de estimar"
)

// UnknownSort refuses a value --sort does not take.
func UnknownSort(v string) string {
	return fmt.Sprintf(tr("valor desconocido para --sort: «%s»; el único valor es weight",
		"unknown value for --sort: “%s”; the only value is weight"), SafeLine(v))
}

// UnknownWeightAgent refuses an agent that was not detected.
func UnknownWeightAgent(id string, detected []string) string {
	if len(detected) == 0 {
		return fmt.Sprintf(tr("el agente «%s» no está detectado; no se detectó ningún agente",
			"the agent “%s” is not detected; no agent was detected"), SafeLine(id))
	}
	safe := make([]string, len(detected))
	for i, d := range detected {
		safe[i] = SafeLine(d)
	}
	return fmt.Sprintf(tr("el agente «%s» no está detectado; los detectados son: %s",
		"the agent “%s” is not detected; the detected ones are: %s"), SafeLine(id), strings.Join(safe, ", "))
}

// thousands writes n with the separator of the language.
func thousands(n int) string {
	s := strconv.Itoa(n)
	sep := tr(".", ",")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + sep + s[i:]
	}
	return s
}

// WeightTokens writes an estimate, or that it is unknown.
func WeightTokens(n int, known bool) string {
	if !known {
		return tr("desconocido", "unknown")
	}
	return "≈ " + thousands(n)
}

// WeightListTitle heads the skills ordered by weight.
func WeightListTitle(n int) string {
	return fmt.Sprintf(tr("Skills (%d) · por peso (estimado)", "Skills (%d) · by weight (estimated)"), n)
}

// WeightListNote says what the numbers of the ordered list are.
func WeightListNote() []string {
	return weightWrap("", tr("Estimación: tokens ≈ caracteres / 4, con la regla general. Cada agente carga distinto: mira «skillhub skills weight».",
		"Estimate: tokens ≈ characters / 4, by the general rule. Each agent loads differently: see “skillhub skills weight”."))
}

// The widest a row of the ordered list leaves to the name.
const weightNameMax = 30

// WeightNameWidth is the width of the name column for those names.
func WeightNameWidth(names []string) int {
	width := 0
	for _, n := range names {
		width = max(width, ansi.StringWidth(SafeLine(n)))
	}
	return min(width, weightNameMax)
}

// WeightRow is the line of one skill in the list ordered by weight: its name,
// padded or cut to nameWidth, and its two estimates.
func WeightRow(indent, name string, nameWidth int, w app.SkillWeight) string {
	name = ansi.Truncate(SafeLine(name), nameWidth, "…")
	name += strings.Repeat(" ", max(0, nameWidth-ansi.StringWidth(name)))
	always := WeightTokens(w.AlwaysTokens, w.AlwaysKnown)
	always += strings.Repeat(" ", max(0, 11-ansi.StringWidth(always)))
	return fmt.Sprintf(tr("%s%s  siempre %s  completa %s", "%s%s  always %s  full %s"),
		indent, name, always, WeightTokens(w.FullTokens, w.FullKnown))
}

// AlwaysKnownFor reports whether the always-loaded total of an agent is known:
// not when none of the skills it sees could be measured, nor when it is only
// unknown whether it sees some.
func AlwaysKnownFor(a app.AgentWeight) bool {
	if a.Skills == 0 {
		return a.Indeterminate == 0
	}
	return a.Unmeasured < a.Skills
}

// ProjectKnownFor reports whether the project subtotal of an agent is known.
func ProjectKnownFor(a app.AgentWeight) bool {
	return a.ProjectSkills == 0 || a.ProjectUnmeasured < a.ProjectSkills
}

// AgentWeightLines is the block of one agent, named name.
func AgentWeightLines(name string, a app.AgentWeight) []string {
	lines := weightWrap("", SafeLine(name))
	add := func(s string) { lines = append(lines, weightWrap("  ", s)...) }
	add(fmt.Sprintf(tr("Siempre cargado: %s (estimado) · skills: %d", "Always loaded: %s (estimated) · skills: %d"),
		WeightTokens(a.AlwaysTokens, AlwaysKnownFor(a)), a.Skills))
	if a.IgnoredSkills > 0 {
		add(fmt.Sprintf(tr("Incluye skills ignoradas: %d.", "Includes ignored skills: %d."), a.IgnoredSkills))
	}
	if !a.ConfirmedRule {
		add(tr("Regla sin confirmar: se usa la regla general.", "Unconfirmed rule: the general rule is used."))
	}
	if a.Approximate {
		add(tr("Total aproximado: ve skills distintas con el mismo nombre.", "The total is approximate: it sees different skills with the same name."))
	}
	if a.Unmeasured > 0 {
		add(fmt.Sprintf(tr("Sin medir (no están en el total): %d.", "Not measured (not in the total): %d."), a.Unmeasured))
	}
	if a.Indeterminate > 0 {
		add(fmt.Sprintf(tr("Sin saber si las ve (no están en el total): %d.", "Unknown whether it sees them (not in the total): %d."), a.Indeterminate))
	}
	if a.ProjectSkills > 0 {
		add(fmt.Sprintf(tr("De proyecto, aparte: %s (estimado) · skills: %d", "Project, apart: %s (estimated) · skills: %d"),
			WeightTokens(a.ProjectTokens, ProjectKnownFor(a)), a.ProjectSkills))
		if a.ProjectUnmeasured > 0 {
			add(fmt.Sprintf(tr("De proyecto sin medir (no están en el subtotal): %d.", "Project not measured (not in the subtotal): %d."), a.ProjectUnmeasured))
		}
	}
	return lines
}

// WeightReportLines is the whole report of skills weight. name gives the
// display name of an agent.
func WeightReportLines(agents []app.AgentWeight, name func(string) string) []string {
	lines := weightWrap("", tr("Peso en contexto (estimado: tokens ≈ caracteres / 4)",
		"Context weight (estimated: tokens ≈ characters / 4)"))
	if len(agents) == 0 {
		return append(lines, weightWrap("", tr("No se detectó ningún agente: no hay total que estimar.",
			"No agent was detected: there is no total to estimate."))...)
	}
	for _, a := range agents {
		lines = append(lines, "")
		lines = append(lines, AgentWeightLines(agentDisplayName(name, a.Agent), a)...)
	}
	lines = append(lines, "")
	lines = append(lines, weightWrap("", tr("Es lo que se carga siempre; el SKILL.md completo, solo al activar la skill.",
		"This is what is always loaded; the full SKILL.md only when the skill is used."))...)
	return append(lines, weightWrap("", tr("Las skills de proveedores no se miden y no se suman agentes entre sí.",
		"Skills of providers are not measured, and agents are not added together."))...)
}

// weightWrap breaks s, already escaped, into lines of at most 80 columns,
// each starting with indent. A word wider than a line is cut.
func weightWrap(indent, s string) []string {
	room := 80 - ansi.StringWidth(indent)
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		word = ansi.Truncate(word, room, "…")
		switch {
		case line == "":
			line = word
		case ansi.StringWidth(line)+1+ansi.StringWidth(word) <= room:
			line += " " + word
		default:
			lines = append(lines, indent+line)
			line = word
		}
	}
	if line != "" {
		lines = append(lines, indent+line)
	}
	return lines
}
