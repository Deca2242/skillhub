// Package settings implements ports.SettingsStore using settings.toml.
package settings

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

var _ ports.SettingsStore = (*Store)(nil)

type tomlDuration time.Duration

func (d tomlDuration) MarshalText() ([]byte, error) {
	return []byte(time.Duration(d).String()), nil
}

func (d *tomlDuration) UnmarshalText(text []byte) error {
	parsed, err := time.ParseDuration(string(text))
	if err != nil {
		return err
	}
	*d = tomlDuration(parsed)
	return nil
}

type tomlSettings struct {
	CheckInterval tomlDuration `toml:"check_interval"`
	Notifications bool         `toml:"notifications"`
	Ignore        []string     `toml:"ignore"`
	// Language is the interface language the user chose: "es", "en" or
	// empty, which follows the locale. It is not part of domain.Settings.
	Language string `toml:"language,omitempty"`
	// The AI summary (docs/design-v3.md section 8): the base address of an
	// OpenAI-compatible API, the model and the name of the variable that
	// holds the key, never the key. Absent, the AI is off. They are not part
	// of domain.Settings.
	AIBaseURL string `toml:"ai_base_url,omitempty"`
	AIModel   string `toml:"ai_model,omitempty"`
	AIKeyEnv  string `toml:"ai_key_env,omitempty"`
}

// extras are the keys of settings.toml that domain.Settings does not hold;
// every write keeps them.
type extras struct {
	Language, AIBaseURL, AIModel, AIKeyEnv string
}

// The keys of the AI summary.
const (
	KeyAIBaseURL = "ai_base_url"
	KeyAIModel   = "ai_model"
	KeyAIKeyEnv  = "ai_key_env"
)

// validLanguage reports whether v is a value of the language setting.
func validLanguage(v string) bool { return v == "" || v == "es" || v == "en" }

// Store loads and saves settings.toml under paths.Paths.
type Store struct {
	paths paths.Paths
}

// New builds a Store using locations from p.
func New(p paths.Paths) *Store {
	return &Store{paths: p}
}

// Load reads settings.toml, returning domain.DefaultSettings when the file is absent.
func (s *Store) Load() (domain.Settings, error) {
	path := s.paths.SettingsFile()
	if err := s.paths.Check(path); err != nil {
		return domain.Settings{}, fmt.Errorf("load settings: %w", err)
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return domain.DefaultSettings(), nil
	}
	if err != nil {
		return domain.Settings{}, fmt.Errorf("read settings file: %w", err)
	}

	out, _, err := decodeFile(data)
	return out, err
}

// Language returns the interface language set in settings.toml: "es", "en" or
// empty when the file or the key is absent.
func (s *Store) Language() (string, error) {
	ex, err := s.extras()
	return ex.Language, err
}

// AISettings returns ai_base_url, ai_model and ai_key_env as settings.toml
// has them, each empty when absent. It does not judge them: the AI client
// does, before it runs anything.
func (s *Store) AISettings() (baseURL, model, keyEnv string, err error) {
	ex, err := s.extras()
	return ex.AIBaseURL, ex.AIModel, ex.AIKeyEnv, err
}

// SetAISetting saves one AI key, KeyAIBaseURL, KeyAIModel or KeyAIKeyEnv; an
// empty value removes it. Everything else in the file stays. A value with a
// control character, a line break among them, is refused.
func (s *Store) SetAISetting(key, value string) error {
	for _, r := range value {
		if r < ' ' || r == 0x7f {
			return fmt.Errorf("%s: %w", key, errControlInValue)
		}
	}
	current, err := s.Load()
	if err != nil {
		return err
	}
	ex, err := s.extras()
	if err != nil {
		return err
	}
	switch key {
	case KeyAIBaseURL:
		ex.AIBaseURL = value
	case KeyAIModel:
		ex.AIModel = value
	case KeyAIKeyEnv:
		ex.AIKeyEnv = value
	default:
		return fmt.Errorf("%q: %w", key, errUnknownAIKey)
	}
	return s.write(current, ex)
}

var (
	errControlInValue = errors.New("the value has a control character")
	errUnknownAIKey   = errors.New("not a key of the AI summary")
)

// extras reads the keys domain.Settings does not hold; all empty without a
// file.
func (s *Store) extras() (extras, error) {
	path := s.paths.SettingsFile()
	if err := s.paths.Check(path); err != nil {
		return extras{}, fmt.Errorf("load settings: %w", err)
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return extras{}, nil
	}
	if err != nil {
		return extras{}, fmt.Errorf("read settings file: %w", err)
	}
	_, ex, err := decodeFile(data)
	return ex, err
}

// SetLanguage saves the interface language, "es", "en" or empty to follow the
// locale, and keeps the other settings as they are.
func (s *Store) SetLanguage(lang string) error {
	if !validLanguage(lang) {
		return fmt.Errorf("language %q: %w", lang, errInvalidLanguage)
	}
	current, err := s.Load()
	if err != nil {
		return err
	}
	ex, err := s.extras()
	if err != nil {
		return err
	}
	ex.Language = lang
	return s.write(current, ex)
}

var errInvalidLanguage = errors.New("must be es or en")

func decodeSettings(data []byte) (domain.Settings, error) {
	out, _, err := decodeFile(data)
	return out, err
}

// decodeFile decodes settings.toml into the settings and the keys
// domain.Settings does not hold.
func decodeFile(data []byte) (domain.Settings, extras, error) {
	defaults := domain.DefaultSettings()
	raw := tomlSettings{
		CheckInterval: tomlDuration(defaults.CheckInterval),
		Notifications: defaults.Notifications,
		Ignore:        slices.Clone(defaults.Ignore),
	}
	md, err := toml.Decode(string(data), &raw)
	if err != nil {
		return domain.Settings{}, extras{}, fmt.Errorf("decode settings: %w", err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return domain.Settings{}, extras{}, fmt.Errorf("unknown settings key %q", undecoded[0].String())
	}
	if !validLanguage(raw.Language) {
		return domain.Settings{}, extras{}, fmt.Errorf("language %q: %w", raw.Language, errInvalidLanguage)
	}
	if raw.Ignore == nil {
		raw.Ignore = []string{}
	}

	out := domain.Settings{
		CheckInterval: time.Duration(raw.CheckInterval),
		Notifications: raw.Notifications,
		Ignore:        raw.Ignore,
	}
	if err := out.Validate(); err != nil {
		return domain.Settings{}, extras{}, fmt.Errorf("check_interval: %w", err)
	}
	return out, extras{Language: raw.Language, AIBaseURL: raw.AIBaseURL, AIModel: raw.AIModel, AIKeyEnv: raw.AIKeyEnv}, nil
}

// Save validates and atomically writes settings.toml.
func (s *Store) Save(settings domain.Settings) error {
	path := s.paths.SettingsFile()
	if err := s.paths.Check(path); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	if err := settings.Validate(); err != nil {
		return fmt.Errorf("check_interval: %w", err)
	}
	// The language and the AI keys are not part of domain.Settings: keep the
	// ones the file has.
	ex, _ := s.extras() //nolint:errcheck // an unreadable file is rewritten without them.
	return s.write(settings, ex)
}

// write encodes the settings and the extra keys and saves settings.toml.
func (s *Store) write(settings domain.Settings, ex extras) error {
	path := s.paths.SettingsFile()
	if err := s.paths.Check(path); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	ignore := slices.Clone(settings.Ignore)
	if ignore == nil {
		ignore = []string{}
	}
	raw := tomlSettings{
		CheckInterval: tomlDuration(settings.CheckInterval),
		Notifications: settings.Notifications,
		Ignore:        ignore,
		Language:      ex.Language,
		AIBaseURL:     ex.AIBaseURL,
		AIModel:       ex.AIModel,
		AIKeyEnv:      ex.AIKeyEnv,
	}

	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(raw); err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	if _, err := decodeSettings(buf.Bytes()); err != nil {
		return fmt.Errorf("verify encoded settings: %w", err)
	}
	return writeFileAtomic(path, buf.Bytes(), 0o644)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create parent dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	cleanup = false
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("sync parent dir: %w", err)
	}
	return nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	return errors.Join(syncErr, closeErr)
}
