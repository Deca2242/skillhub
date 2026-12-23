package text

import (
	"fmt"
	"strings"

	"github.com/Deca2242/skillhub/internal/app"
)

// TUI texts for estimated context weight (S2) and overlapping skills (S3).
// Shared wording is reused directly from weight.go and similar.go so the CLI
// and the TUI stay identical.
var (
	// TUIKeySortByWeight announces the key that sorts Skills by weight.
	TUIKeySortByWeight = "y peso"
	// TUIKeySortPrevious announces the key that restores the previous order.
	TUIKeySortPrevious = "y orden anterior"

	// TUIWeightUnavailable is shown when an agent's weight estimate has not
	// been computed or is missing from the snapshot; never zero.
	TUIWeightUnavailable = "Siempre cargado: desconocido (datos pendientes o incompletos)."

	// TUIWeightAgentNote explains what the per-agent weight view shows without
	// summing agents together or summing full SKILL.md files.
	TUIWeightAgentNote = "Estimación por agente (tokens ≈ caracteres / 4). No se suman agentes ni SKILL.md completos; proveedores no se miden."

	// TUISimilarIncomplete replaces SimilarNone when the last read was incomplete
	// so missing data is never reported as zero overlapping skills.
	TUISimilarIncomplete = "No se pudieron leer todos los datos: no se puede descartar que haya skills parecidas."

	// TUISimilarFilterLabel names the similar-skills filter in the Skills title.
	TUISimilarFilterLabel = "parecidas"
)

// TUISkillsListTitleSimilar heads the Skills list when filtered to overlapping
// skills.
func TUISkillsListTitleSimilar(agent string, n int) string {
	title := tr("Skills", "Skills")
	if agent != "" {
		title = tr("Qué ve "+agent, "What "+agent+" sees")
	}
	return fmt.Sprintf("%s · %s (%d)", title, TUISimilarFilterLabel, n)
}

// TUIWeightListTitleFiltered appends the weight-sort marker from
// WeightListTitle to an already-filtered Skills list title.
func TUIWeightListTitleFiltered(base string) string {
	_, suffix, ok := strings.Cut(WeightListTitle(0), " · ")
	if !ok {
		return base
	}
	return base + " · " + suffix
}

// TUIAgentFilterWeightSuffix appends an agent's always-loaded estimate (or
// unknown) to its row in the agent selector, reusing WeightTokens.
func TUIAgentFilterWeightSuffix(a app.AgentWeight, ok bool) string {
	if !ok {
		return fmt.Sprintf(tr(" · siempre %s", " · always %s"), WeightTokens(0, false))
	}
	return fmt.Sprintf(tr(" · siempre %s", " · always %s"), WeightTokens(a.AlwaysTokens, AlwaysKnownFor(a)))
}

// TUIPanelSimilarLine formats one similar skill line for the Skills panel,
// reusing SimilarPairLines for the reason text. It is informational only and
// never proposes removing any skill.
func TUIPanelSimilarLine(other string, shared []string) string {
	pairLines := SimilarPairLines(SimilarView{B: other, Shared: shared})
	var reasonParts []string
	seenByPrefix := tr("Las ven:", "Seen by:")
	for _, l := range pairLines[1:] {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, seenByPrefix) {
			break
		}
		if t != "" {
			reasonParts = append(reasonParts, t)
		}
	}
	return fmt.Sprintf(tr("Se parece a: %s. %s", "Similar to: %s. %s"), SafeLine(other), strings.Join(reasonParts, " "))
}
