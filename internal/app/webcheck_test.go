package app_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/httpsget"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/staging"
)

// check hands the errors of a website wrapped several times over; each maps
// to the kind the entrypoints have words for, and any other to nil.
func TestWebCheckProblemNamesTheKindOfAWrappedError(t *testing.T) {
	for _, tt := range []struct {
		name  string
		cause error
		want  error
	}{
		{"offline", &httpsget.Error{Reason: httpsget.ReasonOffline}, app.ErrSiteUnavailable},
		{"http error", &httpsget.Error{Reason: httpsget.ReasonHTTP, Status: 500}, app.ErrSiteUnavailable},
		{"no index", install.ErrNoIndex, app.ErrNoWellKnown},
		{"limits", install.ErrWebLimits, app.ErrWebTooLarge},
		{"staging limits", staging.ErrLimitsExceeded, app.ErrWebTooLarge},
		{"too large a body", fmt.Errorf("%w: %w", install.ErrWebLimits, &httpsget.Error{Reason: httpsget.ReasonTooLarge}), app.ErrWebTooLarge},
		{"digest", install.ErrDigestMismatch, app.ErrWebDigestMismatch},
		{"archive", install.ErrUnsupportedArtifact, app.ErrWebArchive},
		{"unsafe file", install.ErrUnsafeFile, app.ErrUnsafeWebFile},
		{"unsupported entry", staging.ErrUnsupportedEntry, app.ErrUnsafeWebFile},
		{"unknown", errors.New("disk on fire"), nil},
		{"none", nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cause
			if err != nil {
				err = fmt.Errorf("read the index of https://x.example: %w", fmt.Errorf("download a: %w", err))
			}
			if got := app.WebCheckProblem(err); got != tt.want {
				t.Errorf("WebCheckProblem(%v) = %v, want %v", err, got, tt.want)
			}
		})
	}
}

// The hosts of the website skills come from the lock; no other source is
// listed.
func TestWebSkillsNamesTheSiteOfEachWebsiteSkill(t *testing.T) {
	w := newWebMachine(t)
	got, err := w.app.WebSkills()
	must(t, err)
	if len(got) != 1 || got[tasteID] != "uizze.sh" {
		t.Errorf("WebSkills = %v", got)
	}
}
