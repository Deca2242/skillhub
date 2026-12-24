package text_test

import (
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
)

func TestUseLaunchdNamesLaunchdInBothLanguages(t *testing.T) {
	t.Cleanup(func() { text.UseLanguage(text.LangES) })
	for _, lang := range []string{text.LangES, text.LangEN} {
		text.UseLanguage(lang)
		linux := text.CLIBgEnableShort
		text.UseLaunchd()
		all := strings.Join([]string{text.CLIBgEnableShort, text.CLIBgDisableShort, text.CLIFmtBgStatus,
			text.CLIFmtBgEnablePlan, text.CLIMsgBgEnabled, text.CLIMsgBgDisablePl}, "\n")
		for _, systemd := range []string{"systemd", "timer", "Timer", "unidades", "units", ".service"} {
			if strings.Contains(all, systemd) {
				t.Errorf("%s: a launchd text says %q:\n%s", lang, systemd, all)
			}
		}
		if !strings.Contains(text.CLIBgEnableShort, "launchd") || !strings.Contains(text.CLIFmtBgEnablePlan, "io.github.deca2242.skillhub.check.plist") {
			t.Errorf("%s: texts = %s", lang, all)
		}
		text.UseLanguage(lang)
		if text.CLIBgEnableShort != linux {
			t.Errorf("%s: choosing the language again did not restore %q", lang, linux)
		}
	}
}

// Removing a clone has its own words: why, and what the user can do.
func TestRemovingACloneSaysWhyMacOSRefuses(t *testing.T) {
	t.Cleanup(func() { text.UseLanguage(text.LangES) })
	err := &app.RefusalError{Kind: app.ErrCloneACLs, Err: app.ErrCloneACLs}
	req := app.Request{Action: app.ActionRemove, Key: "git:x"}
	for lang, want := range map[string]string{text.LangES: "(ACL)", text.LangEN: "(ACLs)"} {
		text.UseLanguage(lang)
		for _, f := range []func(error, app.Request) (string, bool){text.Refusal, text.TUIRefusal} {
			if msg, ok := f(err, req); !ok || msg != text.CloneRemoveUnsupported || !strings.Contains(msg, want) {
				t.Errorf("%s: refusal = %q, %v", lang, msg, ok)
			}
		}
	}
}

func TestCloneRefusalSaysMacOSDoesNotDoItYet(t *testing.T) {
	t.Cleanup(func() { text.UseLanguage(text.LangES) })
	err := &app.RefusalError{Kind: app.ErrCloneUnsupported, Err: app.ErrCloneUnsupported}
	for lang, want := range map[string]string{text.LangES: "en macOS todavía no", text.LangEN: "not done on macOS yet"} {
		text.UseLanguage(lang)
		req := app.Request{Action: app.ActionRemove, Key: "git:x"}
		for _, f := range []func(error, app.Request) (string, bool){text.Refusal, text.TUIRefusal} {
			if msg, ok := f(err, req); !ok || !strings.Contains(msg, want) {
				t.Errorf("%s: refusal = %q, %v; want %q", lang, msg, ok, want)
			}
		}
		if !strings.Contains(text.CloneUnsupported, want) {
			t.Errorf("%s: CloneUnsupported = %q", lang, text.CloneUnsupported)
		}
	}
}
