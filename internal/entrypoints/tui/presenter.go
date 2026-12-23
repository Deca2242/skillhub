package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/updates"
)

// Screen identifies one of the TUI screens. Since UX3 four of them are
// the tabs (Skills, Actualizar, Instalar and Salud, which is Doctor), and
// Historial and Ajustes open from any tab with h and c.
type Screen int

const (
	ScreenSkills Screen = iota
	ScreenUpdates
	ScreenHistory
	ScreenSettings
	ScreenInstall
	ScreenDoctor
)

// SkillRow is the presenter output for one row of the Skills table.
type SkillRow struct {
	ID        string
	RawName   string
	Name      string
	Origin    string
	Harnesses string
	State     string
	Issues    string
	// ParkedKey is the key of a disabled skill's row: A enables it.
	ParkedKey string
	// Project is set for a direct skill entry under .agents/skills or
	// .claude/skills of the current startup project.
	Project *app.ProjectSkillView
	// Missing is set, with Project, for a skill the lock of the project
	// records and the project lacks (docs/design-v3.md 6.4): the row shows
	// «Falta en el proyecto» under its theme.
	Missing *app.MissingSkill
	// Kind picks the row's icon and Short is its short state, as the
	// Skills list shows them (S13).
	Kind  RowKind
	Short string
	// Ignored marks a skill the ignore setting hides: only the «ignoradas»
	// filter shows it, and x stops ignoring it (UX4).
	Ignored bool
	// Description, Aliases, LockSource, and GitRemote are searched by
	// matchesSkillQuery; MatchFields records which non-visible fields matched
	// the active query so the panel can explain why the row appeared (INV2).
	Description string
	Aliases     []string
	LockSource  string
	GitRemote   string
	MatchFields []string
}

// PresentSkills formats skills and filters them by query (case-insensitive).
func PresentSkills(skills []domain.Skill, query string) []SkillRow {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]SkillRow, 0, len(skills))
	for _, s := range skills {
		name := text.SafeLine(s.Name)
		if len(s.Aliases) > 0 {
			name = fmt.Sprintf("%s (%s)", name, joinSafeComma(s.Aliases))
		}
		row := SkillRow{
			ID:          s.ID,
			RawName:     s.Name,
			Name:        name,
			Origin:      text.OriginKind(s.Origin.Kind),
			Harnesses:   formatHarnesses(s.Locations),
			State:       text.State(s.State),
			Issues:      formatIssues(s.Issues),
			Description: s.Description,
			Aliases:     slices.Clone(s.Aliases),
		}
		if s.Origin.Lock != nil {
			row.LockSource = s.Origin.Lock.Source
		}
		if s.Origin.GitClone != nil {
			row.GitRemote = s.Origin.GitClone.Remote
		}
		row.Kind, row.Short = rowState(s)
		if q != "" {
			matched, hidden := skillQueryMatches(row, q)
			if !matched {
				continue
			}
			row.MatchFields = hidden
		}
		out = append(out, row)
	}
	return out
}

// parkedIDPrefix marks the id of a disabled skill's row, which matches no
// skill of the inventory.
const parkedIDPrefix = "parked:"

// PresentParked formats the disabled skills as rows of the Skills table and
// filters them by query, as PresentSkills does.
func PresentParked(parked []app.ParkedSkill, query string) []SkillRow {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]SkillRow, 0, len(parked))
	for _, p := range parked {
		issues := text.TUIMsgEmpty
		if p.LockEntry {
			issues = text.TUIParkedEntry
		}
		row := SkillRow{
			ID:        parkedIDPrefix + p.Key,
			RawName:   p.Key,
			Name:      text.SafeLine(p.Key),
			Origin:    text.TUIParkedOrigin,
			Harnesses: orEmpty(joinSafeComma(p.Harnesses)),
			State:     text.TUIParkedSince(FormatTime(p.Since)),
			Issues:    issues,
			ParkedKey: p.Key,
			Kind:      RowOff,
			Short:     text.TUIRowDisabled,
		}
		if q != "" && !matchesSkillQuery(row, q) {
			continue
		}
		out = append(out, row)
	}
	return out
}

// PresentProjectSkills formats direct project-scoped skill entries into rows
// and filters them by query without mixing them with global store keys.
func PresentProjectSkills(ps []app.ProjectSkillView, query string) []SkillRow {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]SkillRow, 0, len(ps))
	for _, p := range ps {
		cp := p
		kind := RowOK
		short := text.TUIProjectOrigin + text.SafeLine(p.Root)
		if p.Root == "" {
			short = text.TUIProjectWord
		}
		switch {
		case p.Linked:
			kind = RowWarn
			short = text.TUIProjectOriginLink
		case p.HasGit:
			kind = RowWarn
			short = text.TUIProjectOriginGit
		case !p.Removable:
			kind = RowWarn
			short = text.TUIProjectNotEligible
		case len(p.Links) == 1:
			short = text.TUIProjectOneLink
		case len(p.Links) > 1:
			short = fmt.Sprintf(text.TUIProjectLinks, len(p.Links))
		}
		harns := text.SafeLine(p.Root)
		if harns == "" {
			harns = text.TUIMsgEmpty
		}
		row := SkillRow{
			ID:        p.ID,
			RawName:   p.Name,
			Name:      text.SafeLine(p.Name),
			Origin:    text.TUIProjectWord,
			Harnesses: harns,
			State:     short,
			Issues:    text.TUIMsgEmpty,
			Project:   &cp,
			Kind:      kind,
			Short:     short,
		}
		if q != "" && !matchesSkillQuery(row, q) {
			continue
		}
		out = append(out, row)
	}
	return out
}

// PresentMissing formats the skills the project lock records and the project
// lacks as rows of the list, filtered by query. A row is a project row that
// offers no removal: its folder is not there.
func PresentMissing(ms []app.MissingSkill, projectDir, query string) []SkillRow {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]SkillRow, 0, len(ms))
	for _, ms := range ms {
		cp := ms
		view := app.ProjectSkillView{ID: "missing:" + ms.Name, Name: ms.Name, ProjectDir: projectDir, Reason: "missing"}
		row := SkillRow{
			ID:        view.ID,
			RawName:   ms.Name,
			Name:      text.SafeLine(ms.Name),
			Origin:    text.TUIProjectWord,
			Harnesses: text.TUIMsgEmpty,
			State:     text.TUIMissingShort,
			Issues:    text.TUIMsgEmpty,
			Project:   &view,
			Missing:   &cp,
			Kind:      RowWarn,
			Short:     text.TUIMissingShort,
		}
		if q != "" && !matchesSkillQuery(row, q) {
			continue
		}
		out = append(out, row)
	}
	return out
}

func projectNonRemovableReason(p app.ProjectSkillView) string {
	switch {
	case p.Linked:
		return text.TUIProjectWhySymlink
	case p.HasGit:
		return text.TUIProjectWhyGit
	default:
		return text.TUIProjectWhyNotFolder
	}
}

// PresentProjectSkillDetail renders the full read-only detail box for a
// current-project skill entry.
func PresentProjectSkillDetail(p app.ProjectSkillView) string {
	var b strings.Builder
	fmt.Fprintf(&b, text.TUILineSkill, text.SafeLine(p.Name))
	fmt.Fprintf(&b, "ID: %s\n", text.SafeLine(p.ID))
	b.WriteString(text.TUIProjectLineScope)
	fmt.Fprintf(&b, text.TUIProjectLineProject, text.SafeLine(p.ProjectDir))
	if p.Root != "" {
		fmt.Fprintf(&b, text.TUIProjectLineRoot, text.SafeLine(p.Root))
	}
	fmt.Fprintf(&b, text.TUIProjectLineFolder, text.SafeLine(p.Path))
	if p.TreeSHA != "" {
		fmt.Fprintf(&b, text.TUIProjectLineTree, ShortSHA(p.TreeSHA))
	}
	if len(p.Links) > 0 {
		safeLinks := make([]string, len(p.Links))
		for i, l := range p.Links {
			safeLinks[i] = text.SafeLine(l)
		}
		fmt.Fprintf(&b, text.TUIProjectLineLinks, strings.Join(safeLinks, ", "))
	}
	if p.Removable {
		b.WriteString(text.TUIProjectLineEligible)
	} else {
		fmt.Fprintf(&b, text.TUILineReason, projectNonRemovableReason(p))
	}
	return b.String()
}

func matchesSkillQuery(r SkillRow, q string) bool {
	matched, _ := skillQueryMatches(r, q)
	return matched
}

func containsFold(s, q string) bool {
	return s != "" && strings.Contains(strings.ToLower(s), q)
}

func skillQueryMatches(r SkillRow, q string) (bool, []string) {
	matched := false
	for _, f := range []string{r.ID, r.RawName, r.Origin, r.Harnesses, r.State, r.Issues} {
		if containsFold(f, q) {
			matched = true
			break
		}
	}

	var hidden []string
	if containsFold(r.Description, q) {
		hidden = append(hidden, text.SearchFieldDescription)
	}
	for _, alias := range r.Aliases {
		if containsFold(alias, q) {
			hidden = append(hidden, text.SearchFieldAlias)
			break
		}
	}
	if containsFold(r.LockSource, q) {
		hidden = append(hidden, text.SearchFieldRepo)
	}
	if containsFold(r.GitRemote, q) {
		hidden = append(hidden, text.SearchFieldRemote)
	}

	if len(hidden) > 0 {
		matched = true
	}
	if !matched || containsFold(r.RawName, q) || containsFold(r.Short, q) {
		return matched, nil
	}
	return true, hidden
}

// PresentSkillDetail formats a full detail view of a skill in Spanish.
func PresentSkillDetail(s domain.Skill) string {
	return PresentSkillDetailWithSightings(s, nil, nil)
}

// PresentSkillDetailWithSightings formats a full detail view of a skill in
// Spanish, including how each agent sees it and through which path.
func PresentSkillDetailWithSightings(s domain.Skill, sightings []app.Sighting, agentName func(string) string) string {
	return PresentSkillDetailWithActivity(s, sightings, agentName, nil, time.Time{})
}

// PresentSkillDetailWithActivity formats a full detail view of a skill in
// Spanish, including how each agent sees it and all of its skillhub activity.
func PresentSkillDetailWithActivity(
	s domain.Skill,
	sightings []app.Sighting,
	agentName func(string) string,
	activity []app.ActivityEntry,
	now time.Time,
) string {
	return presentSkillDetail(s, sightings, agentName, activity, now, "")
}

// presentSkillDetail is PresentSkillDetailWithActivity; site is the host of
// a skill installed from a website, or "".
func presentSkillDetail(
	s domain.Skill,
	sightings []app.Sighting,
	agentName func(string) string,
	activity []app.ActivityEntry,
	now time.Time,
	site string,
) string {
	var b strings.Builder
	fmt.Fprintf(&b, text.TUILineSkill, text.SafeLine(s.Name))
	fmt.Fprintf(&b, "ID: %s\n", text.SafeLine(s.ID))
	if len(s.Aliases) > 0 {
		fmt.Fprintf(&b, text.TUILineAlias, joinSafeComma(s.Aliases))
	}
	if s.Description != "" {
		fmt.Fprintf(&b, text.TUIDetailDescriptionFormat, text.SafeLine(s.Description))
	}
	fmt.Fprintf(&b, "%s\n", text.TUIPanelSkillhubState(skillhubState(s)))
	fmt.Fprintf(&b, "%s\n", text.TUIPanelAvailable(detailAvailableIn(s)))
	if len(activity) == 0 {
		fmt.Fprintf(&b, "%s\n", text.TUIActivityNone)
	} else {
		fmt.Fprintf(&b, "%s\n", text.TUIActivityHeader)
		for _, e := range activity {
			fmt.Fprintf(&b, "%s\n", text.TUIActivityLine(e, now))
		}
	}
	if len(sightings) > 0 {
		fmt.Fprintf(&b, "%s\n", text.TUISkillDetailWhyHeader)
		for _, sg := range sightings {
			name := sg.Harness
			if agentName != nil {
				name = agentName(sg.Harness)
			}
			fmt.Fprintf(&b, "  - %s: %s (%s)\n", text.SafeLine(name), text.SafeLine(text.TUISightingReason(string(sg.Kind))), text.SafeLine(sg.Entry))
		}
	}
	fmt.Fprintf(&b, text.TUILineOrigin, text.OriginKind(s.Origin.Kind))
	switch {
	case s.Origin.Lock != nil && site != "":
		b.WriteString(text.WebDetailSite(site))
	case s.Origin.Lock != nil:
		fmt.Fprintf(&b, text.TUILineRepository, text.SafeLine(s.Origin.Lock.Source))
		fmt.Fprintf(&b, text.TUILineRepoPath, text.SafeLine(s.Origin.Lock.SkillPath))
		fmt.Fprintf(&b, text.TUILineLockHash, ShortSHA(s.Origin.Lock.FolderHash))
		if s.Origin.Lock.Ref != "" {
			fmt.Fprintf(&b, text.TUILineRef, text.SafeLine(s.Origin.Lock.Ref))
		}
	}
	if s.Origin.GitClone != nil {
		fmt.Fprintf(&b, text.TUILineRemote, text.SafeLine(s.Origin.GitClone.Remote))
		fmt.Fprintf(&b, text.TUILineBranch, orEmpty(text.SafeLine(s.Origin.GitClone.Branch)))
		fmt.Fprintf(&b, text.TUILineTracking, orEmpty(text.SafeLine(s.Origin.GitClone.Upstream)))
		fmt.Fprintf(&b, text.TUILineHead, ShortSHA(s.Origin.GitClone.Head))
	}
	fmt.Fprintf(&b, text.TUILineState, text.State(s.State))
	issues := formatIssues(s.Issues)
	if site != "" && slices.Contains(s.Issues, domain.IssueRemovedUpstream) {
		issues = strings.ReplaceAll(issues, text.Issue(domain.IssueRemovedUpstream), text.WebRemovedUpstream())
	}
	fmt.Fprintf(&b, text.TUILineIssues, issues)
	fmt.Fprintf(&b, text.TUILineLocations, len(s.Locations))
	for _, loc := range s.Locations {
		fmt.Fprintf(&b, text.TUILineLocationRow,
			text.SafeLine(loc.AgentID), text.LocationKind(loc.Kind), text.SafeLine(loc.Path), ShortSHA(loc.ContentTreeSHA))
	}
	return b.String()
}

func skillhubState(s domain.Skill) string {
	if s.State == domain.StateDisabled {
		return text.TUIStateDisabledHand
	}
	return text.TUIStateActive
}

func detailAvailableIn(s domain.Skill) string {
	var ids []string
	for _, loc := range s.Locations {
		if loc.AgentID != domain.StoreAgentID && !slices.Contains(ids, loc.AgentID) {
			ids = append(ids, loc.AgentID)
		}
	}
	if len(ids) == 0 {
		return text.TUIPanelNowhere
	}
	return text.JoinNames(ids)
}

// UpdateRow is the presenter output for one row of the Actualizaciones table.
type UpdateRow struct {
	CandidateID     string
	Target          string
	ToCommit        string
	ToSHA           string
	State           string
	Labels          string
	Blocked         bool
	BlockReason     string
	LocallyModified bool
	// Web marks a skill of a website, whose ToCommit names the site.
	Web       bool
	FileCount int
}

// PresentUpdates formats update candidates for the Actualizaciones screen.
func PresentUpdates(cands []domain.UpdateCandidate) []UpdateRow {
	out := make([]UpdateRow, 0, len(cands))
	for _, c := range cands {
		state := text.CandidateState(c.State)
		var reason string
		if c.State == domain.CandidateBlocked {
			reason = text.BlockReason(c.BlockReason)
			state = fmt.Sprintf("%s: %s", state, reason)
		}
		version := ShortSHA(c.ToCommit)
		if c.Web != nil {
			version = text.WebSiteName(webHost(c))
		}
		out = append(out, UpdateRow{
			CandidateID:     c.ID,
			Target:          text.SafeLine(c.Target),
			ToCommit:        version,
			Web:             c.Web != nil,
			ToSHA:           c.ToSHA,
			State:           state,
			Labels:          formatLabels(c.Labels),
			Blocked:         c.State == domain.CandidateBlocked,
			BlockReason:     reason,
			LocallyModified: isLocallyModified(c),
			FileCount:       len(c.FileChanges),
		})
	}
	return out
}

// ExcludedCandidate describes a candidate excluded from ApplyAll and why.
type ExcludedCandidate struct {
	Target string
	Reason string
}

// ApplyAllPlan holds what "Actualizar todas" will apply and what it leaves out.
type ApplyAllPlan struct {
	Included []UpdateRow
	Excluded []ExcludedCandidate
}

// Approvals returns the exact (CandidateID, ToSHA) pairs approved by this plan.
func (p ApplyAllPlan) Approvals() []updates.Approval {
	aps := make([]updates.Approval, 0, len(p.Included))
	for _, row := range p.Included {
		aps = append(aps, updates.Approval{
			CandidateID: row.CandidateID,
			ToSHA:       row.ToSHA,
		})
	}
	return aps
}

// BuildApplyAllPlan builds the confirmation plan for "Actualizar todas"
// (docs/design.md section 9 and A15).
func BuildApplyAllPlan(cands []domain.UpdateCandidate) ApplyAllPlan {
	var plan ApplyAllPlan
	for _, row := range PresentUpdates(cands) {
		switch {
		case row.Blocked:
			plan.Excluded = append(plan.Excluded, ExcludedCandidate{
				Target: row.Target,
				Reason: row.BlockReason,
			})
		case row.LocallyModified:
			plan.Excluded = append(plan.Excluded, ExcludedCandidate{
				Target: row.Target,
				Reason: text.TUIMsgExcludedLocal,
			})
		default:
			plan.Included = append(plan.Included, row)
		}
	}
	return plan
}

// PresentApplyAllPlan formats the confirmation modal content for ApplyAll.
func PresentApplyAllPlan(plan ApplyAllPlan) string {
	var b strings.Builder
	fmt.Fprintf(&b, text.TUIApplyAllHeader, len(plan.Included), len(plan.Excluded))
	if len(plan.Included) > 0 {
		b.WriteString(text.TUIApplyAllIncluded)
		for _, r := range plan.Included {
			fmt.Fprintf(&b, text.TUIApplyAllRow,
				text.SafeLine(r.Target), text.SafeLine(r.CandidateID), r.FileCount, text.SafeLine(r.Labels))
		}
	}
	if len(plan.Excluded) > 0 {
		if len(plan.Included) > 0 {
			b.WriteString("\n")
		}
		b.WriteString(text.TUIApplyAllExcluded)
		for _, ex := range plan.Excluded {
			fmt.Fprintf(&b, "  - %s: %s\n", text.SafeLine(ex.Target), text.SafeLine(ex.Reason))
		}
	}
	b.WriteString("\n" + text.TUIMsgConfirmApplyAllPrompt)
	return b.String()
}

// PresentApplyAllResults formats per-target results after ApplyAll.
func PresentApplyAllResults(results []updates.ApplyResult) string {
	parts := make([]string, 0, len(results))
	for _, r := range results {
		parts = append(parts, fmt.Sprintf("%s: %s", text.SafeLine(r.Target), text.SafeLine(outcomeName(r.Outcome))))
	}
	return strings.Join(parts, " | ")
}

func outcomeName(o updates.Outcome) string {
	switch o {
	case updates.OutcomeApplied:
		return text.TUIMsgOutcomeApplied
	case updates.OutcomeRejected:
		return text.TUIMsgOutcomeRejected
	case updates.OutcomeFailed:
		return text.TUIMsgOutcomeFailed
	case updates.OutcomeExcluded:
		return text.TUIMsgOutcomeExcluded
	default:
		return string(o)
	}
}

// DiffView picks which diff of a split review the viewport shows.
type DiffView int

const (
	// DiffViewUser shows the user's changes: registered → installed.
	DiffViewUser DiffView = iota
	// DiffViewAuthor shows the author's changes: registered → upstream.
	DiffViewAuthor
)

// Toggle returns the other view.
func (v DiffView) Toggle() DiffView {
	if v == DiffViewUser {
		return DiffViewAuthor
	}
	return DiffViewUser
}

// PresentDiff formats a candidate's review for the scrollable viewport. A
// split review shows view, with the other one named; any other review shows
// its single installed → upstream diff.
func PresentDiff(c domain.UpdateCandidate, r app.ReviewDiff, view DiffView) string {
	var b strings.Builder
	fmt.Fprintf(&b, text.TUICandLineTarget, text.SafeLine(c.Target))
	fmt.Fprintf(&b, text.TUICandDetailID, text.SafeLine(c.ID))
	if c.Web != nil {
		// An edited folder records the lock's digest as FromSHA; the diff
		// starts at the installed tree.
		b.WriteString(text.WebTUIShow(ShortSHA(c.InstalledSHAAtStage), webHost(c), ShortSHA(c.ToSHA)))
		// The viewport does not wrap: the sentence takes two lines.
		b.WriteString(strings.Replace(text.WebNoCommits(), ": ", ":\n", 1) + "\n")
	} else {
		fmt.Fprintf(&b, text.TUICandLineFromTo, ShortSHA(c.FromSHA), ShortSHA(c.ToCommit), ShortSHA(c.ToSHA))
	}
	fmt.Fprintf(&b, text.TUICandDetailLabels, formatLabels(c.Labels))

	diffs := r.Installed
	switch {
	case r.Split() && view == DiffViewAuthor:
		diffs = r.Author
		fmt.Fprintf(&b, text.TUICandLineView, text.TUIMsgDiffAuthorLabel, text.TUIMsgDiffUserLabel)
	case r.Split():
		diffs = r.User
		fmt.Fprintf(&b, text.TUICandLineView, text.TUIMsgDiffUserLabel, text.TUIMsgDiffAuthorLabel)
	case c.Web != nil:
		fmt.Fprintf(&b, "%s: %s\n", text.TUIViewLabel(), text.WebInstalledSection())
	default:
		fmt.Fprintf(&b, "%s\n", text.TUIMsgDiffLabel)
	}

	if c.Web != nil {
		if r.LocallyModified || isLocallyModified(c) {
			b.WriteString("\n" + text.WebTUIModified() + "\n")
		}
		writeFileDiffs(&b, diffs)
		return b.String()
	}
	if r.LocallyModified && !r.RegisteredAvailable {
		b.WriteString("\n" + text.TUIMsgDiffRegisteredGone + "\n")
	}
	if r.LocallyModified || isLocallyModified(c) {
		b.WriteString("\n" + text.TUIMsgDiffLocalNotice + "\n")
	}
	writeFileDiffs(&b, diffs)
	return b.String()
}

// writeFileDiffs writes the list of files and then each file's diff. File
// names and diff lines come from upstream or from the installed folder:
// they print escaped (A28).
func writeFileDiffs(b *strings.Builder, diffs []app.FileDiff) {
	b.WriteString(text.TUICandFilesHeader)
	for _, d := range diffs {
		fmt.Fprintf(b, "  %s  %s\n", text.FileChangeKind(d.Change), text.SafeLine(d.Path))
	}
	if len(diffs) == 0 {
		b.WriteString("  " + text.TUIMsgDiffEmpty + "\n")
	}
	for _, d := range diffs {
		b.WriteString("\n")
		if d.Binary {
			fmt.Fprintf(b, "%s: %s\n", text.SafeLine(d.Path), text.TUIMsgDiffBinary)
			continue
		}
		if d.Unified == "" {
			fmt.Fprintf(b, "%s: %s\n", text.SafeLine(d.Path), text.TUIMsgDiffEmpty)
			continue
		}
		unified := text.SafeDiff(d.Path, d.Unified)
		b.WriteString(unified)
		if !strings.HasSuffix(unified, "\n") {
			b.WriteString("\n")
		}
	}
}

// HistoryRow is the presenter output for one row of the Historial table.
type HistoryRow struct {
	At         string
	Action     string
	Target     string
	Versions   string
	SnapshotID string
	Detail     string
	CanUndo    bool

	// at and action are the entry's, for the line in plain words.
	at     time.Time
	action domain.HistoryAction
}

// PresentHistory formats journal entries newest-first for the Historial screen.
func PresentHistory(entries []domain.HistoryEntry) []HistoryRow {
	v2Open := make(map[string]bool)
	for _, e := range entries {
		if !strings.HasPrefix(e.Target, "v2:") {
			continue
		}
		switch e.Action {
		case domain.ActionApplied:
			if e.SnapshotID != "" {
				v2Open[e.SnapshotID] = true
			}
		case domain.ActionUndone:
			if id := undoDetailSnapshot(e.Detail); id != "" {
				v2Open[id] = false
			}
		}
	}

	out := make([]HistoryRow, 0, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		canUndo := e.Action == domain.ActionApplied && e.SnapshotID != ""
		if canUndo && strings.HasPrefix(e.Target, "v2:") {
			canUndo = v2Open[e.SnapshotID]
		}
		out = append(out, HistoryRow{
			At:         FormatTime(e.At),
			Action:     text.HistoryAction(e.Action),
			Target:     e.Target,
			Versions:   historyVersions(e),
			SnapshotID: orEmpty(e.SnapshotID),
			Detail:     orEmpty(text.SafeLine(e.Detail)),
			CanUndo:    canUndo,
			at:         e.At,
			action:     e.Action,
		})
	}
	return out
}

// historyVersions is the change of a journal line. A website has no commits,
// and only its skills record a digest, even once they have left the lock.
func historyVersions(e domain.HistoryEntry) string {
	if strings.HasPrefix(e.FromSHA, "sha256:") {
		return text.WebSiteName("")
	}
	return fmt.Sprintf("%s → %s", ShortSHA(e.FromSHA), ShortSHA(e.ToSHA))
}

// webHost is the website of a candidate from one.
func webHost(c domain.UpdateCandidate) string { return text.WebHost(c.Web.SourceURL) }

func undoDetailSnapshot(detail string) string {
	for _, f := range strings.Fields(detail) {
		if id, ok := strings.CutPrefix(f, "undoes="); ok {
			return id
		}
	}
	return ""
}

// SettingsView is the presenter output for the Ajustes screen.
type SettingsView struct {
	CheckInterval       string
	Notifications       string
	Ignore              string
	BackgroundState     string
	BackgroundInstalled string
	BackgroundActive    string
	BackgroundCommand   string
}

// PresentSettings formats settings and background status for the Ajustes screen.
func PresentSettings(s domain.Settings, bg ports.BackgroundStatus) SettingsView {
	bgState := text.TUIMsgBgOff
	bgCmd := text.TUIMsgCmdEnable
	if bg.Enabled {
		bgState = text.TUIMsgBgOn
		bgCmd = text.TUIMsgCmdDisable
	}
	ignore := text.TUIIgnoredNone
	if len(s.Ignore) > 0 {
		ignore = joinSafeComma(s.Ignore)
	}
	return SettingsView{
		CheckInterval:       FormatDuration(s.CheckInterval),
		Notifications:       yesNo(s.Notifications),
		Ignore:              ignore,
		BackgroundState:     bgState,
		BackgroundInstalled: yesNo(bg.Installed),
		BackgroundActive:    yesNo(bg.Active),
		BackgroundCommand:   bgCmd,
	}
}

// PresentInterrupted formats the interrupted operation screen content.
func PresentInterrupted(op domain.Operation) string {
	var b strings.Builder
	b.WriteString(text.TUIMsgInterruptedTitle + "\n\n")
	fmt.Fprintf(&b, text.TUIOpLineOperation, text.OperationKind(op.Kind))
	fmt.Fprintf(&b, text.TUICandDetailTarget, text.SafeLine(op.Target))
	fmt.Fprintf(&b, text.TUIOpLineSnapshot, orEmpty(text.SafeLine(op.RestoreSnapshotID)))
	fmt.Fprintf(&b, text.TUIOpLineStarted, FormatTime(op.StartedAt))
	b.WriteString(text.TUIMsgInterruptedNote + "\n\n")
	b.WriteString(text.TUIMsgRecoverPrompt)
	return b.String()
}

// PresentManagedPending formats the recover screen of a pending version 2
// operation.
func PresentManagedPending() string {
	return text.TUIMsgInterruptedTitle + "\n\n" + text.TUIManagedPending + "\n\n" + text.TUIManagedRecoverPrompt
}

// ShortSHA returns up to the first 10 characters of a SHA, escaped with SafeLine, or msgEmpty.
func ShortSHA(sha string) string {
	if sha == "" {
		return text.TUIMsgEmpty
	}
	if len(sha) > 10 {
		sha = sha[:10]
	}
	return text.SafeLine(sha)
}

// FormatTime formats a timestamp deterministically in UTC.
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return text.TUIMsgEmpty
	}
	return t.UTC().Format("2006-01-02 15:04")
}

// FormatDuration formats a duration cleanly.
func FormatDuration(d time.Duration) string {
	if d <= 0 {
		return text.TUIMsgEmpty
	}
	return d.String()
}

func formatHarnesses(locs []domain.Location) string {
	var out []string
	for _, loc := range locs {
		if loc.AgentID != domain.StoreAgentID && !slices.Contains(out, loc.AgentID) {
			out = append(out, loc.AgentID)
		}
	}
	if len(out) == 0 {
		return text.TUIMsgEmpty
	}
	return joinSafeComma(out)
}

func joinSafeComma(items []string) string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = text.SafeLine(it)
	}
	return strings.Join(out, ", ")
}

func formatIssues(issues []domain.Issue) string {
	if len(issues) == 0 {
		return text.TUIMsgEmpty
	}
	out := make([]string, 0, len(issues))
	for _, is := range issues {
		out = append(out, text.Issue(is))
	}
	return strings.Join(out, ", ")
}

func formatLabels(labels []domain.Label) string {
	if len(labels) == 0 {
		return text.TUIMsgEmpty
	}
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		out = append(out, text.Label(l))
	}
	return strings.Join(out, ", ")
}

func isLocallyModified(c domain.UpdateCandidate) bool {
	return slices.Contains(c.Labels, domain.LabelLocallyModified)
}

func yesNo(v bool) string {
	if v {
		return text.TUIMsgYes
	}
	return text.TUIMsgNo
}

func orEmpty(s string) string {
	if s == "" {
		return text.TUIMsgEmpty
	}
	return s
}

// sentence turns a message of the text package into a sentence: an upper
// case first letter and a final period.
func sentence(msg string) string {
	r, size := utf8.DecodeRuneInString(msg)
	return string(unicode.ToUpper(r)) + msg[size:] + "."
}

// ExplainError translates internal errors to neutral Spanish messages and
// never exposes raw English error strings.
func ExplainError(err error) string {
	if err == nil {
		return ""
	}
	var amb *app.AmbiguousError
	switch {
	case errors.As(err, &amb):
		return fmt.Sprintf(text.TUIMsgErrAmbiguous, text.SafeLine(amb.Ref), joinSafeComma(amb.IDs))
	case errors.Is(err, ports.ErrStateLocked):
		return text.TUIMsgErrStateLocked
	case errors.Is(err, updates.ErrInterrupted):
		return text.TUIMsgErrInterrupted
	case errors.Is(err, updates.ErrV2OperationPending):
		return sentence(text.V2OperationPending)
	case errors.Is(err, app.ErrCloneUnsupported):
		return sentence(text.CloneUnsupported)
	case errors.Is(err, updates.ErrInstalledChanged):
		return text.TUIMsgErrInstalledChanged
	case errors.Is(err, updates.ErrStagedChanged):
		return text.TUIMsgErrStagedChanged
	case errors.Is(err, updates.ErrCandidateNotFound),
		errors.Is(err, updates.ErrNotPending),
		errors.Is(err, updates.ErrApprovalMismatch):
		return text.TUIMsgErrCandidateReplaced
	case errors.Is(err, updates.ErrRejected):
		return text.TUIMsgErrRejected
	case errors.Is(err, updates.ErrNothingToUndo):
		return text.TUIMsgErrNothingToUndo
	case errors.Is(err, updates.ErrSnapshotNotFound):
		return text.TUIMsgErrSnapshotNotFound
	case errors.Is(err, domain.ErrIntervalTooShort):
		return text.TUIMsgIntervalTooShort
	case errors.Is(err, app.ErrInvalidSettingValue):
		return text.TUIMsgInvalidInterval
	case errors.Is(err, app.ErrUnknownSetting):
		return text.TUIMsgErrUnknownSetting
	default:
		return text.TUIMsgErrGeneric
	}
}
