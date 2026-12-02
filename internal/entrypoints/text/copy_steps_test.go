package text

import (
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
)

func TestNoPlanStepIsWrittenWithFormatErrorsInEitherLanguage(t *testing.T) {
	for _, lang := range []string{"es", "en"} {
		UseLanguage(lang)
		for k := range stepKinds {
			got := Step(app.Step{Kind: k, Src: "s", Dst: "d", Path: "/p", Target: "t", Name: "n"})
			if strings.Contains(got, "%!") || got == "" {
				t.Errorf("%s/%s: %q", lang, k, got)
			}
		}
	}
	UseLanguage("es")
}

func TestTheSummaryOfACopyFollowsTheLayoutThatIsApplied(t *testing.T) {
	for _, lang := range []string{"es", "en"} {
		UseLanguage(lang)
		npx := TUIPlanSummary(app.Proposal{Request: app.Request{Action: app.ActionCopy}, Copy: &app.CopyPreview{From: "/o", Layout: "npx"}}, nil)
		inv := TUIPlanSummary(app.Proposal{Request: app.Request{Action: app.ActionCopy}, Copy: &app.CopyPreview{From: "/o", Layout: app.CopyLayoutInverted}}, nil)
		a, b := strings.Join(npx.Lines, "\n"), strings.Join(inv.Lines, "\n")
		if !strings.Contains(a, ".agents/skills") || strings.Index(a, ".agents/skills") > strings.Index(a, ".claude/skills") {
			t.Errorf("%s npx: %s", lang, a)
		}
		if !strings.Contains(b, ".claude/skills") || strings.Index(b, ".claude/skills") > strings.Index(b, ".agents/skills") {
			t.Errorf("%s inverted: %s", lang, b)
		}
	}
	UseLanguage("es")
}

func TestARefusedSourceIsToldWithTheNameOfTheSkill(t *testing.T) {
	for _, lang := range []string{"es", "en"} {
		UseLanguage(lang)
		msg, ok := Refusal(&app.RefusalError{Kind: app.ErrCopySource, Related: []string{"bad"}}, app.Request{})
		if !ok || !strings.Contains(msg, "bad") {
			t.Errorf("%s: %q", lang, msg)
		}
	}
	UseLanguage("es")
}
