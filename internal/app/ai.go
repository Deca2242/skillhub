package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// The optional AI summary (docs/design-v3.md section 8): a one-line «para qué
// sirve» asked of an OpenAI-compatible API the user configured. It is off
// until ai_base_url and ai_model are set, nothing is sent before the user
// accepts the notice for that address, and each skill is asked once per
// content and language. It only writes insights.json.

// InsightSourceAI is the origin of a summary written by the AI.
const InsightSourceAI = "ai"

// The setting keys of the AI summary, as settings.toml names them. The key
// itself is never a setting: ai_key_env names the variable that holds it.
const (
	KeyAIBaseURL = "ai_base_url"
	KeyAIModel   = "ai_model"
	KeyAIKeyEnv  = "ai_key_env"
)

// Summarizer asks a model for the summary of a skill excerpt, in language
// ("es" or "en"). It returns only a validated summary.
type Summarizer interface {
	Summarize(ctx context.Context, language, excerpt string) (string, error)
}

// AI wires the AI summary. Its zero value leaves the AI unavailable.
type AI struct {
	// New builds the client for the settings. It checks them and never runs
	// a process: a refused address fails here.
	New func(baseURL, model, keyEnv string) (Summarizer, error)
	// CheckBaseURL and CheckKeyEnv judge a value before settings set saves
	// it; nil accepts it, and New judges it before any request.
	CheckBaseURL func(string) error
	CheckKeyEnv  func(string) error
}

// AINoticeStore remembers the addresses whose first-time notice the user
// accepted, in skillhub's own state.
type AINoticeStore interface {
	AINoticeAccepted(baseURL string) (bool, error)
	AcceptAINotice(baseURL string, at time.Time) error
}

// aiSettingsStore is what a settings store offers when it keeps the AI keys;
// settings.toml's store does.
type aiSettingsStore interface {
	AISettings() (baseURL, model, keyEnv string, err error)
	SetAISetting(key, value string) error
}

var (
	// ErrAIOff reports that ai_base_url or ai_model is not set: nothing runs.
	ErrAIOff = errors.New("the AI summary is off: set ai_base_url and ai_model")
	// ErrAINotice reports that the user has not accepted the notice for the
	// configured address: nothing is sent.
	ErrAINotice = errors.New("the notice of the AI summary was not accepted")
	// ErrAISettingsChanged reports AI settings that changed after they were
	// shown to the user: nothing is accepted or sent.
	ErrAISettingsChanged = errors.New("the AI settings changed after they were shown")
	// ErrAISkillOutside reports a SKILL.md that links outside the folder of
	// its skill: its content is not sent.
	ErrAISkillOutside = errors.New("the SKILL.md of the skill links outside its folder")
)

// AIConfig is what settings.toml says about the AI summary, and whether its
// notice was accepted for that address.
type AIConfig struct {
	BaseURL, Model, KeyEnv string
	Accepted               bool
}

// On reports whether the AI summary is configured.
func (c AIConfig) On() bool { return c.BaseURL != "" && c.Model != "" }

// AISettings reads the AI settings alone, without the notice. A settings
// store that cannot keep them leaves the AI off.
func (a *App) AISettings() (AIConfig, error) {
	store, ok := a.d.Settings.(aiSettingsStore)
	if !ok {
		return AIConfig{}, nil
	}
	u, m, k, err := store.AISettings()
	if err != nil {
		return AIConfig{}, fmt.Errorf("load the AI settings: %w", err)
	}
	return AIConfig{BaseURL: u, Model: m, KeyEnv: k}, nil
}

// AIConfig reads the AI settings and whether the notice was accepted for
// their address.
func (a *App) AIConfig() (AIConfig, error) {
	cfg, err := a.AISettings()
	if err != nil || !cfg.On() || a.d.AINotice == nil {
		return cfg, err
	}
	cfg.Accepted, err = a.d.AINotice.AINoticeAccepted(cfg.BaseURL)
	return cfg, err
}

// Same reports whether c and o are the same settings, whatever the notice.
func (c AIConfig) Same(o AIConfig) bool {
	return c.BaseURL == o.BaseURL && c.Model == o.Model && c.KeyEnv == o.KeyEnv
}

// summarizer checks the settings and builds the client, without running
// anything.
func (a *App) summarizer() (Summarizer, AIConfig, error) {
	cfg, err := a.AIConfig()
	if err != nil {
		return nil, cfg, err
	}
	if !cfg.On() {
		return nil, cfg, ErrAIOff
	}
	if a.d.AI.New == nil {
		return nil, cfg, fmt.Errorf("%w: AI", ErrMissingDependency)
	}
	client, err := a.d.AI.New(cfg.BaseURL, cfg.Model, cfg.KeyEnv)
	if err != nil {
		return nil, cfg, err
	}
	return client, cfg, nil
}

// savedInsights reads insights.json for a summary that will be saved in it:
// a file that cannot be used refuses before anything is sent, so a summary
// is never paid for and then lost.
func (a *App) savedInsights() (map[string]domain.InsightEntry, error) {
	if a.d.Insights == nil {
		return nil, fmt.Errorf("%w: Insights", ErrMissingDependency)
	}
	f, err := a.d.Insights.LoadInsights()
	if err != nil {
		return nil, err
	}
	return f.Items, nil
}

// CheckAI reads the AI settings and checks them as the client would, and
// that insights.json can keep a summary, without running anything: ErrAIOff
// when they are not set, the client's refusal when it would refuse them, the
// insights error when the file is damaged. The entry points call it before
// showing the notice.
func (a *App) CheckAI() (AIConfig, error) {
	_, cfg, err := a.summarizer()
	if err != nil {
		return cfg, err
	}
	if _, err := a.savedInsights(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// checkShown refuses when the settings now are not the ones shown to the user.
func checkShown(now, shown AIConfig) error {
	if !now.Same(shown) {
		return ErrAISettingsChanged
	}
	return nil
}

// AcceptAINotice records that the user accepted the notice that showed
// shown. It refuses when the settings changed since, and settings the client
// would refuse, so a notice is never accepted for an address that was not
// shown or cannot be used.
func (a *App) AcceptAINotice(ctx context.Context, shown AIConfig) error {
	_, cfg, err := a.summarizer()
	if err != nil {
		return err
	}
	if err := checkShown(cfg, shown); err != nil {
		return err
	}
	if a.d.AINotice == nil {
		return fmt.Errorf("%w: AINotice", ErrMissingDependency)
	}
	release, err := a.d.State.Lock(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = release() }()
	return a.d.AINotice.AcceptAINotice(cfg.BaseURL, a.d.Clock.Now())
}

// SummaryLanguage is the language the AI is asked to write in: the
// interface's, "es" when none was given.
func (a *App) SummaryLanguage() string {
	if a.d.Language == "" {
		return "es"
	}
	return a.d.Language
}

// aiSummaryOf is the saved AI summary of s in lang, and whether it was
// written for the content s has now. A summary in another language is none.
func aiSummaryOf(s domain.Skill, e domain.InsightEntry, ok bool, lang string) (summary string, current, found bool) {
	if !ok || e.SummarySource != InsightSourceAI || strings.TrimSpace(e.Summary) == "" || e.SummaryLanguage != lang {
		return "", false, false
	}
	return e.Summary, e.SummaryTreeSHA != "" && e.SummaryTreeSHA == contentSHA(s), true
}

// withAISummary puts the saved AI summary of s in place of the rules' line
// when it is in the interface's language. One written for content the skill
// no longer has is still shown, marked as possibly out of date, and never
// deleted on its own (docs/design-v3.md 5.7); the skill is pending again.
func (a *App) withAISummary(in SkillInsight, s domain.Skill, user map[string]domain.InsightEntry) SkillInsight {
	e, ok := user[s.ID]
	if summary, current, found := aiSummaryOf(s, e, ok, a.SummaryLanguage()); found {
		in.Summary, in.SummarySource, in.SummaryStale = summary, InsightSourceAI, !current
	}
	return in
}

// AIPending lists the skills, in the order given, that have no AI summary for
// their content and the interface's language: those a batch would ask for.
func (a *App) AIPending(skills []domain.Skill) []domain.Skill {
	user := a.userInsights()
	lang := a.SummaryLanguage()
	var out []domain.Skill
	for _, s := range skills {
		e, ok := user[s.ID]
		if _, current, _ := aiSummaryOf(s, e, ok, lang); !current {
			out = append(out, s)
		}
	}
	return out
}

// AIRedo reports whether asking for s would redo an AI summary saved for
// other content or in another language: that needs the user's confirmation
// (docs/design-v3.md section 8).
func (a *App) AIRedo(s domain.Skill) bool {
	e, ok := a.userInsights()[s.ID]
	if !ok || e.SummarySource != InsightSourceAI || strings.TrimSpace(e.Summary) == "" {
		return false
	}
	_, current, _ := aiSummaryOf(s, e, ok, a.SummaryLanguage())
	return !current
}

// skillDocumentOutside reports a SKILL.md that is a link leading out of the
// folder of the skill, or to another link: its content is not the skill's
// and is never sent.
func (a *App) skillDocumentOutside(s domain.Skill) bool {
	dir := skillDocumentDir(s)
	if dir == "" {
		return false
	}
	doc := filepath.Join(dir, "SKILL.md")
	mode, err := a.d.Files.Mode(doc)
	if err != nil || mode&fs.ModeSymlink == 0 {
		return false
	}
	if a.d.Links == nil {
		return true
	}
	target, err := a.d.Links.Readlink(doc)
	if err != nil {
		return true
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(dir, target)
	}
	rel, err := filepath.Rel(dir, filepath.Clean(target))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return true
	}
	// Every step from the folder to the target must be a real entry: a
	// folder of the skill that is itself a link could lead anywhere.
	step := dir
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		step = filepath.Join(step, part)
		mode, err := a.d.Files.Mode(step)
		if err != nil || mode&fs.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

// SummarizeWithAI returns the AI summary of s. One already saved for its
// content and language is returned as is (reused), whatever the model is now;
// otherwise, with the AI on, its notice accepted and the settings still the
// ones shown to the user, the excerpt of s is sent once, with no retry, and a
// valid answer is saved in insights.json with source ai. Nothing is sent when
// insights.json cannot keep the answer or the SKILL.md of s links outside
// its folder. A failure saves nothing, and what was shown stays. It never
// touches the themes nor a correction of the user (R2).
func (a *App) SummarizeWithAI(ctx context.Context, s domain.Skill, shown AIConfig) (summary string, reused bool, err error) {
	lang := a.SummaryLanguage()
	client, cfg, err := a.summarizer()
	if err != nil {
		return "", false, err
	}
	user, err := a.savedInsights()
	if err != nil {
		return "", false, err
	}
	e, ok := user[s.ID]
	if saved, current, _ := aiSummaryOf(s, e, ok, lang); current {
		return saved, true, nil
	}
	if err := checkShown(cfg, shown); err != nil {
		return "", false, err
	}
	if !cfg.Accepted {
		return "", false, ErrAINotice
	}
	if a.skillDocumentOutside(s) {
		return "", false, ErrAISkillOutside
	}
	excerpt := insight.Excerpt(s.Name, s.Description, s.Headings, a.skillBody(s))
	summary, err = client.Summarize(ctx, lang, excerpt)
	if err != nil {
		return "", false, err
	}
	err = a.editInsights(ctx, func(items map[string]domain.InsightEntry) {
		e := items[s.ID]
		e.Summary, e.SummarySource = summary, InsightSourceAI
		e.SummaryLanguage, e.SummaryTreeSHA = lang, contentSHA(s)
		e.UpdatedAt = a.d.Clock.Now().UTC().Format(time.RFC3339)
		items[s.ID] = e
	})
	if err != nil {
		return "", false, err
	}
	return summary, false, nil
}

// AIReason is the stable code of a refusal of the AI summary ("timeout",
// "invalid_summary", "skill_outside"…) and its HTTP status, if any; "" when
// err is not one.
func AIReason(err error) (reason string, status int) {
	switch {
	case errors.Is(err, ErrAISkillOutside):
		return "skill_outside", 0
	case errors.Is(err, ErrAISettingsChanged):
		return "settings_changed", 0
	}
	var r interface {
		AIReason() string
		AIStatus() int
	}
	if errors.As(err, &r) {
		return r.AIReason(), r.AIStatus()
	}
	return "", 0
}

// setAI saves one AI key, unless dryRun. The address and the variable name
// are judged first; an empty value removes the key.
func (a *App) setAI(key, value string, dryRun bool) error {
	value = strings.TrimSpace(value)
	store, ok := a.d.Settings.(aiSettingsStore)
	if !ok {
		return fmt.Errorf("%q: %w", key, ErrUnknownSetting)
	}
	var check func(string) error
	switch key {
	case KeyAIBaseURL:
		check = a.d.AI.CheckBaseURL
	case KeyAIKeyEnv:
		check = a.d.AI.CheckKeyEnv
	}
	if strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return fmt.Errorf("%s: %w", key, ErrInvalidSettingValue)
	}
	if value != "" && check != nil {
		if err := check(value); err != nil {
			// The value is not repeated: it may carry credentials.
			return fmt.Errorf("%s: %w: %w", key, ErrInvalidSettingValue, err)
		}
	}
	if dryRun {
		return nil
	}
	if err := store.SetAISetting(key, value); err != nil {
		return fmt.Errorf("save %s: %w", key, err)
	}
	return nil
}
