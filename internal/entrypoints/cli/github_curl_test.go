package cli_test

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/adapters/github"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

func cliGitBlobSHA(content []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(content))
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}

func cliCurlResp(status string, headers map[string]string, body []byte) []byte {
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

type cliFakeProcRunner struct {
	fn func(ctx context.Context, cmd ports.Command) (ports.Result, error)
}

func (r cliFakeProcRunner) Run(ctx context.Context, cmd ports.Command) (ports.Result, error) {
	return r.fn(ctx, cmd)
}

func curlTarget(args []string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "--url" {
			return args[i+1]
		}
	}
	return ""
}

func TestCLICurlFallback_CheckReviewInstallAndErrors(t *testing.T) {
	const (
		commitSHA = "1111111111111111111111111111111111111111"
		rootSHA   = "2222222222222222222222222222222222222222"
		skillsSHA = "5555555555555555555555555555555555555555"
	)
	alphaV1 := skillFiles("alpha", "v1")
	alphaV2 := skillFiles("alpha", "v2")
	betaV1 := skillFiles("beta", "v1")
	alphaV2Bytes := []byte(alphaV2["SKILL.md"])
	alphaV2Blob := cliGitBlobSHA(alphaV2Bytes)
	betaV1Bytes := []byte(betaV1["SKILL.md"])
	betaV1Blob := cliGitBlobSHA(betaV1Bytes)

	alphaV2Dir := t.TempDir()
	writeTree(t, alphaV2Dir, alphaV2)
	dirSHA := hashOf(t, alphaV2Dir)
	betaV1Dir := t.TempDir()
	writeTree(t, betaV1Dir, betaV1)
	betaDir := hashOf(t, betaV1Dir)

	buildTree := func() []byte {
		data, err := json.Marshal(map[string]any{
			"sha":       rootSHA,
			"truncated": false,
			"tree": []map[string]any{
				{"path": "skills", "mode": "040000", "type": "tree", "sha": skillsSHA},
				{"path": "skills/alpha", "mode": "040000", "type": "tree", "sha": dirSHA},
				{"path": "skills/alpha/SKILL.md", "mode": "100644", "type": "blob", "sha": alphaV2Blob, "size": len(alphaV2Bytes)},
				{"path": "skills/beta", "mode": "040000", "type": "tree", "sha": betaDir},
				{"path": "skills/beta/SKILL.md", "mode": "100644", "type": "blob", "sha": betaV1Blob, "size": len(betaV1Bytes)},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	blobJSON := func(content []byte) []byte {
		data, err := json.Marshal(map[string]string{
			"encoding": "base64",
			"content":  base64.StdEncoding.EncodeToString(content),
		})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}

	f := newFixture(t)
	f.installLock([]string{"alpha"}, map[string]map[string]string{"alpha": alphaV1})

	var sawCurl bool
	runner := cliFakeProcRunner{fn: func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name == "gh" {
			return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
		}
		sawCurl = true
		u := curlTarget(cmd.Args)
		switch u {
		case "https://api.github.com/repos/" + repo:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
		case "https://api.github.com/repos/" + repo + "/commits/main":
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, []byte(commitSHA))}, nil
		case "https://api.github.com/repos/" + repo + "/git/commits/" + commitSHA:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, fmt.Appendf(nil, `{"sha":%q,"tree":{"sha":%q}}`, commitSHA, rootSHA))}, nil
		case "https://api.github.com/repos/" + repo + "/git/trees/" + rootSHA + "?recursive=1":
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, buildTree())}, nil
		case "https://api.github.com/repos/" + repo + "/git/blobs/" + alphaV2Blob:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, blobJSON(alphaV2Bytes))}, nil
		case "https://api.github.com/repos/" + repo + "/git/blobs/" + betaV1Blob:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, blobJSON(betaV1Bytes))}, nil
		default:
			return ports.Result{Stdout: cliCurlResp("404 Not Found", nil, []byte(`{"message":"Not Found"}`))}, nil
		}
	}}

	ghClient, err := github.New(runner, f.home.Paths())
	if err != nil {
		t.Fatal(err)
	}
	f.deps = func(d *app.Deps) {
		d.GitHub = ghClient
	}

	// 1. Check updates via curl fallback.
	checkRes := f.ok("check")
	if !sawCurl {
		t.Fatal("expected check to fall back to curl")
	}
	if !strings.Contains(checkRes.stdout, "actualización disponible") {
		t.Fatalf("check stdout = %q, want update available", checkRes.stdout)
	}

	// 2. Review update.
	showRes := f.ok("updates", "show", "alpha")
	if !strings.Contains(showRes.stdout, "+description: v2") {
		t.Fatalf("updates show stdout = %q, want v2 diff", showRes.stdout)
	}

	// 3. Install a new skill (dry-run review) via curl fallback.
	installRes := f.ok("skills", "install", repo+"@beta", "--dry-run")
	if !strings.Contains(installRes.stdout, "beta") || !strings.Contains(installRes.stdout, "SKILL.md") {
		t.Fatalf("skills install stdout = %q, want beta review", installRes.stdout)
	}

	// 4. Rate limit with x-ratelimit-reset explains local retry time and gh auth login.
	resetAt := time.Date(2026, 12, 22, 18, 15, 0, 0, time.UTC)
	wantTime := resetAt.Local().Format("15:04")
	rlRunner := cliFakeProcRunner{fn: func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name == "gh" {
			return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
		}
		return ports.Result{Stdout: cliCurlResp("403 Forbidden", map[string]string{
			"X-RateLimit-Remaining": "0",
			"X-RateLimit-Reset":     strconv.FormatInt(resetAt.Unix(), 10),
		}, []byte(`{"message":"API rate limit exceeded"}`))}, nil
	}}
	rlClient, err := github.New(rlRunner, f.home.Paths())
	if err != nil {
		t.Fatal(err)
	}
	f.deps = func(d *app.Deps) {
		d.GitHub = rlClient
	}
	r := f.run(nil, "skills", "install", repo+"@beta", "--dry-run")
	if r.code != 2 {
		t.Fatalf("rate-limited install exit = %d, want 2", r.code)
	}
	for _, want := range []string{"60", wantTime, "gh auth login"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("rate-limited install stderr = %q, missing %q", r.stderr, want)
		}
	}
	rCheck := f.run(nil, "check")
	if rCheck.code != 2 {
		t.Fatalf("rate-limited check exit = %d, want 2", rCheck.code)
	}
	for _, want := range []string{"60", wantTime, "gh auth login"} {
		if !strings.Contains(rCheck.stdout, want) {
			t.Errorf("rate-limited check stdout = %q, missing %q", rCheck.stdout, want)
		}
	}

	// 5. Missing both gh and curl tells what to install.
	noneRunner := cliFakeProcRunner{fn: func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		return ports.Result{ExitCode: -1}, fmt.Errorf("run %s: %w", cmd.Name, fs.ErrNotExist)
	}}
	noneClient, err := github.New(noneRunner, f.home.Paths())
	if err != nil {
		t.Fatal(err)
	}
	f.deps = func(d *app.Deps) {
		d.GitHub = noneClient
	}
	rNone := f.run(nil, "skills", "install", repo+"@beta", "--dry-run")
	if rNone.code != 2 || !strings.Contains(rNone.stderr, "gh") || !strings.Contains(rNone.stderr, "curl") {
		t.Errorf("missing tools install = exit %d, stderr %q; want gh and curl guidance", rNone.code, rNone.stderr)
	}

	// 6. Blob SHA mismatch says the content does not match its digest (not "no se pudo consultar GitHub").
	tampered := []byte("tampered content")
	badBlobRunner := cliFakeProcRunner{fn: func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name == "gh" {
			return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
		}
		u := curlTarget(cmd.Args)
		switch u {
		case "https://api.github.com/repos/" + repo:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
		case "https://api.github.com/repos/" + repo + "/commits/main":
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, []byte(commitSHA))}, nil
		case "https://api.github.com/repos/" + repo + "/git/commits/" + commitSHA:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, fmt.Appendf(nil, `{"sha":%q,"tree":{"sha":%q}}`, commitSHA, rootSHA))}, nil
		case "https://api.github.com/repos/" + repo + "/git/trees/" + rootSHA + "?recursive=1":
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, buildTree())}, nil
		case "https://api.github.com/repos/" + repo + "/git/blobs/" + alphaV2Blob:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, blobJSON(alphaV2Bytes))}, nil
		case "https://api.github.com/repos/" + repo + "/git/blobs/" + betaV1Blob:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, blobJSON(tampered))}, nil
		default:
			return ports.Result{Stdout: cliCurlResp("404 Not Found", nil, []byte(`{"message":"Not Found"}`))}, nil
		}
	}}
	badBlobClient, err := github.New(badBlobRunner, f.home.Paths())
	if err != nil {
		t.Fatal(err)
	}
	f.deps = func(d *app.Deps) { d.GitHub = badBlobClient }
	rBadBlob := f.run(nil, "skills", "install", repo+"@beta", "--dry-run")
	if rBadBlob.code != 2 || !strings.Contains(rBadBlob.stderr, "el contenido no coincide con su huella; no se instaló nada") || strings.Contains(rBadBlob.stderr, "no se pudo consultar GitHub") {
		t.Errorf("bad blob install = exit %d, stderr %q", rBadBlob.code, rBadBlob.stderr)
	}

	// 7. Fake normal tree with unsafe path rejected through CLI.
	unsafeTreeBody, _ := json.Marshal(map[string]any{
		"sha":       rootSHA,
		"truncated": false,
		"tree": []map[string]any{
			{"path": "../escape", "mode": "100644", "type": "blob", "sha": betaV1Blob},
		},
	})
	unsafeRunner := cliFakeProcRunner{fn: func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name == "gh" {
			return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
		}
		u := curlTarget(cmd.Args)
		switch u {
		case "https://api.github.com/repos/" + repo:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
		case "https://api.github.com/repos/" + repo + "/commits/main":
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, []byte(commitSHA))}, nil
		case "https://api.github.com/repos/" + repo + "/git/commits/" + commitSHA:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, fmt.Appendf(nil, `{"sha":%q,"tree":{"sha":%q}}`, commitSHA, rootSHA))}, nil
		case "https://api.github.com/repos/" + repo + "/git/trees/" + rootSHA + "?recursive=1":
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, unsafeTreeBody)}, nil
		default:
			return ports.Result{Stdout: cliCurlResp("404 Not Found", nil, []byte(`{"message":"Not Found"}`))}, nil
		}
	}}
	unsafeClient, err := github.New(unsafeRunner, f.home.Paths())
	if err != nil {
		t.Fatal(err)
	}
	f.deps = func(d *app.Deps) { d.GitHub = unsafeClient }
	rUnsafe := f.run(nil, "skills", "install", repo+"@beta", "--dry-run")
	if rUnsafe.code != 2 {
		t.Errorf("unsafe normal tree install = exit %d, want 2 (stdout=%q stderr=%q)", rUnsafe.code, rUnsafe.stdout, rUnsafe.stderr)
	}

	// 8. Fake truncated tree: recursive returns truncated=true, non-recursive walk resolves beta.
	truncRoot, _ := json.Marshal(map[string]any{"sha": rootSHA, "truncated": true, "tree": []map[string]any{}})
	nonRecRoot, _ := json.Marshal(map[string]any{
		"sha": rootSHA, "truncated": false,
		"tree": []map[string]any{{"path": "skills", "mode": "040000", "type": "tree", "sha": skillsSHA}},
	})
	nonRecSkills, _ := json.Marshal(map[string]any{
		"sha": skillsSHA, "truncated": false,
		"tree": []map[string]any{{"path": "beta", "mode": "040000", "type": "tree", "sha": betaDir}},
	})
	nonRecBeta, _ := json.Marshal(map[string]any{
		"sha": betaDir, "truncated": false,
		"tree": []map[string]any{{"path": "SKILL.md", "mode": "100644", "type": "blob", "sha": betaV1Blob, "size": len(betaV1Bytes)}},
	})
	truncRunner := cliFakeProcRunner{fn: func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name == "gh" {
			return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
		}
		u := curlTarget(cmd.Args)
		switch u {
		case "https://api.github.com/repos/" + repo:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, []byte(`{"default_branch":"main"}`))}, nil
		case "https://api.github.com/repos/" + repo + "/commits/main":
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, []byte(commitSHA))}, nil
		case "https://api.github.com/repos/" + repo + "/git/commits/" + commitSHA:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, fmt.Appendf(nil, `{"sha":%q,"tree":{"sha":%q}}`, commitSHA, rootSHA))}, nil
		case "https://api.github.com/repos/" + repo + "/git/trees/" + rootSHA + "?recursive=1":
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, truncRoot)}, nil
		case "https://api.github.com/repos/" + repo + "/git/trees/" + rootSHA:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, nonRecRoot)}, nil
		case "https://api.github.com/repos/" + repo + "/git/trees/" + skillsSHA:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, nonRecSkills)}, nil
		case "https://api.github.com/repos/" + repo + "/git/trees/" + betaDir:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, nonRecBeta)}, nil
		case "https://api.github.com/repos/" + repo + "/git/blobs/" + betaV1Blob:
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, blobJSON(betaV1Bytes))}, nil
		default:
			return ports.Result{Stdout: cliCurlResp("404 Not Found", nil, []byte(`{"message":"Not Found"}`))}, nil
		}
	}}
	truncClient, err := github.New(truncRunner, f.home.Paths())
	if err != nil {
		t.Fatal(err)
	}
	f.deps = func(d *app.Deps) { d.GitHub = truncClient }
	rTrunc := f.ok("skills", "install", repo+"/skills/beta", "--dry-run")
	if !strings.Contains(rTrunc.stdout, "beta") || !strings.Contains(rTrunc.stdout, "SKILL.md") {
		t.Errorf("truncated tree install stdout = %q, want beta review", rTrunc.stdout)
	}

	// 9. Fake truncated tree with unsafe entry rejected through CLI.
	nonRecUnsafe, _ := json.Marshal(map[string]any{
		"sha": betaDir, "truncated": false,
		"tree": []map[string]any{{"path": "sub/escape", "mode": "100644", "type": "blob", "sha": betaV1Blob}},
	})
	truncUnsafeRunner := cliFakeProcRunner{fn: func(_ context.Context, cmd ports.Command) (ports.Result, error) {
		if cmd.Name == "gh" {
			return ports.Result{ExitCode: -1}, fmt.Errorf("run gh: %w", fs.ErrNotExist)
		}
		if curlTarget(cmd.Args) == "https://api.github.com/repos/"+repo+"/git/trees/"+betaDir {
			return ports.Result{Stdout: cliCurlResp("200 OK", nil, nonRecUnsafe)}, nil
		}
		return truncRunner.fn(context.Background(), cmd)
	}}
	truncUnsafeClient, err := github.New(truncUnsafeRunner, f.home.Paths())
	if err != nil {
		t.Fatal(err)
	}
	f.deps = func(d *app.Deps) { d.GitHub = truncUnsafeClient }
	rTruncUnsafe := f.run(nil, "skills", "install", repo+"/skills/beta", "--dry-run")
	if rTruncUnsafe.code != 2 {
		t.Errorf("unsafe truncated tree install = exit %d, want 2 (stdout=%q stderr=%q)", rTruncUnsafe.code, rTruncUnsafe.stdout, rTruncUnsafe.stderr)
	}
}
