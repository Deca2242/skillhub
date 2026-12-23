package text

import (
	"fmt"
	"strings"
	"time"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// Help of the skills show command, in neutral Spanish (S11).
var (
	SkillShowUse   = "show <skill> [--json]"
	SkillShowShort = "Muestra el detalle de una skill: para qué sirve, tema, estado, agentes, origen y actividad"
	SkillShowLong  = "Muestra para qué sirve una skill y su tema, su estado en skillhub (activa, desactivada o ignorada), qué agentes la ven y por qué, su origen y su actividad reciente en skillhub. Solo lee: no cambia nada.\n\n<skill> es el nombre de la skill, un alias o su id. Con --json devuelve un objeto con los datos sin escapar, que incluye los campos themes, technologies, summary y summary_source; si corregiste los temas, también themes_source y themes_stale."
)

// SkillShowData carries all fields rendered by SkillShow.
type SkillShowData struct {
	Skill         domain.Skill
	SkillhubState string
	AvailableIn   string
	Sightings     []app.Sighting
	AgentName     func(string) string
	Activity      []app.ActivityEntry
	Now           time.Time
	// Parked is set for a skill disabled via skillhub (stored in v2 Parked).
	Parked   bool
	Since    time.Time
	ReturnTo []string
	// Insight is the ficha of the skill: its themes, technologies and purpose
	// line. A zero value (no themes) leaves its lines out.
	Insight app.SkillInsight
	// WebSite is the host of a skill installed from a website, or "".
	WebSite string
}

// SkillShow formats the full detail of a skill in neutral Spanish, escaping
// all third-party values with SafeLine (A28).
func SkillShow(d SkillShowData) string {
	var b strings.Builder
	s := d.Skill
	fmt.Fprintf(&b, tr("Skill: %s\n", "Skill: %s\n"), SafeLine(s.Name))
	fmt.Fprintf(&b, "ID: %s\n", SafeLine(s.ID))
	if len(s.Aliases) > 0 {
		aliases := make([]string, len(s.Aliases))
		for i, a := range s.Aliases {
			aliases[i] = SafeLine(a)
		}
		fmt.Fprintf(&b, tr("Alias: %s\n", "Aliases: %s\n"), strings.Join(aliases, ", "))
	}
	if in := d.Insight; len(in.Themes) > 0 {
		if in.Summary != "" {
			fmt.Fprintf(&b, "%s\n", TUIPanelPurpose(SummaryShown(in.Summary, in.SummaryStale)))
		}
		var techs string
		if len(in.Technologies) > 0 {
			techs = TUIPanelTechnologies(in.Technologies)
		}
		fmt.Fprintf(&b, "%s\n", TUIPanelFicha(TUIPanelThemes(in.Themes), techs, TUIPanelClassification(in.Source, in.Stale)))
	}
	if s.Description != "" {
		fmt.Fprintf(&b, tr("Descripción: %s\n", "Description: %s\n"), SafeLine(s.Description))
	}
	fmt.Fprintf(&b, "%s\n", TUIPanelSkillhubState(d.SkillhubState))
	if d.Parked {
		if !d.Since.IsZero() {
			fmt.Fprintf(&b, "%s\n", TUIPanelDisabledSince(d.Since.Local().Format("2006-01-02 15:04")))
		}
		if len(d.ReturnTo) > 0 {
			names := make([]string, len(d.ReturnTo))
			for i, id := range d.ReturnTo {
				names[i] = SafeLine(agentDisplayName(d.AgentName, id))
			}
			fmt.Fprintf(&b, "%s\n", TUIPanelReturnsTo(JoinNames(names)))
		}
		fmt.Fprintf(&b, "%s\n", TUIPanelAvailable(TUIPanelNowhere))
		fmt.Fprintf(&b, "%s\n", TUIPanelOrigin(TUIPanelDisabledBy))
		writeSkillActivity(&b, d.Activity, d.Now)
		return b.String()
	}

	avail := d.AvailableIn
	if avail == "" {
		avail = TUIPanelNowhere
	}
	fmt.Fprintf(&b, "%s\n", TUIPanelAvailable(avail))
	if len(d.Sightings) > 0 {
		fmt.Fprintf(&b, "%s\n", TUISkillDetailWhyHeader)
		for _, sg := range d.Sightings {
			name := SafeLine(agentDisplayName(d.AgentName, sg.Harness))
			fmt.Fprintf(&b, "  - %s: %s (%s)\n", name, TUISightingReason(sg.Kind), SafeLine(sg.Entry))
		}
	}
	writeSkillActivity(&b, d.Activity, d.Now)
	writeSkillOrigin(&b, s.Origin, d.WebSite)
	fmt.Fprintf(&b, tr("Estado: %s\n", "State: %s\n"), State(s.State))
	fmt.Fprintf(&b, tr("Problemas: %s\n", "Problems: %s\n"), formatShowIssues(s.Issues, d.WebSite != ""))
	fmt.Fprintf(&b, tr("Ubicaciones (%d):\n", "Locations (%d):\n"), len(s.Locations))
	for _, loc := range s.Locations {
		fmt.Fprintf(&b, tr("  - [%s] %s (%s, sha %s)\n", "  - [%s] %s (%s, sha %s)\n"),
			SafeLine(loc.AgentID), LocationKind(loc.Kind), SafeLine(loc.Path), showShortSHA(loc.ContentTreeSHA))
	}
	return b.String()
}

func agentDisplayName(fn func(string) string, id string) string {
	if fn != nil {
		return fn(id)
	}
	return id
}

func writeSkillActivity(b *strings.Builder, activity []app.ActivityEntry, now time.Time) {
	if len(activity) == 0 {
		fmt.Fprintf(b, "%s\n", TUIActivityNone)
		return
	}
	fmt.Fprintf(b, "%s\n", TUIActivityHeader)
	for _, e := range activity {
		fmt.Fprintf(b, "%s\n", TUIActivityLine(e, now))
	}
}

func writeSkillOrigin(b *strings.Builder, o domain.Origin, site string) {
	fmt.Fprintf(b, tr("Origen: %s\n", "Source: %s\n"), OriginKind(o.Kind))
	switch {
	case o.Lock != nil && site != "":
		b.WriteString(WebDetailSite(site))
	case o.Lock != nil:
		fmt.Fprintf(b, tr("  Repositorio: %s\n", "  Repository: %s\n"), SafeLine(o.Lock.Source))
		fmt.Fprintf(b, tr("  Ruta en repo: %s\n", "  Path in repo: %s\n"), SafeLine(o.Lock.SkillPath))
		fmt.Fprintf(b, tr("  Hash del lock: %s\n", "  Lock hash: %s\n"), showShortSHA(o.Lock.FolderHash))
		if o.Lock.Ref != "" {
			fmt.Fprintf(b, tr("  Ref: %s\n", "  Ref: %s\n"), SafeLine(o.Lock.Ref))
		}
	}
	if o.GitClone != nil {
		fmt.Fprintf(b, tr("  Remoto: %s\n", "  Remote: %s\n"), SafeLine(o.GitClone.Remote))
		fmt.Fprintf(b, tr("  Rama: %s\n", "  Branch: %s\n"), showOrNone(SafeLine(o.GitClone.Branch)))
		fmt.Fprintf(b, tr("  Seguimiento: %s\n", "  Tracking: %s\n"), showOrNone(SafeLine(o.GitClone.Upstream)))
		fmt.Fprintf(b, tr("  HEAD: %s\n", "  HEAD: %s\n"), showShortSHA(o.GitClone.Head))
	}
}

func formatShowIssues(issues []domain.Issue, web bool) string {
	if len(issues) == 0 {
		return tr("ninguno", "none")
	}
	names := make([]string, len(issues))
	for i, iss := range issues {
		names[i] = Issue(iss)
		if web && iss == domain.IssueRemovedUpstream {
			names[i] = WebRemovedUpstream()
		}
	}
	return strings.Join(names, ", ")
}

func showShortSHA(sha string) string {
	if sha == "" {
		return "—"
	}
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func showOrNone(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
