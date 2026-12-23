package text

import (
	"fmt"
	"strings"
)

// Skills that overlap (docs/design-v4.md section 5). It is informational: no
// line proposes removing anything. Every line is escaped and at most 80
// visible columns wide.
var (
	SimilarUse   = "similar [--json]"
	SimilarShort = "Muestra las skills cuyo propósito declarado se parece"
	SimilarLong  = "Muestra pares de skills globales cuyo nombre y descripción hablan de lo mismo y que algún agente ve a la vez, con el motivo. Es informativo: no propone quitar ninguna y no cambia nada.\n\nSale de reglas sobre las palabras: se prefiere callar de más, así que puede haber pares que no detecte, sobre todo si están en idiomas distintos. Con --json devuelve los mismos datos."

	// SimilarNone is all there is to say without pairs.
	SimilarNone = "No se encontraron skills parecidas."
)

// SimilarView is one pair ready to show: the names of the two skills, the
// words they share and the display names of the agents that see both.
type SimilarView struct {
	A, B   string
	Shared []string
	Agents []string
}

// SimilarPairLines is the block of one pair.
func SimilarPairLines(p SimilarView) []string {
	lines := weightWrap("  ", SafeLine(p.A)+" ↔ "+SafeLine(p.B))
	lines = append(lines, weightWrap("    ", fmt.Sprintf(tr("Motivo: ambas hablan de %s.", "Reason: both are about %s."), safeJoin(p.Shared)))...)
	return append(lines, weightWrap("    ", fmt.Sprintf(tr("Las ven: %s.", "Seen by: %s."), safeJoin(p.Agents)))...)
}

// SimilarReportLines is the whole report of skills similar.
func SimilarReportLines(pairs []SimilarView) []string {
	if len(pairs) == 0 {
		return []string{SimilarNone}
	}
	lines := []string{fmt.Sprintf(tr("Skills parecidas (%d)", "Similar skills (%d)"), len(pairs))}
	for _, p := range pairs {
		lines = append(lines, SimilarPairLines(p)...)
	}
	return append(lines, weightWrap("", tr("Es informativo: no se propone quitar ninguna.",
		"This is information only: nothing is proposed for removal."))...)
}

func safeJoin(values []string) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = SafeLine(v)
	}
	return strings.Join(out, ", ")
}
