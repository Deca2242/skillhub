package tui

// Signals in the TUI (docs/design-v4.md section 6): SIGTERM, SIGHUP and SIGINT
// are a request to leave, never a kill. A write finishes or rolls back first;
// reads are canceled and staged copies discarded.

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/critical"
)

// The codes the shell and the CLI use for each signal.
const (
	exitSIGHUP  = 129
	exitSIGINT  = 130
	exitSIGTERM = 143
)

// stopper is what the signal watcher, the commands and the model share while
// the program runs.
type stopper struct {
	// code is the exit code of the first signal, 0 while there is none.
	code atomic.Int32
	// cut is set when the signal stopped work, so the run must not end as 0.
	cut atomic.Bool
	// jobs counts the commands whose result the model has not handled yet:
	// leaving before them could leave a staged copy behind.
	jobs atomic.Int32
	// writes follows the write commands without the event loop, which a dead
	// terminal can stall.
	writes  atomic.Int32
	written chan struct{}
	// idle is closed once no write is left after a signal.
	idle     chan struct{}
	idleOnce sync.Once
	failed   atomic.Bool
}

func newStopper() *stopper {
	return &stopper{written: make(chan struct{}, 1), idle: make(chan struct{})}
}

func (s *stopper) signaled() bool { return s.code.Load() != 0 }

// signal records the first signal and reports whether sig was it: a later one
// never changes anything, so it cannot shorten a write.
func (s *stopper) signal(sig os.Signal) bool {
	code := int32(exitSIGINT)
	switch sig {
	case syscall.SIGTERM:
		code = exitSIGTERM
	case syscall.SIGHUP:
		code = exitSIGHUP
	}
	return s.code.CompareAndSwap(0, code)
}

// Enter implements critical.Gate: after a signal no other write starts, which
// is what stops «apply all» after the current one.
func (s *stopper) Enter() (func(), error) {
	if s.signaled() {
		s.cut.Store(true)
		return nil, context.Canceled
	}
	return func() {}, nil
}

// writeContext is the context of every write the TUI starts.
func (m *Model) writeContext() context.Context {
	if m.stop == nil {
		return context.Background()
	}
	return critical.With(context.Background(), m.stop)
}

// exitCode is what Run returns after a signal. As in the CLI, a signal that
// only waited for a write ends with that write's own result.
func (s *stopper) exitCode() int {
	switch {
	case s.cut.Load():
		return int(s.code.Load())
	case s.failed.Load():
		return exitError
	}
	return 0
}

// stopMsg tells the model a signal arrived.
type stopMsg struct{}

// jobMsg carries the result of a tracked command.
type jobMsg struct{ msg tea.Msg }

// track counts cmd until the model handles its result. A batch is counted
// command by command.
func (s *stopper) track(cmd tea.Cmd, write bool) tea.Cmd {
	if cmd == nil {
		return nil
	}
	s.jobs.Add(1)
	if write {
		s.writes.Add(1)
	}
	return func() tea.Msg {
		if write {
			defer func() {
				if s.writes.Add(-1) == 0 {
					select {
					case s.written <- struct{}{}:
					default:
					}
				}
			}()
		}
		msg := cmd()
		switch msg := msg.(type) {
		case tea.BatchMsg:
			out := make(tea.BatchMsg, len(msg))
			for i, c := range msg {
				out[i] = s.track(c, write)
			}
			s.jobs.Add(-1)
			return out
		case nil, tea.QuitMsg:
			s.jobs.Add(-1)
			return msg
		}
		return jobMsg{msg}
	}
}

// waitWrites waits, at most for d, for the writes still running.
func (s *stopper) waitWrites(d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for s.writes.Load() > 0 {
		select {
		case <-s.written:
		case <-timer.C:
			return
		}
	}
}

// update is Model.Update while signals are handled.
func (s *stopper) update(m *Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	if job, ok := msg.(jobMsg); ok {
		s.jobs.Add(-1)
		msg = job.msg
	}
	switch msg.(type) {
	case spinner.TickMsg:
		// Untracked: it re-arms itself for as long as something spins.
		return m.updateUI(msg)
	case stopMsg:
		if m.writesInFlight == 0 {
			s.cut.Store(true)
		} else {
			m.setStatus(statusWarn, sentence(text.CLIMsgFinishingChange))
		}
		if input := m.activeTextInput(); input != nil {
			input.Blur() // its cursor would blink, a command, for ever
		}
		return m, s.settle(m)
	}
	if s.signaled() {
		// Nothing else is started by hand.
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg:
			return m, nil
		}
	}
	writing := m.writesInFlight
	next, cmd := m.updateUI(msg)
	cmd = s.track(cmd, m.writesInFlight > writing)
	if !s.signaled() {
		return next, cmd
	}
	if writing > 0 && m.writesInFlight == 0 && m.statusKind == statusError {
		s.failed.Store(true)
	}
	return next, tea.Batch(cmd, s.settle(m))
}

// settle takes the next step of leaving after a signal: nothing while a write
// runs, then cancel the reads, wait for them, discard what is staged and quit.
func (s *stopper) settle(m *Model) tea.Cmd {
	if m.writesInFlight > 0 {
		return nil
	}
	s.idleOnce.Do(func() { close(s.idle) })
	m.cancelAI()
	m.cancelAllInFlight()
	if s.jobs.Load() > 0 {
		return nil
	}
	if cmd := m.discardRevision(); cmd != nil {
		return s.track(cmd, false)
	}
	_, quit := m.requestQuit()
	return quit
}
