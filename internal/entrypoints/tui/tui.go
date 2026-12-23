// Package tui is the terminal UI entry point (docs/design.md section 9).
// It renders the four screens (Skills, Actualizaciones, Historial, Ajustes)
// over the app.App facade using Bubble Tea v2, Bubbles v2 and Lip Gloss v2.
package tui

import "github.com/Deca2242/skillhub/internal/entrypoints/text"

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/guard"
	"github.com/Deca2242/skillhub/internal/shared/critical"
)

// exitError is the exit code of a failed run (docs/design.md section 9).
const exitError = 2

// Run runs the terminal UI and returns the exit code.
func Run(a *app.App, stdin io.Reader, stdout, stderr io.Writer) int {
	// Bubble Tea's own handler quits without asking the model, so signals are
	// taken here. SIGINT too: in raw mode ctrl+c is a key, so a SIGINT is
	// always somebody else's request to leave.
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	if !signal.Ignored(syscall.SIGHUP) { // nohup
		signal.Notify(signals, syscall.SIGHUP)
	}
	defer signal.Stop(signals)
	// Without this a broken pipe on descriptor 1 or 2 kills the process, also
	// in the middle of a write.
	pipes := make(chan os.Signal, 1)
	signal.Notify(pipes, syscall.SIGPIPE)
	return run(a, stdin, stdout, stderr, defaultRunConfig(signals))
}

// runConfig is what tests replace of a run.
type runConfig struct {
	signals <-chan os.Signal
	// writeWait bounds the wait for a write after a signal; recover is the
	// backstop after it.
	// quitWait bounds the wait for everything else.
	writeWait, quitWait time.Duration
}

func defaultRunConfig(signals <-chan os.Signal) runConfig {
	// A write may spend all of critical.DefaultTimeout and only then roll back, which gets at most as much again.
	return runConfig{signals: signals, writeWait: 2 * critical.DefaultTimeout, quitWait: lockQuitWait}
}

func run(a *app.App, stdin io.Reader, stdout, stderr io.Writer, cfg runConfig) int {
	if a == nil {
		fmt.Fprint(stderr, text.TUIMsgTUINilApp)
		return exitError
	}
	stop := newStopper()
	stopping := make(chan struct{})
	// A lost frame is not a reason to stop: every error is dropped.
	out := guard.New(stdout, stopping, func(error) bool { return true })
	done := make(chan struct{})
	hangup := make(chan os.Signal, 1)

	var output io.Writer = out
	if f, ok := stdout.(*os.File); ok {
		output = guard.NewFile(out, f)
	}
	opts := []tea.ProgramOption{tea.WithOutput(output), tea.WithoutSignalHandler()}
	if f, ok := stdin.(*os.File); ok && isTerminal(f) {
		lost := func() {
			select {
			case hangup <- syscall.SIGHUP:
			default:
			}
		}
		opts = append(opts, tea.WithInput(hangupInput{File: f, hangup: lost, done: done}))
	} else if stdin != nil {
		opts = append(opts, tea.WithInput(stdin))
	}
	m := NewModel(a)
	m.stop = stop
	p := tea.NewProgram(program{m}, opts...)

	var forced atomic.Bool
	var watcher sync.WaitGroup
	watcher.Go(func() {
		var expired, quickly <-chan time.Time
		idle := stop.idle
		for {
			var sig os.Signal
			select {
			case sig = <-cfg.signals:
			case sig = <-hangup:
			case <-idle:
				idle, quickly = nil, time.After(cfg.quitWait)
				continue
			case <-expired:
			case <-quickly:
			case <-done:
				return
			}
			if sig == nil { // a wait ran out
				forced.Store(true)
				stop.cut.Store(true)
				out.Release()
				// Quit keeps Bubble Tea's own orderly shutdown; Kill is for
				// an event loop that does not answer.
				watcher.Go(p.Quit)
				select {
				case <-done:
				case <-time.After(guard.Grace):
					p.Kill()
				}
				return
			}
			if sig == syscall.SIGHUP {
				out.Release()
			}
			if stop.signal(sig) {
				close(stopping)
				expired = time.After(cfg.writeWait)
				watcher.Go(func() { p.Send(stopMsg{}) })
			}
		}
	})

	_, err := p.Run()
	if !forced.Load() {
		// Whatever ended the program, a running write is not cut.
		stop.waitWrites(cfg.writeWait)
	}
	close(done)
	watcher.Wait()
	switch {
	case stop.signaled():
		return stop.exitCode()
	case err != nil:
		fmt.Fprintf(stderr, "skillhub: %v\n", err)
		return exitError
	}
	return 0
}

// program is the model Run starts: it also asks the terminal for its
// background, so that the colors suit a light or a dark one (S13). The
// model handles the answer; tests start the model without asking.
type program struct{ *Model }

func (p program) Init() tea.Cmd {
	return tea.Batch(p.Model.Init(), tea.RequestBackgroundColor)
}
