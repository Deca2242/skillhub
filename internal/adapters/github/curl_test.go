package github_test

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/adapters/github"
	"github.com/Deca2242/skillhub/internal/adapters/proc"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

func computeGitBlobSHA(content []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(content))
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}

func curlResp(status string, headers map[string]string, body []byte) []byte {
	var b strings.Builder
	b.WriteString("HTTP/2 ")
	b.WriteString(status)
	b.WriteString("\r\n")
	for k, v := range headers {
		b.WriteString(k)
		b.WriteString(": ")
		b.WriteString(v)
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	return append([]byte(b.String()), body...)
}

type scriptedRunner struct {
	mu      sync.Mutex
	handler func(ctx context.Context, cmd ports.Command) (ports.Result, error)
	cmds    []ports.Command
}

func newScriptedRunner(fn func(ctx context.Context, cmd ports.Command) (ports.Result, error)) *scriptedRunner {
	return &scriptedRunner{handler: fn}
}

func (r *scriptedRunner) Run(ctx context.Context, cmd ports.Command) (ports.Result, error) {
	c := cmd
	c.Args = slices.Clone(cmd.Args)
	c.Env = slices.Clone(cmd.Env)
	r.mu.Lock()
	r.cmds = append(r.cmds, c)
	fn := r.handler
	r.mu.Unlock()
	return fn(ctx, cmd)
}

func (r *scriptedRunner) commands() []ports.Command {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.cmds)
}

func curlURLArg(args []string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "--url" {
			return args[i+1]
		}
	}
	return ""
}

func headerValues(args []string, name string) []string {
	var out []string
	prefix := strings.ToLower(name) + ":"
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-H" || args[i] == "--header" {
			if strings.HasPrefix(strings.ToLower(args[i+1]), prefix) {
				out = append(out, strings.TrimSpace(args[i+1][len(prefix):]))
			}
		}
	}
	return out
}

func hasFlagValue(args []string, flag, want string) bool {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag && args[i+1] == want {
			return true
		}
	}
	return false
}

func assertSafeCurlCommand(t *testing.T, cmd ports.Command) {
	t.Helper()
	if cmd.Name != "curl" {
		t.Fatalf("command name = %q, want curl", cmd.Name)
	}
	if len(cmd.Args) == 0 || cmd.Args[0] != "-q" {
		t.Fatalf("curl args must start with -q: %q", cmd.Args)
	}
	for _, flag := range []string{"--silent", "--show-error", "--globoff", "--location", "-i", "--suppress-connect-headers"} {
		if !slices.Contains(cmd.Args, flag) {
			t.Errorf("curl args missing %s: %q", flag, cmd.Args)
		}
	}
	if !hasFlagValue(cmd.Args, "--proto", "=https") {
		t.Errorf("curl args missing --proto =https: %q", cmd.Args)
	}
	if !hasFlagValue(cmd.Args, "--max-redirs", "0") {
		t.Errorf("curl args missing --max-redirs 0: %q", cmd.Args)
	}
	if !hasFlagValue(cmd.Args, "--max-time", "30") {
		t.Errorf("curl args missing --max-time 30: %q", cmd.Args)
	}
	if !slices.Contains(cmd.Args, "--max-filesize") {
		t.Errorf("curl args missing --max-filesize: %q", cmd.Args)
	}
	if slices.Contains(cmd.Args, "--fail") || slices.Contains(cmd.Args, "-f") {
		t.Errorf("curl args must not use --fail (need 3xx/4xx headers and body): %q", cmd.Args)
	}
	for _, forbidden := range []string{"-n", "--netrc", "--netrc-optional", "--netrc-file", "-u", "--user", "--oauth2-bearer"} {
		if slices.Contains(cmd.Args, forbidden) {
			t.Errorf("curl args must not pass credential flag %s: %q", forbidden, cmd.Args)
		}
	}
	if auth := headerValues(cmd.Args, "Authorization"); len(auth) > 0 {
		t.Errorf("curl args must not send Authorization header: %q", auth)
	}
	if ua := headerValues(cmd.Args, "User-Agent"); len(ua) != 1 || ua[0] != "skillhub" {
		t.Errorf("curl User-Agent = %q, want [\"skillhub\"]", ua)
	}
	if !cmd.NoTerminal {
		t.Errorf("curl command must set NoTerminal: true")
	}
	for _, key := range []string{"GH_TOKEN=", "GITHUB_TOKEN=", "GH_ENTERPRISE_TOKEN=", "GITHUB_ENTERPRISE_TOKEN=", "GH_CONFIG_DIR=", "GITHUB_API_URL=", "NETRC=", "CURL_HOME="} {
		if !slices.Contains(cmd.Env, key) {
			t.Errorf("curl env missing %q override: %q", key, cmd.Env)
		}
	}
}

func TestCurlFallback_WhenGHMissing(t *testing.T) {
	runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name == "gh" {
			return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
		}
		assertSafeCurlCommand(t, cmd)
		u := curlURLArg(cmd.Args)
		if u != "https://api.github.com/repos/owner/repo" {
			return ports.Result{ExitCode: -1}, fmt.Errorf("unexpected URL %q", u)
		}
		return ports.Result{Stdout: curlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
	})
	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}

	branch, err := client.DefaultBranch(context.Background(), "owner/repo")
	if err != nil {
		t.Fatalf("DefaultBranch: %v", err)
	}
	if branch != "main" {
		t.Fatalf("branch = %q, want main", branch)
	}

	// Second call must go straight to curl without probing gh again.
	if _, err := client.DefaultBranch(context.Background(), "owner/repo"); err != nil {
		t.Fatalf("second DefaultBranch: %v", err)
	}
	cmds := runner.commands()
	if len(cmds) != 3 || cmds[0].Name != "gh" || cmds[1].Name != "curl" || cmds[2].Name != "curl" {
		names := make([]string, len(cmds))
		for i, c := range cmds {
			names[i] = c.Name
		}
		t.Fatalf("commands = %v, want [gh curl curl]", names)
	}
}

func TestCurlFallback_WhenGHNotLoggedIn(t *testing.T) {
	cases := []string{
		"To get started with GitHub CLI, please run:  gh auth login",
		"You are not logged into any GitHub hosts. To log in, run: gh auth login",
		"not logged in",
		"gh: To use GitHub CLI in a GitHub Actions workflow, set the GH_TOKEN environment variable.",
	}
	for _, stderr := range cases {
		t.Run(stderr, func(t *testing.T) {
			runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
				if cmd.Name == "gh" {
					return ports.Result{ExitCode: 4, Stderr: []byte(stderr)}, nil
				}
				assertSafeCurlCommand(t, cmd)
				return ports.Result{Stdout: curlResp("200 OK", nil, []byte(`{"default_branch":"trunk"}`))}, nil
			})
			client, err := github.New(runner, newTestPaths(t))
			if err != nil {
				t.Fatal(err)
			}
			branch, err := client.DefaultBranch(context.Background(), "owner/repo")
			if err != nil {
				t.Fatalf("DefaultBranch: %v", err)
			}
			if branch != "trunk" {
				t.Fatalf("branch = %q, want trunk", branch)
			}
			cmds := runner.commands()
			if len(cmds) != 2 || cmds[0].Name != "gh" || cmds[1].Name != "curl" {
				t.Fatalf("got %d commands, want [gh curl]", len(cmds))
			}
		})
	}
}

func TestCurlFallback_DoesNotSwitchOnAuthenticated401Or403(t *testing.T) {
	cases := []struct {
		name    string
		status  string
		headers map[string]string
		body    string
		wantErr error
	}{
		{
			name:    "401 with session",
			status:  "401 Unauthorized",
			body:    `{"message":"Bad credentials"}`,
			wantErr: ports.ErrNotAuthenticated,
		},
		{
			name:    "403 rate limit with session",
			status:  "403 Forbidden",
			headers: map[string]string{"X-RateLimit-Remaining": "0"},
			body:    `{"message":"API rate limit exceeded"}`,
			wantErr: ports.ErrRateLimited,
		},
		{
			name:   "403 generic with session",
			status: "403 Forbidden",
			body:   `{"message":"Forbidden"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
				if cmd.Name == "curl" {
					t.Fatalf("must not fall back to curl on %s", tc.name)
				}
				return ports.Result{
					ExitCode: 1,
					Stdout:   ghAPIResp(tc.status, tc.headers, []byte(tc.body)),
					Stderr:   []byte("gh: HTTP error"),
				}, nil
			})
			client, err := github.New(runner, newTestPaths(t))
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.DefaultBranch(context.Background(), "owner/repo")
			if err == nil {
				t.Fatal("expected error")
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
			// A second call must also stay on gh.
			_, _ = client.DefaultBranch(context.Background(), "owner/repo")
			for _, cmd := range runner.commands() {
				if cmd.Name != "gh" {
					t.Errorf("command = %q, want gh only", cmd.Name)
				}
			}
		})
	}
}

func TestCurlFallback_DecidesOnceConcurrently(t *testing.T) {
	var curlCalls atomic.Int32
	var ghAfterCurl atomic.Int32
	var sawCurl atomic.Bool
	runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name == "gh" {
			if sawCurl.Load() {
				ghAfterCurl.Add(1)
			}
			return ports.Result{ExitCode: 4, Stderr: []byte("To get started with GitHub CLI, please run: gh auth login")}, nil
		}
		sawCurl.Store(true)
		curlCalls.Add(1)
		return ports.Result{Stdout: curlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
	})
	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}

	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			repo := fmt.Sprintf("owner/repo-%d", i)
			b, err := client.DefaultBranch(context.Background(), repo)
			if err != nil {
				errs <- err
				return
			}
			if b != "main" {
				errs <- fmt.Errorf("branch = %q", b)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent DefaultBranch: %v", err)
	}
	if curlCalls.Load() != n {
		t.Errorf("curl calls = %d, want %d", curlCalls.Load(), n)
	}
	// After curl has started, later calls skip gh directly.
	ghAfterCurl.Store(0)
	if _, err := client.DefaultBranch(context.Background(), "owner/after"); err != nil {
		t.Fatalf("after call: %v", err)
	}
	if ghAfterCurl.Load() != 0 {
		t.Errorf("gh called %d times after useCurl was set, want 0", ghAfterCurl.Load())
	}
}

func TestCurlFallback_GHWithSessionRunsAll8InParallelFromFirstCall(t *testing.T) {
	const total = 8
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	allEntered := make(chan struct{})

	runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name != "gh" {
			t.Errorf("unexpected %s call with gh session", cmd.Name)
		}
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if cur == total {
			close(allEntered)
		}
		select {
		case <-allEntered:
		case <-time.After(2 * time.Second):
		}
		inFlight.Add(-1)
		return ports.Result{Stdout: ghAPIResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
	})
	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, total)
	for i := range total {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := client.DefaultBranch(context.Background(), fmt.Sprintf("owner/repo-%d", i)); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("parallel gh call: %v", err)
	}
	if got := maxInFlight.Load(); got != total {
		t.Fatalf("max overlapping gh calls on first batch = %d, want %d", got, total)
	}
}

func TestCurlFallback_ProxyConnectAnd1xxSkipped(t *testing.T) {
	connectBlock := []byte("HTTP/1.1 200 Connection established\r\nProxy-Agent: test-proxy\r\n\r\n")
	earlyHints := []byte("HTTP/2 103 Early Hints\r\nLink: </x>; rel=preload\r\n\r\n")
	resetEpoch := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC).Unix()

	t.Run("200 after CONNECT", func(t *testing.T) {
		resp := append(append([]byte(nil), connectBlock...), curlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))...)
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			assertSafeCurlCommand(t, cmd)
			return ports.Result{Stdout: resp}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		br, err := client.DefaultBranch(context.Background(), "owner/repo")
		if err != nil || br != "main" {
			t.Fatalf("DefaultBranch = (%q, %v), want (main, nil)", br, err)
		}
	})

	t.Run("403 rate limit after CONNECT", func(t *testing.T) {
		body := curlResp("403 Forbidden", map[string]string{
			"X-RateLimit-Remaining": "0",
			"X-RateLimit-Reset":     strconv.FormatInt(resetEpoch, 10),
		}, []byte(`{"message":"API rate limit exceeded"}`))
		resp := append(append([]byte(nil), connectBlock...), body...)
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{Stdout: resp}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.DefaultBranch(context.Background(), "owner/repo")
		var rl *github.RateLimitError
		if !errors.As(err, &rl) || !rl.Unauthenticated || !rl.ResetAt.Equal(time.Unix(resetEpoch, 0)) {
			t.Fatalf("got err=%v, want unauthenticated RateLimitError with reset %d", err, resetEpoch)
		}
	})

	t.Run("302 redirect after CONNECT", func(t *testing.T) {
		var calls int
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			calls++
			if calls == 1 {
				redir := curlResp("302 Found", map[string]string{"Location": "https://api.github.com/repositories/99"}, nil)
				return ports.Result{ExitCode: 47, Stdout: append(append([]byte(nil), connectBlock...), redir...)}, nil
			}
			return ports.Result{Stdout: curlResp("200 OK", nil, []byte(`{"default_branch":"trunk"}`))}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		br, err := client.DefaultBranch(context.Background(), "old/repo")
		if err != nil || br != "trunk" || calls != 2 {
			t.Fatalf("got (%q, %v) calls=%d, want (trunk, nil) calls=2", br, err, calls)
		}
	})

	t.Run("103 Early Hints before 200", func(t *testing.T) {
		resp := append(append([]byte(nil), earlyHints...), curlResp("200 OK", nil, []byte(`{"default_branch":"dev"}`))...)
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{Stdout: resp}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		br, err := client.DefaultBranch(context.Background(), "owner/repo")
		if err != nil || br != "dev" {
			t.Fatalf("got (%q, %v), want (dev, nil)", br, err)
		}
	})
}

func TestCurlFallback_GHNoSessionAndCurlMissingReportsSession(t *testing.T) {
	var ghCalls, curlCalls atomic.Int32
	runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name == "gh" {
			ghCalls.Add(1)
			return ports.Result{ExitCode: 4, Stderr: []byte("To get started with GitHub CLI, please run: gh auth login")}, nil
		}
		curlCalls.Add(1)
		return ports.Result{ExitCode: -1}, fmt.Errorf("run curl: %w", fs.ErrNotExist)
	})
	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		_, err := client.DefaultBranch(context.Background(), "owner/repo")
		if !errors.Is(err, ports.ErrNotAuthenticated) {
			t.Fatalf("got %v, want ports.ErrNotAuthenticated", err)
		}
		if errors.Is(err, github.ErrNoGitHubTool) {
			t.Fatalf("must not report ErrNoGitHubTool when gh is installed without session: %v", err)
		}
	}
	// useCurl must NOT have been set because curl never started.
	if ghCalls.Load() != 2 || curlCalls.Load() != 2 {
		t.Fatalf("ghCalls=%d curlCalls=%d, want 2 and 2", ghCalls.Load(), curlCalls.Load())
	}
}

func TestCurlFallback_Redirects(t *testing.T) {
	cases := []struct {
		name     string
		hops     func(url string) (int, ports.Result)
		wantErr  error
		wantCall int
		wantBr   string
	}{
		{
			name: "valid single redirect exit 47",
			hops: func(u string) (int, ports.Result) {
				if u == "https://api.github.com/repos/old/repo" {
					return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://api.github.com/repositories/123"}, nil)}
				}
				return 0, ports.Result{Stdout: curlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}
			},
			wantCall: 2,
			wantBr:   "main",
		},
		{
			name: "valid two redirects including relative",
			hops: func(u string) (int, ports.Result) {
				switch u {
				case "https://api.github.com/repos/old/repo":
					return 0, ports.Result{Stdout: curlResp("302 Found", map[string]string{"Location": "/repositories/123"}, nil)}
				case "https://api.github.com/repositories/123":
					return 47, ports.Result{ExitCode: 47, Stdout: curlResp("307 Temporary Redirect", map[string]string{"Location": "https://api.github.com/repos/new/repo"}, nil)}
				default:
					return 0, ports.Result{Stdout: curlResp("200 OK", nil, []byte(`{"default_branch":"dev"}`))}
				}
			},
			wantCall: 3,
			wantBr:   "dev",
		},
		{
			name: "three redirects refused",
			hops: func(u string) (int, ports.Result) {
				switch u {
				case "https://api.github.com/repos/old/repo":
					return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://api.github.com/repositories/1"}, nil)}
				case "https://api.github.com/repositories/1":
					return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://api.github.com/repositories/2"}, nil)}
				default:
					return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://api.github.com/repositories/3"}, nil)}
				}
			},
			wantErr:  github.ErrRedirectRefused,
			wantCall: 3,
		},
		{
			name: "redirect to other host refused",
			hops: func(string) (int, ports.Result) {
				return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://evil.example/repos/a/b"}, nil)}
			},
			wantErr:  github.ErrRedirectRefused,
			wantCall: 1,
		},
		{
			name: "redirect to lookalike host refused",
			hops: func(string) (int, ports.Result) {
				return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://api.github.com.evil.example/repos/a/b"}, nil)}
			},
			wantErr:  github.ErrRedirectRefused,
			wantCall: 1,
		},
		{
			name: "redirect to http refused",
			hops: func(string) (int, ports.Result) {
				return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "http://api.github.com/repositories/1"}, nil)}
			},
			wantErr:  github.ErrRedirectRefused,
			wantCall: 1,
		},
		{
			name: "redirect with port refused",
			hops: func(string) (int, ports.Result) {
				return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://api.github.com:8443/repositories/1"}, nil)}
			},
			wantErr:  github.ErrRedirectRefused,
			wantCall: 1,
		},
		{
			name: "redirect with credentials refused",
			hops: func(string) (int, ports.Result) {
				return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://user:pass@api.github.com/repositories/1"}, nil)}
			},
			wantErr:  github.ErrRedirectRefused,
			wantCall: 1,
		},
		{
			name: "redirect with fragment refused",
			hops: func(string) (int, ports.Result) {
				return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://api.github.com/repositories/1#frag"}, nil)}
			},
			wantErr:  github.ErrRedirectRefused,
			wantCall: 1,
		},
		{
			name: "redirect loop refused",
			hops: func(u string) (int, ports.Result) {
				if u == "https://api.github.com/repos/old/repo" {
					return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://api.github.com/repositories/loop"}, nil)}
				}
				return 47, ports.Result{ExitCode: 47, Stdout: curlResp("301 Moved Permanently", map[string]string{"Location": "https://api.github.com/repos/old/repo"}, nil)}
			},
			wantErr:  github.ErrRedirectRefused,
			wantCall: 2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
				if cmd.Name == "gh" {
					return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
				}
				calls++
				assertSafeCurlCommand(t, cmd)
				_, res := tc.hops(curlURLArg(cmd.Args))
				return res, nil
			})
			client, err := github.New(runner, newTestPaths(t))
			if err != nil {
				t.Fatal(err)
			}
			br, err := client.DefaultBranch(context.Background(), "old/repo")
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("got err=%v, want %v", err, tc.wantErr)
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected err: %v", err)
				}
				if br != tc.wantBr {
					t.Fatalf("branch = %q, want %q", br, tc.wantBr)
				}
			}
			if calls != tc.wantCall {
				t.Fatalf("curl calls = %d, want %d", calls, tc.wantCall)
			}
		})
	}
}

func TestCurlFallback_OversizedAndInvalidJSON(t *testing.T) {
	t.Run("curl exit 63 max-filesize", func(t *testing.T) {
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{ExitCode: 63, Stderr: []byte("curl: (63) Maximum file size exceeded")}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.DefaultBranch(context.Background(), "owner/repo")
		if !errors.Is(err, github.ErrResponseTooLarge) {
			t.Fatalf("got %v, want ErrResponseTooLarge", err)
		}
	})

	t.Run("body over cap with exit 0", func(t *testing.T) {
		huge := make([]byte, github.MaxCurlResponseBytes+1)
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{Stdout: curlResp("200 OK", nil, huge)}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.DefaultBranch(context.Background(), "owner/repo")
		if !errors.Is(err, github.ErrResponseTooLarge) {
			t.Fatalf("got %v, want ErrResponseTooLarge", err)
		}
	})

	t.Run("invalid JSON", func(t *testing.T) {
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{Stdout: curlResp("200 OK", nil, []byte(`{not json`))}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.DefaultBranch(context.Background(), "owner/repo"); err == nil {
			t.Fatal("expected JSON decode error")
		}
	})

	t.Run("exit 0 without HTTP headers rejected", func(t *testing.T) {
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{Stdout: []byte(`{"default_branch":"main"}`)}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.DefaultBranch(context.Background(), "owner/repo"); err == nil {
			t.Fatal("expected error when curl output lacks HTTP headers")
		}
	})
}

func TestCurlFallback_ErrorsAndRateLimit(t *testing.T) {
	resetEpoch := time.Date(2026, 12, 22, 14, 30, 0, 0, time.UTC).Unix()

	t.Run("403 rate limit with reset header", func(t *testing.T) {
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{
				Stdout: curlResp("403 Forbidden", map[string]string{
					"X-RateLimit-Remaining": "0",
					"X-RateLimit-Reset":     strconv.FormatInt(resetEpoch, 10),
				}, []byte(`{"message":"API rate limit exceeded"}`)),
			}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.DefaultBranch(context.Background(), "owner/repo")
		if !errors.Is(err, ports.ErrRateLimited) {
			t.Fatalf("got %v, want ErrRateLimited", err)
		}
		var rl *github.RateLimitError
		if !errors.As(err, &rl) {
			t.Fatalf("got %T, want *github.RateLimitError", err)
		}
		if !rl.Unauthenticated {
			t.Errorf("Unauthenticated = false, want true")
		}
		if want := time.Unix(resetEpoch, 0); !rl.ResetAt.Equal(want) {
			t.Errorf("ResetAt = %v, want %v", rl.ResetAt, want)
		}
	})

	t.Run("403 rate limit without reset header", func(t *testing.T) {
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{
				Stdout: curlResp("403 Forbidden", map[string]string{
					"X-RateLimit-Remaining": "0",
				}, []byte(`{"message":"API rate limit exceeded"}`)),
			}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.DefaultBranch(context.Background(), "owner/repo")
		if !errors.Is(err, ports.ErrRateLimited) {
			t.Fatalf("got %v, want ErrRateLimited", err)
		}
		var rl *github.RateLimitError
		if !errors.As(err, &rl) {
			t.Fatalf("got %T, want *github.RateLimitError", err)
		}
		if !rl.Unauthenticated || !rl.ResetAt.IsZero() {
			t.Errorf("got Unauthenticated=%v ResetAt=%v, want true and zero", rl.Unauthenticated, rl.ResetAt)
		}
	})

	t.Run("404 repo root and ref", func(t *testing.T) {
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{Stdout: curlResp("404 Not Found", nil, []byte(`{"message":"Not Found"}`))}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.DefaultBranch(context.Background(), "owner/missing"); !errors.Is(err, ports.ErrRepoNotFound) {
			t.Errorf("DefaultBranch 404 = %v, want ErrRepoNotFound", err)
		}
		sha := strings.Repeat("a", 40)
		if _, err := client.Blob(context.Background(), "owner/repo", sha); !errors.Is(err, ports.ErrRepoNotFound) {
			// disambiguateNotFound checks DefaultBranch which also 404s.
			t.Errorf("Blob 404 when repo missing = %v, want ErrRepoNotFound", err)
		}
	})

	t.Run("403 secondary rate limit with retry-after ignores reset", func(t *testing.T) {
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{
				Stdout: curlResp("403 Forbidden", map[string]string{
					"Retry-After":       "45",
					"X-RateLimit-Reset": strconv.FormatInt(resetEpoch, 10),
				}, []byte(`{"message":"You have exceeded a secondary rate limit"}`)),
			}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.DefaultBranch(context.Background(), "owner/repo")
		var rl *github.RateLimitError
		if !errors.As(err, &rl) {
			t.Fatalf("got %T, want *github.RateLimitError", err)
		}
		if !rl.Unauthenticated || rl.RetryAfter != 45*time.Second || !rl.ResetAt.IsZero() {
			t.Fatalf("got unauth=%v retryAfter=%v reset=%v, want true, 45s, zero", rl.Unauthenticated, rl.RetryAfter, rl.ResetAt)
		}
	})

	t.Run("404 repo root without session is UnauthNotFoundError", func(t *testing.T) {
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{Stdout: curlResp("404 Not Found", nil, []byte(`{"message":"Not Found"}`))}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.DefaultBranch(context.Background(), "owner/missing")
		if !errors.Is(err, ports.ErrRepoNotFound) {
			t.Fatalf("got %v, want ErrRepoNotFound", err)
		}
		var unf interface{ UnauthenticatedNotFound() bool }
		if !errors.As(err, &unf) || !unf.UnauthenticatedNotFound() {
			t.Fatalf("error %T does not mark UnauthenticatedNotFound()", err)
		}
	})

	t.Run("both gh and curl missing", func(t *testing.T) {
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			return ports.Result{ExitCode: -1}, fmt.Errorf("run %s: %w", cmd.Name, fs.ErrNotExist)
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.DefaultBranch(context.Background(), "owner/repo")
		if !errors.Is(err, github.ErrNoGitHubTool) {
			t.Fatalf("got %v, want ErrNoGitHubTool", err)
		}
		var tm interface{ GitHubToolMissing() bool }
		if !errors.As(err, &tm) || !tm.GitHubToolMissing() {
			t.Fatalf("error %T does not report GitHubToolMissing() == true", err)
		}
	})
}

func TestCurlFallback_BlobVerifiesSHA(t *testing.T) {
	goodContent := []byte("# Skill\nHello world\n")
	goodSHA := computeGitBlobSHA(goodContent)
	badContent := []byte("# Tampered\n")

	t.Run("matching sha succeeds", func(t *testing.T) {
		payload, _ := json.Marshal(map[string]string{
			"encoding": "base64",
			"content":  base64.StdEncoding.EncodeToString(goodContent),
		})
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			assertSafeCurlCommand(t, cmd)
			return ports.Result{Stdout: curlResp("200 OK", nil, payload)}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		got, err := client.Blob(context.Background(), "owner/repo", goodSHA)
		if err != nil {
			t.Fatalf("Blob: %v", err)
		}
		if string(got) != string(goodContent) {
			t.Fatalf("got %q, want %q", got, goodContent)
		}
	})

	t.Run("mismatched sha rejected with typed error", func(t *testing.T) {
		payload, _ := json.Marshal(map[string]string{
			"encoding": "base64",
			"content":  base64.StdEncoding.EncodeToString(badContent),
		})
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			return ports.Result{Stdout: curlResp("200 OK", nil, payload)}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.Blob(context.Background(), "owner/repo", goodSHA)
		if !errors.Is(err, github.ErrBlobSHAMismatch) {
			t.Fatalf("got %v, want ErrBlobSHAMismatch", err)
		}
		var me *github.BlobSHAMismatchError
		if !errors.As(err, &me) {
			t.Fatalf("got %T, want *github.BlobSHAMismatchError", err)
		}
		if me.Want != goodSHA || me.Got != computeGitBlobSHA(badContent) {
			t.Errorf("mismatch = %+v, want=%s got=%s", me, goodSHA, computeGitBlobSHA(badContent))
		}
	})
}

func TestCurlFallback_TreeValidationAndETag(t *testing.T) {
	const (
		repo      = "owner/repo"
		commitSHA = "1111111111111111111111111111111111111111"
		rootSHA   = "2222222222222222222222222222222222222222"
	)

	t.Run("unsafe tree path rejected", func(t *testing.T) {
		commitBody := fmt.Appendf(nil, `{"sha":%q,"tree":{"sha":%q}}`, commitSHA, rootSHA)
		treeBody, _ := json.Marshal(map[string]any{
			"sha":       rootSHA,
			"truncated": false,
			"tree": []treeEntryJSON{
				{Path: "../escape", Mode: "100644", Type: "blob", SHA: treeSHAForIndex(1)},
			},
		})
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			if strings.Contains(curlURLArg(cmd.Args), "/git/commits/") {
				return ports.Result{Stdout: curlResp("200 OK", nil, commitBody)}, nil
			}
			return ports.Result{Stdout: curlResp("200 OK", nil, treeBody)}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Tree(context.Background(), repo, commitSHA, ""); err == nil {
			t.Fatal("expected unsafe tree entry path error")
		}
	})

	t.Run("ETag 304 works with curl", func(t *testing.T) {
		var sawIfNoneMatch bool
		var step int
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
			}
			step++
			if step == 1 {
				return ports.Result{Stdout: curlResp("200 OK", map[string]string{"ETag": `"v1"`}, []byte(`{"default_branch":"main"}`))}, nil
			}
			if inm := headerValues(cmd.Args, "If-None-Match"); slices.Equal(inm, []string{`"v1"`}) {
				sawIfNoneMatch = true
			}
			return ports.Result{Stdout: curlResp("304 Not Modified", nil, nil)}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.DefaultBranch(context.Background(), repo); err != nil {
			t.Fatalf("first call: %v", err)
		}
		br, err := client.DefaultBranch(context.Background(), repo)
		if err != nil {
			t.Fatalf("second call: %v", err)
		}
		if br != "main" || !sawIfNoneMatch {
			t.Fatalf("branch=%q sawIfNoneMatch=%v, want main and true", br, sawIfNoneMatch)
		}
	})
}

func TestCurlFallback_HostileReposAndPaths(t *testing.T) {
	runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		t.Fatalf("hostile input must be rejected before running %s: %q", cmd.Name, cmd.Args)
		return ports.Result{}, nil
	})
	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}
	hostileRepos := []string{
		"",
		"../etc/passwd",
		"owner/repo?foo=bar",
		"owner/repo#frag",
		"owner/repo\r\nX-Inject: 1",
		"owner/repo space",
		"https://evil.com/o/r",
		"owner/repo/extra",
		"--config",
		"./repo",
		"owner/..",
	}
	for _, r := range hostileRepos {
		if _, err := client.DefaultBranch(context.Background(), r); !errors.Is(err, ports.ErrRepoNotFound) {
			t.Errorf("DefaultBranch(%q) = %v, want ErrRepoNotFound", r, err)
		}
	}
	for _, bad := range []string{"../etc/passwd", "a/../../b"} {
		if _, err := client.Tree(context.Background(), "owner/repo", strings.Repeat("1", 40), bad); !errors.Is(err, ports.ErrRefNotFound) {
			t.Errorf("Tree(%q) = %v, want ErrRefNotFound", bad, err)
		}
	}
}

func TestCurlFallback_WithCurlShimAndSecretEnv(t *testing.T) {
	shim := testsupport.NewCurlShim(t)
	secret := "sk-super-secret-token-value-999"
	shim.SetSecretEnv("SKILLHUB_TEST_GH_TOKEN", secret)
	shim.RespondRaw(string(curlResp("200 OK", map[string]string{"ETag": `"e1"`}, []byte(`{"default_branch":"main"}`))))

	p := newTestPaths(t)
	// proc.NewWithGuard will hit the blocked gh shim (exit 97) unless gh is absent,
	// so wrap it to simulate missing gh while running curl through the real proc runner.
	realRunner := proc.NewWithGuard(p.Guard())
	var wrapped = newScriptedRunner(func(ctx context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name == "gh" {
			return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
		}
		return realRunner.Run(ctx, cmd)
	})
	client, err := github.New(wrapped, p)
	if err != nil {
		t.Fatal(err)
	}
	br, err := client.DefaultBranch(context.Background(), "owner/repo")
	if err != nil {
		t.Fatalf("DefaultBranch via CurlShim: %v", err)
	}
	if br != "main" {
		t.Fatalf("branch = %q, want main", br)
	}
	calls := shim.Calls()
	if len(calls) != 1 {
		t.Fatalf("curl shim calls = %d, want 1", len(calls))
	}
	call := calls[0]
	if len(call.Args) == 0 || call.Args[0] != "-q" {
		t.Fatalf("curl shim args must start with -q: %q", call.Args)
	}
	for _, arg := range call.Args {
		if strings.Contains(arg, secret) {
			t.Errorf("secret leaked into curl arg %q", arg)
		}
		if strings.Contains(strings.ToLower(arg), "authorization") {
			t.Errorf("Authorization header in curl arg %q", arg)
		}
	}
	if strings.Contains(string(call.Stdin), secret) {
		t.Errorf("secret leaked into curl stdin")
	}
	if ua := headerValues(call.Args, "User-Agent"); len(ua) != 1 || ua[0] != "skillhub" {
		t.Errorf("curl shim User-Agent = %q, want [\"skillhub\"]", ua)
	}
}

func TestCurlFallback_GHNonSessionErrorSettlesModeGHAndOverlaps(t *testing.T) {
	const total = 8
	var calls atomic.Int32
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	allOthersEntered := make(chan struct{})

	runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name != "gh" {
			t.Errorf("must not fall back to curl on gh network failure, got %s", cmd.Name)
			return ports.Result{ExitCode: -1}, errors.New("unexpected curl")
		}
		n := calls.Add(1)
		if n == 1 {
			close(firstStarted)
			<-releaseFirst
			return ports.Result{ExitCode: 1, Stderr: []byte("gh: error connecting to api.github.com")}, nil
		}
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if cur == total-1 {
			close(allOthersEntered)
		}
		select {
		case <-allOthersEntered:
		case <-time.After(2 * time.Second):
		}
		inFlight.Add(-1)
		return ports.Result{ExitCode: 1, Stderr: []byte("gh: error connecting to api.github.com")}, nil
	})

	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := range total {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = client.DefaultBranch(context.Background(), fmt.Sprintf("owner/repo-%d", i))
		}()
	}

	<-firstStarted
	time.Sleep(15 * time.Millisecond)
	close(releaseFirst)

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("concurrent calls deadlocked or serialized")
	}
	if got := maxInFlight.Load(); got != total-1 {
		t.Fatalf("max overlapping gh calls after first = %d, want %d (calls serialized instead of overlapping)", got, total-1)
	}
}

func TestCurlFallback_GHDeadlineExceededSettlesModeGH(t *testing.T) {
	var ghCalls atomic.Int32
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	overlap := make(chan struct{})

	runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name != "gh" {
			t.Errorf("must not fall back to curl on DeadlineExceeded, got %s", cmd.Name)
		}
		n := ghCalls.Add(1)
		if n == 1 {
			return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", context.DeadlineExceeded)
		}
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if cur == 2 {
			close(overlap)
		}
		select {
		case <-overlap:
		case <-time.After(1 * time.Second):
		}
		inFlight.Add(-1)
		return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", context.DeadlineExceeded)
	})

	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.DefaultBranch(context.Background(), "owner/repo"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first call err = %v, want DeadlineExceeded", err)
	}
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = client.DefaultBranch(context.Background(), fmt.Sprintf("owner/repo-%d", i))
		}()
	}
	wg.Wait()
	if maxInFlight.Load() != 2 {
		t.Fatalf("maxInFlight after DeadlineExceeded = %d, want 2 (modeGH was not settled)", maxInFlight.Load())
	}
}

func TestCurlFallback_DeciderCanceledNextWaiterTakesTurn(t *testing.T) {
	firstStarted := make(chan struct{})
	var ghCalls atomic.Int32

	runner := newScriptedRunner(func(ctx context.Context, cmd ports.Command) (ports.Result, error) {
		n := ghCalls.Add(1)
		if n == 1 {
			close(firstStarted)
			<-ctx.Done()
			return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", ctx.Err())
		}
		return ports.Result{Stdout: ghAPIResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
	})

	client, err := github.New(runner, newTestPaths(t))
	if err != nil {
		t.Fatal(err)
	}

	ctx1, cancel1 := context.WithCancel(context.Background())
	err1Ch := make(chan error, 1)
	go func() {
		_, err := client.DefaultBranch(ctx1, "owner/first")
		err1Ch <- err
	}()
	<-firstStarted

	res2Ch := make(chan string, 1)
	err2Ch := make(chan error, 1)
	go func() {
		br, err := client.DefaultBranch(context.Background(), "owner/second")
		res2Ch <- br
		err2Ch <- err
	}()

	time.Sleep(15 * time.Millisecond)
	cancel1()

	if err := <-err1Ch; !errors.Is(err, context.Canceled) {
		t.Fatalf("first call err = %v, want context.Canceled", err)
	}
	select {
	case err := <-err2Ch:
		if err != nil {
			t.Fatalf("second call err = %v", err)
		}
		if br := <-res2Ch; br != "main" {
			t.Fatalf("second call branch = %q, want main", br)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiting call stayed blocked after decider was canceled")
	}
}

func TestCurlFallback_UnauthRateLimitReprobesGH(t *testing.T) {
	resetEpoch := time.Now().Add(30 * time.Minute).Truncate(time.Second).Unix()
	rateLimitedResp := curlResp("403 Forbidden", map[string]string{
		"X-RateLimit-Remaining": "0",
		"X-RateLimit-Reset":     strconv.FormatInt(resetEpoch, 10),
	}, []byte(`{"message":"API rate limit exceeded"}`))

	t.Run("reprobes gh and switches after user logs in", func(t *testing.T) {
		var loggedIn atomic.Bool
		var ghCalls, curlCalls atomic.Int32
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				ghCalls.Add(1)
				if !loggedIn.Load() {
					return ports.Result{ExitCode: 4, Stderr: []byte("To get started with GitHub CLI, please run: gh auth login")}, nil
				}
				return ports.Result{Stdout: ghAPIResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
			}
			c := curlCalls.Add(1)
			if c == 1 {
				return ports.Result{Stdout: curlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
			}
			return ports.Result{Stdout: rateLimitedResp}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}

		// Call 1: gh logged out -> sets useCurl, succeeds via curl.
		if _, err := client.DefaultBranch(context.Background(), "owner/r1"); err != nil {
			t.Fatalf("call 1: %v", err)
		}
		// Call 2: curl hits unauthenticated rate limit -> clears useCurl and caches reset time.
		_, err = client.DefaultBranch(context.Background(), "owner/r2")
		var rl *github.RateLimitError
		if !errors.As(err, &rl) || !rl.Unauthenticated {
			t.Fatalf("call 2 err = %v, want unauthenticated RateLimitError", err)
		}
		// User runs gh auth login while the app is open.
		loggedIn.Store(true)
		// Call 3: must probe gh again and succeed on gh.
		br, err := client.DefaultBranch(context.Background(), "owner/r3")
		if err != nil || br != "main" {
			t.Fatalf("call 3 = (%q, %v), want (main, nil)", br, err)
		}
		// Call 4: stays on gh.
		if _, err := client.DefaultBranch(context.Background(), "owner/r4"); err != nil {
			t.Fatalf("call 4: %v", err)
		}
		if ghCalls.Load() != 3 || curlCalls.Load() != 2 {
			t.Fatalf("ghCalls=%d curlCalls=%d, want 3 and 2", ghCalls.Load(), curlCalls.Load())
		}
	})

	t.Run("40 calls during cooldown do not launch 40 curl calls", func(t *testing.T) {
		var ghCalls, curlCalls atomic.Int32
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				ghCalls.Add(1)
				return ports.Result{ExitCode: 4, Stderr: []byte("To get started with GitHub CLI, please run: gh auth login")}, nil
			}
			curlCalls.Add(1)
			return ports.Result{Stdout: rateLimitedResp}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}

		_, err1 := client.DefaultBranch(context.Background(), "owner/r0")
		var rl1 *github.RateLimitError
		if !errors.As(err1, &rl1) || !rl1.Unauthenticated {
			t.Fatalf("first err = %v, want unauthenticated RateLimitError", err1)
		}
		for i := range 40 {
			_, err := client.DefaultBranch(context.Background(), fmt.Sprintf("owner/r%d", i+1))
			var rl *github.RateLimitError
			if !errors.As(err, &rl) || !rl.Unauthenticated || !rl.ResetAt.Equal(rl1.ResetAt) {
				t.Fatalf("call %d err = %v, want cached RateLimitError", i+1, err)
			}
		}
		if curlCalls.Load() != 1 {
			t.Fatalf("curlCalls = %d, want 1 (cooldown should avoid launching curl repeatedly)", curlCalls.Load())
		}
		if ghCalls.Load() != 41 {
			t.Fatalf("ghCalls = %d, want 41", ghCalls.Load())
		}
	})

	t.Run("40 calls during secondary Retry-After cooldown do not launch 40 curl calls", func(t *testing.T) {
		secondaryResp := curlResp("403 Forbidden", map[string]string{
			"Retry-After": "60",
		}, []byte(`{"message":"You have exceeded a secondary rate limit"}`))
		var ghCalls, curlCalls atomic.Int32
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				ghCalls.Add(1)
				return ports.Result{ExitCode: 4, Stderr: []byte("To get started with GitHub CLI, please run: gh auth login")}, nil
			}
			curlCalls.Add(1)
			return ports.Result{Stdout: secondaryResp}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}

		_, err1 := client.DefaultBranch(context.Background(), "owner/r0")
		var rl1 *github.RateLimitError
		if !errors.As(err1, &rl1) || !rl1.Unauthenticated || rl1.RetryAfter != 60*time.Second {
			t.Fatalf("first err = %v, want secondary RateLimitError with 60s Retry-After", err1)
		}
		for i := range 40 {
			_, err := client.DefaultBranch(context.Background(), fmt.Sprintf("owner/r%d", i+1))
			var rl *github.RateLimitError
			if !errors.As(err, &rl) || !rl.Unauthenticated || rl.RetryAfter != 60*time.Second {
				t.Fatalf("call %d err = %v, want cached secondary RateLimitError", i+1, err)
			}
		}
		if curlCalls.Load() != 1 {
			t.Fatalf("curlCalls = %d, want 1 (Retry-After cooldown should avoid launching curl repeatedly)", curlCalls.Load())
		}
		if ghCalls.Load() != 41 {
			t.Fatalf("ghCalls = %d, want 41", ghCalls.Load())
		}
	})
}

func TestCurlFallback_Unauth404And401ReprobeGH(t *testing.T) {
	t.Run("404 without session clears useCurl so next call tries gh", func(t *testing.T) {
		var loggedIn atomic.Bool
		var ghCalls, curlCalls atomic.Int32
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				ghCalls.Add(1)
				if !loggedIn.Load() {
					return ports.Result{ExitCode: 4, Stderr: []byte("To get started with GitHub CLI, please run: gh auth login")}, nil
				}
				return ports.Result{Stdout: ghAPIResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
			}
			c := curlCalls.Add(1)
			if c == 1 {
				return ports.Result{Stdout: curlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
			}
			return ports.Result{Stdout: curlResp("404 Not Found", nil, []byte(`{"message":"Not Found"}`))}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}

		// Call 1: sets useCurl via 200.
		if _, err := client.DefaultBranch(context.Background(), "owner/public"); err != nil {
			t.Fatalf("call 1: %v", err)
		}
		// Call 2: 200 stays on curl (no extra gh call).
		// Call 2 returns 404 (private repo) -> clears useCurl.
		_, err = client.DefaultBranch(context.Background(), "owner/private")
		var unf *github.UnauthNotFoundError
		if !errors.As(err, &unf) {
			t.Fatalf("call 2 err = %v, want *github.UnauthNotFoundError", err)
		}
		// User signs in with gh auth login.
		loggedIn.Store(true)
		br, err := client.DefaultBranch(context.Background(), "owner/private")
		if err != nil || br != "main" {
			t.Fatalf("call 3 = (%q, %v), want (main, nil)", br, err)
		}
		if ghCalls.Load() != 2 || curlCalls.Load() != 2 {
			t.Fatalf("ghCalls=%d curlCalls=%d, want 2 and 2", ghCalls.Load(), curlCalls.Load())
		}
	})

	t.Run("401 without session clears useCurl so next call tries gh", func(t *testing.T) {
		var loggedIn atomic.Bool
		var ghCalls, curlCalls atomic.Int32
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				ghCalls.Add(1)
				if !loggedIn.Load() {
					return ports.Result{ExitCode: 4, Stderr: []byte("To get started with GitHub CLI, please run: gh auth login")}, nil
				}
				return ports.Result{Stdout: ghAPIResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
			}
			c := curlCalls.Add(1)
			if c == 1 {
				return ports.Result{Stdout: curlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
			}
			return ports.Result{Stdout: curlResp("401 Unauthorized", nil, []byte(`{"message":"Requires authentication"}`))}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}

		if _, err := client.DefaultBranch(context.Background(), "owner/public"); err != nil {
			t.Fatalf("call 1: %v", err)
		}
		if _, err := client.DefaultBranch(context.Background(), "owner/private"); !errors.Is(err, ports.ErrNotAuthenticated) {
			t.Fatalf("call 2 err = %v, want ErrNotAuthenticated", err)
		}
		loggedIn.Store(true)
		if br, err := client.DefaultBranch(context.Background(), "owner/private"); err != nil || br != "main" {
			t.Fatalf("call 3 = (%q, %v), want (main, nil)", br, err)
		}
		if ghCalls.Load() != 2 || curlCalls.Load() != 2 {
			t.Fatalf("ghCalls=%d curlCalls=%d, want 2 and 2", ghCalls.Load(), curlCalls.Load())
		}
	})

	t.Run("ResolveCommit 404 disambiguation does not bounce back to gh mid-call", func(t *testing.T) {
		var loggedIn atomic.Bool
		var ghCalls, curlCalls atomic.Int32
		runner := newScriptedRunner(func(_ context.Context, cmd ports.Command) (ports.Result, error) {
			if cmd.Name == "gh" {
				ghCalls.Add(1)
				if !loggedIn.Load() {
					return ports.Result{ExitCode: 4, Stderr: []byte("To get started with GitHub CLI, please run: gh auth login")}, nil
				}
				return ports.Result{Stdout: ghAPIResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
			}
			curlCalls.Add(1)
			return ports.Result{Stdout: curlResp("404 Not Found", nil, []byte(`{"message":"Not Found"}`))}, nil
		})
		client, err := github.New(runner, newTestPaths(t))
		if err != nil {
			t.Fatal(err)
		}

		// ResolveCommit runs commits/main (404) then disambiguates via DefaultBranch (404).
		// gh must be called only ONCE during that whole operation.
		_, err = client.ResolveCommit(context.Background(), "owner/private", "main")
		var unf *github.UnauthNotFoundError
		if !errors.As(err, &unf) {
			t.Fatalf("ResolveCommit err = %v, want *github.UnauthNotFoundError", err)
		}
		if ghCalls.Load() != 1 || curlCalls.Load() != 2 {
			t.Fatalf("during ResolveCommit: ghCalls=%d curlCalls=%d, want 1 and 2", ghCalls.Load(), curlCalls.Load())
		}
		// Next call probes gh again because DefaultBranch 404 cleared useCurl.
		loggedIn.Store(true)
		if br, err := client.DefaultBranch(context.Background(), "owner/private"); err != nil || br != "main" {
			t.Fatalf("next call = (%q, %v), want (main, nil)", br, err)
		}
		if ghCalls.Load() != 2 {
			t.Fatalf("ghCalls = %d, want 2", ghCalls.Load())
		}
	})
}
