package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/critical"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// Setting keys, as settings.toml and `settings set` name them.
const (
	KeyCheckInterval = "check_interval"
	KeyNotifications = "notifications"
	KeyIgnore        = "ignore"
	// KeyLanguage is the interface language: "es", "en" or "auto" to follow
	// the locale. It is stored by the settings store beside the others but is
	// not part of domain.Settings.
	KeyLanguage = "language"
)

// languageStore is what a settings store offers when it can keep the interface
// language; settings.toml's store does.
type languageStore interface {
	SetLanguage(lang string) error
}

var (
	// ErrUnknownSetting reports a key that is not a setting.
	ErrUnknownSetting = errors.New("unknown setting")
	// ErrInvalidSettingValue reports a value the setting cannot take.
	ErrInvalidSettingValue = errors.New("invalid setting value")
)

// Settings returns the user's settings.
func (a *App) Settings() (domain.Settings, error) {
	s, err := a.d.Settings.Load()
	if err != nil {
		return domain.Settings{}, fmt.Errorf("load settings: %w", err)
	}
	return s, nil
}

// SetSetting sets key to value and saves the settings, unless dryRun; it
// returns the settings as they are, or would be, after the change.
func (a *App) SetSetting(key, value string, dryRun bool) (domain.Settings, error) {
	return a.SetSettingContext(context.Background(), key, value, dryRun)
}

// SetSettingContext is SetSetting bound to ctx so saving enters a critical
// section right before writing settings.
func (a *App) SetSettingContext(ctx context.Context, key, value string, dryRun bool) (domain.Settings, error) {
	s, err := a.Settings()
	if err != nil {
		return domain.Settings{}, err
	}
	switch key {
	case KeyLanguage:
		return s, a.setLanguageContext(ctx, value, dryRun)
	case KeyAIBaseURL, KeyAIModel, KeyAIKeyEnv:
		if dryRun {
			return s, a.setAI(key, value, true)
		}
		if err := a.setAI(key, value, true); err != nil {
			return s, err
		}
		_, done, err := critical.Enter(ctx)
		if err != nil {
			return s, err
		}
		defer done()
		return s, a.setAI(key, value, false)
	}
	switch key {
	case KeyCheckInterval:
		d, err := time.ParseDuration(strings.TrimSpace(value))
		if err != nil {
			return domain.Settings{}, fmt.Errorf("%s %q: %w", key, value, ErrInvalidSettingValue)
		}
		s.CheckInterval = d
	case KeyNotifications:
		b, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return domain.Settings{}, fmt.Errorf("%s %q: %w", key, value, ErrInvalidSettingValue)
		}
		s.Notifications = b
	case KeyIgnore:
		s.Ignore = []string{}
		for item := range strings.SplitSeq(value, ",") {
			if item = strings.TrimSpace(item); item != "" && !slices.Contains(s.Ignore, item) {
				s.Ignore = append(s.Ignore, item)
			}
		}
	default:
		return domain.Settings{}, fmt.Errorf("%q: %w", key, ErrUnknownSetting)
	}
	if err := s.Validate(); err != nil {
		return domain.Settings{}, err
	}
	if dryRun {
		return s, nil
	}
	_, done, err := critical.Enter(ctx)
	if err != nil {
		return domain.Settings{}, err
	}
	defer done()
	if err := a.d.Settings.Save(s); err != nil {
		return domain.Settings{}, fmt.Errorf("save settings: %w", err)
	}
	return s, nil
}

// setLanguageContext saves the interface language, unless dryRun. "auto" and
// an empty value clear it, so the locale decides.
func (a *App) setLanguageContext(ctx context.Context, value string, dryRun bool) error {
	lang := strings.ToLower(strings.TrimSpace(value))
	switch lang {
	case "auto":
		lang = ""
	case "", "es", "en":
	default:
		return fmt.Errorf("%s %q: %w", KeyLanguage, value, ErrInvalidSettingValue)
	}
	store, ok := a.d.Settings.(languageStore)
	if !ok {
		return fmt.Errorf("%q: %w", KeyLanguage, ErrUnknownSetting)
	}
	if dryRun {
		return nil
	}
	_, done, err := critical.Enter(ctx)
	if err != nil {
		return err
	}
	defer done()
	if err := store.SetLanguage(lang); err != nil {
		return fmt.Errorf("save the language: %w", err)
	}
	return nil
}

// BackgroundStatus reports the state of the background check's timer.
func (a *App) BackgroundStatus(ctx context.Context) (ports.BackgroundStatus, error) {
	st, err := a.d.Background.Status(ctx)
	if err != nil {
		return ports.BackgroundStatus{}, fmt.Errorf("background status: %w", err)
	}
	return st, nil
}

// EnableBackground installs and enables the background check's timer,
// pointing at binary. Only the user's own command calls it.
func (a *App) EnableBackground(ctx context.Context, binary string) error {
	if err := a.d.Background.Enable(ctx, binary); err != nil {
		return fmt.Errorf("enable the background check: %w", err)
	}
	return nil
}

// DisableBackground disables the timer and removes its units.
func (a *App) DisableBackground(ctx context.Context) error {
	if err := a.d.Background.Disable(ctx); err != nil {
		return fmt.Errorf("disable the background check: %w", err)
	}
	return nil
}
