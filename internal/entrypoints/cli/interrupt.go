package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Deca2242/skillhub/internal/entrypoints/guard"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/critical"
)

const (
	exitSIGHUP  = 129
	exitSIGINT  = 130
	exitSIGTERM = 143
)

// syncWriter serializes writes to stderr when the signal watcher and the
// command goroutine may write concurrently.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	if s == nil || s.w == nil {
		return len(p), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// interruptController handles SIGINT, SIGTERM and SIGHUP for one CLI run and
// implements critical.Gate (docs/design-v4.md section 6).
type interruptController struct {
	signals     <-chan os.Signal
	stopSignals func()
	exit        func(int)
	errOut      io.Writer
	cancel      context.CancelFunc

	mu         sync.Mutex
	sig        os.Signal
	code       int
	inCritical int
	cutShort   bool

	// stopping is closed on the first signal: outputs stop being waited for.
	stopping chan struct{}

	pipeOnce      sync.Once
	stopOnce      sync.Once
	disarmOnce    sync.Once
	stopCh        chan struct{}
	doneCh        chan struct{}
	watcherActive bool
}

func newInterruptController(signals <-chan os.Signal, stopSignals func(), exit func(int), errOut io.Writer, stopping chan struct{}) (context.Context, *interruptController) {
	ctx, cancel := context.WithCancel(context.Background())
	if exit == nil {
		exit = os.Exit
	}
	c := &interruptController{
		signals:     signals,
		stopSignals: stopSignals,
		exit:        exit,
		errOut:      errOut,
		stopping:    stopping,
		cancel:      cancel,
		stopCh:      make(chan struct{}),
		doneCh:      make(chan struct{}),
	}
	if signals != nil {
		c.watcherActive = true
		go c.watch()
	}
	return ctx, c
}

func (c *interruptController) watch() {
	defer close(c.doneCh)
	for {
		select {
		case sig, ok := <-c.signals:
			if !ok {
				return
			}
			if !c.handle(sig) {
				return
			}
		case <-c.stopCh:
			return
		}
	}
}

// handle processes one signal and returns false when it invoked exit. Nothing
// is written with the mutex held: a paused terminal would hold the end of the
// critical section, and with it the write.
func (c *interruptController) handle(sig os.Signal) bool {
	c.mu.Lock()
	first, writing := c.sig == nil, c.inCritical > 0
	if first {
		c.sig = sig
		c.code = signalExitCode(sig)
		c.cutShort = !writing
	}
	code := c.code
	c.mu.Unlock()

	if first {
		c.outliveBrokenPipes()
		close(c.stopping)
		c.cancel()
	}
	switch {
	case writing:
		if c.errOut != nil {
			fmt.Fprintln(c.errOut, text.CLIMsgFinishingChange)
		}
	// A closing terminal can deliver SIGHUP twice (the kernel and the shell):
	// that is not somebody insisting.
	case !first && sig != syscall.SIGHUP:
		c.exit(code)
		return false
	}
	return true
}

// outliveBrokenPipes makes a write to a broken pipe on descriptor 1 or 2 fail
// instead of killing the process. It starts with the first write of skills or
// the first signal: until then a reading command ends on SIGPIPE, silently, as
// any filter. Child processes start with the default disposition either way.
func (c *interruptController) outliveBrokenPipes() {
	if !c.watcherActive { // a run without signals, as in tests
		return
	}
	c.pipeOnce.Do(func() { signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) })
}

// Enter implements critical.Gate. Once a signal has been received, new
// critical sections are refused so shutdown does not start another write.
func (c *interruptController) Enter() (func(), error) {
	c.outliveBrokenPipes()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sig != nil {
		c.cutShort = true
		return nil, context.Canceled
	}
	c.inCritical++
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			c.inCritical--
			c.mu.Unlock()
		})
	}, nil
}

func (c *interruptController) signaled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sig != nil
}

func (c *interruptController) wasCutShort() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cutShort
}

func (c *interruptController) exitCode() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.code
}

// stop halts the signal watcher goroutine and cancels the root context.
func (c *interruptController) stop() {
	c.stopOnce.Do(func() {
		close(c.stopCh)
		if c.watcherActive {
			<-c.doneCh
		}
		c.cancel()
	})
}

// disarm stops the watcher and releases OS signal delivery before entering
// the TUI so Bubble Tea keeps handling ctrl+c directly.
func (c *interruptController) disarm() {
	c.stop()
	c.disarmOnce.Do(func() {
		if c.stopSignals != nil {
			c.stopSignals()
		}
	})
}

func signalExitCode(sig os.Signal) int {
	switch sig {
	case syscall.SIGTERM:
		return exitSIGTERM
	case syscall.SIGHUP:
		return exitSIGHUP
	}
	return exitSIGINT
}

// guardOutput guards w when it is a file. What a closed terminal (EIO) or a
// broken pipe refuses is dropped, so that losing the output never changes the
// result of a command; any other error is still reported.
func guardOutput(w io.Writer, stopping <-chan struct{}) io.Writer {
	f, ok := w.(*os.File)
	if !ok {
		return w
	}
	info, err := f.Stat()
	device := err == nil && info.Mode()&os.ModeCharDevice != 0
	return guard.New(f, stopping, func(err error) bool {
		return errors.Is(err, syscall.EPIPE) || (device && errors.Is(err, syscall.EIO))
	})
}

func isInterruptedErr(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, critical.ErrRefused)
}

type readDeadliner interface {
	SetReadDeadline(time.Time) error
}

// readLineCancelable reads one line from in while stopping immediately when
// ctx is canceled, without leaving a goroutine blocked on src to eat a later
// command's input in the same process.
func readLineCancelable(ctx context.Context, in *bufio.Reader, src io.Reader) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Prefer poll(2) with a wake pipe for *os.File because Linux PTYs report
	// os.ErrNoDeadline on SetReadDeadline.
	if f, ok := src.(*os.File); ok {
		return readLineFile(ctx, in, f)
	}
	if d, ok := src.(readDeadliner); ok && d.SetReadDeadline(time.Time{}) == nil {
		return readLineDeadline(ctx, in, d)
	}
	return in.ReadString('\n')
}

func readLineDeadline(ctx context.Context, in *bufio.Reader, d readDeadliner) (string, error) {
	stop := context.AfterFunc(ctx, func() { _ = d.SetReadDeadline(time.Now()) })
	type readResult struct {
		line string
		err  error
	}
	ch := make(chan readResult, 1)
	go func() {
		line, err := in.ReadString('\n')
		ch <- readResult{line: line, err: err}
	}()
	res := <-ch
	stop()
	_ = d.SetReadDeadline(time.Time{})
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if errors.Is(res.err, os.ErrDeadlineExceeded) {
		return "", context.Canceled
	}
	return res.line, res.err
}

func readLineFile(ctx context.Context, in *bufio.Reader, f *os.File) (string, error) {
	wakeR, wakeW, err := os.Pipe()
	if err != nil {
		return in.ReadString('\n')
	}
	var closeOnce sync.Once
	closeWake := func() { closeOnce.Do(func() { _ = wakeW.Close() }) }
	stop := context.AfterFunc(ctx, closeWake)
	defer func() {
		stop()
		closeWake()
		_ = wakeR.Close()
	}()

	var line []byte
	for {
		for in.Buffered() > 0 {
			b, err := in.ReadByte()
			if err != nil {
				return string(line), err
			}
			line = append(line, b)
			if b == '\n' {
				return string(line), nil
			}
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		ready, err := waitReadable(f, wakeR)
		if err != nil {
			return "", err
		}
		if !ready {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "", context.Canceled
		}
		b, err := in.ReadByte()
		if err != nil {
			return string(line), err
		}
		line = append(line, b)
		if b == '\n' {
			return string(line), nil
		}
	}
}

func waitReadable(f, wakeR *os.File) (bool, error) {
	fConn, err := f.SyscallConn()
	if err != nil {
		return true, nil
	}
	wConn, err := wakeR.SyscallConn()
	if err != nil {
		return true, nil
	}
	var (
		ready   bool
		pollErr error
	)
	err = fConn.Control(func(ffd uintptr) {
		err2 := wConn.Control(func(wfd uintptr) {
			pfds := []unix.PollFd{
				{Fd: int32(ffd), Events: unix.POLLIN},
				{Fd: int32(wfd), Events: unix.POLLIN},
			}
			for {
				n, perr := unix.Poll(pfds, -1)
				if errors.Is(perr, unix.EINTR) {
					continue
				}
				if perr != nil {
					pollErr = perr
					return
				}
				if n <= 0 {
					continue
				}
				// Favor wake on simultaneous readiness so a signal counts as no.
				if pfds[1].Revents != 0 {
					ready = false
					return
				}
				if pfds[0].Revents != 0 {
					ready = true
					return
				}
			}
		})
		if err2 != nil {
			pollErr = err2
		}
	})
	if err != nil {
		return true, nil
	}
	if pollErr != nil {
		return false, pollErr
	}
	return ready, nil
}
