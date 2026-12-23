package text

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
)

const (
	capMaxWidth   = 80
	capMaxTargets = 5
	capTagWidth   = 10
	capIndent     = "  "
	capEvCol      = 48
	capMaxEvWidth = 30
)

// Spanish capability names and tags shared by the CLI and the TUI (S1,
// docs/design-v4.md section 1.4). Every line with third-party text is escaped
// with SafeLine and capped at 80 visible columns.
var capabilityNames = map[app.Capability]string{
	app.CapNetwork:        "Usa la red",
	app.CapCommands:       "Ejecuta comandos",
	app.CapScripts:        "Scripts",
	app.CapExecutables:    "Archivos ejecutables",
	app.CapSensitivePaths: "Rutas sensibles",
	app.CapCredentials:    "Credenciales",
	app.CapTools:          "Herramientas permitidas",
	app.CapInstructions:   "Instrucciones sensibles",
}

var (
	capTagAppeared    = "APARECE"
	capTagKept        = "SIGUE"
	capTagChanged     = "CAMBIÓ"
	capTagDisappeared = "DESAPARECE"
	capTagUnread      = "SIN LEER"
	capTagBrings      = "TRAE"

	capReviewTitlePrefix = "Qué cambia en el comportamiento: "
	capInstallTitle      = "Qué trae esta skill"
	capLocalEditsNotice  = "Ediciones locales: se compara lo instalado con lo que quedará."
	capOutsideTitle      = "  Fuera de las carpetas de skills:"
	capNoChanges         = "Sin cambios detectados en las capacidades. Eso no significa que sea segura: lee el diff."
	capInstallNone       = "Sin capacidades detectadas. Eso no significa que sea segura: lee el diff."
	capFooter            = "Sale de reglas sobre el texto; puede haber cosas que no detecte."
	capMentionsPrefix    = "  Menciona: "
	capSummaryNoChanges  = "sin cambios detectados (lee el diff)"
)

// CapabilityName returns the localized label for a capability.
func CapabilityName(c app.Capability) string { return lookup(capabilityNames, c) }

// CapabilityBlock joins formatted capability lines for CLI output.
func CapabilityBlock(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// CapabilityReviewLines formats a pending update's behavioral comparison.
// Every returned line is already escaped for terminal output and capped at 80
// visible columns (except the exact static no-changes sentence from section 1.4).
func CapabilityReviewLines(rc app.ReviewCapabilities) []string {
	lines := []string{fitCapWidth(capReviewTitlePrefix+SafeLine(rc.Target), capMaxWidth)}
	if rc.LocallyModified {
		lines = append(lines, capLocalEditsNotice)
	}

	hasOutside := rc.Outside != nil && !rc.Outside.Empty()
	switch {
	case len(rc.Skills) == 0 && !hasOutside:
		lines = append(lines, capNoChanges)
	case len(rc.Skills) == 1 && !hasOutside:
		lines = append(lines, formatComparison(rc.Skills[0].Comparison)...)
	default:
		for _, sk := range rc.Skills {
			label := sk.Folder
			if label == "" {
				label = sk.ID
			}
			lines = append(lines, fitCapWidth(capIndent+tr("Skill: ", "Skill: ")+SafeLine(label), capMaxWidth))
			lines = append(lines, formatComparison(sk.Comparison)...)
		}
		if hasOutside {
			lines = append(lines, capOutsideTitle)
			lines = append(lines, formatComparison(*rc.Outside)...)
		}
	}

	lines = append(lines, capFooter)
	return lines
}

// CapabilitiesErrorLines reports that capability analysis failed without ever
// presenting the review as having no changes.
func CapabilitiesErrorLines(target string, err error) []string {
	reason := ""
	if err != nil {
		reason = SafeLine(err.Error())
	}
	body := tr("No se pudo analizar: ", "Could not analyze: ") + reason
	return []string{
		fitCapWidth(capReviewTitlePrefix+SafeLine(target), capMaxWidth),
		formatCapLine(capTagPrefix(capTagUnread), body, ""),
		capFooter,
	}
}

// InstallCapabilityLines formats the behavioral profile ("what it brings") for
// a prepared install revision.
func InstallCapabilityLines(profiles []app.SkillProfile) []string {
	lines := []string{capInstallTitle}
	if len(profiles) == 0 {
		lines = append(lines, capInstallNone, capFooter)
		return lines
	}
	multi := len(profiles) > 1
	for _, p := range profiles {
		if multi {
			label := p.Folder
			if label == "" {
				label = p.ID
			}
			lines = append(lines, fitCapWidth(capIndent+tr("Skill: ", "Skill: ")+SafeLine(label), capMaxWidth))
		}
		lines = append(lines, formatProfile(p)...)
	}
	lines = append(lines, capFooter)
	return lines
}

// InstallCapabilitiesErrorLines reports that install capability analysis
// failed without ever presenting the skill as having no capabilities.
func InstallCapabilitiesErrorLines(err error) []string {
	reason := ""
	if err != nil {
		reason = SafeLine(err.Error())
	}
	body := tr("No se pudo analizar: ", "Could not analyze: ") + reason
	return []string{
		capInstallTitle,
		formatCapLine(capTagPrefix(capTagUnread), body, ""),
		capFooter,
	}
}

// CapabilitySummaryLine formats a single summary line for "updates apply --all"
// highlighting what appears in this skill.
func CapabilitySummaryLine(rc app.ReviewCapabilities) string {
	target := SafeLine(rc.Target)
	var appeared []app.CapabilityItem
	var changedCount, removedCount, unreadCount int

	collect := func(c app.CapabilityComparison) {
		for _, ch := range c.Changes {
			appeared = append(appeared, ch.New...)
			changedCount += len(ch.Changed)
			removedCount += len(ch.Removed)
		}
		unreadCount += len(unionStrings(c.UnanalyzedAdded, c.UnanalyzedKept))
	}
	for _, sk := range rc.Skills {
		collect(sk.Comparison)
	}
	if rc.Outside != nil {
		collect(*rc.Outside)
	}

	prefix := capIndent + target + ": "
	if len(appeared) == 0 && changedCount == 0 && removedCount == 0 && unreadCount == 0 {
		return fitCapWidth(prefix+capSummaryNoChanges, capMaxWidth)
	}

	var parts []string
	if len(appeared) > 0 {
		var items []string
		limit := min(len(appeared), capMaxTargets)
		for _, it := range appeared[:limit] {
			items = append(items, summaryItem(it))
		}
		desc := capTagAppeared + " " + strings.Join(items, ", ")
		if rem := len(appeared) - limit; rem > 0 {
			desc += fmt.Sprintf(tr(" … +%d", " … +%d"), rem)
		}
		parts = append(parts, desc)
	}
	if changedCount > 0 {
		parts = append(parts, fmt.Sprintf("%s (%d)", capTagChanged, changedCount))
	}
	if removedCount > 0 {
		parts = append(parts, fmt.Sprintf("%s (%d)", capTagDisappeared, removedCount))
	}
	if unreadCount > 0 {
		parts = append(parts, fmt.Sprintf("%s (%d)", capTagUnread, unreadCount))
	}
	return fitCapWidth(prefix+strings.Join(parts, "; "), capMaxWidth)
}

// CapabilitySummaryErrorLine formats a single summary line for
// "updates apply --all" when capability analysis failed.
func CapabilitySummaryErrorLine(target string, err error) string {
	reason := ""
	if err != nil {
		reason = SafeLine(err.Error())
	}
	return fitCapWidth(capIndent+SafeLine(target)+": "+tr("no se pudo analizar: ", "could not analyze: ")+reason, capMaxWidth)
}

func formatComparison(comp app.CapabilityComparison) []string {
	var lines []string
	hasRealChange := false

	for _, ch := range comp.Changes {
		// Pure kept capabilities with no new, removed, or changed targets stay hidden.
		if len(ch.New) == 0 && len(ch.Removed) == 0 && len(ch.Changed) == 0 {
			continue
		}
		hasRealChange = true
		lines = append(lines, formatChange(ch)...)
	}

	unread := unionStrings(comp.UnanalyzedAdded, comp.UnanalyzedKept)
	if len(unread) > 0 {
		lines = append(lines, formatUnread(unread, true)...)
	}
	if len(comp.Mentions) > 0 {
		lines = append(lines, formatMentions(comp.Mentions, true))
	}
	if !hasRealChange {
		lines = append([]string{capNoChanges}, lines...)
	}
	return lines
}

func formatChange(ch app.CapabilityChange) []string {
	capName := CapabilityName(ch.Capability)
	isFile := ch.Capability == app.CapScripts || ch.Capability == app.CapExecutables

	// Pure appeared or pure disappeared.
	if len(ch.Kept) == 0 && len(ch.Changed) == 0 {
		if len(ch.New) > 0 && len(ch.Removed) == 0 {
			return formatItemGroup(capTagAppeared, capName, ch.New, isFile, true)
		}
		if len(ch.Removed) > 0 && len(ch.New) == 0 {
			return formatItemGroup(capTagDisappeared, capName, ch.Removed, isFile, true)
		}
	}

	// Never drop any slice regardless of ch.State: Changed, New, and Removed
	// are each rendered whenever non-empty.
	var lines []string
	if len(ch.Changed) > 0 {
		lines = append(lines, formatItemGroup(capTagChanged, capName, ch.Changed, isFile, true)...)
		if len(ch.New) > 0 {
			lines = append(lines, formatItemGroup(capTagAppeared, capName, ch.New, isFile, true)...)
		}
		if len(ch.Removed) > 0 {
			lines = append(lines, formatItemGroup(capTagDisappeared, capName, ch.Removed, isFile, true)...)
		}
		return lines
	}

	if len(ch.Kept) > 0 {
		if len(ch.New) > 0 {
			header := capName + ". " + newTargetLabel(len(ch.New))
			lines = append(lines, formatSubList(capTagKept, header, ch.New, isFile, true)...)
		}
		if len(ch.Removed) > 0 {
			header := capName + ". " + removedTargetLabel(len(ch.Removed))
			lines = append(lines, formatSubList(capTagKept, header, ch.Removed, isFile, true)...)
		}
		return lines
	}

	// Empty Kept, empty Changed, both New and Removed present: show both explicitly.
	if len(ch.New) > 0 {
		lines = append(lines, formatItemGroup(capTagAppeared, capName, ch.New, isFile, true)...)
	}
	if len(ch.Removed) > 0 {
		lines = append(lines, formatItemGroup(capTagDisappeared, capName, ch.Removed, isFile, true)...)
	}
	return lines
}

func formatProfile(p app.SkillProfile) []string {
	var lines []string
	if len(p.Items) > 0 {
		grouped := make(map[app.Capability][]app.CapabilityItem)
		var order []app.Capability
		for _, it := range p.Items {
			if _, ok := grouped[it.Capability]; !ok {
				order = append(order, it.Capability)
			}
			grouped[it.Capability] = append(grouped[it.Capability], it)
		}
		for _, c := range order {
			isFile := c == app.CapScripts || c == app.CapExecutables
			lines = append(lines, formatItemGroup(capTagBrings, CapabilityName(c), grouped[c], isFile, false)...)
		}
	}
	if len(p.Unanalyzed) > 0 {
		lines = append(lines, formatUnread(p.Unanalyzed, false)...)
	}
	if len(p.Mentions) > 0 {
		lines = append(lines, formatMentions(p.Mentions, false))
	}
	if len(p.Items) == 0 {
		lines = append([]string{capInstallNone}, lines...)
	}
	return lines
}

func formatItemGroup(tag, capName string, items []app.CapabilityItem, isFile, jsonHint bool) []string {
	prefix := capTagPrefix(tag)
	if len(items) == 1 {
		it := items[0]
		ev := formatEvidence(it.Evidence)
		body := capName
		if it.Target != "" && !(isFile && sameEvidencePath(it.Target, it.Evidence)) {
			body += ": " + SafeLine(it.Target)
		}
		return []string{formatCapLine(prefix, body, ev)}
	}
	return formatSubList(tag, capName, items, isFile, jsonHint)
}

func formatSubList(tag, header string, items []app.CapabilityItem, isFile, jsonHint bool) []string {
	lines := []string{formatCapLine(capTagPrefix(tag), header, "")}
	cont := capContinuation()
	limit := min(len(items), capMaxTargets)
	for _, it := range items[:limit] {
		ev := formatEvidence(it.Evidence)
		target := SafeLine(it.Target)
		if isFile && sameEvidencePath(it.Target, it.Evidence) && ev != "" {
			lines = append(lines, formatCapLine(cont, ev, ""))
			continue
		}
		lines = append(lines, formatCapLine(cont, target, ev))
	}
	if rem := len(items) - limit; rem > 0 {
		lines = append(lines, fitCapWidth(cont+moreTargetsText(rem, jsonHint), capMaxWidth))
	}
	return lines
}

func formatUnread(paths []string, jsonHint bool) []string {
	prefix := capTagPrefix(capTagUnread)
	if len(paths) == 1 {
		body := tr("1 archivo no se pudo analizar", "1 file could not be analyzed")
		return []string{formatCapLine(prefix, body, SafeLine(paths[0]))}
	}
	header := fmt.Sprintf(tr("%d archivos no se pudieron analizar", "%d files could not be analyzed"), len(paths))
	lines := []string{formatCapLine(prefix, header, "")}
	cont := capContinuation()
	limit := min(len(paths), capMaxTargets)
	for _, p := range paths[:limit] {
		lines = append(lines, fitCapWidth(cont+SafeLine(p), capMaxWidth))
	}
	if rem := len(paths) - limit; rem > 0 {
		lines = append(lines, fitCapWidth(cont+moreTargetsText(rem, jsonHint), capMaxWidth))
	}
	return lines
}

func formatMentions(items []app.CapabilityItem, jsonHint bool) string {
	seen := make(map[string]struct{}, len(items))
	targets := make([]string, 0, len(items))
	for _, it := range items {
		t := SafeLine(it.Target)
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		targets = append(targets, t)
	}
	if len(targets) == 0 {
		return ""
	}

	limit := min(len(targets), capMaxTargets)
	line := capMentionsPrefix + strings.Join(targets[:limit], ", ")
	if rem := len(targets) - limit; rem > 0 {
		suffix := moreMentionsText(rem, jsonHint)
		room := capMaxWidth - ansi.StringWidth(suffix)
		if ansi.StringWidth(line) > room {
			if room > ansi.StringWidth(capMentionsPrefix) {
				line = ansi.Truncate(line, room, "…")
			} else {
				return fitCapWidth(capMentionsPrefix+suffix, capMaxWidth)
			}
		}
		return fitCapWidth(line+suffix, capMaxWidth)
	}
	return fitCapWidth(line, capMaxWidth)
}

func formatEvidence(ev []app.CapabilityEvidence) string {
	if len(ev) == 0 {
		return ""
	}
	first := ev[0]
	p := SafeLine(first.Path)
	if first.Line > 0 {
		return fmt.Sprintf("%s:%d", p, first.Line)
	}
	return p
}

func sameEvidencePath(target string, ev []app.CapabilityEvidence) bool {
	if len(ev) == 0 {
		return false
	}
	return ev[0].Path == target
}

func newTargetLabel(n int) string {
	if n == 1 {
		return tr("Destino nuevo:", "New target:")
	}
	return tr("Destinos nuevos:", "New targets:")
}

func removedTargetLabel(n int) string {
	if n == 1 {
		return tr("Destino quitado:", "Removed target:")
	}
	return tr("Destinos quitados:", "Removed targets:")
}

func moreTargetsText(rem int, jsonHint bool) string {
	if jsonHint {
		return fmt.Sprintf(tr("… y %d más (--json para verlos todos)", "… and %d more (--json to see all)"), rem)
	}
	return fmt.Sprintf(tr("… y %d más (lee el diff para verlos todos)", "… and %d more (read the diff to see all)"), rem)
}

func moreMentionsText(rem int, jsonHint bool) string {
	if jsonHint {
		return fmt.Sprintf(tr(" … +%d (--json)", " … +%d (--json)"), rem)
	}
	return fmt.Sprintf(tr(" … +%d", " … +%d"), rem)
}

func summaryItem(it app.CapabilityItem) string {
	target := SafeLine(it.Target)
	if target == "" {
		return CapabilityName(it.Capability)
	}
	return CapabilityName(it.Capability) + ": " + target
}

func capTagPrefix(tag string) string {
	w := ansi.StringWidth(tag)
	pad := max(0, capTagWidth-w)
	return capIndent + tag + strings.Repeat(" ", pad) + " "
}

func capContinuation() string {
	return strings.Repeat(" ", len(capIndent)+capTagWidth+1)
}

func formatCapLine(prefix, body, evidence string) string {
	if evidence == "" {
		return fitCapWidth(prefix+body, capMaxWidth)
	}
	ev := fitCapWidth(evidence, capMaxEvWidth)
	evW := ansi.StringWidth(ev)
	prefixW := ansi.StringWidth(prefix)
	bodyW := ansi.StringWidth(body)

	// Align evidence at capEvCol when both body and evidence fit cleanly.
	if prefixW+bodyW+2 <= capEvCol && capEvCol+evW <= capMaxWidth {
		return prefix + body + strings.Repeat(" ", capEvCol-prefixW-bodyW) + ev
	}
	avail := capMaxWidth - prefixW - 2 - evW
	if avail < 1 {
		return fitCapWidth(prefix+body+"  "+ev, capMaxWidth)
	}
	if bodyW > avail {
		body = ansi.Truncate(body, avail, "…")
	}
	return prefix + body + "  " + ev
}

func fitCapWidth(s string, maxCols int) string {
	if ansi.StringWidth(s) <= maxCols {
		return s
	}
	return ansi.Truncate(s, maxCols, "…")
}

func unionStrings(a, b []string) []string {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(a)+len(b))
	for _, s := range a {
		if s != "" {
			seen[s] = struct{}{}
		}
	}
	for _, s := range b {
		if s != "" {
			seen[s] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}
