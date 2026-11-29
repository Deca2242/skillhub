package text

import (
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func TestS9UTF8CapitalizationAndLowering(t *testing.T) {
	t.Run("upperFirst preserves multibyte UTF-8 runes", func(t *testing.T) {
		cases := []struct {
			name string
			in   string
			want string
		}{
			{name: "empty", in: "", want: ""},
			{name: "ascii", in: "cambia algo", want: "Cambia algo"},
			{name: "acute a", in: "área de prueba", want: "Área de prueba"},
			{name: "tilde n", in: "ñandú veloz", want: "Ñandú veloz"},
			{name: "inverted question", in: "¿qué pasó?", want: "¿qué pasó?"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := upperFirst(tc.in); got != tc.want {
					t.Errorf("upperFirst(%q) = %q, want %q", tc.in, got, tc.want)
				}
			})
		}
	})

	t.Run("activity and operation labels lowercase multibyte UTF-8 first rune safely", func(t *testing.T) {
		const testKey = "test_s9_utf8"
		prev, had := plainRepairs[testKey]
		t.Cleanup(func() {
			if had {
				plainRepairs[testKey] = prev
			} else {
				delete(plainRepairs, testKey)
			}
		})

		cases := []struct {
			name    string
			repair  string
			wantSub string
		}{
			{name: "acute A", repair: "Árbol dañado", wantSub: "árbol dañado"},
			{name: "tilde N", repair: "Ñandú suelto", wantSub: "ñandú suelto"},
			{name: "inverted question", repair: "¿Qué enlace?", wantSub: "¿Qué enlace?"},
		}
		now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				plainRepairs[testKey] = tc.repair

				if got := activityActionLabel(testKey); got != tc.wantSub {
					t.Errorf("activityActionLabel = %q, want %q", got, tc.wantSub)
				}
				act := TUIActivityLine(app.ActivityEntry{
					At:        now,
					Action:    domain.ActionApplied,
					V2:        true,
					Operation: app.OperationView{Action: testKey},
				}, now)
				if !strings.Contains(act, "Reparada: "+tc.wantSub) {
					t.Errorf("TUIActivityLine = %q, want substring %q", act, "Reparada: "+tc.wantSub)
				}

				opUndo := TUIOperationDid(domain.ActionUndone, app.OperationView{Action: testKey, Undo: true})
				if !strings.Contains(opUndo, "«"+tc.wantSub+"»") {
					t.Errorf("TUIOperationDid(undo) = %q, want substring %q", opUndo, "«"+tc.wantSub+"»")
				}

				opDo := TUIOperationDid(domain.ActionApplied, app.OperationView{Action: testKey})
				if !strings.Contains(opDo, "Reparaste: "+tc.wantSub) {
					t.Errorf("TUIOperationDid(apply) = %q, want substring %q", opDo, "Reparaste: "+tc.wantSub)
				}
			})
		}
	})
}
