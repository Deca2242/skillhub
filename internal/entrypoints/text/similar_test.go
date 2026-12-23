package text_test

import (
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

func TestSimilarReportLines(t *testing.T) {
	pair := text.SimilarView{
		A: "a\x1b[31m" + strings.Repeat("界", 60), B: "b\u202e\nb",
		Shared: []string{"helm", "charts", strings.Repeat("k", 100)}, Agents: []string{"Claude Code", "Codex"},
	}
	es := checkWeightLines(t, text.SimilarReportLines([]text.SimilarView{pair}))
	for _, want := range []string{"Skills parecidas (1)", "Motivo: ambas hablan de helm, charts", "Las ven: Claude Code, Codex.", "no se propone quitar ninguna"} {
		if !strings.Contains(es, want) {
			t.Errorf("missing %q:\n%s", want, es)
		}
	}
	if got := text.SimilarReportLines(nil); len(got) != 1 || got[0] != "No se encontraron skills parecidas." {
		t.Errorf("none: %q", got)
	}
	english(t)
	if got := text.SimilarReportLines(nil); got[0] != "No similar skills found." {
		t.Errorf("english none: %q", got)
	}
}
