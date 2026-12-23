package cli

import (
	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// skillsSimilarCmd is skills similar: the pairs of skills with an alike
// purpose (docs/design-v4.md section 5). It only reads and proposes nothing.
func (r *runner) skillsSimilarCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use: text.SimilarUse, Short: text.SimilarShort, Long: text.SimilarLong,
		Args: exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, snap, err := r.dashboard(cmd)
			if err != nil {
				return err
			}
			names := make(map[string]string, len(snap.Skills))
			for _, s := range snap.Skills {
				names[s.ID] = s.Name
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), similarReport(a, snap, names))
			}
			views := make([]text.SimilarView, 0, len(snap.Similar))
			for _, p := range snap.Similar {
				agents := make([]string, len(p.Agents))
				for i, id := range p.Agents {
					agents[i] = a.AgentName(id)
				}
				views = append(views, text.SimilarView{A: names[p.A], B: names[p.B], Shared: p.Shared, Agents: agents})
			}
			return writeLines(cmd.OutOrStdout(), text.SimilarReportLines(views))
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, text.CLIFlagJSON)
	return c
}

type similarReportJSON struct {
	Incomplete bool              `json:"incomplete"`
	Pairs      []similarPairJSON `json:"pairs"`
}

type similarPairJSON struct {
	A      similarSkillJSON   `json:"a"`
	B      similarSkillJSON   `json:"b"`
	Score  float64            `json:"score"`
	Shared []string           `json:"shared"`
	Agents []similarAgentJSON `json:"agents"`
}

type similarSkillJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type similarAgentJSON struct {
	Agent     string `json:"agent"`
	AgentName string `json:"agent_name"`
}

func similarReport(a *app.App, snap app.DashboardSnapshot, names map[string]string) similarReportJSON {
	out := similarReportJSON{Incomplete: len(snap.Unread) > 0, Pairs: make([]similarPairJSON, 0, len(snap.Similar))}
	for _, p := range snap.Similar {
		j := similarPairJSON{
			A: similarSkillJSON{p.A, names[p.A]}, B: similarSkillJSON{p.B, names[p.B]}, Score: p.Score,
			Shared: append([]string{}, p.Shared...), Agents: make([]similarAgentJSON, 0, len(p.Agents)),
		}
		for _, id := range p.Agents {
			j.Agents = append(j.Agents, similarAgentJSON{Agent: id, AgentName: a.AgentName(id)})
		}
		out.Pairs = append(out.Pairs, j)
	}
	return out
}
