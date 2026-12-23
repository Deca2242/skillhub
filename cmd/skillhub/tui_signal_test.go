//go:build linux

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

// openPTY opens a pseudoterminal pair.
func openPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := master.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var n int
	var ioErr error
	if err := conn.Control(func(fd uintptr) {
		if ioErr = unix.IoctlSetPointerInt(int(fd), unix.TIOCSPTLCK, 0); ioErr != nil {
			return
		}
		if ioErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Row: 30, Col: 100}); ioErr != nil {
			return
		}
		n, ioErr = unix.IoctlGetInt(int(fd), unix.TIOCGPTN)
	}); err != nil || ioErr != nil {
		t.Fatal(err, ioErr)
	}
	slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}

	return master, slave
}

// runHangupChild runs a command that writes, on a terminal the parent asks to
// close.
func runHangupChild(t *testing.T, target string, newApp func() (*app.App, error)) int {
	master, slave := openPTY(t)
	go func() { _, _ = io.Copy(io.Discard, master) }()
	go func() {
		waitForFile(t, filepath.Join(*interruptDir, "hangup"), 15*time.Second)
		_ = master.Close()
		_ = os.WriteFile(filepath.Join(*interruptDir, "closed"), []byte("yes"), 0o644)
	}()
	return runWith([]string{"updates", "apply", target, "--yes"}, slave, slave, slave, newApp)
}

// runTUIChild runs the real TUI on a pseudoterminal of its own, confirms the
// pending update and closes the terminal once the parent asks to.
func runTUIChild(t *testing.T, newApp func() (*app.App, error)) int {
	master, slave := openPTY(t)
	_ = os.WriteFile(inDir("pid"), []byte(strconv.Itoa(os.Getpid())), 0o644)

	var mu sync.Mutex
	var seen strings.Builder
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			mu.Lock()
			seen.Write(buf[:n])
			_ = os.WriteFile(filepath.Join(*interruptDir, "screen"), []byte(ansi.Strip(seen.String())), 0o644)
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	go func() {
		for _, step := range []struct{ after, keys string }{
			{"Actualizar (1)", "2"}, {"my-clone", "a"}, {"[s] S", "s"},
		} {
			waitForFileContains(t, filepath.Join(*interruptDir, "screen"), step.after, 10*time.Second)
			_, _ = master.WriteString(step.keys)
		}
		waitForFile(t, filepath.Join(*interruptDir, "hangup"), 15*time.Second)
		_ = master.Close()
	}()
	return runWith(nil, slave, slave, slave, newApp)
}

func TestRealProcessSignalDuringAWriteInTheTUI(t *testing.T) {
	for _, tt := range []struct {
		name   string
		sig    syscall.Signal
		hangup bool
	}{
		{"SIGTERM", unix.SIGTERM, false},
		{"SIGINT", unix.SIGINT, false},
		{"SIGHUP and the terminal closes", unix.SIGHUP, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			ready := filepath.Join(dir, "ready")
			release := filepath.Join(dir, "release")

			type outcome struct {
				code int
				out  string
				err  error
			}
			done := make(chan outcome, 1)
			go func() {
				res, err := testsupport.RunTestChild(t, "TestInterruptChild",
					"-interrupt-mode=tui",
					"-interrupt-dir="+dir,
					"-interrupt-ready="+ready,
					"-interrupt-release="+release,
				)
				done <- outcome{res.ExitCode, string(res.Stdout), err}
			}()

			pid, err := strconv.Atoi(waitForFile(t, ready, 20*time.Second))
			if err != nil {
				t.Fatal(err)
			}
			if err := unix.Kill(pid, tt.sig); err != nil {
				t.Fatal(err)
			}
			if tt.hangup {
				if err := os.WriteFile(filepath.Join(dir, "hangup"), []byte("go"), 0o644); err != nil {
					t.Fatal(err)
				}
			} else {
				waitForFileContains(t, filepath.Join(dir, "screen"), "erminando el cambio", 5*time.Second)
			}
			select {
			case got := <-done:
				t.Fatalf("the process ended (%d) with the write running: %v\n%s", got.code, got.err, got.out)
			case <-time.After(500 * time.Millisecond):
			}
			if err := os.WriteFile(release, []byte("go"), 0o644); err != nil {
				t.Fatal(err)
			}

			got := <-done
			if got.err != nil || got.code != 0 {
				t.Fatalf("child = %d, %v; want 0\n%s", got.code, got.err, got.out)
			}
			for file, want := range map[string]string{"final-skill": childV2Skill, "op-pending": "false"} {
				data, err := os.ReadFile(filepath.Join(dir, file))
				if err != nil || string(data) != want {
					t.Errorf("%s = %q, %v; want %q", file, data, err, want)
				}
			}
		})
	}
}

// runChild starts TestInterruptChild and reports how it ended.
func runChild(t *testing.T, dir, mode string, extra ...string) <-chan childEnd {
	t.Helper()
	done := make(chan childEnd, 1)
	args := append([]string{
		"-interrupt-mode=" + mode,
		"-interrupt-dir=" + dir,
		"-interrupt-ready=" + filepath.Join(dir, "ready"),
		"-interrupt-release=" + filepath.Join(dir, "release"),
		"-interrupt-stderr=" + filepath.Join(dir, "stderr"),
	}, extra...)
	go func() {
		res, err := testsupport.RunTestChild(t, "TestInterruptChild", args...)
		done <- childEnd{res.ExitCode, string(res.Stdout), err}
	}()
	return done
}

type childEnd struct {
	code int
	out  string
	err  error
}

func childPID(t *testing.T, dir string) int {
	t.Helper()
	pid, err := strconv.Atoi(waitForFile(t, filepath.Join(dir, "ready"), 20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func signalChild(t *testing.T, pid int, sig syscall.Signal) {
	t.Helper()
	if err := unix.Kill(pid, sig); err != nil {
		t.Fatal(err)
	}
}

func stillAlive(t *testing.T, done <-chan childEnd) {
	t.Helper()
	select {
	case got := <-done:
		t.Fatalf("the process ended (%d): %v\n%s", got.code, got.err, got.out)
	case <-time.After(500 * time.Millisecond):
	}
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRealProcessHangupDuringAWriteOfTheCLI(t *testing.T) {
	dir := t.TempDir()
	done := runChild(t, dir, "hangup")
	signalChild(t, childPID(t, dir), unix.SIGHUP)
	touch(t, filepath.Join(dir, "hangup"))
	waitForFile(t, filepath.Join(dir, "closed"), 10*time.Second)
	stillAlive(t, done)
	touch(t, filepath.Join(dir, "release"))

	got := <-done
	if got.err != nil || got.code != 0 {
		t.Fatalf("child = %d, %v; want 0\n%s", got.code, got.err, got.out)
	}
	for file, want := range map[string]string{"final-skill": childV2Skill, "op-pending": "false"} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", file, data, err, want)
		}
	}
}

// Under nohup SIGHUP stays ignored: only SIGTERM stops the program.
func TestRealProcessNohupIgnoresHangup(t *testing.T) {
	t.Run("cli", func(t *testing.T) {
		dir := t.TempDir()
		done := runChild(t, dir, "read", "-interrupt-nohup")
		pid := childPID(t, dir)
		signalChild(t, pid, unix.SIGHUP)
		stillAlive(t, done)
		signalChild(t, pid, unix.SIGTERM)
		if got := <-done; got.code != 143 {
			t.Errorf("child = %d, %v; want 143", got.code, got.err)
		}
	})
	t.Run("tui", func(t *testing.T) {
		dir := t.TempDir()
		done := runChild(t, dir, "tui", "-interrupt-nohup")
		pid := childPID(t, dir)
		signalChild(t, pid, unix.SIGHUP)
		touch(t, filepath.Join(dir, "release"))
		waitForFileContains(t, filepath.Join(dir, "screen"), "Listo", 10*time.Second)
		stillAlive(t, done)
		signalChild(t, pid, unix.SIGTERM)
		if got := <-done; got.code != 143 {
			t.Errorf("child = %d, %v; want 143", got.code, got.err)
		}
	})
}
