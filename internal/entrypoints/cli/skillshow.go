package cli

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func (r *runner) skillsShowCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:               text.SkillShowUse,
		Short:             text.SkillShowShort,
		Long:              text.SkillShowLong,
		Args:              exactArgs(1),
		ValidArgsFunction: r.completeSkills(true, true, false),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			res, err := r.resolveSkillForShow(a, args[0])
			if err != nil {
				return err
			}
			r.warnInsights(cmd.ErrOrStderr(), a)
			hist, err := a.History()
			if err != nil {
				return err
			}
			ops := a.Operations(r.ctx, hist)
			activity := app.SkillActivity(hist, ops, res.skill)

			if asJSON {
				return writeJSON(cmd.OutOrStdout(), buildSkillShowJSON(a, res, activity))
			}
			data := buildSkillShowData(a, res, activity)
			sites, err := a.WebSkills()
			if err != nil {
				return err
			}
			data.WebSite = sites[data.Skill.ID]
			out := text.SkillShow(data)
			_, err = fmt.Fprint(cmd.OutOrStdout(), out)
			return err
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, text.CLIFlagJSON)
	return c
}

type resolvedShowSkill struct {
	skill         domain.Skill
	skillhubState string
	jsonState     string
	sightings     []app.Sighting
	parked        *app.ParkedSkill
}

func (r *runner) resolveSkillForShow(a *app.App, ref string) (resolvedShowSkill, error) {
	id, resolveErr := r.resolve(a, ref)
	if resolveErr == nil {
		inv, err := a.Inventory(r.ctx)
		if err != nil {
			return resolvedShowSkill{}, err
		}
		skills := inv.Skills
		r.warnUnread(nil, inv.Unread)
		if s, ok := findSkillByID(skills, id); ok {
			return r.activeOrHandDisabled(a, s)
		}
	} else {
		var amb *app.AmbiguousError
		if errors.As(resolveErr, &amb) {
			return resolvedShowSkill{}, resolveErr
		}
	}

	if res, ok, err := r.findIgnoredSkill(a, ref, id); err != nil {
		return resolvedShowSkill{}, err
	} else if ok {
		return res, nil
	}

	if res, ok, err := r.findParkedSkill(a, ref); err != nil {
		return resolvedShowSkill{}, err
	} else if ok {
		return res, nil
	}

	if resolveErr != nil {
		return resolvedShowSkill{}, resolveErr
	}
	return resolvedShowSkill{}, fail(text.CLIMsgNotFound, ref)
}

func (r *runner) activeOrHandDisabled(a *app.App, s domain.Skill) (resolvedShowSkill, error) {
	shState := text.TUIStateActive
	jState := "active"
	if s.State == domain.StateDisabled {
		shState = text.TUIStateDisabledHand
		jState = "disabled_by_hand"
	} else if acts, err := a.SkillActions(r.ctx); err == nil {
		if act, ok := acts[s.ID]; ok && act.Off {
			shState = text.TUIStateDisabledHand
			jState = "disabled_by_hand"
		}
	}
	var sgs []app.Sighting
	if allSgs, err := a.Sightings(r.ctx); err == nil {
		sgs = allSgs[s.ID]
	}
	return resolvedShowSkill{
		skill:         s,
		skillhubState: shState,
		jsonState:     jState,
		sightings:     sgs,
	}, nil
}

func (r *runner) findIgnoredSkill(a *app.App, ref, resolvedID string) (resolvedShowSkill, bool, error) {
	ignored, err := a.Ignored(r.ctx)
	if err != nil {
		return resolvedShowSkill{}, false, err
	}
	var matches []domain.Skill
	for _, ig := range ignored {
		if ig.Skill.ID == ref || (resolvedID != "" && ig.Skill.ID == resolvedID) {
			matches = []domain.Skill{ig.Skill}
			break
		}
		if ig.Skill.Name == ref || slices.Contains(ig.Skill.Aliases, ref) {
			matches = append(matches, ig.Skill)
		}
	}
	if len(matches) == 0 {
		return resolvedShowSkill{}, false, nil
	}
	if len(matches) > 1 {
		ids := make([]string, len(matches))
		for i, m := range matches {
			ids[i] = m.ID
		}
		slices.Sort(ids)
		return resolvedShowSkill{}, false, &app.AmbiguousError{Ref: ref, IDs: ids}
	}
	s := matches[0]
	var sgs []app.Sighting
	if allSgs, err := a.Sightings(r.ctx); err == nil {
		sgs = allSgs[s.ID]
	}
	return resolvedShowSkill{
		skill:         s,
		skillhubState: text.TUIStateIgnored,
		jsonState:     "ignored",
		sightings:     sgs,
	}, true, nil
}

func (r *runner) findParkedSkill(a *app.App, ref string) (resolvedShowSkill, bool, error) {
	parked, err := a.Parked()
	if err != nil {
		return resolvedShowSkill{}, false, err
	}
	for i := range parked {
		p := &parked[i]
		if p.Key == ref || domain.LockID(p.Key) == ref {
			s := domain.Skill{
				ID:        domain.LockID(p.Key),
				Name:      p.Key,
				Origin:    domain.Origin{Kind: domain.OriginNone},
				Locations: []domain.Location{{AgentID: domain.StoreAgentID, Path: p.Key}},
			}
			return resolvedShowSkill{
				skill:         s,
				skillhubState: text.TUIStateDisabled,
				jsonState:     "disabled",
				parked:        p,
			}, true, nil
		}
	}
	return resolvedShowSkill{}, false, nil
}

func findSkillByID(skills []domain.Skill, id string) (domain.Skill, bool) {
	for _, s := range skills {
		if s.ID == id {
			return s, true
		}
	}
	return domain.Skill{}, false
}

func buildSkillShowData(a *app.App, res resolvedShowSkill, activity []app.ActivityEntry) text.SkillShowData {
	d := text.SkillShowData{
		Skill:         res.skill,
		SkillhubState: res.skillhubState,
		Sightings:     res.sightings,
		AgentName:     a.AgentName,
		Activity:      activity,
		Now:           a.Now(),
		Insight:       insightOfShown(a, res),
	}
	if res.parked != nil {
		d.Parked = true
		d.Since = res.parked.Since
		d.ReturnTo = res.parked.Harnesses
		return d
	}
	d.AvailableIn = showAvailableIn(a, res.skill, res.sightings)
	return d
}

// insightOfShown is the ficha of the skill shown: from its name alone when it
// is disabled through skillhub, because its folder is not where it was.
func insightOfShown(a *app.App, res resolvedShowSkill) app.SkillInsight {
	if res.parked != nil {
		return app.InsightOfName(res.skill.Name)
	}
	return a.InsightOf(res.skill)
}

func showAvailableIn(a *app.App, s domain.Skill, sgs []app.Sighting) string {
	var ids []string
	if len(sgs) > 0 {
		for _, sg := range sgs {
			if !slices.Contains(ids, sg.Harness) {
				ids = append(ids, sg.Harness)
			}
		}
	} else {
		for _, l := range s.Locations {
			if l.AgentID != domain.StoreAgentID && !slices.Contains(ids, l.AgentID) {
				ids = append(ids, l.AgentID)
			}
		}
	}
	if len(ids) == 0 {
		return text.TUIPanelNowhere
	}
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = text.SafeLine(a.AgentName(id))
	}
	return text.JoinNames(names)
}

type skillShowJSON struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Aliases       []string          `json:"aliases,omitempty"`
	Description   string            `json:"description,omitempty"`
	SkillhubState string            `json:"skillhub_state"`
	State         string            `json:"state,omitempty"`
	Issues        []string          `json:"issues,omitempty"`
	Origin        domain.Origin     `json:"origin"`
	Sightings     []skillSightJSON  `json:"sightings"`
	Locations     []domain.Location `json:"locations"`
	Activity      []skillActJSON    `json:"activity"`
	DisabledSince *time.Time        `json:"disabled_since,omitempty"`
	ReturnTo      []string          `json:"return_to,omitempty"`
	// Themes, Technologies, Summary and SummarySource come from the rules
	// (docs/design-v3.md 5.6). They are optional and come last: no field above
	// changes.
	Themes        []string `json:"themes,omitempty"`
	Technologies  []string `json:"technologies,omitempty"`
	Summary       string   `json:"summary,omitempty"`
	SummarySource string   `json:"summary_source,omitempty"`
	// ThemesSource ("user") and ThemesStale appear only for themes the user
	// corrected (docs/design-v3.md 5.5, 5.7).
	ThemesSource string `json:"themes_source,omitempty"`
	ThemesStale  bool   `json:"themes_stale,omitempty"`
	// SummaryStale appears only for an AI summary written for content the
	// skill no longer has (docs/design-v3.md 5.7).
	SummaryStale bool `json:"summary_stale,omitempty"`
}

type skillSightJSON struct {
	Harness     string `json:"harness"`
	HarnessName string `json:"harness_name"`
	Kind        string `json:"kind"`
	Entry       string `json:"entry"`
}

type skillActJSON struct {
	At        time.Time `json:"at"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	V2        bool      `json:"v2"`
	Operation string    `json:"operation,omitempty"`
	Undo      bool      `json:"undo,omitempty"`
}

func buildSkillShowJSON(a *app.App, res resolvedShowSkill, activity []app.ActivityEntry) skillShowJSON {
	s := res.skill
	out := skillShowJSON{
		ID:            s.ID,
		Name:          s.Name,
		Aliases:       s.Aliases,
		Description:   s.Description,
		SkillhubState: res.jsonState,
		State:         string(s.State),
		Origin:        s.Origin,
		Sightings:     make([]skillSightJSON, 0, len(res.sightings)),
		Locations:     make([]domain.Location, 0, len(s.Locations)),
		Activity:      make([]skillActJSON, 0, len(activity)),
	}
	if len(s.Issues) > 0 {
		out.Issues = make([]string, len(s.Issues))
		for i, iss := range s.Issues {
			out.Issues[i] = string(iss)
		}
	}
	for _, sg := range res.sightings {
		out.Sightings = append(out.Sightings, skillSightJSON{
			Harness:     sg.Harness,
			HarnessName: a.AgentName(sg.Harness),
			Kind:        sg.Kind,
			Entry:       sg.Entry,
		})
	}
	if res.parked != nil {
		since := res.parked.Since
		out.DisabledSince = &since
		out.ReturnTo = res.parked.Harnesses
	} else {
		out.Locations = append(out.Locations, s.Locations...)
	}
	in := insightOfShown(a, res)
	out.Themes, out.Technologies, out.Summary, out.SummarySource = in.Themes, in.Technologies, in.Summary, in.SummarySource
	out.SummaryStale = in.SummaryStale
	if in.Source == app.InsightSourceUser {
		out.ThemesSource, out.ThemesStale = in.Source, in.Stale
	}
	for _, e := range activity {
		out.Activity = append(out.Activity, skillActJSON{
			At:        e.At,
			Action:    string(e.Action),
			Target:    e.Target,
			V2:        e.V2,
			Operation: e.Operation.Action,
			Undo:      e.Operation.Undo,
		})
	}
	return out
}
