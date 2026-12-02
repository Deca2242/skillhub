// Package proc runs external commands. It is the only package in skillhub
// that imports os/exec (enforced by internal/arch).
//
// A command is always a bare name looked up on PATH, never a path, and it
// cannot override PATH. That keeps the test shims that testsupport.Main puts
// first on PATH in front of every real tool: a command given as /usr/bin/gh,
// or a child started with another PATH, would otherwise bypass them. Its
// working directory, explicit or inherited, is never under a forbidden
// prefix.
package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

const (
	// waitDelay bounds how long Run waits for output pipes after the process was
	// killed, in case a grandchild still holds them open.
	waitDelay = time.Second

	// defaultMaxOutputBytes caps stdout and stderr individually so an unbounded
	// child stream cannot exhaust memory.
	defaultMaxOutputBytes = 32 * 1024 * 1024

	// defaultCommandTimeout bounds commands whose caller did not supply a deadline.
	defaultCommandTimeout = 2 * time.Minute
)

// ErrOutputTooLarge reports a subprocess stream that exceeded the configured byte limit.
var ErrOutputTooLarge = errors.New("process output exceeded limit")

// Runner runs commands; it implements ports.ProcessRunner.
type Runner struct {
	guard          paths.Guard
	maxOutputBytes int
	defaultTimeout time.Duration
}

var _ ports.ProcessRunner = Runner{}

// New builds a Runner that refuses working directories under the prefixes
// listed in paths.ForbidPrefixEnv.
func New() Runner {
	return NewWithGuard(paths.NewGuard(os.Getenv(paths.ForbidPrefixEnv)))
}

// NewWithGuard builds a Runner that refuses working directories g forbids.
func NewWithGuard(g paths.Guard) Runner { return Runner{guard: g} }

// WithMaxOutputBytes returns a copy of r whose per-stream capture limit is limit.
// Values <= 0 keep the default limit.
func (r Runner) WithMaxOutputBytes(limit int) Runner {
	r.maxOutputBytes = limit
	return r
}

// WithDefaultTimeout returns a copy of r that applies timeout when a caller
// passes a context without a deadline. Values <= 0 keep the default timeout.
func (r Runner) WithDefaultTimeout(timeout time.Duration) Runner {
	r.defaultTimeout = timeout
	return r
}

func (r Runner) outputLimit() int {
	if r.maxOutputBytes <= 0 {
		return defaultMaxOutputBytes
	}
	return r.maxOutputBytes
}

func (r Runner) timeout() time.Duration {
	if r.defaultTimeout <= 0 {
		return defaultCommandTimeout
	}
	return r.defaultTimeout
}

// Run implements ports.ProcessRunner. Before starting anything it refuses a
// name that is not bare, an environment entry that sets PATH, and a working
// directory under a forbidden prefix, the current directory included when
// c.Dir is empty. A process that exited on its own is not an error, whatever
// its exit code and even when ctx ended right after; Run returns an error
// when c is refused, when the process cannot start, when stdout or stderr
// exceeds the configured byte limit, or when ctx ended before the process
// finished, in which case the process is killed and the error wraps ctx.Err().
func (r Runner) Run(ctx context.Context, c ports.Command) (ports.Result, error) {
	if c.Name == "" || strings.ContainsRune(c.Name, filepath.Separator) || strings.ContainsRune(c.Name, '/') {
		return ports.Result{}, fmt.Errorf("%w: %q must be a bare command name looked up on PATH", ports.ErrInvalidCommand, c.Name)
	}
	for _, entry := range c.Env {
		if key, _, _ := strings.Cut(entry, "="); key == "PATH" {
			return ports.Result{}, fmt.Errorf("%w: %s may not set PATH; it would hide the test shims from the processes it starts", ports.ErrInvalidCommand, c.Name)
		}
	}
	// Without Dir the child inherits this process's current directory, so
	// that is the directory to check.
	dir := c.Dir
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return ports.Result{}, fmt.Errorf("run %s: cannot read the current directory to check it: %w", c.Name, err)
		}
		dir = cwd
	}
	if err := r.guard.Check(dir); err != nil {
		return ports.Result{}, fmt.Errorf("run %s: %w", c.Name, err)
	}

	if _, ok := ctx.Deadline(); !ok {
		var cancelTimeout context.CancelFunc
		ctx, cancelTimeout = context.WithTimeout(ctx, r.timeout())
		defer cancelTimeout()
	}

	runCtx, cancelOverflow := context.WithCancel(ctx)
	defer cancelOverflow()

	limit := r.outputLimit()
	stdout := &limitedBuffer{limit: limit, onLimit: cancelOverflow}
	stderr := &limitedBuffer{limit: limit, onLimit: cancelOverflow}

	cmd := exec.CommandContext(runCtx, c.Name, c.Args...)
	// The checked directory, not whatever the current one is by now.
	cmd.Dir = dir
	cmd.WaitDelay = waitDelay
	if len(c.Env) > 0 {
		cmd.Env = append(os.Environ(), c.Env...)
	}
	if c.Stdin != nil {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if c.NoTerminal {
		detachTerminal(cmd)
	}

	err := cmd.Run()
	res := ports.Result{Stdout: stdout.buf.Bytes(), Stderr: stderr.buf.Bytes()}
	if stdout.exceeded.Load() {
		res.ExitCode = -1
		return res, fmt.Errorf("run %s: stdout exceeded %d bytes: %w", c.Name, limit, ErrOutputTooLarge)
	}
	if stderr.exceeded.Load() {
		res.ExitCode = -1
		return res, fmt.Errorf("run %s: stderr exceeded %d bytes: %w", c.Name, limit, ErrOutputTooLarge)
	}
	// A process that exited on its own is reported as such, even when ctx
	// ended after it exited but before Run returned (for instance while a
	// grandchild still held the output pipes).
	if state := cmd.ProcessState; state != nil && state.Exited() && exitedNormally(err) {
		res.ExitCode = state.ExitCode()
		return res, nil
	}
	res.ExitCode = -1
	if ctxErr := ctx.Err(); ctxErr != nil {
		return res, fmt.Errorf("run %s: %w", c.Name, ctxErr)
	}
	return res, fmt.Errorf("run %s: %w", c.Name, err)
}

type limitedBuffer struct {
	limit    int
	buf      bytes.Buffer
	exceeded atomic.Bool
	onLimit  func()
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	rem := w.limit - w.buf.Len()
	if len(p) <= rem {
		w.buf.Write(p)
		return len(p), nil
	}
	if rem > 0 {
		w.buf.Write(p[:rem])
	}
	if w.exceeded.CompareAndSwap(false, true) && w.onLimit != nil {
		w.onLimit()
	}
	return len(p), nil
}

// exitedNormally reports whether the error of a process that exited on its
// own carries nothing beyond its exit: no error, its exit status, or the
// context ending after the exit.
func exitedNormally(err error) bool {
	var exitErr *exec.ExitError
	return err == nil ||
		errors.As(err, &exitErr) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded)
}
