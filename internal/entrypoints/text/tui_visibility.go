package text

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Management state labels shown in the Skills panel under "En skillhub:".
var (
	TUIStateActive       = "activa"
	TUIStateDisabled     = "desactivada"
	TUIStateDisabledHand = "desactivada (a mano en OFF/)"
	TUIStateIgnored      = "ignorada"
)

// TUISkillsExclusions names in plain language what the inventory leaves out (S1).
var TUISkillsExclusions = "Fuera: skills de proveedor, plugins de Claude Code, gentle-ai y de proyecto."

// TUIPanelSkillhubState formats the management state of a skill in skillhub.
func TUIPanelSkillhubState(state string) string {
	return tr("En skillhub: ", "In skillhub: ") + state
}

// SkillVisibilityCounts are the visibility counts of the Skills summary line.
type SkillVisibilityCounts struct {
	Visible         int
	Hidden          int
	ActiveHidden    int
	DisabledVisible int
}

// TUISkillsVisibilitySummary formats the visibility summary line of the Skills tab,
// separate from the management state summary, keeping within 80 columns.
func TUISkillsVisibilitySummary(c SkillVisibilityCounts) string {
	base := fmt.Sprintf(tr("Visibles: %d · sin agente: %d", "Visible: %d · no agent: %d"), c.Visible, c.Hidden)
	var notes []string
	if c.DisabledVisible > 0 {
		if c.DisabledVisible == 1 {
			notes = append(notes, tr("1 desactivada visible", "1 disabled visible"))
		} else {
			notes = append(notes, fmt.Sprintf(tr("%d desactivadas visibles", "%d disabled visible"), c.DisabledVisible))
		}
	}
	if c.ActiveHidden > 0 {
		if c.ActiveHidden == 1 {
			notes = append(notes, tr("1 activa sin agente", "1 enabled with no agent"))
		} else {
			notes = append(notes, fmt.Sprintf(tr("%d activas sin agente", "%d enabled with no agent"), c.ActiveHidden))
		}
	}
	if len(notes) > 0 {
		full := base + " (" + strings.Join(notes, ", ") + ")"
		if utf8.RuneCountInString(full) <= 80 {
			return full
		}
	}
	return base
}

// TUISkillDetailWhyHeader heads the per-agent visibility explanation in the full skill view.
var TUISkillDetailWhyHeader = "Por qué la ven los agentes:"

// TUISightingReason explains in plain Spanish why an agent can see a skill.
func TUISightingReason(kind string) string {
	switch kind {
	case "direct":
		return tr("directamente, sin enlace", "directly, without a link")
	case "link":
		return tr("por un enlace", "through a link")
	case "copy":
		return tr("por una copia propia", "through its own copy")
	case "indeterminate":
		return tr("indeterminado (carpeta o enlaces sin verificar)", "undetermined (folder or links not verified)")
	default:
		return kind
	}
}

// TUIPanelWhyVisible formats one grouped reason line under "Disponible en:" in the Skills panel.
func TUIPanelWhyVisible(agents, reason string) string {
	return "  " + agents + ": " + reason
}
