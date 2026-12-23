//go:build linux

package main

import (
	"context"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/adapters/proc"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

func inDir(name string) string { return filepath.Join(*interruptDir, name) }

func mark(name string) { _ = os.WriteFile(inDir(name), []byte("yes"), 0o644) }

// runOutputChild runs a command whose standard output and error are a pipe
// that breaks, or a terminal that stops, when the parent says.
func runOutputChild(t *testing.T, mode, target string, newApp func() (*app.App, error)) int {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"updates", "apply", target, "--yes"}
	if strings.HasSuffix(mode, "-read") {
		args = []string{"scan"}
	}

	if strings.HasPrefix(mode, "pipe") {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		// Only descriptors 1 and 2 kill the process on a broken pipe.
		for _, fd := range []int{1, 2} {
			if err := unix.Dup3(int(w.Fd()), fd, 0); err != nil {
				t.Fatal(err)
			}
		}
		if mode == "pipe-read" {
			_ = r.Close()
		} else {
			go func() { _, _ = io.Copy(io.Discard, r) }()
			go func() {
				waitForFile(t, inDir("break"), 15*time.Second)
				_ = r.Close()
				mark("broken")
			}()
		}
		return runWith(args, null, os.Stdout, os.Stderr, newApp)
	}

	master, slave := openPTY(t)
	go func() { _, _ = io.Copy(io.Discard, master) }()
	flow := func(action int) {
		if err := unix.IoctlSetInt(int(slave.Fd()), unix.TCXONC, action); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "paused-read" {
		flow(unix.TCOOFF)
		_ = os.WriteFile(inDir("ready"), []byte(strconv.Itoa(os.Getpid())), 0o644)
		go func() {
			waitForFile(t, inDir("resume"), 30*time.Second)
			flow(unix.TCOON)
		}()
	} else {
		go func() {
			waitForFile(t, inDir("pause"), 15*time.Second)
			flow(unix.TCOOFF)
			mark("paused")
		}()
	}
	return runWith(args, slave, slave, slave, newApp)
}

// writeAftermath records whether the state lock was left free and how a
// process started by skillhub finds SIGPIPE.
func writeAftermath(stStore *statefile.Store) {
	lock := "free"
	if release, err := stStore.Lock(context.Background()); err != nil {
		lock = err.Error()
	} else {
		_ = release()
	}
	_ = os.WriteFile(inDir("lock"), []byte(lock), 0o644)
	for name, noTerminal := range map[string]bool{"sigign": false, "sigign-session": true} {
		res, err := proc.New().Run(context.Background(), ports.Command{
			Name:       "sh",
			Args:       []string{"-c", `while read -r key value; do case $key in SigIgn:) echo "$value";; esac; done </proc/self/status`},
			NoTerminal: noTerminal,
		})
		if err != nil {
			res.Stdout = []byte(err.Error())
		}
		_ = os.WriteFile(inDir(name), res.Stdout, 0o644)
	}
}

func ends(t *testing.T, done <-chan childEnd) childEnd {
	t.Helper()
	select {
	case got := <-done:
		return got
	case <-time.After(12 * time.Second):
		t.Fatal("the process hangs")
		return childEnd{}
	}
}

// writeFinished checks that the write ran to its end and left nothing behind.
func writeFinished(t *testing.T, dir string, got childEnd) {
	t.Helper()
	if got.err != nil || got.code != 0 {
		t.Fatalf("child = %d, %v; want 0\n%s", got.code, got.err, got.out)
	}
	for file, want := range map[string]string{"final-skill": childV2Skill, "op-pending": "false", "lock": "free"} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", file, data, err, want)
		}
	}
}

// As «skillhub updates apply X --yes 2>&1 | tee log» and ctrl+c, which kills
// tee first.
func TestRealProcessBrokenPipeDuringAWrite(t *testing.T) {
	for name, signals := range map[string]int{"no signal": 0, "one ctrl+c": 1, "two ctrl+c": 2} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			done := runChild(t, dir, "pipe")
			pid := childPID(t, dir)
			touch(t, filepath.Join(dir, "break"))
			waitForFile(t, filepath.Join(dir, "broken"), 10*time.Second)
			for range signals {
				signalChild(t, pid, unix.SIGINT)
				time.Sleep(200 * time.Millisecond)
			}
			stillAlive(t, done)
			touch(t, filepath.Join(dir, "release"))
			writeFinished(t, dir, ends(t, done))

			for _, file := range []string{"sigign", "sigign-session"} {
				data, err := os.ReadFile(filepath.Join(dir, file))
				if err != nil {
					t.Fatal(err)
				}
				mask, err := strconv.ParseUint(strings.TrimSpace(string(data)), 16, 64)
				if err != nil || mask&(1<<(uint(unix.SIGPIPE)-1)) != 0 {
					t.Errorf("%s = %q, %v; a child process must not ignore SIGPIPE", file, data, err)
				}
			}
		})
	}
}

// A read command on a broken pipe ends as before: killed by SIGPIPE, saying
// nothing.
func TestRealProcessBrokenPipeDuringARead(t *testing.T) {
	dir := t.TempDir()
	got := ends(t, runChild(t, dir, "pipe-read"))
	if got.err == nil || !strings.Contains(got.err.Error(), "broken pipe") {
		t.Errorf("child = %d, %v; want killed by SIGPIPE\n%s", got.code, got.err, got.out)
	}
}

func TestRealProcessPausedTerminalDuringAWrite(t *testing.T) {
	dir := t.TempDir()
	done := runChild(t, dir, "paused")
	pid := childPID(t, dir)
	touch(t, filepath.Join(dir, "pause"))
	waitForFile(t, filepath.Join(dir, "paused"), 10*time.Second)
	signalChild(t, pid, unix.SIGTERM)
	time.Sleep(200 * time.Millisecond)
	touch(t, filepath.Join(dir, "release"))
	writeFinished(t, dir, ends(t, done))
}

func TestRealProcessPausedTerminalDuringARead(t *testing.T) {
	t.Run("waits without a signal", func(t *testing.T) {
		dir := t.TempDir()
		done := runChild(t, dir, "paused-read")
		childPID(t, dir)
		select {
		case got := <-done:
			t.Fatalf("the process ended (%d, %v) with its terminal paused", got.code, got.err)
		case <-time.After(3 * time.Second):
		}
		touch(t, filepath.Join(dir, "resume"))
		if got := ends(t, done); got.err != nil || got.code != 0 {
			t.Errorf("child = %d, %v; want 0", got.code, got.err)
		}
	})
	t.Run("leaves after SIGTERM", func(t *testing.T) {
		dir := t.TempDir()
		done := runChild(t, dir, "paused-read")
		pid := childPID(t, dir)
		time.Sleep(time.Second)
		signalChild(t, pid, unix.SIGTERM)
		if got := ends(t, done); got.code != 143 {
			t.Errorf("child = %d, %v; want 143", got.code, got.err)
		}
	})
}

// Signals at random moments of the real TUI never leave half an operation.
// The seed is fixed: a failure repeats.
func TestRealProcessRandomSignalsOnTheTUI(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	sigs := []unix.Signal{unix.SIGTERM, unix.SIGINT, unix.SIGHUP}
	for i := range 6 {
		sig, after := sigs[random.IntN(len(sigs))], time.Duration(random.IntN(500))*time.Millisecond
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			dir := t.TempDir()
			touch(t, filepath.Join(dir, "release"))
			done := runChild(t, dir, "tui")
			waitForFileContains(t, filepath.Join(dir, "screen"), "Actualizar (1)", 20*time.Second)
			time.Sleep(after)
			pid, err := strconv.Atoi(waitForFile(t, filepath.Join(dir, "pid"), time.Second))
			if err != nil {
				t.Fatal(err)
			}
			signalChild(t, pid, sig)

			got := ends(t, done)
			if got.err != nil || (got.code != 0 && got.code != 129 && got.code != 130 && got.code != 143) {
				t.Fatalf("%v after %s: child = %d, %v\n%s", sig, after, got.code, got.err, got.out)
			}
			pending, _ := os.ReadFile(filepath.Join(dir, "op-pending"))
			skill, _ := os.ReadFile(filepath.Join(dir, "final-skill"))
			if string(pending) != "false" || (string(skill) != childV1Skill && string(skill) != childV2Skill) {
				t.Errorf("%v after %s: pending %q, skill %q", sig, after, pending, skill)
			}
		})
	}
}
