package settings

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

// The AI summary keys of settings.toml (docs/design-v3.md section 8): flat
// keys like the others, absent by default, which turns the AI off.

func TestAISettingsAreEmptyByDefault(t *testing.T) {
	h := testsupport.NewHome(t)
	store := New(h.Paths())
	if u, m, k, err := store.AISettings(); err != nil || u != "" || m != "" || k != "" {
		t.Fatalf("AISettings() without a file = %q %q %q, %v; want empty", u, m, k, err)
	}
	h.WriteFile(settingsRel, "notifications = false\n")
	if u, m, k, err := store.AISettings(); err != nil || u != "" || m != "" || k != "" {
		t.Fatalf("AISettings() without the keys = %q %q %q, %v; want empty", u, m, k, err)
	}
}

func TestAISettingsAreReadAndDoNotDisturbTheOthers(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(settingsRel, "language = \"en\"\nai_base_url = \"https://api.example.test/v1\"\nai_model = \"small\"\nai_key_env = \"MY_KEY\"\n")
	store := New(h.Paths())
	u, m, k, err := store.AISettings()
	if err != nil || u != "https://api.example.test/v1" || m != "small" || k != "MY_KEY" {
		t.Fatalf("AISettings() = %q %q %q, %v", u, m, k, err)
	}
	if s, err := store.Load(); err != nil || s.CheckInterval != domain.DefaultCheckInterval {
		t.Errorf("Load with the AI keys = %+v, %v", s, err)
	}
	if lang, err := store.Language(); err != nil || lang != "en" {
		t.Errorf("Language() = %q, %v", lang, err)
	}
}

// Setting one key writes only it: the settings, the language and the other
// AI keys stay; an empty value removes the key. The key is never a value of
// settings.toml: only the name of its variable.
func TestSetAISettingKeepsEverythingElse(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(settingsRel, "check_interval = \"2h0m0s\"\nnotifications = false\nignore = [\"alpha\"]\nlanguage = \"en\"\n")
	store := New(h.Paths())
	for key, value := range map[string]string{"ai_base_url": "http://127.0.0.1:11434/v1", "ai_model": "llama", "ai_key_env": "MY_KEY"} {
		if err := store.SetAISetting(key, value); err != nil {
			t.Fatalf("SetAISetting(%s) = %v", key, err)
		}
	}
	u, m, k, err := store.AISettings()
	if err != nil || u != "http://127.0.0.1:11434/v1" || m != "llama" || k != "MY_KEY" {
		t.Fatalf("AISettings() = %q %q %q, %v", u, m, k, err)
	}
	s, err := store.Load()
	if err != nil || s.CheckInterval != 2*time.Hour || s.Notifications || len(s.Ignore) != 1 {
		t.Errorf("the other settings changed: %+v, %v", s, err)
	}
	if lang, _ := store.Language(); lang != "en" {
		t.Errorf("language = %q, want en", lang)
	}
	if err := store.SetLanguage("es"); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	if u, m, k, _ := store.AISettings(); u == "" || m == "" || k == "" {
		t.Errorf("SetLanguage or Save dropped the AI keys: %q %q %q", u, m, k)
	}
	if err := store.SetAISetting("ai_key_env", ""); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(h.Paths().SettingsFile())
	if strings.Contains(string(data), "ai_key_env") || !strings.Contains(string(data), "ai_model = \"llama\"") {
		t.Errorf("settings.toml after clearing ai_key_env:\n%s", data)
	}
}

func TestSetAISettingRefusesUnknownKeysAndLineBreaks(t *testing.T) {
	h := testsupport.NewHome(t)
	store := New(h.Paths())
	if err := store.SetAISetting("ai_key", "sk-123"); err == nil {
		t.Error("SetAISetting(ai_key): want an error, the key itself is never a setting")
	}
	if err := store.SetAISetting("ai_model", "m\nai_base_url = \"x\""); err == nil {
		t.Error("SetAISetting with a line break: want an error")
	}
	if _, err := os.Stat(h.Paths().SettingsFile()); !os.IsNotExist(err) {
		t.Errorf("a refused value wrote settings.toml: %v", err)
	}
}
