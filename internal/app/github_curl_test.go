package app_test

import (
	"errors"
	"io/fs"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/adapters/github"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func TestGitHubCurlErrorsAreRefusals(t *testing.T) {
	t.Run("missing gh and curl maps to ErrNoGitHubTool", func(t *testing.T) {
		m := newMachine(t)
		m.publishTool()
		m.gh.Fail = func(fakes.Call) error {
			return &github.NoToolError{Err: fs.ErrNotExist}
		}
		_, err := m.app.ResolveInstall(bg, "acme/tools")
		var ref *app.RefusalError
		if !errors.As(err, &ref) || !errors.Is(err, app.ErrNoGitHubTool) {
			t.Fatalf("ResolveInstall = %v, want RefusalError with ErrNoGitHubTool", err)
		}
	})

	t.Run("unauthenticated rate limit preserves reset time", func(t *testing.T) {
		m := newMachine(t)
		m.publishTool()
		resetAt := time.Date(2026, 12, 22, 16, 45, 0, 0, time.UTC)
		m.gh.Fail = func(fakes.Call) error {
			return &github.RateLimitError{
				ResetAt:         resetAt,
				Unauthenticated: true,
				Err:             ports.ErrRateLimited,
			}
		}
		_, err := m.app.ResolveInstall(bg, "acme/tools")
		var ref *app.RefusalError
		if !errors.As(err, &ref) || !errors.Is(err, app.ErrRateLimited) {
			t.Fatalf("ResolveInstall = %v, want RefusalError with ErrRateLimited", err)
		}
		var rl interface {
			RateLimitReset() time.Time
			RateLimitUnauthenticated() bool
		}
		if !errors.As(ref.Err, &rl) {
			t.Fatalf("ref.Err (%T) does not expose rate limit info", ref.Err)
		}
		if !rl.RateLimitUnauthenticated() || !rl.RateLimitReset().Equal(resetAt) {
			t.Fatalf("got unauth=%v reset=%v, want true and %v", rl.RateLimitUnauthenticated(), rl.RateLimitReset(), resetAt)
		}
	})

	t.Run("blob sha mismatch maps to ErrBlobSHAMismatch", func(t *testing.T) {
		m := newMachine(t)
		m.publishTool()
		m.gh.Fail = func(fakes.Call) error {
			return &github.BlobSHAMismatchError{Repo: "acme/tools", Want: "aaa", Got: "bbb"}
		}
		_, err := m.app.ResolveInstall(bg, "acme/tools")
		var ref *app.RefusalError
		if !errors.As(err, &ref) || !errors.Is(err, app.ErrBlobSHAMismatch) {
			t.Fatalf("ResolveInstall = %v, want RefusalError with ErrBlobSHAMismatch", err)
		}
	})
}
