package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

// cleanCapsErr strips internal target prefixes such as "lock:" from error text
// shown in the TUI capability blocks while preserving the underlying reason.
func cleanCapsErr(target string, err error) error {
	if err == nil {
		return nil
	}
	name := targetName(target)
	if name == "" || target == name {
		return err
	}
	msg := err.Error()
	if !strings.Contains(msg, target) {
		return err
	}
	return errors.New(strings.ReplaceAll(msg, target, name))
}

type applyAllCapEntry struct {
	target string
	caps   *app.ReviewCapabilities
	err    error
}

type applyAllCapsLoadedMsg struct {
	id      int
	entries []applyAllCapEntry
}

func (m *Model) freshApplyAll(id int) bool {
	return id == m.applyAllAsked.id && m.screen == m.applyAllAsked.screen && m.mode == m.applyAllAsked.mode
}

func (m *Model) loadApplyAllCaps(plan ApplyAllPlan) tea.Cmd {
	m.applyAllSeq++
	m.applyAllAsked = asked{id: m.applyAllSeq, screen: m.screen, mode: m.mode}
	m.applyAllCaps = nil
	m.applyAllCapsLoading = true
	return loadApplyAllCapsCmd(m.app, plan, m.applyAllSeq)
}

func loadApplyAllCapsCmd(a *app.App, plan ApplyAllPlan, id int) tea.Cmd {
	rows := slices.Clone(plan.Included)
	return func() tea.Msg {
		entries := make([]applyAllCapEntry, 0, len(rows))
		for _, r := range rows {
			rc, err := a.CapabilitiesForReview(context.Background(), r.CandidateID)
			e := applyAllCapEntry{target: r.Target, err: err}
			if err == nil {
				e.caps = &rc
			}
			entries = append(entries, e)
		}
		return applyAllCapsLoadedMsg{id: id, entries: entries}
	}
}

func (m *Model) handleApplyAllCapsLoaded(msg applyAllCapsLoadedMsg) {
	if msg.id == m.applyAllAsked.id {
		m.applyAllCapsLoading = false
	}
	if !m.freshApplyAll(msg.id) {
		if !m.busy {
			m.dropStale()
		}
		return
	}
	m.applyAllCaps = msg.entries
	m.layoutApplyAll()
	m.applyAllView.GotoTop()
}

func (m *Model) clearApplyAllCaps() {
	m.applyAllCaps = nil
	m.applyAllCapsLoading = false
	m.applyAllAsked = asked{}
}

// styleCapLines wraps pre-escaped capability lines to width using fitLines
// (never splitting wide characters) and applies theme-aware styles after
// wrapping. Every tag remains plain text so the output is clear under NO_COLOR.
func (m *Model) styleCapLines(lines []string, width int) string {
	if len(lines) == 0 {
		return ""
	}
	w := max(1, width)
	last := len(lines) - 1
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		st, styled := m.capLineStyle(i, last, line)
		wrapped := fitLines(line, w)
		if len(wrapped) == 0 {
			out = append(out, "")
			continue
		}
		for j, wl := range wrapped {
			if styled && (i == 0 || i == last || j == 0) {
				out = append(out, st.Render(wl))
				continue
			}
			out = append(out, wl)
		}
	}
	return strings.Join(out, "\n")
}

func (m *Model) capLineStyle(idx, last int, line string) (lipgloss.Style, bool) {
	if idx == 0 {
		return m.styles.title, true
	}
	if idx == last && last > 0 {
		return m.styles.muted, true
	}
	switch text.CapabilityLineTag(line) {
	case text.CapTagAppeared, text.CapTagChanged:
		return m.styles.warnText, true
	case text.CapTagUnread:
		return m.styles.errorText, true
	case text.CapTagDisappeared:
		return m.styles.muted, true
	case text.CapTagKept, text.CapTagBrings:
		return m.styles.infoText, true
	default:
		return m.styles.plain, false
	}
}

func (m *Model) formatUpdateCapsBlock(target string, caps *app.ReviewCapabilities, capsErr error, width int) string {
	name := targetName(target)
	switch {
	case capsErr != nil:
		return m.styleCapLines(text.CapabilitiesErrorLines(name, cleanCapsErr(target, capsErr)), width)
	case caps != nil:
		c := *caps
		c.Target = targetName(caps.Target)
		return m.styleCapLines(text.CapabilityReviewLines(c), width)
	default:
		return ""
	}
}

func (m *Model) formatInstallCapsBlock(profiles []app.SkillProfile, capsErr error, loaded bool, width int) string {
	if !loaded {
		return ""
	}
	if capsErr != nil {
		return m.styleCapLines(text.InstallCapabilitiesErrorLines(capsErr), width)
	}
	return m.styleCapLines(text.InstallCapabilityLines(profiles), width)
}

func (m *Model) formatApplyAllCapsBlock(entries []applyAllCapEntry, loading bool, width int) string {
	w := max(1, width)
	if loading {
		return strings.Join(fitLines(text.TUICapabilitiesLoading, w), "\n")
	}
	if len(entries) == 0 {
		return ""
	}
	var out []string
	for _, wl := range fitLines(text.TUICapabilitiesAllTitle, w) {
		out = append(out, m.styles.title.Render(wl))
	}
	for _, e := range entries {
		var raw string
		isErr := false
		switch {
		case e.err != nil:
			raw = text.CapabilitySummaryErrorLine(targetName(e.target), cleanCapsErr(e.target, e.err))
			isErr = true
		case e.caps != nil:
			c := *e.caps
			c.Target = targetName(e.caps.Target)
			raw = text.CapabilitySummaryLine(c)
		default:
			continue
		}
		for _, wl := range fitLines(raw, w) {
			if isErr {
				out = append(out, m.styles.errorText.Render(wl))
			} else {
				out = append(out, wl)
			}
		}
	}
	return strings.Join(out, "\n")
}
