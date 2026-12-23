package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/adapters/clock"
	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

var (
	interruptMode    = flag.String("interrupt-mode", "", "child mode: write, read, hangup or tui")
	interruptNohup   = flag.Bool("interrupt-nohup", false, "start with SIGHUP ignored, as nohup does")
	interruptDir     = flag.String("interrupt-dir", "", "shared temp directory for child handshake")
	interruptReady   = flag.String("interrupt-ready", "", "file where child writes its PID once blocked")
	interruptRelease = flag.String("interrupt-release", "", "file that unblocks the delayed write")
	interruptStderr  = flag.String("interrupt-stderr", "", "file receiving child stderr")
)

const (
	childFromCommit = "1111111111111111111111111111111111111111"
	childToCommit   = "2222222222222222222222222222222222222222"
	childRemoteURL  = "https://github.com/acme/skills.git"
	childV1Skill    = "---\nname: demo\ndescription: v1\n---\nbody v1\n"
	childV2Skill    = "---\nname: demo\ndescription: v2\n---\nbody v2\n"
)

func waitForFile(t *testing.T, path string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil && strings.TrimSpace(string(data)) != "" {
			return strings.TrimSpace(string(data))
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
	return ""
}

func waitForFileContains(t *testing.T, path, substr string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(data), substr) {
			return string(data)
		}
		time.Sleep(10 * time.Millisecond)
	}
	data, _ := os.ReadFile(path)
	t.Fatalf("timed out waiting for %q in %s; got:\n%s", substr, path, string(data))
	return ""
}

type delayedGit struct {
	// inFastForward blocks the write at its last step instead of at the fetch.
	inFastForward bool
	mode          string
	readyFile     string
	releaseFile   string
	headFile      string
	stagedSkill   string
	cloneSkill    string
	fromTree      string
	toTree        string
}

func (g *delayedGit) writePID() error {
	tmp := g.readyFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, g.readyFile)
}

func (g *delayedGit) Describe(ctx context.Context, _ string) (ports.CloneStatus, error) {
	if g.mode == "read" {
		if err := g.writePID(); err != nil {
			return ports.CloneStatus{}, err
		}
		<-ctx.Done()
		return ports.CloneStatus{}, ctx.Err()
	}
	headBytes, err := os.ReadFile(g.headFile)
	if err != nil {
		return ports.CloneStatus{}, err
	}
	return ports.CloneStatus{
		Head:     strings.TrimSpace(string(headBytes)),
		Branch:   "main",
		Upstream: "origin/main",
		Remote:   childRemoteURL,
		Clean:    true,
	}, nil
}

func (g *delayedGit) IsAncestor(context.Context, string, string, string) (bool, error) {
	return true, nil
}

func (g *delayedGit) TreeSHA(_ context.Context, _, commit string) (string, error) {
	if commit == childToCommit {
		return g.toTree, nil
	}
	return g.fromTree, nil
}

func (g *delayedGit) Fetch(_ context.Context, _, _ string) error {
	if g.inFastForward {
		return nil
	}
	return g.block()
}

func (g *delayedGit) block() error {
	if err := g.writePID(); err != nil {
		return err
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(g.releaseFile); err == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return context.DeadlineExceeded
}

func (g *delayedGit) FastForward(_ context.Context, _, commit string) error {
	if g.inFastForward {
		if err := g.block(); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(g.stagedSkill)
	if err != nil {
		return err
	}
	if err := os.WriteFile(g.cloneSkill, data, 0o644); err != nil {
		return err
	}
	return os.WriteFile(g.headFile, []byte(commit), 0o644)
}

// TestInterruptChild runs the real main.runWith signal wiring in a child
// process launched by testsupport.RunTestChild.
func TestInterruptChild(t *testing.T) {
	if *interruptMode == "" {
		return
	}
	p, err := paths.FromOS()
	if err != nil {
		t.Fatal(err)
	}
	cloneDir := filepath.Join(p.Home(), "my-clone")
	if err := os.MkdirAll(filepath.Join(cloneDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cloneDir, "SKILL.md"), []byte(childV1Skill), 0o644); err != nil {
		t.Fatal(err)
	}
	fromTree, err := treehash.Dir(cloneDir)
	if err != nil {
		t.Fatal(err)
	}

	const candID = "cand-1"
	stagedDir := filepath.Join(p.StagingDir(), candID)
	if err := os.MkdirAll(stagedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagedDir, "SKILL.md"), []byte(childV2Skill), 0o644); err != nil {
		t.Fatal(err)
	}
	toTree, err := treehash.Dir(stagedDir)
	if err != nil {
		t.Fatal(err)
	}

	headFile := filepath.Join(*interruptDir, "head")
	if err := os.WriteFile(headFile, []byte(childFromCommit), 0o644); err != nil {
		t.Fatal(err)
	}
	stStore := statefile.New(p)
	target := domain.GitID("my-clone")

	if *interruptMode != "read" {
		meta, _ := json.Marshal(map[string]any{
			"ref": "",
			"clone": map[string]string{
				"head":     childFromCommit,
				"branch":   "main",
				"upstream": "origin/main",
				"remote":   childRemoteURL,
			},
		})
		if err := os.WriteFile(filepath.Join(p.StagingDir(), candID+".json"), meta, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := stStore.Save(domain.PersistedState{
			Candidates: []domain.UpdateCandidate{{
				ID:                  candID,
				Target:              target,
				Skills:              []string{"demo"},
				FromSHA:             fromTree.SHA,
				InstalledSHAAtStage: fromTree.SHA,
				ToCommit:            childToCommit,
				ToSHA:               toTree.SHA,
				StagedPath:          stagedDir,
				State:               domain.CandidatePending,
			}},
		}); err != nil {
			t.Fatal(err)
		}
	} else {
		agentDir := filepath.Join(p.Home(), ".claude", "skills")
		if err := os.MkdirAll(agentDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(cloneDir, filepath.Join(agentDir, "demo")); err != nil {
			t.Fatal(err)
		}
	}

	dg := &delayedGit{
		inFastForward: *interruptMode == "pipe" || *interruptMode == "paused",
		mode:          *interruptMode,
		readyFile:     *interruptReady,
		releaseFile:   *interruptRelease,
		headFile:      headFile,
		stagedSkill:   filepath.Join(stagedDir, "SKILL.md"),
		cloneSkill:    filepath.Join(cloneDir, "SKILL.md"),
		fromTree:      fromTree.SHA,
		toTree:        toTree.SHA,
	}
	if *interruptNohup {
		signal.Ignore(syscall.SIGHUP)
	}
	newApp := func() (*app.App, error) {
		files := fsadapter.NewFileOps(p.Guard())
		lock := skillslock.New(p, files)
		return app.New(app.Deps{
			Paths:       p,
			Agents:      []domain.AgentProfile{{ID: "claude-code", GlobalDir: ".claude/skills"}},
			Files:       files,
			Dirs:        fsadapter.NewScanner(p.Guard()),
			Lock:        lock,
			ManagedLock: lock,
			Links:       fsadapter.NewLinkOps(p.Guard()),
			State:       stStore,
			Insights:    stStore,
			Settings:    settings.New(p),
			GitHub:      fakes.NewGitHub(),
			Git:         dg,
			Notifier:    fakes.NewNotifier(),
			Background:  fakes.NewBackgroundService(),
			Clock:       clock.System{},
		})
	}

	if *interruptMode == "tui" {
		code := runTUIChild(t, newApp)
		writeOutcome(filepath.Join(cloneDir, "SKILL.md"), stStore)
		os.Exit(code)
	}
	if *interruptMode == "hangup" {
		code := runHangupChild(t, target, newApp)
		writeOutcome(filepath.Join(cloneDir, "SKILL.md"), stStore)
		os.Exit(code)
	}

	switch *interruptMode {
	case "pipe", "pipe-read", "paused", "paused-read":
		code := runOutputChild(t, *interruptMode, target, newApp)
		writeOutcome(filepath.Join(cloneDir, "SKILL.md"), stStore)
		writeAftermath(stStore)
		os.Exit(code)
	}

	errFile, err := os.Create(*interruptStderr)
	if err != nil {
		t.Fatal(err)
	}
	defer errFile.Close()
	outFile, err := os.Create(filepath.Join(*interruptDir, "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer outFile.Close()
	inFile, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer inFile.Close()

	args := []string{"check"}
	if *interruptMode == "write" {
		args = []string{"updates", "apply", target, "--yes"}
	}
	code := runWith(args, inFile, outFile, errFile, newApp)
	if *interruptMode == "write" {
		writeOutcome(filepath.Join(cloneDir, "SKILL.md"), stStore)
	}
	_ = errFile.Sync()
	_ = outFile.Sync()
	os.Exit(code)
}

// writeOutcome leaves, for the parent, what the write left behind.
func writeOutcome(skill string, stStore *statefile.Store) {
	skillBytes, _ := os.ReadFile(skill)
	_ = os.WriteFile(filepath.Join(*interruptDir, "final-skill"), skillBytes, 0o644)
	_, opPending, opErr := stStore.Operation()
	pending := "false"
	if opPending || opErr != nil {
		pending = "true"
	}
	_ = os.WriteFile(filepath.Join(*interruptDir, "op-pending"), []byte(pending), 0o644)
}

func TestRealProcessSIGINTDuringDelayedWrite(t *testing.T) {
	dir := t.TempDir()
	readyFile := filepath.Join(dir, "ready")
	releaseFile := filepath.Join(dir, "release")
	stderrFile := filepath.Join(dir, "stderr")

	resCh := make(chan struct {
		res ports.Result
		err error
	}, 1)
	go func() {
		res, err := testsupport.RunTestChild(t, "TestInterruptChild",
			"-interrupt-mode=write",
			"-interrupt-dir="+dir,
			"-interrupt-ready="+readyFile,
			"-interrupt-release="+releaseFile,
			"-interrupt-stderr="+stderrFile,
		)
		resCh <- struct {
			res ports.Result
			err error
		}{res, err}
	}()

	pidStr := waitForFile(t, readyFile, 10*time.Second)
	pid, err := strconv.Atoi(pidStr)
	if err != nil {
		t.Fatalf("invalid pid %q: %v", pidStr, err)
	}
	if err := unix.Kill(pid, unix.SIGINT); err != nil {
		t.Fatalf("kill SIGINT %d: %v", pid, err)
	}
	waitForFileContains(t, stderrFile, "terminando el cambio…", 5*time.Second)
	if err := os.WriteFile(releaseFile, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := <-resCh
	if got.err != nil {
		t.Fatalf("child error: %v", got.err)
	}
	if got.res.ExitCode != 0 {
		errData, _ := os.ReadFile(stderrFile)
		outData, _ := os.ReadFile(filepath.Join(dir, "stdout"))
		t.Fatalf("exit code = %d, want 0\nstdout:\n%s\nstderr:\n%s", got.res.ExitCode, string(outData), string(errData))
	}
	finalSkill, err := os.ReadFile(filepath.Join(dir, "final-skill"))
	if err != nil {
		t.Fatal(err)
	}
	if string(finalSkill) != childV2Skill {
		t.Errorf("final clone SKILL.md = %q, want v2 %q", string(finalSkill), childV2Skill)
	}
	pending, err := os.ReadFile(filepath.Join(dir, "op-pending"))
	if err != nil {
		t.Fatal(err)
	}
	if string(pending) != "false" {
		t.Errorf("pending operation after write = %q, want false", string(pending))
	}
}

func TestRealProcessSIGINTDuringReadCancelsWith130(t *testing.T) {
	dir := t.TempDir()
	readyFile := filepath.Join(dir, "ready")
	releaseFile := filepath.Join(dir, "release")
	stderrFile := filepath.Join(dir, "stderr")

	resCh := make(chan struct {
		res ports.Result
		err error
	}, 1)
	go func() {
		res, err := testsupport.RunTestChild(t, "TestInterruptChild",
			"-interrupt-mode=read",
			"-interrupt-dir="+dir,
			"-interrupt-ready="+readyFile,
			"-interrupt-release="+releaseFile,
			"-interrupt-stderr="+stderrFile,
		)
		resCh <- struct {
			res ports.Result
			err error
		}{res, err}
	}()

	pidStr := waitForFile(t, readyFile, 10*time.Second)
	pid, err := strconv.Atoi(pidStr)
	if err != nil {
		t.Fatalf("invalid pid %q: %v", pidStr, err)
	}
	if err := unix.Kill(pid, unix.SIGINT); err != nil {
		t.Fatalf("kill SIGINT %d: %v", pid, err)
	}

	got := <-resCh
	if got.err != nil {
		t.Fatalf("child error: %v", got.err)
	}
	errData, _ := os.ReadFile(stderrFile)
	if got.res.ExitCode != 130 {
		outData, _ := os.ReadFile(filepath.Join(dir, "stdout"))
		t.Fatalf("exit code = %d, want 130\nstdout:\n%s\nstderr:\n%s", got.res.ExitCode, string(outData), string(errData))
	}
	if strings.Contains(strings.ToLower(string(errData)), "context canceled") {
		t.Errorf("raw English context error leaked:\n%s", string(errData))
	}
}
