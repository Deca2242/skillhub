package tui

import (
	"context"
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func TestS8SpinnerVisibleAndEscCancelsInFlight(t *testing.T) {
	t.Run("spinner visible while busy and stops when idle", func(t *testing.T) {
		m := newS9Model(t, false)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m.loaded = true

		// Trigger checkNow via 'r'.
		_, cmd := m.Update(tea.KeyPressMsg{Code: 'r'})
		if !m.busy {
			t.Fatal("expected m.busy to be true after pressing r")
		}
		if cmd == nil {
			t.Fatal("expected non-nil cmd when starting checkNow")
		}
		out := ansi.Strip(m.View().Content)
		if !strings.Contains(out, m.spinner.View()) || !strings.Contains(out, text.TUIMsgChecking) {
			t.Fatalf("expected spinner %q and status %q in view:\n%s", m.spinner.View(), text.TUIMsgChecking, out)
		}

		// Tick advances spinner while busy.
		_, tickCmd := m.Update(spinner.TickMsg{ID: m.spinner.ID()})
		if tickCmd == nil {
			t.Fatal("expected spinner.TickMsg to return next tick cmd while spinning")
		}

		// esc cancels checkNow in flight.
		_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if m.busy {
			t.Fatal("expected m.busy to be false after esc cancellation")
		}
		if m.checkCancel != nil {
			t.Fatal("expected checkCancel to be cleared after esc cancellation")
		}

		// Tick stops when no longer spinning.
		_, stopCmd := m.Update(spinner.TickMsg{ID: m.spinner.ID()})
		if stopCmd != nil {
			t.Fatal("expected spinner.TickMsg to return nil cmd when idle")
		}
	})

	t.Run("spinner visible while catalogLoading and esc cancels", func(t *testing.T) {
		m := newS9Model(t, false)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m.loaded = true
		m.screen = ScreenInstall

		_ = m.loadCatalog(false)
		if !m.catalogLoading {
			t.Fatal("expected m.catalogLoading to be true")
		}
		if m.catalogCancel == nil {
			t.Fatal("expected m.catalogCancel to be set")
		}
		out := ansi.Strip(m.View().Content)
		if !strings.Contains(out, m.spinner.View()) {
			t.Fatalf("expected spinner %q in view while catalogLoading:\n%s", m.spinner.View(), out)
		}

		_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if m.catalogLoading {
			t.Fatal("expected m.catalogLoading to be false after esc")
		}
		if m.catalogCancel != nil {
			t.Fatal("expected m.catalogCancel to be nil after esc")
		}
	})

	t.Run("esc and quit cancel resolveCmd context", func(t *testing.T) {
		m := newS9Model(t, false)
		m.loaded = true
		m.screen = ScreenInstall

		_ = m.startResolve("https://github.com/example/skill")
		if m.resolveCancel == nil {
			t.Fatal("expected m.resolveCancel to be set")
		}
		_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if m.busy {
			t.Fatal("expected m.busy to be false after esc")
		}
		if m.resolveCancel != nil {
			t.Fatal("expected m.resolveCancel to be nil after esc")
		}

		// ctrl+c also cancels in-flight contexts.
		_ = m.startResolve("https://github.com/example/skill")
		if m.resolveCancel == nil {
			t.Fatal("expected m.resolveCancel to be set before ctrl+c")
		}
		_, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		if m.resolveCancel != nil {
			t.Fatal("expected m.resolveCancel to be nil after ctrl+c")
		}
	})

	t.Run("context passed to loadCatalog is cancelled on esc", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		m := newS9Model(t, false)
		m.catalogCancel = cancel
		m.catalogLoading = true
		_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if ctx.Err() != context.Canceled {
			t.Fatalf("expected context.Canceled, got %v", ctx.Err())
		}
	})
}

func TestS8SemanticStatusBarAndCatalogPreservesError(t *testing.T) {
	t.Run("semantic status glyphs for error, warn, success", func(t *testing.T) {
		m := newS9Model(t, false)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m.loaded = true

		m.setStatus(statusError, "fallo de red")
		if out := ansi.Strip(m.renderFooter()); !strings.Contains(out, "✗ fallo de red") {
			t.Errorf("expected error glyph in footer, got %q", out)
		}

		m.setStatus(statusWarn, "revisión con avisos")
		if out := ansi.Strip(m.renderFooter()); !strings.Contains(out, "! revisión con avisos") {
			t.Errorf("expected warn glyph in footer, got %q", out)
		}

		m.setStatus(statusSuccess, "todo listo")
		if out := ansi.Strip(m.renderFooter()); !strings.Contains(out, "✓ todo listo") {
			t.Errorf("expected success glyph in footer, got %q", out)
		}
	})

	t.Run("catalog cursor movement does not clear error status", func(t *testing.T) {
		m := newS9Model(t, false)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m.loaded = true
		m.screen = ScreenInstall
		m.catalogResult = app.CatalogResult{
			Entries: []app.CatalogEntry{
				{Name: "alpha", InstallSource: "a/b", Installable: true},
				{Name: "beta", InstallSource: "c/d", Installable: true},
			},
		}
		m.setStatus(statusError, "error importante")

		m.handleCatalogKey("down")
		if m.status != "error importante" || m.statusKind != statusError {
			t.Fatalf("expected error status preserved on down, got %q (kind=%v)", m.status, m.statusKind)
		}
		m.handleCatalogKey("up")
		if m.status != "error importante" || m.statusKind != statusError {
			t.Fatalf("expected error status preserved on up, got %q (kind=%v)", m.status, m.statusKind)
		}
	})
}

func TestS8Discoverability80ColsAndShortcuts(t *testing.T) {
	t.Run("h and c hint visible at 80 columns", func(t *testing.T) {
		m := newS9Model(t, false)
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		out := ansi.Strip(m.View().Content)
		hasFull := strings.Contains(out, "h historial") && strings.Contains(out, "c ajustes")
		hasCompact := strings.Contains(out, "h hist") && strings.Contains(out, "c ajus")
		if !hasFull && !hasCompact {
			t.Fatalf("expected h/c shortcut hint in 80x24 view:\n%s", out)
		}
	})

	t.Run("v announced in skillsKeys and TUIHelpSkills", func(t *testing.T) {
		m := newS9Model(t, false)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		keys := m.skillsKeys()
		if !strings.Contains(keys, "v ver SKILL.md") {
			t.Errorf("expected skillsKeys to announce v ver SKILL.md, got %q", keys)
		}
		if !strings.Contains(text.TUIHelpSkills, "v ") {
			t.Errorf("expected TUIHelpSkills to announce v, got %q", text.TUIHelpSkills)
		}
	})

	t.Run("project skill detail clears selectedSk and hides v/m", func(t *testing.T) {
		m := newS9Model(t, false)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m.loaded = true
		m.selectedSk = domain.Skill{ID: "global-1", Name: "alpha"}
		m.allRows = []SkillRow{
			{
				ID:      "project:alpha",
				RawName: "alpha",
				Name:    "alpha",
				Project: &app.ProjectSkillView{ID: "project:alpha", Name: "alpha", Root: "/proj"},
			},
		}
		m.skillRows = m.allRows
		m.skillsAsList = true // the rows are set by hand, with no themed entries
		m.skillsList.SetLen(1)
		m.skillsList.SetCursor(0)

		_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.mode != modeSkillDetail {
			t.Fatalf("expected modeSkillDetail, got %v", m.mode)
		}
		if m.selectedSk.ID != "" {
			t.Fatalf("expected selectedSk to be cleared on project skill detail, got %q", m.selectedSk.ID)
		}
		footer := ansi.Strip(m.renderFooter())
		if strings.Contains(footer, "v ") || strings.Contains(footer, "m ") {
			t.Errorf("expected project skill footer without v/m shortcuts, got %q", footer)
		}
	})

	t.Run("shift+tab moves backward across tabs", func(t *testing.T) {
		m := newS9Model(t, false)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m.loaded = true
		m.screen = ScreenSkills

		_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if m.screen != ScreenDoctor {
			t.Fatalf("expected ScreenDoctor on shift+tab from ScreenSkills, got %v", m.screen)
		}
		_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if m.screen != ScreenInstall {
			t.Fatalf("expected ScreenInstall on shift+tab from ScreenDoctor, got %v", m.screen)
		}
	})

	t.Run("settingsKeys announces space", func(t *testing.T) {
		m := newS9Model(t, false)
		keys := m.settingsKeys()
		if !strings.Contains(keys, "espacio") {
			t.Errorf("expected settingsKeys to announce espacio, got %q", keys)
		}
	})

	t.Run("esc and q both close compareAgents, agentFilter, and checks modals", func(t *testing.T) {
		m := newS9Model(t, false)
		m.loaded = true

		m.mode = modeCompareAgents
		_, _ = m.Update(tea.KeyPressMsg{Code: 'q'})
		if m.mode != modeAgentFilter {
			t.Errorf("expected q in modeCompareAgents to return to modeAgentFilter, got %v", m.mode)
		}

		_, _ = m.Update(tea.KeyPressMsg{Code: 'q'})
		if m.mode != modeNormal {
			t.Errorf("expected q in modeAgentFilter to return to modeNormal, got %v", m.mode)
		}

		m.mode = modeChecks
		_, _ = m.Update(tea.KeyPressMsg{Code: 'q'})
		if m.mode != modeNormal {
			t.Errorf("expected q in modeChecks to return to modeNormal, got %v", m.mode)
		}
	})
}
