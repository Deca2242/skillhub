package settings

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

const settingsRel = ".config/skillhub/settings.toml"

func TestLanguageIsEmptyWithoutAFileOrAKey(t *testing.T) {
	h := testsupport.NewHome(t)
	store := New(h.Paths())
	if got, err := store.Language(); err != nil || got != "" {
		t.Fatalf("Language() without a file = %q, %v; want empty, nil", got, err)
	}
	h.WriteFile(settingsRel, "notifications = false\n")
	if got, err := store.Language(); err != nil || got != "" {
		t.Fatalf("Language() without the key = %q, %v; want empty, nil", got, err)
	}
}

func TestLanguageIsReadFromSettingsToml(t *testing.T) {
	for _, lang := range []string{"es", "en"} {
		h := testsupport.NewHome(t)
		h.WriteFile(settingsRel, "language = \""+lang+"\"\n")
		store := New(h.Paths())
		if got, err := store.Language(); err != nil || got != lang {
			t.Fatalf("Language() = %q, %v; want %q", got, err, lang)
		}
		s, err := store.Load()
		if err != nil {
			t.Fatalf("Load with language = %q: %v", lang, err)
		}
		if s.CheckInterval != domain.DefaultCheckInterval {
			t.Errorf("a language key must not disturb the other settings, got %+v", s)
		}
	}
}

func TestAnUnknownLanguageIsRejected(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(settingsRel, "language = \"fr\"\n")
	store := New(h.Paths())
	if _, err := store.Load(); err == nil || !strings.Contains(err.Error(), "language") {
		t.Errorf("Load with language = fr: err = %v, want one that names language", err)
	}
	if _, err := store.Language(); err == nil {
		t.Errorf("Language() with language = fr: want an error")
	}
	if err := store.SetLanguage("fr"); err == nil {
		t.Errorf("SetLanguage(fr): want an error")
	}
}

func TestSetLanguageWritesTheKeyAndKeepsTheOtherSettings(t *testing.T) {
	h := testsupport.NewHome(t)
	store := New(h.Paths())
	want := domain.Settings{CheckInterval: 2 * time.Hour, Notifications: false, Ignore: []string{"a", "b"}}
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	if err := store.SetLanguage("en"); err != nil {
		t.Fatalf("SetLanguage: %v", err)
	}
	raw, err := os.ReadFile(h.Paths().SettingsFile())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `language = "en"`) {
		t.Errorf("settings.toml = %q, want language = \"en\"", raw)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.CheckInterval != want.CheckInterval || got.Notifications != want.Notifications || strings.Join(got.Ignore, ",") != "a,b" {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
	if lang, _ := store.Language(); lang != "en" {
		t.Errorf("Language() = %q, want en", lang)
	}
}

func TestSaveKeepsTheLanguage(t *testing.T) {
	h := testsupport.NewHome(t)
	store := New(h.Paths())
	if err := store.SetLanguage("es"); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(domain.Settings{CheckInterval: time.Hour, Notifications: true, Ignore: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	if lang, err := store.Language(); err != nil || lang != "es" {
		t.Errorf("Language() after Save = %q, %v; want es", lang, err)
	}
}

func TestSetLanguageEmptyRemovesTheKey(t *testing.T) {
	h := testsupport.NewHome(t)
	store := New(h.Paths())
	if err := store.SetLanguage("en"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetLanguage(""); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(h.Paths().SettingsFile())
	if strings.Contains(string(raw), "language") {
		t.Errorf("settings.toml = %q, want no language key", raw)
	}
}

// A file written before the language existed is not touched by Save: it adds
// no language line when there is none to keep.
func TestSaveWithoutALanguageWritesNoLanguageKey(t *testing.T) {
	h := testsupport.NewHome(t)
	store := New(h.Paths())
	if err := store.Save(domain.DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(h.Paths().SettingsFile())
	if strings.Contains(string(raw), "language") {
		t.Errorf("settings.toml = %q, want no language key", raw)
	}
}
