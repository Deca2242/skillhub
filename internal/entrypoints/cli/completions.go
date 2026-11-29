package cli

import (
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

type completionItem struct {
	value string
	desc  string
}

func formatCompletions(items []completionItem, toComplete string, exclude []string) []string {
	seen := make(map[string]struct{}, len(items)+len(exclude))
	for _, ex := range exclude {
		seen[ex] = struct{}{}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item.value == "" {
			continue
		}
		if _, skip := seen[item.value]; skip {
			continue
		}
		if toComplete != "" && !strings.HasPrefix(item.value, toComplete) {
			continue
		}
		seen[item.value] = struct{}{}
		if item.desc != "" {
			out = append(out, item.value+"\t"+item.desc)
		} else {
			out = append(out, item.value)
		}
	}
	return out
}

func (r *runner) completeHarnesses(sliceFlag bool) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		prefix := ""
		cur := toComplete
		var used []string
		if sliceFlag {
			if idx := strings.LastIndex(toComplete, ","); idx >= 0 {
				prefix = toComplete[:idx+1]
				cur = toComplete[idx+1:]
				for _, part := range strings.Split(toComplete[:idx], ",") {
					if p := strings.TrimSpace(part); p != "" {
						used = append(used, p)
					}
				}
			}
		}

		items := r.harnessItems()
		formatted := formatCompletions(items, cur, used)
		if prefix != "" {
			for i := range formatted {
				formatted[i] = prefix + formatted[i]
			}
		}
		return formatted, cobra.ShellCompDirectiveNoFileComp
	}
}

func (r *runner) harnessItems() []completionItem {
	if a, err := r.facade(io.Discard, false); err == nil {
		if presence, err := a.DetectedAgents(r.ctx); err == nil {
			items := make([]completionItem, 0, len(presence.Detected)+len(presence.Undetected))
			for _, id := range presence.Detected {
				items = append(items, completionItem{value: id, desc: text.SafeLine(a.AgentName(id))})
			}
			for _, id := range presence.Undetected {
				items = append(items, completionItem{value: id, desc: text.SafeLine(a.AgentName(id))})
			}
			if len(items) > 0 {
				return items
			}
		}
	}

	agents, err := data.Agents()
	if err != nil {
		return nil
	}
	names, _ := data.AgentNames()
	items := make([]completionItem, 0, len(agents))
	for _, ag := range agents {
		items = append(items, completionItem{value: ag.ID, desc: names[ag.ID]})
	}
	return items
}

func (r *runner) completeSettingArgs(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	switch len(args) {
	case 0:
		items := []completionItem{
			{value: app.KeyCheckInterval, desc: "intervalo de revisión automática (mínimo 15m)"},
			{value: app.KeyNotifications, desc: "notificaciones de escritorio (true o false)"},
			{value: app.KeyIgnore, desc: "skills ignoradas separadas por comas"},
		}
		return formatCompletions(items, toComplete, nil), cobra.ShellCompDirectiveNoFileComp
	case 1:
		switch args[0] {
		case app.KeyNotifications:
			items := []completionItem{
				{value: "true", desc: "activar notificaciones"},
				{value: "false", desc: "desactivar notificaciones"},
			}
			return formatCompletions(items, toComplete, nil), cobra.ShellCompDirectiveNoFileComp
		case app.KeyCheckInterval:
			items := []completionItem{
				{value: "15m"}, {value: "30m"}, {value: "1h"}, {value: "6h"}, {value: "12h"}, {value: "24h"},
			}
			return formatCompletions(items, toComplete, nil), cobra.ShellCompDirectiveNoFileComp
		case app.KeyIgnore:
			return r.completeSkills(false, false, false)(nil, nil, toComplete)
		}
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}

var knownRepairKinds = []string{
	"delete_link",
	"repoint_link",
	"enable_and_link",
	"adopt_off",
	"adopt",
	"park_entry",
	"reinstall",
}

func (r *runner) completeRepairs(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	kinds := knownRepairKinds
	if len(args) > 0 {
		if a, err := r.facade(io.Discard, false); err == nil {
			if offer, err := a.Repairs(r.ctx, args[0]); err == nil && len(offer.Repairs) > 0 {
				kinds = offer.Repairs
			}
		}
	}
	items := make([]completionItem, 0, len(kinds))
	for _, k := range kinds {
		items = append(items, completionItem{value: k, desc: text.RepairKind(k)})
	}
	return formatCompletions(items, toComplete, nil), cobra.ShellCompDirectiveNoFileComp
}

func (r *runner) completeFindings(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	a, err := r.facade(io.Discard, false)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	findings, err := a.Doctor(r.ctx)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	items := make([]completionItem, 0, len(findings))
	for _, f := range findings {
		items = append(items, completionItem{value: f.ID, desc: text.FindingKind(f.Kind)})
	}
	return formatCompletions(items, toComplete, nil), cobra.ShellCompDirectiveNoFileComp
}

func (r *runner) completeSkills(includeIgnored, includeParked bool, multi bool) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if !multi && len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		a, err := r.facade(io.Discard, false)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var items []completionItem
		if skills, err := a.Skills(r.ctx); err == nil {
			items = append(items, skillRefItems(skills)...)
		}
		if includeIgnored {
			if ignored, err := a.Ignored(r.ctx); err == nil {
				igSkills := make([]domain.Skill, 0, len(ignored))
				for _, ig := range ignored {
					igSkills = append(igSkills, ig.Skill)
				}
				items = append(items, skillRefItems(igSkills)...)
			}
		}
		if includeParked {
			if parked, err := a.Parked(); err == nil {
				for _, p := range parked {
					items = append(items, completionItem{value: p.Key, desc: text.TUIStateDisabled})
				}
			}
		}
		return formatCompletions(items, toComplete, args), cobra.ShellCompDirectiveNoFileComp
	}
}

func skillRefItems(skills []domain.Skill) []completionItem {
	counts := make(map[string]int, len(skills))
	for _, s := range skills {
		if s.Name != "" {
			counts[s.Name]++
		}
	}
	items := make([]completionItem, 0, len(skills)*2)
	for _, s := range skills {
		if s.Name != "" && counts[s.Name] == 1 {
			items = append(items, completionItem{value: s.Name, desc: text.SafeLine(s.ID)})
		}
		if s.ID != "" {
			items = append(items, completionItem{value: s.ID, desc: text.SafeLine(s.Name)})
		}
	}
	return items
}

func (r *runner) completeParked(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	a, err := r.facade(io.Discard, false)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	parked, err := a.Parked()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	items := make([]completionItem, 0, len(parked))
	for _, p := range parked {
		items = append(items, completionItem{value: p.Key})
	}
	return formatCompletions(items, toComplete, nil), cobra.ShellCompDirectiveNoFileComp
}

func (r *runner) completeCandidates(multi bool) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if !multi && len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		a, err := r.facade(io.Discard, false)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		cands, err := a.Candidates()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		items := make([]completionItem, 0, len(cands)*2)
		for _, c := range cands {
			items = append(items, completionItem{value: c.Target, desc: text.CandidateState(c.State)})
			if name, ok := strings.CutPrefix(c.Target, domain.LockID("")); ok && name != "" {
				items = append(items, completionItem{value: name, desc: text.SafeLine(c.Target)})
			}
		}
		return formatCompletions(items, toComplete, args), cobra.ShellCompDirectiveNoFileComp
	}
}

func (r *runner) completePackShow(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return r.packNameCompletions(toComplete), cobra.ShellCompDirectiveNoFileComp
}

func (r *runner) completePackAdd(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	switch len(args) {
	case 0:
		return r.packNameCompletions(toComplete), cobra.ShellCompDirectiveNoFileComp
	case 1:
		return r.completeSkills(false, false, false)(nil, nil, toComplete)
	default:
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
}

func (r *runner) completePackRemove(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	switch len(args) {
	case 0:
		return r.packNameCompletions(toComplete), cobra.ShellCompDirectiveNoFileComp
	case 1:
		a, err := r.facade(io.Discard, false)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		v, err := a.PackShow(r.ctx, args[0])
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		items := make([]completionItem, 0, len(v.Members)*2)
		for _, m := range v.Members {
			if m.Name != "" {
				items = append(items, completionItem{value: m.Name, desc: text.SafeLine(m.ID)})
			}
			items = append(items, completionItem{value: m.ID})
		}
		return formatCompletions(items, toComplete, nil), cobra.ShellCompDirectiveNoFileComp
	default:
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
}

func (r *runner) packNameCompletions(toComplete string) []string {
	a, err := r.facade(io.Discard, false)
	if err != nil {
		return nil
	}
	packs, err := a.PackList()
	if err != nil {
		return nil
	}
	items := make([]completionItem, 0, len(packs))
	for _, p := range packs {
		items = append(items, completionItem{value: p.Name, desc: text.SafeLine(p.Description)})
	}
	return formatCompletions(items, toComplete, nil)
}

func (r *runner) completeUndoTargets(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	a, err := r.facade(io.Discard, false)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	entries, err := a.History()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	items := make([]completionItem, 0, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Action != domain.ActionApplied {
			continue
		}
		items = append(items, completionItem{value: e.Target, desc: text.HistoryAction(e.Action)})
	}
	return formatCompletions(items, toComplete, nil), cobra.ShellCompDirectiveNoFileComp
}

func (r *runner) completeUndoSnapshots(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	a, err := r.facade(io.Discard, false)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	entries, err := a.History()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var target string
	if len(args) > 0 {
		target = args[0]
	}
	var items []completionItem
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.SnapshotID == "" || e.Action != domain.ActionApplied {
			continue
		}
		if target != "" && e.Target != target && !slices.Contains([]string{domain.LockID(target)}, e.Target) {
			continue
		}
		items = append(items, completionItem{value: e.SnapshotID, desc: text.SafeLine(e.Target)})
	}
	return formatCompletions(items, toComplete, nil), cobra.ShellCompDirectiveNoFileComp
}
