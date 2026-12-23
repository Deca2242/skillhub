package app_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/critical"
)

type settingsGate struct {
	enters atomic.Int32
	exits  atomic.Int32
	err    error
}

func (g *settingsGate) Enter() (func(), error) {
	g.enters.Add(1)
	if g.err != nil {
		return nil, g.err
	}
	return func() { g.exits.Add(1) }, nil
}

func TestSetSettingContextRespectsCriticalGate(t *testing.T) {
	t.Run("dry run does not enter gate", func(t *testing.T) {
		f := newFixture(t)
		gate := &settingsGate{}
		ctx := critical.With(t.Context(), gate)
		if _, err := f.app.SetSettingContext(ctx, app.KeyCheckInterval, "2h", true); err != nil {
			t.Fatalf("SetSettingContext dry run: %v", err)
		}
		if gate.enters.Load() != 0 {
			t.Errorf("gate entered %d times on dry run, want 0", gate.enters.Load())
		}
	})

	t.Run("invalid value does not enter gate", func(t *testing.T) {
		f := newFixture(t)
		gate := &settingsGate{}
		ctx := critical.With(t.Context(), gate)
		if _, err := f.app.SetSettingContext(ctx, app.KeyCheckInterval, "bad", false); !errors.Is(err, app.ErrInvalidSettingValue) {
			t.Fatalf("err = %v, want ErrInvalidSettingValue", err)
		}
		if gate.enters.Load() != 0 {
			t.Errorf("gate entered %d times on invalid value, want 0", gate.enters.Load())
		}
	})

	t.Run("canceled context refuses before writing", func(t *testing.T) {
		f := newFixture(t)
		gate := &settingsGate{}
		ctx, cancel := context.WithCancel(critical.With(t.Context(), gate))
		cancel()
		if _, err := f.app.SetSettingContext(ctx, app.KeyCheckInterval, "3h", false); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if gate.enters.Load() != 0 {
			t.Errorf("gate entered %d times, want 0", gate.enters.Load())
		}
		if s, _ := f.settings.Load(); s.CheckInterval == 3*time.Hour {
			t.Error("canceled SetSettingContext saved setting")
		}
	})

	t.Run("gate refusal leaves settings unchanged", func(t *testing.T) {
		f := newFixture(t)
		sentinel := errors.New("shutting down")
		gate := &settingsGate{err: sentinel}
		ctx := critical.With(t.Context(), gate)
		if _, err := f.app.SetSettingContext(ctx, app.KeyLanguage, "en", false); !errors.Is(err, critical.ErrRefused) || !errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want ErrRefused wrapping %v", err, sentinel)
		}
		if lang, _ := f.settings.Language(); lang != "" {
			t.Errorf("refused SetSettingContext saved language %q", lang)
		}
	})

	t.Run("valid saves enter and exit gate once", func(t *testing.T) {
		f := newFixture(t)
		gate := &settingsGate{}
		ctx := critical.With(t.Context(), gate)
		if _, err := f.app.SetSettingContext(ctx, app.KeyCheckInterval, "4h", false); err != nil {
			t.Fatalf("save check_interval: %v", err)
		}
		if _, err := f.app.SetSettingContext(ctx, app.KeyLanguage, "en", false); err != nil {
			t.Fatalf("save language: %v", err)
		}
		if gate.enters.Load() != 2 || gate.exits.Load() != 2 {
			t.Errorf("gate counts = enter:%d exit:%d, want 2:2", gate.enters.Load(), gate.exits.Load())
		}
		if s, _ := f.settings.Load(); s.CheckInterval != 4*time.Hour {
			t.Errorf("check_interval = %v, want 4h", s.CheckInterval)
		}
		if lang, _ := f.settings.Language(); lang != "en" {
			t.Errorf("language = %q, want en", lang)
		}
	})
}
