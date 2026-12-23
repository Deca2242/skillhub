//go:build linux

package tui_test

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
)

// terminal is a pseudoterminal with the far end in the test's hands.
type terminal struct {
	master, slave *os.File
	mu            sync.Mutex
	seen          strings.Builder
}

func openTerminal(t *testing.T) *terminal {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudoterminals: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })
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
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = slave.Close() })
	term := &terminal{master: master, slave: slave}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			term.mu.Lock()
			term.seen.Write(buf[:n])
			term.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return term
}

func (term *terminal) waitFor(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		term.mu.Lock()
		got := ansi.Strip(term.seen.String())
		term.mu.Unlock()
		if strings.Contains(got, want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	term.mu.Lock()
	defer term.mu.Unlock()
	t.Fatalf("the terminal never showed %q:\n%s", want, ansi.Strip(term.seen.String()))
}

func (term *terminal) press(t *testing.T, keys string) {
	t.Helper()
	if _, err := term.master.WriteString(keys); err != nil {
		t.Fatal(err)
	}
}

// running starts the real program and returns where its exit code arrives.
func running(a *app.App, in io.Reader, out io.Writer, signals <-chan os.Signal, writeWait time.Duration) <-chan int {
	code := make(chan int, 1)
	go func() { code <- tui.RunForTest(a, in, out, io.Discard, signals, writeWait, 5*time.Second) }()
	return code
}

func exits(t *testing.T, code <-chan int, want int) {
	t.Helper()
	select {
	case got := <-code:
		if got != want {
			t.Errorf("exit code = %d, want %d", got, want)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the program hangs")
	}
}

func stillRunning(t *testing.T, code <-chan int) {
	t.Helper()
	select {
	case got := <-code:
		t.Fatalf("the program ended (%d) with a write running", got)
	case <-time.After(300 * time.Millisecond):
	}
}

// recovering is a real program stopped inside a recover, the last step still
// blocked.
func recovering(t *testing.T, writeWait time.Duration, dies *atomic.Bool) (*fixture, *terminal, *gate, chan os.Signal, <-chan int) {
	t.Helper()
	f := updatable(t, "alpha")
	interrupt(t, f)
	g := newGate(t)
	term := openTerminal(t)
	signals := make(chan os.Signal, 2)
	code := running(f.slowApp(slowState{clear: g, dies: dies}), term.slave, term.slave, signals, writeWait)
	term.waitFor(t, "alpha")
	term.press(t, "r")
	<-g.reached
	return f, term, g, signals, code
}

// Only a real terminal is watched for being lost: /dev/null is a character
// device too.
func TestSignalOnlyARealTerminalCanBeLost(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if tui.IsTerminalForTest(null) {
		t.Error("/dev/null taken for a terminal")
	}
	if !tui.IsTerminalForTest(openTerminal(t).slave) {
		t.Error("a pseudoterminal not taken for a terminal")
	}
}

func TestRunQuitsWithQ(t *testing.T) {
	term := openTerminal(t)
	code := running(updatable(t, "alpha").newApp(), term.slave, term.slave, make(chan os.Signal), time.Minute)
	term.waitFor(t, "alpha")
	term.press(t, "q")
	exits(t, code, 0)
}

func TestRunWriteOutlivesTheTerminal(t *testing.T) {
	for _, tt := range []struct {
		name string
		lose func(term *terminal, signals chan os.Signal)
	}{
		{"SIGHUP then closed", func(term *terminal, signals chan os.Signal) {
			signals <- syscall.SIGHUP
			_ = term.master.Close()
		}},
		// The read error may come before the signal, or alone.
		{"closed without a signal", func(term *terminal, _ chan os.Signal) { _ = term.master.Close() }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, term, g, signals, code := recovering(t, time.Minute, nil)
			tt.lose(term, signals)
			stillRunning(t, code)
			g.open()
			exits(t, code, 0)
			clean(t, f.newApp(), "")
		})
	}
}

func TestRunWriteThatNeverEndsLeavesRecover(t *testing.T) {
	var dies atomic.Bool
	dies.Store(true)
	f, term, g, signals, code := recovering(t, 500*time.Millisecond, &dies)
	signals <- syscall.SIGTERM
	term.waitFor(t, "erminando el cambio")
	signals <- syscall.SIGINT
	exits(t, code, 143)
	// The operation is still declared, for recover.
	a := f.newApp()
	if _, pending, err := a.Interrupted(); err != nil || !pending {
		t.Fatalf("pending = %v, %v; want the operation left for recover", pending, err)
	}
	// The abandoned write ends as the process would, and frees the state lock.
	g.open()
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, err := a.RecoverOperation(t.Context())
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("recover: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	clean(t, a, "")
}

// stuckWriter never returns, as a terminal that stopped reading.
type stuckWriter struct{ release chan struct{} }

func (w stuckWriter) Write(p []byte) (int, error) { <-w.release; return len(p), nil }

func TestRunQuitsWithAnOutputThatBlocks(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	in, _ := io.Pipe()
	t.Cleanup(func() { _ = in.Close() })
	signals := make(chan os.Signal, 1)
	code := running(updatable(t, "alpha").newApp(), in, stuckWriter{release}, signals, time.Minute)
	time.Sleep(500 * time.Millisecond)
	signals <- syscall.SIGTERM
	exits(t, code, 143)
}
