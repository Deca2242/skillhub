package text_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/adapters/github"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

func TestGitHubCurlMessages(t *testing.T) {
	resetAt := time.Date(2026, 12, 22, 16, 45, 0, 0, time.UTC)
	wantTime := resetAt.Local().Format("15:04")

	t.Run("spanish", func(t *testing.T) {
		text.UseLanguage("es")
		// Authenticated messages match the baseline word for word.
		authRL := &app.RefusalError{Kind: app.ErrRateLimited, Err: ports.ErrRateLimited}
		if got, _ := text.Refusal(authRL, app.Request{}); got != "se agotó el límite de uso de GitHub; vuelve a intentarlo más tarde" {
			t.Errorf("ES auth rate limit = %q", got)
		}
		if got := text.GitHubCheckError(ports.ErrRateLimited); got != ports.ErrRateLimited.Error() {
			t.Errorf("ES GitHubCheckError(auth rate limit) = %q, want %q", got, ports.ErrRateLimited.Error())
		}
		if text.HasGitHubCheckError(ports.ErrRateLimited) {
			t.Errorf("HasGitHubCheckError(auth rate limit) = true, want false")
		}
		reqRepo := app.Request{Action: app.ActionInstall, Install: &app.InstallRequest{Revision: app.Revision{Input: "acme/gone"}}}
		if got, _ := text.Refusal(&app.RefusalError{Kind: app.ErrRepoNotFound, Err: ports.ErrRepoNotFound}, reqRepo); got != "el repositorio acme/gone no existe en GitHub o no es visible con tu sesión de gh" {
			t.Errorf("ES auth 404 = %q", got)
		}
		unauth404 := &github.UnauthNotFoundError{Err: ports.ErrRepoNotFound}
		if got, _ := text.Refusal(&app.RefusalError{Kind: app.ErrRepoNotFound, Err: unauth404}, reqRepo); !strings.Contains(got, "sin sesión") || !strings.Contains(got, "gh auth login") {
			t.Errorf("ES unauth 404 = %q", got)
		}

		// Unauthenticated primary rate limit with reset time.
		rlWithReset := &github.RateLimitError{ResetAt: resetAt, Unauthenticated: true, Err: ports.ErrRateLimited}
		msg, ok := text.Refusal(&app.RefusalError{Kind: app.ErrRateLimited, Err: rlWithReset}, app.Request{})
		if !ok {
			t.Fatal("expected refusal message")
		}
		for _, want := range []string{"60", wantTime, "hora local", "gh auth login"} {
			if !strings.Contains(msg, want) {
				t.Errorf("ES rate limit with reset = %q, missing %q", msg, want)
			}
		}
		if !text.HasGitHubCheckError(rlWithReset) {
			t.Errorf("HasGitHubCheckError(unauth rate limit) = false, want true")
		}
		if got := text.GitHubCheckError(rlWithReset); got != msg {
			t.Errorf("ES GitHubCheckError = %q, want %q", got, msg)
		}

		// Unauthenticated secondary rate limit (Retry-After) never mentions 60/hour.
		rlSec := &github.RateLimitError{RetryAfter: 45 * time.Second, Unauthenticated: true, Err: ports.ErrRateLimited}
		msg, _ = text.Refusal(&app.RefusalError{Kind: app.ErrRateLimited, Err: rlSec}, app.Request{})
		if !strings.Contains(msg, "45 segundos") || strings.Contains(msg, "60") || !strings.Contains(msg, "gh auth login") {
			t.Errorf("ES secondary rate limit (45s) = %q", msg)
		}
		rlMin := &github.RateLimitError{RetryAfter: 120 * time.Second, Unauthenticated: true, Err: ports.ErrRateLimited}
		msg, _ = text.Refusal(&app.RefusalError{Kind: app.ErrRateLimited, Err: rlMin}, app.Request{})
		if !strings.Contains(msg, "2 minutos") || strings.Contains(msg, "60") || !strings.Contains(msg, "gh auth login") {
			t.Errorf("ES secondary rate limit (2m) = %q", msg)
		}

		rlNoReset := &github.RateLimitError{Unauthenticated: true, Err: ports.ErrRateLimited}
		msg, _ = text.Refusal(&app.RefusalError{Kind: app.ErrRateLimited, Err: rlNoReset}, app.Request{})
		for _, want := range []string{"60", "gh auth login"} {
			if !strings.Contains(msg, want) {
				t.Errorf("ES rate limit without reset = %q, missing %q", msg, want)
			}
		}

		noTool := &github.NoToolError{Err: fs.ErrNotExist}
		msg, ok = text.Refusal(&app.RefusalError{Kind: app.ErrNoGitHubTool, Err: noTool}, app.Request{})
		if !ok || !strings.Contains(msg, "gh") || !strings.Contains(msg, "curl") {
			t.Errorf("ES no tool refusal = %q (ok=%v), want gh and curl guidance", msg, ok)
		}
		if !text.HasGitHubCheckError(noTool) || text.GitHubCheckError(noTool) != msg {
			t.Errorf("ES GitHubCheckError(noTool) = %q", text.GitHubCheckError(noTool))
		}

		shaErr := &github.BlobSHAMismatchError{Repo: "acme/tools", Want: "a", Got: "b"}
		msg, ok = text.Refusal(&app.RefusalError{Kind: app.ErrBlobSHAMismatch, Err: shaErr}, app.Request{})
		if !ok || msg != "el contenido no coincide con su huella; no se instaló nada" {
			t.Errorf("ES blob sha mismatch = %q (ok=%v)", msg, ok)
		}
		if got := text.GitHubCheckError(shaErr); got != msg {
			t.Errorf("ES GitHubCheckError(shaErr) = %q, want %q", got, msg)
		}
	})

	t.Run("english", func(t *testing.T) {
		text.UseLanguage("en")
		t.Cleanup(func() { text.UseLanguage("es") })

		authRL := &app.RefusalError{Kind: app.ErrRateLimited, Err: ports.ErrRateLimited}
		if got, _ := text.Refusal(authRL, app.Request{}); got != "the GitHub usage limit was reached; try again later" {
			t.Errorf("EN auth rate limit = %q", got)
		}
		reqRepo := app.Request{Action: app.ActionInstall, Install: &app.InstallRequest{Revision: app.Revision{Input: "acme/gone"}}}
		if got, _ := text.Refusal(&app.RefusalError{Kind: app.ErrRepoNotFound, Err: ports.ErrRepoNotFound}, reqRepo); got != "the repository acme/gone does not exist on GitHub or is not visible with your gh session" {
			t.Errorf("EN auth 404 = %q", got)
		}
		unauth404 := &github.UnauthNotFoundError{Err: ports.ErrRepoNotFound}
		if got, _ := text.Refusal(&app.RefusalError{Kind: app.ErrRepoNotFound, Err: unauth404}, reqRepo); !strings.Contains(got, "without a session") || !strings.Contains(got, "gh auth login") {
			t.Errorf("EN unauth 404 = %q", got)
		}

		rlWithReset := &github.RateLimitError{ResetAt: resetAt, Unauthenticated: true, Err: ports.ErrRateLimited}
		msg, ok := text.Refusal(&app.RefusalError{Kind: app.ErrRateLimited, Err: rlWithReset}, app.Request{})
		if !ok {
			t.Fatal("expected refusal message")
		}
		for _, want := range []string{"60", wantTime, "local time", "gh auth login"} {
			if !strings.Contains(msg, want) {
				t.Errorf("EN rate limit with reset = %q, missing %q", msg, want)
			}
		}
		if got := text.GitHubCheckError(rlWithReset); got != msg {
			t.Errorf("EN GitHubCheckError = %q, want %q", got, msg)
		}

		rlSec := &github.RateLimitError{RetryAfter: 45 * time.Second, Unauthenticated: true, Err: ports.ErrRateLimited}
		msg, _ = text.Refusal(&app.RefusalError{Kind: app.ErrRateLimited, Err: rlSec}, app.Request{})
		if !strings.Contains(msg, "45 seconds") || strings.Contains(msg, "60") || !strings.Contains(msg, "gh auth login") {
			t.Errorf("EN secondary rate limit (45s) = %q", msg)
		}

		noTool := &github.NoToolError{Err: fs.ErrNotExist}
		msg, ok = text.Refusal(&app.RefusalError{Kind: app.ErrNoGitHubTool, Err: noTool}, app.Request{})
		if !ok || !strings.Contains(msg, "gh") || !strings.Contains(msg, "curl") {
			t.Errorf("EN no tool refusal = %q (ok=%v), want gh and curl guidance", msg, ok)
		}

		shaErr := &github.BlobSHAMismatchError{Repo: "acme/tools", Want: "a", Got: "b"}
		msg, ok = text.Refusal(&app.RefusalError{Kind: app.ErrBlobSHAMismatch, Err: shaErr}, app.Request{})
		if !ok || msg != "the content does not match its digest; nothing was installed" {
			t.Errorf("EN blob sha mismatch = %q (ok=%v)", msg, ok)
		}

		if got := text.GitHubCheckError(errors.New("plain error")); got != "plain error" {
			t.Errorf("EN GitHubCheckError(plain) = %q", got)
		}
	})
}
