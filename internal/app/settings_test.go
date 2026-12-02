package app_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func TestSetSettingLanguage(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{"es", "es"}, {"en", "en"}, {" EN ", "en"}, {"auto", ""}, {"", ""},
	} {
		t.Run("value "+tc.value, func(t *testing.T) {
			f := newFixture(t)
			if err := f.settings.SetLanguage("en"); err != nil {
				t.Fatal(err)
			}
			got, err := f.app.SetSetting(app.KeyLanguage, tc.value, false)
			if err != nil {
				t.Fatalf("SetSetting(language, %q): %v", tc.value, err)
			}
			if lang, _ := f.settings.Language(); lang != tc.want {
				t.Errorf("saved language = %q, want %q", lang, tc.want)
			}
			if got.CheckInterval != domain.DefaultCheckInterval || !got.Notifications {
				t.Errorf("the other settings must come back as they are, got %+v", got)
			}
		})
	}
}

func TestSetSettingLanguageRejectsOtherValues(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.SetLanguage("en"); err != nil {
		t.Fatal(err)
	}
	_, err := f.app.SetSetting(app.KeyLanguage, "fr", false)
	if !errors.Is(err, app.ErrInvalidSettingValue) {
		t.Fatalf("error = %v, want ErrInvalidSettingValue", err)
	}
	if lang, _ := f.settings.Language(); lang != "en" {
		t.Errorf("a refused value changed the language to %q", lang)
	}
}

func TestSetSettingLanguageDryRunSavesNothing(t *testing.T) {
	f := newFixture(t)
	if _, err := f.app.SetSetting(app.KeyLanguage, "en", true); err != nil {
		t.Fatal(err)
	}
	if lang, _ := f.settings.Language(); lang != "" {
		t.Errorf("dry run saved language %q", lang)
	}
}

// Setting something else must not drop the language the user chose.
func TestSetSettingKeepsTheLanguage(t *testing.T) {
	f := newFixture(t)
	if _, err := f.app.SetSetting(app.KeyLanguage, "en", false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.SetSetting(app.KeyCheckInterval, "2h", false); err != nil {
		t.Fatal(err)
	}
	if lang, _ := f.settings.Language(); lang != "en" {
		t.Errorf("language after setting check_interval = %q, want en", lang)
	}
	if s, _ := f.settings.Load(); s.CheckInterval != 2*time.Hour {
		t.Errorf("check_interval = %v, want 2h", s.CheckInterval)
	}
}
