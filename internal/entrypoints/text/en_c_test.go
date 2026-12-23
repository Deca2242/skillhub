package text_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// english switches the catalog to English for one test and back to Spanish
// when it ends.
func english(t *testing.T) {
	t.Helper()
	text.UseLanguage("en")
	t.Cleanup(func() { text.UseLanguage("es") })
}

func TestEnglishTUIHelpAndFooters(t *testing.T) {
	english(t)
	tests := []struct {
		name, got, want string
	}{
		{"global help", text.TUIHelpGlobal,
			"All screens: 1-4 tabs • tab next • shift+tab previous • h history • c settings • z undo last • r check now • ? help • q quit"},
		{"updates help", text.TUIHelpUpdates, "2 Updates: enter see changes • a apply this one • o skip this version • t apply all"},
		{"plan help accepts y", text.TUIHelpPlan, "Confirmation: y yes • n no • v show or hide details • esc no"},
		{"confirm prompt", text.TUIConfirmPlan, "Apply this plan? (y/n)"},
		{"tabs", strings.Join([]string{text.TUITabSkills, text.TUITabUpdates, text.TUITabInstall, text.TUITabHealth}, "|"),
			"1 Skills|2 Updates|3 Install|4 Health"},
		{"header shortcuts", text.TUIHeaderShortcuts, "h history • c settings"},
		{"catalog footer", text.TUICatalogFooter,
			"/ search • t theme • o enter source • u reload catalog • esc cancel • ? help • q quit"},
		{"catalog install footer", text.TUICatalogFooterInstall,
			"/ search • t theme • o enter source • u reload catalog • enter install • esc cancel • ? help • q quit"},
		{"install help of the catalog", text.TUIHelpInstallCatalog,
			"3 Install: / search • t theme • o enter source • u reload catalog • enter install • esc cancel"},
		{"keys derived from other texts", text.TUIKeysSkillDetailCompare, "v view SKILL.md • enter/esc back • m compare"},
		{"installed mark follows catalog.go", text.TUICatalogInstalled, "installed"},
		{"state labels", strings.Join([]string{text.TUIStateActive, text.TUIStateDisabled, text.TUIStateIgnored}, ","),
			"enabled,disabled,ignored"},
		{"risk word", text.RiskMedium.String(), "▲ medium"},
		{"risk icon alone", text.RiskReview.Icon(), "◆"},
		{"risk word alone", text.RiskReview.Word(), "review"},
		{"filter name", text.FilterUpdates.Name(), "with update"},
		{"panel actions", text.TUIActionAdoptOff + "|" + text.TUIKeyRemoveComplete, "[o] Disable for real|e remove completely"},
		{"multi-line text", text.TUIManagedPending,
			"A skill management operation is unfinished.\nRecovering it reverts it if it never completed,\nor finishes closing it if it had already completed.\nThe TUI never resolves it on its own."},
	}
	for _, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
}

func TestEnglishTUIFormatFunctions(t *testing.T) {
	english(t)
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name, got, want string
	}{
		{"skills summary", text.TUISkillsSummary(text.SkillCounts{Total: 12, Active: 9, Disabled: 3, Updates: 2, Problems: 1, Ignored: 4}),
			"12 skills · 9 enabled · 3 disabled · 2 with update · 1 with problems · 4 ignored"},
		{"list title of an agent", text.TUISkillsListTitle("Codex", text.FilterActive, 5), "What Codex sees · enabled (5)"},
		{"list title", text.TUISkillsListTitle("", text.FilterAll, 7), "Skills (7)"},
		{"visibility summary", text.TUISkillsVisibilitySummary(text.SkillVisibilityCounts{Visible: 8, Hidden: 2, ActiveHidden: 2, DisabledVisible: 1}),
			"Visible: 8 · no agent: 2 (1 disabled visible, 2 enabled with no agent)"},
		{"sighting reason", text.TUISightingReason("link"), "through a link"},
		{"join names", text.JoinNames([]string{"a", "b", "c"}), "a, b and c"},
		{"ago, a moment", text.TUIAgo(now.Add(-10*time.Second), now), "a moment ago"},
		{"ago, one minute", text.TUIAgo(now.Add(-time.Minute), now), "1 minute ago"},
		{"ago, hours", text.TUIAgo(now.Add(-3*time.Hour), now), "3 hours ago"},
		{"ago, days", text.TUIAgo(now.Add(-48*time.Hour), now), "2 days ago"},
		{"ago, a date", text.TUIAgo(now.Add(-60*24*time.Hour), now), "on 2026-09-23"},
		{"updates, no changes", text.TUIUpdatesNoChanges(now.Add(-2*time.Hour), now), "No changes since the last check (2 hours ago)."},
		{"themes of a skill", text.TUIPanelThemes([]string{"testing", "security"}), "Themes: Testing, Security"},
		{"one theme", text.TUIPanelThemes([]string{"testing"}), "Theme: Testing"},
		{"skill count", text.TUISkillCount(1) + "|" + text.TUISkillCount(3), "1 skill|3 skills"},
		{"themes saved", text.TUIThemesSaved("x"), "Themes of x saved."},
		{"correction note", text.TUIPanelClassification("user", true), "Classification: corrected by you (may be out of date)"},
		{"agent filter item", text.TUIAgentFilterItem("Codex", 0), "Codex (0 · no skills)"},
		{"checks question", text.TUIChecksQuestion("tidy"), "Which agents is tidy in?"},
		{"risk line", text.TUIRiskLine([]domain.Label{domain.LabelTouchesScripts}), "Risk: ▲ medium. Changes a script the agent could run."},
		{"health count", text.TUIHealthCount(1) + "|" + text.TUIHealthCount(4), "1 finding|4 findings"},
		{"health title", text.TUIHealthTitle(2, 5), "2 skills affected · 5 findings"},
		{"finding group", text.TUIFindingGroup("broken_link", 2),
			"2 broken links: agents that point to a skill that no longer exists. Suggested fix: delete the link."},
		{"finding of one", text.TUIHealthFindings("homonyms", 1),
			"1 skill with a repeated name: another, different skill has the same name. Suggested fix: none, skillhub never merges them by name."},
		{"health row", text.TUIHealthRow("broken_link"), "broken link"},
		{"history title", text.TUIHistoryTitle(3), "History (3)"},
		{"install step", text.TUIInstallStep(2), "Step 2 of 4: review what it brings"},
		{"compare title", text.TUICompareTitle("Codex", "OpenCode"), "Compare: Codex and OpenCode"},
		{"document scroll hint", text.TUIDocumentScrollHint(1, 20, 90), "Lines 1–20 of 90 • ↑/↓ scroll • esc back"},
		{"catalog heading", text.TUICatalogHeading("", 10), "Popular on skills.sh (10)"},
		{"ignored row", text.TUIIgnoredRow("tidy"), "tidy is ignored: press x to stop ignoring it."},
		{"search match", text.TUISearchMatch([]string{text.SearchFieldDescription, text.SearchFieldRepo}), "Matches in: description and repository"},
		{"theme header", text.TUIThemeHeader("testing", 2, true), "▸ Testing (2)"},
		{"stale themes question", text.TUIThemesQuestion("tidy"), "tidy · Which themes does it belong to?"},
	}
	for _, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
}

func TestEnglishTUIPlansAndResults(t *testing.T) {
	english(t)
	names := func(id string) string { return map[string]string{"claude-code": "Claude Code", "codex": "Codex"}[id] }

	s := text.TUIPlanSummary(app.Proposal{
		Request: app.Request{Action: app.ActionDisable, Key: "agent-browser"},
		Reload:  []string{"claude-code", "codex"},
	}, names)
	want := []string{
		"It will no longer be available in Claude Code and Codex.",
		"Nothing is deleted: you can enable it again with [a].",
		"Afterwards, reload the skills in those agents.",
	}
	if s.Question != "Disable agent-browser?" {
		t.Errorf("Question = %q", s.Question)
	}
	if strings.Join(s.Lines, "|") != strings.Join(want, "|") {
		t.Errorf("Lines = %q, want %q", s.Lines, want)
	}

	rm := text.TUIPlanSummary(app.Proposal{
		Request: app.Request{Action: app.ActionRemove, Key: "grill-me"},
		Remove:  &app.RemovePreview{Key: "grill-me", Modified: "yes"},
	}, names)
	if rm.Question != "Remove grill-me?" || !strings.Contains(strings.Join(rm.Lines, "\n"), "skillhub trash") ||
		!strings.Contains(strings.Join(rm.Lines, "\n"), "Your changes to it are also kept in the trash.") {
		t.Errorf("remove summary = %+v", rm)
	}

	done := text.TUIDone(app.Result{Proposal: app.Proposal{
		Request: app.Request{Action: app.ActionLink, Key: "archify", Harness: "codex"},
		Reload:  []string{"codex"},
	}}, names)
	if done != "Done: archify is available in Codex.\nReload the skills in Codex." {
		t.Errorf("TUIDone = %q", done)
	}

	// The refusal texts of the TUI are chosen when they are asked for.
	msg, ok := text.TUIRefusal(&app.RefusalError{Kind: app.ErrOperationPending, Err: app.ErrOperationPending}, app.Request{})
	if !ok || msg != "there is an unfinished operation; press ctrl+r or f5 (or reopen skillhub) to recover it before continuing" {
		t.Errorf("TUIRefusal = %q, %v", msg, ok)
	}
	msg, _ = text.TUIRefusal(&app.RefusalError{Kind: app.ErrNotFound, Err: app.ErrNotFound},
		app.Request{Action: app.ActionRemove, Key: "x"})
	if !strings.Contains(msg, "so the action «remove» is not available from here") {
		t.Errorf("TUIRefusal(not found) = %q", msg)
	}

	// The unchecked list and the activity lines.
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	lines := text.TUIUpdatesUnchecked([]app.UncheckedSkill{
		{Name: "a", Reason: app.UncheckedCheckFailed, CheckedAt: now.Add(-time.Hour)},
		{Name: "b", Reason: app.UncheckedNoOrigin},
	}, now)
	if got := strings.Join(lines, "\n"); got != "These could not be checked:\n• a — check failed (1 hour ago)\n• b — cannot be checked (no source recorded)" {
		t.Errorf("TUIUpdatesUnchecked = %q", got)
	}
	entry := app.ActivityEntry{At: now.Add(-2 * time.Minute), V2: true, Action: domain.ActionApplied,
		Operation: app.OperationView{Action: string(app.ActionInstall)}}
	if got := text.TUIActivityLine(entry, now); got != "  • Installed — 2 minutes ago" {
		t.Errorf("TUIActivityLine = %q", got)
	}
}

func TestEnglishPlainActionsFeedHistoryLines(t *testing.T) {
	english(t)
	op := app.OperationView{Action: string(app.ActionRemove), Keys: []string{"tidy"}}
	if got := text.TUIOperationDid(domain.ActionApplied, op); got != "You removed tidy" {
		t.Errorf("TUIOperationDid = %q", got)
	}
	op.Undo = true
	if got := text.TUIOperationDid(domain.ActionApplied, op); got != "You undid «remove» of tidy" {
		t.Errorf("TUIOperationDid(undo) = %q", got)
	}
	if got := text.TUIUpdateDid(domain.ActionApplied, "tidy"); got != "You updated tidy" {
		t.Errorf("TUIUpdateDid = %q", got)
	}
	if got := text.TUIOffOnly(app.ActionRemove); !strings.Contains(got, "«remove»") || !strings.Contains(got, "«Disable for real» [o]") {
		t.Errorf("TUIOffOnly = %q", got)
	}
}

// A text that has a placeholder keeps the same placeholders in both languages:
// formatting the English template with the Spanish arguments must not print
// a verb error.
func TestEnglishFormatTemplatesKeepTheirPlaceholders(t *testing.T) {
	english(t)
	for name, tpl := range map[string]string{
		"TUIThemesAutoDone":          text.TUIThemesAutoDone,
		"TUIThemesSavedDone":         text.TUIThemesSavedDone,
		"TUIExcludedBlocked":         text.TUIExcludedBlocked,
		"TUIDetailDescriptionFormat": text.TUIDetailDescriptionFormat,
	} {
		if got := fmt.Sprintf(tpl, "x"); strings.Contains(got, "%!") || !strings.Contains(got, "x") {
			t.Errorf("%s = %q formats to %q", name, tpl, got)
		}
	}
}

func TestSpanishTUITextsAreUnchangedAfterEnglish(t *testing.T) {
	text.UseLanguage("en")
	text.UseLanguage("es")
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name, got, want string
	}{
		{"global help", text.TUIHelpGlobal,
			"En todas: 1-4 pestañas • tab siguiente • shift+tab anterior • h historial • c ajustes • z deshacer lo último • r revisar ahora • ? ayuda • q salir"},
		{"tabs", strings.Join([]string{text.TUITabSkills, text.TUITabUpdates, text.TUITabInstall, text.TUITabHealth}, "|"),
			"1 Skills|2 Actualizar|3 Instalar|4 Salud"},
		{"catalog footer", text.TUICatalogFooter,
			"/ buscar • t tema • o escribir origen • u recargar catálogo • esc cancelar • ? ayuda • q salir"},
		{"install help of the catalog", text.TUIHelpInstallCatalog,
			"3 Instalar: / buscar • t tema • o escribir origen • u recargar catálogo • enter instalar • esc cancelar"},
		{"keys derived from other texts", text.TUIKeysSkillDetailCompare, "v ver SKILL.md • enter/esc volver • m comparar"},
		{"installed mark", text.TUICatalogInstalled, "instalada"},
		{"skills summary", text.TUISkillsSummary(text.SkillCounts{Total: 12, Active: 9, Disabled: 3, Updates: 2, Problems: 1, Ignored: 4}),
			"12 skills · 9 activas · 3 desactivadas · 2 con actualización · 1 con problemas · 4 ignoradas"},
		{"list title", text.TUISkillsListTitle("Codex", text.FilterActive, 5), "Qué ve Codex · activas (5)"},
		{"join names", text.JoinNames([]string{"a", "b", "c"}), "a, b y c"},
		{"ago", text.TUIAgo(now.Add(-3*time.Hour), now), "hace 3 horas"},
		{"ago, one day", text.TUIAgo(now.Add(-24*time.Hour), now), "hace 1 día"},
		{"ago, a date", text.TUIAgo(now.Add(-60*24*time.Hour), now), "el 2026-09-23"},
		{"risk", text.RiskMedium.String(), "▲ medio"},
		{"finding group", text.TUIFindingGroup("broken_link", 2),
			"2 enlaces rotos: agentes que apuntan a una skill que ya no existe. Arreglo sugerido: borrar el enlace."},
		{"health count", text.TUIHealthCount(4), "4 hallazgos"},
		{"install step", text.TUIInstallStep(3), "Paso 3 de 4: elige los agentes"},
		{"document hint", text.TUIDocumentScrollHint(1, 20, 90), "Líneas 1–20 de 90 • ↑/↓ desplazar • esc volver"},
	}
	for _, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
	msg, _ := text.TUIRefusal(&app.RefusalError{Kind: app.ErrOperationPending, Err: app.ErrOperationPending}, app.Request{})
	if msg != "hay una operación sin terminar; pulsa ctrl+r o f5 (o vuelve a abrir skillhub) para recuperarla antes de continuar" {
		t.Errorf("TUIRefusal = %q", msg)
	}
}
