//go:build linux

package cli_test

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/cli"
)

// vanishedTerminal is the near end of a terminal that was closed: every write
// to it fails.
func vanishedTerminal(t *testing.T) *os.File {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudoterminals: %v", err)
	}
	defer master.Close()
	conn, err := master.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var n int
	var ioErr error
	if err := conn.Control(func(fd uintptr) {
		if ioErr = unix.IoctlSetPointerInt(int(fd), unix.TIOCSPTLCK, 0); ioErr == nil {
			n, ioErr = unix.IoctlGetInt(int(fd), unix.TIOCGPTN)
		}
	}); err != nil || ioErr != nil {
		t.Fatal(err, ioErr)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = slave.Close() })
	return slave
}

// A closed terminal loses the output, never the result of the command.
func TestInterruptOutputToAVanishedTerminalKeepsTheResult(t *testing.T) {
	f := newFixture(t)
	f.standard("alpha")
	f.ok("check")
	for _, args := range [][]string{
		{"history", "--json"},
		{"updates", "list", "--json"},
		{"updates", "apply", "--all", "--yes"},
	} {
		code := cli.Run(args, cli.Env{
			Stdin: strings.NewReader(""), Stdout: vanishedTerminal(t), Stderr: vanishedTerminal(t), NewApp: f.newApp,
		})
		if code != 0 {
			t.Errorf("%v: exit code = %d, want 0", args, code)
		}
	}
}

// The user approved every update: losing who reads the output during the first
// one stops none of the others.
func TestInterruptApplyAllWithABrokenOutputAppliesEveryOne(t *testing.T) {
	f := newFixture(t)
	v2 := f.standard("alpha", "beta", "gamma")
	f.ok("check")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	entered, release := make(chan struct{}), make(chan struct{})
	files := fsadapter.NewFileOps(f.home.Paths().Guard())
	f.deps = func(d *app.Deps) {
		d.Files = &pauseRenameFiles{FileOps: files, match: filepath.Join("skills", "alpha"), entered: entered, release: release}
	}
	go func() { _, _ = io.Copy(io.Discard, r) }()
	done := make(chan int, 1)
	go func() {
		done <- cli.Run([]string{"updates", "apply", "--all", "--yes"}, cli.Env{
			Stdin: strings.NewReader(""), Stdout: w, Stderr: w, NewApp: f.newApp,
		})
	}()
	waitEntered(t, entered)
	_ = r.Close()
	close(release)
	if code := <-done; code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	for name, sha := range v2 {
		if got := f.installedSHA(name); got != sha {
			t.Errorf("%s = %s, want the update %s", name, got, sha)
		}
	}
}

// Any other failure to write is still reported.
func TestInterruptOutputThatCannotBeWrittenStillFails(t *testing.T) {
	full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer full.Close()
	f := newFixture(t)
	f.standard("alpha")
	code := cli.Run([]string{"history", "--json"}, cli.Env{
		Stdin: strings.NewReader(""), Stdout: full, Stderr: full, NewApp: f.newApp,
	})
	if code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
}
