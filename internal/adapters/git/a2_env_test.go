package git

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// TestClientGitEnvironment pins that git can never stop to ask for a
// credential (L94 #13) while the user's own SSH setup (core.sshCommand,
// GIT_SSH, GIT_SSH_COMMAND, ssh-agent) is left untouched.
func TestClientGitEnvironment(t *testing.T) {
	runner := fakes.NewProcessRunner()
	checkClientGitEnvironment(t, New(runner), runner)
}

func checkClientGitEnvironment(t *testing.T, client *Client, runner *fakes.ProcessRunner) {
	t.Helper()
	root := t.TempDir()
	head := strings.Repeat("1", 40)
	tree := strings.Repeat("2", 40)
	remote := "https://github.com/acme/skills"
	expect := func(stdout string, args ...string) {
		full := append(slices.Clone(baseArgs), "--git-dir="+filepath.Join(root, ".git"), "--work-tree="+root)
		runner.Expect(ports.Command{Name: "git", Args: append(full, args...)}, ports.Result{Stdout: []byte(stdout)}, nil)
	}
	expect(
		"# branch.oid "+head+"\n# branch.head main\n",
		"status", "--porcelain=v2", "--branch", "--untracked-files=all", "--ignore-submodules=none",
	)
	expect(remote+"\n", "remote", "get-url", "origin")
	expect("", "merge-base", "--is-ancestor", head, head)
	expect(tree+"\n", "rev-parse", "--verify", "--quiet", "--end-of-options", head+"^{commit}^{tree}")
	expect("", "fetch", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "origin", head)
	expect("", "merge", "--ff-only", "--no-overwrite-ignore", "--no-autostash", head)

	ctx := context.Background()
	wantStatus := ports.CloneStatus{Head: head, Branch: "main", Clean: true, Remote: remote}
	if got, err := client.Describe(ctx, root); err != nil || got != wantStatus {
		t.Fatalf("Describe() = %+v, %v; want %+v, nil", got, err, wantStatus)
	}
	if got, err := client.IsAncestor(ctx, root, head, head); err != nil || !got {
		t.Fatalf("IsAncestor() = %t, %v; want true, nil", got, err)
	}
	if got, err := client.TreeSHA(ctx, root, head); err != nil || got != tree {
		t.Fatalf("TreeSHA() = %q, %v; want %q, nil", got, err, tree)
	}
	if err := client.Fetch(ctx, root, head); err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	if err := client.FastForward(ctx, root, head); err != nil {
		t.Fatalf("FastForward() error = %v", err)
	}
	if unused := runner.Unused(); len(unused) != 0 {
		t.Fatalf("expected commands not run: %v", unused)
	}

	wantEnv := []string{
		"GIT_CEILING_DIRECTORIES=" + filepath.Dir(root),
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"GIT_ASKPASS=",
		"SSH_ASKPASS_REQUIRE=never",
	}
	for _, cmd := range runner.Commands() {
		sub := cmd.Args[len(baseArgs)+2]
		for _, want := range wantEnv {
			if !slices.Contains(cmd.Env, want) {
				t.Errorf("git %s: Env = %v, missing %q", sub, cmd.Env, want)
			}
		}
		for _, kv := range cmd.Env {
			if key, _, _ := strings.Cut(kv, "="); key == "GIT_SSH_COMMAND" || key == "GIT_SSH" {
				t.Errorf("git %s: Env sets %q; the user's SSH command must be left alone", sub, kv)
			}
		}
		if !cmd.NoTerminal {
			t.Errorf("git %s: NoTerminal = false; git must run without a controlling terminal", sub)
		}
	}
}
