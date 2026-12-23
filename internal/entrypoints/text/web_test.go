package text_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/httpsget"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/updates"
)

// Every kind of website failure has its own words in both languages, none of
// them the raw error, none claiming that an install did not happen.
func TestEveryWebsiteCheckFailureHasItsWords(t *testing.T) {
	causes := []error{
		&httpsget.Error{Reason: httpsget.ReasonOffline}, install.ErrNoIndex, install.ErrWebLimits,
		install.ErrDigestMismatch, install.ErrUnsupportedArtifact, install.ErrUnsafeFile,
		fmt.Errorf("something else"),
	}
	for _, lang := range []string{text.LangES, text.LangEN} {
		text.UseLanguage(lang)
		t.Cleanup(func() { text.UseLanguage(text.LangES) })
		seen := map[string]bool{}
		for _, c := range causes {
			got := text.WebCheckError(fmt.Errorf("download x: %w", c))
			if got == "" || seen[got] || strings.Contains(got, c.Error()) || strings.Contains(got, "download x") {
				t.Errorf("%s: WebCheckError(%v) = %q", lang, c, got)
			}
			if strings.Contains(got, "se instaló nada") || strings.Contains(got, "Nothing was installed") {
				t.Errorf("%s: a check speaks of installing: %q", lang, got)
			}
			seen[got] = true
		}
		for _, r := range []app.UncheckedReason{app.UncheckedNoWebDigest, app.UncheckedNoWebSite, app.UncheckedWebSource} {
			got := text.WebUncheckedReason(r)
			if seen[got] || strings.Contains(got, "digest") {
				t.Errorf("%s: %s = %q", lang, r, got)
			}
			seen[got] = true
		}
		for _, e := range []error{updates.ErrNoWebDigest, updates.ErrNoWebSite} {
			if got := text.WebUncheckable(e); !seen[got] {
				t.Errorf("%s: WebUncheckable(%v) = %q", lang, e, got)
			}
		}
	}
}
