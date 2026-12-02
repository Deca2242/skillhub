package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
)

// TestA1PlanApplyQuitGuard pins that confirming a v2 plan (install, disable,
// remove, undo...) blocks quitting until its result arrives, whatever that
// result is.
func TestA1PlanApplyQuitGuard(t *testing.T) {
	ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	q := tea.KeyPressMsg{Code: 'q'}
	const wait = "Hay una operación en curso; espera a que termine para salir."
	disable := app.Request{Action: app.ActionDisable}
	for _, tt := range []struct {
		name   string
		key    tea.KeyPressMsg
		result func(id int) appliedMsg
	}{
		{"enter then success", tea.KeyPressMsg{Code: tea.KeyEnter}, func(id int) appliedMsg {
			return appliedMsg{id: id, req: disable, res: app.Result{SnapshotID: "snap"}}
		}},
		{"y then error", tea.KeyPressMsg{Code: 'y'}, func(id int) appliedMsg {
			return appliedMsg{id: id, req: disable, err: errors.New("boom")}
		}},
		{"s then canceled", tea.KeyPressMsg{Code: 's'}, func(id int) appliedMsg {
			return appliedMsg{id: id, req: disable, err: context.Canceled}
		}},
		{"y then plan changed while fresh", tea.KeyPressMsg{Code: 'y'}, func(id int) appliedMsg {
			return appliedMsg{id: id, req: disable, err: app.ErrPlanChanged,
				res: app.Result{Proposal: app.Proposal{PlanID: "p2", Request: disable}}}
		}},
		{"y then stale result", tea.KeyPressMsg{Code: 'y'}, func(int) appliedMsg {
			return appliedMsg{id: -1, req: disable, err: app.ErrPlanChanged,
				res: app.Result{Proposal: app.Proposal{PlanID: "p2"}}}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := newA1QuitModel(t, false, nil)
			m.showPlan(app.Proposal{PlanID: "p1", Request: app.Request{Action: app.ActionDisable, Key: "alpha"}})
			_, apply := m.Update(tt.key)
			if apply == nil || m.writesInFlight != 1 {
				t.Fatalf("plan confirm: cmd=%t writesInFlight=%d; want a command and 1", apply != nil, m.writesInFlight)
			}
			id := m.v2.asked.id
			for _, k := range []tea.KeyPressMsg{ctrlC, q} {
				if _, cmd := m.Update(k); cmd != nil {
					t.Fatalf("%s during plan apply returned %T; want nil", k, cmd())
				}
				if v := ansi.Strip(m.View().Content); !strings.Contains(v, wait) {
					t.Fatalf("view after %s lacks %q:\n%s", k, wait, v)
				}
			}
			m.Update(tt.result(id))
			if m.writesInFlight != 0 {
				t.Fatalf("writesInFlight after result = %d; want 0", m.writesInFlight)
			}
			_, quit := m.Update(ctrlC)
			assertA1Quit(t, quit)
		})
	}
}
