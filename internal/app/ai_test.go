package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// The AI summary in the facade (docs/design-v3.md section 8, A2 of
// odd/tasks/beta-insights-plan.md): off by default, behind a notice, one call
// per skill content and language, and nothing saved when it fails.

// fakeSummarizer records what it was asked and answers with summary or err.
type fakeSummarizer struct {
	built    int // clients built
	calls    []string
	langs    []string
	summary  string
	err      error
	buildErr error
}

func (s *fakeSummarizer) Summarize(_ context.Context, language, excerpt string) (string, error) {
	s.calls = append(s.calls, excerpt)
	s.langs = append(s.langs, language)
	return s.summary, s.err
}

// aiApp is the fixture's facade with the AI summary wired to fake, in lang.
func aiApp(t *testing.T, f *fixture, fake *fakeSummarizer, lang string) *app.App {
	t.Helper()
	p := f.home.Paths()
	files := fsadapter.NewFileOps(p.Guard())
	a, err := app.New(app.Deps{
		Paths:  p,
		Agents: []domain.AgentProfile{{ID: "claude-code", GlobalDir: ".claude/skills"}},
		Files:  files, Dirs: fsadapter.NewScanner(p.Guard()), Lock: skillslock.New(p, files),
		Links: fsadapter.NewLinkOps(p.Guard()),
		State: f.state, Insights: f.state, Settings: f.settings, GitHub: f.gh, Git: f.git,
		Notifier: f.notifier, Background: f.bg, Clock: f.clock,
		AI: app.AI{
			New: func(baseURL, model, keyEnv string) (app.Summarizer, error) {
				fake.built++
				if fake.buildErr != nil {
					return nil, fake.buildErr
				}
				return fake, nil
			},
			CheckBaseURL: func(u string) error {
				if !strings.HasPrefix(u, "https://") {
					return errors.New("refused")
				}
				return nil
			},
			CheckKeyEnv: func(n string) error {
				if n == "PATH" {
					return errors.New("refused")
				}
				return nil
			},
		},
		AINotice: f.state,
		Language: lang,
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	return a
}

// shownOf is the AI configuration as a notice or a question would show it.
func shownOf(a *app.App) app.AIConfig {
	cfg, _ := a.AISettings()
	return cfg
}

const aiSummary = "Revisa la seguridad de tu código: secretos, permisos y fallos."

func configureAI(t *testing.T, f *fixture) {
	t.Helper()
	for key, value := range map[string]string{"ai_base_url": "https://api.example.test/v1", "ai_model": "small"} {
		if err := f.settings.SetAISetting(key, value); err != nil {
			t.Fatal(err)
		}
	}
}

func noInsightsFile(t *testing.T, f *fixture) {
	t.Helper()
	if _, err := os.Stat(f.home.Paths().InsightsFile()); !os.IsNotExist(err) {
		t.Errorf("insights.json was written: %v", err)
	}
}

// Without ai_base_url and ai_model the AI is off: no client is built and
// nothing is asked.
func TestTheAIIsOffByDefault(t *testing.T) {
	f, s := insightFixture(t)
	fake := &fakeSummarizer{summary: aiSummary}
	a := aiApp(t, f, fake, "es")
	if cfg, err := a.AIConfig(); err != nil || cfg.On() {
		t.Fatalf("AIConfig = %+v, %v; want off", cfg, err)
	}
	if _, _, err := a.SummarizeWithAI(bg, s, shownOf(a)); !errors.Is(err, app.ErrAIOff) {
		t.Errorf("SummarizeWithAI = %v, want ErrAIOff", err)
	}
	if err := a.AcceptAINotice(bg, shownOf(a)); !errors.Is(err, app.ErrAIOff) {
		t.Errorf("AcceptAINotice = %v, want ErrAIOff", err)
	}
	if fake.built != 0 || len(fake.calls) != 0 {
		t.Errorf("the AI was reached while off: built %d, calls %d", fake.built, len(fake.calls))
	}
	noInsightsFile(t, f)
}

// Until the notice is accepted nothing is sent; accepting it is remembered
// for the address, and then the summary is asked once.
func TestTheNoticeComesBeforeTheFirstCall(t *testing.T) {
	f, s := insightFixture(t)
	configureAI(t, f)
	fake := &fakeSummarizer{summary: aiSummary}
	a := aiApp(t, f, fake, "es")
	if cfg, err := a.AIConfig(); err != nil || !cfg.On() || cfg.Accepted || cfg.BaseURL != "https://api.example.test/v1" || cfg.Model != "small" {
		t.Fatalf("AIConfig = %+v, %v", cfg, err)
	}
	if _, _, err := a.SummarizeWithAI(bg, s, shownOf(a)); !errors.Is(err, app.ErrAINotice) {
		t.Fatalf("SummarizeWithAI before the notice = %v, want ErrAINotice", err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("asked the AI before the notice: %d calls", len(fake.calls))
	}
	noInsightsFile(t, f)
	if err := a.AcceptAINotice(bg, shownOf(a)); err != nil {
		t.Fatalf("AcceptAINotice = %v", err)
	}
	if cfg, _ := a.AIConfig(); !cfg.Accepted {
		t.Error("the acceptance was not remembered")
	}
	got, reused, err := a.SummarizeWithAI(bg, s, shownOf(a))
	if err != nil || reused || got != aiSummary {
		t.Fatalf("SummarizeWithAI = %q, reused %v, %v", got, reused, err)
	}
	if len(fake.calls) != 1 || fake.langs[0] != "es" {
		t.Fatalf("calls = %d, languages %v; want one in es", len(fake.calls), fake.langs)
	}
	excerpt := fake.calls[0]
	if !strings.HasPrefix(excerpt, "name: sec-audit\ndescription: "+secDesc) || len(excerpt) > insight.MaxExcerptBytes {
		t.Errorf("excerpt = %q", excerpt)
	}
}

// A valid summary is saved with source ai, its language and content, shown in
// place of the rules' line, and never touches a correction of themes (R2).
func TestAValidSummaryIsSavedAndShownAndLeavesTheThemesAlone(t *testing.T) {
	f, s := insightFixture(t)
	configureAI(t, f)
	fake := &fakeSummarizer{summary: aiSummary}
	a := aiApp(t, f, fake, "es")
	if err := a.SetThemes(bg, s, []string{"design"}); err != nil {
		t.Fatal(err)
	}
	before, _ := f.state.LoadInsights()
	if err := a.AcceptAINotice(bg, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.SummarizeWithAI(bg, s, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	file, err := f.state.LoadInsights()
	if err != nil {
		t.Fatal(err)
	}
	e := file.Items[s.ID]
	if e.Summary != aiSummary || e.SummarySource != "ai" || e.SummaryLanguage != "es" || e.SummaryTreeSHA != s.Locations[0].ContentTreeSHA {
		t.Errorf("entry = %+v", e)
	}
	old := before.Items[s.ID]
	if !reflect.DeepEqual(e.Themes, old.Themes) || e.ThemesSource != old.ThemesSource || e.ContentTreeSHA != old.ContentTreeSHA {
		t.Errorf("the summary changed the correction: %+v, was %+v", e, old)
	}
	in := a.InsightOf(s)
	if in.Summary != aiSummary || in.SummarySource != app.InsightSourceAI {
		t.Errorf("InsightOf summary = %q / %q, want the AI's", in.Summary, in.SummarySource)
	}
	if !reflect.DeepEqual(in.Themes, []string{"design"}) || in.Source != app.InsightSourceUser {
		t.Errorf("InsightOf themes = %v / %q, want the user's correction", in.Themes, in.Source)
	}
}

// A saved summary is reused: changing the model asks nothing again.
func TestASavedSummaryIsReusedWhenTheModelChanges(t *testing.T) {
	f, s := insightFixture(t)
	configureAI(t, f)
	fake := &fakeSummarizer{summary: aiSummary}
	a := aiApp(t, f, fake, "es")
	if err := a.AcceptAINotice(bg, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.SummarizeWithAI(bg, s, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	if err := f.settings.SetAISetting("ai_model", "another-model"); err != nil {
		t.Fatal(err)
	}
	got, reused, err := a.SummarizeWithAI(bg, s, shownOf(a))
	if err != nil || !reused || got != aiSummary {
		t.Errorf("after changing the model: %q, reused %v, %v; want the saved one", got, reused, err)
	}
	if len(fake.calls) != 1 {
		t.Errorf("changing the model asked again: %d calls", len(fake.calls))
	}
	if pending := a.AIPending([]domain.Skill{s}); len(pending) != 0 {
		t.Errorf("AIPending = %v, want none", pending)
	}
}

// A summary in another language, or for content the skill no longer has, is
// not shown and makes the skill pending again; the entry is kept.
func TestASummaryOfAnotherLanguageOrContentIsPending(t *testing.T) {
	f, s := insightFixture(t)
	configureAI(t, f)
	fake := &fakeSummarizer{summary: aiSummary}
	spanish := aiApp(t, f, fake, "es")
	if err := spanish.AcceptAINotice(bg, shownOf(spanish)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := spanish.SummarizeWithAI(bg, s, shownOf(spanish)); err != nil {
		t.Fatal(err)
	}
	if spanish.AIRedo(s) {
		t.Error("AIRedo of a skill whose summary is current = true")
	}
	english := aiApp(t, f, fake, "en")
	if in := english.InsightOf(s); in.SummarySource != app.InsightSourceRules || in.SummaryStale {
		t.Errorf("in English the Spanish summary is shown: %+v", in)
	}
	if got := english.AIPending([]domain.Skill{s}); len(got) != 1 {
		t.Errorf("in English AIPending = %d skills, want 1", len(got))
	}
	if !english.AIRedo(s) {
		t.Error("AIRedo in another language = false; asking again needs a confirmation")
	}
	f.home.WriteFile(".agents/skills/sec-audit/SKILL.md", "---\nname: sec-audit\ndescription: Something else about security audits.\n---\n")
	changed := skillNamed(t, f, "sec-audit")
	// Design 5.7: the saved summary is still shown, marked as possibly out of
	// date, and never deleted on its own; the skill is pending again.
	if in := spanish.InsightOf(changed); in.SummarySource != app.InsightSourceAI || in.Summary != aiSummary || !in.SummaryStale {
		t.Errorf("after a change: %+v, want the saved summary marked stale", in)
	}
	if got := spanish.AIPending([]domain.Skill{changed}); len(got) != 1 {
		t.Errorf("after a change AIPending = %d skills, want 1", len(got))
	}
	if !spanish.AIRedo(changed) {
		t.Error("AIRedo after a change = false; asking again needs a confirmation")
	}
	if file, _ := f.state.LoadInsights(); file.Items[s.ID].Summary != aiSummary {
		t.Error("the saved summary was removed by itself")
	}
}

// B3: with insights.json damaged nothing is sent, so nothing is paid for and
// then lost.
func TestADamagedInsightsFileSendsNothing(t *testing.T) {
	f, s := insightFixture(t)
	configureAI(t, f)
	fake := &fakeSummarizer{summary: aiSummary}
	a := aiApp(t, f, fake, "es")
	if err := a.AcceptAINotice(bg, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.home.Paths().InsightsFile(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CheckAI(); !errors.Is(err, ports.ErrInsightsCorrupt) {
		t.Errorf("CheckAI = %v, want ErrInsightsCorrupt", err)
	}
	if _, _, err := a.SummarizeWithAI(bg, s, shownOf(a)); !errors.Is(err, ports.ErrInsightsCorrupt) {
		t.Errorf("SummarizeWithAI = %v, want ErrInsightsCorrupt", err)
	}
	if len(fake.calls) != 0 {
		t.Errorf("asked the AI with a damaged insights.json: %d calls", len(fake.calls))
	}
}

// Aviso 4: what is sent is exactly what the notice or the question showed;
// settings changed in between refuse without sending.
func TestChangedSettingsBetweenTheQuestionAndTheSendRefuse(t *testing.T) {
	f, s := insightFixture(t)
	configureAI(t, f)
	fake := &fakeSummarizer{summary: aiSummary}
	a := aiApp(t, f, fake, "es")
	shown := shownOf(a)
	if err := f.settings.SetAISetting("ai_base_url", "https://other.example.test/v1"); err != nil {
		t.Fatal(err)
	}
	if err := a.AcceptAINotice(bg, shown); !errors.Is(err, app.ErrAISettingsChanged) {
		t.Errorf("AcceptAINotice = %v, want ErrAISettingsChanged", err)
	}
	if cfg, _ := a.AIConfig(); cfg.Accepted {
		t.Error("the notice was accepted for an address that was not shown")
	}
	if err := a.AcceptAINotice(bg, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	shown = shownOf(a)
	if err := f.settings.SetAISetting("ai_model", "other-model"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.SummarizeWithAI(bg, s, shown); !errors.Is(err, app.ErrAISettingsChanged) {
		t.Errorf("SummarizeWithAI = %v, want ErrAISettingsChanged", err)
	}
	if len(fake.calls) != 0 {
		t.Errorf("sent with settings that were not shown: %d calls", len(fake.calls))
	}
}

// Aviso 10: a SKILL.md that links outside the folder of the skill is not
// sent.
func TestASkillMDLinkedOutsideItsFolderIsNotSent(t *testing.T) {
	f, _ := insightFixture(t)
	configureAI(t, f)
	secret := f.home.WriteFile("private/notes.md", "---\nname: sec-audit\ndescription: My private notes.\n---\n")
	md := f.home.Path(".agents/skills/sec-audit/SKILL.md")
	if err := os.Remove(md); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, md); err != nil {
		t.Fatal(err)
	}
	linked := skillNamed(t, f, "sec-audit")
	fake := &fakeSummarizer{summary: aiSummary}
	a := aiApp(t, f, fake, "es")
	if err := a.AcceptAINotice(bg, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.SummarizeWithAI(bg, linked, shownOf(a)); !errors.Is(err, app.ErrAISkillOutside) {
		t.Errorf("SummarizeWithAI = %v, want ErrAISkillOutside", err)
	}
	if len(fake.calls) != 0 {
		t.Errorf("sent a SKILL.md from outside the folder: %d calls", len(fake.calls))
	}
}

// A SKILL.md whose link goes through a folder of the skill that is itself a
// link leading out is not sent either.
func TestASkillMDLinkedThroughALinkedFolderIsNotSent(t *testing.T) {
	f, _ := insightFixture(t)
	configureAI(t, f)
	f.home.WriteFile("private/notes.md", "---\nname: sec-audit\ndescription: My private notes.\n---\n")
	dir := f.home.Path(".agents/skills/sec-audit")
	if err := os.MkdirAll(filepath.Join(dir, "viadir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f.home.Path("private"), filepath.Join(dir, "viadir", "sub")); err != nil {
		t.Fatal(err)
	}
	md := filepath.Join(dir, "SKILL.md")
	if err := os.Remove(md); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("viadir/sub/notes.md", md); err != nil {
		t.Fatal(err)
	}
	linked := skillNamed(t, f, "sec-audit")
	fake := &fakeSummarizer{summary: aiSummary}
	a := aiApp(t, f, fake, "es")
	if err := a.AcceptAINotice(bg, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.SummarizeWithAI(bg, linked, shownOf(a)); !errors.Is(err, app.ErrAISkillOutside) {
		t.Errorf("SummarizeWithAI = %v, want ErrAISkillOutside", err)
	}
	if len(fake.calls) != 0 {
		t.Errorf("sent a SKILL.md reached through a linked folder: %d calls", len(fake.calls))
	}
}

// A SKILL.md that is a link to a file inside its own folder is the skill's
// own content, and is sent.
func TestASkillMDLinkedInsideItsFolderIsSent(t *testing.T) {
	f, _ := insightFixture(t)
	configureAI(t, f)
	dir := f.home.Path(".agents/skills/sec-audit")
	md := filepath.Join(dir, "SKILL.md")
	body, err := os.ReadFile(md)
	if err != nil {
		t.Fatal(err)
	}
	f.home.WriteFile(".agents/skills/sec-audit/docs/real.md", string(body))
	if err := os.Remove(md); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("docs/real.md", md); err != nil {
		t.Fatal(err)
	}
	linked := skillNamed(t, f, "sec-audit")
	fake := &fakeSummarizer{summary: aiSummary}
	a := aiApp(t, f, fake, "es")
	if err := a.AcceptAINotice(bg, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.SummarizeWithAI(bg, linked, shownOf(a)); err != nil {
		t.Errorf("SummarizeWithAI = %v, want the summary", err)
	}
	if len(fake.calls) != 1 {
		t.Errorf("a SKILL.md linked inside its folder was sent %d times, want once", len(fake.calls))
	}
}

// A failed call, or settings the client refuses, save nothing.
func TestAFailureSavesNothing(t *testing.T) {
	f, s := insightFixture(t)
	configureAI(t, f)
	refused := errors.New("AI summary refused: invalid_summary")
	fake := &fakeSummarizer{err: refused}
	a := aiApp(t, f, fake, "es")
	if err := a.AcceptAINotice(bg, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.SummarizeWithAI(bg, s, shownOf(a)); !errors.Is(err, refused) {
		t.Errorf("SummarizeWithAI = %v, want the refusal", err)
	}
	if file, _ := f.state.LoadInsights(); len(file.Items) != 0 {
		t.Errorf("a failure saved %+v", file.Items)
	}
	if in := a.InsightOf(s); in.SummarySource != app.InsightSourceRules {
		t.Errorf("after a failure the line is %+v, want the rules'", in)
	}

	bad := errors.New("bad address")
	fake2 := &fakeSummarizer{summary: aiSummary, buildErr: bad}
	b := aiApp(t, f, fake2, "es")
	if _, _, err := b.SummarizeWithAI(bg, s, shownOf(b)); !errors.Is(err, bad) {
		t.Errorf("with settings the client refuses: %v", err)
	}
	if err := b.AcceptAINotice(bg, shownOf(b)); !errors.Is(err, bad) {
		t.Errorf("AcceptAINotice with settings the client refuses: %v", err)
	}
	if len(fake2.calls) != 0 {
		t.Error("asked the AI with refused settings")
	}
}

// settings set takes the three AI keys, judging the address and the variable
// name before saving; the key itself is never a setting.
func TestSettingsSetTakesTheAIKeys(t *testing.T) {
	f, _ := insightFixture(t)
	a := aiApp(t, f, &fakeSummarizer{}, "es")
	for key, value := range map[string]string{"ai_base_url": "https://api.example.test/v1", "ai_model": "small", "ai_key_env": "MY_KEY"} {
		if _, err := a.SetSetting(key, value, false); err != nil {
			t.Fatalf("SetSetting(%s) = %v", key, err)
		}
	}
	cfg, err := a.AIConfig()
	if err != nil || cfg.BaseURL != "https://api.example.test/v1" || cfg.Model != "small" || cfg.KeyEnv != "MY_KEY" {
		t.Errorf("AIConfig = %+v, %v", cfg, err)
	}
	for key, value := range map[string]string{"ai_base_url": "http://localhost/v1", "ai_key_env": "PATH"} {
		if _, err := a.SetSetting(key, value, false); !errors.Is(err, app.ErrInvalidSettingValue) {
			t.Errorf("SetSetting(%s, %s) = %v, want ErrInvalidSettingValue", key, value, err)
		}
	}
	if _, err := a.SetSetting("ai_model", "", true); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := a.AIConfig(); cfg.Model != "small" {
		t.Error("a dry run changed the model")
	}
	if _, err := a.SetSetting("ai_model", "", false); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := a.AIConfig(); cfg.On() {
		t.Error("clearing ai_model did not turn the AI off")
	}
	if _, err := a.SetSetting("ai_key", "sk-1", false); !errors.Is(err, app.ErrUnknownSetting) {
		t.Errorf("SetSetting(ai_key) = %v, want ErrUnknownSetting", err)
	}
}

// AIPending keeps the order it was given and skips the summarized skills.
func TestAIPendingSkipsTheSummarized(t *testing.T) {
	f := newFixture(t)
	f.installLock(map[string]map[string]string{"sec-audit": secSkillFiles(secDesc), "other": {"SKILL.md": "---\nname: other\ndescription: Other.\n---\n"}})
	configureAI(t, f)
	fake := &fakeSummarizer{summary: aiSummary}
	a := aiApp(t, f, fake, "es")
	if err := a.AcceptAINotice(bg, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	sec, other := skillNamed(t, f, "sec-audit"), skillNamed(t, f, "other")
	if _, _, err := a.SummarizeWithAI(bg, sec, shownOf(a)); err != nil {
		t.Fatal(err)
	}
	got := a.AIPending([]domain.Skill{sec, other})
	if names := []string{}; len(got) != 1 || !slices.Contains(append(names, got[0].Name), "other") {
		t.Errorf("AIPending = %v, want only other", got)
	}
}
